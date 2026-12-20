// Package analytics sends usage data for one app, and only after the
// person has turned it on for that app. Each app asks on its own first
// run (ui.Screen.AskAnalytics) and has its own row in settings
// (ui.AnalyticsItem); turning one app on turns no other on.
//
// What is sent, and nothing else: a random install ID (made the first
// time any app is turned on, shared by the MiniDeck apps on this card),
// the app's name and version, the device model and Onion version, and
// events: the app opening, each screen opened and for how long, and how
// long the session lasted. The server takes the country from the request
// and does not store the address it came from. Requests pass through
// Cloudflare on the way to the developer's server.
//
// Nothing here waits on the network. Events are kept in a small file and
// posted in the background the next time the app starts; a failed post is
// dropped after a week.
package analytics

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zakijss/minideck/appdir"
	"github.com/zakijss/minideck/atomicfile"
	"github.com/zakijss/minideck/tnet"
	"github.com/zakijss/minideck/version"
)

// URL is where batches are posted.
const URL = "https://minideck-analytics.zaki-jss.workers.dev/v1/events"

// Disclosure is what the first-run question and the settings screen say.
// Keep it in step with the package comment and each app's README.
const Disclosure = "Sends a random install ID, this app's name and version, the device and Onion version, and which screens and features you use and for how long. Your country is taken from the request; your address is not stored. It goes through Cloudflare to the developer's server. Off unless you turn it on."

const maxEvents = 100 // the server's limit for one batch

type event struct {
	Name     string            `json:"name"`
	TS       int64             `json:"ts"`
	Screen   string            `json:"screen,omitempty"`
	Duration int64             `json:"duration_ms,omitempty"`
	Props    map[string]string `json:"props,omitempty"`
}

type batch struct {
	InstallID string  `json:"install_id"`
	App       string  `json:"app"`
	Version   string  `json:"version"`
	Device    string  `json:"device"`
	OS        string  `json:"os"`
	Events    []event `json:"events"`
}

// state is the shared file App/.minideck/analytics.json. An app missing
// from Apps has not been asked yet.
type state struct {
	InstallID string          `json:"install_id,omitempty"`
	Apps      map[string]bool `json:"apps,omitempty"`
}

var (
	mu       sync.Mutex
	app      string
	on       bool
	events   []event
	started  time.Time
	screen   string
	screenAt time.Time
	saving   sync.WaitGroup
	sending  sync.WaitGroup // the background post; only tests wait for it
)

func dir() string {
	if p := os.Getenv("MINIDECK_ANALYTICS_DIR"); p != "" {
		return p
	}
	return filepath.Join(filepath.Dir(appdir.Dir()), ".minideck")
}

func statePath() string { return filepath.Join(dir(), "analytics.json") }

func queuePath(app string) string { return filepath.Join(dir(), "analytics-"+app+".json") }

func load() state {
	var s state
	if b, err := os.ReadFile(statePath()); err == nil {
		json.Unmarshal(b, &s)
	}
	return s
}

// Asked reports whether app's first-run question has been answered.
func Asked(app string) bool {
	_, ok := load().Apps[app]
	return ok
}

// On reports whether the person turned usage data on for app.
func On(app string) bool { return load().Apps[app] }

// Set records the answer for app. Turning it off deletes what was waiting
// to be sent.
func Set(name string, enabled bool) error {
	s := load()
	if s.Apps == nil {
		s.Apps = map[string]bool{}
	}
	s.Apps[name] = enabled
	if enabled && s.InstallID == "" {
		s.InstallID = newID()
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir(), 0755); err != nil {
		return err
	}
	if err := atomicfile.Write(statePath(), append(b, '\n'), 0644); err != nil {
		return err
	}
	mu.Lock()
	defer mu.Unlock()
	if name == app {
		if enabled && !on {
			started, events = time.Now(), nil
			add(event{Name: "app_open"})
		}
		on = enabled
	}
	if !enabled {
		if name == app {
			events = nil
		}
		os.Remove(queuePath(name))
	}
	return nil
}

func newID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// Start begins a session for the app called name: call it once in main,
// after version.Note, and defer Close. When usage data is on it posts what
// the last session left, in the background.
func Start(name string) {
	mu.Lock()
	app, on, started, events = name, On(name), time.Now(), nil
	enabled := on
	if enabled {
		add(event{Name: "app_open"})
	}
	mu.Unlock()
	if enabled {
		sending.Add(1)
		go func() { defer sending.Done(); send(name) }()
	}
}

// Screen notes that the screen called name is now showing. The screen
// before it is recorded with how long it was open.
func Screen(name string) {
	mu.Lock()
	defer mu.Unlock()
	if !on || name == screen {
		return
	}
	closeScreen()
	screen, screenAt = name, time.Now()
	save()
}

