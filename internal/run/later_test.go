package run

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/TheEisbaer/kiln/instructions"
)

// head is a spec's head and sections, before a section of later cards.
const head = "# Spec: a big card\n\nModel for implement: claude-opus-5-5\n\n## 1. What will be built\n\n1. A thing.\n\n## 5. Questions for the developer\n\n1. Split? Yes.\n\n"

// TestLaterCards reads well-formed sections, and gives no card and the
// problem for each rule a section breaks.
func TestLaterCards(t *testing.T) {
	two := head + "## Later cards\n\n### Later card 1: feat(a): the first\n\nOutcome: one.\n\nLeft out: none.\n\n### Later card 2: feat(b): the second\n\nOutcome: two.\n"
	got, problem := LaterCards(two)
	want := []LaterCard{
		{"feat(a): the first", "feat(a): the first\n\nOutcome: one.\n\nLeft out: none."},
		{"feat(b): the second", "feat(b): the second\n\nOutcome: two."},
	}
	if problem != "" || !reflect.DeepEqual(got, want) {
		t.Errorf("two entries: %q, %q", got, problem)
	}

	for _, tc := range []struct {
		name, spec string
		want       []LaterCard
	}{
		{"no section", head, nil},
		{"the heading only quoted in a closed fence", head + "```\n## Later cards\n```\n", nil},
		{"a fence in an entry holding an entry's line", head + "## Later cards\n### Later card 1: t\n\n````md\n### Later card 9: no\n## Later cards\n````\nafter\n",
			[]LaterCard{{"t", "t\n\n````md\n### Later card 9: no\n## Later cards\n````\nafter"}}},
		{"CRLF line ends", strings.ReplaceAll(head+"## Later cards \n### Later card 1: t\n\nbody\n", "\n", "\r\n"),
			[]LaterCard{{"t", "t\n\nbody"}}},
		{"the heading quoted in a fence before the real one", head + "~~~\n## Later cards\n### Later card 1: quoted\n~~~\n\n## Later cards\n### Later card 1: real\nbody\n",
			[]LaterCard{{"real", "real\n\nbody"}}},
		{"a line of inline code in an entry keeps the next entry", head + "## Later cards\n### Later card 1: t\n```` ``` ```` opens a fenced block.\n### Later card 2: u\nbody\n",
			[]LaterCard{{"t", "t\n\n```` ``` ```` opens a fenced block."}, {"u", "u\n\nbody"}}},
		{"a line of inline code before the section", head + "```go``` is inline code here.\n```\ncode\n```\n\n## Later cards\n### Later card 1: t\n```\nx\n```\n### Later card 2: u\nbody\n",
			[]LaterCard{{"t", "t\n\n```\nx\n```"}, {"u", "u\n\nbody"}}},
		{"one line of inline code before the section", head + "```go``` is inline code here.\n\n## Later cards\n### Later card 1: t\nbody\n",
			[]LaterCard{{"t", "t\n\nbody"}}},
		{"a tilde fence whose info holds a backtick", head + "## Later cards\n### Later card 1: t\n~~~ `x`\n### Later card 9: no\n~~~\n",
			[]LaterCard{{"t", "t\n\n~~~ `x`\n### Later card 9: no\n~~~"}}},
		{"a ### heading in an entry", head + "## Later cards\n### Later card 1: t\n### What changes\nx\n",
			[]LaterCard{{"t", "t\n\n### What changes\nx"}}},
		{"eight entries", head + "## Later cards\n" + entries(8), nil},
	} {
		got, problem := LaterCards(tc.spec)
		if tc.name == "eight entries" {
			if problem != "" || len(got) != 8 {
				t.Errorf("%s: %d cards, %q", tc.name, len(got), problem)
			}
			continue
		}
		if problem != "" || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %q, %q; want %q", tc.name, got, problem, tc.want)
		}
	}

	long := strings.Repeat("x", MaxLaterCard)
	for _, tc := range []struct{ name, section, want string }{
		{"the heading twice", "## Later cards\n### Later card 1: t\nx\n## Later cards\n", `the heading "## Later cards" appears twice`},
		{"a ## heading after it", "## Later cards\n### Later card 1: t\nx\n## 6. More\n", `a "## " heading follows the section: "## 6. More"`},
		{"a # heading in an entry", "## Later cards\n### Later card 1: t\nx\n# Title\n", `entry 1 has a "# " heading`},
		{"text before the first entry", "## Later cards\nThe split:\n### Later card 1: t\nx\n", "the section has text before its first entry"},
		{"no entry", "## Later cards\n\n", "the section has no entry"},
		{"misnumbered", "## Later cards\n### Later card 1: a\nx\n### Later card 3: b\ny\n", "entry 2 is numbered 3"},
		{"numbered 01", "## Later cards\n### Later card 01: a\nx\n", "entry 1 is numbered 01"},
		{"nine entries", "## Later cards\n" + entries(9), "entry 9 is past the most of 8 later cards"},
		{"an empty title", "## Later cards\n### Later card 1:   \nx\n", "entry 1 has an empty title"},
		{"an empty text", "## Later cards\n### Later card 1: a\nx\n### Later card 2: b\n\n  \n", "entry 2 has an empty text"},
		{"over 16 KiB", "## Later cards\n### Later card 1: a\n" + long + "\n", fmt.Sprintf("entry 1 is %d bytes, more than %d", len("a\n\n")+MaxLaterCard, MaxLaterCard)},
		{"not UTF-8", "## Later cards\n### Later card 1: a\nx\xff\n", "entry 1 is not valid UTF-8"},
		{"a control character", "## Later cards\n### Later card 1: a\nx\x1b[2J\n", "entry 1 has the control character U+001B"},
		{"a CR inside a line", "## Later cards\n### Later card 1: a\nx\ry\n", "entry 1 has the control character U+000D"},
		{"a bidirectional control in the text", "## Later cards\n### Later card 1: a\nx‮y\n", "entry 1 has the bidirectional control character U+202E"},
		{"a bidirectional control in the title", "## Later cards\n### Later card 1: a⁦b\nx\n", "entry 1 has the bidirectional control character U+2066"},
		{"a title over 256 bytes", "## Later cards\n### Later card 1: " + strings.Repeat("t", 257) + "\nx\n", "entry 1 has a title of 257 bytes, more than 256"},
		{"inside a fence never closed", "```\n## Later cards\n### Later card 1: a\nx\n", "the section is inside a code fence that is never closed"},
	} {
		got, problem := LaterCards(head + tc.section)
		if got != nil || problem != tc.want {
			t.Errorf("%s: %q, %q; want no card and %q", tc.name, got, problem, tc.want)
		}
	}
}

// entries is a section's n well-formed entries.
func entries(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "### Later card %d: card %d\n\ntext %d\n\n", i, i, i)
	}
	return b.String()
}

// TestLaterCardsAreTheInstructions keeps instructions/spec.md telling a spec
// run the heading, the entries' lines and the bounds the parser reads.
func TestLaterCardsAreTheInstructions(t *testing.T) {
	for _, want := range []string{
		"`" + LaterHeading + "`",
		"`" + LaterEntry + "<n>: ",
		fmt.Sprintf("at most %d entries", MaxLaterCards),
		fmt.Sprintf("at most %d KiB", MaxLaterCard>>10),
	} {
		if !strings.Contains(instructions.Spec, want) {
			t.Errorf("instructions/spec.md does not say %q", want)
		}
	}
}
