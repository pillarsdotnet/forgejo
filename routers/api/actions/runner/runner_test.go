// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package runner

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	actions_model "forgejo.org/models/actions"
	"forgejo.org/models/unittest"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/test"
	"forgejo.org/modules/timeutil"

	runnerv1 "code.forgejo.org/forgejo/actions-proto/runner/v1"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateStepSummary(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	task := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTask{ID: 47})
	firstStep := &actions_model.ActionTaskStep{TaskID: task.ID, Index: 0, RepoID: task.RepoID}
	secondStep := &actions_model.ActionTaskStep{TaskID: task.ID, Index: 1, RepoID: task.RepoID}
	unittest.AssertSuccessfulInsert(t, firstStep, secondStep)

	service := &Service{}
	ctxWithRunner := func(runnerID int64) context.Context {
		return context.WithValue(t.Context(), runnerCtxKey{}, &actions_model.ActionRunner{ID: runnerID})
	}

	updateStepSummary := func(runnerID int64, summaries ...*runnerv1.StepSummary) error {
		_, err := service.UpdateStepSummary(ctxWithRunner(runnerID), connect.NewRequest(&runnerv1.UpdateStepSummaryRequest{
			TaskId:    task.ID,
			Summaries: summaries,
		}))
		return err
	}

	t.Run("saving and updating the summaries", func(t *testing.T) {
		require.NoError(t, updateStepSummary(task.RunnerID,
			&runnerv1.StepSummary{StepNumber: 0, Content: "## first heading"},
			&runnerv1.StepSummary{StepNumber: 1, Content: "## second heading"},
		))
		summaries, err := actions_model.GetTaskStepSummaries(t.Context(), task.ID)
		require.NoError(t, err)
		require.Len(t, summaries, 2)
		assert.Equal(t, firstStep.ID, summaries[0].StepID)
		assert.Equal(t, "## first heading", summaries[0].Content)
		assert.Equal(t, secondStep.ID, summaries[1].StepID)
		assert.Equal(t, "## second heading", summaries[1].Content)

		// resending should only update it and not duplicate it
		require.NoError(t, updateStepSummary(task.RunnerID,
			&runnerv1.StepSummary{StepNumber: 0, Content: "### updated"},
		))
		summaries, err = actions_model.GetTaskStepSummaries(t.Context(), task.ID)
		require.NoError(t, err)
		require.Len(t, summaries, 2)
		assert.Equal(t, "### updated", summaries[0].Content)
	})

	t.Run("rejects invalid step numbers", func(t *testing.T) {
		err := updateStepSummary(task.RunnerID, &runnerv1.StepSummary{StepNumber: 42, Content: "## rejected"})
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	})

	t.Run("rejects invalid runner", func(t *testing.T) {
		err := updateStepSummary(task.RunnerID+1, &runnerv1.StepSummary{StepNumber: 0, Content: "## rejected"})
		require.Error(t, err)
	})

	t.Run("does nothing on empty summary", func(t *testing.T) {
		require.NoError(t, updateStepSummary(task.RunnerID))
	})

	t.Run("truncates if size exceeds MaxStepSummarySize", func(t *testing.T) {
		require.NoError(t, updateStepSummary(task.RunnerID,
			&runnerv1.StepSummary{StepNumber: 1, Content: strings.Repeat("x", actions_model.MaxStepSummarySizeBytes+42)},
		))
		summary := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionTaskStepSummary{StepID: secondStep.ID})
		assert.LessOrEqual(t, len(summary.Content), actions_model.MaxStepSummarySizeBytes)
	})
}

