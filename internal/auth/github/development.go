//go:build oauthdev

package github

import (
	"encoding/json"
	"os"
)

const localOAuthConfig = ".github-oauth.local.json"

// A local preview can pin the config path with -X so launching from Explorer
// does not depend on its working directory. Never embed credentials here.
var developmentConfigPath = localOAuthConfig

func desktopConfig() Config {
	data, err := os.ReadFile(developmentConfigPath)
	var c Config
	if err == nil && json.Unmarshal(data, &c) == nil && c.Valid() {
		return c
	}
	return Config{}
}
