package ui

import (
	"strings"
	"testing"
)

func TestAboutText(t *testing.T) {
	got := aboutText("MiniTop", "MemTotal:  100000 kB\nMemAvailable:   41984 kB\n")
	if !strings.HasPrefix(got, "MiniTop dev.") || !strings.HasSuffix(got, "41 MB of memory free.") {
		t.Errorf("%q", got)
	}
	if _, ok := freeMB("MemTotal: 1 kB\n"); ok {
		t.Error("free memory read from a file without it")
	}
}
