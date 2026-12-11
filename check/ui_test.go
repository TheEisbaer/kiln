package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/internal/store"
	"github.com/TheEisbaer/kiln/internal/web"
)

func TestUIServer(t *testing.T) {
	page, policy, err := web.ReadPage("../internal/web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	dir := "../internal/web/testdata/ui/normal"
	f, err := readUIFixture(dir, "normal")
	if err != nil {
		t.Fatal(err)
	}
	if f.card() != "35" {
		t.Fatalf("the fixture's card is %q, want 35", f.card())
	}
	srv := httptest.NewServer(uiServer(page, policy, f))
	defer srv.Close()

	do := func(method, path string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		for h, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Cache-Control": "no-store"} {
			if got := resp.Header.Get(h); got != want {
				t.Errorf("%s %s: %s is %q, want %q", method, path, h, got, want)
			}
		}
		return resp, body
	}
	file := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	resp, body := do("GET", "/")
	if resp.StatusCode != 200 || !bytes.Equal(body, page) {
		t.Errorf("GET /: %d, and the body is the page: %v", resp.StatusCode, bytes.Equal(body, page))
	}
	if got := resp.Header.Get("Content-Security-Policy"); got != policy {
		t.Errorf("GET /: the policy is %q, want %q", got, policy)
	}
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("GET /: X-Frame-Options is %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("GET /: Content-Type is %q", got)
	}

	for _, path := range []string{"/manifest.webmanifest", "/icon.svg", "/icon-512.png"} {
		want, wantType, _ := web.Asset(path)
		resp, body := do("GET", path)
		if resp.StatusCode != 200 || !bytes.Equal(body, want) || resp.Header.Get("Content-Type") != wantType {
			t.Errorf("GET %s: %d %q, and the body is web.Asset's: %v", path, resp.StatusCode, resp.Header.Get("Content-Type"), bytes.Equal(body, want))
		}
	}

	for path, want := range map[string][]byte{"/api/board": file("board.json"), "/api/cards/35": file("cards/35.json")} {
		resp, body := do("GET", path)
		if resp.StatusCode != 200 || !bytes.Equal(body, want) {
			t.Errorf("GET %s: %d, and the body is the file's: %v", path, resp.StatusCode, bytes.Equal(body, want))
		}
	}

	for path, id := range map[string]string{"/api/cards/12x": "12x", "/api/cards/36": "36"} {
		resp, body := do("GET", path)
		var got struct{ Error string }
		if err := json.Unmarshal(body, &got); err != nil || resp.StatusCode != 404 || got.Error != "there is no card "+id+" in the fixture" {
			t.Errorf("GET %s: %d %s, want 404 with the fixture's error", path, resp.StatusCode, body)
		}
	}
	for _, path := range []string{"/favicon.ico", "/api/boards", "/index.html"} {
		if resp, _ := do("GET", path); resp.StatusCode != 404 {
			t.Errorf("GET %s: %d, want 404", path, resp.StatusCode)
		}
	}
	for _, path := range []string{"/api/cards", "/api/cards/35/decide", "/"} {
		if resp, _ := do("POST", path); resp.StatusCode != 403 {
			t.Errorf("POST %s: %d, want 403", path, resp.StatusCode)
		}
	}
}

// standIn is a stand-in for node: it writes the files named by UI_NAMES into
// its second argument, but UI_SKIP, unless UI_EXIT is set; then it prints a
// line and exits with it. It keeps its arguments in UI_ARGS.
const standIn = `#!/bin/sh
printf '%s\n' "$@" >"$UI_ARGS"
if [ -n "$UI_EXIT" ]; then
    echo "the stand-in fails"
    exit "$UI_EXIT"
fi
for name in $UI_NAMES; do
    [ "$name" = "$UI_SKIP" ] || : >"$2/$name"
done
`

