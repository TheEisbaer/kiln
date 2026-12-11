package store

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// specCard writes a card of the repo whose spec, by the run id, waits for
// approval.
func specCard(t *testing.T, s *Store, repo, id string) Card {
	t.Helper()
	c, err := s.CreateIn(repo, "a big card", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move(c.ID, State{Spec, Run}, CauseDeveloper); err != nil {
		t.Fatal(err)
	}
	mustAddRun(t, s, theRun(c.ID, id))
	if _, err := s.EndRun(id, Finished, "", State{Spec, Approval}, Cost{}, specDoc("spec "+id)); err != nil {
		t.Fatal(err)
	}
	return c
}

// twoLater are the later cards of a spec by the run, as the web reads them.
func twoLater(run string) *Later {
	return &Later{Spec: run, Cards: []string{"feat: the first\n\nOne.", "feat: the second\n\nTwo."}}
}

// lastReason is the reason of a card's last entry.
func lastReason(t *testing.T, s *Store, id int64) string {
	t.Helper()
	h := mustHistory(t, s, id)
	return h[len(h)-1].Reason
}

// released is the IDs of the cards Release moved to spec.
func released(t *testing.T, s *Store) []int64 {
	t.Helper()
	out, err := s.Release(Limits{})
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, r := range out {
		if r.State == (State{Spec, Run}) {
			ids = append(ids, r.ID)
		}
	}
	return ids
}

// TestLaterPosted approves a spec with two later cards: both are written in
// the card's repo, queued, the first behind the card and the second behind
// the first, and start one after the other. No other card is changed.
func TestLaterPosted(t *testing.T) {
	s := open(t)
	other := mustCreate(t, s, "another card")
	before := mustHistory(t, s, other.ID)
	c := specCard(t, s, "r", "r1")
	got, err := s.DecideWith(c.ID, Approve, "a note", Options{Later: twoLater("r1")})
	if err != nil || got.State != (State{Implement, Run}) {
		t.Fatalf("the approval: %+v, %v", got, err)
	}
	ids, err := s.LaterCards(c.ID)
	if err != nil || len(ids) != 2 {
		t.Fatalf("the later cards: %v, %v", ids, err)
	}
	a, b := ids[0], ids[1]
	if r := lastReason(t, s, c.ID); r != fmt.Sprintf("%s#%d, #%d", PostedPrefix, a, b) {
		t.Errorf("the approval's reason: %q", r)
	}
	if sp, _ := s.Spec(c.ID); sp.Note != "a note" {
		t.Errorf("the note on the spec: %q", sp.Note)
	}
	for i, tc := range []struct {
		id, predecessor int64
		text            string
	}{{a, c.ID, "feat: the first\n\nOne."}, {b, a, "feat: the second\n\nTwo."}} {
		card, err := s.Card(tc.id)
		if err != nil || card.Repo != "r" || card.State != queued || card.Origin != c.ID || card.Text != tc.text || card.WorkItem != 0 {
			t.Errorf("later card %d: %+v, %v", i+1, card, err)
		}
		h := mustHistory(t, s, tc.id)
		want := []State{{Backlog, Developer}, queued}
		if len(h) != 2 || h[0].State != want[0] || h[1].State != want[1] || h[0].Cause != CauseDeveloper || h[1].Cause != CauseDeveloper ||
			h[0].Reason != "" || h[1].Reason != fmt.Sprintf("%s#%d", QueuedPrefix, tc.predecessor) {
			t.Errorf("later card %d's history: %+v", i+1, h)
		}
		if o, err := s.Order(tc.id); err != nil || !reflect.DeepEqual(o.Predecessors, []int64{tc.predecessor}) {
			t.Errorf("later card %d's predecessors: %+v, %v", i+1, o, err)
		}
	}
	if card, _ := s.Card(c.ID); card.Origin != 0 {
		t.Errorf("the approved card has the origin %d", card.Origin)
	}
	if h := mustHistory(t, s, other.ID); !reflect.DeepEqual(h, before) {
		t.Errorf("another card's history changed: %+v", h)
	}

	if ids := released(t, s); len(ids) != 0 {
		t.Errorf("released %v while the card is in implement", ids)
	}
	if _, err := s.Move(c.ID, State{Done, Nothing}, CauseHost); err != nil {
		t.Fatal(err)
	}
	if ids := released(t, s); !reflect.DeepEqual(ids, []int64{a}) {
		t.Errorf("released %v once the card is done, want [%d]", ids, a)
	}
	if _, err := s.Move(a, State{Done, Nothing}, CauseHost); err != nil {
		t.Fatal(err)
	}
	if ids := released(t, s); !reflect.DeepEqual(ids, []int64{b}) {
		t.Errorf("released %v once the first is done, want [%d]", ids, b)
	}
}

// TestLaterNone approves a spec without the section, and a card without a
// spec: no card is written and the entry has no reason.
func TestLaterNone(t *testing.T) {
	s := open(t)
	c := specCard(t, s, "r", "r1")
	if _, err := s.DecideWith(c.ID, Approve, "", Options{Later: &Later{Spec: "r1"}}); err != nil {
		t.Fatal(err)
	}
	if r := lastReason(t, s, c.ID); r != "" || countRows(t, s, "cards") != 1 {
		t.Errorf("the reason %q, %d cards", r, countRows(t, s, "cards"))
	}
	plain := mustCreate(t, s, "no spec")
	if _, err := s.Move(plain.ID, State{Spec, Approval}, CauseRun); err != nil {
		t.Fatal(err)
	}
	if got, err := s.DecideWith(plain.ID, Approve, "", Options{}); err != nil || got.State != (State{Implement, Run}) {
		t.Errorf("a card without a spec: %+v, %v", got, err)
	}
	if countRows(t, s, "cards") != 2 {
		t.Errorf("%d cards", countRows(t, s, "cards"))
	}
}

// TestLaterRefused: an approval the table refuses, and one of a spec that is
// no longer the newest, write no card.
func TestLaterRefused(t *testing.T) {
	s := open(t)
	c := specCard(t, s, "r", "r1")
	if _, err := s.Move(c.ID, State{Spec, Developer}, CauseRun); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideWith(c.ID, Approve, "", Options{Later: twoLater("r1")}); !errors.Is(err, ErrRefused) {
		t.Errorf("approve from spec waiting for the developer: %v", err)
	}
	if _, err := s.Move(c.ID, State{Spec, Approval}, CauseRun); err != nil {
		t.Fatal(err)
	}
	got, err := s.DecideWith(c.ID, Approve, "", Options{Later: twoLater("r0")})
	if !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "the spec changed since it was read; read it again") ||
		got.State != (State{Spec, Approval}) || got.ID != c.ID {
		t.Errorf("approve of a spec that is not the newest: %+v, %v", got, err)
	}
	if ids, _ := s.LaterCards(c.ID); len(ids) != 0 || countRows(t, s, "cards") != 1 {
		t.Errorf("refused approvals wrote cards: %v", ids)
	}
	if card, _ := s.Card(c.ID); card.State != (State{Spec, Approval}) {
		t.Errorf("the card is %+v", card.State)
	}
}

