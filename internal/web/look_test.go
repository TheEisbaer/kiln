package web

import (
	"regexp"
	"strings"
	"testing"
)

// TestLookPage holds the page's text to what the look of the card's page
// needs: the interventions row always shown, a time with no seconds, the
// icons the inspector's headings, chip and kinds use, and filled leads. What a
// browser shows of them is judged in check/ui/shots.js.
func TestLookPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	if regexp.MustCompile(`id="p-interventions-row"[^>]*\bhidden`).MatchString(page) {
		t.Error(`the row p-interventions-row is hidden in the page`)
	}
	if strings.Contains(page, "!(c.interventions > 0)") {
		t.Error("the page hides the interventions row of a card with none")
	}
	body := regexp.MustCompile(`(?s)function when\(.*?\n\}`).FindString(page)
	if body == "" {
		t.Fatal("the page has no function when")
	}
	if strings.Contains(body, "second") {
		t.Errorf("when writes seconds: %s", body)
	}
	for _, name := range []string{"history", "code", "backlog", "review", "edit", "implement", "done"} {
		if !regexp.MustCompile(`(?m)^  ` + name + `: \[`).MatchString(page) {
			t.Errorf("ICONS has no %s", name)
		}
	}
	if !strings.Contains(page, "l.append(icon(name, true))") {
		t.Error("leadOf does not draw its icon filled")
	}
}
