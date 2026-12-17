package assetmatch

import (
	"strings"
	"testing"
)

func TestSuggestRule(t *testing.T) {
	for _, n := range []string{fileApp251Arm64V8A, file7ZipWin11Arm64V8AApk} {
		r := SuggestRule(n, sampleV251)
		if r.Extension != formatAPK || strings.Join(r.Include, comma) != sampleArm64V8A {
			t.Fatal(n, r)
		}
	}
	if r := SuggestRule(file7ZipWin11251Tar, sampleV251); r.Extension != fileTarGz || len(r.Include) != emptyCount {
		t.Fatal(r)
	}
}

const (
	file7ZipWin11Arm64V8AApk = "7zip-win11-arm64-v8a.apk"
	file7ZipWin11251Tar      = "7zip-win11-2.5.1.tar.gz"
	fileApp251Arm64V8A       = "App-2.5.1-arm64-v8a.apk"
	sampleArm64V8A           = "arm64,v8a"
	sampleV251               = "v2.5.1"
)
