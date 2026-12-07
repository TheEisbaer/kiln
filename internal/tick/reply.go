package tick

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/TheEisbaer/kiln/internal/run"
	"github.com/TheEisbaer/kiln/internal/settings"
	"github.com/TheEisbaer/kiln/internal/store"
)

// Replies on the Git host (ADR 0028). Once the update made after the
// developer's send-back from a reviewer's feedback is published, a replier
// beside the tick, like a checker, posts under each comment that the update
// changed the reply the implement run wrote for it in its report's
// "## Per comment", through the card's repo's reply command. A comment is
// named by the token the check result command printed for it on a line
// "Reply-To: <token>", which the run copies into its entry; the core takes only
// the tokens of the feedback it kept. Each reply is an entry of the rule, so a
// repeat after a restart knows what was answered (ADR 0035); a reply posted
// and not yet recorded when the core was killed is posted again only if the
// command does not find it, by its whole trailer, under the comment.
//
// What the core knows of the repliers is in memory only, a guard and a pace,
// as for the checks.

// replyLimit bounds one run of the reply command. Only the test changes it.
var replyLimit = time.Minute

// The variables the reply command is told besides envCommit.
const (
	envReplyTo   = "KILN_REPLY_TO"
	envReplyFile = "KILN_REPLY_FILE"
)

// replyRefused is the exit status of a reply command that refused the reply
// for good, such as on a hit of its scan: the core records it and does not
// try that comment again.
const replyRefused = 3

// maxReply is the longest reply the core posts, in bytes.
const maxReply = 1500

// trailerStart begins the trailer that ends every reply. A reply command
// recognises its own replies by the whole trailer (README).
const trailerStart = "_Posted by Kiln, the developer's coding agent,"

// trailer is the line that ends a reply posted after the update in the
// commit.
func trailer(commit string) string {
	return trailerStart + " after the update in " + commit[:12] + "; the developer did not type it._"
}

// replyBody is the text a reply command posts: the reply, an empty line and
// the trailer.
func replyBody(reply, commit string) string {
	return reply + "\n\n" + trailer(commit) + "\n"
}

// replyToLine is the line by which a check result command marks a comment
// that can be answered, after its heading, with the comment's token.
var replyToLine = regexp.MustCompile(`^Reply-To: ([A-Za-z0-9._:/-]{1,100})$`)

// tokensOf are the tokens of the comments in the blocks of the Git host's
// entries, the reasons given: every line "Reply-To: <token>" after the
// reason's first empty line.
func tokensOf(reasons []string) map[string]bool {
	tokens := map[string]bool{}
	for _, reason := range reasons {
		_, block, ok := strings.Cut(reason, "\n\n")
		if !ok {
			continue
		}
		for _, line := range strings.Split(block, "\n") {
			if m := replyToLine.FindStringSubmatch(line); m != nil {
				tokens[m[1]] = true
			}
		}
	}
	return tokens
}

// commentEntry is one entry of a report's "## Per comment": the comment's
// token, "none" or empty for a comment without one, what was done, and the
// reply.
type commentEntry struct {
	token, done, reply string
}

// The kinds of what was done for a comment, as an entry's line Done: gives
// them; only doneChanged is replied to.
const doneChanged = "changed"

// perComment reads the entries of a report's section "## Per comment": from
// that line to the next line that begins with "## ", or to the end. An entry
// begins at each line that begins with "### ". Its lines are trimmed and a
// leading "- " dropped; the values of Reply-To: and Done: lose backticks
// around them; the reply runs on over the lines after Reply: up to an empty
// line or the next line of the entry, its whitespace folded to single spaces,
// and is made printable. No section gives no entries.
func perComment(report string) []commentEntry {
	var entries []commentEntry
	in, replying := false, false
	for _, raw := range strings.Split(report, "\n") {
		if !in {
			in = strings.TrimSpace(raw) == "## Per comment"
			continue
		}
		if strings.HasPrefix(raw, "## ") {
			break
		}
		line := strings.TrimSpace(raw)
		line = strings.TrimSpace(strings.TrimPrefix(line, "- "))
		if strings.HasPrefix(line, "### ") {
			entries = append(entries, commentEntry{})
			replying = false
			continue
		}
		if len(entries) == 0 {
			continue
		}
		e := &entries[len(entries)-1]
		switch {
		case strings.HasPrefix(line, "Reply-To:"):
			e.token, replying = unquote(strings.TrimPrefix(line, "Reply-To:")), false
		case strings.HasPrefix(line, "Done:"):
			e.done, replying = unquote(strings.TrimPrefix(line, "Done:")), false
		case strings.HasPrefix(line, "Reply:"):
			e.reply, replying = strings.TrimPrefix(line, "Reply:"), true
		case line == "":
			replying = false
		case replying:
			e.reply += " " + line
		}
	}
	for i := range entries {
		entries[i].reply = run.Printable(strings.Join(strings.Fields(entries[i].reply), " "))
	}
	return entries
}

