package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/TheEisbaer/kiln/internal/store"
	"github.com/TheEisbaer/kiln/internal/web"
)

// uiStep is the name of the check's step that takes the page's screenshots.
const uiStep = "the page in Chromium and WebKit with the fixtures"

// The screenshots: every fixture of internal/web/testdata/ui, in each engine,
// scheme and width, and for each fixture that has a card its inspector, each
// of its tabs, a sheet and an alert; a card with a run in flight has no move,
// so it has no sheet and no alert.
var (
	uiFixtureNames = []string{"normal", "worst", "empty", "flight"}
	uiEngines      = []string{"chromium", "webkit"}
	uiSchemes      = []string{"light", "dark"}
	uiWidths       = []string{"1440", "1024", "800"}
)

// uiTimeout is how long the screenshot script may take in all.
const uiTimeout = 5 * time.Minute

// uiFixture is a fixture as the fixture server serves it: its board answer,
// and its card answers by ID; tabs are the inspector's tabs of its card, and
// flight says that the card has a run in flight.
type uiFixture struct {
	name   string
	board  []byte
	cards  map[string][]byte
	tabs   []string
	flight bool
}

// card is the ID of the fixture's card, "" for none.
func (f uiFixture) card() string {
	for id := range f.cards {
		return id
	}
	return ""
}

// readUIFixture reads a fixture's directory: board.json, and cards/<id>.json
// for each card answer.
func readUIFixture(dir, name string) (uiFixture, error) {
	f := uiFixture{name: name, cards: map[string][]byte{}}
	var err error
	if f.board, err = os.ReadFile(filepath.Join(dir, "board.json")); err != nil {
		return f, fmt.Errorf("fixture %s: %w", name, err)
	}
	files, err := filepath.Glob(filepath.Join(dir, "cards", "*.json"))
	if err != nil {
		return f, err
	}
	for _, file := range files {
		id := strings.TrimSuffix(filepath.Base(file), ".json")
		if !uiDigits(id) {
			return f, fmt.Errorf("fixture %s: %s is not named after a card's ID", name, file)
		}
		if f.cards[id], err = os.ReadFile(file); err != nil {
			return f, fmt.Errorf("fixture %s: %w", name, err)
		}
	}
	if len(f.cards) > 1 {
		return f, fmt.Errorf("fixture %s: %d card answers, at most one is shot", name, len(f.cards))
	}
	if id := f.card(); id != "" {
		if f.tabs, err = uiTabs(f.cards[id]); err != nil {
			return f, fmt.Errorf("fixture %s: card %s: %w", name, id, err)
		}
		var c struct {
			Run json.RawMessage `json:"run"`
		}
		if err := json.Unmarshal(f.cards[id], &c); err != nil {
			return f, fmt.Errorf("fixture %s: card %s: %w", name, id, err)
		}
		f.flight = len(c.Run) > 0 && string(c.Run) != "null"
	}
	return f, nil
}

// uiTabs are the inspector's tabs of a card answer, by the page's rule
// (tabsOf in index.html): Overview always; Comments when an entry of the
// history keeps a reviewer's comments, its reason store.ReviewReason or
// store.LaterFeedbackReason followed by an empty line and a fence; Documents
// with a document; Change with a change; Runs with a run, or one in flight.
func uiTabs(card []byte) ([]string, error) {
	var c struct {
		History []struct {
			Reason string `json:"reason"`
		} `json:"history"`
		Documents []json.RawMessage `json:"documents"`
		Change    json.RawMessage   `json:"change"`
		Runs      []json.RawMessage `json:"runs"`
		Run       json.RawMessage   `json:"run"`
	}
	if err := json.Unmarshal(card, &c); err != nil {
		return nil, err
	}
	given := func(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" }
	tabs := []string{"overview"}
	for _, e := range c.History {
		if strings.HasPrefix(e.Reason, store.ReviewReason+"\n\n```") || strings.HasPrefix(e.Reason, store.LaterFeedbackReason+"\n\n```") {
			tabs = append(tabs, "comments")
			break
		}
	}
	if len(c.Documents) > 0 {
		tabs = append(tabs, "documents")
	}
	if given(c.Change) {
		tabs = append(tabs, "change")
	}
	if len(c.Runs) > 0 || given(c.Run) {
		tabs = append(tabs, "runs")
	}
	return tabs, nil
}

// uiDigits says whether s is one or more decimal digits.
func uiDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// uiServer serves the page and a fixture's answers as the core serves the
// page and its API: GET / the page with its policy, GET /api/board the board,
// GET /api/cards/{id} a card, and the manifest and the icon files from
// web.Asset. Anything else is 404, and a POST 403. It is
// test data only: the core has no flag, route or path that serves it.
func uiServer(page []byte, policy string, f uiFixture) http.Handler {
	fail := func(w http.ResponseWriter, status int, msg string) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}
	answer := func(w http.ResponseWriter, body []byte) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Write(body)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		id, isCard := strings.CutPrefix(r.URL.Path, "/api/cards/")
		assetBody, assetType, isAsset := web.Asset(r.URL.Path)
		switch {
		case r.Method == http.MethodPost:
			fail(w, http.StatusForbidden, "the fixture server takes no POST")
		case r.Method != http.MethodGet:
			fail(w, http.StatusNotFound, "not found")
		case isAsset:
			w.Header().Set("Content-Type", assetType)
			w.Write(assetBody)
		case r.URL.Path == "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", policy)
			w.Header().Set("X-Frame-Options", "DENY")
			w.Write(page)
		case r.URL.Path == "/api/board":
			answer(w, f.board)
		case isCard && uiDigits(id) && f.cards[id] != nil:
			answer(w, f.cards[id])
		case isCard:
			fail(w, http.StatusNotFound, "there is no card "+id+" in the fixture")
		default:
			fail(w, http.StatusNotFound, "not found")
		}
	})
}

