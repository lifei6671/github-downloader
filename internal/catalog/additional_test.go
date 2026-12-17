package catalog

import (
	"bytes"
	"errors"
	"github.com/lifei6671/github-downloader/internal/assetmatch"
	"strings"
	"testing"
)

const (
	vOne   = `"schema_version": 1`
	future = `"new": true, "schema_version": 2`
)

func TestFutureSchema(t *testing.T) {
	input := strings.Replace(string(file(t, minimal)), vOne, future, one)
	if _, e := Read(strings.NewReader(input)); !errors.Is(e, ErrVersion) {
		t.Fatal(e)
	}
}
func TestUnion(t *testing.T) {
	_, tree, f := example(t)
	profiles := tree.Packages[zero].Profiles
	first := profiles[zero]
	for i := one; i < assetmatch.MaxRules; i++ {
		rule := first.Rules[zero]
		rule.ID = digits(int64(i))
		first.Rules = append(first.Rules, rule)
	}
	profiles[zero].Rules = first.Rules
	profiles[one].Rules = first.Rules
	v, e := tree.Resolve(f, Catalog{})
	if e != nil {
		t.Fatal(e)
	}
	row := v.Rows[zero]
	if row.Count != one || len(row.Selected) != one || row.Bytes != f.Observations[zero].Assets[zero].Size || row.Matches[zero].Bytes != row.Matches[one].Bytes {
		t.Fatal(row)
	}
	if _, e = ReadResolution(bytes.NewReader(marshal(t, v))); e != nil {
		t.Fatal(e)
	}
}
