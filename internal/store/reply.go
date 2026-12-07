package store

import (
	"errors"
	"fmt"
	"strings"
)

// The reasons of the rule's entries for Kiln's replies on the Git host
// (ADR 0028), each followed by the comment's token, and the refusal's reason
// after ": " for ReplyRefusedReason.
const (
	// ReplyReason begins the reason of the entry for a reply that the
	// repo's reply command posted under a reviewer's comment.
	ReplyReason = "Kiln replied on the Git host to the comment "
	// ReplyRefusedReason begins the reason of the entry for a reply that the
	// reply command refused for good, such as on a hit of its scan: the
	// comment is the developer's to answer.
	ReplyRefusedReason = "Kiln did not reply to the comment "
)

// perCommentLine is the line that begins an implement report's section of
// replies, one entry per comment of a reviewer's feedback.
const perCommentLine = "## Per comment"

// ReplyRound is what the core replies on the Git host from, for a card whose
// update after the developer's send-back from a reviewer's feedback is
// published (ReplyRound).
type ReplyRound struct {
	// SentBack is the number of the developer's send-back entry, F.
	SentBack int64
	// Commit is the card's published commit.
	Commit string
	// Feedback are the reasons of the Git host's entries whose blocks hold
	// the comments the round may answer: the first look's, the entry before
	// F, and the comments read at the send-back's, when there is one.
	Feedback []string
	// Report is the text of the newest implement report of the round that
	// has a line "## Per comment"; empty when none has.
	Report string
	// Answered are the tokens of the comments that entries after F answered,
	// with a reply or a refusal.
	Answered map[string]bool
}

// ReplyRound returns the round a card's replies on the Git host are posted
// for, or false when there is none. It only reads. The card must be at the
// Git host with a publication that has a commit and an address. F is the
// card's newest entry that is the developer's send-back after feedback: the
// developer's, at implement waiting for a run, about no proposal, whose
// previous entry about no proposal is the Git host's feedback (Feedback). P
// is the first entry after F whose reason begins with PublishedReason: the
// update is published. A run that wrote a spec and ended between F and P
// ends the round, as does no P. No store version is needed: only entries and
// documents are read.
func (s *Store) ReplyRound(card int64) (ReplyRound, bool, error) {
	c, err := s.Card(card)
	if err != nil {
		return ReplyRound{}, false, err
	}
	pub, err := s.Publication(card)
	if err != nil {
		return ReplyRound{}, false, err
	}
	if c.State != atHost || pub.Commit == "" || pub.Address == "" {
		return ReplyRound{}, false, nil
	}
	all, err := s.History(card)
	if err != nil {
		return ReplyRound{}, false, err
	}
	var h []Entry
	for _, e := range all {
		if e.Proposal == 0 {
			h = append(h, e)
		}
	}
	f := -1
	for i := len(h) - 1; i > 0; i-- {
		e, before := h[i], h[i-1]
		if e.Cause == CauseDeveloper && e.State == (State{Implement, Run}) && Feedback(before.State, before.Cause, before.Reason) {
			f = i
			break
		}
	}
	if f < 0 {
		return ReplyRound{}, false, nil
	}
	p := -1
	for i := f + 1; i < len(h); i++ {
		if h[i].Cause == CauseRule && strings.HasPrefix(h[i].Reason, PublishedReason) {
			p = i
			break
		}
	}
	if p < 0 {
		return ReplyRound{}, false, nil
	}
	round := ReplyRound{SentBack: h[f].Number, Commit: pub.Commit, Feedback: []string{h[f-1].Reason}, Answered: map[string]bool{}}
	var runs []string
	for _, e := range h[f+1 : p] {
		if e.Run != "" {
			runs = append(runs, e.Run)
		}
		if e.Cause == CauseHost && strings.HasPrefix(e.Reason, LaterFeedbackReason) {
			round.Feedback = append(round.Feedback, e.Reason)
		}
	}
	for _, e := range h[f+1:] {
		if e.Cause != CauseRule {
			continue
		}
		if token, ok := strings.CutPrefix(e.Reason, ReplyReason); ok {
			round.Answered[token] = true
		} else if rest, ok := strings.CutPrefix(e.Reason, ReplyRefusedReason); ok {
			token, _, _ := strings.Cut(rest, ": ")
			round.Answered[token] = true
		}
	}
	// The runs' documents, the newest first.
	for i := len(runs) - 1; i >= 0; i-- {
		docs, err := runDocuments(s.db, runs[i])
		if err != nil {
			return ReplyRound{}, false, err
		}
		for _, d := range docs {
			switch {
			case d.Kind == KindSpec:
				return ReplyRound{}, false, nil // a return to spec ends the round
			case d.Kind == KindReport && round.Report == "" && hasPerComment(d.Text):
				round.Report = d.Text
			}
		}
	}
	return round, true, nil
}

// hasPerComment says whether a report has the line "## Per comment".
func hasPerComment(text string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == perCommentLine {
			return true
		}
	}
	return false
}

// runDocuments reads the documents a run wrote, proposals left out.
func runDocuments(q querier, run string) ([]Document, error) {
	rows, err := q.Query(`SELECT kind, run, text FROM specs WHERE run = ? ORDER BY rowid`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Document
	for rows.Next() {
		var d Document
		if err := rows.Scan(&d.Kind, &d.Run, &d.Text); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// Replied records Kiln's reply on the Git host under the comment of the
// token: an entry of the rule with the reason ReplyReason and the token, or,
// when refused is not empty, ReplyRefusedReason, the token, ": " and refused,
// for a reply the reply command refused for good. The card stays where it is
// and keeps its since. A card that is no longer at the Git host with an
// address is refused with ErrRefused, and nothing is written.
func (s *Store) Replied(card int64, token, refused string) (Card, error) {
	if token == "" || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' }) {
		return Card{}, errors.New("a reply needs a comment's token without spaces")
	}
	reason := ReplyReason + token
	if refused != "" {
		reason = ReplyRefusedReason + token + ": " + refused
	}
	return s.change(edit{id: card, cause: CauseRule, reason: reason, always: true,
		keepSince: func(State, Facts) bool { return true },
		next: func(from State, f Facts) (State, error) {
			if from != atHost || !f.Published {
				return State{}, fmt.Errorf("%w: card %d is in %s waiting for %s, with an address: %v",
					ErrRefused, card, from.Stage, from.WaitsFor, f.Published)
			}
			return atHost, nil
		}})
}
