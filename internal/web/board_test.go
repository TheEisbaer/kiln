package web

import (
	"regexp"
	"strings"
	"testing"
)

// TestBoardPage holds the board's words on the page: the tile is a button
// with its state line's words, the open card's ring and an empty column's
// "No cards".
func TestBoardPage(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`function stateOf(c)`,
		`"Running"`, `"Waits for a run"`, `"Waits for your approval"`, `"Publish needs your yes"`,
		`"Predecessor dropped"`, `"Not started"`, `"Reviewers commented"`, `"Needs you"`,
		`"Queued after "`, `" more"`, `"Queued, at the limit"`, `"Waits for the Git host"`,
		`"Dropped"`, `"Merged"`, `"Done"`,
		`el("button", "tile"`, `"aria-current"`, `.tile[aria-current="true"]`, `"No cards"`,
		`"Work item #"`, `-webkit-line-clamp: 3`, `function markOpen()`,
		`function doneOrder(a, b)`, `flex: 1 1 0; min-width: 280px; max-width: 400px`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

// TestRunningBar holds the running card's bar on the page's text: it slides
// without reduced motion and stands still with it, and the run's pulse is a
// still dot.
func TestRunningBar(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()

	// rules of a selector, outside and inside the reduced-motion block
	const media = "@media (prefers-reduced-motion: reduce) {"
	var inMedia, outside []string
	rest := page
	for {
		i := strings.Index(rest, media)
		if i < 0 {
			outside = append(outside, rest)
			break
		}
		outside = append(outside, rest[:i])
		rest = rest[i+len(media):]
		j := strings.Index(rest, "}\n")
		if j < 0 {
			j = len(rest)
		}
		// the block ends with its own "} }": take up to the second closing brace
		k := strings.Index(rest, "}")
		if k >= 0 {
			if k2 := strings.Index(rest[k+1:], "}"); k2 >= 0 && !strings.Contains(rest[k+1:k+1+k2], "{") {
				j = k + 1 + k2
			}
		}
		inMedia = append(inMedia, rest[:j])
		rest = rest[j:]
	}
	body := func(parts []string, sel string) (string, bool) {
		for _, p := range parts {
			for _, line := range strings.Split(p, "\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, sel+" {") || strings.HasPrefix(line, "@media") && strings.Contains(line, sel+" {") {
					i := strings.Index(line, sel+" {") + len(sel) + 2
					if e := strings.Index(line[i:], "}"); e >= 0 {
						return line[i : i+e], true
					}
				}
			}
		}
		return "", false
	}
	has := func(what, decls, want string) {
		t.Helper()
		if !strings.Contains(";"+strings.Join(strings.Fields(decls), " "), "; "+want+";") &&
			!strings.Contains(" "+strings.Join(strings.Fields(decls), " ")+";", " "+want+";") {
			t.Errorf("%s lacks %q", what, want)
		}
	}

	track, ok := body(outside, ".tile .prog")
	if !ok {
		t.Fatal("no rule for .tile .prog")
	}
	has(".tile .prog", track, "overflow: hidden")

	bar, ok := body(outside, ".tile .prog::before")
	if !ok {
		t.Fatal("no rule for .tile .prog::before")
	}
	for _, want := range []string{"width: 30%", "background: var(--bar)", "animation: prog-slide 1.6s ease-in-out infinite"} {
		has(".tile .prog::before", bar, want)
	}
	if strings.Contains(bar, "opacity") {
		t.Errorf(".tile .prog::before has an opacity outside reduced motion: %s", bar)
	}

	m := regexp.MustCompile(`@keyframes prog-slide \{\s*from \{\s*transform: translateX\(-100%\);\s*\}\s*to \{\s*transform: translateX\(340%\);\s*\}\s*\}`)
	if !m.MatchString(page) {
		t.Error("no @keyframes prog-slide with from translateX(-100%) and to translateX(340%), transform alone")
	}

	still, ok := body(inMedia, ".tile .prog::before")
	if !ok {
		t.Fatal("no rule for .tile .prog::before under prefers-reduced-motion: reduce")
	}
	for _, want := range []string{"animation: none", "width: 100%", "opacity: .45"} {
		has(".tile .prog::before under reduced motion", still, want)
	}

	if strings.Contains(page, "@keyframes ripple") {
		t.Error("the page still has @keyframes ripple")
	}
	for _, line := range strings.Split(page, "\n") {
		if strings.Contains(line, ".pulse") && strings.Contains(line, "animation") {
			t.Errorf(".pulse has an animation: %s", strings.TrimSpace(line))
		}
	}
}
