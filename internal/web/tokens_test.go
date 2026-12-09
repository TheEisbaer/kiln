package web

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestTokens holds the page's style to docs/ui-tokens.css: the file from its
// first line that is ":root {" to its end stands in the embedded page's
// <style> byte for byte, so that a token changed in one place and not the
// other fails.
func TestTokens(t *testing.T) {
	raw, err := os.ReadFile("../../docs/ui-tokens.css")
	if err != nil {
		t.Fatal(err)
	}
	file := string(raw)
	at := strings.Index(file, "\n:root {\n")
	if at < 0 {
		t.Fatal("docs/ui-tokens.css has no line that is :root {")
	}
	tokens := file[at+1:]
	m := regexp.MustCompile(`(?s)<style>\n?(.*?)</style>`).FindStringSubmatch(string(page))
	if m == nil {
		t.Fatal("the page has no <style>")
	}
	style := m[1]
	if strings.Contains(style, tokens) {
		return
	}
	// Name the first line that differs, against the place in the style
	// where the tokens begin.
	from := strings.Index(style, ":root {\n")
	if from < 0 {
		t.Fatal("the page's style has no :root { from docs/ui-tokens.css")
	}
	want, got := strings.Split(tokens, "\n"), strings.Split(style[from:], "\n")
	for i, line := range want {
		if i >= len(got) || got[i] != line {
			have := "nothing"
			if i < len(got) {
				have = "\"" + got[i] + "\""
			}
			t.Fatalf("the page's style differs from docs/ui-tokens.css at its line %d after :root {: the file has \"%s\", the page %s", i+1, line, have)
		}
	}
	t.Fatal("the page's style does not hold docs/ui-tokens.css from :root { to its end")
}
