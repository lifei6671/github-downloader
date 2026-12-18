package catalog

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/assetmatch"
)

const (
	unicodeWord  = "中"
	categoryStem = "category-"
	groupStem    = "version-"
	profileStem  = "product-"
	ruleStem     = "criterion-"
	targetFile   = "投稿.json"
)

func TestAuthorLimits(t *testing.T) {
	_, base, _ := example(t)
	seed := base.Packages[zero]
	f := seed.Profiles[zero]
	rule := f.Rules[zero]
	rules := func(n int) []assetmatch.Rule {
		var result []assetmatch.Rule
		for i := range n {
			r := rule
			r.ID = ruleStem + digits(int64(i))
			result = append(result, r)
		}
		return result
	}
	for _, extra := range []int{zero, one} {
		check := func(key string, ok bool) {
			t.Helper()
			if ok != (extra == zero) {
				t.Fatal(key, extra)
			}
		}
		c := base.Source
		c.Categories = nil
		for i := range MaxCategories + extra {
			c.Categories = append(c.Categories, Category{ID: categoryStem + digits(int64(i)), Name: unicodeWord})
		}
		check(categoryStem, c.validate() == nil)
		p := seed
		p.Profiles = nil
		for i := range MaxProfiles + extra {
			x := f
			x.ID = profileStem + digits(int64(i))
			p.Profiles = append(p.Profiles, x)
		}
		check(profileStem, p.validate(base.Source) == nil)
		p = seed
		p.Tags = nil
		for i := range MaxTags + extra {
			p.Tags = append(p.Tags, digits(int64(i)))
		}
		check(tagKey, p.validate(base.Source) == nil)
		p = seed
		p.Name = strings.Repeat(unicodeWord, MaxText+extra)
		check(unicodeWord, p.validate(base.Source) == nil)
		p = seed
		p.Description = strings.Repeat(unicodeWord, MaxDescription+extra)
		check(longText, p.validate(base.Source) == nil)
		check(rawKey, raw(strings.Repeat(longText, MaxRaw+extra)))
		x := f
		x.Rules = rules(assetmatch.MaxRules + extra)
		check(ruleStem, x.validateGroups() == nil)
		x = f
		for i := range MaxGroups + extra {
			id := groupStem + digits(int64(i))
			x.Groups = append(x.Groups, Group{ID: id, Selector: Selector{Tag: id}, Rules: rules(one)})
		}
		check(groupStem, x.validateGroups() == nil)
		x = f
		x.Rules = nil
		for remaining := MaxRulesTotal + extra; remaining > zero; remaining -= assetmatch.MaxRules {
			id := groupStem + digits(int64(remaining))
			x.Groups = append(x.Groups, Group{ID: id, Selector: Selector{Tag: id}, Rules: rules(min(remaining, assetmatch.MaxRules))})
		}
		check(profileStem, x.validateGroups() == nil)
		x = f
		x.Rules = rules(one)
		x.Rules[zero].Include = nil
		for i := range assetmatch.MaxWords + extra {
			x.Rules[zero].Include = append(x.Rules[zero].Include, digits(int64(i)))
		}
		check(wordKey, x.validateGroups() == nil)
		x.Rules[zero].Exclude = x.Rules[zero].Include
		x.Rules[zero].Include = nil
		check(wordKey, x.validateGroups() == nil)
	}
}

const (
	tagKey  = "tags"
	rawKey  = "tag"
	wordKey = "keywords"
)

func TestPublishBoundaries(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, targetFile)
	b := []byte(unicodeWord)
	if e := Publish(t.Context(), file, b, empty); e != nil {
		t.Fatal(e)
	}
	if e := Publish(t.Context(), file, nil, empty); !errors.Is(e, ErrChanged) {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if e := Publish(ctx, file, nil, Digest(b)); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	before, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(before, b) {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(root, gitDir), exportDirMode); e != nil {
		t.Fatal(e)
	}
	if e = Publish(t.Context(), filepath.Join(root, gitDir, targetFile), b, empty); e == nil {
		t.Fatal(gitDir)
	}
	if e = Publish(t.Context(), root, b, empty); e == nil {
		t.Fatal(root)
	}
}
