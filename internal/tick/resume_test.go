package tick

import (
	"archive/tar"
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/instructions"
	"github.com/TheEisbaer/kiln/internal/run"
	"github.com/TheEisbaer/kiln/internal/settings"
	"github.com/TheEisbaer/kiln/internal/store"
)

// resumedSuffix is the end of the entry of a run that resumed run earlier.
func resumedSuffix(earlier string) string {
	return "; resumed the session of run " + earlier + ", whose cost the result includes"
}

// resuming is a bench of the tests of resumed sessions: a card approved, whose
// runs on the fake have sessions, and whose exit is open.
type resuming struct {
	*publishing
	e    *fakeEngine
	card int64
}

func newResuming(t *testing.T) *resuming {
	t.Helper()
	p := newPublishing(t)
	p.cfg.PublishCommand = ""
	r := &resuming{publishing: p, e: newFakeEngine()}
	p.with(t, func(s *store.Store) { r.card = p.approvedCard(t, s) })
	r.e.sessions[r.card] = true
	r.e.saves[r.card] = true
	r.e.open(r.card, "exit")
	return r
}

// id is the ID of the card's nth run.
func (r *resuming) id(n int) string { return fmt.Sprintf("%s-%d-%d", r.instance, r.card, n) }

// told is what the card's nth run was told.
func (r *resuming) told(t *testing.T, n int) string {
	t.Helper()
	return string(readFile(t, filepath.Join(r.cfg.Data, "instructions", r.id(n)+".md")))
}

// until runs a core until the card is in the state, and returns what the core
// printed.
func (r *resuming) until(t *testing.T, want store.State) string {
	t.Helper()
	core := r.start(t, r.e, 3)
	r.waitFor(t, r.card, want, "")
	core.stop(t)
	return core.out.String()
}

// decide makes the developer's move on the card.
func (r *resuming) decide(t *testing.T, a store.Action, note string) {
	t.Helper()
	r.with(t, func(s *store.Store) {
		if _, err := s.Decide(r.card, a, note); err != nil {
			t.Fatal(err)
		}
	})
}

// entry is the reason of the entry of the card's nth run.
func (r *resuming) entry(t *testing.T, n int) string {
	t.Helper()
	var reason string
	r.look(t, func(s *store.Store) {
		h, err := s.History(r.card)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(h, func(e store.Entry) bool { return e.Run == r.id(n) })
		if i < 0 {
			t.Fatalf("run %s has no entry", r.id(n))
		}
		reason = h[i].Reason
	})
	return reason
}

// assertFresh asserts that the card's nth run started fresh with today's
// text, and that the core's line and the run's entry say why.
func (r *resuming) assertFresh(t *testing.T, out string, n int, why string) {
	t.Helper()
	if in := r.e.runInputs[r.id(n)]; in.Resume != nil {
		t.Errorf("run %s resumes %+v, want it fresh", r.id(n), *in.Resume)
	}
	told := r.told(t, n)
	if !strings.HasPrefix(told, instructions.Implement+"## The card\n") {
		t.Errorf("run %s was told\n%s\nwant today's text", r.id(n), told)
	}
	line := fmt.Sprintf("card %d: implement run %s starts fresh: %s\n", r.card, r.id(n), why)
	if !strings.Contains(out, line) {
		t.Errorf("the core printed\n%s\nwant the line %q", out, line)
	}
	if e := r.entry(t, n); !strings.HasSuffix(e, "; started fresh: "+why) {
		t.Errorf("the entry of run %s is %q, want it to end with the why %q", r.id(n), e, why)
	}
}

