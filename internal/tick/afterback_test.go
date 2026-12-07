package tick

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/instructions"
	"github.com/TheEisbaer/kiln/internal/store"
)

// commitOnMain commits files on top of the head of the bare repo's main, as a
// merge on the Git host would, and returns the new head.
func commitOnMain(t *testing.T, repo string, files map[string]string) string {
	t.Helper()
	work := t.TempDir() + "/work"
	gitIn(t, t.TempDir(), "clone", "--quiet", repo, work)
	write(t, work, files)
	gitIn(t, work, "add", "--all")
	gitIn(t, work, "commit", "--quiet", "--message", "other work")
	gitIn(t, work, "push", "--quiet", "origin", "HEAD:refs/heads/main")
	return gitIn(t, work, "rev-parse", "HEAD")
}

// sentBackCard stages card 1 up to a review that went back at the commit
// judged, and the developer's send-back with a note. The card is at
// implement, waiting for a run, and the instruction of that run is returned.
func sentBackCard(t *testing.T, c *core, judged, from string) string {
	t.Helper()
	ctx := t.Context()
	if _, err := c.store.Decide(1, store.Approve, ""); err != nil {
		t.Fatal(err)
	}
	endRunAt(t, c, "c0ffee", store.Implement, reviewWaits, &store.Doc{Kind: store.KindReport, Text: "# Report one\n"})
	endRunAt(t, c, judged, store.Review, reviewNeedsYou, &store.Doc{Kind: store.KindReview, Text: "Verdict: goes back\n\nThe line lacks its why.\n"})
	if _, err := c.store.Decide(1, store.SendBack, "Say why."); err != nil {
		t.Fatal(err)
	}
	cd, err := c.store.Card(1)
	if err != nil {
		t.Fatal(err)
	}
	in, _, err := c.inputs(ctx, store.RunRow{ID: "ab12cd34-1-9", Card: 1, Commit: from, Model: "m", Effort: "high"}, cd, false)
	if err != nil {
		t.Fatal(err)
	}
	return string(readFile(t, in.Instruction))
}

// reviewTold builds the instruction of the review run for the commit, after
// the implement run that started from `from` ended with a report.
func reviewTold(t *testing.T, c *core, from, commit string) string {
	t.Helper()
	endRunAt(t, c, from, store.Implement, reviewWaits, &store.Doc{Kind: store.KindReport, Text: "# Report two\n"})
	cd, err := c.store.Card(1)
	if err != nil {
		t.Fatal(err)
	}
	n, _ := c.store.RunCount(1)
	in, held, err := c.inputs(t.Context(), store.RunRow{ID: "ab12cd34-1-" + string(rune('0'+n+1)), Card: 1, Commit: commit, Model: "m", Effort: "high"}, cd, false)
	if err != nil || held != "" {
		t.Fatal(err, held)
	}
	return string(readFile(t, in.Instruction))
}

// updateAndChange are the two fenced diffs a review after a send-back ends
// with, as told.
func updateAndChange(update, change string) string {
	return fenced(update+"\n", "diff") + "\n## The change\n\n" + fenced(change+"\n", "diff")
}

