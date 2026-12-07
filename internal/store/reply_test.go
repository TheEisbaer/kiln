package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The reports of the reply tests: one with a section of replies, one without.
const (
	replyReport   = "# Report\n\n## Per comment\n\n### ann, NOTES.md:2\nReply-To: 11/1\nDone: changed\nReply: Said why.\n"
	noReplyReport = "# Report\n\nFixed the finding.\n"
	feedC         = "cccccccccccccccccccccccccccccccccccccccc"
)

// replyFeedback is a reason of the Git host's feedback with a comment that
// can be answered.
const replyFeedback = ReviewReason + "\n\n```text\nann NOTES.md:2:\nReply-To: 11/1\nsay why\n```\n"

// endWith adds a run of the card, numbered n, and ends it at the state with
// the documents.
func endWith(t *testing.T, s *Store, card int64, n int, to State, docs ...*Doc) {
	t.Helper()
	id := fmt.Sprintf("r%d-%d", card, n)
	mustAddRun(t, s, RunRow{ID: id, Card: card, Commit: feedA, Model: "m", Effort: "high"})
	if _, err := s.EndRun(id, Finished, "exit 0", to, Cost{}, docs...); err != nil {
		t.Fatal(err)
	}
}

// sentBackRound writes a card at the Git host whose reviewer's feedback the
// developer sent back to implement; the card waits for its implement run.
func sentBackRound(t *testing.T, s *Store) int64 {
	t.Helper()
	card := atHostWith(t, s, feedA)
	if _, err := s.ReviewFeedback(card, feedA, time.Now(), replyFeedback); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(card, SendBack, ""); err != nil {
		t.Fatal(err)
	}
	return card
}

