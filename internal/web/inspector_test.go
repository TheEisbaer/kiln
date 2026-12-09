package web

import (
	"regexp"
	"strings"
	"testing"
)

// TestInspectorPage holds the page to the card as an inspector, with sheets
// and alerts for its moves: the inspector beside the content in a wide window
// and over it in a narrow one, the spring, sheets and alerts on glass with
// the app's icon and ⌘↩, the buttons that say what they open, and Escape and
// the reload that wait while a sheet or alert is open. The card's page of
// before, its scrim and its approve field are gone, and so is elapsed().
func TestInspectorPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`id="inspector"`, `@media (min-width: 1100px)`, `var(--spring)`, `@starting-style`,
		`class="sheet glass"`, `class="sheet glass alert"`, `src="/icon.svg"`, `⌘↩`,
		`data-opens`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	for _, bad := range []string{`id="panel"`, `id="scrim"`, `p-approve-note`, `function elapsed`} {
		if strings.Contains(page, bad) {
			t.Errorf("the page still has %s", bad)
		}
	}
	// Escape and the reload for a new build wait while any sheet or alert is
	// open.
	for name, re := range map[string]*regexp.Regexp{
		"the keydown handler": regexp.MustCompile(`document\.addEventListener\("keydown", \(e\) => \{\n\s*if \(document\.querySelector\("dialog\[open\]"\)\) return;`),
		"reloadFor":           regexp.MustCompile(`(?s)function reloadFor\(build\) \{.*?if \(document\.querySelector\("dialog\[open\]"\)\) return false;.*?\n\}`),
	} {
		if !re.MatchString(page) {
			t.Errorf("%s does not test document.querySelector(\"dialog[open]\")", name)
		}
	}
}