// TestResumedAfterReview has a review send the change back: the next
// implement run resumes the first one's session, is told the resumed
// instruction and the last review alone, the core's line and its entry say
// so, the card's implement cost counts the session once, and no review run
// resumes. The first implement run after the approval says nothing.
func TestResumedAfterReview(t *testing.T) {
	r := newResuming(t)
	r.e.reviews[r.card] = []string{goesBack, passes}
	r.e.resumedCost[r.card] = 0.0003
	out := r.until(t, reviewPassed)

	first, second := r.id(2), r.id(4)
	want := &run.Resume{Run: first, Session: fakeSession(first)}
	if got := r.e.runInputs[second].Resume; got == nil || *got != *want {
		t.Errorf("the second implement run resumes %+v, want %+v", got, want)
	}
	told := r.told(t, 4)
	if h := toldParts(t, told, instructions.ImplementResumed); !slices.Equal(h, []string{"## The last review"}) {
		t.Errorf("the resumed run was told the parts %q:\n%s", h, told)
	}
	if line := fmt.Sprintf("card %d: implement run %s starts, resuming the session of run %s\n", r.card, second, first); !strings.Contains(out, line) {
		t.Errorf("the core printed\n%s\nwant %q", out, line)
	}
	if e := r.entry(t, 4); !strings.HasSuffix(e, resumedSuffix(first)) {
		t.Errorf("the resumed run's entry is %q", e)
	}
	// The first implement run after the approval says nothing.
	if line := fmt.Sprintf("card %d: implement run %s starts\n", r.card, first); !strings.Contains(out, line) {
		t.Errorf("the core printed\n%s\nwant %q", out, line)
	}
	if e := r.entry(t, 2); strings.Contains(e, "resumed") || strings.Contains(e, "started fresh") {
		t.Errorf("the first implement run's entry is %q", e)
	}
	// No review run resumes.
	for _, n := range []int{3, 5} {
		if in := r.e.runInputs[r.id(n)]; in.Resume != nil || !strings.HasPrefix(r.told(t, n), instructions.Review) {
			t.Errorf("the review run %s resumes %+v", r.id(n), in.Resume)
		}
	}
	// The cost: 0.0001 for the first, and what the resumed run added.
	r.look(t, func(s *store.Store) {
		runs, err := s.Runs(r.card)
		if err != nil {
			t.Fatal(err)
		}
		if got := store.CostOf(runs).Implement.USD; math.Abs(got-0.0003) > 1e-9 {
			t.Errorf("the card's implement cost is %v, want 0.0003", got)
		}
		if runs[1].Cost.Session != runs[3].Cost.Session || runs[1].Cost.Session == "" {
			t.Errorf("the implement runs have the sessions %q and %q", runs[1].Cost.Session, runs[3].Cost.Session)
		}
	})
}

// TestResumedAfterFailure has the implement run after a send-back fail: the
// rule's retry starts fresh, and its line and its entry say why.
func TestResumedAfterFailure(t *testing.T) {
	r := newResuming(t)
	r.e.reviews[r.card] = []string{goesBack, passes}
	r.e.outcomes[r.card] = []string{"finish", "finish", "fail", "finish", "finish"}
	out := r.until(t, reviewPassed)

	if got := r.e.runInputs[r.id(4)].Resume; got == nil || got.Run != r.id(2) {
		t.Errorf("the run after the send-back resumes %+v", got)
	}
	if e := r.entry(t, 4); !strings.HasSuffix(e, resumedSuffix(r.id(2))) {
		t.Errorf("the failed resumed run's entry is %q", e)
	}
	r.assertFresh(t, out, 5, "the newest implement run "+r.id(4)+" did not finish")
}

// TestResumedSendBacks has a card that the rule stopped after its third
// send-back sent back by the developer: it starts fresh, and says so. With
// two send-backs, the run resumes.
func TestResumedSendBacks(t *testing.T) {
	r := newResuming(t)
	r.e.reviews[r.card] = []string{goesBack, goesBack, goesBack}
	r.until(t, reviewNeedsYou)
	if got := r.e.runInputs[r.id(6)].Resume; got == nil || got.Run != r.id(4) {
		t.Errorf("the run after the second send-back resumes %+v, want run 4's session", got)
	}
	r.decide(t, store.SendBack, "Try once more.")
	out := r.until(t, reviewPassed)
	r.assertFresh(t, out, 8, "the card was sent back 3 times")
}

// TestResumedAfterApproval sends a card back to spec and approves the new
// spec: the implement run after it starts fresh and says nothing.
func TestResumedAfterApproval(t *testing.T) {
	r := newResuming(t)
	r.e.reviews[r.card] = []string{goesBack, goesBack, goesBack}
	r.until(t, reviewNeedsYou)
	r.decide(t, store.ToSpec, "")
	r.until(t, store.State{Stage: store.Spec, WaitsFor: store.Approval})
	r.decide(t, store.Approve, "")
	out := r.until(t, reviewPassed)

	n := 9 // spec 1, implement 2, 4, 6, review 3, 5, 7, spec 8
	if in := r.e.runInputs[r.id(n)]; in.Resume != nil {
		t.Errorf("the implement run after the approval resumes %+v", *in.Resume)
	}
	if told := r.told(t, n); !strings.HasPrefix(told, instructions.Implement+"## The card\n") {
		t.Errorf("the implement run after the approval was told\n%s", told)
	}
	if line := fmt.Sprintf("card %d: implement run %s starts\n", r.card, r.id(n)); !strings.Contains(out, line) {
		t.Errorf("the core printed\n%s\nwant %q", out, line)
	}
	if e := r.entry(t, n); strings.Contains(e, "resumed") || strings.Contains(e, "started fresh") {
		t.Errorf("the entry is %q", e)
	}
}

