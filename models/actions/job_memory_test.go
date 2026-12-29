// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"testing"

	"forgejo.org/models/db"
	"forgejo.org/models/unittest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequirementGiB(t *testing.T) {
	gib := int64(1 << 30)

	// The 15% headroom exists because every observation is a lower
	// bound: memory.peak is polled and the cgroup vanishes with the
	// container, so a peak in the final interval is missed.
	assert.Equal(t, 2, RequirementGiB(gib), "1 GiB observed should ask for 2 with headroom")
	assert.Equal(t, 7, RequirementGiB(6*gib))
	assert.Equal(t, 1, RequirementGiB(1), "a tiny job still asks for at least 1")
	assert.Equal(t, 0, RequirementGiB(0), "no evidence is not a requirement of zero GiB")

	// A runaway job must not produce a requirement no runner can meet,
	// which would park it forever instead of failing honestly.
	assert.Equal(t, MemoryMaxGiB, RequirementGiB(10_000*gib))
}

func TestPercentile95(t *testing.T) {
	assert.Equal(t, int64(0), percentile95(nil))
	assert.Equal(t, int64(5), percentile95([]int64{5}))

	// Twenty values 1..20: round(0.95 * 19) = 18, so p95 is the 19th,
	// one below the top. The single largest sample is therefore NOT
	// what sets the requirement once there are twenty of them, which is
	// the point of a percentile rather than a maximum.
	twenty := make([]int64, 0, 20)
	for i := 1; i <= 20; i++ {
		twenty = append(twenty, int64(i))
	}
	assert.Equal(t, int64(19), percentile95(twenty))

	// With few samples it does fall on the maximum, so a job is sized
	// generously until it has history. That is the safe direction.
	assert.Equal(t, int64(9), percentile95([]int64{1, 9, 2}))
}

func TestHasExplicitMemoryLabel(t *testing.T) {
	assert.True(t, HasExplicitMemoryLabel([]string{"docker", "mem-12"}))
	assert.False(t, HasExplicitMemoryLabel([]string{"docker", "ubuntu-latest"}))
	// Not a size, so not an override: the learner should still apply.
	assert.False(t, HasExplicitMemoryLabel([]string{"mem-ory"}))
	assert.False(t, HasExplicitMemoryLabel([]string{"mem-0"}))
	assert.False(t, HasExplicitMemoryLabel(nil))
}

func TestRecordJobMemoryAndRequirement(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := db.DefaultContext
	const repoID, wf, job = 1, "build.yml", "compile"

	// Below the sample floor nothing is required: one run is an anecdote
	// and must not set scheduling policy.
	for i := 0; i < MemoryMinSamples-1; i++ {
		require.NoError(t, RecordJobMemory(ctx, repoID, wf, job, 3<<30))
	}
	assert.Equal(t, 0, GetJobRequirementGiB(ctx, repoID, wf, job),
		"a requirement was applied before there was enough evidence")

	require.NoError(t, RecordJobMemory(ctx, repoID, wf, job, 3<<30))
	assert.Equal(t, 4, GetJobRequirementGiB(ctx, repoID, wf, job),
		"3 GiB observed, plus headroom, should ask for 4")

	// An unmeasured job has no requirement at all.
	assert.Equal(t, 0, GetJobRequirementGiB(ctx, repoID, wf, "never-run"))

	// Nonsense is ignored rather than stored.
	require.NoError(t, RecordJobMemory(ctx, repoID, wf, job, 0))
	require.NoError(t, RecordJobMemory(ctx, repoID, "", job, 1<<30))
}

func TestEffectiveRunsOn(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := db.DefaultContext
	const repoID, wf = 1, "heavy.yml"

	for i := 0; i < MemoryMinSamples; i++ {
		require.NoError(t, RecordJobMemory(ctx, repoID, wf, "heavy", 9<<30))
	}

	t.Run("the learned requirement is added", func(t *testing.T) {
		job := &ActionRunJob{RepoID: repoID, Name: "heavy", RunsOn: []string{"docker"}}
		assert.Equal(t, []string{"docker", "mem-11"}, job.EffectiveRunsOn(ctx, wf))
	})

	t.Run("an explicit label in the workflow wins", func(t *testing.T) {
		job := &ActionRunJob{RepoID: repoID, Name: "heavy", RunsOn: []string{"docker", "mem-4"}}
		assert.Equal(t, []string{"docker", "mem-4"}, job.EffectiveRunsOn(ctx, wf),
			"the learner overrode a size a person set by hand")
	})

	t.Run("an unknown job is left exactly as it was", func(t *testing.T) {
		job := &ActionRunJob{RepoID: repoID, Name: "unknown", RunsOn: []string{"docker"}}
		assert.Equal(t, []string{"docker"}, job.EffectiveRunsOn(ctx, wf))
	})

	t.Run("no workflow means no requirement", func(t *testing.T) {
		// THIS IS THE TRAP THIS TEST EXISTS FOR. The first version read
		// the workflow from job.Run, which is xorm:"-" and nil wherever
		// the matcher runs, so every requirement was silently dropped.
		// An empty workflow id must therefore be a no-op rather than a
		// lookup against "".
		job := &ActionRunJob{RepoID: repoID, Name: "heavy", RunsOn: []string{"docker"}}
		assert.Equal(t, []string{"docker"}, job.EffectiveRunsOn(ctx, ""))
	})

	t.Run("matching requires the runner to advertise the room", func(t *testing.T) {
		job := &ActionRunJob{RepoID: repoID, Name: "heavy", RunsOn: []string{"docker"}}
		assert.False(t, job.ItRunsOnLearned(ctx, wf, []string{"docker"}),
			"a runner with no room was given a job that needs 11 GiB")
		assert.True(t, job.ItRunsOnLearned(ctx, wf, []string{"docker", "mem-11"}))
	})
}
