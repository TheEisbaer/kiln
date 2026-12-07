package tick

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/internal/seal"
	"github.com/TheEisbaer/kiln/internal/settings"
	"github.com/TheEisbaer/kiln/internal/store"
)

const behindSpec = "# Spec\n\nModel for implement: `claude-haiku-5-5`\n\nPull request title: `fix: a change`\n"

// cardWith writes a card of the repo that waits in the state for its run,
// with a spec run behind it, and puts its branch on the repo's main now, with
// the files saved on it. It returns the card.
func (b *toolchainBench) cardWith(t *testing.T, repo settings.Repo, to store.State, files map[string]string) int64 {
	t.Helper()
	s := b.c.store
	c, err := s.CreateIn(repo.Name, "A card of "+repo.Name+".", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move(c.ID, waiting, store.CauseDeveloper); err != nil {
		t.Fatal(err)
	}
	spec := fmt.Sprintf("%s-%d-1", b.c.instance, c.ID)
	if err := s.AddRun(store.RunRow{ID: spec, Card: c.ID, Commit: "0", Model: "m", Effort: "high"}, MaxRuns); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EndRun(spec, store.Finished, "staged", finished, store.Cost{}, &store.Doc{Kind: store.KindSpec, Text: behindSpec}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Move(c.ID, implementWaits, store.CauseDeveloper); err != nil {
		t.Fatal(err)
	}
	if to != implementWaits {
		impl := fmt.Sprintf("%s-%d-2", b.c.instance, c.ID)
		if err := s.AddRun(store.RunRow{ID: impl, Card: c.ID, Commit: "0", Model: "m", Effort: "high"}, MaxRuns); err != nil {
			t.Fatal(err)
		}
		if _, err := s.EndRun(impl, store.Finished, "staged", to, store.Cost{}, &store.Doc{Kind: store.KindReport, Text: "# Report\n"}); err != nil {
			t.Fatal(err)
		}
	}
	clone := filepath.Join(t.TempDir(), "clone")
	gitIn(t, filepath.Dir(clone), "clone", "--quiet", "--no-checkout", repo.Copy, clone)
	gitIn(t, clone, "checkout", "--quiet", "--detach", "refs/remotes/origin/main")
	write(t, clone, files)
	gitIn(t, clone, "add", "--all")
	gitIn(t, clone, "commit", "--quiet", "--message", "the card's save\n\nKiln-Run: x")
	gitIn(t, clone, "push", "--quiet", "origin", fmt.Sprintf("HEAD:refs/heads/kiln/card-%d", c.ID))
	return c.ID
}

func (b *toolchainBench) rev(t *testing.T, repo settings.Repo, ref string) string {
	t.Helper()
	return gitIn(t, repo.Copy, "rev-parse", ref)
}

// runOf is the implement run of a card, the first the core makes after the
// two the bench wrote, or the second when the card was written for implement.
func (b *toolchainBench) runOf(t *testing.T, card int64, n int) store.RunRow {
	t.Helper()
	r, err := b.c.store.Run(fmt.Sprintf("%s-%d-%d", b.c.instance, card, n))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// lastReason is the reason of the card's newest entry.
func (b *toolchainBench) lastReason(t *testing.T, card int64) string {
	t.Helper()
	entries, err := b.c.store.History(card)
	if err != nil {
		t.Fatal(err)
	}
	return entries[len(entries)-1].Reason
}

// start ticks until the card's run is carried, as far as the bench's images
// and fills need.
func (b *toolchainBench) start(t *testing.T, card int64, image string) {
	t.Helper()
	b.tick(t)
	b.buildDone(t)
	b.tick(t)
	b.waitImage(t, card, image)
}

func (b *toolchainBench) told(t *testing.T, card int64) string {
	t.Helper()
	b.e.mu.Lock()
	defer b.e.mu.Unlock()
	return string(readFile(t, b.e.inputs[card].Instruction))
}

const (
	behindLine   = "before its implement run, because main had moved since the branch left it, at "
	behindSuffix = "; the run started from Kiln's merge of main into the card's branch, made because main had moved since the branch left it"
)

// TestBehindMerged merges main into a card's branch before its implement run
// when main's head is not in it, whichever file main changed, and the run
// starts from the merge: its parents are the old tip and main, it has the
// trailer, the fill and the mount are those of main, the core prints it and
// the run's end entry says it, the card gains no send-back, and main is as
// it was.
func TestBehindMerged(t *testing.T) {
	for _, step := range []struct {
		name  string
		moves map[string]string
	}{
		{"the cache's input", map[string]string{"packages.lock": "two\n"}},
		{"the toolchain's input", map[string]string{"lock.json": "{\"a\":1}\n"}},
		{"another file", map[string]string{"NOTES.md": "changed\n"}},
	} {
		t.Run(step.name, func(t *testing.T) {
			b := newCacheBench(t)
			w := b.cardWith(t, b.work, implementWaits, map[string]string{"card.txt": "the card's\n"})
			branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
			tip := b.rev(t, b.work, branch)
			commitMain(t, b.work.Copy, step.moves)
			main := b.rev(t, b.work, "refs/heads/main")

			b.start(t, w, "kiln-run-work")
			merge := b.rev(t, b.work, branch)
			if got := gitIn(t, b.work.Copy, "log", "-1", "--format=%P", merge); got != tip+" "+main {
				t.Errorf("the merge's parents are %q, want the tip %s and main %s", got, tip, main)
			}
			if got := gitIn(t, b.work.Copy, "log", "-1", "--format=%(trailers:key=Kiln-Merge,valueonly)", merge); got != "behind" {
				t.Errorf("the trailer Kiln-Merge is %q, want behind", got)
			}
			if got := gitIn(t, b.work.Copy, "log", "-1", "--format=%s", merge); got != "Merge main into "+strings.TrimPrefix(branch, "refs/heads/") {
				t.Errorf("the merge's subject is %q", got)
			}
			if r := b.runOf(t, w, 2); r.Commit != merge {
				t.Errorf("the run starts from %s, want the merge %s", r.Commit, merge)
			}
			fills := b.fills()
			want := seal.RunCache{Volume: seal.CacheVolume("work", fills[len(fills)-1].Digest), Path: benchCachePath}
			if got := b.cacheOf(w); got == nil || *got != want {
				t.Errorf("the run mounts %+v, want %+v", got, want)
			}
			if line := fmt.Sprintf("card %d: main merged into kiln/card-%d %s%s\n", w, w, behindLine, main[:12]); !strings.Contains(b.out.String(), line) {
				t.Errorf("the core did not print %q:\n%s", line, b.out)
			}
			if told := b.told(t, w); strings.Contains(told, mainMovedHeading) {
				t.Errorf("the instruction holds %q for a clean merge:\n%s", mainMovedHeading, told)
			}
			b.finish(t, w)
			if got := b.lastReason(t, w); !strings.HasSuffix(got, behindSuffix) {
				t.Errorf("the end entry is %q, want it to end with %q", got, behindSuffix)
			}
			if c, _ := b.c.store.Card(w); c.SendBacks != 0 {
				t.Errorf("the card has %d send-backs, want 0", c.SendBacks)
			}
			if got := b.rev(t, b.work, "refs/heads/main"); got != main {
				t.Errorf("main is at %s, want %s", got, main)
			}
		})
	}
}

// TestBehindNotMoved merges nothing when main's head is in the branch already:
// main has not moved, or it moved and the branch has it. The run starts from
// the tip and nothing is printed.
func TestBehindNotMoved(t *testing.T) {
	b := newCacheBench(t)
	w := b.cardWith(t, b.work, implementWaits, map[string]string{"card.txt": "the card's\n"})
	branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
	tip := b.rev(t, b.work, branch)
	b.start(t, w, "kiln-run-work")
	if got := b.rev(t, b.work, branch); got != tip {
		t.Errorf("the branch is at %s, want the tip %s", got, tip)
	}
	if r := b.runOf(t, w, 2); r.Commit != tip {
		t.Errorf("the run starts from %s, want the tip %s", r.Commit, tip)
	}
	if strings.Contains(b.out.String(), "main merged into") {
		t.Errorf("the core printed a merge:\n%s", b.out)
	}
	b.finish(t, w)
	if got := b.lastReason(t, w); strings.Contains(got, "Kiln's merge") {
		t.Errorf("the end entry is %q", got)
	}
}

// TestBehindNoCache merges in a repo without a cache as in one with, Kiln's
// own repo included.
func TestBehindNoCache(t *testing.T) {
	for _, name := range []string{"a toolchain without a cache", "Kiln's own repo"} {
		t.Run(name, func(t *testing.T) {
			b := newToolchainBench(t)
			repo, image, moved := b.work, "kiln-run-work", "lock.json"
			if strings.Contains(name, "own") {
				repo, image, moved = b.kiln, "kiln-run", "NOTES.md"
			}
			c := b.cardWith(t, repo, implementWaits, map[string]string{"card.txt": "the card's\n"})
			branch := fmt.Sprintf("refs/heads/kiln/card-%d", c)
			tip := b.rev(t, repo, branch)
			commitMain(t, repo.Copy, map[string]string{moved: "{\"moved\":true}\n"})
			main := b.rev(t, repo, "refs/heads/main")
			b.start(t, c, image)
			merge := b.rev(t, repo, branch)
			if got := gitIn(t, repo.Copy, "log", "-1", "--format=%P", merge); got != tip+" "+main {
				t.Errorf("the merge's parents are %q, want the tip %s and main %s", got, tip, main)
			}
			if r := b.runOf(t, c, 2); r.Commit != merge {
				t.Errorf("the run starts from %s, want the merge %s", r.Commit, merge)
			}
		})
	}
}

// TestBehindConflict goes as a collision does: the markers stay on the
// branch, the run is told the files, the card stays and gains no send-back,
// and the branch is not merged again while the markers are there.
func TestBehindConflict(t *testing.T) {
	b := newCacheBench(t)
	w := b.cardWith(t, b.work, implementWaits, map[string]string{"NOTES.md": "# Notes\nthe card's line\n"})
	branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
	tip := b.rev(t, b.work, branch)
	commitMain(t, b.work.Copy, map[string]string{"NOTES.md": "# Notes\nmain's line\n", "packages.lock": "two\n"})
	main := b.rev(t, b.work, "refs/heads/main")

	b.start(t, w, "kiln-run-work")
	merge := b.rev(t, b.work, branch)
	if got := gitIn(t, b.work.Copy, "log", "-1", "--format=%P", merge); got != tip+" "+main {
		t.Errorf("the merge's parents are %q, want the tip %s and main %s", got, tip, main)
	}
	notes := gitIn(t, b.work.Copy, "show", merge+":NOTES.md")
	for _, want := range []string{"<<<<<<< " + branch, "the card's line", "|||||||", "=======", "main's line", ">>>>>>> refs/heads/main"} {
		if !strings.Contains(notes, want) {
			t.Errorf("NOTES.md of the merge lacks %q:\n%s", want, notes)
		}
	}
	if told := b.told(t, w); !strings.HasSuffix(told, "\n"+mainMovedHeading+"\n\n"+mainMoved(w, []string{"NOTES.md"}, nil)) &&
		!strings.Contains(told, mainMovedHeading+"\n\n"+mainMoved(w, []string{"NOTES.md"}, nil)) {
		t.Errorf("the instruction does not tell what changed in main:\n%s", told)
	}
	if !strings.Contains(b.out.String(), "; these files collide: NOTES.md\n") {
		t.Errorf("the core did not print the files:\n%s", b.out)
	}
	b.finish(t, w)
	if got := b.lastReason(t, w); !strings.HasSuffix(got, behindSuffix+"; these files collided: NOTES.md") {
		t.Errorf("the end entry is %q", got)
	}
	if c, _ := b.c.store.Card(w); c.SendBacks != 0 {
		t.Errorf("the card has %d send-backs, want 0", c.SendBacks)
	}

	// The run left the markers; main moves again before one resolves them.
	// The card waits for a run again as the rule does after a failed run.
	if _, err := b.c.store.Move(w, implementWaits, store.CauseDeveloper); err != nil {
		t.Fatal(err)
	}
	commitMain(t, b.work.Copy, map[string]string{"packages.lock": "three\n"})
	b.tick(t)
	if got := b.rev(t, b.work, branch); got != merge {
		t.Errorf("the branch is at %s, want it still at the first merge %s", got, merge)
	}
}

// TestBehindOnlyImplement leaves a card that waits for its review run alone.
func TestBehindOnlyImplement(t *testing.T) {
	b := newCacheBench(t)
	w := b.cardWith(t, b.work, reviewWaits, map[string]string{"card.txt": "the card's\n"})
	branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
	tip := b.rev(t, b.work, branch)
	commitMain(t, b.work.Copy, map[string]string{"packages.lock": "two\n"})
	b.start(t, w, "kiln-run-work")
	if got := b.rev(t, b.work, branch); got != tip {
		t.Errorf("the branch is at %s, want the tip %s", got, tip)
	}
	if r := b.runOf(t, w, 3); r.Commit != tip {
		t.Errorf("the review run starts from %s, want the tip %s", r.Commit, tip)
	}
}

// TestBehindRepeat has a core stop between the commit of the merge and the
// move of the branch. A core that starts again makes the very same merge,
// moves the branch, and makes no second one.
func TestBehindRepeat(t *testing.T) {
	b := newCacheBench(t)
	w := b.cardWith(t, b.work, implementWaits, map[string]string{"card.txt": "the card's\n"})
	branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
	tip := b.rev(t, b.work, branch)
	commitMain(t, b.work.Copy, map[string]string{"packages.lock": "two\n"})
	main := b.rev(t, b.work, "refs/heads/main")

	type killed struct{}
	atPoint = func(p string) {
		if p == "behind-merge/before-move" {
			panic(killed{})
		}
	}
	t.Cleanup(func() { atPoint = nil })
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(killed); !ok {
					panic(r)
				}
			}
		}()
		b.tick(t)
		t.Error("the core was not stopped at the point")
	}()
	atPoint = nil
	if got := b.rev(t, b.work, branch); got != tip {
		t.Fatalf("the branch is at %s after the stop, want the tip %s", got, tip)
	}
	lost := gitIn(t, b.work.Copy, "fsck", "--unreachable", "--no-reflogs", "--no-progress")
	var made string
	for _, line := range strings.Split(lost, "\n") {
		if rest, ok := strings.CutPrefix(line, "unreachable commit "); ok {
			made = rest
		}
	}
	if made == "" {
		t.Fatalf("the stop left no commit:\n%s", lost)
	}

	b.restart(t)
	b.start(t, w, "kiln-run-work")
	if got := b.rev(t, b.work, branch); got != made {
		t.Errorf("the branch is at %s, want the merge the stopped core made, %s", got, made)
	}
	if got := gitIn(t, b.work.Copy, "rev-list", "--merges", "--count", main+".."+branch); got != "1" {
		t.Errorf("the branch has %s merges, want 1", got)
	}
	// A tick after the move, with the run in flight or not, makes no more.
	b.tick(t)
	if got := b.rev(t, b.work, branch); got != made {
		t.Errorf("the branch is at %s after another tick, want %s", got, made)
	}
	if _, err := os.Stat(b.work.Copy); err != nil {
		t.Fatal(err)
	}
}

