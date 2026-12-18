// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waited is how long a test is willing to wait for a notification that should
// already be on its way. Generous against taskWakeDelay, because a loaded
// test machine is not a fair timer.
const waited = 5 * time.Second

func requireWoken(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(waited):
		require.FailNow(t, "no notification arrived")
	}
}

func requireNotWoken(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
		require.FailNow(t, "a notification arrived that should not have")
	case <-time.After(10 * taskWakeDelay):
	}
}

func TestSubscribeTasksVersion(t *testing.T) {
	t.Run("the scopes IncreaseTaskVersion writes are the scopes woken", func(t *testing.T) {
		global, unsubGlobal := SubscribeTasksVersion(0, 0)
		defer unsubGlobal()
		owner, unsubOwner := SubscribeTasksVersion(42, 0)
		defer unsubOwner()
		repo, unsubRepo := SubscribeTasksVersion(0, 99)
		defer unsubRepo()
		otherOwner, unsubOther := SubscribeTasksVersion(43, 0)
		defer unsubOther()

		notifyTasksVersion(42, 99)

		requireWoken(t, global)
		requireWoken(t, owner)
		requireWoken(t, repo)
		// A runner scoped to another organisation is not woken by this job,
		// or every runner on the instance wakes for every job.
		requireNotWoken(t, otherOwner)
	})

	t.Run("a global job wakes only the global scope", func(t *testing.T) {
		global, unsubGlobal := SubscribeTasksVersion(0, 0)
		defer unsubGlobal()
		owner, unsubOwner := SubscribeTasksVersion(42, 0)
		defer unsubOwner()

		notifyTasksVersion(0, 0)

		requireWoken(t, global)
		requireNotWoken(t, owner)
	})

	t.Run("unsubscribing stops the notifications and the map entry", func(t *testing.T) {
		ch, unsubscribe := SubscribeTasksVersion(0, 7)
		unsubscribe()

		tasksVersionWaiters.Lock()
		_, present := tasksVersionWaiters.scopes[tasksVersionScope{repoID: 7}]
		tasksVersionWaiters.Unlock()
		assert.False(t, present, "the scope should be dropped once its last waiter leaves")

		notifyTasksVersion(0, 7)
		requireNotWoken(t, ch)

		// Idempotent: a caller that unsubscribes twice must not panic, since
		// FetchTask unsubscribes from a defer on every path.
		unsubscribe()
	})

	t.Run("every waiter on a scope is woken", func(t *testing.T) {
		first, unsubFirst := SubscribeTasksVersion(0, 11)
		defer unsubFirst()
		second, unsubSecond := SubscribeTasksVersion(0, 11)
		defer unsubSecond()

		notifyTasksVersion(0, 11)

		requireWoken(t, first)
		requireWoken(t, second)
	})

	t.Run("notifying with nobody waiting does not block", func(t *testing.T) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			notifyTasksVersion(1, 2)
			wakeTasksVersion([]tasksVersionScope{{}})
		}()
		select {
		case <-done:
		case <-time.After(waited):
			require.FailNow(t, "notifying blocked with no subscriber")
		}
	})

	t.Run("survives concurrent subscribers, publishers and leavers", func(t *testing.T) {
		// The registry is one mutex over one map, so this is a stress test
		// rather than a proof; run it under -race where the kernel allows
		// the race detector to map its shadow memory.
		const workers = 32

		var wg sync.WaitGroup
		for worker := range workers {
			wg.Add(3)

			go func() {
				defer wg.Done()
				for round := range 50 {
					ch, unsubscribe := SubscribeTasksVersion(int64(worker), int64(round))
					select {
					case <-ch:
					default:
					}
					unsubscribe()
				}
			}()

			go func() {
				defer wg.Done()
				for round := range 50 {
					notifyTasksVersion(int64(worker), int64(round))
				}
			}()

			go func() {
				defer wg.Done()
				for round := range 50 {
					wakeTasksVersion([]tasksVersionScope{
						{},
						{ownerID: int64(worker)},
						{repoID: int64(round)},
					})
				}
			}()
		}

		done := make(chan struct{})
		go func() {
			wg.Wait()
			close(done)
		}()

		select {
		case <-done:
		case <-time.After(30 * time.Second):
			require.FailNow(t, "the registry deadlocked under concurrent use")
		}

		// Every subscriber above unsubscribed, so the registry must be empty
		// again: a leak here is a goroutine's worth of wake-up work paid on
		// every job for the lifetime of the process.
		time.Sleep(4 * taskWakeDelay) // let the delayed notifications land
		tasksVersionWaiters.Lock()
		remaining := len(tasksVersionWaiters.scopes)
		tasksVersionWaiters.Unlock()
		assert.Zero(t, remaining, "subscriptions leaked")
	})

	t.Run("a second notification is coalesced rather than queued", func(t *testing.T) {
		ch, unsubscribe := SubscribeTasksVersion(0, 13)
		defer unsubscribe()

		scope := []tasksVersionScope{{repoID: 13}}
		wakeTasksVersion(scope)
		wakeTasksVersion(scope)

		requireWoken(t, ch)
		// One wake-up, not two: the subscriber re-queries the database when
		// it reads one, so a second would only buy an identical query.
		requireNotWoken(t, ch)
	})
}
