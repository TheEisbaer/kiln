package tick

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/TheEisbaer/kiln/internal/run"
	"github.com/TheEisbaer/kiln/internal/store"
)

// maxResumedSendBacks is the number of send-backs from which an implement run
// starts fresh rather than resume: a session holds two failed attempts at
// most (ADR 0053, rule 4). Collisions do not count: a collision round is no
// failed attempt.
const maxResumedSendBacks = 3

// choice is what the tick decided for an implement or a spec run: the session
// it resumes, or nil, and why it starts fresh when it could have resumed. Both
// are zero for a run that has nothing to resume, such as the first implement
// run after an approval or a card's first spec run, and for every review run.
type choice struct {
	resume *run.Resume
	why    string
}

// sessionFor decides which session the card's run self resumes (ADR 0053).
// An implement run and a spec run resume; a review run never does. The
// candidate of an implement run is the card's newest implement run that
// finished and is newer than every spec run of the card; that of a spec run
// is the card's newest spec run that finished, whatever ran after it, so a
// spec run after a send-back to spec resumes too. A spec run that ended
// without a spec it could read, or without the web, finished all the same. It
// starts fresh, saying why, when a run of its stage after the candidate did
// not finish, when an implement run's card was sent back maxResumedSendBacks
// times or more (spec has no such bound, rule 5), when the store has no
// session of the candidate, or when its record cannot be resumed
// (run.Resumable). The rules come before the facts, so the why given is the
// one that decides. It reads the store and the candidate's session.tar's
// headers, and writes nothing.
func (c *core) sessionFor(card store.Card, self string) (choice, error) {
	if card.Stage != store.Implement && card.Stage != store.Spec {
		return choice{}, nil
	}
	runs, err := c.store.Runs(card.ID)
	if err != nil {
		return choice{}, err
	}
	var after []store.RunAt // the runs of the card's stage that count
	for _, r := range runs {
		switch {
		case r.ID == self:
		case r.Stage == card.Stage:
			after = append(after, r)
		case r.Stage == store.Spec:
			after = nil // an implement run's list starts again at every spec run
		}
	}
	at := -1
	for i := len(after) - 1; i >= 0 && at < 0; i-- {
		if after[i].Ending == store.Finished {
			at = i
		}
	}
	if at < 0 {
		return choice{}, nil
	}
	candidate := after[at]
	fresh := func(format string, a ...any) (choice, error) {
		return choice{why: run.Printable(fmt.Sprintf(format, a...))}, nil
	}
	if at < len(after)-1 {
		return fresh("the newest %s run %s did not finish", card.Stage, after[len(after)-1].ID)
	}
	if card.Stage == store.Implement && card.SendBacks >= maxResumedSendBacks {
		return fresh("the card was sent back %d times", card.SendBacks)
	}
	session := candidate.Cost.Session
	if session == "" {
		return fresh("run %s has no session in the store", candidate.ID)
	}
	if err := run.Resumable(filepath.Join(c.Data, "runs"), candidate.ID, session); err != nil {
		words := strings.TrimPrefix(err.Error(), run.ErrNotResumable.Error()+": ")
		return fresh("the record of run %s cannot be resumed: %s", candidate.ID, words)
	}
	return choice{resume: &run.Resume{Run: candidate.ID, Session: session}}, nil
}

// startWords is what the core's line on a run that starts adds to "starts".
func (ch choice) startWords() string {
	switch {
	case ch.resume != nil:
		return ", resuming the session of run " + ch.resume.Run
	case ch.why != "":
		return " fresh: " + ch.why
	}
	return ""
}

// resumeSuffix ends the entry of an implement or a spec run whose verdict
// came from its record: what the record says it resumed, whichever core
// started it, or else why it started fresh, from the choice made now. A run whose record names no
// session while the choice now would resume was started by a core from
// before resuming, so it only says that it started fresh. A resumed run that
// ended before system/init (beforeInit) says that the session could not be
// resumed.
func (c *core) resumeSuffix(card store.Card, self string, resumed *run.Resume, beforeInit bool) (string, error) {
	switch {
	case resumed != nil && beforeInit:
		return "; the session of run " + resumed.Run + " could not be resumed", nil
	case resumed != nil:
		return "; resumed the session of run " + resumed.Run + ", whose cost the result includes", nil
	}
	ch, err := c.sessionFor(card, self)
	switch {
	case err != nil:
		return "", err
	case ch.resume != nil:
		return "; started fresh", nil
	case ch.why != "":
		return "; started fresh: " + ch.why, nil
	}
	return "", nil
}