// TestLaterOnce: a card sent back to spec, given a new spec with the section
// and approved again, posts none; one whose section could not be read posts
// none and says why, and its next approval posts them.
func TestLaterOnce(t *testing.T) {
	s := open(t)
	c := specCard(t, s, "r", "r1")
	if _, err := s.DecideWith(c.ID, Approve, "", Options{Later: twoLater("r1")}); err != nil {
		t.Fatal(err)
	}
	first, _ := s.LaterCards(c.ID)
	respec := func(run string) {
		t.Helper()
		if _, err := s.Move(c.ID, State{Implement, Developer}, CauseRun); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Decide(c.ID, ToSpec, ""); err != nil {
			t.Fatal(err)
		}
		mustAddRun(t, s, theRun(c.ID, run))
		if _, err := s.EndRun(run, Finished, "", State{Spec, Approval}, Cost{}, specDoc("spec "+run)); err != nil {
			t.Fatal(err)
		}
	}
	respec("r2")
	if _, err := s.DecideWith(c.ID, Approve, "", Options{Later: twoLater("r2")}); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.LaterCards(c.ID); !reflect.DeepEqual(ids, first) || countRows(t, s, "cards") != 3 {
		t.Errorf("the second approval: later cards %v, want %v", ids, first)
	}
	if r := lastReason(t, s, c.ID); r != EarlierPrefix+cards(first) {
		t.Errorf("the second approval's reason: %q", r)
	}

	// A section that could not be read: approved, nothing posted, said why.
	m := specCard(t, s, "r", "m1")
	got, err := s.DecideWith(m.ID, Approve, "", Options{Later: &Later{Spec: "m1", Problem: "entry 2 is numbered 3"}})
	if err != nil || got.State != (State{Implement, Run}) {
		t.Fatalf("the approval of a malformed section: %+v, %v", got, err)
	}
	if ids, _ := s.LaterCards(m.ID); len(ids) != 0 {
		t.Errorf("a malformed section posted %v", ids)
	}
	h := mustHistory(t, s, m.ID)
	last := h[len(h)-1]
	if last.Reason != NotPostedPrefix+"entry 2 is numbered 3" || last.Note() != "" {
		t.Errorf("the entry: %q, note %q", last.Reason, last.Note())
	}
	if n, err := s.Note(m.ID); err != nil || n != "" {
		t.Errorf("the note the implement run is told: %q, %v", n, err)
	}
	c = m
	respec("m2")
	if _, err := s.DecideWith(m.ID, Approve, "", Options{Later: twoLater("m2")}); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.LaterCards(m.ID); len(ids) != 2 {
		t.Errorf("the approval after a malformed one posted %v", ids)
	}
}

