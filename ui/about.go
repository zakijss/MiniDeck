package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/zakijss/minideck/analytics"
	"github.com/zakijss/minideck/version"
)

// AboutItem is the row an app puts in its settings to say which release
// it is (see Screen.About).
func AboutItem(app string) Item {
	return Item{Label: "About", Sub: app + " " + version.String(), Icon: "star", Chevron: true}
}

// About says which release of app this is, on which device and Onion, and
// how much memory is free: what a bug report needs.
func (s *Screen) About(input <-chan Event, app string) {
	s.Notice(input, "About", aboutText(app, readMeminfo()))
}

func aboutText(app, meminfo string) string {
	t := fmt.Sprintf("%s %s. %s, %s.", app, version.String(), analytics.Device(), analytics.Onion())
	if mb, ok := freeMB(meminfo); ok {
		t += fmt.Sprintf(" %d MB of memory free.", mb)
	}
	return strings.ReplaceAll(t, "unknown, unknown.", "Not running on a Miyoo.")
}

func readMeminfo() string {
	b, _ := os.ReadFile("/proc/meminfo")
	return string(b)
}

// freeMB reads MemAvailable from /proc/meminfo's text.
func freeMB(meminfo string) (int, bool) {
	for _, line := range strings.Split(meminfo, "\n") {
		var kb int
		if _, err := fmt.Sscanf(line, "MemAvailable: %d kB", &kb); err == nil {
			return kb / 1024, true
		}
	}
	return 0, false
}
