// Copyright 2022 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"fmt"
	"strings"
	"time"

	"forgejo.org/modules/jwtx"
)

// Actions settings
var (
	Actions = struct {
		Enabled                      bool
		LogStorage                   *Storage          // how the created logs should be stored
		LogRetentionDays             int64             `ini:"LOG_RETENTION_DAYS"`
		LogCompression               logCompression    `ini:"LOG_COMPRESSION"`
		ArtifactStorage              *Storage          // how the created artifacts should be stored
		ArtifactRetentionDays        int64             `ini:"ARTIFACT_RETENTION_DAYS"`
		DefaultActionsURL            defaultActionsURL `ini:"DEFAULT_ACTIONS_URL"`
		FetchTaskWaitTimeout         time.Duration     `ini:"FETCH_TASK_WAIT_TIMEOUT"`
		FetchTaskPreferenceDelay     time.Duration     `ini:"FETCH_TASK_PREFERENCE_DELAY"`
		ZombieTaskTimeout            time.Duration     `ini:"ZOMBIE_TASK_TIMEOUT"`
		EndlessTaskTimeout           time.Duration     `ini:"ENDLESS_TASK_TIMEOUT"`
		AbandonedJobTimeout          time.Duration     `ini:"ABANDONED_JOB_TIMEOUT"`
		SkipWorkflowStrings          []string          `ini:"SKIP_WORKFLOW_STRINGS"`
		LimitDispatchInputs          int64             `ini:"LIMIT_DISPATCH_INPUTS"`
		ConcurrencyGroupQueueEnabled bool              `ini:"CONCURRENCY_GROUP_QUEUE_ENABLED"`
		IDTokenExpirationTime        int64             `ini:"ID_TOKEN_EXPIRATION_TIME"`
		AllJobsRecent                time.Duration     `ini:"ALL_JOBS_RECENT"`
		AllJobsLimit                 int               `ini:"ALL_JOBS_LIMIT"`

		IDTokenKeyCfg *jwtx.KeyCfg
	}{
		Enabled: true,
		// Zero, so an instance that is not configured for this behaves
		// exactly as before: FetchTask answers at once and the runner's own
		// fetch_interval decides how soon a job starts. See
		// FETCH_TASK_WAIT_TIMEOUT in app.example.ini for what to weigh when
		// turning it on - above all, the runner's fetch_timeout and the read
		// timeout of any reverse proxy in front of Forgejo.
		FetchTaskWaitTimeout: 0,
		// Zero, so no runner gives way to any other and FetchTask behaves
		// exactly as it does without this, whatever is in the runners' own
		// sort_order. One setting arms the whole mechanism; see
		// FETCH_TASK_PREFERENCE_DELAY in app.example.ini.
		FetchTaskPreferenceDelay:     0,
		DefaultActionsURL:            defaultActionsURLForgejo,
		SkipWorkflowStrings:          []string{"[skip ci]", "[ci skip]", "[no ci]", "[skip actions]", "[actions skip]"},
		LimitDispatchInputs:          100,
		ConcurrencyGroupQueueEnabled: true,
		IDTokenExpirationTime:        3600,
		// The instance-wide job view at /admin/actions/runners/all. These
		// are the values the ansible-managed static page this replaced was
		// configured with, so an instance that says nothing keeps the
		// behaviour it already had.
		AllJobsRecent: 30 * time.Minute,
		AllJobsLimit:  200,
	}
)

type defaultActionsURL string

func (url defaultActionsURL) URL() string {
	switch url {
	case defaultActionsURLGitHub:
		return "https://github.com"
	case defaultActionsURLSelf:
		return strings.TrimSuffix(AppURL, "/")
	default:
		return string(url)
	}
}

const (
	defaultActionsURLForgejo = "https://data.forgejo.org"
	defaultActionsURLGitHub  = "github" // https://github.com
	defaultActionsURLSelf    = "self"   // the root URL of the self-hosted instance
)

type logCompression string

func (c logCompression) IsValid() bool {
	return c.IsNone() || c.IsZstd()
}

func (c logCompression) IsNone() bool {
	return strings.ToLower(string(c)) == "none"
}

func (c logCompression) IsZstd() bool {
	return c == "" || strings.ToLower(string(c)) == "zstd"
}

func loadActionsFrom(rootCfg ConfigProvider) error {
	secName := "actions"
	sec := rootCfg.Section(secName)
	err := sec.MapTo(&Actions)
	if err != nil {
		return fmt.Errorf("failed to map Actions settings: %v", err)
	}

	// don't support to read configuration from [actions]
	Actions.LogStorage, err = getStorage(rootCfg, "actions_log", "", nil)
	if err != nil {
		return err
	}
	// default to 1 year
	if Actions.LogRetentionDays <= 0 {
		Actions.LogRetentionDays = 365
	}

	actionsSec, _ := rootCfg.GetSection("actions.artifacts")

	Actions.ArtifactStorage, err = getStorage(rootCfg, "actions_artifacts", "", actionsSec)
	if err != nil {
		return err
	}

	// default to 90 days in Github Actions
	if Actions.ArtifactRetentionDays <= 0 {
		Actions.ArtifactRetentionDays = 90
	}

	Actions.ZombieTaskTimeout, err = sec.Key("ZOMBIE_TASK_TIMEOUT").MustDuration(10 * time.Minute)
	if err != nil {
		return fmt.Errorf("failed to parse duration for [actions].ZOMBIE_TASK_TIMEOUT: %w", err)
	}

	Actions.EndlessTaskTimeout, err = sec.Key("ENDLESS_TASK_TIMEOUT").MustDuration(3 * time.Hour)
	if err != nil {
		return fmt.Errorf("failed to parse duration for [actions].ENDLESS_TASK_TIMEOUT: %w", err)
	}

	Actions.AbandonedJobTimeout, err = sec.Key("ABANDONED_JOB_TIMEOUT").MustDuration(24 * time.Hour)
	if err != nil {
		return fmt.Errorf("failed to parse duration for [actions].ABANDONED_JOB_TIMEOUT: %w", err)
	}

	// MustDuration rather than the struct default alone, so a value that is
	// not a duration is an error at startup instead of a silent zero. Zero
	// itself is meaningful here and is NOT replaced: it means "show nothing
	// that has finished", which is a legitimate way to ask for the active
	// jobs only.
	Actions.AllJobsRecent, err = sec.Key("ALL_JOBS_RECENT").MustDuration(30 * time.Minute)
	if err != nil {
		return fmt.Errorf("failed to parse duration for [actions].ALL_JOBS_RECENT: %w", err)
	}

	// A ceiling, so this cannot be the slowest page on the instance. Zero or
	// negative would render nothing at all, which is never what anyone meant
	// by it, so it falls back the way the retention settings above do.
	if Actions.AllJobsLimit <= 0 {
		Actions.AllJobsLimit = 200
	}

	if !Actions.LogCompression.IsValid() {
		return fmt.Errorf("invalid [actions] LOG_COMPRESSION: %q", Actions.LogCompression)
	}

	Actions.IDTokenKeyCfg, err = loadKeyCfg(rootCfg, secName, "ID_TOKEN_", "RS256", "actions_id_token/private.pem", onlyAsymmetric())
	if err != nil {
		return err
	}
	return nil
}
