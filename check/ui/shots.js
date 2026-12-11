// Takes the page's screenshots for go run ./check ui (check/ui.go), which
// serves the fixtures and runs it in the toolchain image:
//
//   node check/ui/shots.js <dir> [--on=<n>,<n>,…] <fixture>=<url>[=<card>=<tab>,<tab>…]…
//
// For each engine, fixture, scheme and width it opens the page in a new
// context and writes <fixture>-<engine>-<scheme>-<width>.png, the whole page
// as it opens, on the Inbox, with the window grown to the content's height
// so that the whole Inbox is in it; then it clicks the sidebar's item Board and
// writes <…>-board.png, the whole page with the board; and only then, for a
// fixture with a card, <…>-card.png, the window with the card's inspector
// open beside the board or over it. Then, for each of the card's tabs that
// check/ui.go names (overview, comments, documents, change, runs), it clicks
// the tab in the inspector's strip and writes <…>-card-<tab>.png, the window;
// it fails when the strip shows other tabs, when the tab is not selected or
// its panel hidden, or when the strip's fades (more-l, more-r) do not match
// its scroll, and a tab whose width changes on the click breaks rule 7. With
// two tabs or more ArrowRight on a focused Overview must select and focus the
// next tab; Home and a click on Overview go back. On the Documents tab,
// after its shot, it clicks each kind of the Documents' control (.docs-nav)
// and measures the page after each, with no screenshot: it fails when the
// clicked kind is not the one selected or its panel not the one shown, and a
// kind whose width changes on the click breaks rule 7. Then it clicks the
// inspector's first move that opens a sheet and writes <…>-card-sheet.png, presses Escape,
// clicks the move that opens an alert (Drop) and writes <…>-card-alert.png,
// clicks the alert's Cancel, and presses Escape again. A card with a run in flight has no
// move: it takes no sheet and no alert, fails when the inspector shows a move, and on its
// Runs tab, after the tab's shot, flightChecks fails when the block "The run in flight" is
// missing or wrong, the tab lacks its label "Run" or its dot, or the log lacks the answer's
// activity; only the last Escape follows. The card fails when
// the inspector overlaps the content at 1440, or does not at a narrower
// width; when the card, a sheet or an alert has more than one filled accent
// button; when Escape on the sheet closes more than the sheet, or Cancel more
// than the alert; and when the last Escape leaves the inspector open or the
// hash set. In the context of 1440 only, after the board's shot and its checks, the window
// is widened to 2000 px, and <…>-2000-board.png is written, measured and checked; then to
// 2560 px, checked with no shot; then it is set back to 1440. After every board shot and at
// both wider widths boardChecks fails when Done's tiles are not in the order of the
// fixture's done cards (newest since first, none last, a tie by the higher ID first), when a
// column's width is more than 1 px from the board's width shared by five (padding and gaps
// off, held between 280 and 400 px), when the board scrolls sideways while that share is
// above 280 px, or when the share is between 280 and 400 px and the last column does not end
// at the board's right padding. The fixture server answers a POST with 403, so a Cancel or an
// Escape that sends a request fails too. Before each shot it waits for the
// page's animations to end. A shot fails on an uncaught error of the page, a console error, a
// failed request, an answer of 400 or more, the page's banner "offline"
// shown, and a wait over 30 seconds. After each shot it also measures the
// rules of docs/ui-standard.md that a browser can judge (measure() below). A
// break of a rule that is turned on fails the run; a break of one that is off
// is only printed. Rule 18 also judges the board's end: a board that scrolls
// sideways leaves after its last column at least its left padding. Rule 8's
// "takes more than one line" passes over a tile (button.tile), a card's
// summary rather than a label; "is cut" and rule 10 still judge it. The rules turned on are in on.json beside this script, or
// in --on. It prints one line per shot, then every break and failure, and
// exits 1 on any failure or break of a rule that is on.
//
// playwright-core comes from the toolchain image (NODE_PATH), at the image's
// version, so that it finds the image's browsers.
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { chromium, webkit } = require("playwright-core");

// Chromium is the full browser in its new headless mode. No flag is added:
// Playwright starts it without its own sandbox, and the run's container is
// the boundary (docs/settled.md, ADR 0017).
const ENGINES = [
  ["chromium", chromium, { channel: "chromium" }],
  ["webkit", webkit, {}],
];
const SCHEMES = ["light", "dark"];
const WIDTHS = [1440, 1024, 800];
const HEIGHT = 900;
const WAIT = 30000;

// WebKit refuses the style Playwright puts into the page for each
// screenshot, since the page's policy allows only its own style; it is not
// the page's.
const SHOT_STYLE = "Refused to apply a stylesheet because its hash, its nonce, or 'unsafe-inline' does not appear in the style-src directive";

// MEASURED are the rules measure() judges. The rules turned on are the
// array in on.json beside this script (JSON holds no comment, so it is said
// here): the measured rules that the page keeps. A card that makes another
// measured rule true turns it on there, in its own pull request. Rule 18
// includes the margin after the board's last column, and rule 8's one line
// passes over a tile (button.tile).
const MEASURED = [7, 8, 10, 11, 13, 15, 16, 18];

// rulesOn reads the list of the rules turned on from the text, and ends the
// script, before any browser starts, when it is not a JSON array of distinct
// measured rules; from names where the text came from.
function rulesOn(text, from) {
  const bad = (why) => {
    console.error(from + ": " + why);
    process.exit(2);
  };
  let list;
  try {
    list = JSON.parse(text);
  } catch (e) {
    return bad("not JSON: " + e.message);
  }
  if (!Array.isArray(list)) return bad("not an array of rule numbers");
  for (const n of list) {
    if (!Number.isInteger(n)) return bad(JSON.stringify(n) + " is not an integer");
    if (!MEASURED.includes(n)) return bad(n + " is not a measured rule; measured: " + MEASURED.join(", "));
  }
  if (new Set(list).size !== list.length) return bad("a rule is listed twice");
  return list;
}

