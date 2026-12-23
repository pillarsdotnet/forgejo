// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"testing"

	"forgejo.org/models/db"
	"forgejo.org/models/unittest"
	"forgejo.org/modules/container"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestActionJobList_GetJobIDs(t *testing.T) {
	jobs := ActionJobList{
		&ActionRunJob{JobNamespace: "ns1", JobID: "job 1"},
		&ActionRunJob{JobNamespace: "ns1", JobID: "job 2"},
		&ActionRunJob{JobNamespace: "ns2", JobID: "job 1"},
		&ActionRunJob{JobNamespace: "ns2", JobID: "job 2"},
	}

	assert.Equal(t, container.SetOf(
		NamespacedJobIdentifier{Namespace: "ns1", Identifier: "job 2"},
		NamespacedJobIdentifier{Namespace: "ns1", Identifier: "job 1"},
		NamespacedJobIdentifier{Namespace: "ns2", Identifier: "job 2"},
		NamespacedJobIdentifier{Namespace: "ns2", Identifier: "job 1"},
	), jobs.GetJobIDs())
}

// TestFindRunJobOptions_StoppedSince pins the two things the instance-wide job
// view depends on and that nothing else in this file would catch: the bound is
// EXCLUSIVE, and the field is ANDed with Statuses like every other one rather
// than ORed with it.
//
// Every fixture job stops at the same second, 1683636626, which makes the
// boundary easy to state: one second earlier returns all of them and the exact
// second returns none. A later fixture that stops at a different time will not
// break this -- the assertions are on membership, not on a count.
func TestFindRunJobOptions_StoppedSince(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())

	const fixtureStopped = 1683636626

	t.Run("one second before the boundary returns the job", func(t *testing.T) {
		jobs, err := db.Find[ActionRunJob](t.Context(), FindRunJobOptions{
			ListOptions:  db.ListOptions{ListAll: true},
			StoppedSince: fixtureStopped - 1,
		})
		require.NoError(t, err)
		assert.Contains(t, jobIDsOf(jobs), int64(192))
	})

	t.Run("the boundary itself is excluded", func(t *testing.T) {
		jobs, err := db.Find[ActionRunJob](t.Context(), FindRunJobOptions{
			ListOptions:  db.ListOptions{ListAll: true},
			StoppedSince: fixtureStopped,
		})
		require.NoError(t, err)
		assert.NotContains(t, jobIDsOf(jobs), int64(192))
	})

	t.Run("it narrows Statuses rather than widening them", func(t *testing.T) {
		jobs, err := db.Find[ActionRunJob](t.Context(), FindRunJobOptions{
			ListOptions:  db.ListOptions{ListAll: true},
			StoppedSince: fixtureStopped - 1,
			Statuses:     []Status{StatusFailure},
		})
		require.NoError(t, err)
		ids := jobIDsOf(jobs)
		assert.Contains(t, ids, int64(197))
		// 192 is a successful job that stopped at the same second. An OR would
		// return it; an AND does not, and the view relies on the AND.
		assert.NotContains(t, ids, int64(192))
		for _, job := range jobs {
			assert.Equal(t, StatusFailure, job.Status)
		}
	})

	t.Run("zero leaves the query alone", func(t *testing.T) {
		all, err := db.Find[ActionRunJob](t.Context(), FindRunJobOptions{
			ListOptions: db.ListOptions{ListAll: true},
		})
		require.NoError(t, err)
		unset, err := db.Find[ActionRunJob](t.Context(), FindRunJobOptions{
			ListOptions:  db.ListOptions{ListAll: true},
			StoppedSince: 0,
		})
		require.NoError(t, err)
		assert.Equal(t, jobIDsOf(all), jobIDsOf(unset))
	})
}

func jobIDsOf(jobs []*ActionRunJob) []int64 {
	ids := make([]int64, 0, len(jobs))
	for _, job := range jobs {
		ids = append(ids, job.ID)
	}
	return ids
}
