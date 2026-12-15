package web

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// shim is the least of a DOM that the page's markdown uses, in node: each
// node serialises as HTML, its text escaped, so that a tag in a card's text
// shows as &lt;b&gt; and an element the renderer made shows as <b>.
const shim = `
const esc = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
class Text { constructor(d) { this.data = String(d); } get html() { return esc(this.data); } }
class Elem {
  constructor(tag) { this.tag = tag; this.kids = []; this.className = ""; this.attrs = {}; }
  append(...ns) { for (const n of ns) this.kids.push(typeof n === "string" ? new Text(n) : n); }
  replaceChildren(...ns) { this.kids = []; this.append(...ns); }
  set textContent(t) { this.kids = [new Text(t)]; }
  get classList() { const e = this; return { add(c) { e.className = (e.className + " " + c).trim(); } }; }
  setAttribute(k, v) { this.attrs[k] = v; }
  get html() {
    const cls = this.className ? ' class="' + this.className + '"' : "";
    if (this.tag === "br") return "<br>";
    return "<" + this.tag + cls + ">" + this.kids.map((k) => k.html).join("") + "</" + this.tag + ">";
  }
}
globalThis.document = { createElement: (t) => new Elem(t), createTextNode: (d) => new Text(d) };
`

// renderJS runs the page's own functions in node on each expression and
// gives what each makes as HTML.
func renderJS(t *testing.T, page string, calls []string) []string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("node is needed; the toolchain image has it")
	}
	var src strings.Builder
	src.WriteString(shim)
	for _, re := range []string{
		`(?m)^const LONG = .*$`,
		`(?ms)^const RE = \{.*?^\};`,
		`(?ms)^function el\(.*?^\}`,
		`(?ms)^function withBreaks\(.*?^\}`,
		`(?ms)^function inline\(.*?^\}`,
		`(?ms)^function link\(.*?^\}`,
		`(?ms)^function cells\(.*?^\}`,
		`(?ms)^function startsBlock\(.*?^\}`,
		`(?ms)^function markdown\(.*?^\}`,
		`(?ms)^function blocks\(.*?^\}`,
		`(?ms)^function list\(.*?^\}`,
		`(?ms)^function cardText\(.*?^\}`,
	} {
		part := regexp.MustCompile(re).FindString(page)
		if part == "" {
			t.Fatalf("the page has no %s", re)
		}
		src.WriteString(part + "\n")
	}
	in, _ := json.Marshal(calls)
	src.WriteString("const out = []; for (const c of " + string(in) + ") out.push(eval(c).html); process.stdout.write(JSON.stringify(out));\n")
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(src.String())
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var got []string
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("node's output %q: %v", stdout.String(), err)
	}
	return got
}

// TestCardTextMarkdown runs the page's markdown() and cardText() in node: a
// card's text is markdown with its line breaks kept, a tag in it stays text,
// and a text over LONG or one markdown cannot read is shown as written.
func TestCardTextMarkdown(t *testing.T) {
	page := newFixture(t).do(t, "GET", "/", "").Body.String()
	for _, want := range []string{
		`part("text", c.text, () => $("p-text").replaceChildren(cardText(c.text)));`,
		`<div class="doc" id="p-text"></div>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	for _, bad := range []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "DOMParser"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page holds %s: no HTML from a card's text may reach it", bad)
		}
	}

	text := "## A heading\n\n- an item\n\nSome `code` here\nand a second line\n\n<b>x</b>"
	long := strings.Repeat("a ", 2600) + "\n## not a heading"
	in, _ := json.Marshal([]string{text, long})
	got := renderJS(t, page, []string{
		"cardText(" + string(in) + "[0])",
		"cardText(" + string(in) + "[1])",
		"markdown(" + string(in) + "[0])",
		`(() => { const m = markdown; markdown = () => { throw new RangeError("too deep"); }; try { return cardText("## x"); } finally { markdown = m; } })()`,
	})
	for _, want := range []string{
		`<h2>A heading</h2>`,
		`<ul><li>an item</li></ul>`,
		`<p>Some <code>code</code> here<br>and a second line</p>`,
		`<p>&lt;b&gt;x&lt;/b&gt;</p>`,
	} {
		if !strings.Contains(got[0], want) {
			t.Errorf("the card's text lacks %s: %s", want, got[0])
		}
	}
	if want := `<div class="plain">` + long + `</div>`; got[1] != want {
		t.Errorf("a text over LONG is not shown as written: %.200s", got[1])
	}
	if !strings.Contains(got[2], `<p>Some <code>code</code> here and a second line</p>`) || strings.Contains(got[2], "<br>") {
		t.Errorf("a document's lines are not joined: %s", got[2])
	}
	if want := `<div class="plain">## x</div>`; got[3] != want {
		t.Errorf("a text markdown cannot read is not shown as written: %s", got[3])
	}
}
