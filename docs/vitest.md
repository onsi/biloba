---
layout: default
title: Biloba for Vitest
---
{% raw  %}
# Biloba for Vitest

Biloba's TypeScript client lets a `vitest` suite drive Biloba browser automation through a worker-local daemon and a shared Chrome.

Biloba's [main documentation](./) is written for its Go client, but much of the thinking behind it carries over to this one.  In particular, [Nurturing Maintainable Suites](./#nurturing-maintainable-suites) covers flake hunts and keeping track of a suite's performance.  The ideas apply to a Vitest suite too, and the `biloba-vitest:flake-hunt` skill has a Vitest version of the scripts.

> **Status: pre-1.0.** The `biloba` package has an API that will continue to shift before 1.0.
> See the [support policy](./#support-policy). What follows describes what works today.

### Claude Code skills

Biloba ships a dedicated TypeScript/Vitest plugin for Claude Code. The Biloba repository doubles as its marketplace:

```
/plugin marketplace add onsi/biloba
/plugin install biloba-vitest@biloba
```

The former `biloba@biloba` plugin has been removed; it only ever carried the Go client skills. If you still have it installed, uninstall it and install `biloba-vitest@biloba` instead.

The installed `biloba-vitest:*` skills activate automatically and can also be invoked explicitly:

| Skill | What it covers |
|---|---|
| `biloba-vitest:overview` | The daemon, shared-Chrome, session, and polling mental model. |
| `biloba-vitest:setup` | Vitest global setup, worker daemons, reusable sessions, and launch modes. |
| `biloba-vitest:write-tests` | Locators, actions, assertions, tabs, frames, network control, and realistic input. |
| `biloba-vitest:visual-assertions` | Screenshot baselines, masks, tolerances, color schemes, and diagnosis. |
| `biloba-vitest:debug-failures` | Structured errors, trajectories, artifacts, console output, and crash codes. |
| `biloba-vitest:flaky-tests` | Redundant polling, order dependence, lifecycle leakage, and latent races. |
| `biloba-vitest:flake-hunt` | Running the suite many times to measure each test's failure rate, reading the JSON reports, and keeping a performance record. |

### Why there's a daemon

Biloba's performance model is parallelization: a shared Chrome, with each parallel process driving its own isolated tab. Vitest workers are Node processes while Biloba's Chrome DevTools Protocol plumbing lives in the `bilobad` executable. Each worker therefore spawns its own daemon and talks to it over a framed JSON protocol on stdin/stdout. Every daemon attaches to the shared Chrome:

```
vitest worker 1  ──▶  bilobad  ──┐
vitest worker 2  ──▶  bilobad  ──┼──▶  a shared Chrome
vitest worker 3  ──▶  bilobad  ──┘
```

Creating isolated tabs is much cheaper than creating browsers; the daemon preserves that advantage across worker processes.  A run with many more workers gets a few shared Chromes, each serving several workers (see [Running several Chrome instances](#running-several-chrome-instances)).

This has a consequence worth internalizing early: **polling happens on the daemon, not in your test.**  When you write `expectText("ready", {timeoutMs: 1000})`, that is *one* request.  The daemon runs the whole retry loop in-process, next to Chrome, and answers once with the outcome and the trajectory it took to get there.  You are not paying a round trip per attempt, which is what makes a 5ms polling interval a reasonable thing to ask for.

### Getting set up

```bash
npm install -D vitest biloba
```

This pulls in `biloba` plus exactly one platform package - `biloba-darwin-arm64`, `biloba-darwin-x64`, `biloba-linux-x64`, `biloba-linux-arm64`, or `biloba-win32-x64` - chosen by npm for the machine running the install. That package carries the `bilobad` daemon binary (a few MB, no install scripts). The supported platforms are macOS and Linux on x64 and arm64, and Windows on x64. On any other, Windows on arm64 included, `biloba` has nothing to resolve, and the error names the fallback, `go install github.com/onsi/biloba/cmd/bilobad@vX.Y.Z` plus `BILOBA_DAEMON_EXECUTABLE`.

Then, once per Chrome version, fetch the browser build the daemon drives:

```bash
npx biloba install-chrome
```

This runs `bilobad install-chrome`, which downloads Chrome for Testing's current Stable `chrome-headless-shell` into a per-user cache (`~/Library/Caches/biloba/…` on macOS, `~/.cache/biloba/…` on Linux, `%LocalAppData%\biloba\…` on Windows) and prints the path it resolved to. Re-running it is a no-op once that version is already cached. Biloba never downloads Chrome on its own outside this command - `autoInstall: true` on `startSharedBrowser`/`connect` is the explicit opt-in for that - so run it once locally and again in CI (see below).

Chrome lookup, in order: an explicit `chromePath`, `BILOBA_CHROME_HEADLESS_SHELL`, `chrome-headless-shell` on `PATH`, then the newest build cached across the puppeteer and Biloba caches. When none of those find anything, the error names `npx biloba install-chrome`.

`mode: "headless"` and `mode: "headful"` launch a full Chrome instead, found in this order: an explicit `chromePath`, the `BILOBA_CHROME` environment variable (a path to the binary: a bare name is not looked up on `PATH`, and a value that doesn't name an existing file is ignored, like `BILOBA_CHROME_HEADLESS_SHELL`), then the usual install locations and `PATH` names for your OS. The Go client's `HighFidelityHeadless()` uses the same search, so the same `BILOBA_CHROME` selects the same binary in both.

Linux on arm64 (including Docker on Apple silicon) is a partial case: `bilobad` installs and runs there, but Chrome for Testing does not publish a `chrome-headless-shell` build for that platform, so `install-chrome` can't help. Install your distro's Chromium package instead and point a full-Chrome launch at it:

```ts
await startSharedBrowser({mode: "headless", chromePath: "/usr/bin/chromium"});
```

The path varies by distro - check where your package manager put it. On Debian-based images, including the official `node` images, `apt-get install -y chromium` puts it at `/usr/bin/chromium`. Ubuntu's `chromium` package installs a snap, which doesn't run inside a container.

`biloba` supports Vitest 3, 4, and 5 (peer range `>=3 <6`). Vitest 5 requires Node 22.12 or later; `biloba` itself needs Node 20 or later. If you're on an older config with `poolOptions`/`minWorkers`, note those were removed in Vitest 4 - use top-level `maxWorkers`/`isolate` instead.

Wire the vitest config:

```ts
// vitest.config.ts
import {defineConfig} from "vitest/config";
export default defineConfig({
  test: {
    globalSetup: ["./test/global-setup.ts"],
    pool: "forks",
    testTimeout: 30_000,
    hookTimeout: 30_000,
  },
});
```

Start the shared Chrome for the whole run in vitest's global setup, and hand its connection to the workers:

```ts
// test/global-setup.ts
import {startSharedBrowser, type SharedBrowserConnection, type SharedBrowserProcess} from "biloba";
import type {TestProject} from "vitest/node";

declare module "vitest" {
  export interface ProvidedContext {
    chromeConnection: SharedBrowserConnection;
  }
}

let browser: SharedBrowserProcess | undefined;

export async function setup(project: TestProject): Promise<void> {
  browser = await startSharedBrowser({mode: "headless-shell"});
  project.provide("chromeConnection", browser.connection);
}

export async function teardown(): Promise<void> {
  await browser?.stop();
}
```

`stop()` ends Chrome and removes its temporary profile directory.  If Vitest's main process exits, or is killed, before `teardown` runs, the daemon notices and does both itself.

The `declare module "vitest"` block augments Vitest's `ProvidedContext` type; without it, `project.provide` and `inject` below don't type-check. Declare it once, in the global setup file - Vitest picks it up for every test file in the run.

Then, in each test file, connect a daemon of your own and open a session:

```ts
import {inject} from "vitest";
import {connect, type Browser, type Session} from "biloba";

let browser: Browser;
let session: Session;

beforeAll(async () => {
  browser = await connect({chromeConnection: inject("chromeConnection")});
  session = await browser.openSession();
});

afterAll(async () => { await browser.close(); });
```

`connect` and `startSharedBrowser` resolve the daemon executable the same way, in order: an explicit `daemonExecutable`/`executable` option, then `BILOBA_DAEMON_EXECUTABLE`, then the platform package installed alongside `biloba`. You normally don't pass either option - the platform package covers it. Reach for `BILOBA_DAEMON_EXECUTABLE` (or the option) to point at a daemon built from source, which is the path for Windows on arm64 and any other platform npm doesn't ship a package for. If the platform package is missing at run time, the error calls out `--omit=optional`/`--no-optional` installs and a lockfile or `node_modules` moved between operating systems (a Mac install reused inside a Linux container, say) as the likely causes.

`bilobad version` reports the daemon's own version; when you've overridden the daemon and its version differs from the `biloba` package's, `connect` emits a `BILOBA_VERSION_MISMATCH` process warning (skipped for `dev` builds, which don't carry a comparable version).

Omit `chromeConnection` and the daemon launches Chrome itself - fine for a single file, wasteful for a suite.  The older `chromeWsUrl` attachment remains available, but it cannot report how an external Chrome was launched; prefer `chromeConnection` so every worker receives the host's validated launch metadata.

Both `startSharedBrowser` and a self-launching `connect` accept `mode: "headless-shell" | "headless" | "headful"`, `chromePath`, `autoInstall`, `chromeSandbox`, `chromeSwiftShader`, `chromeGPU`, ordered `chromeArgs`, and `windowSize`.  The default is the fast headless shell at 1024×768.  `browser.launch` reports the resolved executable, mode, arguments, size, and whether Biloba installed the shell.  Set `BILOBA_INTERACTIVE=true` for the headful interactive default, or select a mode explicitly.

On Windows, avoid passing `chromeArgs` a new `--user-data-dir` on each run.  Full Chrome tries a blank password for the current user the first time it uses a profile, and Windows locks an account after ten failed sign-ins in ten minutes by default.  Biloba prepares the temporary profiles it makes itself so that Chrome does not do this, and leaves a directory of yours alone.  A directory you reuse costs one failed sign-in, the first time.

On Linux, in a headless mode, `bilobad` automatically launches Chrome with `--no-sandbox` when the process is running as root, or when the kernel reports AppArmor is restricting unprivileged user namespaces - the default on Ubuntu 23.10+, including GitHub's `ubuntu-latest` runner, which is otherwise where `chrome-headless-shell` fails to start with "No usable sandbox". Headful Chrome, and every other OS, are left alone. `chromeSandbox: true` forces the sandbox on, `chromeSandbox: false` forces it off (on any OS or mode); leave it unset for the automatic behavior. `browser.launch.chromeArgs` includes `--no-sandbox` whenever it was added, so you can see it happened. None of this applies when you attach to an existing browser via `chromeConnection` or `chromeWsUrl` - attaching launches nothing.

From Chrome 159 a headless Chrome with no GPU no longer falls back to a software renderer for WebGL on its own: `getContext('webgl')` returns `null` unless Chrome is started with `--enable-unsafe-swiftshader`. So in both headless modes (`"headless-shell"`, the default, and `"headless"`) `bilobad` passes that flag by default, and WebGL renders through SwiftShader, a CPU implementation of the graphics APIs; `browser.launch.chromeArgs` includes `--enable-unsafe-swiftshader` whenever it was added. Headful Chrome is left alone, since it has a display and a real GPU. Windows is different: Direct3D 11 comes with a software renderer of its own, WARP, so a headless Chrome without the flag still has WebGL there, and names its renderer `Microsoft Basic Render Driver`. To turn the flag off - because your suite loads content you don't control, say - pass `chromeSwiftShader: false`; `chromeSwiftShader: true` forces it on, headful included. Putting `--enable-unsafe-swiftshader=false` in `chromeArgs` does *not* turn it off: Chrome treats any value as the switch being present.

`chromeGPU: true` opts in to hardware WebGL: `bilobad` also passes `--enable-gpu`, so `chrome-headless-shell`, which on macOS and Windows otherwise renders WebGL in software even on a machine with a GPU, uses the GPU.  SwiftShader stays on as the fallback, so a machine with no GPU (a Linux CI runner, say) still gets WebGL.  It is off by default.  On macOS and Windows, `"headless"` mode already uses the GPU without it; on Linux it may not, and `chromeGPU: true` turns it on there.  On one M1 Max a heavy fragment shader took about 1.3 ms per frame on the GPU against about 19.7 ms in SwiftShader.  A suite that is not WebGL-bound gains little: a real ~5,800-spec end-to-end suite ran about 3% faster with the GPU for its non-visual specs, within noise, while its screenshot specs failed against baselines recorded in SwiftShader.  GPU output differs from SwiftShader's, and between GPUs and drivers, so `expectScreenshot` baselines recorded with it on will not match a machine without it, CI included; use it for WebGL-heavy suites that do not depend on pixel baselines.  `browser.launch.chromeArgs` includes `--enable-gpu` whenever it was added.

`startSharedBrowser` prints one line naming the Chrome it launched - `Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/path/to/chrome-headless-shell)` (`full Chrome` in the other modes) - once per run, and `browser.launch.chromeProduct` carries the same product string, and `browser.launch.chromeExecutable` the executable Chrome reports running, which differs from `browser.launch.executablePath` when that is a wrapper script (the line names the former). Biloba takes the newest cached `chrome-headless-shell`, so a download you have forgotten about can become the Chrome your suite runs on; the line is how you notice. A `connect` that launches its own Chrome prints nothing (that would be one line per worker); read `browser.launch`. Pass `output` to `startSharedBrowser` to send the line somewhere other than stderr.

#### Running several Chrome instances

One Chrome can only do so much rendering at once: in our measurements a single `chrome-headless-shell` levels off at around four or five cores' worth of work, however many workers are driving it.  So once a run has more than four workers, `startSharedBrowser` launches more than one Chrome, and `connect({chromeConnection})` deals the workers out to them round-robin by Vitest's worker number (`VITEST_POOL_ID`, which runs from 1 to `maxWorkers`): worker `p` drives Chrome `(p-1) mod k`.  The global setup and test files above need no change.

The count `k` is automatic: one Chrome for every four workers, but no more than one for every eight CPU cores, and always at least one.  A run of four or fewer workers, or any run on a machine with eight or fewer cores (most CI runners), keeps a single Chrome, and so does a headful run (`mode: "headful"`), where several visible browsers add noise rather than speed.  On a 36-core machine, 16 workers get four Chromes and 35 get five.  When it launches more than one, `startSharedBrowser` prints a second line saying so:

```
Biloba: launched 5 Chrome instances for 35 parallel processes
```

The global setup runs before Vitest has told anyone how many workers it will start, so `startSharedBrowser` assumes Vitest's own default: `VITEST_MAX_WORKERS` if it is set, otherwise one less than the machine's cores.  If you set `maxWorkers` in your config or on the command line, pass the real number from the project:

```ts
browser = await startSharedBrowser({mode: "headless-shell", maxWorkers: project.config.maxWorkers});
```

A `startSharedBrowser` called anywhere other than Vitest's main process - inside a test file, say - plans for one worker, and so launches one Chrome, unless you pass `maxWorkers`.

`chromeInstances: n` asks for exactly `n` instead.  It is clamped to `maxWorkers`, but not to the core cap, so it can ask for more Chromes than the automatic rule would give a small machine.  The `BILOBA_CHROME_INSTANCES` environment variable sets the count too, and it wins over `chromeInstances`; either one still gets what it asks for in a headful run.  That is the reverse of Biloba's other environment variables, where an option set in code wins (`chromePath` over `BILOBA_CHROME_HEADLESS_SHELL`, for example).  The right number of Chromes depends on the machine a run is on rather than on the suite, so it is a choice to make when you run: to try counts out on a new machine, or to pin one in CI.

```bash
BILOBA_CHROME_INSTANCES=3 npx vitest run
```

It is clamped to `maxWorkers`, and a value that is not a positive integer fails `startSharedBrowser`.  Each Chrome has the same flags and its own profile; `browser.wsURL` is the first one's, and `browser.wsURLs` lists them all.

More Chromes cost memory and a little start-up time.  On a 5,877-spec suite on a 36-core machine, four Chromes made no difference up to 12 processes, cut a 16-process run from 101s to 88s and a 24-process run from 90s to 72s, and going past four Chromes only added load.  The Go client applies the same rule, described in [Running Several Chrome Instances](./#running-several-chrome-instances).

In CI, cache the Chrome download across runs and install it before the suite:

```yaml
- uses: actions/setup-node@v4
  with: {node-version: 22, cache: npm}
- uses: actions/cache@v4
  with: {path: ~/.cache/biloba, key: biloba-chrome-${{ runner.os }}}
- run: npm ci
- run: npx biloba install-chrome
- run: npx vitest run
```

A `Session` is the TypeScript analogue of a Biloba tab.  A session returned by `browser.openSession()` owns its own browser context, so its cookies and storage are isolated from every other root session.  `session.prepare()` is `b.Prepare()` - it resets the session between tests and is what makes reuse cheap:

```ts
beforeEach(async () => { await session.prepare(); });
```

Open a sibling tab with `newTab()`.  It shares the parent's browser context - including cookies and storage - but has its own document lifecycle:

```ts
const popup = await session.newTab();
await popup.navigate("http://example.com/checkout");
await popup.activate();
await popup.close();
```

Use `tabs()` and `spawnedTabs()` for snapshots, `findTab()` for an optional match, and `waitForTab()` when a popup is expected.

A session can emulate a device and its environment. Each setter has a matching `clear...()` (`resetPermissions()` for permissions), and `prepare()` clears them all:

```ts
await session.setDeviceMetrics({width: 390, height: 844, deviceScaleFactor: 3, mobile: true, touch: true, landscape: true});
await session.setUserAgent("Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) ...");
await session.setMedia({colorScheme: "dark", reducedMotion: "reduce"});
await session.setLocale("fr-FR");
await session.setTimezone("Europe/Paris");
```

`touch` makes `navigator.maxTouchPoints` positive and matches `(pointer: coarse)`; `landscape` reports a landscape `screen.orientation`.  `setTimezone()` changes the time zone, not the time; to control the time itself, see [Controlling time](#controlling-time). `setUserAgent()` changes both `navigator.userAgent` and the `User-Agent` request header. `setGeolocation()` and `setPermissions()` cover location and permission prompts.  Permissions use the names `navigator.permissions.query` takes - `"camera"`, `"microphone"`, `"geolocation"`, `"notifications"`, `"clipboard-read"`, `"clipboard-write"`, and the rest of the `Permission` type - and apply to an origin (`""` for every origin):

```ts
await session.setPermissions("http://localhost:3000", {camera: "granted", microphone: "denied"});
```

`frames()` snapshots the cross-origin iframe documents below a session; `waitForFrame()` polls for one by `url`, `title`, and/or a `has` locator. This covers both out-of-process frames (cross-site OOPIF targets) and same-site cross-origin frames such as two local servers on different ports. Biloba asks CDP for Chrome's frame tree and scopes operations directly to the selected frame; it does not read the iframe through parent-page JavaScript or relax the browser's same-origin policy:

```ts
const frame = await session.waitForFrame(
  {url: /child-form/, has: 'input[name="email"]'},
  {timeoutMs: 10_000},
);

await frame.locator('input[name="email"]').setValue("ada@example.com");
await frame.locator('button[type="submit"]').click();
await frame.locator("#success").expectVisible();
```

Frame handles expose the normal locator, action, assertion, JavaScript, upload, and frame-local storage APIs. Trusted pointer input is translated through the iframe owner's content geometry, including parent scrolling, borders, and CSS transforms. For a same-process frame, realistic actions also check the translated point against the whole tab, so an overlay in the embedding page that covers the frame fails the action instead of taking the click. `frame.evaluate()` runs in the selected frame's normal JavaScript environment, just like `session.evaluate()` does for a tab, so it can read and update globals created by the frame's own scripts. Same-origin iframe and open-shadow-root piercing remains `session.locator("outer >>> inner")`; `frames()` is the cross-origin boundary API. A `>>>` locator keeps piercing when you refine it: `filter(...)`, `nth()`, and `pseudoElement()` apply to the elements the pierced selector found.  Composition works on what `>>>` found too: `and`/`or` combine the pierced elements in document order, and a `within`/`notWithin` scope or a `filter({has, notHas})` element holds what lies inside its shadow root or iframe, so `session.locator("my-widget >>> .label").within("#sidebar")` and `session.getByText("Save").within("#editor-frame >>> form")` match.

A frame handle is a document, not a tab. Tab and browser-context controls fail on it with `INVALID_ARGUMENT`: `navigate()`, `prepare()`, `addInitScript()`, `activate()`, `newTab()`, `setWindowSize()`, the emulation setters (device metrics, geolocation, permissions, locale, timezone, media, user agent), the page clock (`installClock()` and the methods of `clock()`), `setCookies()`/`clearCookies()`, request stubbing, aborting, modifying, routing and holding, network state and cache, and `handleDialogs()`. Call them on the session that owns the frame. Reads that don't change the tab, such as `getCookies()` and `windowSize()`, still work.

A frame handle records its own document's console messages, page errors, and requests from the moment it is found, so `frame.expectConsoleMessage()` and `frame.waitForRequest()` work for either kind of frame. After navigation, request history keeps only the original document's requests; `waitForRequest()` and `expectNetworkIdle()` reject the stale handle. The owning tab also sees the console output and requests of its same-process frames, but not those of out-of-process frames. Dialogs from any frame are reported and handled on the owning tab. Network interception registered on the tab applies to its same-process frames' requests, not to an out-of-process frame's.

`frame.captureScreenshot()` and a page-level `frame.expectScreenshot()` capture the frame's viewport, and a `clip` is a region of the frame's viewport; element screenshots and masks work inside the frame. Chrome can only capture top-level targets, so screenshots on an out-of-process frame's handle fail with `INVALID_ARGUMENT`; capture the iframe element from the owning session instead.

An iframe with no `src`, or with a `srcdoc`, shares the page's origin, so it is not listed here: reach into it with `>>>`. A realistic action through `>>>` checks that the translated point lands on the iframe in the embedding page too, so an overlay in the page that covers a same-origin iframe is refused, like one inside the frame.  The point is mapped through the iframe's border, padding, and any CSS scale (a frame shown at half size gets its click on the right control); a frame that is rotated or skewed is refused with `the frame is rotated or skewed; realistic clicks can't map points through it`.

If several frames match a `waitForFrame()` query, it returns a ready match without waiting for other renderers. Use a specific URL, title, or `has` locator when you need a particular frame.

`frame.frameId` is the CDP frame identity, while `frame.targetId` is the renderer target that owns it; several same-process frames can therefore share a target. Discovery follows actual frame ancestry across nested renderer boundaries, so a root session includes same-process descendants inside an OOPIF while frame-local discovery excludes siblings. `frame.frameUrl` is the URL snapshot from discovery. Removing, replacing, or navigating the iframe—or navigating its parent tab—makes that document handle stale; its next operation fails with `TARGET_NOT_FOUND`, and `waitForFrame()` returns the replacement document's new handle. Closing a non-owning frame handle does not close independently acquired nested handles. Closing or preparing an owning session invalidates all descendant handles locally with `DRIVER_CLOSED`.

### Navigating and selecting

Navigation insists on an expected HTTP status:

```ts
await session.navigate("http://example.com/search?q=foo");
await session.navigateWithStatus("http://example.com/not-found", 404);
```

`navigate` asserting `200` is a deliberate assertion, not a transport rule.  An unexpected error page is a broken fixture far more often than it's the subject of the test, and letting one through surfaces three lines later as a baffling assertion failure rather than at the navigation that caused it.  When the 4xx page *is* what you meant to load, `navigateWithStatus` says so.

Selecting elements is done with locators, which are lazy - building one talks to nobody:

```ts
session.locator("#content")                            // css
session.getByTestId("name")                            // [data-testid="name"]
session.getByText("Save", {exact: true})               // by text content
session.getByRole("button", {name: "Increment"})       // by ARIA role, optionally by accessible name
session.getByLabel("Email")                            // by associated label
session.getByPlaceholder("Search")                     // by placeholder
session.getByAltText("Profile photo")                  // by image alt text
session.getByTitle("Close")                            // by title
session.xpath("//button[@name='save']")                 // a raw XPath expression
session.locator(".row").first()                        // just the first match
```

Use semantic locators for user-facing behavior and stable CSS hooks for structural state.

`filter()` narrows a locator by what an element contains or has:

```ts
session.getByRole("listitem").filter({hasText: "Product 2"})        // visible text contains; notHasText drops them
session.getByRole("listitem").filter({has: session.getByRole("button", {name: "Delete"})})   // a matching descendant; notHas drops them
session.getByRole("link").filter({hasAttribute: "download"})                 // has the attribute, any value (even empty)
session.getByRole("link").filter({hasAttribute: {name: "target", value: "_blank"}})  // the attribute equals the value exactly
session.getByRole("link").filter({notHasAttribute: {name: "target", value: "_blank"}}) // attribute absent, or a different value
```

`filter({visible: true})` keeps the visible elements, by the same test `expectVisible` applies, and `{visible: false}` the others.  When a locator matches a hidden and a shown copy of the same thing, `getByText("Save").filter({visible: true})` is the shown one, and `.first()` or `.nth(i)` then choose among those that remain.  The test is `offsetWidth > 0 || offsetHeight > 0 || offsetParent != null`: `display: none` is hidden, an empty element that is still part of the layout is visible, and so are `visibility: hidden`, transparent, and off-screen elements.

`notHasAttribute: "name"` keeps elements that lack the attribute.  An empty name is rejected, and `{name, value: ""}` matches only an empty attribute.  CSS `[attr=value]` does the same for a CSS locator; `hasAttribute` is for narrowing a role, text, or label locator.

A locator belongs to the session that made it.  Every method or composition that takes a second locator (`and`, `or`, `within`, `notWithin`, `filter({has, notHas})`, `dragTo`, `scrollIntoView({within})`, the geometry and `expectSameComputedStyleAs` comparisons, `boundingBoxes`, `pointer.moveToElement`, and the `has` of `waitForTab`/`waitForFrame`) refuses one from another session with `INVALID_ARGUMENT`, before anything is sent, because its selector would otherwise be resolved in this session's document.  A plain CSS string is always fine.

The XPath DSL is a runner-independent string builder.  Build an expression, then bind it to a session:

```ts
import {relativeXPath, xpath} from "biloba";

const save = xpath("button").withClass("primary").withText("Save");
await session.xpath(save).click();

const languageList = xpath("ul").withChildMatching(
  relativeXPath("li").withText("Francais"),
);
await session.xpath(languageList).expectVisible();
```

The builder includes attributes, text, boolean predicates, tree axes, sibling axes, and XPath's one-based `first()`/`nth(position)`/`last()` positions. Locator-level `.nth(index)` remains zero-based after the expression is bound with `session.xpath(...)`. An expression that matches several elements yields them in document order, whatever order it names them in, so a union such as `//p[@id='b'] | //p[@id='a']` acts on `#a` first when `#a` comes first.  That holds for a reverse axis too: `ancestor()` lists outermost first, so ask for `.first()` when you want the nearest.

### Acting and asserting

Actions and assertions hang off a locator and poll by default:

```ts
await session.getByTestId("name").setValue("Ada");
await session.getByRole("button", {name: "Increment"}).click();

await session.locator("#count").expectText("1");
await session.locator("#spinner").expectCount(0);
await session.getByTestId("name").expectValue("Ada");
await session.locator("a.home").expectAttribute("href", "/");
await session.getByRole("heading", {name: "Dashboard"}).expectVisible();
```

A `<select>` is set with `selectOption`, by the option's `value` or, with `optionLabel`, by its visible label.  `selectOption` takes one choice, so a `<select multiple>` is set with `setValue` and an array of values and labels.  A label names one option: when several options share a value, even an empty one, `optionLabel("Second")` selects the option labelled "Second", not the first with that value.  `expectValue` and `value()` read the chosen option's `value`; `expectSelectedLabel` and `selectedLabel()` read its label.  A single select gives a string (`""` when nothing is selected) and a `<select multiple>` an array of strings in document order. Pointing the label reads at anything but a `<select>` is an error naming the element. `currentSelectedLabels()` snapshots every match without polling.

```ts
await session.locator("#model").selectOption(optionLabel("Sonnet"));
await session.locator("#model").expectSelectedLabel("Sonnet");
await session.locator("#model").expectValue("claude-sonnet-4-6");
const labels = await session.locator("#away-team").selectedLabel();   // ["Riker", "Geordi"]

await session.locator("#away-team").setValue(["data", optionLabel("Captain Picard")]);   // a <select multiple>: values and labels, mixed
await session.locator("#away-team").expectSelectedLabel(["Captain Picard", "Data"]);
```

Two assertions live on the session rather than a locator, because they're about the page as a whole:

```ts
await session.expectUrl("/dashboard", {pathname: true});
await session.expectEvaluation("window.app.ready", true);
```

Focus has a page-level pair too.  `blurFocused()` blurs whatever holds focus in the document (its `activeElement`), firing that element's blur handler, and does nothing, successfully, when no element is focused or the `<body>` is.  A focused `<iframe>` element is blurred from the embedding page; `blurFocused()` does not reach into the frame.  `expectNothingFocused()` polls until the `activeElement` is `null` or the `<body>`; on a timeout its `observed` is the element that holds focus, for example `<input#name.search>`.  A focused `<iframe>` counts as something.

```ts
await session.blurFocused();
await session.expectNothingFocused();
```

`blurFocused()` blurs once and does not wait for anything, so it takes only `{signal}`, like the other one-shot commands; assert on the page's reaction to the blur separately.  On a frame handle both act on the frame's own document.

Geometry that spans three or more elements is on the session too, since no one locator owns it.  `boundingBoxes()` reads the box of the first element each locator matches, in order, in one atomic snippet, so arithmetic across the boxes is judged at a single layout instant.  It polls until every locator matches an element that is laid out; a locator that matches nothing is retried, and the failure's trajectory names it (`selector 2 of 3`).  `expectBoundingBoxes()` polls until the boxes satisfy an expectation:

```ts
const [a, b, c] = await session.boundingBoxes(["#col-1", "#col-2", session.getByTestId("col-3")]);
expect(b.left - a.right).toBeCloseTo(c.left - b.right);
await session.expectBoundingBoxes(["#col-1", "#col-2", "#col-3"], equalTo(expected));
```

Wrap a slot in `allMatches(locator)` (exported by `biloba`) to expand it into the box of every element the locator matches, in document order, inline with the other slots and in the same snippet:

```ts
const [rail, ...tabs] = await session.boundingBoxes(["#rail", allMatches("#tabs button")]);
```

A slot that matches nothing fails like any other, and a match with zero width or height keeps the read polling.  Two options change that, independently or together: `allMatches(locator, {allowNone: true})` lets the slot match nothing and contribute no boxes, and `{skipZeroSize: true}` drops its zero-width or zero-height matches (`display:none` members, folded sections).  A `skipZeroSize` slot whose matches were all dropped keeps polling unless `allowNone` is set too:

```ts
const frames = await session.boundingBoxes([allMatches(".figure-frame", {skipZeroSize: true, allowNone: true})]);
```

By default every box read waits for its element to have a non-zero width and height.  An element present but not laid out is not an answer either way: a negated assertion (`expectGeometry("overlaps", other, {negated: true})`, `expectInViewport({negated: true})`, `expectBoundingBox(not(...))`) does not pass on it, and the trajectory's retry reason names it (`the other element locator("#grip") was present but had no layout box (width 0, height 120)`).  When a zero-size box is the answer, call `allowZeroSize()` on the locator: its box is read as it stands once the element is present, even 0×0, while the other slots of the same read still wait for layout:

```ts
const grip = session.getByTestId("pin-grip").allowZeroSize();
expect((await grip.boundingBox()).left).toBeCloseTo(412, 0);
await session.locator("#tab").expectGeometry("overlaps", grip, {negated: true});
const [column, gripBox, ...tabs] = await session.boundingBoxes(["#column", grip, allMatches("#rail .tab")]);
```

`allowZeroSize()` is for elements that are laid out with zero width or height, not for elements with no box at all (`display: none`, or `display: contents`, whose box belongs to its children): it would only read a 0×0 box at the origin, and a negated assertion would pass on that without measuring anything.  Such an element is reported as `the other element locator("tr.row") was present but has no box of its own (display: contents), so there was nothing to compare`, with no `allowZeroSize()` hint; assert on a child, or on the structure with `within`/`expectExists`, instead.

`allowZeroSize()` is honoured by `boundingBox`, `expectBoundingBox`, each slot of `boundingBoxes`/`expectBoundingBoxes`, either side of the pairwise reads (`relativeBoxes`, `gapBetween`, `expectGeometry`, `expectAbove`...`expectOverlaps`, `expectRelativeBoxes`, `expectGapBetween`) and of `offsetWithin`/`expectOffsetWithin`, and `expectInViewport`.  Every other method rejects it with `INVALID_ARGUMENT` at once, naming the locator; so does `skipZeroSize` on an `allowZeroSize()` locator.

To assert that two elements share a style, `expectSameComputedStyleAs()` reads the named properties on both in one snippet, trims surrounding whitespace, and polls until every property agrees.  On a timeout, `observed` holds each property's `{subject, other}` values and the trajectory's retry reason lists the ones that differ:

```ts
await session.locator("#title").expectSameComputedStyleAs("#subtitle", "font-family");
await session.locator(".card .body").expectSameComputedStyleAs(".card .footer", ["padding-left", "padding-right"]);
// a different property on each side: `here` on this element, `there` on the other
await session.locator("span.mark").expectSameComputedStyleAs(".card", [{here: "--sc", there: "--c"}, "opacity"]);
```

`expectSameComputedStyleAs()` takes a locator from the same session only (see the ownership rule under `filter()`).

To read a pseudo-element, call `pseudoElement(name)` on a locator.  The name goes straight to `getComputedStyle`, so it is whatever Chrome resolves there (`"::before"`, `"::after"`, `"::marker"`, `"::placeholder"`, `"::selection"`, `"::backdrop"`, `"::highlight(name)"`) and has to start with `"::"`.  It applies to whichever element the rest of the locator resolves, and calling it again replaces the name:

```ts
const card = session.locator("#card");
expect(await card.pseudoElement("::before").computedStyle("content")).toBe('"★"');
await card.pseudoElement("::before").expectComputedColor("color", "var(--accent)");
await card.pseudoElement("::after").expectSameComputedStyleAs("#card", "color");   // against its host
await card.expectSameComputedStyleAs(card.pseudoElement("::before"), "color");     // or as the other side
```

Only `computedStyle`, `computedStyleNumber`, `expectComputedStyle`, `expectComputedStyleNumber`, `expectComputedColor`, and either side of `expectSameComputedStyleAs` accept a pseudo-element locator.  Every other method (`click`, `boundingBox`, `expectText`, `expectExists`, a `within` scope, ...) rejects it with `INVALID_ARGUMENT` at once, naming the pseudo-element, instead of retrying until the timeout.  That holds wherever the locator appears - the other side of `expectAbove`, a `dragTo` target, a `scrollIntoView({within})` container, a `boundingBoxes` slot, a screenshot subject or mask, `setUploadFiles`, `waitForFrame({has})`, `waitForTab({has})`, `findTab({has})` - even when the selector it is paired with matches nothing, or there is no frame or tab to ask, or the screenshot's subject has not appeared.  A malformed CSS selector or XPath is rejected the same way.  A name without the `::` prefix is rejected the same way.  A name Chrome does not recognise is not an error: every property reads as an empty string.  `::highlight(name)` answers from the highlight registry whichever element you ask, and a pseudo-element the page does not generate reads as the defaults (`content` is `"none"`).

Every one of these takes `{timeoutMs, intervalMs, signal, mode}`. The default mode is `"eventually"`; `"immediate"` makes one attempt, and `"consistently"` requires the condition to remain true for the timeout. On actions, `{immediate: true}` is shorthand for `{mode: "immediate"}`:

```ts
await session.getByRole("button", {name: "Save"}).click({immediate: true});
```

Actions and assertions are async methods. Call them directly instead of wrapping them in another polling abstraction.

For interactions where browser-faithful input matters, call `realistic()` on the locator:

```ts
await session.getByRole("button", {name: "Pay"}).realistic().click();
await session.getByTestId("card-number").realistic().setValue("4242 4242 4242 4242");
```

The realistic track covers clicks and click variants, tap, hover, typing and value changes, wheel input, and drag.  `setValue()` types into text inputs and clicks checkboxes and radios; a `<select>` is still set in the page, because a native picker can't be driven by a real pointer.  A text input types a string as it is, a number as the digits it was written with, a boolean as `true` or `false`, and `null` as nothing; `optionLabel(...)` is for a `<select>` and is refused on anything else.  That refusal, like a checkbox value that is not a boolean, fails at once with `INVALID_ARGUMENT` in either mode rather than retrying until the timeout.  A point given with `position` on a realistic `click()` or `tap()` is checked as the centre is: the element must be enabled and topmost at that point, through every parent frame.  A realistic click moves the pointer onto the target, then looks at it again before pressing, since moving runs the page's own `pointerenter`/`mousemove` handlers: a checkbox or radio the page set meanwhile is left alone, and one the page moved, covered, or disabled is retried with `the page changed the target when the pointer moved onto it: ...`.  An attempt Biloba refuses says why in its `retryReason` (read it from the failure's `trajectory`), for example `hit-test at offset (2,2) → viewport (499.6,121.3) landed on div.toolbar-float-anchor, not the target; target rect 497.6,119.3 145×39`.  It names the point it tested (the centre or the `position`), what was there, and the target's rect.  When the element at the point is an ancestor of the target it adds that this is likely a rounded corner, padding, or a part of the target that does not hit-test, and when the point is within a pixel of the target's edge it adds that text and inline boxes hit-test against pixel-snapped bounds, so the offset should move inward.  The other reasons are `the target is disabled` (including through a `<fieldset disabled>`), `the point is outside the viewport`, and, through a frame, `the point is covered in the embedding document by <element>`.  Biloba scrolls the target into view when it is not already fully on screen and topmost at its center, checks actionability, and uses real CDP input.  A realistic `dragTo()` measures both endpoints at one scroll position, as the Go client does, so a drag between two rows of one scrolling list lands where it was aimed; when no scroll position shows both (rows further apart than their pane is tall) it fails naming both, rather than pressing and releasing at one point, which the page would receive as a click on the target.  The fast default keeps each action atomic in the page runtime.

On Windows, a realistic `middleClick()` fires `auxclick` only on a link, when nothing under the pointer scrolls, or when the page calls `preventDefault()` on the `mousedown`.  Otherwise Chrome starts its autoscroll when the button goes down, as it does for a user, and sends the page `mousedown` and `mouseup` but no `auxclick`.  Autoscroll stays on after the click, and the next realistic click, of any button, only ends it: the page gets its `mouseup` but no `click`.  The fast `middleClick()` fires all three events on every platform.

`type()` on a locator and `sendKeys()` on a session send real key events; `Keys` (exported by `biloba`) names Enter, Escape, the arrows, and the rest.  Pass `modifiers` (`"Shift"`, `"Control"`, `"Alt"`, `"Meta"`) to hold keys down while they are sent:

```ts
await session.getByTestId("name").type("Ada");
await session.getByTestId("editor").type(Keys.Enter, {modifiers: ["Shift"]});
await session.sendKeys("k", {modifiers: ["Meta"]});   // a hotkey handled at the document level
```

A key sent with `Control`, `Alt`, or `Meta` held is a shortcut, as it is in Chrome: it fires `keydown` and `keyup` but no `keypress`, and no text is typed.  `type("a", {modifiers: ["Meta"]})` leaves the input's value alone.  `Shift` alone still types.  As on a real keyboard, a page that cancels a key's `keydown` sees no `keypress` and nothing is typed for that key.  `Alt` behaves this way on every platform: Biloba encodes keys for a fixed US layout and does not model the characters Option produces on macOS, so to type one, send the character itself.

#### Scrolling

`scrollIntoView()` brings an element into view.  With no options it calls the browser's own `scrollIntoView()`, which scrolls every scrollable ancestor.  `block` and `inline` take the DOM's values (`"start"`, `"center"`, `"end"`, `"nearest"`) and pass through to it; `within` names one container to scroll instead, and `topOffset` lands the element that many pixels below that container's top edge:

```ts
await session.locator("#row").scrollIntoView({block: "center"});
await session.locator("#thumb").scrollIntoView({block: "nearest", inline: "center"});
await session.locator("#row").scrollIntoView({within: ".pane", block: "center", inline: "center"});   // aligned against .pane on both axes
await session.locator("#section").scrollIntoView({topOffset: 96});
```

With `within`, Biloba aligns the element against that container on both axes and moves nothing else.  An alignment and `topOffset` cannot be combined: that fails at once with `INVALID_ARGUMENT`.

To put a scroller at a position, or move it by an amount, use `scrollTo()` and `scrollBy()` instead of writing `scrollTop` from `evaluate()`:

```ts
await session.locator(".scroller").scrollTo({top: 400});         // scrollTop = 400; scrollLeft is not touched
await session.locator(".gallery").scrollTo({left: "max"});       // all the way to the right
await session.locator(".picker__list").scrollTo({top: "max"});   // to the bottom
await session.locator(".scroller").scrollBy({top: 40});          // scrollTop += 40
await session.locator(".scroller").scrollBy({top: -150});
await session.locator("html").scrollTo({top: 400});              // the page: window.scrollTo(0, 400)
```

An axis you leave out is not touched; `scrollTo()` needs at least one.  `"max"` scrolls to the end of that axis, as `scrollTop = scrollHeight` does.  The `html` element is the page, as it is for `scrollOffset()`.  The Go client's `ScrollTo` works the same way, with `b.ScrollTop(y)` and `b.ScrollLeft(x)` for the axes; its `ScrollBy(selector, dx, dy)` always takes both deltas.

Every scroll here is instant, even on a page whose CSS sets `scroll-behavior: smooth`, and the call resolves as soon as the write is done.  The page's `scroll` event fires on its own a frame later, and Biloba does not wait for it: wait for whatever the page's scroll handler does, with an `expect...` call.  Like other actions they poll until the element is present (`{immediate: true}` and the other options apply), and only the attempt that finds the element writes, so a poll scrolls once.

An assertion resolves to an `AssertionResult` describing how it got there, which is occasionally useful and always available:

```ts
const result = await session.locator("#delayed").expectText("ready", {timeoutMs: 1_000, intervalMs: 5});
expect(result.attemptCount).toBeGreaterThan(1);
```

### Driving the pointer directly

The realistic track measures, scrolls, and waits before every interaction, and `dragTo()` is a single gesture from one element to another.  When you need a gesture of your own - a pen stroke on a drawing canvas, a slider scrubbed at 60Hz while you record the screen - `session.pointer()` gives you a real pointer to drive one event at a time:

```ts
const pen = session.pointer({type: "pen"});
await pen.moveTo(100, 200);
await pen.down();
for (let i = 1; i <= 14; i++) {
  await new Promise((resolve) => setTimeout(resolve, 16));
  await pen.moveTo(100 + i * 10, 200);
}
await pen.up();
```

The pointer has four methods:

- `moveTo(x, y)` moves to a point in CSS pixels from the top-left of the viewport.
- `moveToElement(target, {position})` moves to the element's center, or to `position` from its top-left corner: `await p.moveToElement("#track", {position: {x: 0, y: 10}})`.  The target is a CSS selector or a locator from the same session.
- `down()` presses the primary button where the pointer is, and `up()` releases it.  Pressing a pressed pointer, or releasing a released one, is an `INVALID_ARGUMENT` error.

The pointer remembers its position (it starts at `0, 0`) and whether it is pressed.  Moves while it is pressed carry `buttons: 1`, so the page sees a drag.  `session.pointer()` is a mouse; `session.pointer({type: "pen"})` is a pen, and every event it dispatches reaches the page as a `PointerEvent` with `pointerType` `"pen"`, reporting a `pressure` of `0.5` while it touches and `0` while it hovers.  A pen works on a page emulating a tablet (`setDeviceMetrics({width: 820, height: 1180, mobile: true, touch: true})`).

Every call dispatches real CDP input immediately - `moveTo`, `down`, and `up` are one round trip each and take only a `signal`.  Nothing scrolls, nothing waits for the page to settle, and nothing is checked for occlusion, so the timing is yours.  `moveToElement` is the one call that polls: it waits for the element to exist and be visible, honoring `{timeoutMs, intervalMs, signal, mode, immediate}` like any action, then dispatches.  It reads the element where it is, so an element whose point is outside the viewport fails instead of receiving input it could never get: scroll it into view first with `scrollIntoView()`.

On a frame handle from `waitForFrame()`, `frame.pointer()` works in the frame's viewport: Biloba translates each point through the iframe's position (without scrolling the iframe into view), and the frame's page sees the coordinates you passed.

The daemon keeps each pointer's position and button state.  `prepare()` releases a pointer the test left pressed, so the next test does not start with a held button, and returns every pointer to `0, 0`.  Closing a frame handle releases its pressed pointers too.

### Running JavaScript

`evaluate` reads an expression, or calls a function when you pass an arguments array:

```ts
const title = await session.evaluate<string>("document.title");
const sum = await session.evaluate<number>("(a, b) => a + b", [40, 2]);
const now = await session.evaluate<number>("() => Date.now()", []);
```

The arguments travel as values, so pass them in the array instead of building the expression with a template string.  The distinction is the *presence* of the array, not its length - `[]` still means "call this".  That's deliberate: it means a zero-argument function doesn't have to be spelled differently from a two-argument one.

Cookies accept `Date` for expiry.  You can read, filter, wait for, count, and clear them as well as set them:

```ts
await session.setCookies([{name: "session", value: "abc123", path: "/"}]);
const cookie = await session.expectCookie({name: "session"});
await session.clearCookies();
```

`localStorage()` and `sessionStorage()` expose typed set/get/remove/clear, snapshot, length, and polling assertions.

TypeScript supports request and response history, stubbing, aborting, request and response modification, callback-based response routing, response holding, cache control, and network emulation:

```ts
await session.expectRequest(endsWith("/orders"), {method: "POST"});

const stub = await session.stubRequest(endsWith("/feature-flags"), {
  status: 200,
  headers: [{name: "content-type", value: "application/json"}],
  body: new TextEncoder().encode('{"available":true}'),
});

const hold = await session.holdResponse(endsWith("/inventory"));
try {
  await session.getByRole("button", {name: "Refresh"}).click();
  const response = await hold.await();
  expect(response.status).toBe(200);
} finally {
  await hold.release();
}
```

Each request in `requests()` carries its outcome: `status` is the response's HTTP status (0 until the headers arrive, and 0 for a request that failed without a response), and `failure` is Chrome's error text (`net::ERR_CONNECTION_REFUSED`, `net::ERR_ABORTED`, ...) or `""`.  A redirect is one request per hop, and a hop that was redirected has the redirect's status.  An HTTP error status is not a failure.  `requests()` and `waitForRequest()` filter on both, and each request is a snapshot of what Biloba knew when you asked:

```ts
await session.waitForRequest({url: endsWith("/orders"), status: 201});
const broken = await session.requests({failed: true});
const serverErrors = await session.requests({url: contains("/api/"), status: numeric(">=", 500)});
```

`expectNetworkIdle()` waits for the session's in-flight requests to finish.  When it times out, its message names each request still in flight as of its last attempt - method, URL, resource type, and how long it had been in flight - oldest first.  A request stops counting when the page that made it navigates away: Chrome cancels such requests without reporting a finish or a failure, so the session drops them.  A `keepalive` fetch or `sendBeacon`, which can outlive its page, stops counting at that point too.

Chrome reports a request only once the JavaScript task that made it has finished.  A fetch started in the middle of a long synchronous task reaches the server right away, but the session doesn't learn of it until the task returns.  Until then `requests()` and `waitForRequest()` don't see it and `expectNetworkIdle()` passes.  The same holds for a frame handle.

Import `endsWith` (or another Biloba expectation) from the package.  Always release a hold.  Network handlers are first-match-wins; use each handler's `count()` or `stats()` and `networkShadowDiagnostics()` to prove that the intended handler claimed the request.  A request that `modifyRequest()` sends to another `url` still reaches `modifyResponse()`, `routeResponse()`, and `holdResponse()`: they match its response under the URL the page requested and under the URL it was sent to.

`routeResponse()` starts its callback timeout after reading the response body. Body reads have a separate timeout of five seconds, or `timeoutMs` if it is longer. For example, `{timeoutMs: 30_000}` allows up to 30 seconds to read the body, then another 30 seconds for the callback. If Chrome refuses to provide a body, as it does for redirects, Biloba continues the response without calling the callback and records the error in the handler's `stats()`.

Dialog handlers are newest-first and removable.  Dialog history records both explicitly handled and safely auto-handled dialogs.  Downloads expose lifecycle metadata, bounded binary content, cancellation, snapshot filters, and polling assertions.

```ts
const prompts = await session.handleDialogs("prompt", {message: "Name?", promptText: "Ada"});
const download = await session.expectDownload({filename: endsWith(".csv")});
const bytes = await download.content();
await prompts.remove();
```

### Screenshots and visual assertions

Capture a page or locator as bounded bytes, or ask the daemon to write a sanitized artifact path:

```ts
const png = await session.captureScreenshot();
const path = await session.getByTestId("chart").captureScreenshot({output: "path", name: "chart"});
```

A capture takes the page as it is, animations and all.  Pass `frozen: true` to capture it the way `expectScreenshot()` does: Biloba waits for web fonts, then turns off CSS animations and transitions and hides the text caret for the duration of the capture (animations on a scroll or view timeline keep running).  `hideCaret: true` hides only the caret.

A page capture takes the whole document, and when the document is bigger than the viewport Chrome lays the page out again at the full document size to do that, which a responsive page can notice.  `viewport: true` captures exactly what is on screen and never resizes the viewport; on a locator it refuses an element that is not entirely in view.  `clip` captures one region of the viewport, in CSS pixels from its top-left corner, and also never resizes it: a region that reaches outside the viewport is an `INVALID_ARGUMENT` error.  `clip` applies to page captures only (a locator capture is already clipped to its element).

```ts
const aboveTheFold = await session.captureScreenshot({viewport: true});
const header = await session.captureScreenshot({clip: {x: 0, y: 0, width: 800, height: 120}, frozen: true});
```

`expectScreenshot()` supports page and element baselines (an element's box is rounded outward to whole CSS pixels, so a fractionally sized element is captured with every pixel it touches), masks, exact or tolerant pixel comparison, animation freezing with an opt-out, light and dark color schemes, update mode, diff artifacts, and structured diagnosis.

```ts
await session.getByTestId("chart").expectScreenshot("revenue-chart", {
  mask: [session.getByTestId("last-updated")],
  colorSchemes: ["light", "dark"],
  pixelTolerance: 0.001,
});
```

A mismatch throws, and the message carries the pixel counts, amplitude verdict, and baseline, actual, and diff paths, so a CI log tells you what changed without opening anything.  Because of that, the result needs no assertion: it resolves only when the screenshot matched or, in update mode, when the baseline was written, and its `match` is `true` either way.  `updated` says whether the call wrote a baseline, and each entry in `schemes` carries a `status` (`matched`, `created`, `updated`, or `unchanged`).  Update mode settles the page before it writes, capturing the color schemes in the same order a comparison does, and leaves a baseline untouched (`unchanged`) when any capture matches it within the configured tolerances, so an update run on an unchanged tree leaves `git status` clean. Capture warnings (a baseline that never settled, two color schemes that rendered identically) go to stderr; pass `onScreenshotWarning` to `connect` to route them somewhere else.

When you need to absorb rendering noise, reach for `channelTolerance` before `pixelTolerance`: rasterization differences are a small delta spread over many pixels, while a pixel budget lets a handful of pixels change by any amount - which is exactly the one-pixel border or small glyph worth catching.

### Recording a screencast

`session.startScreencast()` records the frames Chrome draws for a tab until you stop it:

```ts
const recording = await session.startScreencast({format: "jpeg", quality: 92});
// ... drive the page ...
const frames = await recording.stop(); // readonly ScreencastFrame[]
```

The options are a `format` (`"jpeg"`, the default, or `"png"`), a JPEG `quality` from 0 to 100 (0 leaves it to Chrome), `maxWidth` and `maxHeight` to shrink the frames (Chrome keeps the aspect ratio and never enlarges them), and `everyNthFrame` to keep only one frame in every n.

Each frame carries the encoded image in `data` (a `Uint8Array`) and a `timestamp`: the moment Chrome expects to display that frame, in milliseconds since the Unix epoch.  From Chrome 156 that is about one frame (16ms at 60 frames a second) after the page drew it, so the last frame's timestamp can be a little later than the moment `stop()` resolves.  Earlier versions of Chrome stamp the frame when they send it instead.  It is wall-clock time on the machine running Chrome, so on the same machine you can line frames up against `Date.now()` readings you took while driving the page.  The frame also carries the metadata that maps the image onto the page: `deviceWidth` and `deviceHeight` (the viewport the image shows, in CSS pixels), `pageScaleFactor`, `scrollOffsetX` and `scrollOffsetY`, and `offsetTop`.

`recording.stop()` stops the screencast and waits for Chrome to confirm it, so no frame arrives after it resolves.  It returns the frames in `timestamp` order, and calling it again returns the same frames.  A tab records one screencast at a time - starting a second before stopping the first is an `INVALID_ARGUMENT` error - and a frame handle refuses `startScreencast()` with `INVALID_ARGUMENT`.  `prepare()` and `close()` stop a recording that is still running and discard it, so stop a recording before the test ends to keep its frames; `stop()` afterwards fails with `TARGET_NOT_FOUND`.

The daemon holds the frames until `stop()` collects them, and sends them in several responses when there are more than fit in one, so a long recording reaches the test intact.

Some things to know:

- **Chrome sends frames only when the page changes.**  You get the frame already on screen when the recording starts (so its timestamp can be a little earlier than your call to `startScreencast()`), and then one frame each time the page draws a new one, up to the display's 60 frames a second.  A page that isn't changing yields one frame and then nothing.  Chrome can send that same image again, though, when it redraws the page for reasons of its own: on Linux and Windows it redraws every page when a client disconnects from the browser, as other test processes sharing it do.  So compare the images rather than counting frames to tell whether the page changed.
- **Frames are the size of the window, in CSS pixels.**  An emulated device scale factor changes how the page renders but does not enlarge the frames.  Use `captureScreenshot()` for a full-resolution still.
- **Frames are held in memory** until `stop()` returns them.  At 1024x768 a JPEG frame is roughly 40-60KB, a PNG frame 500KB or more, so ten seconds of a busy page at 60 frames a second is tens of megabytes as JPEG.  Shrink the frames with `maxWidth`/`maxHeight`, or record fewer with `everyNthFrame`, for long recordings.
- **The two Chrome builds behave differently.**  `chrome-headless-shell` (the default) delivers frames steadily, in order, each timestamped a consistent interval after being drawn (one frame from Chrome 156, a millisecond or two before that) - even while other workers drive their own tabs.  Full Chrome (`mode: "headless"`) encodes frames on several threads and slows down when other tabs in the same browser are busy: frames can arrive out of order (which is why `stop()` sorts them), a recording can go a few hundred milliseconds without a frame, a frame can be timestamped hundreds of milliseconds after it was drawn, the first frame can be at the window's real size (the viewport without the browser's toolbar) rather than the size you set, and with an emulated device scale factor the first frame or two can ignore `maxWidth`/`maxHeight`.  For frame timing you intend to rely on, record in `chrome-headless-shell`.

### Controlling time

Time-dependent UI is slow and flaky to test on real time: a countdown, a "5 minutes ago" label, a debounced save, a session that expires after half an hour.  `session.installClock()` gives the tab a page clock - fake timers for the page's own code - so a test can move time forward instead of waiting for it:

```ts
it("expires the session after 30 minutes", async () => {
  const t0 = new Date("2024-02-02T08:00:00Z");
  const clock = await session.installClock(t0);
  await clock.pauseAt(t0);
  await session.navigate("http://localhost:3000/dashboard");
  await session.locator("#welcome").expectVisible();

  await clock.runFor(29 * 60_000);
  await session.locator("#session-warning").expectCount(0);
  await clock.runFor(60_000);
  await session.locator("#session-expired").expectVisible();
});
```

The page clock replaces the page's `Date` (every constructor form, and `Date.now`; `Date.parse` and `Date.UTC` behave as usual), `performance.now`, `setTimeout`/`clearTimeout`, `setInterval`/`clearInterval`, `requestAnimationFrame`/`cancelAnimationFrame`, and `requestIdleCallback`/`cancelIdleCallback`.  It does not touch CSS animations and transitions or the Web Animations API (`element.animate`), which run on the compositor's timeline - `expectScreenshot` and `captureScreenshot({frozen: true})` turn those off for a capture.  Nothing changes until a test installs the clock, and `prepare()` removes it.

Once installed, time flows from the start time at the real rate.  The clock's methods move it.  Times are a `Date` or milliseconds since the epoch, and durations are milliseconds:

- `clock.pauseAt(time)` stops time at `time`: no timer or animation frame runs until you call `runFor`, `fastForward`, or `resume`.  When `time` is ahead of the clock it gets there the way `fastForward` does.  When it is behind - time flows after `installClock`, so pausing at the start time usually goes back a few milliseconds - the clock moves back without firing anything.
- `clock.runFor(ms)` advances the clock by `ms` and runs every timer and animation frame that falls due, in order.  Each runs in its own task, so the page's promise callbacks run in between, as they would on real time.  `runFor` resolves once they have all run.
- `clock.fastForward(ms)` jumps ahead by `ms` and fires each timer that fell due along the way once, at the new time - the way a laptop's timers catch up when it wakes from sleep.  An interval that should have fired ten times fires once.
- `clock.resume()` lets time flow again at the real rate.
- `clock.setFixedTime(time)` pins what `Date` reports to `time`, while timers and animation frames keep running on the clock's own time.
- `clock.setSystemTime(time)` moves the clock's time to `time`, forwards or backwards, without firing anything: a pending timer keeps the delay it had left.  It also unpins `setFixedTime`.

Times have millisecond resolution.  `runFor`, `fastForward`, and `pauseAt` work the same whether time is flowing or paused, and leave it the way it was (except `pauseAt`, which pauses).

`session.clock()` returns the tab's clock, so a helper doesn't have to be handed it.  Its methods fail with `INVALID_ARGUMENT` when the tab has no clock installed.  `runFor` gives up after 10 seconds of real time by default and fails with `TIMEOUT`, saying how far it got.  A page that keeps scheduling work (a 1ms interval, a busy animation loop) makes a long `runFor` slow; `clock.runFor(3_600_000, {timeoutMs: 60_000})` allows it longer, and `fastForward` skips ahead without running every callback.  Every clock method takes a `signal`.

#### Installing before or after navigate

Install the clock before `navigate()` to cover everything the page does.  It also works on a page that has already loaded: the clock replaces the timers in the current document, and `performance.now` carries on from where it was rather than starting again at zero.  But timers the page scheduled before `installClock` keep running on real time, and code that kept a reference to the real `Date` or `setTimeout` keeps using it.

Every document the tab loads after `installClock` - a navigation, a reload, an iframe - gets the clock in the state it is in, so a page that loads while the clock is paused at noon starts paused at noon.

#### Frames and tabs

The clock covers the tab and its frames: each document has its own fake timers, and every clock method advances all of them, the tab's own document first and then its frames.  Out-of-process frames - in full Chrome (`mode: "headless"`), a cross-site iframe runs in its own process - are not covered and keep running on real time.  The clock belongs to the tab, so `installClock()` and the methods of `clock()` fail with `INVALID_ARGUMENT` on a frame handle.  A tab from `newTab()` or one the page opens doesn't share the clock; install one on that tab if it needs it.  A second `installClock()` on the same tab fails with `INVALID_ARGUMENT`.

#### Biloba keeps running on real time

The clock controls the page's code, not Biloba's.  Polling, realistic interactions, and screenshot captures run on real time whether the clock is flowing or paused.  That means polling does not move a paused clock: `await session.locator("#countdown").expectText("9")` against a page whose clock is paused will time out, because the page's interval never runs.  Call `runFor` (or `fastForward`, or `resume`) first.  When an action or assertion times out while the tab's clock is paused, the failure says so:

```
This tab's page clock is paused at 2024-02-02T08:00:00.000Z; timers and animation frames won't run until you call runFor, fastForward, or resume.
```

Vitest's own `expect.poll` doesn't know about the clock, so a poll of your own gets no such line.

While time flows, the page's clock advances in steps of up to a frame (about 16ms), so code that spins in a loop waiting for `Date.now()` to change does not see it change.  An exception thrown by a callback the clock runs is reported as a page error, as it would be on real time.

### When something fails

Every failure arrives as a `BilobaError`, and it carries the context you'd otherwise have to go find:

```ts
try {
  await session.locator("#never").expectText("ready", {timeoutMs: 500});
} catch (error) {
  const failure = error as BilobaError;
  failure.code;            // "TIMEOUT"
  failure.locator;         // 'locator("#never")'
  failure.expected;        // "ready"
  failure.trajectory;      // every attempt, with what it observed and why it retried
  failure.domOutline;      // the DOM at failure time
  failure.screenshotPath;  // the primary PNG path, when disk artifacts are enabled
  failure.diagnostics;     // context-wide tab artifacts, when available
  failure.visual;          // structured visual comparison, for expectScreenshot
  failure.artifactPaths;   // all associated artifact paths
}
```

That trajectory records every polling attempt as structured data instead of reducing the failure to its final observation.  Pass `diagnostics: {artifactDir}` to `connect` to get screenshots written to disk.

For runner-level capture, load `installBilobaVitestHooks` from `biloba/vitest` in a Vitest setup file.  The hook captures every live tab after any failed test, can capture a slow test after `progressAfterMs`, replays browser errors, and turns `console.assert` into a test-boundary failure.  `session.captureDiagnostics()` provides the same context-wide capture on demand.  A failure capture includes one line, `Chrome: HeadlessChrome/159.0.8154.59 (/path/to/chrome-headless-shell)`, naming the browser the test ran on (`diagnostics.chrome`), however many sessions it captures.  Configure screenshots, outlines, artifact paths, inline output, viewport, byte limits, and poll trajectories under `connect({diagnostics: {...}})`; explicit members override CI and interactive defaults independently.

Use `consoleMessages()` for bounded history, `onConsoleMessage()` for live delivery, and `expectConsoleMessage()` to wait for one.  Alongside the page's own console calls, the history holds the messages Chrome logs itself and DevTools shows in its console - a failed resource load, an intervention, a performance violation, a deprecation.  Their `source` names the origin (`"network"`, `"intervention"`, ...) and `type` is the level; the page's own messages have `source: ""`.  Chrome's messages are recorded on the tab, not on a frame handle.

Uncaught exceptions and unhandled promise rejections are page errors: `pageErrors()` returns them, `onPageError()` delivers them live, and `expectPageError(expected)` waits for one whose message matches.  A page error's `message` reads the way DevTools prints it (`"Uncaught TypeError: x is not a function"`), and `url`, `line`, and `column` locate where it was thrown.  The `line` and `column` fields of a page error and of a stack frame are zero-based, as Chrome reports them; when Biloba prints a location it prints `url:line:column` one-based, the way editors and DevTools show it.  `prepare()` clears both histories, and what the previous test's document reports while `prepare()` navigates it away (a fetch it still had open rejecting, say) is dropped rather than landing in the next test.

The Vitest hooks replay the test's console errors and page errors after it finishes (`[browser error] ...`, `[browser pageerror] Uncaught Error: boom (http://localhost:3000/app.js:12:5)`).  Chrome's own messages are not replayed, warnings and errors included: they stay in `consoleMessages()`.  `warnings()` and `onWarning()` expose auto-handled dialog and dropped-event warnings.  Pass `debugLog` to `connect` for bounded structured daemon/CDP diagnostics; Biloba never mixes them into framed stdout.

`failure.code` is worth narrowing on, because a few of the codes mean something quite specific:

| Code | What happened |
|---|---|
| `TIMEOUT` | The poll ran out of time.  The ordinary assertion failure. |
| `TARGET_NOT_FOUND` | No element matched the locator. |
| `TARGET_NOT_READY` | The element matched but refused the operation - hidden, disabled.  Means *not yet*, so a retry might succeed. |
| `NAVIGATION` | The page loaded with a status you didn't ask for.  Waiting will never fix it; see `navigateWithStatus`. |
| `JAVASCRIPT_ERROR` | Your expression threw in the page. |
| `INVALID_ARGUMENT` | The request was malformed - a cookie with no domain, say. |
| `PAGE_CRASHED` | This session's renderer died.  The browser is fine; navigate again to recover.  Chrome can take several seconds to announce a crash on Linux, and a call in that window fails with a different code; navigate after a call has failed with `PAGE_CRASHED`, since a navigation sent before the announcement may leave the session dead. |
| `BROWSER_GONE` | The shared Chrome this worker drives exited or crashed underneath it (on a big run, one of several; workers on the other Chromes are unaffected). |
| `DRIVER_CLOSED` | This worker's daemon died.  `daemonDetail` carries its stderr. |

The last three exist so that a crash reports itself as a crash.  Chrome doesn't fail calls to a dead renderer - it stops answering them - so without a dedicated signal a crashed page looks exactly like an assertion that never came true, and sends you off to debug a test that was fine.

{% endraw  %}
