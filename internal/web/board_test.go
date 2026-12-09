package web

import (
	"strings"
	"testing"
)

// TestBoardPage holds the board's words on the page: the tile is a button
// with its state line's words, the open card's ring and an empty column's
// "No cards".
func TestBoardPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`function stateOf(c)`,
		`"Running"`, `"Waits for a run"`, `"Waits for your approval"`, `"Publish needs your yes"`,
		`"Predecessor dropped"`, `"Not started"`, `"Reviewers commented"`, `"Needs you"`,
		`"Queued after "`, `" more"`, `"Queued, at the limit"`, `"Waits for the Git host"`,
		`"Dropped"`, `"Merged"`, `"Done"`,
		`el("button", "tile"`, `"aria-current"`, `.tile[aria-current="true"]`, `"No cards"`,
		`"Work item #"`, `-webkit-line-clamp: 3`, `function markOpen()`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}
