package ui

import (
	"image"

	"github.com/zakijss/minideck/analytics"
)

// AnalyticsItem is the row an app puts in its settings to turn usage data
// on or off for that app (see Screen.Analytics).
func AnalyticsItem(app string) Item {
	detail := "Off"
	if analytics.On(app) {
		detail = "On"
	}
	return Item{Label: "Usage data", Sub: "Helps improve " + app, Detail: detail, Icon: "chart", Chevron: true}
}

// AskAnalytics asks, once per app, whether to send usage data. It stays
// off unless the person presses A; B, MENU or closing the app means no.
// Call it on the app's first screen, after any setup of its own.
func (s *Screen) AskAnalytics(input <-chan Event, app string) {
	if analytics.Asked(app) {
		return
	}
	analytics.Set(app, s.analyticsAlert(input, "Send usage data?", "Turn On", "Keep Off"))
}

// Analytics shows what usage data is and switches it for app.
func (s *Screen) Analytics(input <-chan Event, app string) {
	on := analytics.On(app)
	title, yes := "Usage data is off", "Turn On"
	if on {
		title, yes = "Usage data is on", "Turn Off"
	}
	if s.analyticsAlert(input, title, yes, "Back") {
		if err := analytics.Set(app, !on); err != nil {
			s.Notice(input, "Couldn't save", err.Error())
		}
	}
}

// analyticsAlert shows the whole disclosure on a screen of its own (an
// alert would cut it) and reports whether A was pressed.
func (s *Screen) analyticsAlert(input <-chan Event, title, yes, no string) bool {
	top := s.StaticFrame(title, "Usage data · this app only", Hint{"A", yes}, Hint{"B", no})
	card := image.Rect(20, top, W-26, H-62)
	s.Panel(card, 18)
	y := card.Min.Y + 18
	for _, l := range Wrap(Body, analytics.Disclosure, card.Dx()-40) {
		s.Text(card.Min.X+20, y, l, Body, Text)
		y += LineHeight(Body)
	}
	s.Present()
	for ev := range input {
		if !ev.Pressed || ev.Repeat {
			continue
		}
		switch ev.Button {
		case A:
			return true
		case B, Menu:
			return false
		}
	}
	return false
}
