package tick

import (
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/internal/settings"
	"github.com/TheEisbaer/kiln/internal/store"
)

// TestToldCache checks the part on the repo's package cache: its exact text
// in a run of each stage, where it stands, and its absence without a cache.
func TestToldCache(t *testing.T) {
	ctx := t.Context()
	c, main := stagedCore(t)
	base, err := c.repoOf(store.Card{ID: 1, Repo: store.KilnRepo})
	if err != nil {
		t.Fatal(err)
	}
	tip := commitOnBranch(t, c.Repo, main, map[string]string{"NOTES.md": "# Notes\nA line.\n"})
	toldFor := func(repo settings.Repo, stage store.Stage) string {
		t.Helper()
		if _, err := c.store.Move(1, store.State{Stage: stage, WaitsFor: store.Run}, store.CauseDeveloper); err != nil {
			t.Fatal(err)
		}
		card, err := c.store.Card(1)
		if err != nil {
			t.Fatal(err)
		}
		text, held, err := c.told(ctx, repo, store.RunRow{ID: "ab12cd34-1-9", Card: 1, Commit: tip}, card, main, false)
		if err != nil || held != "" {
			t.Fatal(err, held)
		}
		return text
	}

	part := cacheHeading + "\n\n" +
		"The repo's package cache is mounted read-only at `/opt/cache`. Kiln filled it from main before this run started, " +
		"with the repo's own cache command, so a package that only the card's branch adds is not in it. " +
		"The repo's toolchain may point its package managers at it through the environment: `env` and a look under `/opt/cache` show how. " +
		"Install the repo's packages from it without the network, with each package manager's offline mode " +
		"(for example npm's `--offline` with its cache under `/opt/cache`), so that the checks the repo names can run. " +
		"A tool that writes beside its cache while it installs, its logs for example, fails on a read-only one: " +
		"point those writes to a directory under /tmp. " +
		"Install into /tmp, for example into a copy of /work there; whatever an install puts into /work, " +
		"remove it again before you end, since /work holds only the change. " +
		"When an install from the cache fails, say what you ran and the exact error it printed."

	withCache := base
	withCache.Toolchain = &settings.Toolchain{Cache: &settings.Cache{Path: "/opt/cache"}}
	for _, stage := range []store.Stage{store.Spec, store.Implement, store.Review} {
		got := toldFor(withCache, stage)
		if n := strings.Count(got, part); n != 1 || strings.Count(got, cacheHeading) != 1 {
			t.Errorf("the %s run was told the part %d times:\n%s", stage, n, got)
		}
		switch stage {
		case store.Implement:
			if !strings.HasSuffix(got, "\n\n"+part) {
				t.Errorf("the implement run's text does not end with the part:\n%s", got)
			}
		case store.Review:
			if !strings.Contains(got, part+"\n\n## The change\n\n") {
				t.Errorf("the review run's part is not right before the change:\n%s", got)
			}
		}
	}

	noCache := base
	noCache.Toolchain = nil
	noCacheSettings := base
	noCacheSettings.Toolchain = &settings.Toolchain{}
	for name, repo := range map[string]settings.Repo{"no toolchain": noCache, "a toolchain without a cache": noCacheSettings} {
		for _, stage := range []store.Stage{store.Spec, store.Implement, store.Review} {
			if got := toldFor(repo, stage); strings.Contains(got, cacheHeading) {
				t.Errorf("a %s run of a repo with %s was told the part:\n%s", stage, name, got)
			}
		}
	}
}
