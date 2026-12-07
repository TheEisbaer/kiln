package tick

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TheEisbaer/kiln/internal/settings"
	"github.com/TheEisbaer/kiln/internal/store"
)

// replyCommand is the stand-in for a repo's reply command, which a test
// writes into its directory dir. Each call writes its environment, its
// working directory and its standard input to dir/env.<n>, and the reply's
// text to dir/body.<n>, and is counted in dir/calls after both, each file
// written to a temporary file and renamed into place. It prints a line on
// standard output, which the core ignores. What it does then is in
// dir/mode.<n>, or else dir/mode: "fail" exits 1 with a line on standard
// error; "refuse" exits 3 with one; anything else exits 0.
const replyCommand = `set -eu
dir=%s
n=$(( $(cat "$dir/calls" 2>/dev/null || echo 0) + 1 ))
{ env; echo "WORKDIR=$(pwd)"; echo "STDIN=$(cat)"; } > "$dir/env.$n.tmp"
mv "$dir/env.$n.tmp" "$dir/env.$n"
cp "$KILN_REPLY_FILE" "$dir/body.$n.tmp"
mv "$dir/body.$n.tmp" "$dir/body.$n"
echo "$n" > "$dir/calls.tmp"; mv "$dir/calls.tmp" "$dir/calls"
echo "posted the reply"
mode=$(cat "$dir/mode.$n" 2>/dev/null || cat "$dir/mode" 2>/dev/null || true)
case "$mode" in
    fail) echo "the Git host said no" >&2; exit 1 ;;
    refuse) echo "gitleaks found a secret" >&2; exit 3 ;;
esac
`

// replyFeedback is the stand-in check result command's feedback of the reply
// tests: two comments that can be answered.
const replyFeedback = "ann NOTES.md:2:\nReply-To: 11/1\nsay why this line\n\nbob NOTES.md:3:\nReply-To: 12/1\nrename the file"

// The reply the stand-in implement run wrote for the comment 11/1, and its
// report: 11/1 changed, 12/1 left to the developer.
const (
	changedReply = "Added a sentence on why the line is there."
	replyReport  = "# Report\n\nAdded why.\n\n## Per comment\n\n" +
		"### ann, NOTES.md:2\nReply-To: 11/1\nDone: changed\nReply: Added a sentence on why the line is there.\n\n" +
		"### bob, NOTES.md:3\nReply-To: 12/1\nDone: the developer's\nReply: Renaming the file is left to the developer.\n"
)

// replying is a checking bench whose core has the stand-in reply command in
// the repo's settings, with its own directory.
type replying struct {
	*checking
	dir     string // the reply command's directory
	command string // the reply command the core is given
}

// newReplying makes a checking bench with the stand-in reply command, whose
// check result command prints replyFeedback on its first call and passed on
// every other.
func newReplying(t *testing.T) *replying {
	t.Helper()
	p := &replying{checking: newChecking(t), dir: t.TempDir()}
	p.command = fmt.Sprintf(replyCommand, p.dir)
	p.checkMode(t, 1, "feedback")
	p.checkMode(t, 0, "passed")
	write(t, p.check, map[string]string{"feedback": replyFeedback})
	return p
}

// start starts a core whose one repo is given as a settings list, with the
// reply command, which only the settings give.
func (p *replying) start(t *testing.T, e *fakeEngine, runs int) *running {
	t.Helper()
	cfg := p.cfg
	defer func() { p.cfg = cfg }()
	p.cfg.Repos = []settings.Repo{{Name: store.KilnRepo, Copy: cfg.Repo, Own: true, PublishCommand: cfg.PublishCommand,
		CheckResultCommand: cfg.CheckResultCommand, SpecHosts: cfg.Hosts, ReplyCommand: p.command}}
	p.cfg.Repo, p.cfg.PublishCommand, p.cfg.CheckResultCommand, p.cfg.Hosts = "", "", "", nil
	return p.checking.start(t, e, runs)
}

// replies is how often the reply command ran.
func (p *replying) replies(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(p.dir, "calls"))
	if os.IsNotExist(err) {
		return 0
	}
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return n
}

