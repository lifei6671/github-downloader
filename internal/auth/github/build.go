//go:build !oauthdev

package github

func desktopConfig() Config { return Config{clientID, clientSecret} }
