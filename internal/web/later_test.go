package web

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/internal/store"
)

// specWaiting writes a card whose spec, the text, waits for approval.
func (f *fixture) specWaiting(t *testing.T, run, spec string) int64 {
	t.Helper()
	id := f.card(t, "A big card", store.State{Stage: store.Spec, WaitsFor: store.Run})
	if err := f.store.AddRun(store.RunRow{ID: run, Card: id, Commit: "c0ffee", Model: "claude-opus-5-5", Effort: "high"}, 8); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.EndRun(run, store.Finished, "exit 0", store.State{Stage: store.Spec, WaitsFor: store.Approval}, store.Cost{}, ptr(spec)); err != nil {
		t.Fatal(err)
	}
	return id
}

// splitSpec is a spec with the section of later cards.
const splitSpec = "# Spec\n\n## 1. What will be built\n\n1. The first part.\n\n## Later cards\n\n" +
	"### Later card 1: feat: the second part\n\nOutcome: two.\n\n### Later card 2: feat: the third part\n\nOutcome: three.\n"

// TestApproveLater approves a spec with two later cards twice: 200 then 409,
// and the two cards are posted once, chained, each with the card as its
// origin, which the card's JSON names.
func TestApproveLater(t *testing.T) {
	f := newFixture(t)
	id := f.specWaiting(t, "r1", splitSpec)
	path := fmt.Sprintf("/api/cards/%d", id)
	if w := f.do(t, "POST", path+"/decide", `{"action":"approve"}`); w.Code != 200 {
		t.Fatalf("the approval: %d %s", w.Code, w.Body)
	}
	if w := f.do(t, "POST", path+"/decide", `{"action":"approve"}`); w.Code != 409 {
		t.Errorf("the repeated approval: %d %s", w.Code, w.Body)
	}
	c := decode[cardJSON](t, f.do(t, "GET", path, ""))
	if len(c.Later) != 2 || c.Origin != 0 {
		t.Fatalf("the card's later cards %v, origin %d", c.Later, c.Origin)
	}
	a, b := c.Later[0], c.Later[1]
	if b, _ := f.store.Board(); len(b) != 3 {
		t.Errorf("%d cards on the board, want 3", len(b))
	}
	last := c.History[len(c.History)-1]
	if last.Reason != fmt.Sprintf("%s#%d, #%d", store.PostedPrefix, a, b) || last.Note != "" {
		t.Errorf("the approval's entry: %+v", last)
	}
	for i, tc := range []struct {
		id, predecessor int64
		text            string
	}{{a, id, "feat: the second part\n\nOutcome: two."}, {b, a, "feat: the third part\n\nOutcome: three."}} {
		l := decode[cardJSON](t, f.do(t, "GET", fmt.Sprintf("/api/cards/%d", tc.id), ""))
		if l.Origin != id || l.Later == nil || len(l.Later) != 0 || l.Text != tc.text || l.Repo != store.KilnRepo ||
			l.Stage != store.Backlog || l.WaitsFor != store.Room || !reflect.DeepEqual(l.Predecessors, []int64{tc.predecessor}) {
			t.Errorf("later card %d: %+v, origin %d, later %v, text %q", i+1, l.tileJSON, l.Origin, l.Later, l.Text)
		}
	}
	if named := decode[cardJSON](t, f.do(t, "GET", fmt.Sprintf("/api/cards/%d", a), "")).NamedBy; len(named) != 1 || named[0].ID != b {
		t.Errorf("the first later card is named by %v", named)
	}
}

// TestApproveLaterMalformed approves a spec whose section cannot be read: the
// approval goes through, nothing is posted, and the entry says why. A card
// without the section, and one without a spec, post none, and have an empty
// list of later cards.
func TestApproveLaterMalformed(t *testing.T) {
	f := newFixture(t)
	bad := strings.Replace(splitSpec, "Later card 2:", "Later card 3:", 1)
	id := f.specWaiting(t, "r1", bad)
	path := fmt.Sprintf("/api/cards/%d", id)
	if w := f.do(t, "POST", path+"/decide", `{"action":"approve","note":"go"}`); w.Code != 200 {
		t.Fatalf("the approval: %d %s", w.Code, w.Body)
	}
	c := decode[cardJSON](t, f.do(t, "GET", path, ""))
	last := c.History[len(c.History)-1]
	if c.Stage != store.Implement || c.WaitsFor != store.Run || len(c.Later) != 0 ||
		last.Reason != store.NotPostedPrefix+"entry 2 is numbered 3" || last.Note != "" || c.Note != "" {
		t.Errorf("the card: %+v, later %v, last entry %+v, note %q", c.tileJSON, c.Later, last, c.Note)
	}

	plain := f.specWaiting(t, "r2", "# Spec\n\n## 1. What will be built\n")
	none := f.card(t, "No spec", store.State{Stage: store.Spec, WaitsFor: store.Approval})
	for _, id := range []int64{plain, none} {
		path := fmt.Sprintf("/api/cards/%d", id)
		if w := f.do(t, "POST", path+"/decide", `{"action":"approve"}`); w.Code != 200 {
			t.Fatalf("the approval of %d: %d %s", id, w.Code, w.Body)
		}
		w := f.do(t, "GET", path, "")
		if c := decode[cardJSON](t, w); c.Later == nil || len(c.Later) != 0 || c.History[len(c.History)-1].Reason != "" {
			t.Errorf("card %d: later %v, %+v", id, c.Later, c.History[len(c.History)-1])
		}
		if !strings.Contains(w.Body.String(), `"later":[]`) {
			t.Errorf("card %d's JSON has no empty list of later cards", id)
		}
	}
	if b, _ := f.store.Board(); len(b) != 3 {
		t.Errorf("%d cards on the board, want 3", len(b))
	}
}

// TestPageLaterPrefixes holds the page's words for an approval's later cards
// to the store's.
func TestPageLaterPrefixes(t *testing.T) {
	f := newFixture(t)
	body := f.do(t, "GET", "/", "").Body.String()
	for name, p := range map[string]string{
		"LATER_POSTED": store.PostedPrefix, "LATER_NOT_POSTED": store.NotPostedPrefix, "LATER_EARLIER": store.EarlierPrefix,
	} {
		if !strings.Contains(body, fmt.Sprintf("const %s = %q;", name, p)) {
			t.Errorf("the page does not hold %s = %q", name, p)
		}
	}
}
