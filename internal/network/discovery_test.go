package network

import (
	"strings"
	"testing"
)

const (
	discoveryGood       = "owner/name"
	discoveryBad        = "../hidden"
	discoveryRaw        = "https://evil.invalid/anything"
	discoverySearchTest = "q=topic%3Acli+is%3Apublic&page=1&sort=stars"
	discoveryInjection  = "owner/x){mutation"
)

func TestDiscoveryURL(t *testing.T) {
	for _, s := range []string{discoveryRaw, discoveryBad, discoveryInjection} {
		for _, k := range []DiscoveryResource{DiscoveryBatch, DiscoveryRepo, DiscoveryLicense, DiscoverySearch, DiscoveryTree, DiscoveryReadme} {
			if _, _, e := discoveryURL(k, []string{s}); e == nil {
				t.Fatal(s)
			}
		}
	}
	path, doc, e := discoveryURL(DiscoveryBatch, []string{discoveryGood})
	if e != nil || path != discoveryHost+discoveryGraph || !strings.Contains(string(doc), discoveryQuery) {
		t.Fatal(e, path, string(doc))
	}
	if _, _, e = discoveryURL(DiscoverySearch, []string{discoverySearchTest}); e != nil {
		t.Fatal(e)
	}
	path, doc, e = discoveryURL(DiscoveryLicense, []string{discoveryGood})
	if e != nil || path != discoveryHost+discoveryRepos+discoveryGood+discoveryLicense || doc != nil {
		t.Fatal(e, path)
	}
}
