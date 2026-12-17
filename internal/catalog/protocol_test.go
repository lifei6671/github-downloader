package catalog

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const (
	fixture       = "testdata/catalog.json"
	minimal       = "testdata/minimal.json"
	replay        = "testdata/facts.json"
	badDefinition = "testdata/invalid.json"
	newTime       = "2026-12-17T00:00:00Z"
	invalidByte   = 0xff
	objectStart   = "{"
	duplicate     = `{"name":"two",`
	unknown       = `{"Name":"fake",`
	local         = `{"expected":{},`
	deep          = "["
	total         = 4
	longText      = "x"
	url           = "https://"
	authHeader    = "Authorization"
	homePath      = "C:\\"
)

func file(t *testing.T, path string) []byte {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func marshal(t *testing.T, x any) []byte {
	t.Helper()
	b, e := json.Marshal(x)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func example(t *testing.T) (Catalog, Tree, Facts) {
	t.Helper()
	c, e := Read(bytes.NewReader(file(t, fixture)))
	if e != nil {
		t.Fatal(e)
	}
	f, e := ReadFacts(bytes.NewReader(file(t, replay)))
	if e != nil {
		t.Fatal(e)
	}
	return c, Tree{c.Source, c.Packages}, f
}
func TestProtocol(t *testing.T) {
	b := file(t, minimal)
	if _, e := Read(bytes.NewReader(b)); e != nil {
		t.Fatal(e)
	}
	for _, prefix := range []string{duplicate, unknown, local, strings.Repeat(deep, maxDepth+one), string([]byte{invalidByte})} {
		if _, e := Read(strings.NewReader(prefix + string(b[one:]))); e == nil {
			t.Fatal(prefix)
		}
	}
	if _, e := Read(bytes.NewReader(append(b, b...))); e == nil {
		t.Fatal(ErrInvalid)
	}
	if e := decode(file(t, badDefinition), &Package{}); e == nil {
		t.Fatal(ErrInvalid)
	}
	for i, mutate := range []func(*Catalog){
		func(c *Catalog) { c.Schema++ }, func(c *Catalog) { c.Match++ }, func(c *Catalog) { c.Minimum = upper },
		func(c *Catalog) { c.Display = nil }, func(c *Catalog) { c.Display = []Display{} },
		func(c *Catalog) { c.Display[zero].Profiles[zero].Group = otherTag },
		func(c *Catalog) {
			c.Packages = append(c.Packages, c.Packages...)
			c.Display = append(c.Display, c.Display...)
		},
		func(c *Catalog) { c.Packages[zero].Repository.ID = strings.Repeat(sampleID, MaxText) },
		func(c *Catalog) { c.Display[zero].Release.Tag = strings.Repeat(longText, MaxRaw+one) },
		func(c *Catalog) { c.Packages[zero].Name = strings.Repeat(longText, MaxText+one) },
	} {
		c, _, _ := example(t)
		mutate(&c)
		if _, err := Read(bytes.NewReader(marshal(t, c))); err == nil {
			t.Fatal(i)
		}
	}
}
func TestReadOnly(t *testing.T) {
	c, _, _ := example(t)
	// A structurally valid display intentionally differs from local inference.
	c.Display[zero].Profiles[zero].Assets[zero].Format = archive
	c.Display[zero].Release.Tag = otherTag
	got, e := Read(bytes.NewReader(marshal(t, c)))
	if e != nil || got.Display[zero].Profiles[zero].Assets[zero].Format != archive || got.Display[zero].Release.Tag != otherTag {
		t.Fatal(got, e)
	}
}
func TestPublish(t *testing.T) {
	c, tree, f := example(t)
	v, e := tree.Resolve(f, Catalog{})
	if e != nil {
		t.Fatal(e)
	}
	got, b, e := tree.Build(v, Catalog{}, c.Updated)
	if e != nil || hash(got) != hash(c) {
		t.Fatal(e, string(b))
	}
	for _, bad := range []string{url, authHeader, homePath} {
		if bytes.Contains(b, []byte(bad)) {
			t.Fatal(bad)
		}
	}
	f.Observations[zero].Observed = newTime
	v, e = tree.Resolve(f, got)
	if e != nil {
		t.Fatal(e)
	}
	_, again, e := tree.Build(v, got, newTime)
	if e != nil || !bytes.Equal(again, b) {
		t.Fatal(e)
	}
	f.Observations[zero].Assets = []Asset{}
	v, e = tree.Resolve(f, got)
	if e != nil {
		t.Fatal(e)
	}
	next, _, e := tree.Build(v, got, newTime)
	if e != nil || next.Revision != secondPage || next.Display[zero].Profiles[zero].Status != NoMatch {
		t.Fatal(next, e)
	}
	f.Observations[zero].Complete = false
	if _, e = tree.Resolve(f, got); e == nil {
		t.Fatal(ErrIncomplete)
	}
	f.Observations[zero].Release = nil
	f.Observations[zero].Status = Unavailable
	f.Observations[zero].Issue = Retry
	for _, old := range []Catalog{{}, got} {
		v, e = tree.Resolve(f, old)
		if e != nil {
			t.Fatal(e)
		}
		if (v.Rows[zero].Display.Status == Unavailable) != (old.ID == empty) {
			t.Fatal(v)
		}
	}
	f.Observations[zero].Status = NoRelease
	f.Observations[zero].Complete = true
	f.Observations[zero].Issue = empty
	if v, e = tree.Resolve(f, got); e != nil || v.Rows[zero].Display.Status != NoRelease {
		t.Fatal(v, e)
	}
}
func TestSamples(t *testing.T) {
	_, tree, f := example(t)
	a := f.Observations[zero].Assets[zero]
	for i := one; i < total; i++ {
		a.ID = digits(int64(i))
		a.Name = digits(int64(i)) + a.Name
		f.Observations[zero].Assets = append(f.Observations[zero].Assets, a)
	}
	tree.Packages[zero].Profiles[one].Rules = nil
	v, e := tree.Resolve(f, Catalog{})
	if e != nil {
		t.Fatal(e)
	}
	r := v.Rows[zero].Display.Profiles
	if r[zero].Count != total || len(r[zero].Assets) != maxSamples || r[one].Status != NoRule {
		t.Fatal(r)
	}
}
func FuzzRead(f *testing.F) {
	for _, name := range []string{minimal, fixture, badDefinition} {
		b, e := os.ReadFile(name)
		if e != nil {
			f.Fatal(e)
		}
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		c, e := Read(bytes.NewReader(b))
		if e != nil {
			return
		}
		data := marshal(t, c)
		if len(data) <= MaxBytes {
			if _, e := Read(bytes.NewReader(data)); e != nil {
				t.Fatal(e)
			}
		}
	})
}