// TestResumedParts sends back a review that passed with a note: the resumed
// run is told the notes, the newest marked, and the last review. With a
// cache and a laid-over configuration, it is told those parts after them.
func TestResumedParts(t *testing.T) {
	r := newResuming(t)
	r.until(t, reviewPassed)
	r.decide(t, store.SendBack, "Name the file.")
	r.until(t, reviewPassed)
	told := r.told(t, 4)
	if h := toldParts(t, told, instructions.ImplementResumed); !slices.Equal(h, []string{correctionsHeading, "## The last review"}) {
		t.Errorf("the resumed run was told the parts %q:\n%s", h, told)
	}
	if !strings.Contains(told, "### Note 1 of 1, the newest: sent back to implement after the review passed\n\nName the file.") {
		t.Errorf("the resumed run was told\n%s", told)
	}

	// The parts on the container, on a staged core.
	c, main := stagedCore(t)
	repo, err := c.repoOf(store.Card{ID: 1, Repo: store.KilnRepo})
	if err != nil {
		t.Fatal(err)
	}
	repo.Toolchain = &settings.Toolchain{Cache: &settings.Cache{Path: "/opt/cache"}}
	tip := commitOnBranch(t, c.Repo, main, map[string]string{"CLAUDE.md": "The card's.\n"})
	if _, err := c.store.Decide(1, store.Approve, ""); err != nil {
		t.Fatal(err)
	}
	endRunAt(t, c, tip, store.Implement, store.State{Stage: store.Review, WaitsFor: store.Run}, &store.Doc{Kind: store.KindReport, Text: "# Report\n"})
	endRunAt(t, c, tip, store.Review, store.State{Stage: store.Review, WaitsFor: store.Approval}, &store.Doc{Kind: store.KindReview, Text: passes + "\n"})
	if _, err := c.store.Decide(1, store.SendBack, "A note."); err != nil {
		t.Fatal(err)
	}
	card, err := c.store.Card(1)
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := c.told(t.Context(), repo, store.RunRow{ID: "ab12cd34-1-9", Card: 1, Commit: tip}, card, main, true)
	if err != nil {
		t.Fatal(err)
	}
	if h := toldParts(t, instructions.ImplementResumed+text, instructions.ImplementResumed); !slices.Equal(h,
		[]string{correctionsHeading, "## The last review", configHeading, cacheHeading}) {
		t.Errorf("the resumed run is told the parts %q:\n%s", h, text)
	}
	if fresh, _, err := c.told(t.Context(), repo, store.RunRow{ID: "ab12cd34-1-9", Card: 1, Commit: tip}, card, main, false); err != nil ||
		!strings.HasPrefix(fresh, "## The card\n") {
		t.Errorf("the fresh run is told (%v)\n%s", err, fresh)
	}
}