function usage() {
  console.error("usage: node check/ui/shots.js <dir> [--on=<n>,<n>,…] <fixture>=<url>[=<card>=<tab>,<tab>…]…");
  process.exit(2);
}

// within is the promise, or a failure named after what it waited for once
// WAIT has passed.
function within(promise, what) {
  let timer;
  const late = new Promise((_, reject) => {
    timer = setTimeout(() => reject(new TimeoutError(what + ": no answer within " + WAIT / 1000 + " s")), WAIT);
  });
  promise.catch(() => {}); // said by the race, or too late to matter
  return Promise.race([promise, late]).finally(() => clearTimeout(timer));
}

class TimeoutError extends Error {}

// failures are the failed shots' problems, each with its fixture, engine,
// scheme and width.
const failures = [];

// on is the rules turned on; found is what printBreaks counted.
let on = [];
let found = { fail: 0, off: 0 };

// report prints the breaks, the failures and the summary, and returns the
// line that tells the shots taken.
function report(shots, began) {
  const seconds = ((Date.now() - began) / 1000).toFixed(1);
  found = printBreaks(on);
  for (const f of failures) console.error("FAIL " + f);
  console.log(found.fail + " breaks of rules that are on, " + found.off + " of rules that are off; on: " + on.join(", "));
  return shots + " screenshots in " + seconds + " s";
}

// frames waits for the fonts, two animation frames and every animation of
// the document that ends, so that what the page drew is on the screen: the
// shots run with reduced motion, under which the inspector, sheets and
// alerts cross-fade.
function frames(page, what) {
  return within(page.evaluate(() => document.fonts.ready.then(() =>
    new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))
    .then(() => Promise.all(document.getAnimations()
      .filter((a) => !a.effect || a.effect.getComputedTiming().endTime !== Infinity)
      .map((a) => a.finished.catch(() => {}))))), what);
}

// cardChecks says what the card's inspector breaks of what a browser can
// judge beyond measure(): where it lies, beside the content in a window of
// 1440 px and over it in a narrower one (rule 19), and that it has one filled
// accent button at most (rule 4).
async function cardChecks(page, width, say) {
  const r = await page.evaluate(() => {
    const a = document.getElementById("inspector").getBoundingClientRect();
    const c = document.getElementById("content").getBoundingClientRect();
    return { over: c.right > a.left + 1 && a.width > 0, primary: document.querySelectorAll("#inspector .cv-acts button.primary").length };
  });
  if (width >= 1100 && r.over) say("the inspector lies over the content at " + width);
  if (width < 1100 && !r.over) say("the inspector pushes the content aside at " + width);
  if (r.primary > 1) say("the card has more than one accent button: " + r.primary);
}

// lookChecks says what the card's page breaks of the look that only a browser
// shows: the interventions row is shown, with its number, even at 0; a time
// of the last seven days is the weekday and hours:minutes, an older one the
// date and hours:minutes, neither with seconds; a history entry's time has
// the exact time as its title.
async function lookChecks(page, say) {
  const r = await page.evaluate(() => {
    const row = document.getElementById("p-interventions-row");
    const dd = document.getElementById("p-interventions");
    const at = (ms) => when(new Date(Date.now() + ms).toISOString());
    return {
      row: !!row && !row.hidden,
      n: dd ? dd.textContent : "",
      hour: at(-3600 * 1000), six: at(-6 * 24 * 3600 * 1000), eight: at(-8 * 24 * 3600 * 1000),
      titles: [...document.querySelectorAll("#p-history .h-when")].map((e) => e.title),
    };
  });
  if (!r.row || !/^\d+$/.test(r.n.replace(/,/g, ""))) say("the interventions row is hidden or has no number: " + JSON.stringify(r.n));
  for (const [what, got] of [["1 hour before", r.hour], ["6 days before", r.six]]) {
    if (!/^\S+ \d\d:\d\d$/.test(got)) say("a time " + what + " reads " + JSON.stringify(got) + ", want the weekday and hours:minutes");
  }
  if (!/^\S+ \d{1,2}, \d\d:\d\d$/.test(r.eight)) say("a time 8 days before reads " + JSON.stringify(r.eight) + ", want the date and hours:minutes");
  for (const t of r.titles) if (!/\d\d:\d\d:\d\d/.test(t)) say("a history time has the title " + JSON.stringify(t) + ", want the exact time with seconds");
}

// stripState is the inspector's tab strip: whether it is shown, its tabs
// with their widths and which is selected, its panels, its fades and the
// fades its scroll asks for, and the tab with focus.
function stripState(page) {
  return page.evaluate(() => {
    const strip = document.querySelector("#inspector .cv-tabs");
    const shown = !!strip && !strip.hidden && strip.getClientRects().length > 0;
    const tabs = shown ? [...strip.querySelectorAll('[role="tab"]')] : [];
    return {
      shown,
      tabs: tabs.map((t) => t.dataset.tab),
      widths: tabs.map((t) => t.getBoundingClientRect().width),
      selected: tabs.filter((t) => t.getAttribute("aria-selected") === "true").map((t) => t.dataset.tab),
      panels: [...document.querySelectorAll('#inspector .cv-panel[role="tabpanel"]')].filter((p) => !p.hidden).map((p) => p.id),
      moreL: shown && strip.classList.contains("more-l"),
      moreR: shown && strip.classList.contains("more-r"),
      wantL: shown && strip.scrollLeft > 1,
      wantR: shown && strip.scrollLeft + strip.clientWidth < strip.scrollWidth - 1,
      focus: document.activeElement && document.activeElement.dataset ? document.activeElement.dataset.tab || "" : "",
    };
  });
}

