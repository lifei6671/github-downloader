package ui

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

const msgMoveFlyoutInsetCorner = "Windows clips the flyout itself, the content must fill each corner"

// Sample inside the native window's rounded outline, where a second,
// larger radius would leave the system backdrop visible.
func TestMoveFlyoutWindowsCorners(t *testing.T) {
	for _, dark := range []bool{false, true} {
		_, v := categoryFixture(t, dark)
		child := ui.NewTester(func() { drawMoveFlyout(v.window, nil, nil) }, testDIP200, testDIP200)
		t.Cleanup(child.Close)
		for _, glass := range []bool{false, true} {
			child.SetVibrancy(glass)
			for _, scale := range []float32{sampleCount1, testRatio1p25, testRatio1p5, sampleCount2} {
				child.SetScale(scale)
				child.Frame()
				img := child.Image()
				w, h := img.Bounds().Dx(), img.Bounds().Dy()
				inset := int(testDIP3 * scale)
				fill := img.RGBAAt(w/sampleCount2, inset)
				for _, x := range []int{inset, w - unitStep - inset} {
					for _, y := range []int{inset, h - unitStep - inset} {
						if corner := img.RGBAAt(x, y); corner.A == wantCount0 || corner.A != fill.A {
							t.Fatal(msgMoveFlyoutInsetCorner, dark, glass, scale, x, y, corner, fill)
						}
					}
				}
			}
		}
	}
}
