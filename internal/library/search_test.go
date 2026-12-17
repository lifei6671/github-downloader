package library

import (
	"strings"
	"testing"
)

func TestNameLengthByGrapheme(t *testing.T) {
	for _, cluster := range []string{sampleEU0301, sampleTestNameLengthByGrapheme, sampleTestNameLengthByGraphemeSearch, text中} {
		atLimit := strings.Repeat(cluster, MaxCategoryNameLength)
		if CategoryNameTooLong(atLimit) || !CategoryNameTooLong(atLimit+cluster) {
			t.Fatal(cluster)
		}
	}
}
func TestAbbreviationScope(t *testing.T) {
	for _, s := range []string{sampleMx, sampleMOX, sampleAbc} {
		if abbreviated(sampleMotrix, s) {
			t.Fatal(s)
		}
	}
	if !abbreviated(sampleMotrix, sampleMtrx) || abbreviated(sampleMaaaaaotrix, sampleMtrx) {
		t.Fatal(msgGapLimit)
	}
}

const (
	msgGapLimit                          = "gap limit"
	sampleAbc                            = "abc"
	sampleEU0301                         = "e\u0301"
	sampleMOX                            = "m----o-----x"
	sampleMaaaaaotrix                    = "maaaaaotrix"
	sampleMotrix                         = "motrix"
	sampleMtrx                           = "mtrx"
	sampleMx                             = "mx"
	sampleTestNameLengthByGrapheme       = "🇨🇳"
	sampleTestNameLengthByGraphemeSearch = "👨‍👩‍👧‍👦"
	text中                                = "中"
)
