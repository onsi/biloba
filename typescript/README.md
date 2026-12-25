# Biloba for TypeScript

A TypeScript client for [Biloba](https://onsi.github.io/biloba/) that lets a `vitest` suite drive Chrome through Biloba.

**This is pre-1.0.** Its API will continue to shift before 1.0. Install it from npm:

```bash
npm install -D vitest biloba
```

This pulls in `biloba` plus one small per-platform package that carries the `bilobad` daemon binary — `biloba-darwin-arm64`, `biloba-darwin-x64`, `biloba-linux-x64`, `biloba-linux-arm64`, or `biloba-win32-x64`, whichever matches the install machine. No Go toolchain required, no install scripts. macOS and Linux on x64/arm64 and Windows on x64 are supported. Elsewhere, Windows on arm64 included, the daemon-resolution error points at building `bilobad` from source and `BILOBA_DAEMON_EXECUTABLE`.

Then, once per Chrome version:

```bash
npx biloba install-chrome
```

This downloads Chrome for Testing's current Stable `chrome-headless-shell` into a per-user cache and prints the resolved path — a no-op once that version is already cached.

## Claude Code skills

The repository ships a dedicated Claude Code plugin for this client:

```text
/plugin marketplace add onsi/biloba
/plugin install biloba-vitest@biloba
```

The former `biloba@biloba` plugin has been removed; it only ever carried the Go client skills. If you still have it installed, uninstall it and install `biloba-vitest@biloba` instead.

## The short version

Each `vitest` worker process spawns a small Go daemon (`bilobad`) and talks to it over framed JSON on stdin/stdout.  Every daemon attaches to a shared Chrome:

```
vitest worker 1  ──▶  bilobad  ──┐
vitest worker 2  ──▶  bilobad  ──┼──▶  a shared Chrome
vitest worker 3  ──▶  bilobad  ──┘
```

A big run (more than four workers, on a machine with more than eight cores) gets a few shared Chromes (one per four workers, at most one per eight cores; a headful run gets one), and `connect({chromeConnection})` deals the workers out to them by Vitest worker number.  `chromeInstances` on `startSharedBrowser`, or `BILOBA_CHROME_INSTANCES` (which wins), sets the count.

Polling happens on the daemon.  An assertion with a 1s timeout and a 5ms interval is *one* request, not two hundred - the retry loop runs next to Chrome and answers once with the outcome and the trajectory it took.

Actions poll by default. Pass `{immediate: true}` to try exactly once and fail fast; it is shorthand for `{mode: "immediate"}`.

```ts
const browser = await connect({chromeWsUrl});
const session = await browser.openSession();

await session.navigate("http://localhost:8080");
await session.getByTestId("name").setValue("Ada");
await session.getByRole("button", {name: "Increment"}).click();
await session.xpath("//h1[text()='Dashboard']").expectVisible();
await session.locator("#count").expectText("1");

// narrow a role, text, or label locator by attribute; notHasAttribute drops the matches instead
await session.getByRole("link").filter({hasAttribute: {name: "target", value: "_blank"}}).click();

// a <select> by its visible label: optionLabel() picks, expectSelectedLabel() / selectedLabel() read it back
await session.locator("#model").selectOption(optionLabel("Sonnet"));
await session.locator("#model").expectSelectedLabel("Sonnet");
const picked = await session.locator("#team").selectedLabel();   // string[] for <select multiple>; currentSelectedLabels() snapshots every match

// keep the shown copy of something a page renders twice: visible by the test expectVisible() applies
await session.getByText("Save").filter({visible: true}).click();   // {visible: false} keeps the others

// geometry across several elements, read in one atomic snippet; allMatches() expands a slot into every match
const [a, b, c] = await session.boundingBoxes(["#col-1", "#col-2", "#col-3"]);
const [rail, ...tabs] = await session.boundingBoxes(["#rail", allMatches("#tabs button")]);
await session.expectBoundingBoxes(["#col-1", "#col-2"], equalTo(expected));
// allowNone lets a slot match nothing; skipZeroSize drops matches with zero width or height
const frames = await session.boundingBoxes([allMatches(".frame", {allowNone: true, skipZeroSize: true})]);
// allowZeroSize() reads a zero-size box (a width:0 separator) instead of waiting for it to lay out; box reads only
const grip = await session.getByTestId("pin-grip").allowZeroSize().boundingBox();
// two elements agree on computed style: a name, a list, or {here, there} for a different property on each side
await session.locator("#title").expectSameComputedStyleAs("#subtitle", ["font-family", {here: "--sc", there: "--c"}]);

// a pseudo-element: pseudoElement() is for computed style only (computedStyle, expectComputedStyle, expectComputedColor,
// expectSameComputedStyleAs); every other method on it is rejected at once with INVALID_ARGUMENT
await session.locator("#card").pseudoElement("::before").expectComputedColor("color", "var(--accent)");

// scrolling, always instant (whatever CSS scroll-behavior says) and without waiting for the scroll event;
// an axis scrollTo() is not given is left alone, and "html" is the page
await session.locator("#row").scrollIntoView({block: "center"});
await session.locator(".scroller").scrollTo({top: "max"});
await session.locator(".scroller").scrollBy({top: -150});

// realistic().setValue() on a radio is one trusted click (none if it is already selected); a covered radio
// is refused rather than clicked through, and a <select> is still set in the page
await session.locator("#size input").realistic().setValue("large");
```

A locator belongs to the session that made it.  Every method that takes a second locator (`within`, `and`, `dragTo`, the geometry comparisons, the `has` of `waitForTab`) rejects one from another session with `INVALID_ARGUMENT`; a plain string is fine.

Cross-origin iframes—including same-site frames served from a different port—are first-class frame sessions:

```ts
const frame = await session.waitForFrame({url: /child-form/});
await frame.locator('input[name="email"]').setValue("ada@example.com");
await frame.locator('button[type="submit"]').click();
await frame.locator("#success").expectVisible();
```

`frame.evaluate()` runs in that frame's normal JavaScript environment, so it can read and update globals created by the frame's own scripts.

A frame handle is a document, not a tab: navigation, `prepare()`, emulation, cookies, dialogs, and network interception belong to the owning session and fail with `INVALID_ARGUMENT` on a frame.

Same-origin iframe and open-shadow-root piercing continues to use the `>>>` selector combinator.

## WebGL in headless Chrome

Headless Chrome 159+ has no WebGL without `--enable-unsafe-swiftshader` (except on Windows, which has a software renderer of its own), so Biloba passes it by default in both headless modes; `chromeSwiftShader: false` turns it off, and `chromeGPU: true` opts in to hardware WebGL (about 1.3 ms vs 19.7 ms per frame on a heavy shader, on one M1 Max) - its output differs from SwiftShader's and between GPUs, so `expectScreenshot` baselines recorded with it will not match machines without it. `startSharedBrowser` prints the Chrome it picked once per run, and failure output names it in one line. See the [docs](https://onsi.github.io/biloba/vitest.html).

## Read this instead

The narrative documentation lives with the rest of Biloba's docs:
**[Biloba from TypeScript](https://onsi.github.io/biloba/vitest.html)** — setup and shared-browser topology; launch modes; selectors; DOM, input, geometry, tabs, cookies, storage, dialogs, downloads, and network APIs; screenshots and visual assertions; diagnostics; and structured failures.

The client uses TypeScript-native async actions, `expect*` assertions, typed results, and Vitest hooks for failure and progress capture.

## Working in this directory

The daemon has to be built first; the `make` targets in the repository root do that for you and point `BILOBA_DAEMON_EXECUTABLE` at it.

```bash
make driver-test     # TypeScript unit tests + the Go driver packages
make driver-parity   # the shared Go/TypeScript behavior contract, against a real Chrome
make driver-e2e      # the real topology: three worker processes, one bilobad each, two shared Chromes
```

Within this directory, `pnpm test`, `pnpm typecheck`, and `pnpm build` cover the unit-test loop.  `src/generated/protocol.ts` is generated from the Go protocol definition — run `go generate ./protocol` from the repository root after changing the wire structs, rather than editing it.