// TestLaterNote: the store's words on an approval's later cards are never the
// developer's note.
func TestLaterNote(t *testing.T) {
	for _, reason := range []string{PostedPrefix + "#2", NotPostedPrefix + "why", EarlierPrefix + "#2"} {
		e := Entry{Cause: CauseDeveloper, State: State{Implement, Run}, Reason: reason}
		if n := e.Note(); n != "" {
			t.Errorf("%q has the note %q", reason, n)
		}
	}
}

// TestLaterKill kills an approval with later cards at its commit: after a
// reopen the card waits for approval and no card has it as its origin.
func TestLaterKill(t *testing.T) {
	path := killAt(t, "approve-later-hook")
	s := reopen(t, path)
	card, err := s.Card(1)
	if err != nil || card.State != (State{Spec, Approval}) {
		t.Fatalf("the card after the kill: %+v, %v", card, err)
	}
	if ids, err := s.LaterCards(1); err != nil || len(ids) != 0 || countRows(t, s, "cards") != 1 {
		t.Errorf("later cards after the kill: %v, %v", ids, err)
	}
	if _, err := s.DecideWith(1, Approve, "", Options{Later: twoLater("r1")}); err != nil {
		t.Fatal(err)
	}
	if ids, _ := s.LaterCards(1); len(ids) != 2 {
		t.Errorf("the repeated approval posted %v", ids)
	}
}

// TestMigrateV19 moves a store of version 19 forward: its cards have no
// origin.
func TestMigrateV19(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := mustCreate(t, s, "old card")
	if _, err := s.db.Exec(`ALTER TABLE cards DROP COLUMN origin; ALTER TABLE cards DROP COLUMN collisions; ALTER TABLE instance DROP COLUMN developer_paused; ALTER TABLE instance_entries DROP COLUMN developer_paused; PRAGMA user_version = 19`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = reopen(t, path)
	if v := userVersion(t, s); v != 22 {
		t.Fatalf("the store is version %d, want 22", v)
	}
	var origin sql.NullInt64
	if err := s.db.QueryRow(`SELECT origin FROM cards WHERE id = ?`, c.ID).Scan(&origin); err != nil || origin.Valid {
		t.Errorf("the old card's origin: %v, %v", origin, err)
	}
	if card, err := s.Card(c.ID); err != nil || card.Origin != 0 || card.Text != "old card" {
		t.Errorf("the old card: %+v, %v", card, err)
	}
	if got, want := shape(t, s), shape(t, open(t)); !reflect.DeepEqual(got, want) {
		t.Errorf("a migrated store differs from a new one:\n%v\n%v", got, want)
	}
}
