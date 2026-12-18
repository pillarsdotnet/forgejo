// SPDX-License-Identifier: MIT

package actions

import (
	"encoding/binary"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	auth_model "forgejo.org/models/auth"
	"forgejo.org/models/db"
	"forgejo.org/models/repo"
	"forgejo.org/models/unittest"
	user_model "forgejo.org/models/user"
	"forgejo.org/modules/timeutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpdateSecret checks that ActionRunner.UpdateSecret() sets the Token,
// TokenSalt and TokenHash fields based on the specified token.
func TestUpdateSecret(t *testing.T) {
	runner := ActionRunner{}
	token := "0123456789012345678901234567890123456789"

	err := runner.UpdateSecret(token)

	require.NoError(t, err)
	assert.Equal(t, token, runner.Token)
	assert.Regexp(t, "^[0-9a-f]{32}$", runner.TokenSalt)
	assert.Equal(t, runner.TokenHash, auth_model.HashToken(token, runner.TokenSalt))
}

func TestDeleteRunner(t *testing.T) {
	const recordID = 12345678
	require.NoError(t, unittest.PrepareTestDatabase())
	before := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: recordID})

	err := DeleteRunner(db.DefaultContext, &ActionRunner{ID: recordID})
	require.NoError(t, err)

	var after ActionRunner
	found, err := db.GetEngine(db.DefaultContext).ID(recordID).Unscoped().Get(&after)
	require.NoError(t, err)
	assert.True(t, found)

	// Most fields (namely Name, Version, OwnerID, RepoID, Description, Base, RepoRange,
	// TokenHash, TokenSalt, LastOnline, LastActive, AgentLabels and Created) are unaffected
	assert.Equal(t, before.Name, after.Name)
	assert.Equal(t, before.Version, after.Version)
	assert.Equal(t, before.OwnerID, after.OwnerID)
	assert.Equal(t, before.RepoID, after.RepoID)
	assert.Equal(t, before.Description, after.Description)
	assert.Equal(t, before.Base, after.Base)
	assert.Equal(t, before.RepoRange, after.RepoRange)
	assert.Equal(t, before.TokenHash, after.TokenHash)
	assert.Equal(t, before.TokenSalt, after.TokenSalt)
	assert.Equal(t, before.LastOnline, after.LastOnline)
	assert.Equal(t, before.LastActive, after.LastActive)
	assert.Equal(t, before.AgentLabels, after.AgentLabels)
	assert.Equal(t, before.Created, after.Created)

	// Deleted contains a value
	assert.NotNil(t, after.Deleted)

	// UUID was modified
	assert.NotEqual(t, before.UUID, after.UUID)
	// UUID starts with ffffffff-ffff-ffff-
	assert.Equal(t, "ffffffff-ffff-ffff-", after.UUID[:19])
	// UUID ends with LE binary representation of record ID
	idAsBinary := make([]byte, 8)
	binary.LittleEndian.PutUint64(idAsBinary, uint64(recordID))
	idAsHexadecimal := fmt.Sprintf("%.2x%.2x-%.2x%.2x%.2x%.2x%.2x%.2x", idAsBinary[0],
		idAsBinary[1], idAsBinary[2], idAsBinary[3], idAsBinary[4], idAsBinary[5],
		idAsBinary[6], idAsBinary[7])
	assert.Equal(t, idAsHexadecimal, after.UUID[19:])
}

func TestDeleteOfflineRunnersRunnerGlobalOnly(t *testing.T) {
	baseTime := time.Date(2024, 5, 19, 7, 40, 32, 0, time.UTC)
	timeutil.MockSet(baseTime)
	defer timeutil.MockUnset()

	require.NoError(t, unittest.PrepareTestDatabase())

	olderThan := timeutil.TimeStampNow().Add(-timeutil.Hour)

	require.NoError(t, DeleteOfflineRunners(db.DefaultContext, olderThan, true))

	// create at test base time
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 12345678})
	// last_online test base time
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000001})
	// created one month ago but a repo
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000002})
	// last online one hour ago
	unittest.AssertNotExistsBean(t, &ActionRunner{ID: 10000003})
	// last online 10 seconds ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000004})
	// created 1 month ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000005})
	// created 1 hour ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000006})
	// last online 1 hour ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000007})
}