func TestFetchTaskWait(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	service := &Service{}
	// The global runner from the fixtures, so the scope it waits on is the
	// global tasks-version row (owner 0, repo 0).
	runner := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{ID: 12345678})
	require.Zero(t, runner.OwnerID)
	require.Zero(t, runner.RepoID)

	fetch := func(ctx context.Context, knownVersion int64) (*connect.Response[runnerv1.FetchTaskResponse], error) {
		return service.FetchTask(
			context.WithValue(ctx, runnerCtxKey{}, runner),
			connect.NewRequest(&runnerv1.FetchTaskRequest{TasksVersion: knownVersion}),
		)
	}

	// The row has to exist before the timing tests, because
	// getLatestTasksVersion bootstraps a missing one by increasing it, which
	// is itself a notification and would wake the very request under test.
	require.NoError(t, actions_model.IncreaseTaskVersion(t.Context(), 0, 0))
	version, err := actions_model.GetTasksVersionByScope(t.Context(), 0, 0)
	require.NoError(t, err)
	require.NotZero(t, version)

	t.Run("answers at once when the wait is disabled", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, 0)()

		started := time.Now()
		res, err := fetch(t.Context(), version)
		require.NoError(t, err)
		assert.Nil(t, res.Msg.Task)
		assert.Equal(t, version, res.Msg.TasksVersion)
		assert.Less(t, time.Since(started), time.Second,
			"a disabled wait must not hold the request at all")
	})

	t.Run("holds the request when there is no work, then answers", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, 300*time.Millisecond)()

		started := time.Now()
		res, err := fetch(t.Context(), version)
		require.NoError(t, err)
		assert.Nil(t, res.Msg.Task)
		assert.Equal(t, version, res.Msg.TasksVersion)
		assert.GreaterOrEqual(t, time.Since(started), 300*time.Millisecond,
			"the request should have been held for the whole wait")
	})

	t.Run("re-queries when the tasks version moves", func(t *testing.T) {
		// A held request that is woken and finds nothing pickable goes back
		// to waiting, so what proves the wake-up is the version it answers
		// with: the one current when it last queried, not the one it was
		// given. Nothing in the fixtures is pickable by this runner, so a
		// task in the response is not what to assert on here - the real
		// claim path is unchanged and is exercised against a live runner.
		const wait = 1500 * time.Millisecond
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, wait)()

		type result struct {
			res *connect.Response[runnerv1.FetchTaskResponse]
			err error
		}
		done := make(chan result, 1)
		started := time.Now()
		go func() {
			res, err := fetch(t.Context(), version)
			done <- result{res: res, err: err}
		}()

		// Long enough that the request is parked in its wait rather than
		// still on its first query, so a pass here means the notification
		// did the work and not a race.
		time.Sleep(300 * time.Millisecond)
		require.NoError(t, actions_model.IncreaseTaskVersion(t.Context(), 0, 0))

		bumped, err := actions_model.GetTasksVersionByScope(t.Context(), 0, 0)
		require.NoError(t, err)
		require.Greater(t, bumped, version)

		select {
		case got := <-done:
			require.NoError(t, got.err)
			assert.Equal(t, bumped, got.res.Msg.TasksVersion,
				"the woken request should have re-read the version")
			assert.GreaterOrEqual(t, time.Since(started), wait,
				"finding no work, it should wait out the rest of its budget")
		case <-time.After(30 * time.Second):
			require.FailNow(t, "the held request never returned")
		}

		version = bumped
	})

	t.Run("stops re-querying after the query cap", func(t *testing.T) {
		// A minute of budget, so only the cap can end this.
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, time.Minute)()

		done := make(chan error, 1)
		started := time.Now()
		go func() {
			_, err := fetch(t.Context(), version)
			done <- err
		}()
		time.Sleep(300 * time.Millisecond)

		// One bump per query the hold is allowed, so it reaches the cap
		// rather than the deadline.
		for range maxFetchTaskQueries + 2 {
			require.NoError(t, actions_model.IncreaseTaskVersion(t.Context(), 0, 0))
			time.Sleep(10 * time.Millisecond)
		}

		select {
		case err := <-done:
			require.NoError(t, err)
			assert.Less(t, time.Since(started), 30*time.Second,
				"the cap should have ended the hold well before its deadline")
		case <-time.After(30 * time.Second):
			require.FailNow(t, "the query cap did not end the hold")
		}

		version, err = actions_model.GetTasksVersionByScope(t.Context(), 0, 0)
		require.NoError(t, err)
	})

	t.Run("gives up when the client does", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, time.Minute)()

		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 1)
		started := time.Now()
		go func() {
			_, err := fetch(ctx, version)
			errs <- err
		}()

		time.Sleep(200 * time.Millisecond)
		cancel()

		select {
		case err := <-errs:
			require.Error(t, err)
			assert.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
			assert.Less(t, time.Since(started), 30*time.Second)
		case <-time.After(30 * time.Second):
			require.FailNow(t, "a cancelled request was still held")
		}
	})

	t.Run("leaves no subscription behind", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, 50*time.Millisecond)()

		for range 5 {
			_, err := fetch(t.Context(), version)
			require.NoError(t, err)
		}
		// Nothing to assert against from here except that a leak would show
		// up as a growing wake cost; the registry's own test covers the
		// unsubscribe, and this exercises the defer on the real path.
	})
}

// onlineRunnerAt inserts a global runner that counts as online right now and
// sits at the given place in the order, so a test can put something ahead of
// the runner it is about to call FetchTask as.
func onlineRunnerAt(t *testing.T, name string, sortOrder int) *actions_model.ActionRunner {
	t.Helper()
	runner := &actions_model.ActionRunner{
		UUID:       fmt.Sprintf("00000000-0000-0000-0000-%012d", nextRunnerUUID.Add(1)),
		Name:       name,
		SortOrder:  sortOrder,
		LastOnline: timeutil.TimeStampNow(),
	}
	runner.GenerateToken()
	require.NoError(t, actions_model.CreateRunner(t.Context(), runner))
	return runner
}

var nextRunnerUUID atomic.Int64

