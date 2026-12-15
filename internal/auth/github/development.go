//go:build oauthdev

package github

import (
	"encoding/json"
	"os"
)

// Only explicitly tagged, local development builds read the operator's
// ignored test file. Production builds never load credentials from cwd.
func desktopConfig() Config {
	data, err := os.ReadFile(".github-oauth.local.json")
	var c Config
	if err == nil && json.Unmarshal(data, &c) == nil && c.Valid() {
		return c
	}
	return Config{}
}