// tabShots clicks each of the card's tabs and writes <base>-card-<tab>.png,
// measuring each, then tries the arrow key (flight is the card's answer when it
// has a run in flight, else null); with the strip hidden, Overview
// alone is shot as it is.
async function tabShots(page, dir, base, label, want, say, flight) {
  let st = await stripState(page);
  const got = st.shown ? st.tabs : ["overview"];
  if (got.join(",") !== want.join(",")) {
    say("the card's tabs are " + got.join(",") + ", want " + want.join(","));
    return 0;
  }
  let shots = 0;
  for (const tab of want) {
    const tabLabel = label + " tab " + tab;
    const before = st.widths;
    if (st.shown) await within(page.click('#inspector .cv-tabs [data-tab="' + tab + '"]', { timeout: WAIT }), tabLabel + ": the click on the tab");
    await frames(page, tabLabel + ": the tab drawn");
    if (await offline(page)) say("the page shows itself offline: drawing the card failed");
    st = await stripState(page);
    if (st.shown && (st.selected.length !== 1 || st.selected[0] !== tab)) say(tab + ": the selected tab is " + (st.selected.join(",") || "none"));
    if (st.panels.length !== 1 || st.panels[0] !== "p-panel-" + tab) say(tab + ": the panels shown are " + (st.panels.join(",") || "none"));
    st.widths.forEach((w, i) => {
      if (Math.abs(w - before[i]) > 0.5) {
        breaks.push({ rule: 7, element: 'button[role="tab"] "' + st.tabs[i] + '"', what: "changes the width of a tab on selection", detail: before[i].toFixed(1) + " px before, " + w.toFixed(1) + " px after", place: tabLabel });
      }
    });
    if (st.moreL !== st.wantL || st.moreR !== st.wantR) {
      say(tab + ": the strip's fades are " + (st.moreL ? "more-l" : "-") + " " + (st.moreR ? "more-r" : "-") + ", its scroll asks for " + (st.wantL ? "more-l" : "-") + " " + (st.wantR ? "more-r" : "-"));
    }
    await page.screenshot({ path: path.join(dir, base + "-card-" + tab + ".png"), timeout: WAIT });
    shots++;
    console.log("shot " + base + "-card-" + tab + ".png");
    await measured(page, tabLabel);
    if (tab === "documents") await kindClicks(page, tabLabel, say);
    if (tab === "runs" && flight) await flightChecks(page, flight, say);
  }
  if (want.length >= 2) {
    const first = '#inspector .cv-tabs [data-tab="' + want[0] + '"]';
    await within(page.click(first, { timeout: WAIT }), label + ": the click on " + want[0]);
    await page.focus(first);
    await page.keyboard.press("ArrowRight");
    await frames(page, label + ": ArrowRight on the tabs");
    st = await stripState(page);
    if (st.selected[0] !== want[1] || st.focus !== want[1]) say("ArrowRight on " + want[0] + " selects " + (st.selected.join(",") || "none") + " and focuses " + (st.focus || "nothing") + ", want " + want[1]);
    await page.keyboard.press("Home");
    await within(page.click(first, { timeout: WAIT }), label + ": the click on " + want[0]);
    await frames(page, label + ": back on " + want[0]);
  }
  return shots;
}

// flightChecks judges, on the Runs tab of a card with a run in flight, the
// block "The run in flight" and its marks: the elapsed time, the head's pulse
// dot, "Working" and the run's ID and model in that order, the dot drawn, the
// three not on one another, the ID inside the head and the pane, the log with
// the answer's activity, and the tab's label "Run" with its dot. answer is the
// card's answer.
async function flightChecks(page, answer, say) {
  const run = answer.run;
  const got = await page.evaluate(() => {
    const box = (e) => { const r = e.getBoundingClientRect(); return { left: r.left, right: r.right, top: r.top, bottom: r.bottom, width: r.width, height: r.height }; };
    const section = [...document.querySelectorAll("#p-live .section")].find((s) => {
      const h = s.querySelector("h2");
      return h && h.textContent.startsWith("The run in flight");
    });
    const tab = document.getElementById("p-tab-runs");
    const tabDot = tab ? getComputedStyle(tab, "::before") : null;
    const log = document.getElementById("p-log");
    const elapsed = section && section.querySelector("h2 .elapsed");
    const out = {
      section: !!section,
      elapsed: elapsed ? elapsed.textContent : "",
      tab: tab ? { text: tab.textContent.trim(), live: tab.classList.contains("live"), content: tabDot.content, width: parseFloat(tabDot.width) || 0 } : null,
      log: log ? { items: log.querySelectorAll("li").length, waiting: log.querySelectorAll("li.waiting").length } : null,
    };
    const head = section && section.querySelector(".live-head");
    if (head) {
      const kids = [...head.children];
      const dot = kids[0] ? getComputedStyle(kids[0], "::before") : null;
      const inspector = document.getElementById("inspector");
      const mono = kids[2];
      out.head = {
        kids: kids.map((k) => ({ cls: k.className, text: k.textContent })),
        boxes: kids.map(box),
        head: box(head),
        dot: dot ? { content: dot.content, background: dot.backgroundColor } : null,
        cut: !!mono && mono.scrollWidth > mono.clientWidth + 1,
        pane: inspector.getBoundingClientRect().left + inspector.clientLeft + inspector.clientWidth,
      };
    }
    return out;
  });
  if (!got.section) { say('the Runs tab has no block "The run in flight"'); return; }
  if (run.since && !got.elapsed) say('the block "The run in flight" has no elapsed time');
  const h = got.head;
  if (!h) say('the block "The run in flight" has no head (.live-head)');
  else {
    const want = [["pulse", ""], ["", "Working"], ["mono", run.id + " · " + run.model]];
    const ok = h.kids.length === 3 && want.every(([cls, text], i) => h.kids[i].cls === cls && (!text || h.kids[i].text === text));
    if (!ok) say("the head of the run in flight holds " + JSON.stringify(h.kids) + ', want the pulse dot, "Working" and the run\'s ID and model');
    else {
      const [dot, working, id] = h.boxes;
      // Only the alpha counts: rgba(r, g, b, a), or rgb(r g b / a).
      const alpha = /^rgba?\([^,)\/]+,[^,)\/]+,[^,)\/]+,\s*([\d.]+%?)\s*\)$/.exec(h.dot.background) || /\/\s*([\d.]+%?)\s*\)$/.exec(h.dot.background);
      const clear = h.dot.background === "transparent" || (!!alpha && parseFloat(alpha[1]) === 0);
      if (Math.abs(dot.width - 8) > 0.5 || Math.abs(dot.height - 8) > 0.5 || h.dot.content === "none" || clear) {
        say("the pulse dot is missing: its box is " + dot.width.toFixed(1) + " × " + dot.height.toFixed(1) + " px, its ::before has content " + h.dot.content + " and background " + h.dot.background);
      }
      const over = (a, b) => Math.min(a.right, b.right) - Math.max(a.left, b.left) > 0.5 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 0.5;
      if (over(dot, working)) say('the pulse dot overlaps "Working"');
      if (over(working, id)) say('"Working" overlaps the run\'s ID');
      if (over(dot, id)) say("the pulse dot overlaps the run's ID");
      if (h.cut) say("the run's ID is cut: it is wider than its box");
      if (h.boxes.some((b) => b.right > h.head.right + 0.5)) say("the run's head has a child that ends past the head");
      if (h.head.right > h.pane + 0.5) say("the run's head ends past the pane: " + h.head.right.toFixed(1) + " px, the pane's " + h.pane.toFixed(1));
    }
  }
  const lines = answer.activity.length;
  if (!got.log) say("the run in flight has no log (#p-log)");
  else if (!lines && (got.log.items !== 1 || got.log.waiting !== 1)) say('the log holds ' + got.log.items + ' lines with no activity, want one "Nothing yet"');
  else if (lines && got.log.items !== Math.min(lines, 200)) say("the log holds " + got.log.items + " lines, the answer's activity " + lines);
  else if (lines && got.log.waiting) say('the log shows "Nothing yet" with ' + lines + " lines of activity");
  if (!got.tab || got.tab.text !== "Run" || !got.tab.live || got.tab.content === "none" || got.tab.width === 0) {
    say('the Runs tab does not read "Run" with its dot: ' + JSON.stringify(got.tab));
  }
}