// uiShotNames are the files the screenshot script writes for the fixtures:
// per engine, scheme and width the Inbox and the board, and for a fixture
// with a card its inspector, each of its tabs (<…>-card-<tab>.png), a sheet
// and an alert, the last two not for a card with a run in flight; and, per fixture, engine and scheme, the board at 2,000
// pixels (<…>-2000-board.png), taken in the context of 1440.
func uiShotNames(fixtures []uiFixture) []string {
	var names []string
	for _, f := range fixtures {
		for _, e := range uiEngines {
			for _, s := range uiSchemes {
				names = append(names, f.name+"-"+e+"-"+s+"-2000-board.png")
				for _, w := range uiWidths {
					base := f.name + "-" + e + "-" + s + "-" + w
					names = append(names, base+".png", base+"-board.png")
					if f.card() != "" {
						names = append(names, base+"-card.png")
						for _, tab := range f.tabs {
							names = append(names, base+"-card-"+tab+".png")
						}
						if !f.flight {
							names = append(names, base+"-card-sheet.png", base+"-card-alert.png")
						}
					}
				}
			}
		}
	}
	return names
}

// tail keeps the last bytes written to it.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

const tailMax = 4 << 10

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > tailMax {
		t.buf = t.buf[len(t.buf)-tailMax:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// uiShots takes the page's screenshots into dir, from the repo at root: it
// serves each fixture on a loopback port of its own and runs
// check/ui/shots.js with node, giving it each fixture's card and that card's
// tabs (uiTabs), in a process group of its own that is killed
// when the script ends or after uiTimeout. Before, it removes from dir the
// files it is about to write, and nothing else; after, it fails on any of
// them missing.
func uiShots(root, dir string, out io.Writer) error {
	return uiRun(filepath.Join(root, "internal", "web", "index.html"),
		filepath.Join(root, "internal", "web", "testdata", "ui"), uiFixtureNames, nil,
		filepath.Join(root, "check", "ui", "shots.js"), dir, out)
}

// uiRun is uiShots for any page: the page file, the directory that holds the
// fixtures' directories, their names, and the script. A non-nil on is the list
// of the rules to turn on, which it passes as --on=; nil leaves the list to
// the script's own file.
func uiRun(pageFile, fixturesDir string, fixtureNames []string, on []int, script, dir string, out io.Writer) error {
	page, policy, err := web.ReadPage(pageFile)
	if err != nil {
		return err
	}
	var fixtures []uiFixture
	for _, name := range fixtureNames {
		f, err := readUIFixture(filepath.Join(fixturesDir, name), name)
		if err != nil {
			return err
		}
		fixtures = append(fixtures, f)
	}
	names := uiShotNames(fixtures)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, n := range names {
		if err := os.Remove(filepath.Join(dir, n)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	node, err := exec.LookPath("node")
	if err != nil {
		return fmt.Errorf("node is not found (%v): the screenshots are taken in the toolchain image, which has node and the browsers; run the check there, with check/in-image", err)
	}

	args := []string{script, dir}
	if on != nil {
		list := make([]string, len(on))
		for i, n := range on {
			list[i] = strconv.Itoa(n)
		}
		args = append(args, "--on="+strings.Join(list, ","))
	}
	for _, f := range fixtures {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return err
		}
		srv := &http.Server{Handler: uiServer(page, policy, f), ReadHeaderTimeout: 10 * time.Second}
		go srv.Serve(l)
		defer srv.Close()
		arg := f.name + "=http://" + l.Addr().String()
		if id := f.card(); id != "" {
			arg += "=" + id + "=" + strings.Join(f.tabs, ",")
		}
		args = append(args, arg)
	}

	last := &tail{}
	w := io.MultiWriter(out, last)
	cmd := exec.Command(node, args...)
	cmd.Stdout, cmd.Stderr = w, w
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	group := -cmd.Process.Pid
	var timedOut bool
	var mu sync.Mutex
	timer := time.AfterFunc(uiTimeout, func() {
		mu.Lock()
		timedOut = true
		mu.Unlock()
		syscall.Kill(group, syscall.SIGKILL)
	})
	err = cmd.Wait()
	timer.Stop()
	// Nothing of the script outlives it, a browser it left included.
	syscall.Kill(group, syscall.SIGKILL)
	mu.Lock()
	late := timedOut
	mu.Unlock()
	switch {
	case late:
		return fmt.Errorf("node was killed after %v; its last output:\n%s", uiTimeout, last)
	case err != nil:
		return fmt.Errorf("node: %v; its last output:\n%s", err, last)
	}

	var missing []string
	for _, n := range names {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%d of %d screenshots are missing in %s:\n%s", len(missing), len(names), dir, strings.Join(missing, "\n"))
	}
	fmt.Fprintf(out, "%d screenshots in %s\n", len(names), dir)
	return nil
}

// uiCheck is the check's step: the screenshots go to $KILN_UI_SHOTS when it
// is set, and to a new directory otherwise, whose path it prints.
func uiCheck() error {
	dir := os.Getenv("KILN_UI_SHOTS")
	if dir == "" {
		d, err := os.MkdirTemp("", "kiln-ui-")
		if err != nil {
			return err
		}
		dir = d
		fmt.Printf("the screenshots go to %s\n", dir)
	}
	return uiShots(".", dir, os.Stdout)
}
