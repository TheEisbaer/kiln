package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestPartsPage holds the page to the inspector's history, documents and
// change in the mockup's layout: the history's entries with their quote that
// wraps and their facts, the Documents' segmented control whose items keep
// their width, the change's names cut with "…", and .file pre the one part
// that scrolls sideways, as check/ui/shots.js's measure allows.
func TestPartsPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`class="hist"`, `h-note`, `h-quote`, `h-meta`, `docs-nav`, `warnline`, `p-doc-`, `chosenKind`,
		`icon("warning", true)`, `icon("spec")`, `icon("pr")`, `aria-label", "Workflow file"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	for _, gone := range []string{`class="timeline"`, `.timeline`, `class="workflows"`, `"workflows")`, `tag("workflow"`} {
		if strings.Contains(page, gone) {
			t.Errorf("the page still has %s", gone)
		}
	}
	style := regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindStringSubmatch(page)
	if style == nil {
		t.Fatal("the page has no <style>")
	}
	// Every rule of the style, at-rules' inner ones included, comments out.
	css := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(style[1], "")
	rules := regexp.MustCompile(`[^{}]*\{[^{}]*\}`).FindAllString(css, -1)
	of := func(sel string) []string {
		var got []string
		for _, r := range rules {
			for _, s := range strings.Split(r[:strings.Index(r, "{")], ",") {
				if strings.Contains(s, sel) {
					got = append(got, r)
					break
				}
			}
		}
		return got
	}
	quote := strings.Join(of(".h-quote"), "\n")
	for _, want := range []string{"max-height", "scrollbar-gutter: stable", "white-space: pre-wrap", "overflow-wrap: anywhere", "var(--mono)"} {
		if !strings.Contains(quote, want) {
			t.Errorf("the rules of .h-quote lack %s: %s", want, quote)
		}
	}
	nav := of(".docs-nav")
	if len(nav) == 0 {
		t.Error("the page has no rule of .docs-nav")
	}
	for _, r := range nav {
		if strings.Contains(r, "text-overflow") {
			t.Errorf("a rule of .docs-nav has text-overflow: %s", r)
		}
		if strings.Contains(r, "aria-selected") && regexp.MustCompile(`font-weight|padding|border-width`).MatchString(r[strings.Index(r, "{"):]) {
			t.Errorf("a rule of the selected kind changes its width: %s", r)
		}
	}
	for _, sel := range []string{".change-branch", ".change-path", ".file .path"} {
		if !strings.Contains(strings.Join(of(sel), "\n"), "text-overflow: ellipsis") {
			t.Errorf("the rules of %s lack text-overflow: ellipsis", sel)
		}
	}
	if !regexp.MustCompile(`(?m)^\s*\.file pre \{`).MatchString(css) {
		t.Error("no rule's selector is .file pre, the one the measure lets scroll sideways")
	}
	shots, err := os.ReadFile("../../check/ui/shots.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`'#inspector .cv-panel[role="tabpanel"]'`, `.file pre`} {
		if !strings.Contains(string(shots), want) {
			t.Errorf("check/ui/shots.js lacks %s", want)
		}
	}
}