// kindState is the Documents' control: its kinds with their widths, which
// is selected, and the kinds' panels shown.
function kindState(page) {
  return page.evaluate(() => {
    const nav = document.querySelector("#inspector .docs-nav");
    const shown = !!nav && !nav.hidden && nav.getClientRects().length > 0;
    const kinds = shown ? [...nav.querySelectorAll('[role="tab"]')] : [];
    return {
      kinds: kinds.map((k) => k.dataset.kind),
      controls: kinds.map((k) => k.getAttribute("aria-controls")),
      widths: kinds.map((k) => k.getBoundingClientRect().width),
      selected: kinds.filter((k) => k.getAttribute("aria-selected") === "true").map((k) => k.dataset.kind),
      panels: [...document.querySelectorAll('#p-docs [role="tabpanel"]')].filter((p) => !p.hidden).map((p) => p.id),
    };
  });
}

// kindClicks clicks each kind of the Documents' control in turn and measures
// the page after each, then clicks the kind that was selected before; with
// the control hidden it does nothing.
async function kindClicks(page, label, say) {
  let st = await kindState(page);
  const first = st.selected[0];
  for (const [i, kind] of st.kinds.entries()) {
    const kindLabel = label + " kind " + kind;
    const before = st.widths;
    await within(page.click('#inspector .docs-nav [data-kind="' + kind + '"]', { timeout: WAIT }), kindLabel + ": the click on the kind");
    await frames(page, kindLabel + ": the kind drawn");
    st = await kindState(page);
    if (st.selected.length !== 1 || st.selected[0] !== kind) say(kind + ": the selected kind is " + (st.selected.join(",") || "none"));
    if (st.panels.length !== 1 || st.panels[0] !== st.controls[i]) say(kind + ": the kinds' panels shown are " + (st.panels.join(",") || "none"));
    st.widths.forEach((w, j) => {
      if (Math.abs(w - before[j]) > 0.5) {
        breaks.push({ rule: 7, element: 'button[role="tab"] "' + st.kinds[j] + '"', what: "changes the width of an item on selection", detail: before[j].toFixed(1) + " px before, " + w.toFixed(1) + " px after", place: kindLabel });
      }
    });
    await measured(page, kindLabel);
  }
  if (first && st.kinds.length) {
    await within(page.click('#inspector .docs-nav [data-kind="' + first + '"]', { timeout: WAIT }), label + ": the click back on " + first);
    await frames(page, label + ": back on " + first);
  }
}

// dialogState is what is open: the sheets and alerts, the filled accent
// buttons in the open one, the inspector and the page's hash.
function dialogState(page) {
  return page.evaluate(() => {
    const open = [...document.querySelectorAll("dialog[open]")];
    return {
      open: open.length,
      sheets: open.filter((d) => d.matches(".sheet:not(.alert)")).length,
      alerts: open.filter((d) => d.matches(".sheet.alert")).length,
      primary: open.reduce((n, d) => n + d.querySelectorAll("button.primary").length, 0),
      inspector: document.getElementById("inspector").classList.contains("open"),
      hash: location.hash,
    };
  });
}

// answerOf is the page's next answer of the path. A wait that is never
// awaited, as after a failed load, is no unhandled rejection.
function answerOf(page, pathname) {
  const answer = page.waitForResponse((r) => new URL(r.url()).pathname === pathname, { timeout: WAIT });
  answer.catch(() => {});
  return answer;
}

// offline says whether the page shows its banner "offline": the page's poll
// catches any error of drawing the board or the card and shows it, so such
// an error reaches neither pageerror nor the console.
function offline(page) {
  return page.evaluate(() => !document.getElementById("offline").hidden);
}

