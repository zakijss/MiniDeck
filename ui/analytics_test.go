package ui

import (
	"image"
	"os"
	"testing"

	"github.com/zakijss/minideck/analytics"
)

// The whole disclosure must show: a cut disclosure hides what is sent.
// MINIDECK_GALLERY=DIR also saves the screen as ui-analytics.png.
func TestAnalyticsDisclosureFits(t *testing.T) {
	s := &Screen{RGBA: image.NewRGBA(image.Rect(0, 0, W, H)), pngPath: os.DevNull}
	s.ticker = "x" // the least room: a ticker showing
	top := s.StaticFrame("Send usage data?", "", Hint{"A", "Turn On"}, Hint{"B", "Keep Off"})
	lines := Wrap(Body, analytics.Disclosure, W-26-20-40)
	if most := (H - 62 - top - 36) / LineHeight(Body); len(lines) > most {
		t.Fatalf("the disclosure is %d lines; the screen shows %d", len(lines), most)
	}
	if dir := os.Getenv("MINIDECK_GALLERY"); dir != "" {
		s.ticker = ""
		s.pngPath = dir + "/ui-analytics.png"
		in := make(chan Event)
		close(in)
		s.analyticsAlert(in, "Send usage data?", "Turn On", "Keep Off")
	}
}