func TestDeleteOfflineRunnersAll(t *testing.T) {
	baseTime := time.Date(2024, 5, 19, 7, 40, 32, 0, time.UTC)
	timeutil.MockSet(baseTime)
	defer timeutil.MockUnset()

	require.NoError(t, unittest.PrepareTestDatabase())

	olderThan := timeutil.TimeStampNow().Add(-timeutil.Hour)

	require.NoError(t, DeleteOfflineRunners(db.DefaultContext, olderThan, false))

	// create at test base time
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 12345678})
	// last_online test base time
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000001})
	// created one month ago
	unittest.AssertNotExistsBean(t, &ActionRunner{ID: 10000002})
	// last online one hour ago
	unittest.AssertNotExistsBean(t, &ActionRunner{ID: 10000003})
	// last online 10 seconds ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000004})
	// created 1 month ago
	unittest.AssertNotExistsBean(t, &ActionRunner{ID: 10000005})
	// created 1 hour ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000006})
	// last online 1 hour ago
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 10000007})
}

func TestDeleteOfflineRunnersErrorOnInvalidOlderThanValue(t *testing.T) {
	baseTime := time.Date(2024, 5, 19, 7, 40, 32, 0, time.UTC)
	timeutil.MockSet(baseTime)
	defer timeutil.MockUnset()
	require.Error(t, DeleteOfflineRunners(db.DefaultContext, timeutil.TimeStampNow(), false))
}

func TestRunnerEditable(t *testing.T) {
	testCases := []struct {
		name     string
		runner   *ActionRunner
		ownerID  int64
		repoID   int64
		editable bool
	}{
		{
			name:     "admin-can-edit-global-runner",
			runner:   &ActionRunner{Name: "global-runner", OwnerID: 0, RepoID: 0},
			ownerID:  0,
			repoID:   0,
			editable: true,
		},
		{
			name:     "admin-can-edit-user-runner",
			runner:   &ActionRunner{Name: "user-runner", OwnerID: 36, RepoID: 0},
			ownerID:  0,
			repoID:   0,
			editable: true,
		},
		{
			name:     "admin-can-edit-repository-runner",
			runner:   &ActionRunner{Name: "user-runner", OwnerID: 0, RepoID: 110},
			ownerID:  0,
			repoID:   0,
			editable: true,
		},
		{
			name:     "user-can-edit-its-runner",
			runner:   &ActionRunner{Name: "user-runner", OwnerID: 469, RepoID: 0},
			ownerID:  469,
			repoID:   0,
			editable: true,
		},
		{
			name:     "user-cannot-edit-global-runner",
			runner:   &ActionRunner{Name: "global-runner", OwnerID: 0, RepoID: 0},
			ownerID:  469,
			repoID:   0,
			editable: false,
		},
		{
			name:     "user-cannot-edit-other-users-runner",
			runner:   &ActionRunner{Name: "user-runner", OwnerID: 892, RepoID: 0},
			ownerID:  469,
			repoID:   0,
			editable: false,
		},
		{
			name:     "user-cannot-edit-repo-runner",
			runner:   &ActionRunner{Name: "repo-runner", OwnerID: 0, RepoID: 151},
			ownerID:  469,
			repoID:   0,
			editable: false,
		},
		{
			name:     "repo-can-edit-its-runner",
			runner:   &ActionRunner{Name: "repo-runner", OwnerID: 0, RepoID: 693},
			ownerID:  0,
			repoID:   693,
			editable: true,
		},
		{
			name:     "repo-cannot-edit-other-repo-runner",
			runner:   &ActionRunner{Name: "repo-runner", OwnerID: 0, RepoID: 519},
			ownerID:  0,
			repoID:   693,
			editable: false,
		},
		{
			name:     "repo-cannot-edit-global-runner",
			runner:   &ActionRunner{Name: "global-runner", OwnerID: 0, RepoID: 0},
			ownerID:  0,
			repoID:   693,
			editable: false,
		},
		{
			name:     "repo-cannot-edit-user-runner",
			runner:   &ActionRunner{Name: "user-runner", OwnerID: 6, RepoID: 0},
			ownerID:  0,
			repoID:   693,
			editable: false,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := testCase.runner.Editable(testCase.ownerID, testCase.repoID)
			assert.Equal(t, testCase.editable, result)
		})
	}
}

