// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package integration

import (
	"net/http"
	"testing"

	actions_model "forgejo.org/models/actions"
	"forgejo.org/models/unittest"
	"forgejo.org/tests"

	"github.com/stretchr/testify/assert"
)

// TestAdminRunnerDetailsAdmission renders the runner detail page for a
// runner whose labels declare an appetite, and for one whose labels do
// not. It exists because the admission block is derived in the template:
// a missing locale key or a renamed field is invisible to the compiler
// and shows up only when somebody opens the page.
func TestAdminRunnerDetailsAdmission(t *testing.T) {
	defer tests.PrepareTestEnv(t)()

	runner := unittest.AssertExistsAndLoadBean(t, &actions_model.ActionRunner{ID: 12345678})
	session := loginUser(t, "user1")

	t.Run("an ordinary runner shows no admission block", func(t *testing.T) {
		req := NewRequest(t, "GET", "/admin/actions/runners/12345678")
		resp := session.MakeRequest(t, req, http.StatusOK)
		assert.NotContains(t, resp.Body.String(), "Accepting jobs that need up to")
	})

	t.Run("a gated runner shows its ceiling", func(t *testing.T) {
		runner.AgentLabels = []string{"docker", "mem-1", "mem-2", "mem-12"}
		err := actions_model.UpdateRunner(t.Context(), runner, "agent_labels")
		assert.NoError(t, err)

		req := NewRequest(t, "GET", "/admin/actions/runners/12345678")
		resp := session.MakeRequest(t, req, http.StatusOK)
		body := resp.Body.String()
		assert.Contains(t, body, "Accepting jobs that need up to 12 GiB")
		assert.Contains(t, body, "Still accepting jobs that declare no memory requirement.")
	})

	t.Run("a runner with its ordinary labels withdrawn says so", func(t *testing.T) {
		runner.AgentLabels = []string{"mem-1", "mem-2"}
		err := actions_model.UpdateRunner(t.Context(), runner, "agent_labels")
		assert.NoError(t, err)

		req := NewRequest(t, "GET", "/admin/actions/runners/12345678")
		resp := session.MakeRequest(t, req, http.StatusOK)
		body := resp.Body.String()
		assert.Contains(t, body, "Accepting jobs that need up to 2 GiB")
		assert.Contains(t, body, "Not accepting jobs that declare no memory requirement")
	})
}