// TestBehindUnmarked makes no merge when a file collides without conflict
// markers, since the merge would keep one side and nothing would find the
// collision again: a binary file both changed, and a file the branch changed
// and main removed. The branch stays at its tip, the run starts from it, and
// the core prints why with the files.
func TestBehindUnmarked(t *testing.T) {
	for _, step := range []struct {
		name, file string
		mainDoes   func(t *testing.T, work string)
	}{
		{"a binary file", "bin.dat", func(t *testing.T, work string) {
			write(t, work, map[string]string{"bin.dat": "main's\x00\x01\x02\n"})
		}},
		{"a file main removed", "gone.txt", func(t *testing.T, work string) {
			gitIn(t, work, "rm", "--quiet", "gone.txt")
		}},
	} {
		t.Run(step.name, func(t *testing.T) {
			b := newCacheBench(t)
			commitMain(t, b.work.Copy, map[string]string{"bin.dat": "base\x00\x01\x02\n", "gone.txt": "base\n"})
			w := b.cardWith(t, b.work, implementWaits, map[string]string{"bin.dat": "the card's\x00\x01\x02\n", "gone.txt": "the card's\n"})
			branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
			tip := b.rev(t, b.work, branch)
			work := filepath.Join(filepath.Dir(b.work.Copy), "work")
			gitIn(t, work, "pull", "--quiet", "--ff-only", b.work.Copy, "main")
			step.mainDoes(t, work)
			commitMain(t, b.work.Copy, map[string]string{"packages.lock": "two\n"})
			main := b.rev(t, b.work, "refs/heads/main")

			b.start(t, w, "kiln-run-work")
			if got := b.rev(t, b.work, branch); got != tip {
				t.Errorf("the branch is at %s, want the tip %s", got, tip)
			}
			if r := b.runOf(t, w, 2); r.Commit != tip {
				t.Errorf("the run starts from %s, want the tip %s", r.Commit, tip)
			}
			line := fmt.Sprintf("card %d: main is not merged into kiln/card-%d before its implement run, though main had moved since the branch left it, at %s, "+
				"because these files collide without conflict markers: ", w, w, main[:12])
			if out := b.out.String(); !strings.Contains(out, line) || !strings.Contains(out, step.file) {
				t.Errorf("the core did not print %q with %s:\n%s", line, step.file, out)
			}
			if strings.Contains(b.out.String(), "main merged into") {
				t.Errorf("the core printed a merge:\n%s", b.out)
			}
			b.finish(t, w)
			if got := b.lastReason(t, w); strings.Contains(got, "Kiln's merge") {
				t.Errorf("the end entry is %q", got)
			}
		})
	}
}