func TestRunner_GetVisibleRunnerByID(t *testing.T) {
	defer unittest.OverrideFixtures("models/actions/TestRunner_GetVisibleRunnerByID")()
	require.NoError(t, unittest.PrepareTestDatabase())

	repository32 := unittest.AssertExistsAndLoadBean(t, &repo.Repository{ID: 32, OwnerID: 3})
	repository1 := unittest.AssertExistsAndLoadBean(t, &repo.Repository{ID: 1, OwnerID: 2})

	runner1 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719931, OwnerID: 3, RepoID: 0}) // Owned by org3
	runner2 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719932, OwnerID: 2, RepoID: 0}) // Owned by user2
	runner3 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719933, OwnerID: 0, RepoID: 0})
	runner4 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719934, OwnerID: 0, RepoID: repository32.ID})

	testCases := []struct {
		name          string
		runner        *ActionRunner
		ownerID       int64
		repoID        int64
		expectedError string
	}{
		{
			name:          "Organization runner",
			runner:        runner1,
			ownerID:       3,
			repoID:        0,
			expectedError: "",
		},
		{
			name:          "Organization runner visible to admins",
			runner:        runner1,
			ownerID:       0,
			repoID:        0,
			expectedError: "",
		},
		{
			name:          "Organization runner invisible to different owner",
			runner:        runner1,
			ownerID:       2,
			repoID:        0,
			expectedError: fmt.Sprintf("runner with ID %d: resource does not exist", runner1.ID),
		},
		{
			name:          "Organization runner visible to its repositories",
			runner:        runner1,
			ownerID:       0,
			repoID:        repository32.ID,
			expectedError: "",
		},
		{
			name:          "Organization runner invisible to repositories owned by somebody else",
			runner:        runner1,
			ownerID:       0,
			repoID:        repository1.ID,
			expectedError: fmt.Sprintf("runner with ID %d: resource does not exist", runner1.ID),
		},
		{
			name:          "User runner",
			runner:        runner2,
			ownerID:       2,
			repoID:        0,
			expectedError: "",
		},
		{
			name:          "User runner invisible to different user",
			runner:        runner2,
			ownerID:       1,
			repoID:        0,
			expectedError: fmt.Sprintf("runner with ID %d: resource does not exist", runner2.ID),
		},
		{
			name:          "User runner visible to repository owned by user",
			runner:        runner2,
			ownerID:       0,
			repoID:        repository1.ID,
			expectedError: "",
		},
		{
			name:          "User runner invisible to repository owned by different user",
			runner:        runner2,
			ownerID:       0,
			repoID:        repository32.ID,
			expectedError: fmt.Sprintf("runner with ID %d: resource does not exist", runner2.ID),
		},
		{
			name:          "Global runner",
			runner:        runner3,
			ownerID:       0,
			repoID:        0,
			expectedError: "",
		},
		{
			name:          "Global runner is visible to any user",
			runner:        runner3,
			ownerID:       2,
			repoID:        0,
			expectedError: "",
		},
		{
			name:          "Global runner is visible to any repository",
			runner:        runner3,
			ownerID:       0,
			repoID:        repository32.ID,
			expectedError: "",
		},
		{
			name:          "Repository runner",
			runner:        runner4,
			ownerID:       0,
			repoID:        repository32.ID,
			expectedError: "",
		},
		{
			name:          "Repository runner is visible to admins",
			runner:        runner4,
			ownerID:       0,
			repoID:        0,
			expectedError: "",
		},
		{
			name:          "Repository runner is invisible to repository owner",
			runner:        runner4,
			ownerID:       repository32.OwnerID,
			repoID:        0,
			expectedError: fmt.Sprintf("runner with ID %d: resource does not exist", runner4.ID),
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := GetVisibleRunnerByID(t.Context(), testCase.runner.ID, testCase.ownerID, testCase.repoID)
			if testCase.expectedError == "" {
				require.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, testCase.expectedError)
			}
		})
	}
}