// publishedAgain ends an implement run with the report and a review that
// passes, from n on, and publishes the card again as commit.
func publishedAgain(t *testing.T, s *Store, card int64, n int, report, commit string) {
	t.Helper()
	endWith(t, s, card, n, State{Review, Run}, &Doc{Kind: KindReport, Text: report})
	endWith(t, s, card, n+1, passed, &Doc{Kind: KindReview, Text: "Verdict: passes\n"})
	if _, err := s.DecideWith(card, Publish, "", Options{Publishing: true, WorkflowYes: "c0ffee"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.KeepPullRequest(card, commit, "https://git.example/pull/1"); err != nil {
		t.Fatal(err)
	}
}

// TestReplyRound finds the round of a card whose update after the send-back
// is published, records a reply with the card kept where it is, and does not
// find the answered comment's round again after a republish.
func TestReplyRound(t *testing.T) {
	s := open(t)
	card := sentBackRound(t, s)
	if _, ok, err := s.ReplyRound(card); err != nil || ok {
		t.Errorf("a round in implement: %v %v, want none", ok, err)
	}
	publishedAgain(t, s, card, 1, replyReport, feedB)
	r, ok, err := s.ReplyRound(card)
	if err != nil || !ok || r.Commit != feedB || r.Report != replyReport || len(r.Feedback) != 1 || r.Feedback[0] != replyFeedback || len(r.Answered) != 0 {
		t.Fatalf("the round is %+v %v %v", r, ok, err)
	}

	var since0 string
	if err := s.db.QueryRow(`SELECT since FROM cards WHERE id = ?`, card).Scan(&since0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replied(card, "11/1", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replied(card, "12/1", "gitleaks found a secret"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Replied(card, "a b", ""); err == nil {
		t.Error("a token with a space is recorded")
	}
	h := mustHistory(t, s, card)
	if e := h[len(h)-2]; e.Cause != CauseRule || e.State != atTheHost || e.Reason != ReplyReason+"11/1" || e.Run != "" {
		t.Errorf("the reply's entry is %+v", e)
	}
	if e := h[len(h)-1]; e.Reason != ReplyRefusedReason+"12/1: gitleaks found a secret" {
		t.Errorf("the refusal's entry is %+v", e)
	}
	var since1 string
	if err := s.db.QueryRow(`SELECT since FROM cards WHERE id = ?`, card).Scan(&since1); err != nil || since1 != since0 {
		t.Errorf("since is %q (%v), want %q", since1, err, since0)
	}
	r, ok, err = s.ReplyRound(card)
	if err != nil || !ok || !r.Answered["11/1"] || !r.Answered["12/1"] || len(r.Answered) != 2 {
		t.Errorf("the round after the replies is %+v %v %v", r, ok, err)
	}

	// A failed check and a republish: P stays the first publishing after F,
	// so the answered comments stay answered, and the report stays the one
	// of the round.
	if _, err := s.CheckFailed(card, feedB, State{Implement, Run}, CheckFailedReason+" for "+feedB); err != nil {
		t.Fatal(err)
	}
	publishedAgain(t, s, card, 3, noReplyReport, feedC)
	r, ok, err = s.ReplyRound(card)
	if err != nil || !ok || r.Commit != feedC || r.Report != replyReport || !r.Answered["11/1"] {
		t.Errorf("the round after a republish is %+v %v %v", r, ok, err)
	}

	// A card that is done is refused, and nothing is written.
	if _, err := s.MoveWithReason(card, atTheHost, State{Done, Nothing}, CauseHost, MergedReason); err != nil {
		t.Fatal(err)
	}
	n := len(mustHistory(t, s, card))
	if _, err := s.Replied(card, "13/1", ""); !errors.Is(err, ErrRefused) {
		t.Errorf("a reply on a card that is done: %v, want ErrRefused", err)
	}
	if len(mustHistory(t, s, card)) != n {
		t.Error("a refused reply wrote an entry")
	}
	if _, ok, err := s.ReplyRound(card); err != nil || ok {
		t.Errorf("a round of a card that is done: %v %v", ok, err)
	}
}

// TestReplyRoundEnds finds no round after a spec run between the send-back
// and the publishing, without a send-back after feedback, and for a card
// that is not at the Git host; it takes the newest report of the round that
// has the section, not the newest report.
func TestReplyRoundEnds(t *testing.T) {
	s := open(t)
	none := func(what string, card int64) {
		t.Helper()
		if r, ok, err := s.ReplyRound(card); err != nil || ok {
			t.Errorf("%s: the round is %+v %v %v, want none", what, r, ok, err)
		}
	}

	// A spec run between F and P, as a return to spec leaves.
	a := sentBackRound(t, s)
	endWith(t, s, a, 1, State{Implement, Run}, &Doc{Kind: KindSpec, Text: "# Spec\n"})
	publishedAgain(t, s, a, 2, replyReport, feedB)
	none("a spec run in the round", a)

	// No send-back after feedback: published, and at the Git host.
	b := atHostWith(t, s, feedA)
	none("no feedback", b)
	if _, err := s.ReviewFeedback(b, feedA, time.Now(), replyFeedback); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Decide(b, ToHost, ""); err != nil {
		t.Fatal(err)
	}
	none("to-host after feedback", b)

	// Not at the Git host: under "needs you" for feedback after the round.
	c := sentBackRound(t, s)
	publishedAgain(t, s, c, 1, replyReport, feedB)
	if _, ok, _ := s.ReplyRound(c); !ok {
		t.Fatal("no round")
	}
	if _, err := s.ReviewFeedback(c, feedB, time.Now(), replyFeedback); err != nil {
		t.Fatal(err)
	}
	none("needs you", c)

	// The newest report with the section: the review sent the first update
	// back, and the second implement run wrote no section.
	d := sentBackRound(t, s)
	endWith(t, s, d, 1, State{Review, Run}, &Doc{Kind: KindReport, Text: replyReport})
	endWith(t, s, d, 2, State{Implement, Run}, &Doc{Kind: KindReview, Text: "Verdict: goes back\n"})
	publishedAgain(t, s, d, 3, noReplyReport, feedB)
	if r, ok, err := s.ReplyRound(d); err != nil || !ok || r.Report != replyReport {
		t.Errorf("the round is %+v %v %v, want the first report", r, ok, err)
	}

	// The comments read at the send-back are in the round's feedback.
	e := sentBackRound(t, s)
	sent := mustSentBack(t, s, e)
	later := LaterFeedbackReason + "\n\n```text\ncarol\nReply-To: 13/1\n```\n"
	if _, err := s.LaterFeedback(e, sent.Number, time.Now(), later); err != nil {
		t.Fatal(err)
	}
	publishedAgain(t, s, e, 1, replyReport, feedB)
	if r, ok, err := s.ReplyRound(e); err != nil || !ok || len(r.Feedback) != 2 || r.Feedback[1] != later || !strings.HasPrefix(r.Feedback[0], ReviewReason) {
		t.Errorf("the round is %+v %v %v, want both blocks", r, ok, err)
	}
}
