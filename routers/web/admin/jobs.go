// Copyright 2026 The Forgejo Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package admin

import (
	"net/http"
	"sort"
	"time"

	actions_model "forgejo.org/models/actions"
	"forgejo.org/models/db"
	"forgejo.org/modules/base"
	"forgejo.org/modules/log"
	"forgejo.org/modules/setting"
	"forgejo.org/modules/timeutil"
	"forgejo.org/services/context"
)

const tplAdminJobsAll base.TplName = "admin/runners/jobs_all"

// How long a finished job keeps its row, and the ceiling on rows rendered,
// both from [actions] in app.ini: ALL_JOBS_RECENT and ALL_JOBS_LIMIT. They
// were constants here until 2026-12-23. The ansible-managed static page this
// replaced took both as settings -- forgejo_jobs_page_recent_seconds and
// forgejo_jobs_page_limit -- and an instance with many runners wants a
// different answer from one with two, so making them settings keeps what the
// move would otherwise have taken away. The defaults are those same values.

// JobsAllRow is one line of the instance-wide job view. The handler resolves
// everything the template needs, rather than leaving the template to walk
// Run, Repo, Task and Runner itself: a nil anywhere in that chain renders as
// an empty cell instead of an error, which is how a view like this comes to
// lie quietly.
type JobsAllRow struct {
	Job        *actions_model.ActionRunJob
	RunnerName string
	RunnerID   int64
	TaskID     int64
	JobLink    string
}

// JobsAll lists every action job on the instance that is still active, plus
// those that finished recently.
//
// WHY THIS PAGE EXISTS: Forgejo lists tasks one runner at a time, at
// /admin/actions/runners/{runnerid}, and gives no way to see what the whole
// instance is doing. On an estate with several runners the question "what is
// running right now, and where" cannot be answered from that UI without
// opening every runner in turn.
//
// IT REPLACES A STATIC PAGE nginx used to serve at this same path, from a
// snapshot a timer wrote every ten seconds, behind an address allow list.
// That gate was the only thing protecting it, which meant the view was
// unavailable from outside the LAN and available to anything inside it.
// Living here instead, it is behind the admin check like every other page in
// this group -- the session decides, not the address.
//
// ACTIVE AND RECENT ARE TWO QUERIES, not one with an OR. The sets are
// disjoint, because an active job has Stopped == 0 and cannot also have
// stopped after a cutoff, so the merge needs no de-duplication and each query
// stays a plain AND of its conditions. See FindRunJobOptions.StoppedSince.
func JobsAll(ctx *context.Context) {
	cutoff := timeutil.TimeStamp(time.Now().Add(-setting.Actions.AllJobsRecent).Unix())

	active, err := db.Find[actions_model.ActionRunJob](ctx, actions_model.FindRunJobOptions{
		ListOptions: db.ListOptions{ListAll: true},
		Statuses: []actions_model.Status{
			actions_model.StatusWaiting,
			actions_model.StatusRunning,
			actions_model.StatusBlocked,
		},
	})
	if err != nil {
		ctx.ServerError("FindRunJobOptions(active)", err)
		return
	}

	recent, err := db.Find[actions_model.ActionRunJob](ctx, actions_model.FindRunJobOptions{
		ListOptions:  db.ListOptions{ListAll: true},
		StoppedSince: cutoff,
	})
	if err != nil {
		ctx.ServerError("FindRunJobOptions(recent)", err)
		return
	}

	// Active first, then the most recently started, which is the order the
	// question is asked in: what is happening now, and what just happened.
	sort.Slice(recent, func(i, j int) bool {
		if recent[i].Started != recent[j].Started {
			return recent[i].Started > recent[j].Started
		}
		return recent[i].ID > recent[j].ID
	})
	sort.Slice(active, func(i, j int) bool {
		if active[i].Started != active[j].Started {
			return active[i].Started > active[j].Started
		}
		return active[i].ID > active[j].ID
	})
	jobs := actions_model.ActionJobList(append(active, recent...))
	if len(jobs) > setting.Actions.AllJobsLimit {
		jobs = jobs[:setting.Actions.AllJobsLimit]
	}

	// withRepo, so the template can name the repository without a query per
	// row. The runner a job is on is NOT on the job: it hangs off the job's
	// latest task, so both are collected by id and fetched once each.
	if err := jobs.LoadAttributes(ctx, true); err != nil {
		ctx.ServerError("LoadAttributes", err)
		return
	}

	taskIDs := make([]int64, 0, len(jobs))
	for _, job := range jobs {
		if job.TaskID > 0 {
			taskIDs = append(taskIDs, job.TaskID)
		}
	}
	tasks := make(map[int64]*actions_model.ActionTask, len(taskIDs))
	if len(taskIDs) > 0 {
		if err := db.GetEngine(ctx).In("id", taskIDs).Find(&tasks); err != nil {
			ctx.ServerError("find tasks", err)
			return
		}
	}
	runnerIDs := make([]int64, 0, len(tasks))
	for _, task := range tasks {
		if task.RunnerID > 0 {
			runnerIDs = append(runnerIDs, task.RunnerID)
		}
	}
	runners := make(map[int64]*actions_model.ActionRunner, len(runnerIDs))
	if len(runnerIDs) > 0 {
		if err := db.GetEngine(ctx).In("id", runnerIDs).Find(&runners); err != nil {
			ctx.ServerError("find runners", err)
			return
		}
	}

	rows := make([]*JobsAllRow, 0, len(jobs))
	for _, job := range jobs {
		row := &JobsAllRow{Job: job, TaskID: job.TaskID}
		if task, ok := tasks[job.TaskID]; ok && task != nil {
			row.RunnerID = task.RunnerID
			if runner, ok := runners[task.RunnerID]; ok && runner != nil {
				row.RunnerName = runner.Name
			}
		}
		// An error here means the run or its repository did not load, which
		// is a row that cannot be linked rather than a page that should fail:
		// the rest of the line is still the answer somebody came for.
		if link, err := job.HTMLURL(ctx); err != nil {
			log.Debug("JobsAll: no link for job %d: %v", job.ID, err)
		} else {
			row.JobLink = link
		}
		rows = append(rows, row)
	}

	ctx.Data["Title"] = ctx.Locale.TrString("admin.actions.jobs_all")
	ctx.Data["PageIsAdminRunners"] = true
	ctx.Data["Rows"] = rows
	ctx.Data["RecentMinutes"] = int(setting.Actions.AllJobsRecent.Minutes())
	ctx.HTML(http.StatusOK, tplAdminJobsAll)
}
