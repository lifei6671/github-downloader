package main

import (
	"strings"
	"testing"
)

func TestOAuthFlags(t *testing.T) {
	const id, secret = "sample-app-client-id", "sample-app-secret-value"
	flags, err := oauthFlags(id, secret)
	if err != nil || !strings.Contains(flags, "internal/auth/github.clientID="+id) || !strings.Contains(flags, "internal/auth/github.clientSecret="+secret) {
		t.Fatal("missing desktop linker flags")
	}
	for _, pair := range [][2]string{{"", secret}, {id, ""}, {id, secret + "\n"}, {id + " -X another=value", secret}, {id, secret + "'"}} {
		flags, err := oauthFlags(pair[0], pair[1])
		if flags != "" || err == nil || strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), id) {
			t.Fatal("invalid configuration was accepted or logged")
		}
	}
}
