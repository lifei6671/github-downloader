package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

func trailingCheck(t *testing.T, tt *ui.Tester, role ui.AccessRole, label string) ui.Point {
	t.Helper()
	mark, ok := tt.Find(checkMark)
	var current ui.Rect
	for _, n := range tt.Access().Nodes {
		if n.Role == role && n.Label == label {
			r := n.Bounds
			current = ui.Rect{X: float32(r.X), Y: float32(r.Y), W: float32(r.W), H: float32(r.H)}
		}
	}
	if !ok || !current.Contains(mark.Center()) || mark.Center().X <= current.Center().X {
		t.Fatal(msgExpectedATrailingCheckOnTheSelected, label, mark, current)
	}
	return mark.Center()
}

func menuPreview(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	if dir := os.Getenv(testStitchPreview); dir != emptyString {
		savePreview(t, filepath.Join(dir, name+extPng), tt.Image())
	}
}

const (
	msgExpectedATrailingCheckOnTheSelected = "expected a trailing check on the selected item"
)