func TestRunner_FindRunnerOptionsToConds(t *testing.T) {
	defer unittest.OverrideFixtures("models/actions/TestRunner_FindRunnerOptionsToConds")()
	require.NoError(t, unittest.PrepareTestDatabase())

	runner1 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719931, OwnerID: 3, RepoID: 0}) // Owned by org3
	runner2 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719932, OwnerID: 2, RepoID: 0}) // Owned by user2
	runner3 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719933, OwnerID: 0, RepoID: 0})
	runner4 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719934, OwnerID: 0, RepoID: 32})
	runner5 := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: 719935, OwnerID: 0, RepoID: 36})

	testCases := []struct {
		name              string
		opts              FindRunnerOptions
		expectedRunners   RunnerList
		unexpectedRunners RunnerList
	}{
		{
			name:              "Only runners owned by instance",
			opts:              FindRunnerOptions{OwnerID: 0, RepoID: 0, WithVisible: false},
			expectedRunners:   RunnerList{runner3},
			unexpectedRunners: RunnerList{runner1, runner2, runner4, runner5},
		},
		{
			name:              "All runners on instance",
			opts:              FindRunnerOptions{OwnerID: 0, RepoID: 0, WithVisible: true},
			expectedRunners:   RunnerList{runner1, runner2, runner3, runner4, runner5},
			unexpectedRunners: RunnerList{},
		},
		{
			name:              "Only runners owned by organization",
			opts:              FindRunnerOptions{OwnerID: 3, RepoID: 0, WithVisible: false},
			expectedRunners:   RunnerList{runner1},
			unexpectedRunners: RunnerList{runner2, runner3, runner4, runner5},
		},
		{
			name:              "Runners available to organization",
			opts:              FindRunnerOptions{OwnerID: 3, RepoID: 0, WithVisible: true},
			expectedRunners:   RunnerList{runner1, runner3},
			unexpectedRunners: RunnerList{runner2, runner4, runner5},
		},
		{
			name:              "Only runners owned by user",
			opts:              FindRunnerOptions{OwnerID: 2, RepoID: 0, WithVisible: false},
			expectedRunners:   RunnerList{runner2},
			unexpectedRunners: RunnerList{runner1, runner3, runner4, runner5},
		},
		{
			name:              "Runners available to user",
			opts:              FindRunnerOptions{OwnerID: 2, RepoID: 0, WithVisible: true},
			expectedRunners:   RunnerList{runner2, runner3},
			unexpectedRunners: RunnerList{runner1, runner4, runner5},
		},
		{
			name:              "Only runners owned by organization repository",
			opts:              FindRunnerOptions{OwnerID: 0, RepoID: 32, WithVisible: false},
			expectedRunners:   RunnerList{runner4},
			unexpectedRunners: RunnerList{runner1, runner2, runner3, runner5},
		},
		{
			name:              "Runners available to organization repository",
			opts:              FindRunnerOptions{OwnerID: 0, RepoID: 32, WithVisible: true},
			expectedRunners:   RunnerList{runner1, runner3, runner4},
			unexpectedRunners: RunnerList{runner2, runner5},
		},
		{
			name:              "Only runners owned by user repository",
			opts:              FindRunnerOptions{OwnerID: 0, RepoID: 36, WithVisible: false},
			expectedRunners:   RunnerList{runner5},
			unexpectedRunners: RunnerList{runner1, runner2, runner3, runner4},
		},
		{
			name:              "Runners available to user repository",
			opts:              FindRunnerOptions{OwnerID: 0, RepoID: 36, WithVisible: true},
			expectedRunners:   RunnerList{runner2, runner3, runner5},
			unexpectedRunners: RunnerList{runner1, runner4},
		},
		{
			name:              "Runners with partially matching name",
			opts:              FindRunnerOptions{Filter: "er-3"},
			expectedRunners:   RunnerList{runner3},
			unexpectedRunners: RunnerList{runner1, runner2, runner4, runner5},
		},
		{
			name:              "Runners with partially matching UUID",
			opts:              FindRunnerOptions{Filter: "21f75233798b"},
			expectedRunners:   RunnerList{runner4},
			unexpectedRunners: RunnerList{runner1, runner2, runner3, runner5},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runners, err := db.Find[ActionRunner](t.Context(), testCase.opts)
			require.NoError(t, err)

			for _, expectedRunner := range testCase.expectedRunners {
				assert.Contains(t, runners, expectedRunner)
			}
			for _, unexpectedRunner := range testCase.unexpectedRunners {
				assert.NotContains(t, runners, unexpectedRunner)
			}
		})
	}
}

