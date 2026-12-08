// Takes the page's screenshots for go run ./check ui (check/ui.go), which
// serves the fixtures and runs it in the toolchain image:
//
//   node check/ui/shots.js <dir> <fixture>=<url>[=<card>]…
//
// For each engine, fixture, scheme and width it opens the page in a new
// context and writes <fixture>-<engine>-<scheme>-<width>.png, the whole page,
// and for a fixture with a card <…>-card.png, the window with the card's page
// open. A shot fails on an uncaught error of the page, a console error, a
// failed request, an answer of 400 or more, the page's banner "offline"
// shown, and a wait over 30 seconds. It
// prints one line per shot, then every failure, and exits 1 on any.
//
// playwright-core comes from the toolchain image (NODE_PATH), at the image's
// version, so that it finds the image's browsers.
"use strict";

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

function usage() {
  console.error("usage: node check/ui/shots.js <dir> <fixture>=<url>[=<card>]…");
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

function report(shots, began) {
  const seconds = ((Date.now() - began) / 1000).toFixed(1);
  for (const f of failures) console.error("FAIL " + f);
  return shots + " screenshots in " + seconds + " s";
}

// frames waits for the fonts and two animation frames, so that what the
// page drew is on the screen.
function frames(page, what) {
  return within(page.evaluate(() => document.fonts.ready.then(() =>
    new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))))), what);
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

async function main() {
  const [dir, ...rest] = process.argv.slice(2);
  if (!dir || !rest.length) usage();
  const fixtures = rest.map((arg) => {
    const [name, url, card] = arg.split("=");
    if (!name || !url) usage();
    return { name, url, card: card || "" };
  });
  // The page's clock stands at the board's now, so that its times are the
  // same on every run.
  for (const f of fixtures) {
    const r = await within(fetch(f.url + "/api/board"), f.name + ": the board");
    if (!r.ok) throw new Error(f.name + ": the board answers " + r.status);
    f.now = new Date((await r.json()).now);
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
              await page.screenshot({ path: path.join(dir, base + ".png"), fullPage: true, timeout: WAIT });
              shots++;
              console.log("shot " + base + ".png");

              if (f.card) {
                label += " card " + f.card;
                const card = answerOf(page, "/api/cards/" + f.card);
                await page.evaluate((id) => { location.hash = "card-" + id; }, f.card);
                await within(card, label + ": the card's answer");
                await frames(page, label + ": the card drawn");
                if (await offline(page)) say("the page shows itself offline: drawing the card failed");
                await page.screenshot({ path: path.join(dir, base + "-card.png"), timeout: WAIT });
                shots++;
                console.log("shot " + base + "-card.png");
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
  if (failures.length) {
    const said = report(shots, began);
    console.error(failures.length + " failures; " + said);
    process.exit(1);
  }
  console.log(report(shots, began));
}

main().catch((e) => {
  console.error(e.message || e);
  process.exit(1);
});
