package assetmatch

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeRules(t *testing.T) {
	r := Rule{ID: sampleOne, Enabled: true, Policy: Unique, Extension: fileAPK, Include: Keywords(textV8Av8a中文中文), Exclude: Keywords(sampleDEBUGDebug)}
	rules, err := NormalizeRules([]Rule{r, {ID: sampleTwo, Policy: All, Extension: fileTarGz}, {ID: sampleThree, Policy: All, Include: []string{archArm}}})
	if err != nil || rules[firstIndex].Extension != formatAPK || !reflect.DeepEqual(rules[firstIndex].Include, []string{tokenV8A, text中文}) || !reflect.DeepEqual(rules[firstIndex].Exclude, []string{tokenDebug}) || r.Include[firstIndex] != sampleV8A {
		t.Fatal(rules, err)
	}
	data, err := json.Marshal(rules)
	if err != nil {
		t.Fatal(err)
	}
	var saved []Rule
	if err = json.Unmarshal(data, &saved); err != nil || !reflect.DeepEqual(saved, rules) {
		t.Fatal(saved, err)
	}
	for _, bad := range [][]Rule{nil, {r, r}, {{ID: testA, Policy: All}}, {{ID: sampleB, Policy: All, Exclude: []string{tokenDebug}}}, {{ID: testA, Policy: sampleQuestion, Extension: sampleZip}}, {{Policy: All, Extension: formatAPK}}} {
		if _, err := NormalizeRules(bad); err == nil {
			t.Fatal(bad)
		}
	}
	for _, s := range []string{suffixApk, suffixApkSubscription, sampleApkZip, sampleAB, formatDot, sampleZP} {
		r.Extension = s
		if _, err = NormalizeRules([]Rule{r}); err == nil {
			t.Fatal(s)
		}
	}
}

func TestRuleBounds(t *testing.T) {
	words := []string{strings.Repeat(text字, sampleCount128)}
	for i := sampleCount1; i < wantCount16; i++ {
		words = append(words, fmt.Sprint(i))
	}
	var rules []Rule
	for i := range sampleCount33 {
		rules = append(rules, Rule{ID: fmt.Sprint(i), Include: words, Exclude: words, Policy: All})
	}
	if _, err := NormalizeRules(rules[:sampleCount32]); err != nil {
		t.Fatal(err)
	}
	if _, err := NormalizeRules(rules); err == nil {
		t.Fatal(msg33RulesAccepted)
	}
	for _, bad := range [][]string{append(words, sampleExtra), {words[firstIndex] + text字}} {
		for _, r := range []Rule{{ID: testA, Include: bad, Policy: All}, {ID: sampleB, Extension: formatAPK, Exclude: bad, Policy: All}} {
			if _, err := NormalizeRules([]Rule{r}); err == nil {
				t.Fatal(bad)
			}
		}
	}
}

const (
	fileAPK               = " .APK "
	msg33RulesAccepted    = "33 rules accepted"
	sampleAB              = "a..b"
	sampleApkZip          = "apk/zip"
	sampleDEBUGDebug      = " DEBUG， debug"
	sampleExtra           = "extra"
	sampleOne             = "one"
	sampleQuestion        = "?"
	sampleThree           = "three"
	sampleTwo             = "two"
	sampleV8A             = "V8A"
	sampleZP              = "z*p"
	suffixApk             = "../apk"
	suffixApkSubscription = "..apk"
	textV8Av8a中文中文        = " V8A，v8a, 中文 , , 中文"
	text中文                = "中文"
	text字                 = "字"
)
