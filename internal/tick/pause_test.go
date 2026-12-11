package tick

import (
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/internal/store"
)

// TestDeveloperPauseStartsNoRun starts a core on a store the developer has
// paused, with a run in flight and a card that waits for a run: the run is
// carried to its end and its container is left alone, the other card's run
// does not start, the rule's pause comes and goes under the developer's with no
// start, and only the end of both pauses starts the run.
func TestDeveloperPauseStartsNoRun(t *testing.T) {
	b, clk, cmd := withClock(t, 1)
	b.cfg.Listen = freeAddress(t)
	var first, second int64
	b.with(t, func(s *store.Store) {
		first, second = b.card(t, s, store.Spec), b.card(t, s, store.Spec)
		id := fmt.Sprintf("%s-%d-1", b.instance, first)
		if err := s.AddRun(store.RunRow{ID: id, Card: first, Commit: b.commit, Model: b.cfg.Model, Effort: "high"}, MaxRuns); err != nil {
			t.Fatal(err)
		}
		if err := s.Pause(); err != nil {
			t.Fatal(err)
		}
	})
	e := newFakeEngine()
	e.set(fmt.Sprintf("%s-%d-1", b.instance, first), "running")
	r := b.start(t, e, 1)
	clk.waiting(t, 1)

	// The run in flight is carried and ends as it would; the other card's run
	// does not start, and the container is not removed before its own end.
	waitUntil(t, "the run in flight to be carried", func() bool { return e.snapshot().carried[first] > 0 })
	if got := e.snapshot().removed; len(got) != 0 {
		t.Errorf("the developer's pause removed %v", got)
	}
	e.open(first, "exit")
	b.waitEnded(t, e, first)
	e.waitTicks(t, 5)
	// The run in flight was set running by the test, which the fake counts.
	if got := e.snapshot().started; !slices.Equal(got, []int64{first}) {
		t.Fatalf("under the developer's pause the runs of %v started", got)
	}

	// The rule's pause comes, and goes: the developer's pause holds.
	cmd.set(t, "echo 'the sign-in has expired' >&2; exit 1")
	clk.advance(renewEvery)
	clk.waiting(t, 2)
	if got := b.paused(t); got == "" {
		t.Fatal("the rule did not pause the instance")
	}
	cmd.set(t, "echo cred-2")
	clk.advance(retryEvery)
	clk.waiting(t, 3)
	if got := b.paused(t); got != "" {
		t.Errorf("the rule's pause did not end: %q", got)
	}
	if out := r.out.String(); !strings.Contains(out, "kiln core: the Claude credential is available again; no run starts until the developer resumes the instance") {
		t.Errorf("the terminal does not say the developer's pause holds:\n%s", out)
	}
	e.waitTicks(t, 5)
	if got := e.snapshot().started; !slices.Equal(got, []int64{first}) {
		t.Fatalf("after the rule's pause the runs of %v started under the developer's", got)
	}

	// The developer resumes while the rule's pause holds: still no start.
	cmd.set(t, "echo 'the sign-in has expired' >&2; exit 1")
	clk.advance(renewEvery)
	clk.waiting(t, 4)
	resp, err := http.Post("http://"+b.cfg.Listen+"/api/instance/decide", "application/json", strings.NewReader(`{"action":"resume"}`))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"by":"rule"`) {
		t.Fatalf("the resume: %d %s", resp.StatusCode, body)
	}
	e.waitTicks(t, 5)
	if got := e.snapshot().started; !slices.Equal(got, []int64{first}) {
		t.Fatalf("under the rule's pause the runs of %v started", got)
	}

	cmd.set(t, "echo cred-3")
	clk.advance(retryEvery)
	e.waitStarted(t, group(first), group(second))
	if out := r.out.String(); !strings.Contains(out, "available again; runs start") {
		t.Errorf("the terminal does not say runs start:\n%s", out)
	}
	e.open(second, "exit")
	b.waitEnded(t, e, second)
	r.stop(t)
	if started := e.snapshot().started; !slices.Equal(started, []int64{first, second}) {
		t.Errorf("the runs started are %v", started)
	}
}