func TestUIShots(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "node"), []byte(standIn), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	var fixtures []uiFixture
	for _, name := range uiFixtureNames {
		f, err := readUIFixture(filepath.Join("..", "internal", "web", "testdata", "ui", name), name)
		if err != nil {
			t.Fatal(err)
		}
		fixtures = append(fixtures, f)
	}
	names := uiShotNames(fixtures)
	if len(names) != 328 {
		t.Fatalf("%d names, want 328", len(names))
	}
	argsFile := filepath.Join(t.TempDir(), "args")
	t.Setenv("UI_ARGS", argsFile)
	t.Setenv("UI_NAMES", strings.Join(names, " "))

	shots := func(t *testing.T, skip, exit string) (string, string, error) {
		t.Helper()
		t.Setenv("UI_SKIP", skip)
		t.Setenv("UI_EXIT", exit)
		dir := filepath.Join(t.TempDir(), "shots")
		var out bytes.Buffer
		err := uiShots("..", dir, &out)
		return dir, out.String(), err
	}

	t.Run("every file", func(t *testing.T) {
		dir, out, err := shots(t, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if want := "328 screenshots in " + dir; !strings.Contains(out, want) {
			t.Errorf("the output lacks %q:\n%s", want, out)
		}
		args, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(args)), "\n")
		if len(lines) != 6 || lines[0] != filepath.Join("..", "check", "ui", "shots.js") || lines[1] != dir {
			t.Fatalf("node's arguments are %q", lines)
		}
		for i, want := range []string{"normal=http://127.0.0.1:*=35=overview,documents,runs", "worst=http://127.0.0.1:*=2018=overview,comments,documents,change,runs", "empty=http://127.0.0.1:*", "flight=http://127.0.0.1:*=2025=overview,documents,runs"} {
			if ok, _ := filepath.Match(want, lines[2+i]); !ok {
				t.Errorf("node's argument %q does not match %q", lines[2+i], want)
			}
		}
	})

	t.Run("a file missing", func(t *testing.T) {
		_, _, err := shots(t, "empty-webkit-dark-800.png", "")
		if err == nil || !strings.Contains(err.Error(), "1 of 328 screenshots are missing") || !strings.Contains(err.Error(), "\nempty-webkit-dark-800.png") {
			t.Errorf("the error is %v, want empty-webkit-dark-800.png named as missing", err)
		}
	})

	t.Run("node fails", func(t *testing.T) {
		_, out, err := shots(t, "", "3")
		if err == nil || !strings.Contains(err.Error(), "exit status 3") || !strings.Contains(err.Error(), "the stand-in fails") {
			t.Errorf("the error is %v, want node's exit and its output", err)
		}
		if !strings.Contains(out, "the stand-in fails") {
			t.Errorf("node's output is not shown: %q", out)
		}
	})

	t.Run("old files", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "shots")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"normal-chromium-light-1440.png", "foreign.png"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte("old"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("UI_SKIP", "normal-chromium-light-1440.png")
		t.Setenv("UI_EXIT", "")
		err := uiShots("..", dir, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "\nnormal-chromium-light-1440.png") {
			t.Errorf("the error is %v, want the old shot removed and named as missing", err)
		}
		if b, err := os.ReadFile(filepath.Join(dir, "foreign.png")); err != nil || string(b) != "old" {
			t.Errorf("a foreign file was touched: %q, %v", b, err)
		}
	})
}