// measure runs in the page, so it uses nothing outside itself. It returns
// [rule, element, what, detail] for every break of a measured rule that it
// finds; docs/ui-standard.md has the rules.
function measure() {
  const out = [];
  const add = (rule, el, what, detail) => out.push([rule, describe(el), what, detail || ""]);
  function describe(el) {
    if (!el || el.nodeType !== 1) return String(el);
    if (el === document.documentElement) return "the page";
    let s = el.tagName.toLowerCase();
    if (el.id) s += "#" + el.id;
    for (const c of el.classList) s += "." + c;
    const role = el.getAttribute("role");
    if (role) s += '[role="' + role + '"]';
    const text = (el.textContent || "").replace(/\s+/g, " ").trim();
    if (text && text.length <= 40) s += ' "' + text + '"';
    else if (text) s += ' "' + text.slice(0, 37) + '…"';
    return s;
  }
  const visible = (el) => {
    if (!el.getClientRects().length) return false;
    const st = getComputedStyle(el);
    return st.visibility !== "hidden" && st.visibility !== "collapse";
  };
  // Chromium can give one rect twice for a character: lines are the
  // distinct rounded tops, not the rects.
  const tops = (rects) => new Set([...rects].filter((r) => r.width > 0 || r.height > 0).map((r) => Math.round(r.top))).size;
  const cut = (el) => el.scrollWidth > el.clientWidth + 1;
  const ellipsisEnd = (t) => /(…|\.\.\.)\s*$/.test(t);
  const all = [...document.querySelectorAll("*")];

  // Rules 7, 8 and 10: controls.
  const controls = new Set(document.querySelectorAll('button, [role="tab"], [role="radio"], select, [role="radiogroup"] > *'));
  for (const el of controls) {
    if (!visible(el)) continue;
    const text = (el.tagName === "SELECT" ? (el.selectedOptions[0] || {}).text || "" : el.textContent).trim();
    if (cut(el)) add(8, el, "is cut", "scrollWidth " + el.scrollWidth + " > clientWidth " + el.clientWidth);
    // A tile is a card's summary, not a label: its lines are not rule 8's.
    if (el.tagName !== "SELECT" && !el.matches("button.tile")) {
      const r = document.createRange();
      r.selectNodeContents(el);
      const lines = tops(r.getClientRects());
      if (lines > 1) add(8, el, "takes more than one line", lines + " lines");
    }
    const segment = el.matches('[role="tab"], [role="radio"], [role="radiogroup"] > *');
    if (segment && ellipsisEnd(text)) add(8, el, 'ends in "…"');
    if (el.tagName === "BUTTON" && !segment && ellipsisEnd(text)) add(10, el, 'ends in "…"');
  }
  // Rule 7: the items of a tab strip or segmented control keep one font weight.
  for (const group of document.querySelectorAll('[role="tablist"], [role="radiogroup"]')) {
    if (!visible(group)) continue;
    const items = [...group.querySelectorAll('[role="tab"], [role="radio"]')].filter(visible);
    const weights = new Set(items.map((i) => getComputedStyle(i).fontWeight));
    if (weights.size > 1) add(7, group, "has items of more than one font weight", [...weights].join(", "));
  }

  // Rules 11 and 18: panes that scroll.
  const root = document.scrollingElement || document.documentElement;
  for (const el of all) {
    if (!visible(el)) continue;
    const st = getComputedStyle(el);
    const isRoot = el === root;
    const oy = st.overflowY, ox = st.overflowX;
    const scrollsY = isRoot ? !/hidden|clip/.test(oy) && el.scrollHeight > el.clientHeight + 1 : /auto|scroll/.test(oy) && el.scrollHeight > el.clientHeight + 1;
    if (scrollsY && !String(st.scrollbarGutter || "").startsWith("stable")) add(11, el, "scrolls without scrollbar-gutter: stable", "scrollHeight " + el.scrollHeight + " > clientHeight " + el.clientHeight + ", gutter " + st.scrollbarGutter);
    const scrollsX = isRoot ? !/hidden|clip/.test(ox) && el.scrollWidth > el.clientWidth + 1 : /auto|scroll/.test(ox) && el.scrollWidth > el.clientWidth + 1;
    if (scrollsX && !el.matches('#board, .file pre, .doc .table, [role="tablist"]')) add(18, el, "scrolls sideways", "scrollWidth " + el.scrollWidth + " > clientWidth " + el.clientWidth);
  }
  // Rule 18: the board that scrolls sideways ends, scrolled to its end, at
  // least its left padding after its last column.
  const board = document.getElementById("board");
  if (board && visible(board) && /auto|scroll/.test(getComputedStyle(board).overflowX) && board.scrollWidth > board.clientWidth + 1 && board.lastElementChild) {
    const box = board.getBoundingClientRect();
    const end = box.left + board.clientLeft + board.scrollWidth - board.scrollLeft;
    const room = end - board.lastElementChild.getBoundingClientRect().right;
    const pad = parseFloat(getComputedStyle(board).paddingLeft) || 0;
    if (room < pad - 1) add(18, board, "ends without a margin after its last column", Math.round(room) + " px after it, left padding " + Math.round(pad) + " px");
  }

  // Characters: the visible character before a position, within its block.
  const blockOf = (node) => {
    let e = node.nodeType === 1 ? node : node.parentElement;
    while (e && e !== document.body && /^(inline|contents)/.test(getComputedStyle(e).display)) e = e.parentElement;
    return e || document.body;
  };
  const charRect = (node, i) => {
    const r = document.createRange();
    r.setStart(node, i);
    r.setEnd(node, i + 1);
    const rects = [...r.getClientRects()].filter((x) => x.width > 0 || x.height > 0);
    return rects.length ? rects[rects.length - 1] : null;
  };
  const prevChar = (node, i) => {
    const block = blockOf(node);
    const w = document.createTreeWalker(block, NodeFilter.SHOW_TEXT);
    w.currentNode = node;
    let n = node, j = i - 1;
    for (;;) {
      for (; j >= 0; j--) {
        if (/\s/.test(n.data[j])) continue;
        const rect = charRect(n, j);
        if (rect) return rect;
      }
      n = w.previousNode();
      if (!n) return null;
      j = n.data.length - 1;
    }
  };
  const texts = [];
  {
    const w = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n = w.nextNode(); n; n = w.nextNode()) {
      if (n.parentElement && n.parentElement.getClientRects().length && !n.parentElement.closest("script, style")) texts.push(n);
    }
  }
  for (const n of texts) {
    // Rule 16: "·" stays on the line of what comes before it.
    for (let i = n.data.indexOf("·"); i >= 0; i = n.data.indexOf("·", i + 1)) {
      const me = charRect(n, i);
      if (!me) continue;
      const before = prevChar(n, i);
      if (!before) add(16, n.parentElement, '"·" starts its block');
      else if (me.top >= before.bottom - 1) add(16, n.parentElement, '"·" starts a line', "top " + Math.round(me.top) + " below " + Math.round(before.bottom));
    }
    // Rule 13: "↗" of an outbound link stays on the line of its text.
    const link = n.parentElement.closest("a[href]");
    if (link && new URL(link.href, location.href).origin !== location.origin) {
      for (let i = n.data.indexOf("↗"); i >= 0; i = n.data.indexOf("↗", i + 1)) {
        const me = charRect(n, i);
        const before = me && prevChar(n, i);
        if (me && (!before || me.top >= before.bottom - 1)) add(13, link, '"↗" is on a line of its own');
      }
    }
  }
  // A "·" of ::before in the strip that its parent's clip-path: inset(…)
  // cuts off at the left is not shown.
  const clipLeft = (box) => {
    const m = /^inset\(([^)]*?)(?:\s+round\b[^)]*)?\)$/.exec(getComputedStyle(box).clipPath || "");
    if (!m) return 0;
    const v = m[1].trim().split(/\s+/);
    return parseFloat(v.length === 4 ? v[3] : v.length >= 2 ? v[1] : v[0]) || 0;
  };
  for (const el of all) {
    const c = getComputedStyle(el, "::before").content;
    if (!c || !c.includes("·") || !visible(el)) continue;
    const prev = el.previousElementSibling;
    if (!prev || !visible(prev)) continue;
    const a = el.getClientRects()[0];
    const clip = clipLeft(el.parentElement);
    if (clip && a.left - el.parentElement.getBoundingClientRect().left < clip) continue;
    const pr = prev.getClientRects();
    const b = pr[pr.length - 1];
    if (a.top >= b.bottom - 1) add(16, el, '"·" of ::before starts a line', "top " + Math.round(a.top) + " below " + Math.round(b.bottom));
  }

  // Rule 15: numbers.
  const NUM = /(?<![\p{L}\p{N}_\-\/:.,#$@])([$#]?)(\d[\d,]*(?:\.\d+)?)(?![\p{L}\p{N}_\-\/:@]|[.,]\d)/gu;
  const cutBoxes = all.filter((el) => visible(el) && getComputedStyle(el).textOverflow === "ellipsis" && cut(el));
  for (const n of texts) {
    for (const m of n.data.matchAll(NUM)) {
      const [whole, sign, digits] = m;
      const r = document.createRange();
      r.setStart(n, m.index);
      r.setEnd(n, m.index + whole.length);
      const rects = r.getClientRects();
      if (!rects.length) continue;
      if (tops(rects) > 1) add(15, n.parentElement, '"' + whole + '" is broken over lines');
      const box = cutBoxes.find((b) => b.contains(n));
      if (box) {
        const br = box.getBoundingClientRect();
        const right = br.left + box.clientLeft + box.clientWidth - parseFloat(getComputedStyle(box).paddingRight);
        const last = rects[rects.length - 1];
        // WebKit gives the text behind an ellipsis rects of no width.
        const hidden = [...rects].every((x) => x.width === 0);
        if (hidden || last.right > right + 1) add(15, box, '"' + whole + '" is cut', hidden ? "behind the ellipsis" : "ends at " + Math.round(last.right) + " past " + Math.round(right));
      }
      if (sign !== "#" && /^\d{4,}/.test(digits) && !/,/.test(digits) && !n.parentElement.closest(".doc, pre, code")) add(15, n.parentElement, '"' + whole + '" has no thousands separator');
    }
  }
  return out;
}

// breaks are the breaks of the measured rules: each with its rule, element,
// what, the detail and the place (the shot's label).
const breaks = [];

async function measured(page, place) {
  for (const [rule, element, what, detail] of await within(page.evaluate(measure), place + ": measuring")) {
    breaks.push({ rule, element, what, detail, place });
  }
}

// printBreaks prints each break once, with the places it was seen in: the
// rules that are off to standard output, those that are on to standard
// error, the last, so that they stay in the tail that check/ui.go quotes.
// It returns the number of groups of the rules that are on and of the rest.
function printBreaks(on) {
  const groups = new Map();
  for (const b of breaks) {
    const key = JSON.stringify([b.rule, b.element, b.what]);
    if (!groups.has(key)) groups.set(key, { ...b, places: [] });
    const g = groups.get(key);
    if (!g.places.includes(b.place)) g.places.push(b.place);
  }
  const lines = (isOn) => [...groups.values()]
    .filter((g) => on.includes(g.rule) === isOn)
    .map((g, i) => ({ g, i }))
    .sort((a, b) => a.g.rule - b.g.rule || a.i - b.i)
    .map(({ g }) => {
      const k = g.places.length;
      const more = k === 1 ? "in 1 place" : "in " + k + " places, the first " + g.places.slice(0, 3).join(", ");
      return (isOn ? "FAIL" : "off") + " rule " + g.rule + ": " + g.places[0] + ": " + g.element + " " + g.what + (g.detail ? ": " + g.detail : "") + "; " + more;
    });
  const off = lines(false), fail = lines(true);
  for (const l of off) console.log(l);
  for (const l of fail) console.error(l);
  return { fail: fail.length, off: off.length };
}

// doneWant is the ids of the fixture's done cards in the page's Done order:
// the newest since first, a card with no since (or one that does not parse)
// after those with one, a tie by the higher id first.
function doneWant(cards) {
  const time = (c) => Date.parse(c.since);
  return cards.filter((c) => c.stage === "done").sort((a, b) => {
    const ha = !Number.isNaN(time(a)), hb = !Number.isNaN(time(b));
    if (ha !== hb) return ha ? -1 : 1;
    if (ha && time(a) !== time(b)) return time(b) - time(a);
    return b.id - a.id;
  }).map((c) => c.id);
}

// boardChecks fails, through say, when Done's tiles are out of order or the
// columns do not share the board's width as the page's rule says.
async function boardChecks(page, f, say) {
  const got = await page.evaluate(() => [...document.querySelectorAll('#board .col[aria-label="Done"] .tile')].map((t) => Number(t.dataset.id)));
  const want = doneWant(f.cards);
  const list = (ids) => ids.map((id) => "#" + id).join(", ");
  if (got.join() !== want.join()) say("Done's tiles are " + list(got) + ", want " + list(want));
  const m = await page.evaluate(() => {
    const board = document.getElementById("board");
    const st = getComputedStyle(board);
    const cols = [...board.querySelectorAll(":scope > .col")];
    return {
      client: board.clientWidth, scroll: board.scrollWidth,
      padL: parseFloat(st.paddingLeft) || 0, padR: parseFloat(st.paddingRight) || 0, gap: parseFloat(st.columnGap) || 0,
      left: board.getBoundingClientRect().left + board.clientLeft,
      widths: cols.map((c) => c.getBoundingClientRect().width),
      lastRight: cols.length ? cols[cols.length - 1].getBoundingClientRect().right : 0,
    };
  });
  const inner = m.client - m.padL - m.padR;
  const share = (inner - 4 * m.gap) / 5;
  const want5 = Math.min(400, Math.max(280, share));
  const off = m.widths.find((w) => Math.abs(w - want5) > 1);
  if (m.widths.length !== 5 || off !== undefined) say("the columns are " + m.widths.map((w) => Math.round(w)).join(", ") + " px wide, want " + want5.toFixed(1) + " each");
  if (share > 280 && m.scroll > m.client + 1) say("the board scrolls sideways (" + m.scroll + " > " + m.client + ") though its columns could be " + share.toFixed(1) + " px");
  if (share > 280 && share < 400) {
    const edge = m.left + m.client - m.padR;
    if (Math.abs(m.lastRight - edge) > 1) say("the last column ends at " + m.lastRight.toFixed(1) + ", not at the board's padding at " + edge.toFixed(1));
  }
}

async function main() {
  const [dir, ...args] = process.argv.slice(2);
  const flag = args[0] !== undefined && args[0].startsWith("--on=") ? args.shift() : "";
  const rest = args;
  if (!dir || !rest.length) usage();
  on = flag ? rulesOn(JSON.stringify(flag.slice(5).split(",").filter((x) => x !== "").map(Number)), "--on") : rulesOn(fs.readFileSync(path.join(__dirname, "on.json"), "utf8"), "check/ui/on.json");
  const fixtures = rest.map((arg) => {
    const [name, url, card, tabs] = arg.split("=");
    if (!name || !url || (card && !tabs)) usage();
    return { name, url, card: card || "", tabs: tabs ? tabs.split(",") : [] };
  });
  // The page's clock stands at the board's now, so that its times are the
  // same on every run.
  for (const f of fixtures) {
    const r = await within(fetch(f.url + "/api/board"), f.name + ": the board");
    if (!r.ok) throw new Error(f.name + ": the board answers " + r.status);
    const answer = await r.json();
    f.now = new Date(answer.now);
    f.cards = answer.cards;
  }

  const began = Date.now();
  let shots = 0;
  for (const [engine, type, options] of ENGINES) {
    const browser = await type.launch(options);
    try {
      for (const f of fixtures) {
        for (const scheme of SCHEMES) {
          for (const width of WIDTHS) {
            const base = f.name + "-" + engine + "-" + scheme + "-" + width;
            let label = f.name + " " + engine + " " + scheme + " " + width;
            const problems = [];
            const say = (text) => problems.push(label + ": " + text);
            const context = await browser.newContext({
              viewport: { width, height: HEIGHT }, colorScheme: scheme, reducedMotion: "reduce", deviceScaleFactor: 1,
            });
            try {
              const page = await context.newPage();
              page.on("pageerror", (e) => say("the page threw: " + (e.stack || e.message)));
              page.on("console", (m) => {
                if (m.type() !== "error") return;
                if (engine === "webkit" && m.text().startsWith(SHOT_STYLE)) return;
                say("console error: " + m.text());
              });
              page.on("requestfailed", (r) => say("request failed: " + r.method() + " " + r.url() + ": " + (r.failure() || {}).errorText));
              page.on("response", (r) => { if (r.status() >= 400) say("answer " + r.status() + ": " + r.request().method() + " " + r.url()); });
              await page.clock.setFixedTime(f.now);

              const board = answerOf(page, "/api/board");
              await within(page.goto(f.url + "/", { timeout: WAIT }), label + ": the page");
              await within(board, label + ": the board's answer");
              await frames(page, label + ": the board drawn");
              if (await offline(page)) say("the page shows itself offline: drawing the board failed");
              await measured(page, label);
              // The content scrolls inside the window, so a shot of the whole
              // page is the window: it grows to the content for the shot.
              const tall = await page.evaluate(() => document.getElementById("content").scrollHeight);
              if (tall > HEIGHT) {
                await page.setViewportSize({ width, height: tall });
                await frames(page, label + ": the window grown");
              }
              await page.screenshot({ path: path.join(dir, base + ".png"), fullPage: true, timeout: WAIT });
              shots++;
              console.log("shot " + base + ".png");
              if (tall > HEIGHT) {
                await page.setViewportSize({ width, height: HEIGHT });
                await frames(page, label + ": the window back");
              }

              const boardLabel = label + " board";
              await within(page.click('[data-go="board"]', { timeout: WAIT }), boardLabel + ": the click on Board");
              await frames(page, boardLabel + ": the board drawn");
              if (await offline(page)) say("the page shows itself offline: drawing the board failed");
              await page.screenshot({ path: path.join(dir, base + "-board.png"), fullPage: true, timeout: WAIT });
              shots++;
              console.log("shot " + base + "-board.png");
              await measured(page, boardLabel);
              await boardChecks(page, f, say);

              if (width === 1440) {
                // A wide window: the columns share its width. The first
                // shot shows Done, off screen at 1440.
                const wideLabel = label + " board 2000";
                await page.setViewportSize({ width: 2000, height: HEIGHT });
                await frames(page, wideLabel + ": the window widened");
                await page.screenshot({ path: path.join(dir, f.name + "-" + engine + "-" + scheme + "-2000-board.png"), fullPage: true, timeout: WAIT });
                shots++;
                console.log("shot " + f.name + "-" + engine + "-" + scheme + "-2000-board.png");
                await measured(page, wideLabel);
                await boardChecks(page, f, say);
                await page.setViewportSize({ width: 2560, height: HEIGHT });
                await frames(page, label + " board 2560: the window widened");
                await boardChecks(page, f, say);
                await page.setViewportSize({ width, height: HEIGHT });
                await frames(page, label + ": the window back");
              }

              if (f.card) {
                label += " card " + f.card;
                const card = answerOf(page, "/api/cards/" + f.card);
                await page.evaluate((id) => { location.hash = "card-" + id; }, f.card);
                const answer = await (await within(card, label + ": the card's answer")).json();
                const flight = answer.run ? answer : null;
                await frames(page, label + ": the card drawn");
                if (await offline(page)) say("the page shows itself offline: drawing the card failed");
                await page.screenshot({ path: path.join(dir, base + "-card.png"), timeout: WAIT });
                shots++;
                console.log("shot " + base + "-card.png");
                await measured(page, label);
                await cardChecks(page, width, say);
                await lookChecks(page, say);
                shots += await tabShots(page, dir, base, label, f.tabs, say, flight);

                if (flight) {
                  const moves = await page.$$("#p-moves button");
                  if (moves.length) say("the card has a run in flight and " + moves.length + " moves");
                }

                // The first move that opens a sheet, closed by Escape: the
                // sheet closes alone, and the inspector stays.
                const sheetLabel = label + " sheet";
                const sheetMove = await page.$('#inspector .cv-acts [data-opens="sheet"]');
                let inspectorOpen = true;
                if (flight) { /* a run in flight has no move */ }
                else if (!sheetMove) say("the card has no move that opens a sheet");
                else {
                  await within(sheetMove.click({ timeout: WAIT }), sheetLabel + ": the click on the move");
                  await frames(page, sheetLabel + ": the sheet drawn");
                  let st = await dialogState(page);
                  if (st.sheets !== 1 || st.open !== 1) say("the move opens " + st.sheets + " sheets and " + st.open + " dialogs, not one sheet");
                  if (st.primary > 1) say("the sheet has more than one accent button: " + st.primary);
                  await page.screenshot({ path: path.join(dir, base + "-card-sheet.png"), timeout: WAIT });
                  shots++;
                  console.log("shot " + base + "-card-sheet.png");
                  await measured(page, sheetLabel);
                  await page.keyboard.press("Escape");
                  await frames(page, sheetLabel + ": the sheet closed");
                  st = await dialogState(page);
                  if (st.open) say("a dialog is still open after Escape on the sheet");
                  if (!st.inspector) say("the inspector is closed after Escape on the sheet");
                  inspectorOpen = st.inspector;
                }

                // Drop's alert, closed by Cancel; with the inspector closed
                // already, the steps after are not tried.
                const alertLabel = label + " alert";
                const alertMove = inspectorOpen && !flight && await page.$('#inspector .cv-acts [data-opens="alert"]');
                if (!inspectorOpen || flight) { /* said above, or no move */ }
                else if (!alertMove) say("the card has no move that opens an alert");
                else {
                  await within(alertMove.click({ timeout: WAIT }), alertLabel + ": the click on the move");
                  await frames(page, alertLabel + ": the alert drawn");
                  let st = await dialogState(page);
                  if (st.alerts !== 1 || st.open !== 1) say("the move opens " + st.alerts + " alerts and " + st.open + " dialogs, not one alert");
                  if (st.primary > 1) say("the alert has more than one accent button: " + st.primary);
                  await page.screenshot({ path: path.join(dir, base + "-card-alert.png"), timeout: WAIT });
                  shots++;
                  console.log("shot " + base + "-card-alert.png");
                  await measured(page, alertLabel);
                  await within(page.click("dialog.alert[open] [data-cancel]", { timeout: WAIT }), alertLabel + ": the click on Cancel");
                  await frames(page, alertLabel + ": the alert closed");
                  st = await dialogState(page);
                  if (st.open) say("a dialog is still open after Cancel on the alert");
                  if (!st.inspector) say("the inspector is closed after Cancel on the alert");
                }

                // With no dialog open, Escape closes the inspector and clears
                // the hash.
                if (inspectorOpen) {
                  await page.keyboard.press("Escape");
                  await frames(page, label + ": the inspector closed");
                  const st = await dialogState(page);
                  if (st.inspector) say("the inspector is still open after Escape with no dialog open");
                  if (st.hash) say("the hash is " + st.hash + " after the inspector closed");
                }
              }
            } catch (e) {
              say(e.message);
              // A wait that passed its time is likely to pass it again, for
              // every shot: the first is said, and none is tried after it.
              if (e instanceof TimeoutError || e.name === "TimeoutError") {
                failures.push(...problems);
                throw new Error("stopped after a wait over " + WAIT / 1000 + " s; " + report(shots, began));
              }
            } finally {
              await context.close();
            }
            failures.push(...problems);
          }
        }
      }
    } finally {
      await browser.close();
    }
  }
  const said = report(shots, began);
  if (failures.length || found.fail) {
    console.error(failures.length + " failures, " + found.fail + " breaks; " + said);
    process.exit(1);
  }
  console.log(said);
}

main().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});