func TestFetchTaskHeadStart(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	// None of the fixture runners has been online since 2024, so these three
	// are the whole field.
	onlineRunnerAt(t, "first", 0)
	onlineRunnerAt(t, "first-twin", 0)
	onlineRunnerAt(t, "second", 5)
	third := &actions_model.ActionRunner{SortOrder: 9, LastOnline: timeutil.TimeStampNow()}

	t.Run("a zero delay prefers nobody", func(t *testing.T) {
		// The one setting that arms the mechanism. Without it the runners
		// keep their numbers and nothing acts on them, so an instance that
		// has not asked for this behaves exactly as an unpatched one.
		defer test.MockVariableValue(&setting.Actions.FetchTaskPreferenceDelay, 0)()
		assert.Zero(t, fetchTaskHeadStart(t.Context(), third))
	})

	t.Run("one delay for each group ahead", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskPreferenceDelay, time.Second)()

		assert.Zero(t, fetchTaskHeadStart(t.Context(), &actions_model.ActionRunner{SortOrder: 0}),
			"the first group must never be delayed")
		assert.Equal(t, time.Second, fetchTaskHeadStart(t.Context(), &actions_model.ActionRunner{SortOrder: 5}),
			"two machines share order 0, and they are one group, not two")
		assert.Equal(t, 2*time.Second, fetchTaskHeadStart(t.Context(), third))
	})
}

func TestFetchTaskPreference(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	service := &Service{}
	runner := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{ID: 12345678})

	// One group ahead of the runner under test whenever it is given an order
	// above zero, and none when it is left at zero.
	onlineRunnerAt(t, "preferred", 0)

	fetch := func(ctx context.Context, knownVersion int64) (*connect.Response[runnerv1.FetchTaskResponse], error) {
		return service.FetchTask(
			context.WithValue(ctx, runnerCtxKey{}, runner),
			connect.NewRequest(&runnerv1.FetchTaskRequest{TasksVersion: knownVersion}),
		)
	}

	require.NoError(t, actions_model.IncreaseTaskVersion(t.Context(), 0, 0))
	version, err := actions_model.GetTasksVersionByScope(t.Context(), 0, 0)
	require.NoError(t, err)

	t.Run("a runner behind another yields before it claims", func(t *testing.T) {
		// The wait is off, so the whole of the elapsed time is the head
		// start and nothing else can account for it.
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, 0)()
		defer test.MockVariableValue(&setting.Actions.FetchTaskPreferenceDelay, 300*time.Millisecond)()
		defer test.MockVariableValue(&runner.SortOrder, 5)()

		started := time.Now()
		res, err := fetch(t.Context(), version)
		require.NoError(t, err)
		assert.Equal(t, version, res.Msg.TasksVersion)
		assert.GreaterOrEqual(t, time.Since(started), 300*time.Millisecond,
			"a runner behind another should have given it its head start")
	})

	t.Run("a runner in the first group claims at once", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, 0)()
		defer test.MockVariableValue(&setting.Actions.FetchTaskPreferenceDelay, 5*time.Second)()
		defer test.MockVariableValue(&runner.SortOrder, 0)()

		started := time.Now()
		_, err := fetch(t.Context(), version)
		require.NoError(t, err)
		assert.Less(t, time.Since(started), time.Second,
			"the first group must not pay the delay it imposes on the others")
	})

	t.Run("the head start comes out of the wait, never past it", func(t *testing.T) {
		// A delay far longer than the wait. The request must still answer on
		// the wait's own deadline, because that is what the runner's
		// fetch_timeout is set against.
		const wait = 400 * time.Millisecond
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, wait)()
		defer test.MockVariableValue(&setting.Actions.FetchTaskPreferenceDelay, 30*time.Second)()
		defer test.MockVariableValue(&runner.SortOrder, 5)()

		started := time.Now()
		_, err := fetch(t.Context(), version)
		require.NoError(t, err)
		elapsed := time.Since(started)
		assert.GreaterOrEqual(t, elapsed, wait)
		assert.Less(t, elapsed, 10*time.Second,
			"the delay must be capped by the wait budget, not added to it")
	})

	t.Run("gives up when the client does mid-yield", func(t *testing.T) {
		defer test.MockVariableValue(&setting.Actions.FetchTaskWaitTimeout, 0)()
		defer test.MockVariableValue(&setting.Actions.FetchTaskPreferenceDelay, time.Minute)()
		defer test.MockVariableValue(&runner.SortOrder, 5)()

		ctx, cancel := context.WithCancel(t.Context())
		errs := make(chan error, 1)
		started := time.Now()
		go func() {
			_, err := fetch(ctx, version)
			errs <- err
		}()

		time.Sleep(200 * time.Millisecond)
		cancel()

		select {
		case err := <-errs:
			require.Error(t, err)
			assert.Equal(t, connect.CodeCanceled, connect.CodeOf(err))
			assert.Less(t, time.Since(started), 30*time.Second)
		case <-time.After(30 * time.Second):
			require.FailNow(t, "a cancelled request was still yielding")
		}
	})
}
