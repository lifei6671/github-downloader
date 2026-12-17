package assetmatch

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/lifei6671/github-downloader/internal/github"
)

type mergeSelection string

const (
	singCurrent                   = "sing-box-v1.15.0-beta.1"
	singPrevious                  = "sing-box-v1.14.9"
	singAssetCount                = 168
	sevenFormats                  = 5
	tenFormats                    = 4
	selectionLine                 = "\n"
	sevenFiles     mergeSelection = `SFA-1.15.0-beta.1-legacy-android-5-universal.apk
SFI-1.15.0-beta.1-iphoneos-arm64.deb
sing-box-1.15.0-beta.1-linux-amd64.tar.gz
sing-box-1.15.0-beta.1-windows-386.zip
sing-box_1.15.0-beta.1_linux_riscv64.apk
sing-box_1.15.0-beta.1_openwrt_mips_4kec.ipk
sing-box_1.15.0-beta.1_openwrt_x86_64.apk`
	tenFiles mergeSelection = `SFA-1.15.0-beta.1-arm64-v8a.apk
sing-box-1.15.0-beta.1-linux-386-softfloat.tar.gz
sing-box-1.15.0-beta.1-linux-mips-softfloat.tar.gz
sing-box_1.15.0-beta.1_linux_armv7.apk
sing-box_1.15.0-beta.1_linux_mipsel.deb
sing-box_1.15.0-beta.1_openwrt_aarch64_cortex-a76.apk
sing-box_1.15.0-beta.1_openwrt_arm_cortex-a8_vfpv3.ipk
sing-box_1.15.0-beta.1_openwrt_arm_fa526.apk
sing-box_1.15.0-beta.1_openwrt_mips_24kc.apk
sing-box_1.15.0-beta.1_openwrt_mips_24kc.ipk`
)

func TestMergeSingBox(t *testing.T) {
	current, older := fixtureRelease(t, singCurrent), fixtureRelease(t, singPrevious)
	if len(current.Assets) != singAssetCount || len(older.Assets) != singAssetCount {
		t.Fatal(len(current.Assets), len(older.Assets))
	}
	for _, tc := range []struct {
		files   mergeSelection
		formats int
	}{{sevenFiles, sevenFormats}, {tenFiles, tenFormats}} {
		var selected []github.Asset
		for _, name := range strings.Split(string(tc.files), selectionLine) {
			i := slices.IndexFunc(current.Assets, func(a github.Asset) bool { return a.Name == name })
			if i < firstValue {
				t.Fatal(name)
			}
			selected = append(selected, current.Assets[i])
		}
		plans := InferRules(current, selected, nil)
		if len(plans) != minUnionSize || plans[firstValue].ID != SmartMerge || plans[singleValue].ID != FewestRules ||
			len(plans[firstValue].Rules) != tc.formats || len(plans[singleValue].Rules) != singleValue {
			t.Fatal(plans)
		}
		for _, p := range plans {
			if p.Diagnostic != emptyString || p.Match != len(selected) || p.Extra != firstValue || p.Missing != firstValue {
				t.Fatal(p)
			}
			c := Compare(current, selected, p.Rules, true)
			if c == nil || c.Match != len(selected) || c.Extra != firstValue || c.Missing != firstValue {
				t.Fatal(c)
			}
			h, err := ValidateHistory(current.Tag, selected, older, p.Rules)
			if err != nil || h.Count != len(selected) || h.Changed() {
				t.Fatal(p, h, err)
			}
			for _, rule := range p.Rules {
				if len(rule.Include) > singleValue && !rule.AnyKeyword {
					t.Fatal(rule)
				}
				if p.ID == SmartMerge && len(rule.OtherExtensions) != firstValue {
					t.Fatal(rule)
				}
			}
		}
		slices.Reverse(selected)
		if next := InferRules(current, selected, []github.Release{older}); !reflect.DeepEqual(plans, next) {
			t.Fatal(plans, next)
		}
	}
}

const (
	mergeVariant     = "client-v2-variant%03d.apk"
	mergeTag         = "v2"
	mergeBeyondLimit = MaxWords + singleValue
)

func TestMergeKeywordLimit(t *testing.T) {
	var names []string
	for i := range mergeBeyondLimit * dimensionPair {
		names = append(names, fmt.Sprintf(mergeVariant, i))
	}
	r := sample(dimensionRepo, names...)
	r.Tag = mergeTag
	selected := r.Assets[:mergeBeyondLimit]
	plans := InferRules(r, selected, nil)
	if len(plans) == firstValue || len(plans[firstValue].Rules) != dimensionPair {
		t.Fatal(plans)
	}
	for _, p := range plans {
		match := Compare(r, selected, p.Rules, true)
		if match == nil || match.Match != len(selected) || match.Extra != firstValue || match.Missing != firstValue {
			t.Fatal(p, match)
		}
		for _, rule := range p.Rules {
			if len(rule.Include) > MaxWords {
				t.Fatal(rule)
			}
		}
	}
}