// unquote is a value trimmed, without backticks around it.
func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && strings.HasPrefix(v, "`") && strings.HasSuffix(v, "`") {
		v = strings.TrimSpace(v[1 : len(v)-1])
	}
	return v
}

// due are the entries of a report that are posted, in the report's order:
// those whose Done: is changed, whose token is one of the round's and not
// answered yet, whose reply is 1 to maxReply bytes, and which are the first
// entry with that token. skipped says why an entry that was changed is not
// posted, by its token, for a token that is not in the feedback and a reply
// that is empty or too long; the others are passed over without a word.
func due(entries []commentEntry, tokens, answered map[string]bool) (posted []commentEntry, skipped map[string]string) {
	skipped = map[string]string{}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.token == "" || e.token == "none" {
			continue
		}
		first := !seen[e.token]
		seen[e.token] = true
		switch {
		case !first || e.done != doneChanged || answered[e.token]:
		case !tokens[e.token]:
			skipped[e.token] = "the report names a comment that is not in the feedback"
		case e.reply == "":
			skipped[e.token] = "the report's reply is empty"
		case len(e.reply) > maxReply:
			skipped[e.token] = fmt.Sprintf("the report's reply is longer than %d bytes", maxReply)
		default:
			posted = append(posted, e)
		}
	}
	return posted, skipped
}

// replyState is what the core knows of the replies of one card at the Git
// host: the card's repo, when its replier last started, and whether one runs.
type replyState struct {
	repo    settings.Repo
	last    time.Time
	running bool
}

// startRepliers starts a replier for each card of a repo at the Git host
// whose look is due, when the repo has a reply command: one that has none
// running, which this core has not looked at yet or last looked at
// checkEvery ago. The state of a card of the repo that is no longer at the
// Git host is dropped once no replier runs for it.
func (c *core) startRepliers(ctx context.Context, repo settings.Repo, published map[int64]string) {
	if repo.ReplyCommand == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.replying == nil {
		c.replying = map[int64]*replyState{}
	}
	for id, st := range c.replying {
		if _, ok := published[id]; st.repo.Name == repo.Name && !st.running && !ok {
			delete(c.replying, id)
		}
	}
	for _, id := range slices.Sorted(func(yield func(int64) bool) {
		for id := range published {
			if !yield(id) {
				return
			}
		}
	}) {
		if ctx.Err() != nil {
			return
		}
		st := c.replying[id]
		if st == nil {
			st = &replyState{repo: repo}
			c.replying[id] = st
		}
		if st.running || (!st.last.IsZero() && time.Since(st.last) < checkEvery) {
			continue
		}
		st.running, st.last = true, time.Now()
		c.followers.Add(1)
		go func() {
			defer c.followers.Done()
			defer func() {
				c.mu.Lock()
				st.running = false
				c.mu.Unlock()
			}()
			c.reply(ctx, repo, id)
		}()
	}
}

// sayReply says a text about a card's replies on the error output, made
// printable, once in the core's life for the key.
func (c *core) sayReply(key, text string) {
	c.mu.Lock()
	if c.replySaid == nil {
		c.replySaid = map[string]bool{}
	}
	said := c.replySaid[key]
	c.replySaid[key] = true
	c.mu.Unlock()
	if !said {
		fmt.Fprintln(c.errOut, run.Printable(text))
	}
}

