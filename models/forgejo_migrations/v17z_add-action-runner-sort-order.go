// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package forgejo_migrations

import (
	"code.forgejo.org/xorm/xorm"
)

// THE "z" IN THE FILENAME IS THIS FORK'S, not a Forgejo development cycle.
// Migrations here are identified by their filename and ordered by
// strings.Compare, so a fork migration parked at the end of a cycle's letters
// sorts after every upstream v17 migration and cannot collide with one
// added later in the cycle. Nothing central lists them, so this file is the
// whole change and a rebase onto a new release does not touch it.
//
// The cost is the usual one for a schema a release does not know about:
// forgejo_migrations.Migrate refuses to start against a database holding a
// migration it cannot find, so an instance migrated by this fork will not
// run an unpatched Forgejo until the row is deleted:
//
//	DELETE FROM forgejo_migration WHERE id = 'v17z_add-action-runner-sort-order';
//
// The column it leaves behind is harmless - an unpatched Forgejo never reads
// it - so that one statement is the entire way back.
func init() {
	registerMigration(&Migration{
		Description: "add sort_order to action_runner",
		Upgrade:     addActionRunnerSortOrder,
	})
}

func addActionRunnerSortOrder(x *xorm.Engine) error {
	type ActionRunner struct {
		SortOrder int `xorm:"sort_order NOT NULL DEFAULT 0"`
	}
	// DEFAULT 0 is what makes this safe to apply to a live instance: every
	// existing runner lands on the same rung, which is the same as no
	// preference at all, so dispatch behaves exactly as it did until an
	// admin gives one of them a different number.
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(ActionRunner))
	return err
}
