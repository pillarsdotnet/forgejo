// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: GPL-3.0-or-later

// Peak-memory reporting from a runner.
//
// A PLAIN REST ROUTE RATHER THAN AN RPC, because the request and reply
// messages live in the shared actions-proto module: adding a field there
// means forking a module every runner and forge in the project depends
// on, to carry one integer. This reuses the RPC's own authentication -
// the same two headers, the same constant-time comparison - so a runner
// proves who it is exactly as it does everywhere else.

package runner

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	actions_model "forgejo.org/models/actions"
	auth_model "forgejo.org/models/auth"
	"forgejo.org/modules/log"
	"forgejo.org/modules/util"
)

// MemoryRoutePath is where a runner posts what a finished job used.
//
// RELATIVE TO THE GROUP, which is already mounted at /api/actions, so the
// full URL a runner posts to is /api/actions/runner-memory. Spelling the
// prefix again here registered the handler at
// /api/actions/api/actions/runner-memory, and the symptom was not a startup
// error but a plain 404 at the sensible URL while the forge was otherwise
// healthy -- the collector logged "HTTP Error 404: Not Found" once per
// finished job and every measurement was silently dropped. The doubled path
// answered 401, which is how it was found.
const MemoryRoutePath = "/runner-memory"

// maxMemoryBody bounds the request, which carries two numbers.
const maxMemoryBody = 1 << 12

type memoryReport struct {
	TaskID    int64 `json:"task_id"`
	PeakBytes int64 `json:"peak_bytes"`
}

// ReportJobMemory records the peak memory a finished job reached.
//
// IT LEARNS ONLY FROM SUCCESSFUL JOBS, and the filter is here rather than
// in the runner so that it cannot be bypassed by a runner reporting
// wrongly. Measured on this estate 2026-12-29: including the others is
// wrong in both directions - a job that died early drags a build's p95
// from 11.80 GiB down to 8.85, and a job the limit killed reports a peak
// equal to the limit and pins publish's p95 at 12.00 against a true 5.55.
func ReportJobMemory(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	runner, err := authenticateRunner(r)
	if err != nil {
		http.Error(w, "unregistered runner", http.StatusUnauthorized)
		return
	}

	var report memoryReport
	if err := json.NewDecoder(io.LimitReader(r.Body, maxMemoryBody)).Decode(&report); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if report.TaskID <= 0 || report.PeakBytes <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	task, err := actions_model.GetTaskByID(ctx, report.TaskID)
	if err != nil {
		if errors.Is(err, util.ErrNotExist) {
			http.Error(w, "no such task", http.StatusNotFound)
			return
		}
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	// A RUNNER MAY ONLY REPORT ITS OWN WORK. Without this any registered
	// runner could shape the scheduling of jobs it never ran.
	if task.RunnerID != runner.ID {
		http.Error(w, "not your task", http.StatusForbidden)
		return
	}

	// Only a job that finished cleanly says anything true about what the
	// work needs.
	if task.Status != actions_model.StatusSuccess {
		w.WriteHeader(http.StatusAccepted)
		return
	}

	job, workflowID, err := actions_model.JobIdentityForTask(ctx, task)
	if err != nil {
		log.Error("reading job identity for task %d: %v", report.TaskID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}

	if err := actions_model.RecordJobMemory(ctx, job.RepoID, workflowID, job.Name, report.PeakBytes); err != nil {
		log.Error("recording job memory for task %d: %v", report.TaskID, err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := actions_model.PruneJobMemory(ctx, job.RepoID, workflowID, job.Name); err != nil {
		log.Error("pruning job memory for task %d: %v", report.TaskID, err)
	}

	w.WriteHeader(http.StatusNoContent)
}

// authenticateRunner checks the same two headers the RPC interceptor
// checks, the same way.
func authenticateRunner(r *http.Request) (*actions_model.ActionRunner, error) {
	uuid := r.Header.Get(uuidHeaderKey)
	token := r.Header.Get(tokenHeaderKey)
	if uuid == "" || token == "" {
		return nil, errors.New("unregistered runner")
	}
	runner, err := actions_model.GetRunnerByUUID(r.Context(), uuid)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(runner.TokenHash),
		[]byte(auth_model.HashToken(token, runner.TokenSalt))) != 1 {
		return nil, errors.New("unregistered runner")
	}
	return runner, nil
}