func TestReviewAfterSendBack(t *testing.T) {
	t.Run("after a send-back", func(t *testing.T) {
		c, main := stagedCore(t)
		save1 := commitOnBranch(t, c.Repo, main, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
		implement := sentBackCard(t, c, save1, save1)
		save2 := commitOnBranch(t, c.Repo, save1, map[string]string{"NOTES.md": "# Notes\nA line, and why.\n"})
		got := reviewTold(t, c, save1, save2)
		want := []string{"## The card", "## The approved spec", correctionsHeading, reportHeading, forHeading, "## The last review", updateHeading, "## The change"}
		if h := toldParts(t, got, instructions.Review); !slices.Equal(h, want) {
			t.Errorf("the headings are %q, want %q", h, want)
		}
		if !strings.Contains(got, updateAndChange(gitIn(t, c.Repo, "diff", save1, save2), gitIn(t, c.Repo, "diff", main, save2))) {
			t.Errorf("the update and the change are not as they should be:\n%s", got)
		}
		// What the update was for is what the implement run was told, byte for byte.
		last := implement[strings.Index(implement, "## The last review"):]
		if !strings.Contains(got, forHeading+"\n\n"+forIntro+"\n\n"+last+"\n## The update") {
			t.Errorf("the last review is not told as the implement run had it:\n%s\nin\n%s", last, got)
		}
	})

	t.Run("after a send-back with nothing told besides the notes", func(t *testing.T) {
		c, main := stagedCore(t)
		save1 := commitOnBranch(t, c.Repo, main, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
		// The newest review has no verdict, so the implement run is told no
		// review, and nothing but the developer's note sends the card back.
		if _, err := c.store.Decide(1, store.Approve, ""); err != nil {
			t.Fatal(err)
		}
		endRunAt(t, c, "c0ffee", store.Implement, reviewWaits, &store.Doc{Kind: store.KindReport, Text: "# Report\n"})
		endRunAt(t, c, save1, store.Review, reviewNeedsYou, &store.Doc{Kind: store.KindReview, Text: "Verdict: goes back\n"})
		if _, err := c.store.Decide(1, store.Again, ""); err != nil {
			t.Fatal(err)
		}
		endRunAt(t, c, save1, store.Review, reviewNeedsYou, &store.Doc{Kind: store.KindReview, Text: "The run stopped early.\n"})
		if _, err := c.store.Decide(1, store.SendBack, "Say why."); err != nil {
			t.Fatal(err)
		}
		save2 := commitOnBranch(t, c.Repo, save1, map[string]string{"NOTES.md": "# Notes\nA line, and why.\n"})
		got := reviewTold(t, c, save1, save2)
		if !strings.Contains(got, forHeading+"\n\n"+forIntroNone+"\n\n"+updateHeading+"\n\n") {
			t.Errorf("the review run is not told that nothing was told besides the notes:\n%s", got)
		}
	})

	t.Run("a first review is not told the update", func(t *testing.T) {
		c, main := stagedCore(t)
		if _, err := c.store.Decide(1, store.Approve, ""); err != nil {
			t.Fatal(err)
		}
		endRun(t, c, store.Implement, reviewWaits, &store.Doc{Kind: store.KindReport, Text: "# Report\n"})
		tip := commitOnBranch(t, c.Repo, main, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
		cd, _ := c.store.Card(1)
		in, _, err := c.inputs(t.Context(), store.RunRow{ID: "ab12cd34-1-3", Card: 1, Commit: tip, Model: "m", Effort: "high"}, cd, false)
		if err != nil {
			t.Fatal(err)
		}
		h := toldParts(t, string(readFile(t, in.Instruction)), instructions.Review)
		if slices.Contains(h, updateHeading) || slices.Contains(h, forHeading) {
			t.Errorf("a first review is told %q", h)
		}
	})

	t.Run("again after a review", func(t *testing.T) {
		c, main := stagedCore(t)
		save1 := commitOnBranch(t, c.Repo, main, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
		if _, err := c.store.Decide(1, store.Approve, ""); err != nil {
			t.Fatal(err)
		}
		endRun(t, c, store.Implement, reviewWaits, &store.Doc{Kind: store.KindReport, Text: "# Report\n"})
		endRunAt(t, c, save1, store.Review, reviewNeedsYou, &store.Doc{Kind: store.KindReview, Text: "Verdict: goes back\n"})
		if _, err := c.store.Decide(1, store.Again, ""); err != nil {
			t.Fatal(err)
		}
		cd, _ := c.store.Card(1)
		if cd.Stage != store.Review {
			t.Fatalf("the card is at %s", cd.Stage)
		}
		in, _, err := c.inputs(t.Context(), store.RunRow{ID: "ab12cd34-1-5", Card: 1, Commit: save1, Model: "m", Effort: "high"}, cd, false)
		if err != nil {
			t.Fatal(err)
		}
		h := toldParts(t, string(readFile(t, in.Instruction)), instructions.Review)
		if slices.Contains(h, updateHeading) || slices.Contains(h, forHeading) {
			t.Errorf("a review run again is told %q", h)
		}
	})

	t.Run("main merged in before the round", func(t *testing.T) {
		c, _ := stagedCore(t)
		other := strings.Repeat("a line of other work\n", 30)
		base := commitOnMain(t, c.Repo, map[string]string{"OTHER.md": other})
		save1 := commitOnBranch(t, c.Repo, base, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
		sentBackCard(t, c, save1, save1)
		main2 := commitOnMain(t, c.Repo, map[string]string{"MAIN.md": "from main\n", "OTHER.md": "main's first line\n" + strings.TrimPrefix(other, "a line of other work\n")})
		cd, _ := c.store.Card(1)
		repo, err := c.repoOf(cd)
		if err != nil {
			t.Fatal(err)
		}
		merge, err := c.mergeBehind(t.Context(), repo, cd, save1)
		if err != nil || merge == save1 {
			t.Fatalf("main is not merged: %q, %v", merge, err)
		}
		save2 := commitOnBranch(t, c.Repo, merge, map[string]string{"NOTES.md": "# Notes\nA line, and why.\n"})
		got := reviewTold(t, c, merge, save2)
		update := gitIn(t, c.Repo, "diff", save1, save2)
		if !strings.Contains(update, "MAIN.md") {
			t.Fatalf("the plain diff holds no change of main:\n%s", update)
		}
		if !strings.Contains(got, updateAndChange(gitIn(t, c.Repo, "diff", save1, save2, "--", "NOTES.md"), gitIn(t, c.Repo, "diff", main2, save2))) {
			t.Errorf("the update is not the fix alone:\n%s", got)
		}
	})

	t.Run("after a collision", func(t *testing.T) {
		c, _ := stagedCore(t)
		other := "one\ntwo\n"
		base := commitOnMain(t, c.Repo, map[string]string{"OTHER.md": other})
		save1 := commitOnBranch(t, c.Repo, base, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
		sentBackCard(t, c, save1, save1)
		main2 := commitOnMain(t, c.Repo, map[string]string{"NOTES.md": "# Notes\nMain's line.\n", "OTHER.md": "main\n" + other})
		cd, _ := c.store.Card(1)
		repo, err := c.repoOf(cd)
		if err != nil {
			t.Fatal(err)
		}
		merge, files, err := c.mergeMain(t.Context(), repo, 1, save1, main2, mergeMessage(1), "", nil)
		if err != nil || merge == "" || !slices.Equal(files, []string{"NOTES.md"}) {
			t.Fatalf("the merge is %q, %q, %v", merge, files, err)
		}
		save2 := commitOnBranch(t, c.Repo, merge, map[string]string{"NOTES.md": "# Notes\nA line, and main's line.\n"})
		got := reviewTold(t, c, merge, save2)
		want := []string{"## The card", "## The approved spec", correctionsHeading, reportHeading, forHeading, "## The last review", mainMovedHeading, updateHeading, "## The change"}
		if h := toldParts(t, got, instructions.Review); !slices.Equal(h, want) {
			t.Errorf("the headings are %q, want %q", h, want)
		}
		tail := got[strings.LastIndex(got, "\n"+updateHeading+"\n\n"):]
		for _, in := range []string{"-<<<<<<< " + save1, "->>>>>>> " + main2, "+A line, and main's line."} {
			if !strings.Contains(tail, in) {
				t.Errorf("the update lacks %q:\n%s", in, tail)
			}
		}
		if i := strings.Index(tail, "\n## The change\n\n"); i < 0 || strings.Contains(tail[:i], "OTHER.md") {
			t.Errorf("the update holds the second file:\n%s", tail)
		}
	})

	t.Run("the judged commit is gone", func(t *testing.T) {
		c, main := stagedCore(t)
		var out bytes.Buffer
		c.out = &out
		sentBackCard(t, c, "c0ffee", main)
		save2 := commitOnBranch(t, c.Repo, main, map[string]string{"NOTES.md": "# Notes\nA line, and why.\n"})
		got := reviewTold(t, c, main, save2)
		want := []string{"## The card", "## The approved spec", correctionsHeading, reportHeading, "## The change"}
		if h := toldParts(t, got, instructions.Review); !slices.Equal(h, want) {
			t.Errorf("the headings are %q, want %q", h, want)
		}
		if !strings.Contains(out.String(), "card 1: the review run is told the whole change only, not the update: ") {
			t.Errorf("the core said\n%s", out.String())
		}
	})
}
