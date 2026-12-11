package store

import (
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestPaused pauses the instance, changes the reason, ends the pause, and
// reopens the store: each change is one entry, and a repeat writes none.
func TestPaused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s := reopen(t, path)
	if why, err := s.Paused(); err != nil || why != "" {
		t.Fatalf("a new instance is paused: %q, %v", why, err)
	}
	for _, step := range []struct {
		reason  string
		changed bool
	}{
		{"", false},
		{"the Claude credential is unavailable: the command failed", true},
		{"the Claude credential is unavailable: the command failed", false},
		{"the Claude credential is unavailable: it printed nothing", true},
		{"", true},
		{"", false},
	} {
		changed, err := s.SetPaused(step.reason)
		if err != nil || changed != step.changed {
			t.Errorf("SetPaused(%q): changed %v, %v, want %v", step.reason, changed, err, step.changed)
		}
		if why, err := s.Paused(); err != nil || why != step.reason {
			t.Errorf("after SetPaused(%q): paused %q, %v", step.reason, why, err)
		}
	}
	if _, err := s.SetPaused("the Claude credential is unavailable: again"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = reopen(t, path)
	if why, err := s.Paused(); err != nil || why != "the Claude credential is unavailable: again" {
		t.Errorf("after a reopen: paused %q, %v", why, err)
	}
	h, err := s.InstanceHistory()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"the Claude credential is unavailable: the command failed",
		"the Claude credential is unavailable: it printed nothing", "",
		"the Claude credential is unavailable: again"}
	if len(h) != len(want) {
		t.Fatalf("the history is %+v, want %q", h, want)
	}
	for i, e := range h {
		if e.Paused != want[i] || e.At.IsZero() || (i > 0 && e.Number <= h[i-1].Number) {
			t.Errorf("entry %d is %+v, want %q", i, e, want[i])
		}
	}
}

// TestMerging turns automatic merging off, again with the same reason and
// with another, pauses, turns it on twice, and reopens the store: each change
// is one entry with the instance's whole state and its cause, and a repeat
// or a refused move writes none.
func TestMerging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s := reopen(t, path)
	if m, err := s.Merging(); err != nil || m != (Merging{}) {
		t.Fatalf("a new instance has merging %+v, %v, want on", m, err)
	}
	const first, second = "the update to b failed: it exited", "the update to c failed: it hung"
	for _, step := range []struct {
		reason, failed string
		changed        bool
	}{
		{first, "b", true},
		{first, "b", false},
		{second, "c", true},
	} {
		changed, err := s.TurnMergingOff(step.reason, step.failed)
		if err != nil || changed != step.changed {
			t.Errorf("TurnMergingOff(%q, %q): changed %v, %v, want %v", step.reason, step.failed, changed, err, step.changed)
		}
		if m, err := s.Merging(); err != nil || m != (Merging{Off: step.reason, Failed: step.failed}) {
			t.Errorf("after TurnMergingOff(%q, %q): merging %+v, %v", step.reason, step.failed, m, err)
		}
	}
	if _, err := s.SetPaused("the credential is unavailable"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = reopen(t, path)
	if m, err := s.Merging(); err != nil || m != (Merging{Off: second, Failed: "c"}) {
		t.Errorf("after a reopen: merging %+v, %v", m, err)
	}
	if err := s.TurnMergingOn(); err != nil {
		t.Fatal(err)
	}
	if m, err := s.Merging(); err != nil || m != (Merging{}) {
		t.Errorf("after TurnMergingOn: merging %+v, %v, want on", m, err)
	}
	if err := s.TurnMergingOn(); !errors.Is(err, ErrRefused) || !strings.Contains(err.Error(), "automatic merging is on") {
		t.Errorf("a second TurnMergingOn: %v, want refused", err)
	}
	s.Close()
	s = reopen(t, path)
	h, err := s.InstanceHistory()
	if err != nil {
		t.Fatal(err)
	}
	const paused = "the credential is unavailable"
	want := []InstanceEntry{
		{Cause: CauseRule, MergingOff: first, Failed: "b"},
		{Cause: CauseRule, MergingOff: second, Failed: "c"},
		{Cause: CauseRule, Paused: paused, MergingOff: second, Failed: "c"},
		{Cause: CauseDeveloper, Paused: paused},
	}
	if len(h) != len(want) {
		t.Fatalf("the history is %+v, want %+v", h, want)
	}
	for i, e := range h {
		if e.At.IsZero() || (i > 0 && e.Number <= h[i-1].Number) {
			t.Errorf("entry %d is %+v", i, e)
		}
		e.Number, e.At = 0, time.Time{}
		if e != want[i] {
			t.Errorf("entry %d is %+v, want %+v", i, e, want[i])
		}
	}
	if m, _ := s.Merging(); m != (Merging{}) {
		t.Errorf("after a reopen: merging %+v, want on", m)
	}
}

