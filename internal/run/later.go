package run

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The rules of a big card's section of later cards, which instructions/spec.md
// tells a spec run and a test keeps equal to it (ADR 0010).
const (
	// LaterHeading is the line that starts the section.
	LaterHeading = "## Later cards"
	// LaterEntry begins the first line of each entry, followed by its place,
	// 1, 2, …, a colon, a space and its title line.
	LaterEntry = "### Later card "
	// MaxLaterCards is the most entries a section holds.
	MaxLaterCards = 8
	// MaxLaterCard is the longest text of an entry, in bytes: its title, a
	// blank line and its text.
	MaxLaterCard = 16 << 10
)

// LaterCard is one entry of a spec's section of later cards: its title and
// its text, which is the title, a blank line and the entry's text, the form in
// which a card's first line is its title.
type LaterCard struct {
	Title string
	Text  string
}

// laterLine is an entry's first line, without its line end: its place and
// what follows the colon.
var laterLine = regexp.MustCompile(`^` + regexp.QuoteMeta(LaterEntry) + `([0-9]+):(.*)$`)

// sectionEnd is a "#" or "##" heading, which no entry holds and which ends the
// section.
var sectionEnd = regexp.MustCompile(`^ {0,3}(#{1,2})([ \t]|$)`)

// fenceOpen is the line that opens a fenced code block, as CommonMark has it:
// at most 3 spaces, then 3 or more backticks or tildes. A backtick run
// followed by text that holds a backtick opens no block: CommonMark reads it
// as an inline code span (4.5, fenced code blocks).
var fenceOpen = regexp.MustCompile("^ {0,3}(`{3,}|~{3,})")

// fence follows the fenced code blocks of a document, line by line.
type fence struct {
	char byte // the fence's character, 0 outside a block
	size int  // the length of its opening run
}

// step reads one line and reports whether it is inside a block or one of its
// fences, so that it is not read as Markdown.
func (f *fence) step(line string) bool {
	m := fenceOpen.FindStringSubmatch(line)
	if f.char == 0 {
		if m != nil && !(m[1][0] == '`' && strings.Contains(line[len(m[0]):], "`")) {
			f.char, f.size = m[1][0], len(m[1])
			return true
		}
		return false
	}
	if m != nil && m[1][0] == f.char && len(m[1]) >= f.size &&
		strings.TrimSpace(strings.TrimLeft(strings.TrimLeft(line, " "), string(f.char))) == "" {
		f.char = 0
	}
	return true
}

// LaterCards reads the section "## Later cards" of a spec: the later cards
// of a big card, in order. A spec without the section has none and no
// problem. A section that breaks a rule gives no card and the problem, one
// sentence that names the entry by its place: every entry is posted exactly,
// or none is. The rules are those of instructions/spec.md: the heading once,
// as the spec's last "## " heading, outside a fenced code block; nothing but
// entries in the section; at least one and at most MaxLaterCards entries,
// each starting with "### Later card <n>: <title>", numbered by its place,
// with a title of at most 256 bytes, a text, no "#" or "##" heading, at most
// MaxLaterCard bytes in all, valid UTF-8 and no control character or
// bidirectional control character. Line-end CRs are taken off.
func LaterCards(spec string) (cards []LaterCard, problem string) {
	lines := strings.Split(spec, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	// fenced: the heading was seen inside the block still open.
	start, fenced := -1, false
	var f fence
	for i, l := range lines {
		inside := f.step(l)
		if f.char == 0 {
			fenced = false // a heading in a block that closed is only quoted
		}
		if strings.TrimRight(l, " \t") != LaterHeading {
			continue
		}
		switch {
		case inside:
			fenced = f.char != 0
		case start >= 0:
			return nil, fmt.Sprintf("the heading %q appears twice", LaterHeading)
		default:
			start = i
		}
	}
	if start < 0 {
		if fenced {
			return nil, "the section is inside a code fence that is never closed"
		}
		return nil, ""
	}

	type entry struct {
		number, title string
		body          []string
	}
	var entries []entry
	f = fence{}
	for _, l := range lines[start+1:] {
		if f.step(l) {
			if len(entries) == 0 {
				return nil, "the section has text before its first entry"
			}
			entries[len(entries)-1].body = append(entries[len(entries)-1].body, l)
			continue
		}
		trimmed := strings.TrimRight(l, " \t")
		if m := laterLine.FindStringSubmatch(trimmed); m != nil {
			entries = append(entries, entry{number: m[1], title: strings.TrimSpace(m[2])})
			continue
		}
		if m := sectionEnd.FindStringSubmatch(l); m != nil {
			if m[1] == "##" {
				return nil, fmt.Sprintf("a \"## \" heading follows the section: %q", trimmed)
			}
			if len(entries) == 0 {
				return nil, "the section has text before its first entry"
			}
			return nil, fmt.Sprintf("entry %d has a \"# \" heading", len(entries))
		}
		if len(entries) == 0 {
			if strings.TrimSpace(l) != "" {
				return nil, "the section has text before its first entry"
			}
			continue
		}
		entries[len(entries)-1].body = append(entries[len(entries)-1].body, l)
	}
	if len(entries) == 0 {
		return nil, "the section has no entry"
	}
	for i, e := range entries {
		place := i + 1
		switch {
		case place > MaxLaterCards:
			return nil, fmt.Sprintf("entry %d is past the most of %d later cards", place, MaxLaterCards)
		case e.number != strconv.Itoa(place):
			return nil, fmt.Sprintf("entry %d is numbered %s", place, e.number)
		case e.title == "":
			return nil, fmt.Sprintf("entry %d has an empty title", place)
		case len(e.title) > maxTitle:
			return nil, fmt.Sprintf("entry %d has a title of %d bytes, more than %d", place, len(e.title), maxTitle)
		}
		body := strings.Join(trimBlank(e.body), "\n")
		if body == "" {
			return nil, fmt.Sprintf("entry %d has an empty text", place)
		}
		text := e.title + "\n\n" + body
		if p := laterText(text); p != "" {
			return nil, fmt.Sprintf("entry %d %s", place, p)
		}
		cards = append(cards, LaterCard{Title: e.title, Text: text})
	}
	return cards, ""
}

// laterText is what is wrong with an entry's text, "" when nothing is.
func laterText(text string) string {
	if len(text) > MaxLaterCard {
		return fmt.Sprintf("is %d bytes, more than %d", len(text), MaxLaterCard)
	}
	if !utf8.ValidString(text) {
		return "is not valid UTF-8"
	}
	for _, r := range text {
		if isControl(r) {
			return fmt.Sprintf("has the control character %U", r)
		}
		if (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) {
			return fmt.Sprintf("has the bidirectional control character %U", r)
		}
	}
	return ""
}
