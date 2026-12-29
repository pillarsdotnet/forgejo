// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

package actions

import (
	"sort"
	"strconv"
	"strings"
)

// admissionLabelPrefix is the prefix a runner uses to advertise how much
// memory it can currently afford to commit to one job.
const admissionLabelPrefix = "mem-"

// AdmissionState is what a runner's labels say about its present room.
//
// NOTHING HERE IS REPORTED BY THE RUNNER DIRECTLY. It is read back out of
// the labels the runner already declares, which is why it costs no change
// to the shared protocol: a runner that advertises mem-1 through mem-12
// has thereby said it can afford twelve gibibytes, and one that has
// stopped advertising its ordinary labels has said it will take no more
// work whose appetite is unknown.
//
// So this is a VIEW of a live decision rather than a stored setting, and
// it is the feedback loop for tuning the numbers that Ansible sets: a
// reserve that is too high shows up here as a ceiling far below the
// machine's size.
type AdmissionState struct {
	// Gated is true when the runner advertises any memory label at all.
	Gated bool
	// CeilingGiB is the largest job it currently says it can take.
	CeilingGiB int
	// AcceptsUntagged is true while it still offers a label a job with no
	// declared appetite can match.
	AcceptsUntagged bool
}

// ReadAdmissionState interprets a runner's declared labels.
func ReadAdmissionState(labels []string) AdmissionState {
	var state AdmissionState
	var sizes []int

	for _, label := range labels {
		rest, found := strings.CutPrefix(label, admissionLabelPrefix)
		if !found {
			// Any label that is not a memory label is one an untagged job
			// could match, so its presence is what "still taking
			// unmeasured work" means.
			state.AcceptsUntagged = true
			continue
		}
		size, err := strconv.Atoi(rest)
		if err != nil || size <= 0 {
			// Not a memory label after all, just something that starts
			// the same way. Treat it as an ordinary label rather than
			// discarding it, so a runner is never reported as gated on
			// the strength of a name that merely looks like one.
			state.AcceptsUntagged = true
			continue
		}
		sizes = append(sizes, size)
	}

	if len(sizes) == 0 {
		return state
	}
	sort.Ints(sizes)
	state.Gated = true
	state.CeilingGiB = sizes[len(sizes)-1]
	return state
}