func TestDeleteEphemeralRunner(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	persistentRunnerOne := &ActionRunner{
		ID:        606526,
		UUID:      "d53a1222-ae7a-4430-97f8-8fcb6efd04c9",
		Name:      "persistent-runner-one",
		OwnerID:   2,
		RepoID:    0,
		Ephemeral: false,
		TokenHash: "J9YDsQL",
	}
	persistentRunnerTwo := &ActionRunner{
		ID:        606527,
		UUID:      "3dc23067-b2fd-4daf-b428-dddad80d7f37",
		Name:      "persistent-runner-two",
		OwnerID:   2,
		RepoID:    0,
		Ephemeral: false,
		TokenHash: "jvIylZtHsS",
	}
	ephemeralRunnerOne := &ActionRunner{
		ID:        606528,
		UUID:      "2d9bc0a1-7019-4ed3-ba67-6415415ac2a9",
		Name:      "ephemeral-runner-one",
		OwnerID:   2,
		RepoID:    0,
		Ephemeral: true,
		TokenHash: "t9C8L0kM3W",
	}
	ephemeralRunnerTwo := &ActionRunner{
		ID:        606529,
		UUID:      "da7a03f8-ab39-4c54-9ec9-2bd312fe3be1",
		Name:      "ephemeral-runner-two",
		OwnerID:   2,
		RepoID:    0,
		Ephemeral: true,
		TokenHash: "g9oTOFM",
	}

	require.NoError(t, CreateRunner(t.Context(), persistentRunnerOne))
	require.NoError(t, CreateRunner(t.Context(), persistentRunnerTwo))
	require.NoError(t, CreateRunner(t.Context(), ephemeralRunnerOne))
	require.NoError(t, CreateRunner(t.Context(), ephemeralRunnerTwo))

	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: persistentRunnerOne.ID})
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: persistentRunnerTwo.ID})
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: ephemeralRunnerOne.ID})
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: ephemeralRunnerTwo.ID})

	require.NoError(t, DeleteEphemeralRunner(t.Context(), persistentRunnerOne.ID))
	require.NoError(t, DeleteEphemeralRunner(t.Context(), ephemeralRunnerOne.ID))

	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: persistentRunnerOne.ID})
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: persistentRunnerTwo.ID})
	unittest.AssertNotExistsBean(t, &ActionRunner{ID: ephemeralRunnerOne.ID})
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: ephemeralRunnerTwo.ID})
}

