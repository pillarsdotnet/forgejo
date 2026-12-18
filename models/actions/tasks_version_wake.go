// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"sync"
	"time"
)

// taskWakeDelay is how long a notification is held back before delivery.
//
// IncreaseTaskVersion runs inside a transaction and models/db offers no
// commit hook to hang this off, so a notification delivered the instant the
// counter moves can reach a waiter before the rows it is about are visible to
// another transaction. The waiter would query, find nothing, and go back to
// sleep having spent its wake-up.
//
// Delivering a few milliseconds late closes that window without making the
// notification load-bearing. Nothing here is required for correctness: a
// waiter woken too early waits again, and a waiter never woken at all returns
// when its own deadline expires, which is what an unpatched Forgejo does on
// every poll.
const taskWakeDelay = 50 * time.Millisecond

// tasksVersionScope identifies one row of action_tasks_version: global
// (0, 0), an owner (ownerID, 0), or a repository (0, repoID). It is the key a
// runner polls on, so it is the key a runner waits on.
type tasksVersionScope struct {
	ownerID int64
	repoID  int64
}

var tasksVersionWaiters = struct {
	sync.Mutex
	scopes map[tasksVersionScope]map[chan struct{}]struct{}
}{
	scopes: make(map[tasksVersionScope]map[chan struct{}]struct{}),
}

// SubscribeTasksVersion returns a channel that receives a value when the
// version for this scope may have moved, and a function that unsubscribes it.
// The caller must call that function.
//
// Subscribe BEFORE querying the version, not after. A subscription taken
// afterwards misses anything that happened in between, which is the one way
// this mechanism can lose a job for as long as a whole wait.
//
// The channel is buffered and sent to without blocking, so a notification
// arriving while the subscriber is busy is coalesced rather than lost, and a
// subscriber that has stopped reading cannot stall whoever is publishing.
func SubscribeTasksVersion(ownerID, repoID int64) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	scope := tasksVersionScope{ownerID: ownerID, repoID: repoID}

	tasksVersionWaiters.Lock()
	defer tasksVersionWaiters.Unlock()

	if tasksVersionWaiters.scopes[scope] == nil {
		tasksVersionWaiters.scopes[scope] = make(map[chan struct{}]struct{})
	}
	tasksVersionWaiters.scopes[scope][ch] = struct{}{}

	return ch, func() {
		tasksVersionWaiters.Lock()
		defer tasksVersionWaiters.Unlock()

		chans, ok := tasksVersionWaiters.scopes[scope]
		if !ok {
			return
		}
		delete(chans, ch)
		if len(chans) == 0 {
			// Dropped rather than left empty, so an instance with many
			// short-lived repository runners does not accumulate a map entry
			// per repository for the lifetime of the process.
			delete(tasksVersionWaiters.scopes, scope)
		}
	}
}

// notifyTasksVersion wakes the runners waiting on the scopes that
// IncreaseTaskVersion just moved - exactly the rows it writes, in the same
// order of precedence. A change to one must be a change to the other.
func notifyTasksVersion(ownerID, repoID int64) {
	scopes := make([]tasksVersionScope, 0, 3)
	scopes = append(scopes, tasksVersionScope{})
	if ownerID > 0 {
		scopes = append(scopes, tasksVersionScope{ownerID: ownerID})
	}
	if repoID > 0 {
		scopes = append(scopes, tasksVersionScope{repoID: repoID})
	}

	time.AfterFunc(taskWakeDelay, func() {
		wakeTasksVersion(scopes)
	})
}

func wakeTasksVersion(scopes []tasksVersionScope) {
	tasksVersionWaiters.Lock()
	defer tasksVersionWaiters.Unlock()

	for _, scope := range scopes {
		for ch := range tasksVersionWaiters.scopes[scope] {
			select {
			case ch <- struct{}{}:
			default:
				// One pending wake-up is as good as two: the subscriber
				// re-queries the database when it reads this, so a second
				// value would only buy it a second identical query.
			}
		}
	}
}