// Event records something the person did, such as a feature used. Props
// are short labels, never what the person typed or what they opened.
func Event(name string, props map[string]string) {
	mu.Lock()
	defer mu.Unlock()
	if !on {
		return
	}
	add(event{Name: name, Screen: screen, Props: props})
	save()
}

// Close ends the session and writes it for the next start to send.
func Close() {
	mu.Lock()
	if on {
		closeScreen()
		add(event{Name: "session", Duration: time.Since(started).Milliseconds()})
		save()
	}
	on = false
	mu.Unlock()
	saving.Wait()
}

func closeScreen() {
	if screen != "" {
		events = append(events, event{Name: "screen_open", TS: screenAt.Unix(), Screen: screen, Duration: time.Since(screenAt).Milliseconds()})
		screen = ""
	}
}

func add(e event) {
	if e.TS == 0 {
		e.TS = time.Now().Unix()
	}
	events = append(events, e)
}

// save writes the queue off the caller's goroutine: a card write can take
// a moment and a screen must not wait for it. Called with mu held.
func save() {
	name := app
	saving.Add(1)
	go func() {
		defer saving.Done()
		writeQueue(name)
	}()
}

// queue is an app's file of events waiting to be sent: those of earlier
// sessions, and this session's so far.
type queue struct {
	Earlier []event `json:"earlier"`
	Session []event `json:"session"`
}

var (
	fileMu  sync.Mutex
	rotated bool // this process has moved the last session's events to Earlier
)

// readQueue reads name's file. The first read in a process finds the last
// session's events under Session and moves them to Earlier. Called with
// fileMu held.
func readQueue(name string) queue {
	var q queue
	if b, err := os.ReadFile(queuePath(name)); err == nil {
		json.Unmarshal(b, &q)
	}
	if !rotated {
		rotated = true
		q.Earlier, q.Session = append(q.Earlier, q.Session...), nil
	}
	if over := len(q.Earlier) - maxEvents; over > 0 {
		q.Earlier = q.Earlier[over:] // the newest are kept
	}
	return q
}

func (q queue) write(name string) {
	b, _ := json.Marshal(q)
	os.MkdirAll(dir(), 0755)
	atomicfile.Write(queuePath(name), b, 0644)
}

// writeQueue puts this session's events, as they are now, in the app's
// file. Writes take fileMu before copying, so a later one never loses to
// an earlier one.
func writeQueue(name string) {
	fileMu.Lock()
	defer fileMu.Unlock()
	mu.Lock()
	session := append([]event(nil), events...)
	mu.Unlock()
	if session == nil {
		return // turned off since: Set deleted the file
	}
	if len(session) > maxEvents {
		session = session[len(session)-maxEvents:]
	}
	q := readQueue(name)
	q.Session = session
	q.write(name)
}

// send posts what earlier sessions left for name, once. It is dropped on
// success, when the server says the batch is bad, or after a week.
func send(name string) {
	fileMu.Lock()
	q := readQueue(name)
	fi, _ := os.Stat(queuePath(name))
	fileMu.Unlock()
	id := load().InstallID
	if len(q.Earlier) == 0 || id == "" {
		return
	}
	body, _ := json.Marshal(batch{InstallID: id, App: name, Version: version.Version, Device: Device(), OS: Onion(), Events: q.Earlier})
	done := post(body) || (fi != nil && time.Since(fi.ModTime()) > 7*24*time.Hour)
	fileMu.Lock()
	defer fileMu.Unlock()
	if !done || !On(name) { // kept for the next start; or turned off meanwhile, and Set deleted the file
		return
	}
	q = readQueue(name)
	q.Earlier = nil
	q.write(name)
}

// post reports whether the server took the batch, or refused it for good.
func post(body []byte) bool {
	u := URL
	if v := os.Getenv("MINIDECK_ANALYTICS_URL"); v != "" {
		u = v
	}
	req, err := http.NewRequest("POST", u, bytes.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := tnet.Client(8 * time.Second).Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 204 || resp.StatusCode == 400 || resp.StatusCode == 413
}

// Device names the handheld from Onion's model file.
func Device() string {
	switch strings.TrimSpace(readFile("/tmp/deviceModel")) {
	case "354":
		return "Miyoo Mini Plus"
	case "283":
		return "Miyoo Mini"
	case "285":
		return "Miyoo Mini Flip"
	}
	return "unknown"
}

// Onion is the installed Onion version, as "Onion 4.4.0".
func Onion() string {
	if v := strings.TrimSpace(readFile("/mnt/SDCARD/.tmp_update/onionVersion/version.txt")); v != "" && len(v) <= 40 {
		return "Onion " + v
	}
	return "unknown"
}

func readFile(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}