func TestUpdateRunner(t *testing.T) {
	t.Run("ownership is not altered", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())

		runnerUUID := "86b2f19a-3fbb-410b-ace6-2a2ace078a28"

		require.NoError(t, CreateRunner(t.Context(), &ActionRunner{UUID: runnerUUID, Name: "old name"}))

		runner := unittest.AssertExistsAndLoadBean(t, &ActionRunner{UUID: runnerUUID})

		assert.Zero(t, runner.OwnerID)
		assert.Zero(t, runner.RepoID)
		assert.Equal(t, "old name", runner.Name)

		runner.Name = "new name"

		require.NoError(t, UpdateRunner(t.Context(), runner))

		runner = unittest.AssertExistsAndLoadBean(t, &ActionRunner{UUID: runnerUUID})

		assert.Zero(t, runner.OwnerID)
		assert.Zero(t, runner.RepoID)
		assert.Equal(t, "new name", runner.Name)
	})

	t.Run("OwnerID and RepoID cannot be set simultaneously", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())

		user2 := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		repo62 := unittest.AssertExistsAndLoadBean(t, &repo.Repository{ID: 62, OwnerID: user2.ID})
		runnerUUID := "86b2f19a-3fbb-410b-ace6-2a2ace078a28"

		require.NoError(t, CreateRunner(t.Context(), &ActionRunner{UUID: runnerUUID, OwnerID: user2.ID, Name: "old name"}))

		runner := unittest.AssertExistsAndLoadBean(t, &ActionRunner{UUID: runnerUUID})

		assert.Equal(t, user2.ID, runner.OwnerID)
		assert.Zero(t, runner.RepoID)
		assert.Equal(t, "old name", runner.Name)

		// Attempt to violate scoping rules by simultaneously setting OwnerID and RepoID.
		runner.RepoID = repo62.ID
		runner.Name = "new name"

		err := UpdateRunner(t.Context(), runner)
		require.ErrorContains(t, err, "OwnerID (2) and RepoID (62) of runner")

		// Verify that runner has not been changed.
		runner = unittest.AssertExistsAndLoadBean(t, &ActionRunner{UUID: runnerUUID})

		assert.Equal(t, user2.ID, runner.OwnerID)
		assert.Zero(t, runner.RepoID)
		assert.Equal(t, "old name", runner.Name)
	})
}

// uniqueRunnerUUID hands out a fresh UUID per inserted runner, because the
// column is UNIQUE and several of these tests want two runners that differ
// only in their place in the order.
var uniqueRunnerUUID atomic.Int64

// newOnlineRunner inserts a runner that counts as online right now, with the
// given scope and place in the order.
func newOnlineRunner(t *testing.T, name string, ownerID, repoID int64, sortOrder int) *ActionRunner {
	t.Helper()
	runner := &ActionRunner{
		UUID:       fmt.Sprintf("00000000-0000-0000-0000-%012d", uniqueRunnerUUID.Add(1)),
		Name:       name,
		OwnerID:    ownerID,
		RepoID:     repoID,
		SortOrder:  sortOrder,
		LastOnline: timeutil.TimeStampNow(),
	}
	runner.GenerateToken()
	require.NoError(t, CreateRunner(t.Context(), runner))
	return runner
}

