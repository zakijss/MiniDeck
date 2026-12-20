package analytics

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sync/atomic"
	"testing"
	"time"
)

// restart makes the package behave as a newly started app would.
func restart() { Close(); sending.Wait(); rotated, screen = false, "" }

func TestOffSendsAndWritesNothing(t *testing.T) {
	t.Setenv("MINIDECK_ANALYTICS_DIR", t.TempDir())
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	t.Setenv("MINIDECK_ANALYTICS_URL", srv.URL)
	restart()
	if Asked("MiniTest") || On("MiniTest") {
		t.Fatal("a new install is asked and on")
	}
	Start("MiniTest")
	Screen("Home")
	Event("thing", nil)
	Close()
	Set("MiniTest", false)
	restart()
	Start("MiniTest")
	Screen("Home")
	Close()
	time.Sleep(50 * time.Millisecond)
	if hits.Load() != 0 {
		t.Fatalf("%d requests with usage data off", hits.Load())
	}
	if _, err := os.Stat(queuePath("MiniTest")); err == nil {
		t.Fatal("events were written with usage data off")
	}
	if load().InstallID != "" {
		t.Fatal("an install ID was made though nothing was turned on")
	}
	if !Asked("MiniTest") {
		t.Fatal("the answer No was not kept")
	}
}

func TestOnSendsLastSessionOnce(t *testing.T) {
	t.Setenv("MINIDECK_ANALYTICS_DIR", t.TempDir())
	got := make(chan batch, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b batch
		body, _ := io.ReadAll(r.Body)
		json.Unmarshal(body, &b)
		got <- b
		w.WriteHeader(204)
	}))
	defer srv.Close()
	t.Setenv("MINIDECK_ANALYTICS_URL", srv.URL)
	restart()
	if err := Set("MiniTest", true); err != nil {
		t.Fatal(err)
	}
	if On("MiniOther") || Asked("MiniOther") {
		t.Fatal("turning one app on turned another on")
	}
	Start("MiniTest")
	Screen("Home")
	Screen("Settings")
	Event("refresh", map[string]string{"source": "button"})
	Close()
	select {
	case b := <-got:
		t.Fatalf("the first session posted at once: %+v", b)
	case <-time.After(50 * time.Millisecond):
	}
	restart()
	Start("MiniTest")
	var b batch
	select {
	case b = <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("the second start did not post the first session")
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(b.InstallID) {
		t.Fatalf("install ID %q is not a random UUID", b.InstallID)
	}
	var names []string
	for _, e := range b.Events {
		names = append(names, e.Name+":"+e.Screen)
		if e.TS == 0 {
			t.Fatalf("event %s has no time", e.Name)
		}
	}
	want := "[app_open: screen_open:Home refresh:Settings screen_open:Settings session:]"
	if s := jsonish(names); s != want {
		t.Fatalf("events %s, want %s", s, want)
	}
	if b.App != "MiniTest" || b.Device == "" || b.OS == "" {
		t.Fatalf("batch header %+v", b)
	}
	Close()
	time.Sleep(100 * time.Millisecond)
	restart()
	Start("MiniTest")
	select {
	case b = <-got:
		for _, e := range b.Events {
			if e.Name == "refresh" {
				t.Fatal("the first session was posted twice")
			}
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the third start did not post the second session")
	}
	// Off deletes what is waiting.
	Close()
	Set("MiniTest", false)
	if _, err := os.Stat(queuePath("MiniTest")); err == nil {
		t.Fatal("turning it off left events on the card")
	}
}

func jsonish(s []string) string {
	out := "["
	for i, v := range s {
		if i > 0 {
			out += " "
		}
		out += v
	}
	return out + "]"
}