// TestBehindPrintable prints the name of a file that collides, and writes it
// into the end entry, with no control character in it.
func TestBehindPrintable(t *testing.T) {
	b := newCacheBench(t)
	name := "a\x1b[2Jb.txt"
	commitMain(t, b.work.Copy, map[string]string{name: "base\n"})
	w := b.cardWith(t, b.work, implementWaits, map[string]string{name: "the card's\n"})
	commitMain(t, b.work.Copy, map[string]string{name: "main's\n"})

	b.start(t, w, "kiln-run-work")
	shown := "a\uFFFD[2Jb.txt"
	if out := b.out.String(); strings.Contains(out, "\x1b") || !strings.Contains(out, "; these files collide: "+shown+"\n") {
		t.Errorf("the core printed %q", out)
	}
	b.finish(t, w)
	if got := b.lastReason(t, w); strings.Contains(got, "\x1b") || !strings.HasSuffix(got, "; these files collided: "+shown) {
		t.Errorf("the end entry is %q", got)
	}
}

// TestBehindUnrelated merges nothing into a card's branch that shares no
// history with main, as after main was rewritten upstream: git refuses to
// merge unrelated histories, so the run starts from the tip, as it did before
// the merge step, with nothing printed and no error.
func TestBehindUnrelated(t *testing.T) {
	b := newCacheBench(t)
	w := b.cardWith(t, b.work, implementWaits, map[string]string{"card.txt": "the card's\n"})
	branch := fmt.Sprintf("refs/heads/kiln/card-%d", w)
	clone := filepath.Join(t.TempDir(), "orphan")
	gitIn(t, filepath.Dir(clone), "clone", "--quiet", "--no-checkout", b.work.Copy, clone)
	gitIn(t, clone, "checkout", "--quiet", "--detach", "refs/remotes/origin/main")
	gitIn(t, clone, "checkout", "--quiet", "--orphan", "orphan")
	write(t, clone, map[string]string{"card.txt": "the card's, without main's history\n"})
	gitIn(t, clone, "add", "--all")
	gitIn(t, clone, "commit", "--quiet", "--message", "the card's save\n\nKiln-Run: x")
	gitIn(t, clone, "push", "--quiet", "--force", "origin", "HEAD:"+branch)
	tip := b.rev(t, b.work, branch)
	if out, err := gitCommand(t.Context(), b.work.Copy, "merge-base", "HEAD", tip).CombinedOutput(); err == nil {
		t.Fatalf("the branch shares history with main: %s", out)
	}

	b.start(t, w, "kiln-run-work")
	if got := b.rev(t, b.work, branch); got != tip {
		t.Errorf("the branch is at %s, want the tip %s", got, tip)
	}
	if r := b.runOf(t, w, 2); r.Commit != tip {
		t.Errorf("the run starts from %s, want the tip %s", r.Commit, tip)
	}
	if strings.Contains(b.out.String(), "main merged into") || strings.Contains(b.out.String(), "main is not merged into") {
		t.Errorf("the core printed a merge:\n%s", b.out)
	}
	if errOut := b.errOut.String(); errOut != "" {
		t.Errorf("the core printed errors:\n%s", errOut)
	}
}
