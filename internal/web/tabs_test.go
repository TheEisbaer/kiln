package web

import (
	"regexp"
	"strings"
	"testing"
)

// TestTabsPage holds the page to the inspector's tabs: a tablist of tabs and
// panels with their ARIA, a strip that scrolls with no bar and fades on the
// side where more tabs are, tabs that keep their width and are never cut,
// and the hosts' numbers in Runs with thousands separators.
func TestTabsPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`role="tablist"`, `role="tab"`, `role="tabpanel"`, `aria-selected`, `aria-controls`,
		`more-l`, `more-r`, `ResizeObserver`, `scrollbar-width: none`, `flex: 1 0 auto`,
		`num(h.connections)`, `num(Math.round(v))`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	// A label is never cut: no rule of the strip has text-overflow.
	rules := regexp.MustCompile(`(?m)^[^{}\n]*\.cv-tabs[^{}\n]*\{[^}]*\}`).FindAllString(page, -1)
	if len(rules) == 0 {
		t.Fatal("the page has no rule of .cv-tabs")
	}
	for _, r := range rules {
		if strings.Contains(r, "text-overflow") {
			t.Errorf("a rule of .cv-tabs has text-overflow: %s", r)
		}
	}
}
