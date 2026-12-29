// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"code.forgejo.org/xorm/xorm"
)

// THE "z" IN THE FILENAME IS THIS FORK'S, following the convention set by
// v17z_add-action-runner-sort-order: migrations here are ordered by
// filename, so a fork migration parked at the end of a cycle's letters
// cannot collide with an upstream one added later.
//
// Both tables are new, so nothing existing is touched and an unpatched
// Forgejo simply never reads them. The way back is the usual one:
//
//	DELETE FROM forgejo_migration WHERE id = 'v17z_add-action-job-memory';
//
// and the two tables can then be dropped at leisure, or left: they cost
// nothing to an instance that does not know about them.
func init() {
	registerMigration(&Migration{
		Description: "add action_job_memory and action_job_profile",
		Upgrade:     addActionJobMemory,
	})
}

func addActionJobMemory(x *xorm.Engine) error {
	// One row per finished job, the raw observation.
	type ActionJobMemory struct {
		ID         int64  `xorm:"pk autoincr"`
		RepoID     int64  `xorm:"INDEX NOT NULL"`
		WorkflowID string `xorm:"VARCHAR(255) NOT NULL"`
		JobName    string `xorm:"VARCHAR(255) NOT NULL"`
		PeakBytes  int64  `xorm:"NOT NULL"`
		Created    int64  `xorm:"INDEX NOT NULL"`
	}
	// The requirement derived from them, one row per distinct job.
	type ActionJobProfile struct {
		ID          int64  `xorm:"pk autoincr"`
		RepoID      int64  `xorm:"UNIQUE(job) NOT NULL"`
		WorkflowID  string `xorm:"VARCHAR(255) UNIQUE(job) NOT NULL"`
		JobName     string `xorm:"VARCHAR(255) UNIQUE(job) NOT NULL"`
		P95Bytes    int64  `xorm:"NOT NULL"`
		RequiredGiB int    `xorm:"NOT NULL"`
		SampleCount int    `xorm:"NOT NULL"`
		Updated     int64  `xorm:"NOT NULL"`
	}
	return x.Sync(new(ActionJobMemory), new(ActionJobProfile))
}
