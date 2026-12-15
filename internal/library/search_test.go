package library

import (
	"strings"
	"testing"
)

func TestNameLengthByGrapheme(t *testing.T) {
	for _, cluster := range []string{"e\u0301", "🇨🇳", "👨‍👩‍👧‍👦", "中"} {
		atLimit := strings.Repeat(cluster, MaxCategoryNameLength)
		if CategoryNameTooLong(atLimit) || !CategoryNameTooLong(atLimit+cluster) {
			t.Fatal(cluster)
		}
	}
}
func TestAbbreviationScope(t *testing.T) {
	for _, s := range []string{"mx", "m----o-----x", "abc"} {
		if abbreviated("motrix", s) {
			t.Fatal(s)
		}
	}
	if !abbreviated("motrix", "mtrx") || abbreviated("maaaaaotrix", "mtrx") {
		t.Fatal("gap limit")
	}
}
