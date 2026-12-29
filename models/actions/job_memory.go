// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

// Learned memory requirements for Actions jobs.
//
// A runner reports the peak memory a finished job reached. This keeps a
// window of those observations per job and derives the size the job
// should be scheduled against, which the matcher then requires of a
// runner as a label. Nothing in the repository changes: the requirement
// is applied when a job is matched, because the forge cannot edit the
// workflow file and should not try.

package actions

import (
	"context"
	"math"
	"sort"

	"forgejo.org/models/db"
	"forgejo.org/modules/timeutil"
)

const (
	// MemoryWindow is how many recent observations a requirement is
	// derived from. A WINDOW RATHER THAN ALL TIME so one outlier cannot
	// pin a job forever and a job whose appetite grows can move up.
	MemoryWindow = 50

	// MemoryMinSamples is how many observations are needed before the
	// requirement is applied at all. Below it the job is left alone and
	// treated as unmeasured, because a single run is an anecdote and
	// would otherwise set scheduling policy.
	MemoryMinSamples = 5

	// MemoryHeadroom multiplies the observed p95.
	//
	// EVERY OBSERVATION IS A LOWER BOUND. memory.peak is read by polling
	// and the cgroup vanishes with the container, so a peak reached in
	// the final interval is missed. Using the raw figure would schedule
	// jobs into slightly less than they need, and the failure mode is an
	// OOM kill rather than a slow job.
	MemoryHeadroom = 1.15

	// MemoryMaxGiB caps what can ever be required, so a runaway job
	// cannot produce a requirement no runner can satisfy, which would
	// park it forever instead of failing honestly.
	MemoryMaxGiB = 64
)

// ActionJobMemory is one observation: what a finished job actually used.
type ActionJobMemory struct {
	ID         int64              `xorm:"pk autoincr"`
	RepoID     int64              `xorm:"INDEX NOT NULL"`
	WorkflowID string             `xorm:"VARCHAR(255) NOT NULL"`
	JobName    string             `xorm:"VARCHAR(255) NOT NULL"`
	PeakBytes  int64              `xorm:"NOT NULL"`
	Created    timeutil.TimeStamp `xorm:"INDEX NOT NULL created"`
}

// ActionJobProfile is what those observations say the job needs.
type ActionJobProfile struct {
	ID          int64              `xorm:"pk autoincr"`
	RepoID      int64              `xorm:"UNIQUE(job) NOT NULL"`
	WorkflowID  string             `xorm:"VARCHAR(255) UNIQUE(job) NOT NULL"`
	JobName     string             `xorm:"VARCHAR(255) UNIQUE(job) NOT NULL"`
	P95Bytes    int64              `xorm:"NOT NULL"`
	RequiredGiB int                `xorm:"NOT NULL"`
	SampleCount int                `xorm:"NOT NULL"`
	Updated     timeutil.TimeStamp `xorm:"NOT NULL updated"`
}

func init() {
	db.RegisterModel(new(ActionJobMemory))
	db.RegisterModel(new(ActionJobProfile))
}

// RequirementGiB turns a peak into the gibibytes a job should be given.
func RequirementGiB(p95Bytes int64) int {
	if p95Bytes <= 0 {
		return 0
	}
	gib := math.Ceil(float64(p95Bytes) * MemoryHeadroom / float64(1<<30))
	if gib < 1 {
		gib = 1
	}
	if gib > MemoryMaxGiB {
		gib = MemoryMaxGiB
	}
	return int(gib)
}

// percentile95 picks the p95 of a sorted-in-place copy.
func percentile95(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	sorted := make([]int64, len(values))
	copy(sorted, values)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	idx := int(math.Round(0.95 * float64(len(sorted)-1)))
	return sorted[idx]
}

// RecordJobMemory stores one observation and rederives the requirement.
//
// THE CALLER MUST ONLY PASS SUCCESSFUL JOBS. Measured on this estate
// 2026-12-29, including the others is wrong in both directions: a job
// that died early never reached the part that allocates and drags the
// figure down (a build's p95 fell from 11.80 GiB to 8.85), while a job
// the limit killed reports a peak equal to the limit and pins the figure
// at the ceiling (publish's p95 rose from 5.55 GiB to 12.00).
func RecordJobMemory(ctx context.Context, repoID int64, workflowID, jobName string, peakBytes int64) error {
	if peakBytes <= 0 || workflowID == "" || jobName == "" {
		return nil
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		if err := db.Insert(ctx, &ActionJobMemory{
			RepoID:     repoID,
			WorkflowID: workflowID,
			JobName:    jobName,
			PeakBytes:  peakBytes,
		}); err != nil {
			return err
		}

		var recent []ActionJobMemory
		if err := db.GetEngine(ctx).
			Where("repo_id = ? AND workflow_id = ? AND job_name = ?", repoID, workflowID, jobName).
			Desc("id").Limit(MemoryWindow).Find(&recent); err != nil {
			return err
		}

		peaks := make([]int64, 0, len(recent))
		for _, r := range recent {
			peaks = append(peaks, r.PeakBytes)
		}
		p95 := percentile95(peaks)

		profile := &ActionJobProfile{
			RepoID:      repoID,
			WorkflowID:  workflowID,
			JobName:     jobName,
			P95Bytes:    p95,
			RequiredGiB: RequirementGiB(p95),
			SampleCount: len(peaks),
		}

		existing := &ActionJobProfile{}
		has, err := db.GetEngine(ctx).
			Where("repo_id = ? AND workflow_id = ? AND job_name = ?", repoID, workflowID, jobName).
			Get(existing)
		if err != nil {
			return err
		}
		if !has {
			return db.Insert(ctx, profile)
		}
		profile.ID = existing.ID
		_, err = db.GetEngine(ctx).ID(existing.ID).
			Cols("p95_bytes", "required_gib", "sample_count", "updated").
			Update(profile)
		return err
	})
}

// GetJobRequirementGiB reports the learned requirement for a job, or 0
// when there is not enough evidence to have one.
func GetJobRequirementGiB(ctx context.Context, repoID int64, workflowID, jobName string) int {
	profile := &ActionJobProfile{}
	has, err := db.GetEngine(ctx).
		Where("repo_id = ? AND workflow_id = ? AND job_name = ?", repoID, workflowID, jobName).
		Get(profile)
	if err != nil || !has || profile.SampleCount < MemoryMinSamples {
		return 0
	}
	return profile.RequiredGiB
}

// PruneJobMemory drops observations outside the window, so the tables do
// not grow without bound. Keeping exactly the window means the stored
// rows are the ones a rederivation would use.
func PruneJobMemory(ctx context.Context, repoID int64, workflowID, jobName string) error {
	var keep []int64
	if err := db.GetEngine(ctx).Table("action_job_memory").
		Where("repo_id = ? AND workflow_id = ? AND job_name = ?", repoID, workflowID, jobName).
		Desc("id").Limit(MemoryWindow).Cols("id").Find(&keep); err != nil {
		return err
	}
	if len(keep) < MemoryWindow {
		return nil
	}
	_, err := db.GetEngine(ctx).
		Where("repo_id = ? AND workflow_id = ? AND job_name = ? AND id < ?",
			repoID, workflowID, jobName, keep[len(keep)-1]).
		Delete(&ActionJobMemory{})
	return err
}