// replyEnv is what the nth call of the reply command was told, by name.
func (p *replying) replyEnv(t *testing.T, n int) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(string(readFile(t, filepath.Join(p.dir, fmt.Sprintf("env.%d", n)))), "\n") {
		if name, value, ok := strings.Cut(line, "="); ok {
			out[name] = value
		}
	}
	return out
}

// replyMode sets what the reply command does: for every call, or for call n.
func (p *replying) replyMode(t *testing.T, n int, mode string) {
	t.Helper()
	name := "mode"
	if n > 0 {
		name = fmt.Sprintf("mode.%d", n)
	}
	write(t, p.dir, map[string]string{name: mode})
}

// replyEntries are the entries of a card of Kiln's replies and refusals.
func (p *replying) replyEntries(t *testing.T, card int64) []store.Entry {
	t.Helper()
	var out []store.Entry
	p.look(t, func(s *store.Store) {
		h, err := s.History(card)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range h {
			if strings.HasPrefix(e.Reason, store.ReplyReason) || strings.HasPrefix(e.Reason, store.ReplyRefusedReason) {
				out = append(out, e)
			}
		}
	})
	return out
}

// sendBack brings a card to the developer's send-back after the stand-in's
// feedback, with a core of its own on e that is returned running: the card is
// published, its first check prints the feedback, and the developer sends it
// back; its implement run, which writes report, saves a change and ends.
// With published set it waits until the update is published, and otherwise
// until the implement run has started.
func (p *replying) sendBack(t *testing.T, e *fakeEngine, report string, published bool) (int64, *running) {
	t.Helper()
	card := p.published(t)
	e.saves[card] = true
	e.reports[card] = report
	core := p.start(t, e, 3)
	p.waitFor(t, card, reviewNeedsYou, store.ReviewReason)
	p.look(t, func(s *store.Store) {
		if _, err := s.Decide(card, store.SendBack, ""); err != nil {
			t.Fatal(err)
		}
	})
	waitUntil(t, "the implement run starts", func() bool { return slices.Contains(e.snapshot().started, card) })
	p.save(t, card, fmt.Sprintf("refs/heads/kiln/card-%d", card), map[string]string{"NOTES.md": "# Notes\nA line, and why.\n"},
		fmt.Sprintf("%s-%d-4", p.instance, card))
	e.open(card, "exit")
	if published {
		waitUntil(t, "the second publishing", func() bool { return p.calls(t) >= 2 })
		p.waitFor(t, card, atHost, "")
	}
	return card, core
}

// passes waits until the core has checked the card n more times, each check
// at least checkEvery after the last, so that a replier was due as often.
func (p *replying) passes(t *testing.T, n int) {
	t.Helper()
	from := p.checks(t)
	waitUntil(t, fmt.Sprintf("%d more checks", n), func() bool { return p.checks(t) >= from+n })
}

