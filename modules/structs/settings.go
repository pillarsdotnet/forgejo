// Copyright 2020 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package structs

// GeneralRepoSettings contains global repository settings exposed by API
type GeneralRepoSettings struct {
	MirrorsDisabled      bool `json:"mirrors_disabled"`
	HTTPGitDisabled      bool `json:"http_git_disabled"`
	MigrationsDisabled   bool `json:"migrations_disabled"`
	StarsDisabled        bool `json:"stars_disabled"`
	ForksDisabled        bool `json:"forks_disabled"`
	TimeTrackingDisabled bool `json:"time_tracking_disabled"`
	LFSDisabled          bool `json:"lfs_disabled"`
}

// GeneralUISettings contains global ui settings exposed by API
type GeneralUISettings struct {
	DefaultTheme     string   `json:"default_theme"`
	AllowedReactions []string `json:"allowed_reactions"`
	CustomEmojis     []string `json:"custom_emojis"`
}

// GeneralAPISettings contains global api settings exposed by it
type GeneralAPISettings struct {
	MaxResponseItems       int   `json:"max_response_items"`
	DefaultPagingNum       int   `json:"default_paging_num"`
	DefaultGitTreesPerPage int   `json:"default_git_trees_per_page"`
	DefaultMaxBlobSize     int64 `json:"default_max_blob_size"`
}

// GeneralAttachmentSettings contains global Attachment settings exposed by API
type GeneralAttachmentSettings struct {
	Enabled      bool   `json:"enabled"`
	AllowedTypes string `json:"allowed_types"`
	MaxSize      int64  `json:"max_size"`
	MaxFiles     int    `json:"max_files"`
}

// GeneralActionsSettings contains the admission policy a runner asks this
// instance for.
//
// A RUNNER READS THIS, SO IT IS UNAUTHENTICATED like the rest of this
// group. Nothing here is a secret: two numbers saying how loaded a host
// may get and how much memory to assume a silent job wants. A runner that
// cannot reach it keeps the values from its own configuration, so the
// endpoint being unavailable degrades to the previous behaviour rather
// than to no admission control.
type GeneralActionsSettings struct {
	// MaxLoadPerCore is the one-minute load average per core above which a
	// runner stops taking work. 0 disables the check.
	MaxLoadPerCore float64 `json:"max_load_per_core"`
	// DefaultJobMemory is the bytes a job that declares no appetite is
	// assumed to want. 0 disables the check.
	DefaultJobMemory int64 `json:"default_job_memory"`
}