// reply posts the replies due for a card's round, one after another in the
// report's order, and records each. A failure that is not a refusal ends the
// pass, and the next pass tries again; an interrupt writes nothing.
func (c *core) reply(ctx context.Context, repo settings.Repo, id int64) {
	round, ok, err := c.store.ReplyRound(id)
	if err != nil {
		if ctx.Err() == nil {
			fmt.Fprintf(c.errOut, "kiln core: card %d: the replies on the Git host are not read: %s\n", id, run.Printable(err.Error()))
		}
		return
	}
	if !ok {
		return
	}
	prefix := fmt.Sprintf("kiln core: card %d: ", id)
	if !commitName.MatchString(round.Commit) {
		c.sayReply(fmt.Sprintf("%d/commit", id), prefix+"the published commit is not a commit name; Kiln posts no reply")
		return
	}
	if round.Report == "" {
		c.sayReply(fmt.Sprintf("%d/%d/report", id, round.SentBack), prefix+
			"no implement report of the update has a section ## Per comment, so Kiln posts no reply on the Git host; the comments are yours to answer")
		return
	}
	posted, skipped := due(perComment(round.Report), tokensOf(round.Feedback), round.Answered)
	for _, token := range slices.Sorted(func(yield func(string) bool) {
		for t := range skipped {
			if !yield(t) {
				return
			}
		}
	}) {
		c.sayReply(fmt.Sprintf("%d/%s/skipped", id, token), prefix+"Kiln posts no reply to the comment "+cut(token, 100)+": "+skipped[token])
	}
	for _, e := range posted {
		if ctx.Err() != nil {
			return
		}
		file := filepath.Join(c.Data, "reply", fmt.Sprintf("card-%d.md", id))
		if err := writeAtomically(file, []byte(replyBody(e.reply, round.Commit))); err != nil {
			c.sayReply(fmt.Sprintf("%d/%s/failed", id, e.token), prefix+"the reply to the comment "+e.token+" is not written: "+err.Error())
			return
		}
		at("reply/before-command")
		refused, failure := c.runReply(ctx, repo.ReplyCommand, round.Commit, e.token, file)
		if ctx.Err() != nil {
			return // an interrupt: the next core replies again, and the command finds its reply
		}
		if failure != "" {
			c.sayReply(fmt.Sprintf("%d/%s/failed", id, e.token), prefix+"the reply to the comment "+e.token+" is not posted, and is tried again later: "+failure)
			return
		}
		at("reply/before-keep")
		if _, err := c.store.Replied(id, e.token, refused); err != nil {
			if !errors.Is(err, store.ErrRefused) {
				fmt.Fprintf(c.errOut, "kiln core: card %d: the reply to the comment %s is not recorded: %s\n", id, e.token, run.Printable(err.Error()))
			}
			return // the card left the Git host meanwhile
		}
		if refused != "" {
			fmt.Fprintln(c.errOut, run.Printable(prefix+"the reply command refused the reply to the comment "+e.token+
				" for good, so the comment is yours to answer: "+refused))
			continue
		}
		fmt.Fprintf(c.out, "card %d: replied on the Git host to the comment %s\n", id, e.token)
	}
}

// runReply runs command, the reply command of a card's repo, for the comment
// of the token: with sh -c, in the data directory, with no standard input,
// for at most replyLimit, its session killed with it, and with the
// environment of the core without any name that begins with KILN_, and
// KILN_COMMIT, the published commit, KILN_REPLY_TO, the token, and
// KILN_REPLY_FILE, the file with the reply's text. Its standard output is
// ignored. Exit status 0 is posted, or there already; exit status 3 is
// refused, with its standard error as the reason; anything else is the
// failure, with its standard error.
func (c *core) runReply(ctx context.Context, command, commit, token, file string) (refused, failure string) {
	cctx, cancel := context.WithTimeout(ctx, replyLimit)
	defer cancel()
	cmd := exec.CommandContext(cctx, "sh", "-c", command)
	cmd.Dir = c.Data
	cmd.Env = append(withoutKiln(), envCommit+"="+commit, envReplyTo+"="+token, envReplyFile+"="+file)
	detach(cmd)
	stderr := &tail{max: 4 * maxReason}
	cmd.Stderr = stderr
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.Is(cctx.Err(), context.DeadlineExceeded):
		return "", fmt.Sprintf("the reply command did not end within %s", replyLimit)
	case errors.As(err, &exit) && exit.ExitCode() == replyRefused:
		refused = said(stderr)
		if refused == "" {
			refused = fmt.Sprintf("the reply command exited with status %d", replyRefused)
		}
		return refused, ""
	case err != nil:
		failure = "the reply command failed: " + err.Error()
		if s := said(stderr); s != "" {
			failure += ": " + s
		}
		return "", failure
	}
	return "", ""
}