// TestResumedRefused changes the first implement run's record, or the store,
// before the run after a send-back: each starts fresh and says why.
func TestResumedRefused(t *testing.T) {
	transcript := func(session string, size int64, body bool) []byte {
		var b bytes.Buffer
		tw := tar.NewWriter(&b)
		if err := tw.WriteHeader(&tar.Header{Name: "projects/-work/" + session + ".jsonl", Typeflag: tar.TypeReg, Mode: 0o600, Size: size}); err != nil {
			t.Fatal(err)
		}
		if body {
			tw.Write(bytes.Repeat([]byte("x"), int(size)))
			tw.Close()
		}
		return b.Bytes()
	}
	other := "0badc0de-0000-4000-8000-000000000000"
	for _, c := range []struct {
		name      string
		change    func(t *testing.T, r *resuming, tarFile string)
		noSession bool
		why       func(r *resuming) string
	}{
		{"session.tar removed", func(t *testing.T, r *resuming, tarFile string) {
			if err := os.Remove(tarFile); err != nil {
				t.Fatal(err)
			}
		}, false, func(r *resuming) string { return "no readable session.tar" }},
		{"not a tar", func(t *testing.T, r *resuming, tarFile string) {
			if err := os.WriteFile(tarFile, []byte("not a tar\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}, false, func(r *resuming) string { return "is not a readable tar" }},
		{"oversized", func(t *testing.T, r *resuming, tarFile string) {
			if err := os.WriteFile(tarFile, transcript(fakeSession(r.id(2)), 64<<20+1, false), 0o600); err != nil {
				t.Fatal(err)
			}
		}, false, func(r *resuming) string { return "more than 67108864 bytes" }},
		{"another session", func(t *testing.T, r *resuming, tarFile string) {
			if err := os.WriteFile(tarFile, transcript(other, 3, true), 0o600); err != nil {
				t.Fatal(err)
			}
		}, false, func(r *resuming) string { return "holds no projects/<dir>/" + fakeSession(r.id(2)) + ".jsonl" }},
		{"no session in the store", nil, true, func(r *resuming) string { return "run " + r.id(2) + " has no session in the store" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newResuming(t)
			r.e.noSession[r.card] = c.noSession
			r.until(t, reviewPassed)
			if c.change != nil {
				c.change(t, r, filepath.Join(r.cfg.Data, "runs", r.id(2), "session.tar"))
			}
			r.decide(t, store.SendBack, "Again.")
			out := r.until(t, reviewPassed)
			why := "the record of run " + r.id(2) + " cannot be resumed: "
			if c.noSession {
				why = ""
			}
			line := fmt.Sprintf("card %d: implement run %s starts fresh: %s", r.card, r.id(4), why)
			i := strings.Index(out, line)
			if i < 0 {
				t.Fatalf("the core printed\n%s\nwant a line that begins %q", out, line)
			}
			said, _, _ := strings.Cut(out[i+len(line)-len(why):], "\n")
			if !strings.Contains(said, c.why(r)) || strings.Contains(said, run.ErrNotResumable.Error()) {
				t.Errorf("the why is %q, want it to hold %q once", said, c.why(r))
			}
			r.assertFresh(t, out, 4, said)
		})
	}
}

// TestResumedRepeat has a resumed run's instruction removed while it is in
// flight: the next core writes it again byte for byte, and the run ends
// resumed. A run whose record names no resume while the core would resume
// ends with "started fresh" and no why.
func TestResumedRepeat(t *testing.T) {
	t.Run("instruction written again", func(t *testing.T) {
		r := newResuming(t)
		r.until(t, reviewPassed)
		r.decide(t, store.SendBack, "Again.")
		r.e = newFakeEngineWith(r.e)
		core := r.start(t, r.e, 3)
		r.e.waitStarted(t, group(r.card))
		instruction := filepath.Join(r.cfg.Data, "instructions", r.id(4)+".md")
		waitUntil(t, "the instruction", func() bool { there, _ := exists(instruction); return there })
		was := r.told(t, 4)
		core.stop(t)
		if err := os.Remove(instruction); err != nil {
			t.Fatal(err)
		}
		r.e.open(r.card, "exit")
		r.until(t, reviewPassed)
		if got := r.told(t, 4); got != was || !strings.HasPrefix(got, instructions.ImplementResumed) {
			t.Errorf("the instruction written again is\n%s\nwant\n%s", got, was)
		}
		if e := r.entry(t, 4); !strings.HasSuffix(e, resumedSuffix(r.id(2))) {
			t.Errorf("the entry is %q", e)
		}
	})
	t.Run("a record without a resume", func(t *testing.T) {
		r := newResuming(t)
		r.e.reviews[r.card] = []string{goesBack, passes}
		r.e.forgets[r.card] = true
		r.until(t, reviewPassed)
		if e := r.entry(t, 4); !strings.HasSuffix(e, "; started fresh") {
			t.Errorf("the entry is %q, want it to end with \"; started fresh\"", e)
		}
	})
}

// newFakeEngineWith is a new fake engine, with no gate open, whose cards have
// the sessions, saves and reviews of e's.
func newFakeEngineWith(e *fakeEngine) *fakeEngine {
	n := newFakeEngine()
	n.sessions, n.saves, n.reviews = cloned(e.sessions), cloned(e.saves), cloned(e.reviews)
	return n
}
