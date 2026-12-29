// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"context"
	"strconv"
	"strings"

	"forgejo.org/models/db"
	"forgejo.org/modules/container"
	"forgejo.org/modules/log"
	"forgejo.org/modules/util"
)

// MemoryLabelPrefix is how a job names the memory it needs, and how a
// runner advertises what it can currently afford.
const MemoryLabelPrefix = "mem-"

// HasExplicitMemoryLabel reports whether the workflow itself names a
// size. AN EXPLICIT LABEL ALWAYS WINS: it is the only way for a person to
// correct the learner, and the only way to size a job that has never run.
func HasExplicitMemoryLabel(runsOn []string) bool {
	for _, label := range runsOn {
		rest, found := strings.CutPrefix(label, MemoryLabelPrefix)
		if !found {
			continue
		}
		if n, err := strconv.Atoi(rest); err == nil && n > 0 {
			return true
		}
	}
	return false
}

// EffectiveRunsOn is what a job really requires of a runner: its own
// runs-on, plus the learned memory requirement when it has one and has
// not declared its own.
//
// THE WORKFLOW IS PASSED IN, NOT READ FROM job.Run, which is `xorm:"-"`
// and therefore nil everywhere the matcher runs: GetAvailableJobsForRunner
// joins action_run for its conditions but selects only the job. Reading
// it here would have compiled, run, and silently never applied a single
// requirement.
//
// The requirement is applied at match time rather than written into the
// workflow, because the forge cannot edit the repository and should not
// try. The effect is the same and it stays reversible: delete the profile
// row and the job matches exactly as it did.
func (job *ActionRunJob) EffectiveRunsOn(ctx context.Context, workflowID string) []string {
	if len(job.RunsOn) == 0 || workflowID == "" || HasExplicitMemoryLabel(job.RunsOn) {
		return job.RunsOn
	}
	gib := GetJobRequirementGiB(ctx, job.RepoID, workflowID, job.Name)
	if gib <= 0 {
		return job.RunsOn
	}
	return append(append([]string{}, job.RunsOn...), MemoryLabelPrefix+strconv.Itoa(gib))
}

// ItRunsOnLearned is ItRunsOn with the learned requirement applied.
func (job *ActionRunJob) ItRunsOnLearned(ctx context.Context, workflowID string, labels []string) bool {
	required := job.EffectiveRunsOn(ctx, workflowID)
	if len(labels) == 0 || len(required) == 0 {
		return false
	}
	labelSet := make(container.Set[string])
	labelSet.AddMultiple(labels...)
	return labelSet.IsSubset(required)
}

// WorkflowIDsForJobs reads the workflow each job belongs to, in one
// query, so the matcher does not issue one per candidate job.
func WorkflowIDsForJobs(ctx context.Context, jobs []*ActionRunJob) map[int64]string {
	runIDs := make([]int64, 0, len(jobs))
	seen := make(container.Set[int64])
	for _, job := range jobs {
		if !seen.Contains(job.RunID) {
			seen.Add(job.RunID)
			runIDs = append(runIDs, job.RunID)
		}
	}
	out := make(map[int64]string, len(runIDs))
	if len(runIDs) == 0 {
		return out
	}
	var runs []ActionRun
	if err := db.GetEngine(ctx).In("id", runIDs).Cols("id", "workflow_id").Find(&runs); err != nil {
		// A failure here means no requirement is applied, which is the
		// safe direction: jobs match as they did before.
		log.Error("reading workflow ids for %d runs: %v", len(runIDs), err)
		return out
	}
	for _, run := range runs {
		out[run.ID] = run.WorkflowID
	}
	return out
}

// JobIdentityForTask reports the job a task ran, and the workflow that
// job belongs to.
func JobIdentityForTask(ctx context.Context, task *ActionTask) (*ActionRunJob, string, error) {
	job := &ActionRunJob{}
	has, err := db.GetEngine(ctx).ID(task.JobID).Get(job)
	if err != nil {
		return nil, "", err
	}
	if !has {
		return nil, "", util.ErrNotExist
	}
	run := &ActionRun{}
	has, err = db.GetEngine(ctx).ID(job.RunID).Cols("id", "workflow_id").Get(run)
	if err != nil {
		return nil, "", err
	}
	if !has {
		return nil, "", util.ErrNotExist
	}
	return job, run.WorkflowID, nil
}
