package store

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// expiredReason is the reason of the Git host's entry of expired builds in the
// store's tests.
const expiredReason = ExpiredReason + "\n\n```text\n=== build 101 (PR build): succeeded, expired\n```\n"

// publishedCard is a card at the Git host, published as commit with an
// address, whose feedback mark was set by a reviewer's feedback and the
// developer's to-host.
func publishedCard(t *testing.T, s *Store, commit string) Card {
	t.Helper()
	card := mustCreate(t, s, "a card")
	if _, err := s.Move(card.ID, passed, CauseRun); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideWith(card.ID, Publish, "", Options{Publishing: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KeepPullRequest(card.ID, commit, "https://git.example/pull/1"); err != nil {
		t.Fatal(err)
	}
	return card
}

// TestPullBuildsExpired moves a card at the Git host to "needs you" for
// expired builds of its published commit, with no send-back and its
// publication as it was, and refuses another commit, a card not at the Git
// host and a repeat, writing nothing.
func TestPullBuildsExpired(t *testing.T) {
	s := open(t)
	const a, b = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	card := publishedCard(t, s, b)
	if _, err := s.ReviewFeedback(card.ID, b, time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC), ReviewReason); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DecideWith(card.ID, ToHost, "", Options{Publishing: true}); err != nil {
		t.Fatal(err)
	}
	before, err := s.Publication(card.ID)
	if err != nil || before.FeedbackSince.IsZero() {
		t.Fatalf("the publication is %+v (%v)", before, err)
	}
	entries := len(mustHistory(t, s, card.ID))
	unchanged := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v, want ErrRefused", what, err)
		}
		if h := mustHistory(t, s, card.ID); len(h) != entries {
			t.Errorf("%s: an entry was written: %+v", what, h[len(h)-1])
		}
	}
	got, err := s.PullBuildsExpired(card.ID, a, expiredReason)
	unchanged("another commit", err)
	if got.ID != card.ID || got.State != atTheHost {
		t.Errorf("another commit returns %+v", got)
	}
	for _, c := range []struct{ commit, reason string }{{"", expiredReason}, {b, ClosedReason}} {
		if _, err := s.PullBuildsExpired(card.ID, c.commit, c.reason); err == nil || errors.Is(err, ErrRefused) {
			t.Errorf("%q, %q: %v, want a plain error", c.commit, c.reason, err)
		}
	}
	other := mustCreate(t, s, "another card")
	if _, err := s.PullBuildsExpired(other.ID, b, expiredReason); !errors.Is(err, ErrRefused) {
		t.Errorf("a card in the backlog: %v", err)
	}

	got, err = s.PullBuildsExpired(card.ID, b, expiredReason)
	if err != nil || got.State != needsYou || got.SendBacks != 0 {
		t.Fatalf("the published commit: %+v, %v", got, err)
	}
	entries++
	h := mustHistory(t, s, card.ID)
	if last := h[len(h)-1]; last.Cause != CauseHost || last.Reason != expiredReason || last.Run != "" || last.State != needsYou {
		t.Errorf("the entry is %+v", last)
	}
	if p, err := s.Publication(card.ID); err != nil || !reflect.DeepEqual(p, before) {
		t.Errorf("the publication is %+v (%v), was %+v", p, err, before)
	}
	m, err := s.Moves(got, true)
	if want := []Allowed{{SendBack, OptionalNote}, {ToSpec, OptionalNote}, {Drop, OptionalNote}}; err != nil || !reflect.DeepEqual(m, want) {
		t.Errorf("the moves are %v (%v), want %v", m, err, want)
	}
	if at, err := s.BuildsExpiredAt(KilnRepo); err != nil || !reflect.DeepEqual(at, map[int64]string{card.ID: b}) {
		t.Errorf("BuildsExpiredAt lists %v (%v)", at, err)
	}
	if at, err := s.BuildsExpiredAt("another repo"); err != nil || len(at) != 0 {
		t.Errorf("BuildsExpiredAt of another repo lists %v (%v)", at, err)
	}
	if at, err := s.AtHost(KilnRepo); err != nil || len(at) != 0 {
		t.Errorf("AtHost lists %v (%v)", at, err)
	}
	_, err = s.PullBuildsExpired(card.ID, b, expiredReason)
	unchanged("a repeat", err)
}

// TestPullBuildsBack puts a card whose builds expired back to the Git host,
// its publication as it was, and refuses a card that needs you for another
// reason, one the developer moved meanwhile, another commit and a repeat,
// writing nothing.
func TestPullBuildsBack(t *testing.T) {
	const a, b = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	expired := func(t *testing.T) (*Store, Card) {
		t.Helper()
		s := open(t)
		card := publishedCard(t, s, b)
		if _, err := s.PullBuildsExpired(card.ID, b, expiredReason); err != nil {
			t.Fatal(err)
		}
		return s, card
	}
	refused := func(t *testing.T, s *Store, card Card, commit string) {
		t.Helper()
		before := mustHistory(t, s, card.ID)
		if _, err := s.PullBuildsBack(card.ID, commit); !errors.Is(err, ErrRefused) {
			t.Errorf("%v, want ErrRefused", err)
		}
		if h := mustHistory(t, s, card.ID); len(h) != len(before) {
			t.Errorf("an entry was written: %+v", h[len(h)-1])
		}
	}

	t.Run("back", func(t *testing.T) {
		s, card := expired(t)
		before, _ := s.Publication(card.ID)
		got, err := s.PullBuildsBack(card.ID, b)
		if err != nil || got.State != atTheHost || got.SendBacks != 0 {
			t.Fatalf("%+v, %v", got, err)
		}
		h := mustHistory(t, s, card.ID)
		if last := h[len(h)-1]; last.Cause != CauseHost || last.Reason != BuildsBackReason || last.State != atTheHost {
			t.Errorf("the entry is %+v", last)
		}
		if p, err := s.Publication(card.ID); err != nil || !reflect.DeepEqual(p, before) {
			t.Errorf("the publication is %+v (%v), was %+v", p, err, before)
		}
		if at, err := s.BuildsExpiredAt(KilnRepo); err != nil || len(at) != 0 {
			t.Errorf("BuildsExpiredAt lists %v (%v)", at, err)
		}
		if at, err := s.AtHost(KilnRepo); err != nil || at[card.ID] != b {
			t.Errorf("AtHost lists %v (%v)", at, err)
		}
		refused(t, s, card, b) // a repeat
	})
	t.Run("a closed pull request", func(t *testing.T) {
		s := open(t)
		card := publishedCard(t, s, b)
		if _, err := s.PullRequestClosed(card.ID, b); err != nil {
			t.Fatal(err)
		}
		refused(t, s, card, b)
	})
	t.Run("sent back meanwhile", func(t *testing.T) {
		s, card := expired(t)
		if _, err := s.Decide(card.ID, SendBack, ""); err != nil {
			t.Fatal(err)
		}
		refused(t, s, card, b)
		if h := mustHistory(t, s, card.ID); strings.HasPrefix(h[len(h)-1].Reason, BuildsBackReason) {
			t.Errorf("the last entry is %+v", h[len(h)-1])
		}
	})
	t.Run("another commit", func(t *testing.T) {
		s, card := expired(t)
		refused(t, s, card, a)
	})
	t.Run("no commit", func(t *testing.T) {
		s, card := expired(t)
		if _, err := s.PullBuildsBack(card.ID, ""); err == nil || errors.Is(err, ErrRefused) {
			t.Errorf("%v, want a plain error", err)
		}
	})
}
