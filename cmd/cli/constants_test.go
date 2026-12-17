package main

// main_test.go
const (
	githubHost                                         = "github.com"
	msgBaselineInheritedRelayOptIn                     = "baseline inherited relay opt-in: %s %v"
	msgCandidate                                       = "candidate: %s %v"
	msgFakeIPAccepted                                  = "fake IP accepted"
	msgFallbackOptInPersistsAndInvalidChoiceIsRejected = "%v: %s %v"
	msgInvalidCheckAccepted                            = "invalid check accepted"
	msgMissingCommandAccepted                          = "missing command accepted"
	msgUnknownSettingAccepted                          = "unknown setting accepted"
	test1981801                                        = "198.18.0.1"
	test8888                                           = "8.8.8.8"
	testAnything                                       = "anything"
	testDataDir                                        = "--data-dir"
	testEnabledFalse                                   = `"enabled": false`
	testEnabledTrue                                    = `"enabled": true`
	testExtra                                          = "extra"
	testGhproxyNet                                     = "ghproxy-net"
	testSystemDns                                      = "--system-dns"
	testUnknown                                        = "unknown"
)

// Shared values
const (
	fourthIndex = 3
)

// Test inputs and expectations
const (
	wantCount4 = 4
)
