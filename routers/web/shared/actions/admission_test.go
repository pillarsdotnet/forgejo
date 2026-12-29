// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestReadAdmissionState(t *testing.T) {
	t.Run("a gated runner with room", func(t *testing.T) {
		got := ReadAdmissionState([]string{"docker", "mem-1", "mem-2", "mem-16", "mem-9"})
		assert.True(t, got.Gated)
		assert.Equal(t, 16, got.CeilingGiB)
		assert.True(t, got.AcceptsUntagged)
	})

	t.Run("a gated runner that has withdrawn its ordinary labels", func(t *testing.T) {
		got := ReadAdmissionState([]string{"mem-1", "mem-2"})
		assert.True(t, got.Gated)
		assert.Equal(t, 2, got.CeilingGiB)
		assert.False(t, got.AcceptsUntagged, "no untagged work should be accepted")
	})

	t.Run("an ordinary runner is not reported as gated", func(t *testing.T) {
		got := ReadAdmissionState([]string{"docker", "ubuntu-latest", "homelab"})
		assert.False(t, got.Gated)
		assert.Equal(t, 0, got.CeilingGiB)
		assert.True(t, got.AcceptsUntagged)
	})

	t.Run("a label that merely looks like one is not a memory label", func(t *testing.T) {
		// "mem-ory" is somebody's label, not an appetite. Reading it as
		// one would report a runner as gated when it is not.
		got := ReadAdmissionState([]string{"mem-ory", "mem-0", "mem--3"})
		assert.False(t, got.Gated)
		assert.True(t, got.AcceptsUntagged)
	})

	t.Run("no labels at all", func(t *testing.T) {
		got := ReadAdmissionState(nil)
		assert.False(t, got.Gated)
		assert.False(t, got.AcceptsUntagged)
	})
}
