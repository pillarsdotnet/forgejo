// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"strings"
	"testing"

	"forgejo.org/routers/api/actions/runner"

	"github.com/stretchr/testify/assert"
)

// The memory route is registered inside a group already mounted at
// /api/actions, so its own constant must NOT repeat that prefix. Spelling it
// twice registers the handler at /api/actions/api/actions/runner-memory,
// while the sensible URL answers 404 -- with no startup error and nothing
// else unhealthy. The collector then logs one 404 per finished job and every
// measurement is dropped, which is how this shipped once.
//
// This asserts the constant rather than mounting the real router, because
// Routes() reaches into OIDC setup that a unit test has no settings for. It
// is a weaker test than asking the router, and it is still enough: the fault
// was in the constant, and the constant is what a future edit would get
// wrong the same way.
func TestMemoryRoutePathIsRelativeToItsGroup(t *testing.T) {
	assert.Equal(t, "/runner-memory", runner.MemoryRoutePath)

	assert.True(t, strings.HasPrefix(runner.MemoryRoutePath, "/"),
		"a route path registered on a group starts with a slash")

	assert.NotContains(t, runner.MemoryRoutePath, "/api/actions",
		"the group is already mounted at /api/actions; repeating it here "+
			"registers the handler one level too deep and the URL runners "+
			"actually post to returns 404")
}
