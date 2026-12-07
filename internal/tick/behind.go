package tick

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/TheEisbaer/kiln/internal/run"
	"github.com/TheEisbaer/kiln/internal/settings"
	"github.com/TheEisbaer/kiln/internal/store"
)

// behindTrailer is the trailer of a merge that Kiln made because a card's
// branch was behind main before an implement run, and its value.
const (
	behindTrailer = "Kiln-Merge"
	behindValue   = "behind"
)

// mergeBehind is the step before an implement run starts from a card's
// branch: when main's head is not in the branch, and the branch's tip holds
// none of Kiln's conflict markers for the card, main is merged into the branch
// as the publisher merges it for a collision (mergeMain), and the run starts
// from the merge. A merge in which a file collides without conflict markers
// is not made, and the run starts from the tip. The Git host builds a pull request merged with the present
// main, so a branch that is merely behind can fail there with its own checks
// passing (docs/settled.md, ADR 0012). It returns the commit the run starts
// from: the one it was given, or the merge. A card without a branch, whose run
// starts from main's head, is not merged. Nothing is changed but the card's
// branch, and a failure leaves it where it was, to be decided again on the
// next tick.
func (c *core) mergeBehind(ctx context.Context, repo settings.Repo, card store.Card, commit string) (string, error) {
	tip, err := branchTip(ctx, repo.Copy, branchOf(card.ID))
	if err != nil || tip == "" || tip != commit {
		return commit, err
	}
	main, err := head(ctx, repo.Copy)
	if err != nil {
		return "", err
	}
	in, err := isAncestor(ctx, repo.Copy, main, tip)
	if err != nil || in {
		return commit, err
	}
	// A branch that shares no history with main, as after main was rewritten
	// upstream, is not merged: git refuses to merge unrelated histories, and
	// the run starts from the tip, as it did before this step. That is
	// merge-base's exit status 1 alone; any other failure is an error.
	if _, err := gitLine(ctx, repo.Copy, "merge-base", "HEAD", tip); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 && ctx.Err() == nil {
			return commit, nil
		}
		return "", err
	}
	// Markers from an earlier merge that no run has resolved: a second merge
	// on top of them would only bury them.
	if files, err := markedFiles(ctx, repo.Copy, tip, card.ID); err != nil || len(files) > 0 {
		return commit, err
	}
	// A file that collides without conflict markers, a binary file both
	// changed or a file one side changed and the other removed, would keep
	// one side in the merge, and with main in the branch nothing would find
	// the collision again. Such a merge is not made: the branch stays behind,
	// and the publisher's merge of it against main finds the files, as
	// before.
	var unmarked []string
	merge, files, err := c.mergeMain(ctx, repo, card.ID, tip, main, behindMessage(card.ID), "behind-merge/before-move",
		func(tree string, files []string) (bool, error) {
			marked, err := markedFiles(ctx, repo.Copy, tree, card.ID)
			if err != nil {
				return false, err
			}
			for _, f := range files {
				if !slices.Contains(marked, f) {
					unmarked = append(unmarked, f)
				}
			}
			return len(unmarked) == 0, nil
		})
	if err != nil {
		return "", err
	}
	if merge == "" {
		fmt.Fprintln(c.out, run.Printable(fmt.Sprintf("card %d: main is not merged into %s before its implement run, though main had moved since the branch left it, at %s, "+
			"because these files collide without conflict markers: %s; the run starts from the branch as it is",
			card.ID, branchOf(card.ID), tagOf(main), fileNames(unmarked))))
		return commit, nil
	}
	line := fmt.Sprintf("card %d: main merged into %s before its implement run, because main had moved since the branch left it, at %s",
		card.ID, branchOf(card.ID), tagOf(main))
	if len(files) > 0 {
		line += "; these files collide: " + fileNames(files)
	}
	fmt.Fprintln(c.out, run.Printable(line))
	return merge, nil
}

// behindSuffix is what an implement run's end entry says of its commit when
// that is Kiln's merge made by mergeBehind, read from the commit's trailer and
// its files, so that a run that outlives a restarted core is still marked
// (ADR 0035), or "" for any other commit. It is a suffix, since the store
// recognises the reasons of the rule by their beginnings.
func (c *core) behindSuffix(ctx context.Context, card store.Card, commit string) (string, error) {
	repo, err := c.repoOf(card)
	if err != nil {
		return "", err
	}
	trailer, err := gitLine(ctx, repo.Copy, "log", "-1", "--format=%(trailers:key="+behindTrailer+",valueonly)", "--end-of-options", commit)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(trailer) != behindValue {
		return "", nil
	}
	suffix := "; the run started from Kiln's merge of main into the card's branch, made because main had moved since the branch left it"
	files, err := markedFiles(ctx, repo.Copy, commit, card.ID)
	if err != nil {
		return "", err
	}
	if len(files) > 0 {
		suffix += "; these files collided: " + fileNames(files)
	}
	return run.Printable(suffix), nil
}