// TestDeveloperPause pauses the instance as the developer, repeats the pause,
// resumes, repeats that, and reopens the store.
func TestDeveloperPause(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	s := reopen(t, path)
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Pauses(); err != nil || p.Developer.IsZero() || p.Rule != "" || !p.Hold() {
		t.Fatalf("after the pause: %+v, %v", p, err)
	}
	if err := s.Pause(); !errors.Is(err, ErrRefused) {
		t.Errorf("a second pause: %v, want ErrRefused", err)
	}
	if h := mustInstanceHistory(t, s); len(h) != 1 {
		t.Fatalf("after a repeated pause the history is %+v", h)
	}
	if err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	if p, err := s.Pauses(); err != nil || !p.Developer.IsZero() || p.Hold() {
		t.Fatalf("after the resume: %+v, %v", p, err)
	}
	if err := s.Resume(); !errors.Is(err, ErrRefused) {
		t.Errorf("a second resume: %v, want ErrRefused", err)
	}
	check := func(s *Store) {
		t.Helper()
		h := mustInstanceHistory(t, s)
		if len(h) != 2 || h[0].Cause != CauseDeveloper || h[1].Cause != CauseDeveloper ||
			h[0].DeveloperPaused.IsZero() || !h[1].DeveloperPaused.IsZero() {
			t.Fatalf("the history is %+v", h)
		}
	}
	check(s)
	s.Close()
	s = reopen(t, path)
	check(s)
	if p, err := s.Pauses(); err != nil || p.Hold() {
		t.Errorf("after reopening: %+v, %v", p, err)
	}
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s = reopen(t, path)
	if p, err := s.Pauses(); err != nil || p.Developer.IsZero() {
		t.Errorf("the pause is not kept: %+v, %v", p, err)
	}
}

func mustInstanceHistory(t *testing.T, s *Store) []InstanceEntry {
	t.Helper()
	h, err := s.InstanceHistory()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// TestPauseOneTransaction makes the write of an entry fail, and checks that
// the state is not written either, for the pause and for the resume.
func TestPauseOneTransaction(t *testing.T) {
	s := open(t)
	block := func() {
		t.Helper()
		if _, err := s.db.Exec(`CREATE TEMP TRIGGER no_entry BEFORE INSERT ON instance_entries BEGIN SELECT RAISE(ABORT, 'no entry'); END`); err != nil {
			t.Fatal(err)
		}
	}
	unblock := func() {
		t.Helper()
		if _, err := s.db.Exec(`DROP TRIGGER no_entry`); err != nil {
			t.Fatal(err)
		}
	}
	block()
	if err := s.Pause(); err == nil {
		t.Error("the pause succeeded with no entry")
	}
	if p, _ := s.Pauses(); !p.Developer.IsZero() {
		t.Errorf("the pause was written without its entry: %+v", p)
	}
	unblock()
	if err := s.Pause(); err != nil {
		t.Fatal(err)
	}
	block()
	if err := s.Resume(); err == nil {
		t.Error("the resume succeeded with no entry")
	}
	if p, _ := s.Pauses(); p.Developer.IsZero() {
		t.Errorf("the resume was written without its entry: %+v", p)
	}
	unblock()
	if h := mustInstanceHistory(t, s); len(h) != 1 {
		t.Errorf("the history is %+v", h)
	}
}

// TestPausesIndependent checks that neither pause starts or ends the other,
// in both orders, and that every entry holds both.
func TestPausesIndependent(t *testing.T) {
	s := open(t)
	const why, other = "the Claude credential is unavailable: x", "the Claude credential is unavailable: y"
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	setPaused := func(reason string) {
		t.Helper()
		if _, err := s.SetPaused(reason); err != nil {
			t.Fatal(err)
		}
	}
	state := func(rule string, dev bool) {
		t.Helper()
		p, err := s.Pauses()
		if err != nil || p.Rule != rule || p.Developer.IsZero() == dev {
			t.Fatalf("the pauses are %+v, %v; want rule %q, developer %v", p, err, rule, dev)
		}
	}
	must(s.Pause())
	setPaused(why)
	must(s.Resume())
	state(why, false)
	if p, _ := s.Pauses(); !p.Hold() {
		t.Error("the instance runs while the rule pauses it")
	}
	setPaused("")
	if p, _ := s.Pauses(); p.Hold() {
		t.Error("the instance is paused with no pause")
	}
	setPaused(other)
	must(s.Pause())
	setPaused("")
	state("", true)
	must(s.Resume())
	state("", false)

	type shape struct {
		Cause     Cause
		Rule, Dev bool
	}
	want := []shape{
		{CauseDeveloper, false, true}, {CauseRule, true, true}, {CauseDeveloper, true, false}, {CauseRule, false, false},
		{CauseRule, true, false}, {CauseDeveloper, true, true}, {CauseRule, false, true}, {CauseDeveloper, false, false},
	}
	var got []shape
	for _, e := range mustInstanceHistory(t, s) {
		got = append(got, shape{e.Cause, e.Paused != "", !e.DeveloperPaused.IsZero()})
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the entries are %+v, want %+v", got, want)
	}
}
