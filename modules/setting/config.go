// Copyright 2023 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"strings"
	"sync"

	"forgejo.org/modules/log"
	"forgejo.org/modules/setting/config"
)

type PictureStruct struct {
	DisableGravatar       *config.Value[bool]
	EnableFederatedAvatar *config.Value[bool]
}

type OpenWithEditorApp struct {
	DisplayName string
	OpenURL     string
}

type OpenWithEditorAppsType []OpenWithEditorApp

func (t OpenWithEditorAppsType) ToTextareaString() string {
	var ret strings.Builder
	for _, app := range t {
		ret.WriteString(app.DisplayName + " = " + app.OpenURL + "\n")
	}
	return ret.String()
}

func DefaultOpenWithEditorApps() OpenWithEditorAppsType {
	return OpenWithEditorAppsType{
		{
			DisplayName: "VS Code",
			OpenURL:     "vscode://vscode.git/clone?url={url}",
		},
		{
			DisplayName: "VSCodium",
			OpenURL:     "vscodium://vscode.git/clone?url={url}",
		},
		{
			DisplayName: "Intellij IDEA",
			OpenURL:     "jetbrains://idea/checkout/git?idea.required.plugins.id=Git4Idea&checkout.repo={url}",
		},
	}
}

type RepositoryStruct struct {
	OpenWithEditorApps *config.Value[OpenWithEditorAppsType]
}

// ActionsStruct holds the admission policy runners ask this instance for.
//
// IT LIVES HERE RATHER THAN IN EACH RUNNER'S CONFIG because it is fleet
// policy, not a fact about one host. How loaded a machine may get before
// it stops taking work, and how much memory to assume a job wants when it
// does not say, are the same answers everywhere; a host's own physical
// reserve is not, and stays in the runner's file.
//
// Dynamic so it can be tuned without restarting anything. The whole point
// is to find the right numbers by watching, and a setting that costs a
// restart does not get tried.
type ActionsStruct struct {
	MaxLoadPerCore   *config.Value[float64]
	DefaultJobMemory *config.Value[int64]
}

type ConfigStruct struct {
	Actions    *ActionsStruct
	Picture    *PictureStruct
	Repository *RepositoryStruct
}

var (
	defaultConfig     *ConfigStruct
	defaultConfigOnce sync.Once
)

func initDefaultConfig() {
	config.SetCfgSecKeyGetter(&cfgSecKeyGetter{})
	defaultConfig = &ConfigStruct{
		Actions: &ActionsStruct{
			MaxLoadPerCore: config.ValueJSON[float64]("actions.max_load_per_core").
				WithFileConfig(config.CfgSecKey{Sec: "actions", Key: "MAX_LOAD_PER_CORE"}),
			DefaultJobMemory: config.ValueJSON[int64]("actions.default_job_memory").
				WithFileConfig(config.CfgSecKey{Sec: "actions", Key: "DEFAULT_JOB_MEMORY"}),
		},
		Picture: &PictureStruct{
			DisableGravatar:       config.ValueJSON[bool]("picture.disable_gravatar").WithFileConfig(config.CfgSecKey{Sec: "picture", Key: "DISABLE_GRAVATAR"}),
			EnableFederatedAvatar: config.ValueJSON[bool]("picture.enable_federated_avatar").WithFileConfig(config.CfgSecKey{Sec: "picture", Key: "ENABLE_FEDERATED_AVATAR"}),
		},
		Repository: &RepositoryStruct{
			OpenWithEditorApps: config.ValueJSON[OpenWithEditorAppsType]("repository.open-with.editor-apps"),
		},
	}
}

func Config() *ConfigStruct {
	defaultConfigOnce.Do(initDefaultConfig)
	return defaultConfig
}

type cfgSecKeyGetter struct{}

func (c cfgSecKeyGetter) GetValue(sec, key string) (v string, has bool) {
	if key == "" {
		return "", false
	}
	cfgSec, err := CfgProvider.GetSection(sec)
	if err != nil {
		log.Error("Unable to get config section: %q", sec)
		return "", false
	}
	cfgKey := ConfigSectionKey(cfgSec, key)
	if cfgKey == nil {
		return "", false
	}
	return cfgKey.Value(), true
}
