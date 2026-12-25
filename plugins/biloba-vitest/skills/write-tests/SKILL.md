---
name: write-tests
description: Author Biloba browser tests in TypeScript/Vitest — sessions, tabs, frames, CSS/semantic/XPath locators, polling actions and assertions, realistic input, cookies/storage, dialogs/downloads/network, time-dependent UI with the page clock (installClock + pauseAt/runFor/fastForward), screenshots, and structured failures. Use when writing or reviewing tests against biloba. For wiring the daemon and shared Chrome, use biloba-vitest:setup.
---

# Writing Biloba Vitest tests

Assume the suite is wired with `biloba-vitest:setup` and apply the topology in `biloba-vitest:overview`. Visual assertions → `biloba-vitest:visual-assertions`. Failures → `biloba-vitest:debug-failures`. Flakes → `biloba-vitest:flaky-tests`. Docs: <https://onsi.github.io/biloba/vitest.html>.

**Pre-1.0.** The `biloba` package is published in lockstep with the Go release and its API will continue to shift before 1.0.

## 1. The topology — know this before writing anything

Chrome DevTools plumbing lives in Go, so TypeScript does not reimplement it. Each vitest worker spawns a Go daemon (`bilobad`) and speaks framed JSON over its stdio. All daemons share a Chrome (a big run gets a few, each shared by several workers; every worker's session is isolated either way → `biloba-vitest:setup`).

```
vitest worker 1  ──▶  bilobad  ──┐
vitest worker 2  ──▶  bilobad  ──┼──▶  a shared Chrome
vitest worker 3  ──▶  bilobad  ──┘
```

**Polling runs on the daemon, not in your test.** `expectText("ready", {timeoutMs: 1000, intervalMs: 5})` is **one** request — the retry loop runs next to Chrome and answers once with the outcome plus the trajectory it took.

- Never write a client-side retry loop (`await expect.poll(...)` around a Biloba assertion, `waitFor`, a `for` loop with sleeps). You are re-polling a poll; the failure you get is the inner one, and you pay a round trip per attempt.
- The default mode is `"eventually"`. Use `{mode: "immediate"}` for one attempt or `{mode: "consistently"}` to require the condition to remain true for the timeout. On actions, `{immediate: true}` is shorthand for `{mode: "immediate"}`.
- Tune with `{timeoutMs, intervalMs, signal, mode}` on actions and assertions.

## 2. Sessions and tabs

Wiring (install, `npx biloba install-chrome`, global setup, launch options) → `biloba-vitest:setup`. Each test file holds one daemon and one reusable root session:

```ts
import {inject} from "vitest";
import {connect, type Browser, type Session} from "biloba";

let browser: Browser;
let session: Session;

beforeAll(async () => {
  browser = await connect({chromeConnection: inject("chromeConnection")});
  session = await browser.openSession();
});
beforeEach(async () => { await session.prepare(); });
afterAll(async () => { await browser.close(); });
```

- A root `Session` has its own browser context, so cookies and storage are isolated. `session.prepare()` resets it cheaply — call it between tests rather than opening a new session.
- `await session.newTab()` opens a sibling tab in the same context. Use `tabs()`/`spawnedTabs()` for snapshots and `findTab()`/`waitForTab()` for popup workflows.
- Emulation lives on the session and `prepare()` clears it: `setDeviceMetrics({width, height, deviceScaleFactor?, mobile?, touch?, landscape?})`, `setUserAgent(ua)` (both `navigator.userAgent` and the `User-Agent` header), `setMedia({type?, colorScheme?, reducedMotion?})`, `setLocale()`, `setTimezone()`, `setGeolocation()`, `setPermissions(origin, {camera: "granted"})` (the names `navigator.permissions.query` takes: `"camera"`, `"microphone"`, `"clipboard-read"`, ...), each with a `clear...()` (`resetPermissions()`).
- `frames()` snapshots cross-origin iframe documents and `waitForFrame({url, title, has})` polls for one. It covers nested OOPIFs and same-site cross-origin frames (for example, two localhost ports) through CDP frame scoping. Use the returned session for locators, trusted/fast actions, uploads, assertions, and JavaScript evaluation; `frame.evaluate()` can read globals created by the frame's own scripts. Use `>>>` for same-origin iframe or open-shadow piercing; `filter()`, `nth()` and `pseudoElement()` on a `>>>` locator apply to what it pierced to; `and`/`or` combine pierced elements, and a `within`/`notWithin` scope or `filter({has})` element holds what is inside its shadow root or iframe. Removal, iframe/parent navigation, or replacement makes the old handle fail with `TARGET_NOT_FOUND`; closing a non-owning frame leaves independently acquired nested handles live, while owner `prepare()`/`close()` invalidates them with `DRIVER_CLOSED`.
- Time is per session too: `installClock(t0)` fakes the page's timers and `Date` so a test moves time instead of waiting for it (§8); `prepare()` removes it.
- A frame handle is a document, not a tab: `navigate()`, `prepare()`, `addInitScript()`, `setWindowSize()`, emulation, the page clock, `setCookies()`/`clearCookies()`, request stubbing/holding, network state, and `handleDialogs()` fail on it with `INVALID_ARGUMENT` — call them on the owning session. Dialogs from any frame arrive on the owning tab; the frame handle records its own console messages, page errors, and requests. `frame.captureScreenshot()` captures the frame's viewport; an out-of-process frame can't be screenshotted directly, so capture its `iframe` element from the owning session.

## 3. Locators

Lazy; building one talks to nobody.

| Call | Selects |
|---|---|
| `session.locator("#content")` | CSS |
| `session.getByTestId("name")` | `[data-testid="name"]` |
| `session.getByText("Save", {exact: true})` | by text content |
| `session.getByRole("button", {name: "Increment"})` | by ARIA role, optionally accessible name |
| `session.getByLabel("Email")` | associated label |
| `session.getByPlaceholder("Search")` | placeholder |
| `session.getByAltText("Profile")` | image alt text |
| `session.getByTitle("Close")` | title |
| `session.xpath("//button[@name='save']")` | raw XPath |
| `.first()` | narrow to the first match |
| `.filter({hasText, notHasText, has, notHas})` | narrow by visible text or a descendant locator |
| `.filter({visible})` | `visible: true` keeps the visible elements (expectVisible's test), `false` the others: the shown one among hidden copies. Visible is `offsetWidth > 0 \|\| offsetHeight > 0 \|\| offsetParent != null`: `display: none` is hidden; a zero-size element still in the layout, `visibility: hidden`, and transparent ones count as visible |
| `.allowZeroSize()` | a box read (`boundingBox`, a `boundingBoxes` slot, either side of the pairwise and offset reads, `expectInViewport`) reports the box as it stands, even 0×h or 0×0, instead of waiting for layout; every other method rejects it at once (`INVALID_ARGUMENT`). Without it, an element present but not laid out never satisfies a geometry assertion, negated or not: the retry reason names it. It is for elements laid out with zero size, not for ones with no box at all (`display: none`/`contents`, which the reason names without suggesting it): assert on a child or use `within`/`expectExists` instead |
| `.pseudoElement("::before")` | point the locator at a pseudo-element of the element it resolves; only `computedStyle`, `computedStyleNumber`, `expectComputedStyle`, `expectComputedStyleNumber`, `expectComputedColor` and either side of `expectSameComputedStyleAs` accept it, every other method rejects it at once (`INVALID_ARGUMENT`), wherever it appears (a `dragTo` target, a mask, `setUploadFiles`, `waitForFrame({has})`), as it does a malformed CSS selector or XPath. The name must start with `::`; `card.pseudoElement("::after").expectSameComputedStyleAs("#card", "color")` |
| `.filter({hasAttribute, notHasAttribute})` | narrow by attribute: a name string (present, any value) or `{name, value}` (exact value; `notHasAttribute` also keeps elements without it) |

Prefer `getByRole`/`getByTestId` over brittle styling classes.

A locator belongs to the session that made it: every method or composition that takes a second locator (`and`, `or`, `within`, `notWithin`, `filter({has, notHas})`, `dragTo`, `scrollIntoView({within})`, the geometry and `expectSameComputedStyleAs` comparisons, `boundingBoxes`, `pointer.moveToElement`, the `has` of `waitForTab`/`waitForFrame`) rejects one from another session with `INVALID_ARGUMENT` before sending anything. A plain string is fine.

The XPath DSL is client-side. Build the expression, then bind it to the session:

```ts
import {relativeXPath, xpath} from "biloba";

const save = xpath("button").withClass("primary").withText("Save");
await session.xpath(save).click();

const list = xpath("ul").withChildMatching(relativeXPath("li").withText("Francais"));
await session.xpath(list).expectVisible();
```

The builder includes attribute/text predicates, boolean predicates (`xPredicate()`), tree and sibling axes, and XPath's one-based `first()`/`nth(position)`/`last()`. Locator `.nth(index)` is zero-based after binding.

## 4. Actions and assertions

```ts
await session.getByTestId("name").setValue("Ada");
await session.getByRole("button", {name: "Increment"}).click();

await session.locator("#count").expectText("1");            // {exact?: boolean}
await session.locator("#spinner").expectCount(0);
await session.getByTestId("name").expectValue("Ada");
await session.locator("a.home").expectAttribute("href", "/"); // {exact?: boolean}
await session.getByRole("heading", {name: "Dashboard"}).expectVisible();
```

A `<select>`: `selectOption("value")` or `selectOption(optionLabel("Sonnet"))` sets it (one choice; a `<select multiple>` takes `setValue(["data", optionLabel("Captain Picard")])`); `expectValue(...)`/`value()` read the chosen option's `value`, and `expectSelectedLabel(...)`/`selectedLabel()` its visible label (a string, or `string[]` in document order for `<select multiple>`; `currentSelectedLabels()` snapshots every match). The label reads fail on anything that is not a `<select>`. A label names one option, so options that share a value (even an empty one) are told apart.

```ts
await session.locator("#model").selectOption(optionLabel("Sonnet"));
await session.locator("#model").expectSelectedLabel("Sonnet");
await session.locator("#team").setValue(["data", optionLabel("Captain Picard")]);   // multiple
await session.locator("#team").expectSelectedLabel(["Captain Picard", "Data"]);
```

Page-level, so they live on the session:

```ts
await session.expectUrl("/dashboard", {pathname: true});     // {exact?, pathname?}
await session.expectEvaluation("window.app.ready", true);
await session.blurFocused();                                  // blur whatever holds focus; a no-op when nothing does
await session.expectNothingFocused();                         // activeElement is null or <body>; observed names what has focus
```

Don't write `session.evaluate("document.activeElement?.blur()")` or a hand-rolled `activeElement === document.body` poll: `blurFocused()` and `expectNothingFocused()` do it (a focused `<iframe>` is blurred from the parent and counts as something; on a frame handle both use the frame's document). `blurFocused()` does not wait for focus to be gone, so assert the page's own reaction to the blur, or follow it with `expectNothingFocused()` when the focus itself is the point.

Geometry across three or more elements is on the session too: `session.boundingBoxes([a, b, c])` reads every locator's box in one atomic snippet (polling until all are laid out) and `session.expectBoundingBoxes([a, b, c], expected)` polls the `Box[]`. A slot wrapped in `allMatches(locator)` (from `biloba`) expands into every match's box, in document order: `session.boundingBoxes(["#rail", allMatches("#tabs button")])`. `allMatches(locator, {allowNone: true})` lets the slot match nothing (no boxes); `{skipZeroSize: true}` drops zero-width or zero-height matches (`display:none`, folded); a `skipZeroSize` slot left with nothing keeps polling unless `allowNone` is set too. Don't compose it from separate `boundingBox()` reads, which can each see a different layout. Likewise `locator.expectSameComputedStyleAs(other, ["font-size", "padding-top"])` reads both elements' styles in one snippet (trimmed, compared as strings) instead of comparing two `computedStyle()` reads; an entry `{here: "--sc", there: "--c"}` reads a different property on each side.

Scrolling: `scrollIntoView({block, inline})` takes the DOM's `"start" | "center" | "end" | "nearest"` (native, so every scrollable ancestor scrolls; with `within` it aligns against that one container on both axes; an alignment plus `topOffset` is `INVALID_ARGUMENT`). To write a scroll position use `scrollTo({top, left})` (an axis left out is untouched; `"max"` = the end) and `scrollBy({top, left})` rather than `scrollTop +=` in `evaluate()`. All of them are instant whatever the CSS `scroll-behavior`, and resolve without waiting for the page's `scroll` event, so wait for what its handler does. `locator("html")` is the page (`window.scrollTo`).

```ts
await session.locator("#row").scrollIntoView({block: "center"});
await session.locator(".scroller").scrollTo({top: 400});
await session.locator(".picker__list").scrollTo({top: "max"});
await session.locator(".scroller").scrollBy({top: -150});
```

Assertions resolve to an `AssertionResult`: `observed`, `attemptCount`, `trajectory`, `rpcRequestCount`, `rpcResponseCount`, `elapsedMs`.

Opt into browser-faithful CDP input when realism matters:

```ts
await session.getByRole("button", {name: "Pay"}).realistic().click();
await session.getByTestId("card-number").realistic().setValue("4242");
await session.getByTestId("card-number").realistic().type(" 4242");
await session.getByTestId("card").realistic().dragTo(session.getByTestId("column"));
await session.getByTestId("menu").realistic().hover();
```

The realistic track also covers click variants, tap, and wheel input. Realistic `setValue()` types into text inputs and clicks checkboxes and radios (a covered checkbox or radio is refused, including by a page overlay over a same-origin `>>>` iframe; a click or tap with `position` is checked at that point, not the center; the pointer moves onto the target and Biloba looks at it again before pressing (a checkbox/radio the page's `pointerenter` handler set is left alone; a target it moved or covered is retried, `retryReason` "the page changed the target when the pointer moved onto it"); a click through a scaled same-origin `>>>` iframe lands on the right control, and a rotated or skewed one is refused; a refused attempt's `retryReason` in the failure's `trajectory` says why, naming what was at the point). A text input types a string as is, a number as its digits, a boolean as `true`/`false`, and `null` as nothing; `optionLabel` outside a `<select>`, or a non-boolean for a checkbox, fails at once with `INVALID_ARGUMENT` (fast or realistic); a `<select>` is set in the page, since a native picker can't be driven by a pointer. A realistic `dragTo()` measures both endpoints at one scroll position and fails, naming both, when no position shows them together (widen the window with `setWindowSize` or drag to a nearer target). On **Windows** a realistic `middleClick()` on anything that scrolls, the page included, starts Chrome's autoscroll as it does for a user: `mousedown`/`mouseup` but no `auxclick`, unless it is a link or the page prevents the `mousedown`; the next realistic click only ends the autoscroll. The fast default keeps find-and-act atomic in the page runtime.

`locator.type(keys, {modifiers})` and `session.sendKeys(keys, {modifiers})` send real key events (`Keys.Enter` and the other named keys come from `biloba`). A key sent with `"Control"`, `"Alt"`, or `"Meta"` held is a shortcut: `keydown`/`keyup` fire with the flag set, but there is no `keypress` and no text is typed, so `type("a", {modifiers: ["Meta"]})` leaves an input's value alone. `"Shift"` alone still types. To type a character Option makes on macOS, send the character itself.

For a gesture of your own (a pen stroke, a slider scrubbed while recording), drive a real pointer one event at a time:

```ts
const pen = session.pointer({type: "pen"});           // default type: "mouse"
await pen.moveToElement("#canvas", {position: {x: 10, y: 10}});
await pen.down();
for (let x = 20; x <= 200; x += 10) await pen.moveTo(x, 40);
await pen.up();
```

- `moveTo(x, y)`, `down()`, and `up()` dispatch at once — one round trip, no scroll, no stability wait, no polling; they take only `{signal}`. `moveToElement(target, {position, timeoutMs, ...})` is the one call that polls (until the element exists and is visible); it never scrolls, so a point outside the viewport fails — `scrollIntoView()` first.
- The pointer remembers its position (starting at 0, 0) and button: moves while pressed carry `buttons: 1`; a pen reports pressure 0.5 while down. `down()` twice or `up()` while released is `INVALID_ARGUMENT`. On a frame handle, coordinates are in the frame's viewport.
- `prepare()` releases a pointer left pressed and returns it to (0, 0); closing a frame handle releases its pointers.

## 5. Navigation

```ts
await session.navigate("http://localhost:8080/search?q=foo");        // asserts HTTP 200
await session.navigateWithStatus("http://localhost:8080/nope", 404); // asserts 404
```

`navigate`'s 200 check is an assertion, not a transport rule — an unexpected error page is usually a broken fixture, and letting it through fails confusingly three lines later. Use `navigateWithStatus` when the 4xx/5xx page *is* the page under test. A mismatch is code `NAVIGATION`.

## 6. evaluate

```ts
const title = await session.evaluate<string>("document.title");     // reads an expression
const sum   = await session.evaluate<number>("(a, b) => a + b", [40, 2]); // calls a function
const now   = await session.evaluate<number>("() => Date.now()", []);     // still calls it
```

The **presence** of the args array means "call this", not its length. `[]` calls; omitting it reads. Pass values through the array; don't interpolate them into the source.

Cookies accept a `Date` for expiry:

```ts
await session.setCookies([{name: "session", value: "abc123", path: "/"}]);
```

## 7. Dialogs, downloads, and network

```ts
await session.expectRequest(endsWith("/orders"), {method: "POST"});

const stub = await session.stubRequest(endsWith("/feature-flags"), {
  status: 200,
  body: new TextEncoder().encode('{"available":true}'),
});

const hold = await session.holdResponse(endsWith("/inventory"));
try {
  await session.getByRole("button", {name: "Refresh"}).click();
  await hold.await();
} finally {
  await hold.release();
}
```

Always release a hold. Network handlers are first-match-wins, so assert `count()` or inspect `stats()` when the registration itself is part of the test.

Use `requests()`/`responses()` for history and `waitForRequest()` for an atomic winning observation. A request carries its outcome - `status` (0 until the response arrives) and `failure` (`""` unless it failed) - and the request query filters on both: `waitForRequest({url: endsWith("/orders"), status: 201})`, `requests({failed: true})`. `stubRequest()`, `abortRequest()`, `modifyRequest()`, `modifyResponse()`, and `routeResponse()` return first-match-wins handlers with `count()`, `stats()`, and `remove()`. Network-state methods cover cache, offline mode, latency, throughput, and connection type.

`routeResponse()` starts its callback timeout after the body is read. The body has a separate timeout of five seconds, or `timeoutMs` if longer. When Chrome refuses to provide a body (for example, on a redirect), Biloba continues the response without calling the callback and records the error in `stats()`.

`modifyResponse()` patches the response: what you leave out is inherited from the original. `routeResponse()` *replaces* it - an unset status means 200, and unset headers or body mean none - so hand back anything you want kept, including headers you read off the intercepted response.

```ts
const handler = await session.handleDialogs("prompt", {message: "Name?", promptText: "Ada"});
const download = await session.expectDownload({filename: endsWith(".csv")});
const bytes = await download.content();
await handler.remove();
```

Dialog history includes safely auto-handled dialogs and warnings. Download snapshots preserve active, complete, and cancelled state; content is bounded binary data.

## 8. Time-dependent UI: the page clock

Don't wait real seconds for a timer, and don't race one. Install the page clock before `navigate()`, pause it, and move time yourself:

```ts
const t0 = new Date("2024-02-02T08:00:00Z");
const clock = await session.installClock(t0);   // times: a Date or epoch ms; durations: ms
await clock.pauseAt(t0);
await session.navigate(`${baseUrl}/checkout`);
await session.locator("#hold-timer").expectText("10:00");

await clock.runFor(9 * 60_000);                  // every timer and frame that falls due, in order
await session.locator("#hold-timer").expectText("1:00");
await clock.fastForward(3_600_000);              // like waking a laptop: each due timer fires once
await session.locator("#hold-expired").expectVisible();
```

- Biloba itself stays on real time, so **polling never moves a paused clock**: `expectText("9")` on a countdown with the clock paused times out, and the failure ends with `This tab's page clock is paused at <t>; timers and animation frames won't run until you call runFor, fastForward, or resume.` Advance first, then assert.
- `runFor(ms, {timeoutMs})` gives up after 10s of real time by default (`TIMEOUT`, saying how far it got); a page that keeps scheduling work makes a long `runFor` slow — raise `timeoutMs` or `fastForward` instead.
- `setFixedTime(t)` pins `Date` while timers run; `setSystemTime(t)` moves the time without firing timers; `resume()` lets it flow again. `session.clock()` returns the installed clock (its methods fail with `INVALID_ARGUMENT` without one).
- Installed after `navigate()`, the clock misses timers the page already scheduled. CSS animations and transitions aren't on the clock (the screenshot freeze handles those); out-of-process frames (full Chrome's cross-site iframes) and other tabs run on real time. One clock per tab; frame handles refuse it.

## 9. Screenshots and visual assertions

`captureScreenshot()` returns bounded `Uint8Array` data by default or a daemon-owned path with `{output: "path", name}`. It works on a session or locator. A capture takes the page as it is, animations included; `frozen: true` freezes it the way `expectScreenshot()` does, and `hideCaret: true` hides only the caret. `viewport: true` captures what is on screen without resizing the viewport (a locator must be entirely in view), and `clip: {x, y, width, height}` captures a region of the viewport (page captures only; outside the viewport is `INVALID_ARGUMENT`).

`expectScreenshot(name, options)` supports masks, pixel and channel tolerances, automatic animation freezing, animated opt-out, light/dark schemes, baseline update mode, diff artifacts, and structured diagnosis.

```ts
await session.getByTestId("chart").expectScreenshot("revenue-chart", {
  mask: [session.getByTestId("timestamp")],
  colorSchemes: ["light", "dark"],
}); // a mismatch throws; nothing to assert on the result
```

Record what Chrome draws with a screencast:

```ts
const recording = await session.startScreencast({format: "jpeg", quality: 92}); // png, maxWidth, maxHeight, everyNthFrame
// ... drive the page ...
const frames = await recording.stop(); // [{data, timestamp, deviceWidth, deviceHeight, pageScaleFactor, scrollOffsetX, scrollOffsetY, offsetTop}]
```

- `stop()` waits for Chrome, so no frame arrives after it; frames are sorted by `timestamp` (epoch ms when Chrome expects to display the frame, comparable with `Date.now()` on Chrome's machine; from Chrome 156 about one frame after it was drawn, so the last one can postdate `stop()` resolving); calling it again returns the same frames.
- One recording per tab at a time; frame handles refuse with `INVALID_ARGUMENT`. `prepare()`/`close()` stop and **discard** a running recording — stop it inside the test to keep the frames.
- Chrome sends frames only when the page changes; it can also redraw and resend an unchanged page, for example when another worker disconnects from the shared Chrome, so compare images rather than counting frames. For timing you rely on, record in `chrome-headless-shell`: full Chrome can deliver frames late, out of order, and with gaps under load.

## 10. Failures and diagnostics

Everything rejects with a `BilobaError` carrying `code`, `locator`, `expected`, `observed`, `trajectory`, `domOutline`, `screenshotPath`, `diagnostics`, `visual`, `artifactPaths`, and `daemonDetail` as applicable. Narrow on `code`: `NAVIGATION` and the crash codes (`PAGE_CRASHED`, `BROWSER_GONE`, `DRIVER_CLOSED`) mean something specific that waiting will not fix.

`trajectory` records every polling attempt, what it observed, and why it retried. Read it before widening a timeout: a flat line is a product bug, while a monotone approach suggests latency.

The full code table, `installBilobaVitestHooks`, `session.captureDiagnostics()`, and the console/warning streams → `biloba-vitest:debug-failures`.
