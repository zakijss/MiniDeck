package ui

import (
	"image"
	"runtime"
	"testing"
	"weak"
)

// A cover the app has dropped must not be kept alive by the scaled copy
// cached for it, and the same cover must still find its copy.
func TestScaledRoundLetsSourceGo(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 64, 96))
	a := scaledRound(src, 32, 48, 6)
	if b := scaledRound(src, 32, 48, 6); b != a {
		t.Fatal("the same source scaled again instead of using the cached copy")
	}
	w := weak.Make(src)
	src = nil
	for range 5 {
		runtime.GC()
	}
	if w.Value() != nil {
		t.Fatal("the picture cache keeps a dropped source alive")
	}
}