// TestUIMeasures runs the screenshot script on a page that breaks each
// measured rule once, beside controls that must pass, with every measured
// rule on: each measure must fire, and no control may be reported.
func TestUIMeasures(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Fatal("node and the browsers are needed; the toolchain image has them")
	}
	var out bytes.Buffer
	err := uiRun(filepath.Join("testdata", "ui", "index.html"), filepath.Join("testdata", "ui"), []string{"broken"},
		[]int{7, 8, 10, 11, 13, 15, 16, 18}, filepath.Join("ui", "shots.js"), t.TempDir(), &out)
	if err == nil {
		t.Errorf("the run passed on a page that breaks every rule:\n%s", out.String())
	}
	got := out.String()
	if err != nil {
		got += "\n" + err.Error()
	}
	for _, m := range []struct {
		rule    int
		element string // the element's description, when the what alone is not enough
		what    string
	}{
		{7, "", "has items of more than one font weight"},
		{8, "", "is cut"},
		{8, "", "takes more than one line"},
		{8, "", `ends in "…"`},
		{10, "", `ends in "…"`},
		{11, "the page", "scrolls without scrollbar-gutter: stable"},
		{11, "div.r11", "scrolls without scrollbar-gutter: stable"},
		{13, "", `"↗" is on a line of its own`},
		{15, "", "is broken over lines"},
		{15, "", "is cut"},
		{15, "", "has no thousands separator"},
		{16, "", `"·" starts a line`},
		{16, "", `"·" of ::before starts a line`},
		{18, "the page", "scrolls sideways"},
		{18, "div.r18", "scrolls sideways"},
		{18, "div#board", "ends without a margin after its last column"},
	} {
		prefix := "FAIL rule " + strconv.Itoa(m.rule) + ": broken "
		found := false
		for _, line := range strings.Split(got, "\n") {
			// The element follows the place, and its text, when it has
			// one, stands between it and the what.
			if strings.HasPrefix(line, prefix) && strings.Contains(line, m.what) &&
				(m.element == "" || strings.Contains(line, ": "+m.element+" ")) {
				found = true
				break
			}
		}
		if !found {
			if m.element != "" {
				t.Errorf("rule %d: %s %q was not reported", m.rule, m.element, m.what)
			} else {
				t.Errorf("rule %d: %q was not reported", m.rule, m.what)
			}
		}
	}
	for _, control := range []string{"ok-names", "ok-diff", "ok-bits", "ok-tile", `"Inside ↗"`} {
		for _, line := range strings.Split(got, "\n") {
			if strings.Contains(line, "rule ") && strings.Contains(line, control) {
				t.Errorf("a control was reported: %s", line)
			}
		}
	}
	if t.Failed() {
		t.Logf("the output:\n%s", got)
	}
}

// TestUITabs holds uiTabs to the page's rule for the inspector's tabs, on the
// fixtures and on small answers.
func TestUITabs(t *testing.T) {
	for name, want := range map[string]string{
		"normal": "overview,documents,runs",
		"worst":  "overview,comments,documents,change,runs",
		"flight": "overview,documents,runs",
	} {
		f, err := readUIFixture(filepath.Join("..", "internal", "web", "testdata", "ui", name), name)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(f.tabs, ","); got != want {
			t.Errorf("fixture %s: the tabs are %s, want %s", name, got, want)
		}
	}
	entry := func(reason string) string {
		b, err := json.Marshal(reason)
		if err != nil {
			t.Fatal(err)
		}
		return `{"history":[{"reason":"exit 0, result success, 1 turns, $0.0100, not saved"},{"reason":` + string(b) + `}]}`
	}
	fence := "\n\n```text\n=== someone, 2026-12-09T10:00:00Z\nthe text\n```"
	for card, want := range map[string]string{
		`{}`:         "overview",
		`{"run":{}}`: "overview,runs",
		`{"run":null,"change":null,"runs":null,"documents":[]}`:                       "overview",
		`{"documents":[{"kind":"spec"}],"change":{"branch":"b"},"runs":[{"id":"r"}]}`: "overview,documents,change,runs",
		entry(store.ReviewReason):                                "overview",
		entry(store.ReviewReason + fence):                        "overview,comments",
		entry(store.LaterFeedbackReason + fence):                 "overview,comments",
		entry(store.CheckFailedReason + fence):                   "overview",
		entry("an editor's note: " + store.ReviewReason + fence): "overview",
	} {
		tabs, err := uiTabs([]byte(card))
		if err != nil {
			t.Errorf("%s: %v", card, err)
			continue
		}
		if got := strings.Join(tabs, ","); got != want {
			t.Errorf("%s: the tabs are %s, want %s", card, got, want)
		}
	}
	if _, err := uiTabs([]byte(`{"history":`)); err == nil {
		t.Error("an answer that is not JSON gives tabs")
	}
}
