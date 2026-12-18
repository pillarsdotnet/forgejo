// Copyright 2022 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package forms

import (
	"net/http"

	"forgejo.org/modules/web/middleware"
	"forgejo.org/services/context"

	"code.forgejo.org/go-chi/binding"
)

// CreateRunnerForm needs to be filled in by the user to create a new runner.
type CreateRunnerForm struct {
	RunnerName        string `binding:"Required;MaxSize(255)"`
	RunnerDescription string
}

// Validate validates the submitted form.
func (f *CreateRunnerForm) Validate(req *http.Request, errs binding.Errors) binding.Errors {
	ctx := context.GetValidateContext(req)
	return middleware.Validate(errs, ctx.Data, f, ctx.Locale)
}

// EditRunnerForm can be filled in by the user to change an existing runner.
type EditRunnerForm struct {
	RunnerName        string `binding:"Required;MaxSize(255)"`
	RunnerDescription string
	// RunnerSortOrder ranks this runner against the others that could take
	// the same job; lower is tried first. Not Required, because an empty
	// field binds to 0 and 0 is the value that means "say nothing", so a
	// cleared box is an answer rather than a mistake. Unbounded on purpose:
	// it is only ever compared, never counted with, and leaving negatives
	// available means a runner can be promoted ahead of the pack without
	// renumbering the pack.
	RunnerSortOrder int
	RegenerateToken bool
}

// Validate validates the submitted form.
func (f *EditRunnerForm) Validate(req *http.Request, errs binding.Errors) binding.Errors {
	ctx := context.GetValidateContext(req)
	return middleware.Validate(errs, ctx.Data, f, ctx.Locale)
}