func TestCountLowerRunnerOrders(t *testing.T) {
	// Every runner in the fixtures was last online in 2024 or never, so none
	// of them is online now and the counts below are only ever about the
	// runners each subtest inserts for itself.
	count := func(t *testing.T, r *ActionRunner) int {
		t.Helper()
		n, err := CountLowerRunnerOrders(t.Context(), r)
		require.NoError(t, err)
		return n
	}

	t.Run("only the runners that contend are counted", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())
		repo1 := unittest.AssertExistsAndLoadBean(t, &repo.Repository{ID: 1})
		require.EqualValues(t, 2, repo1.OwnerID, "this test reads repo 1 as belonging to user 2")

		global := newOnlineRunner(t, "global", 0, 0, 0)
		ofUser2 := newOnlineRunner(t, "of-user2", 2, 0, 5)
		ofRepo1 := newOnlineRunner(t, "of-repo1", 0, repo1.ID, 10)
		// Another account's runner, numbered ahead of everything. It must
		// not hold back a runner it can never take a job from.
		ofUser1 := newOnlineRunner(t, "of-user1", 1, 0, -1)

		assert.Equal(t, 2, count(t, ofRepo1),
			"a repo runner waits for the global runner and its owner's")
		assert.Equal(t, 1, count(t, ofUser2),
			"an owner runner waits for the global runner; 10 is below it, not ahead")
		assert.Equal(t, 1, count(t, global),
			"a global runner can take any job, so every account's runners are ahead of it")
		assert.Equal(t, 0, count(t, ofUser1),
			"user 2's numbering must be invisible to user 1, online or not")
	})

	t.Run("an unnumbered estate makes nobody wait", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())

		first := newOnlineRunner(t, "first", 0, 0, 0)
		second := newOnlineRunner(t, "second", 0, 0, 0)
		third := newOnlineRunner(t, "third", 2, 0, 0)

		// This is the state every instance is in after the migration, and
		// it has to be the state that changes nothing.
		for _, runner := range []*ActionRunner{first, second, third} {
			assert.Equal(t, 0, count(t, runner), runner.Name)
		}
	})

	t.Run("runners sharing an order are one group", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())

		newOnlineRunner(t, "global", 0, 0, 0)
		behind := newOnlineRunner(t, "behind", 0, 0, 5)
		assert.Equal(t, 1, count(t, behind))

		// A second machine at the same order must not push the one behind
		// it further away: the delay counts groups, not machines.
		newOnlineRunner(t, "global-twin", 0, 0, 0)
		assert.Equal(t, 1, count(t, behind))
	})

	t.Run("an offline runner holds nobody back", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())

		newOnlineRunner(t, "global", 0, 0, 0)
		behind := newOnlineRunner(t, "behind", 0, 0, 5)
		decommissioned := newOnlineRunner(t, "decommissioned", 0, 0, -20)
		assert.Equal(t, 2, count(t, behind), "while it is online it is a group ahead")

		decommissioned.LastOnline = timeutil.TimeStampNow().AddDuration(-2 * RunnerOfflineTime)
		require.NoError(t, UpdateRunner(t.Context(), decommissioned, "last_online"))
		assert.Equal(t, 1, count(t, behind), "switched off, it must not stall everything below it")
	})

	t.Run("a deleted runner holds nobody back", func(t *testing.T) {
		require.NoError(t, unittest.PrepareTestDatabase())

		newOnlineRunner(t, "global", 0, 0, 0)
		behind := newOnlineRunner(t, "behind", 0, 0, 5)
		gone := newOnlineRunner(t, "gone", 0, 0, -20)
		assert.Equal(t, 2, count(t, behind))

		// Soft-deleted rows keep their sort_order and their last_online, so
		// nothing but xorm's own handling of the "deleted" tag keeps them
		// out of the count. This is here to catch the day somebody counts
		// against the table name instead of against the bean.
		require.NoError(t, DeleteRunner(t.Context(), gone))
		assert.Equal(t, 1, count(t, behind))
	})
}

func TestUpdateRunnerSortOrder(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	runner := newOnlineRunner(t, "demoted", 0, 0, 7)
	unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: runner.ID, SortOrder: 7})

	// BACK TO ZERO IS THE CASE THAT CAN SILENTLY FAIL: xorm leaves a
	// zero-valued field out of an UPDATE unless the column is named, and
	// zero is the value an admin sets to put a runner back at the front.
	runner.SortOrder = 0
	require.NoError(t, UpdateRunner(t.Context(), runner, "name", "description", "sort_order"))

	stored := unittest.AssertExistsAndLoadBean(t, &ActionRunner{ID: runner.ID})
	assert.Equal(t, 0, stored.SortOrder)
}
