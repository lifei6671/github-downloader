package main

import (
	"strings"
	"testing"
)

const fixtureOAuthFlagsId, fixtureOAuthFlagsSecret = "sample-app-client-id", "sample-app-secret-value"

func TestOAuthFlags(t *testing.T) {
	flags, err := oauthFlags(fixtureOAuthFlagsId, fixtureOAuthFlagsSecret)
	if err != nil || !strings.Contains(flags, sampleInternalAuthGithubClientID+fixtureOAuthFlagsId) || !strings.Contains(flags, sampleInternalAuthGithubClientSecret+fixtureOAuthFlagsSecret) {
		t.Fatal(msgMissingDesktopLinkerFlags)
	}
	for _, pair := range [][arrayLength2]string{{emptyString, fixtureOAuthFlagsSecret}, {fixtureOAuthFlagsId, emptyString}, {fixtureOAuthFlagsId, fixtureOAuthFlagsSecret + newline}, {fixtureOAuthFlagsId + sampleXAnotherValue, fixtureOAuthFlagsSecret}, {fixtureOAuthFlagsId, fixtureOAuthFlagsSecret + symbolU0027}} {
		flags, err := oauthFlags(pair[firstIndex], pair[secondIndex])
		if flags != emptyString || err == nil || strings.Contains(err.Error(), fixtureOAuthFlagsSecret) || strings.Contains(err.Error(), fixtureOAuthFlagsId) {
			t.Fatal(msgInvalidConfigurationWasAcceptedOrLogged)
		}
	}
}

const (
	msgInvalidConfigurationWasAcceptedOrLogged = "invalid configuration was accepted or logged"
	msgMissingDesktopLinkerFlags               = "missing desktop linker flags"
	sampleInternalAuthGithubClientID           = "internal/auth/github.clientID="
	sampleInternalAuthGithubClientSecret       = "internal/auth/github.clientSecret="
	sampleXAnotherValue                        = " -X another=value"
	symbolU0027                                = "'"
)
