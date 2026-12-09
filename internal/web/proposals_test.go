package web

import (
	"database/sql"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/TheEisbaer/kiln/internal/store"
)

// needsYou is where a review that sends the change back leaves a card.
var needsYou = store.State{Stage: store.Review, WaitsFor: store.Developer}

// reviewed writes a card whose review run r<card> sent the change back, so
// that it needs you, and returns the card's ID and the run.
func (f *fixture) reviewed(t *testing.T, text string, docs ...*store.Doc) (int64, string) {
	t.Helper()
	id := f.card(t, text, store.State{Stage: store.Review, WaitsFor: store.Run})
	run := fmt.Sprintf("ab12cd34-%d-1", id)
	if err := f.store.AddRun(store.RunRow{ID: run, Card: id, Commit: "c0ffee", Model: "m", Effort: "high"}, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.EndRun(run, store.Finished, "the review sends the change back; exit 0", needsYou, store.Cost{}, docs...); err != nil {
		t.Fatal(err)
	}
	return id, run
}

// propose writes proposals of a card's review run as that run's end writes
// them, through a connection of its own, so that the board can be read before
// and after.
func (f *fixture) propose(t *testing.T, card int64, run string, titles ...string) {
	t.Helper()
	db, err := sql.Open("sqlite3", f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, title := range titles {
		if _, err := db.Exec(`INSERT INTO proposals (card, run, number, title, text) VALUES (?, ?, ?, ?, ?)`,
			card, run, i+1, title, "The text of "+title+"."); err != nil {
			t.Fatal(err)
		}
	}
}

// runEnd is the time of the entry that ended a run of the card.
func (f *fixture) runEnd(t *testing.T, card int64, run string) *time.Time {
	t.Helper()
	h, err := f.store.History(card)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range h {
		if e.Run == run {
			return &e.At
		}
	}
	t.Fatalf("card %d has no entry of run %s", card, run)
	return nil
}

// decideProposal posts a move on a proposal.
func (f *fixture) decideProposal(t *testing.T, id int64, body string) map[string]any {
	t.Helper()
	w := f.do(t, "POST", fmt.Sprintf("/api/proposals/%d/decide", id), body)
	out := decode[map[string]any](t, w)
	out["code"] = float64(w.Code)
	return out
}

// TestBoardProposals shows a card's two proposals apart from "needs you": the
// cards are as they were before the proposals, and a dismiss leaves the tile's
// reason.
func TestBoardProposals(t *testing.T) {
	f := newFixture(t)
	card, run := f.reviewed(t, "The noticed card. With more.")
	before := decode[boardJSON](t, f.do(t, "GET", "/api/board", ""))
	if len(before.Proposals) != 0 || !strings.Contains(f.do(t, "GET", "/api/board", "").Body.String(), `"proposals":[]`) {
		t.Errorf("a board without proposals has %+v", before.Proposals)
	}
	f.propose(t, card, run, "A leak in bar.go. And more.", "")

	b := decode[boardJSON](t, f.do(t, "GET", "/api/board", ""))
	at := f.runEnd(t, card, run)
	want := []proposalJSON{
		{ID: 1, Card: card, CardHeadline: "The noticed card.", Run: run, Title: "A leak in bar.go. And more.", Headline: "A leak in bar.go.",
			Text: "The text of A leak in bar.go. And more..", State: "open", At: at},
		{ID: 2, Card: card, CardHeadline: "The noticed card.", Run: run, Text: "The text of .", State: "open", At: at},
	}
	if !reflect.DeepEqual(b.Proposals, want) {
		t.Errorf("the board's proposals are %+v, want %+v", b.Proposals, want)
	}
	if !reflect.DeepEqual(b.Cards, before.Cards) {
		t.Errorf("the cards with proposals are %+v, were %+v", b.Cards, before.Cards)
	}
	waiting := 0
	for _, c := range b.Cards {
		if c.WaitsFor == store.Developer {
			waiting++
		}
	}
	if c := b.Cards[0]; waiting != 1 || c.State() != needsYou || c.Reason != "the review sends the change back; exit 0" {
		t.Errorf("%d cards wait for you; the tile is %+v", waiting, c)
	}

	if out := f.decideProposal(t, 1, `{"action":"dismiss"}`); out["code"] != 200.0 {
		t.Fatalf("the dismiss: %v", out)
	}
	b = decode[boardJSON](t, f.do(t, "GET", "/api/board", ""))
	if !reflect.DeepEqual(b.Cards, before.Cards) || len(b.Proposals) != 1 || b.Proposals[0].ID != 2 {
		t.Errorf("after a dismiss: the cards %+v, the proposals %+v", b.Cards, b.Proposals)
	}
	c := decode[cardJSON](t, f.do(t, "GET", fmt.Sprintf("/api/cards/%d", card), ""))
	if c.Reason != "the review sends the change back; exit 0" || c.Interventions != 0 {
		t.Errorf("the card after a dismiss: the reason %q, %d interventions", c.Reason, c.Interventions)
	}
	if last := c.History[len(c.History)-1]; last.Proposal != 1 || last.Reason != "dismissed proposal 1" || last.Note != "" {
		t.Errorf("the entry of the dismiss is %+v", last)
	}
}

// State is a tile's stage and wait.
func (t tileJSON) State() store.State { return store.State{Stage: t.Stage, WaitsFor: t.WaitsFor} }

// TestMakeCardFromProposal makes a card from a proposal: a backlog card, not
// started, that remembers where it came from; a second time is refused.
func TestMakeCardFromProposal(t *testing.T) {
	f := newFixture(t)
	card, run := f.reviewed(t, "The noticed card.")
	f.propose(t, card, run, "A leak")

	w := f.do(t, "POST", "/api/proposals/1/decide", `{"action":"make-card"}`)
	if w.Code != 201 {
		t.Fatalf("make-card: %d %s", w.Code, w.Body)
	}
	out := decode[struct {
		Proposal proposalJSON `json:"proposal"`
		Card     cardJSON     `json:"card"`
	}](t, w)
	made := out.Card
	if made.Stage != store.Backlog || made.WaitsFor != store.Developer || made.Text != "A leak\n\nThe text of A leak." ||
		len(made.History) != 1 || made.History[0].Cause != store.CauseDeveloper || made.Interventions != 0 {
		t.Errorf("the card made is %+v", made)
	}
	if made.FromProposal == nil || *made.FromProposal != (originJSON{ID: 1, Card: card, Run: run}) {
		t.Errorf("the card made comes from %+v", made.FromProposal)
	}
	if p := out.Proposal; p.State != "made" || p.Made != made.ID {
		t.Errorf("the proposal after make-card is %+v", p)
	}
	c := decode[cardJSON](t, f.do(t, "GET", fmt.Sprintf("/api/cards/%d", made.ID), ""))
	if c.FromProposal == nil || c.FromProposal.Card != card {
		t.Errorf("GET of the card made: from %+v", c.FromProposal)
	}
	noticed := decode[cardJSON](t, f.do(t, "GET", fmt.Sprintf("/api/cards/%d", card), ""))
	if noticed.FromProposal != nil || noticed.Interventions != 0 || noticed.State() != needsYou {
		t.Errorf("the noticed card: %+v", noticed)
	}
	if last := noticed.History[len(noticed.History)-1]; last.Proposal != 1 || last.Reason != fmt.Sprintf("made card #%d from proposal 1", made.ID) {
		t.Errorf("the noticed card's last entry is %+v", last)
	}
	if b := decode[boardJSON](t, f.do(t, "GET", "/api/board", "")); len(b.Proposals) != 0 || len(b.Cards) != 2 {
		t.Errorf("the board after make-card: %d proposals, %d cards", len(b.Proposals), len(b.Cards))
	}

	again := f.decideProposal(t, 1, `{"action":"make-card"}`)
	if again["code"] != 409.0 || again["proposal"].(map[string]any)["state"] != "made" ||
		again["error"] != fmt.Sprintf("proposal 1 was made into card #%d already", made.ID) {
		t.Errorf("a second make-card: %v", again)
	}
	if b, _ := f.store.Board(); len(b) != 2 {
		t.Errorf("a second make-card wrote a card: %d cards", len(b))
	}
}

// TestDismissProposal dismisses a proposal without a note and one with, and
// refuses every move after.
func TestDismissProposal(t *testing.T) {
	f := newFixture(t)
	card, run := f.reviewed(t, "The noticed card.")
	f.propose(t, card, run, "One", "Two")
	was, _ := f.store.Card(card)

	if out := f.decideProposal(t, 1, fmt.Sprintf(`{"action":"dismiss","note":%q}`, strings.Repeat("x", 16<<10+1))); out["code"] != 400.0 {
		t.Errorf("a note over 16 KiB: %v", out)
	}
	out := f.decideProposal(t, 1, `{"action":"dismiss"}`)
	if p := out["proposal"].(map[string]any); out["code"] != 200.0 || p["state"] != "dismissed" || p["note"] != "" {
		t.Errorf("a dismiss without a note: %v", out)
	}
	out = f.decideProposal(t, 2, `{"action":"dismiss","note":"not a bug"}`)
	if p := out["proposal"].(map[string]any); out["code"] != 200.0 || p["state"] != "dismissed" || p["note"] != "not a bug" {
		t.Errorf("a dismiss with a note: %v", out)
	}
	c := decode[cardJSON](t, f.do(t, "GET", fmt.Sprintf("/api/cards/%d", card), ""))
	h := c.History[len(c.History)-2:]
	if h[0].Reason != "dismissed proposal 1" || h[0].Note != "" || h[1].Reason != "dismissed proposal 2: not a bug" || h[1].Note != "not a bug" {
		t.Errorf("the entries of the dismisses: %+v", h)
	}
	for _, id := range []int64{1, 2} {
		for _, body := range []string{`{"action":"make-card"}`, `{"action":"dismiss"}`} {
			if out := f.decideProposal(t, id, body); out["code"] != 409.0 {
				t.Errorf("%s on proposal %d after a dismiss: %v", body, id, out)
			}
		}
	}
	if now, _ := f.store.Card(card); now != was {
		t.Errorf("the noticed card is %+v, was %+v", now, was)
	}
}

// TestMeasuresProposals counts the proposals made, accepted and dismissed.
func TestMeasuresProposals(t *testing.T) {
	f := newFixture(t)
	card, run := f.reviewed(t, "The noticed card.")
	f.propose(t, card, run, "One", "Two", "Three")
	f.decideProposal(t, 1, `{"action":"make-card"}`)
	f.decideProposal(t, 2, `{"action":"dismiss","note":"no"}`)
	m := decode[boardJSON](t, f.do(t, "GET", "/api/board", "")).Measures
	if m.Proposals != (proposalCountsJSON{Made: 3, Accepted: 1, Dismissed: 1}) {
		t.Errorf("the counts are %+v", m.Proposals)
	}
	if !strings.HasSuffix(m.Text, " · proposals: 3 made, 1 accepted, 1 dismissed") {
		t.Errorf("the text is %q", m.Text)
	}
	if body := f.do(t, "GET", "/api/board", "").Body.String(); !strings.Contains(body, `"proposals":{"made":3,"accepted":1,"dismissed":1}`) {
		t.Errorf("the board's JSON: %s", body)
	}
}

// TestProposalChecks holds a move on a proposal to the checks of every POST,
// and refuses what is not a move.
func TestProposalChecks(t *testing.T) {
	f := newFixture(t)
	card, run := f.reviewed(t, "The noticed card.")
	f.propose(t, card, run, "One")
	path := "/api/proposals/1/decide"
	for name, edit := range map[string]func(*http.Request){
		"no JSON":          func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		"a foreign Origin": func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") },
		"a foreign Host":   func(r *http.Request) { r.Host = "evil.example:4747" },
	} {
		if w := f.do(t, "POST", path, `{"action":"dismiss"}`, edit); w.Code != 403 {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	for body, code := range map[string]int{
		`{"action":"make-card","note":"x"}`: 400,
		`{"action":"approve"}`:              400,
		`not JSON`:                          400,
	} {
		if w := f.do(t, "POST", path, body); w.Code != code {
			t.Errorf("%s: %d, want %d", body, w.Code, code)
		}
	}
	for _, p := range []string{"/api/proposals/9/decide", "/api/proposals/x/decide"} {
		if w := f.do(t, "POST", p, `{"action":"dismiss"}`); w.Code != 404 {
			t.Errorf("%s: %d", p, w.Code)
		}
	}

	accepting := false
	h, err := Handler(f.store, Info{Accepting: func() bool { return accepting }}, f.act, addr)
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	if w := f.do(t, "POST", path, `{"action":"dismiss"}`); w.Code != 503 {
		t.Errorf("before the report: %d", w.Code)
	}
	if open, _, _ := f.store.OpenProposals(); len(open) != 1 {
		t.Errorf("a refused move acted: %d open", len(open))
	}
	accepting = true
	if w := f.do(t, "POST", path, `{"action":"dismiss"}`); w.Code != 200 {
		t.Errorf("after the report: %d %s", w.Code, w.Body)
	}
}

// TestProposalsPage holds the page to the Inbox's group of proposals, apart
// from the cards' groups, and to the Inbox before the board's measures.
func TestProposalsPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`id="inbox-list"`, `aria-label="Inbox"`, `renderInbox(b)`, `proposals: b.proposals`, `"Proposals"`,
		`"Make a card"`, `"Dismiss"`, `"Dismiss the proposal?"`, `"Why? Optional; the history keeps it."`, `"(no title)"`,
		`/api/proposals/`, `Proposals: made by reviews, accepted as cards, dismissed by you.`,
		`"Noticed on #"`, `aria-expanded`, `proposalOpen`, `markdown(p.text)`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	inbox, list, measures := strings.Index(page, `id="inbox-screen"`), strings.Index(page, `id="inbox-list"`), strings.Index(page, `id="measures"`)
	if !(inbox < list && list < measures) {
		t.Errorf("the Inbox's list is at %d, not between the Inbox at %d and the board's measures at %d", list, inbox, measures)
	}
}

// TestInboxPage holds the page to the Inbox's groups, their notes, the rows'
// moves and their bodies, and the banners' words.
func TestInboxPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`function inboxParts(b)`, `inboxParts(b)`,
		`"To approve", "A spec is ready. Approving it lets implement start."`,
		`"Needs you", "Stopped outside the planned approval."`,
		`"To confirm", "Its predecessor was dropped."`,
		`"Proposals", "Review noticed these outside a card's change."`,
		`["Read", "open"], ["Approve", "approve", "main"]`,
		`["Read", "open"], ["Send to implement", "send-back", "main"]`,
		`["Look", "open"], ["Publish", "publish", "main"]`,
		`["Open", "open"]`,
		`["Start anyway", "start"], ["Drop", "drop", "drop"]`,
		`"make-card"`, `workItemMore(`, `id="n-work-item"`, `"Approve the spec of #"`,
		`"Nothing waits for you"`, `"Cards that need your approval or your call show up here."`, `"No card matches the search."`,
		`"interventions per merged card"`, `id="inbox-said"`, `"The card moved meanwhile: it is in "`,
		`>Reload now</button>`, `location.reload()`, `The core does not answer.`, `Kiln serves another version of this page.`,
		`"/api/cards/" + tile.id`, `"/api/cards/" + id + "/decide"`, `"/api/instance/decide"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	// The count of the sidebar and the toolbar is the Inbox's rows.
	if !regexp.MustCompile(`function inboxCount\(b\) \{\n\s*const p = inboxParts\(b\);`).MatchString(page) {
		t.Errorf("inboxCount does not count the rows of inboxParts")
	}
}

// TestMakeCardOfGoneRepo refuses a card from a proposal noticed on a card of a
// repo that is not in the settings, writes nothing, and still lets the
// proposal be dismissed; a proposal on a card of kiln makes a card.
func TestMakeCardOfGoneRepo(t *testing.T) {
	f := newFixture(t)
	c, err := f.store.CreateIn("second", "A card of second.", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.Move(c.ID, store.State{Stage: store.Review, WaitsFor: store.Run}, store.CauseRule); err != nil {
		t.Fatal(err)
	}
	run := fmt.Sprintf("ab12cd34-%d-1", c.ID)
	if err := f.store.AddRun(store.RunRow{ID: run, Card: c.ID, Commit: "c0ffee", Model: "m", Effort: "high"}, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.EndRun(run, store.Finished, "sends back; exit 0", needsYou, store.Cost{}); err != nil {
		t.Fatal(err)
	}
	f.propose(t, c.ID, run, "A leak", "Another")
	kilnCard, kilnRun := f.reviewed(t, "A card of kiln.")
	f.propose(t, kilnCard, kilnRun, "From kiln")
	before := len(decode[boardJSON](t, f.do(t, "GET", "/api/board", "")).Cards)

	out := f.decideProposal(t, 1, `{"action":"make-card"}`)
	want := `proposal 1 was noticed on a card of the repo "second", which is not in the settings, so no card is made from it; dismiss it instead`
	if out["code"] != float64(409) || out["error"] != want {
		t.Errorf("make-card on a card of a gone repo: %v, want 409 and %q", out, want)
	}
	if after := len(decode[boardJSON](t, f.do(t, "GET", "/api/board", "")).Cards); after != before {
		t.Errorf("the board has %d cards after the refusal, want %d", after, before)
	}
	if out := f.decideProposal(t, 2, `{"action":"dismiss"}`); out["code"] != float64(200) {
		t.Errorf("dismiss: %v, want 200", out)
	}
	if out := f.decideProposal(t, 3, `{"action":"make-card"}`); out["code"] != float64(201) {
		t.Errorf("make-card on a card of kiln: %v, want 201", out)
	}
}