// TestReplyAfterFeedback posts the run's reply once, under the comment the
// update changed, after the update is published, with the trailer, and not
// again on later passes or after a restart; the comment left to the developer
// gets none, and the checks after the replies find no new feedback.
func TestReplyAfterFeedback(t *testing.T) {
	p := newReplying(t)
	t.Setenv("KILN_CARD", "x") // the core's own, which the command is not told
	e := newFakeEngine()
	card, core := p.sendBack(t, e, replyReport, true)
	waitUntil(t, "the reply", func() bool { return p.replies(t) >= 1 })
	p.waitFor(t, card, atHost, store.ReplyReason)
	p.passes(t, 3)
	e.waitTicks(t, 3)
	core.stop(t)
	second := p.start(t, newFakeEngine(), 3)
	p.passes(t, 3)
	second.stop(t)

	if n := p.replies(t); n != 1 {
		t.Fatalf("the reply command ran %d times, want 1", n)
	}
	var pub store.Publication
	p.look(t, func(s *store.Store) { pub, _ = s.Publication(card) })
	data, err := filepath.EvalSymlinks(p.cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	env := p.replyEnv(t, 1)
	want := map[string]string{envCommit: pub.Commit, envReplyTo: "11/1", envReplyFile: filepath.Join(p.cfg.Data, "reply", "card-1.md"),
		"WORKDIR": data, "STDIN": ""}
	for name, value := range want {
		if env[name] != value {
			t.Errorf("the command was told %s=%q, want %q", name, env[name], value)
		}
	}
	for name := range env {
		if strings.HasPrefix(name, "KILN_") && want[name] == "" {
			t.Errorf("the command was told %s", name)
		}
	}
	body := string(readFile(t, filepath.Join(p.dir, "body.1")))
	wantBody := changedReply + "\n\n_Posted by Kiln, the developer's coding agent, after the update in " + pub.Commit[:12] + "; the developer did not type it._\n"
	if len(pub.Commit) != 40 || body != wantBody {
		t.Errorf("the reply is\n%q\nwant\n%q", body, wantBody)
	}
	entries := p.replyEntries(t, card)
	if len(entries) != 1 || entries[0].Reason != store.ReplyReason+"11/1" || entries[0].Cause != store.CauseRule || entries[0].State != atHost {
		t.Errorf("the reply entries are %+v", entries)
	}
	p.look(t, func(s *store.Store) {
		h, _ := s.History(card)
		i := slices.IndexFunc(h, func(e store.Entry) bool { return strings.HasPrefix(e.Reason, store.ReplyReason) })
		if since := cardSince(t, p.data, card); i < 1 || !since.Equal(h[i-1].At) {
			t.Errorf("the card's since is %v, want the entry's before the reply", since)
		}
		if c, _ := s.Card(card); c.State != atHost {
			t.Errorf("the card is in %v", c.State)
		}
	})
	if got := p.feedbackEntries(t, card); len(got) != 1 {
		t.Errorf("entries of feedback: %+v", got)
	}
	if out := core.out.String(); strings.Count(out, "card 1: replied on the Git host to the comment 11/1\n") != 1 || strings.Contains(out, "12/1") {
		t.Errorf("the core said\n%s", out)
	}
}

// TestReplyNotPublished posts nothing while the update is not published: in
// implement, and under "needs you" after its publishing failed; once the
// developer publishes it, the reply is posted.
func TestReplyNotPublished(t *testing.T) {
	p := newReplying(t)
	p.mode(t, 2, "fail")
	e := newFakeEngine()
	card, core := p.sendBack(t, e, replyReport, false)
	p.waitFor(t, card, reviewNeedsYou, store.PublishFailedReason)
	from := time.Now()
	waitUntil(t, "several passes", func() bool { return time.Since(from) > 5*checkEvery })
	e.waitTicks(t, 3)
	if n := p.replies(t); n != 0 {
		t.Fatalf("the reply command ran %d times before the update was published", n)
	}
	p.look(t, func(s *store.Store) { p.publish(t, s, card, false) })
	waitUntil(t, "the reply", func() bool { return p.replies(t) >= 1 })
	core.stop(t)
	if env := p.replyEnv(t, 1); env[envReplyTo] != "11/1" {
		t.Errorf("the command was told %s=%q", envReplyTo, env[envReplyTo])
	}
}

// TestReplyKilled posts the reply again after the core was stopped between
// the command's end and its entry, and writes one entry.
func TestReplyKilled(t *testing.T) {
	p := newReplying(t)
	hit, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	atPoint = func(point string) {
		if point != "reply/before-keep" {
			return
		}
		first := false
		once.Do(func() { first = true })
		if first {
			close(hit)
			<-release
			runtime.Goexit() // the replier ends here, as at a kill
		}
	}
	t.Cleanup(func() { atPoint = nil })
	e := newFakeEngine()
	card, core := p.sendBack(t, e, replyReport, true)
	select {
	case <-hit:
	case <-time.After(waitLimit):
		t.Fatal("the replier did not reach the point")
	}
	core.cancel()
	close(release)
	core.stop(t)
	if got := p.replyEntries(t, card); len(got) != 0 || p.replies(t) != 1 {
		t.Fatalf("after the kill: %d calls, the entries %+v", p.replies(t), got)
	}
	second := p.start(t, newFakeEngine(), 3)
	p.waitFor(t, card, atHost, store.ReplyReason)
	p.passes(t, 2)
	second.stop(t)
	if n := p.replies(t); n != 2 || p.replyEnv(t, 2)[envReplyTo] != "11/1" {
		t.Errorf("the reply command ran %d times, want 2, the second for 11/1", n)
	}
	if got := p.replyEntries(t, card); len(got) != 1 {
		t.Errorf("the reply entries are %+v", got)
	}
}

// TestReplyFails says a failed reply once and posts it on a later pass, with
// nothing written in between; a reply the command refuses for good is
// recorded with its reason and not tried again.
func TestReplyFails(t *testing.T) {
	t.Run("exit 1", func(t *testing.T) {
		p := newReplying(t)
		p.replyMode(t, 1, "fail")
		e := newFakeEngine()
		card, core := p.sendBack(t, e, replyReport, true)
		waitUntil(t, "the first call", func() bool { return p.replies(t) >= 1 })
		if got := p.replyEntries(t, card); len(got) != 0 {
			t.Errorf("a failed reply wrote %+v", got)
		}
		p.waitFor(t, card, atHost, store.ReplyReason)
		p.passes(t, 2)
		core.stop(t)
		const said = "kiln core: card 1: the reply to the comment 11/1 is not posted, and is tried again later: the reply command failed: exit status 1: the Git host said no\n"
		if out := core.out.String(); strings.Count(out, said) != 1 {
			t.Errorf("the core said\n%s", out)
		}
		if n, got := p.replies(t), p.replyEntries(t, card); n != 2 || len(got) != 1 || got[0].Reason != store.ReplyReason+"11/1" {
			t.Errorf("%d calls, the entries %+v", n, got)
		}
	})
	t.Run("exit 3", func(t *testing.T) {
		p := newReplying(t)
		p.replyMode(t, 0, "refuse")
		e := newFakeEngine()
		card, core := p.sendBack(t, e, replyReport, true)
		last := p.waitFor(t, card, atHost, store.ReplyRefusedReason)
		p.passes(t, 3)
		core.stop(t)
		if want := store.ReplyRefusedReason + "11/1: gitleaks found a secret"; last.Reason != want || last.Cause != store.CauseRule {
			t.Errorf("the entry is %+v, want the reason %q", last, want)
		}
		if n := p.replies(t); n != 1 {
			t.Errorf("the reply command ran %d times, want 1", n)
		}
		if out := core.out.String(); strings.Count(out, "refused the reply to the comment 11/1 for good") != 1 || strings.Contains(out, "replied on the Git host") {
			t.Errorf("the core said\n%s", out)
		}
	})
}

// TestReplyUnknownToken posts no reply for a token that is not in the
// feedback, and says so once; a token that only the comments read at the
// send-back have is posted.
func TestReplyUnknownToken(t *testing.T) {
	p := newReplying(t)
	// The read at the send-back finds a later comment.
	p.checkMode(t, 2, "feedback")
	write(t, p.check, map[string]string{"feedback.2": "carol NOTES.md:4:\nReply-To: 13/1\nand a third"})
	report := "# Report\n\n## Per comment\n\n" +
		"### ann, NOTES.md:2\nReply-To: 11/1\nDone: not changed\nReply: The line says why already.\n\n" +
		"### bob, NOTES.md:3\nReply-To: 99/1\nDone: changed\nReply: Renamed.\n\n" +
		"### carol, NOTES.md:4\nReply-To: 13/1\nDone: changed\nReply: Added a third line.\n"
	e := newFakeEngine()
	card, core := p.sendBack(t, e, report, true)
	p.waitFor(t, card, atHost, store.ReplyReason)
	p.passes(t, 3)
	core.stop(t)
	if n := p.replies(t); n != 1 || p.replyEnv(t, 1)[envReplyTo] != "13/1" {
		t.Errorf("the reply command ran %d times, want once for 13/1", n)
	}
	const said = "kiln core: card 1: Kiln posts no reply to the comment 99/1: the report names a comment that is not in the feedback\n"
	if out := core.out.String(); strings.Count(out, said) != 1 {
		t.Errorf("the core said\n%s", out)
	}
}

// TestReplyNoCommand posts nothing for a repo without a reply command: a
// round is due, and no entry is written.
func TestReplyNoCommand(t *testing.T) {
	p := newReplying(t)
	p.command = ""
	e := newFakeEngine()
	card, core := p.sendBack(t, e, replyReport, true)
	p.passes(t, 3)
	e.waitTicks(t, 5)
	core.stop(t)
	if got := p.replyEntries(t, card); len(got) != 0 {
		t.Errorf("the reply entries are %+v", got)
	}
	p.look(t, func(s *store.Store) {
		if _, ok, err := s.ReplyRound(card); err != nil || !ok {
			t.Errorf("no round is due: %v %v", ok, err)
		}
	})
}

// TestPerComment reads the entries of a report's section of replies.
func TestPerComment(t *testing.T) {
	for _, tc := range []struct {
		name, report string
		want         []commentEntry
	}{
		{"the four lines", "# R\n\n## Per comment\n\n### ann, a.go:1\nReply-To: 11/1\nDone: changed\nReply: Fixed it.\n",
			[]commentEntry{{"11/1", "changed", "Fixed it."}}},
		{"a list", "## Per comment\n### ann, a.go:1\n- Reply-To: 11/1\n- Done: changed\n- Reply: Fixed it.\n",
			[]commentEntry{{"11/1", "changed", "Fixed it."}}},
		{"backticks", "## Per comment\n### ann\nReply-To: `t:1/2`\nDone: `changed`\nReply: Kept `x` as it is.\n",
			[]commentEntry{{"t:1/2", "changed", "Kept `x` as it is."}}},
		{"a wrapped reply", "## Per comment\n### ann\nReply-To: 1\nDone: changed\nReply: Fixed\n   it,\tand   more.\n\nA paragraph after.\n",
			[]commentEntry{{"1", "changed", "Fixed it, and more."}}},
		{"another section after", "## Per comment\n### ann\nReply-To: 1\nDone: changed\nReply: Fixed it.\n## Notes\nnot a reply\n",
			[]commentEntry{{"1", "changed", "Fixed it."}}},
		{"not changed and none", "## Per comment\n### ann\nReply-To: none\nDone: not changed\nReply: It holds.\n### bob\nReply-To: 2\nDone: the developer's\nReply: Yours.\n",
			[]commentEntry{{"none", "not changed", "It holds."}, {"2", "the developer's", "Yours."}}},
		{"a control character", "## Per comment\n### ann\nReply-To: 1\nDone: changed\nReply: a\x1b[2Jb\n",
			[]commentEntry{{"1", "changed", "a�[2Jb"}}},
		{"no section", "# Report\n\n### ann\nReply-To: 1\nDone: changed\nReply: Fixed it.\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := perComment(tc.report); !slices.Equal(got, tc.want) {
				t.Errorf("perComment is %q, want %q", got, tc.want)
			}
		})
	}

	// Of the entries, only the first of a token that is changed, in the
	// feedback, not answered and of a reply of 1 to 1,500 bytes is posted.
	entries := []commentEntry{
		{"1", "changed", "One."}, {"1", "changed", "One again."}, {"2", "not changed", "Two."}, {"3", "changed", "Three."},
		{"4", "changed", ""}, {"5", "changed", strings.Repeat("x", maxReply+1)}, {"6", "changed", "Six."}, {"none", "changed", "None."},
		{"7", "changed", strings.Repeat("x", maxReply)},
	}
	tokens := map[string]bool{"1": true, "2": true, "4": true, "5": true, "6": true, "7": true}
	posted, skipped := due(entries, tokens, map[string]bool{"6": true})
	if want := []commentEntry{entries[0], entries[8]}; !slices.Equal(posted, want) {
		t.Errorf("posted %q, want %q", posted, want)
	}
	if len(skipped) != 3 || !strings.Contains(skipped["3"], "not in the feedback") || !strings.Contains(skipped["4"], "empty") || !strings.Contains(skipped["5"], "longer") {
		t.Errorf("skipped %q", skipped)
	}
	if got := tokensOf([]string{store.ReviewReason + "\n\n```text\nReply-To: 11/1\n Reply-To: 12/1\nReply-To: a b\nReply-To: " + strings.Repeat("x", 101) + "\n```\n",
		"Reply-To: 13/1", store.LaterFeedbackReason + "\n\n```text\nReply-To: 14/1\n```\n"}); len(got) != 2 || !got["11/1"] || !got["14/1"] {
		t.Errorf("the tokens are %v, want 11/1 and 14/1", got)
	}
}
