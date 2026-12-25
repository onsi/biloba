# Biloba

Biloba is a browser-testing framework for Go. It builds on [chromedp](https://github.com/chromedp/chromedp) (and the Chrome DevTools Protocol) to bring stable, performant, automated browser testing to [Ginkgo](https://github.com/onsi/ginkgo) and [Gomega](https://github.com/onsi/gomega). It is authored by the same person who wrote Ginkgo and Gomega, and it is unapologetically Ginkgo/Gomega-native.

Pre-1.0: the public API may shift. Read `docs/index.md` for the canonical narrative documentation — it is the source of truth for mental models and intended usage.

## The three principles

Every design decision traces back to one of these. When in doubt, weigh changes against them:

1. **Performance via parallelization.** A shared Chrome (one, or a few for large parallel runs, by a rule both clients share); each Ginkgo parallel process drives its own isolated *root tab* (`b`), reused between specs via `b.Prepare()`. Creating tabs is cheaper than creating browsers; reusing a tab is cheaper than creating one.

2. **Stability via pragmatism.** Biloba favors a good-enough simulation over realistic emulation. A click is `element.click()` after synchronous, atomic visibility/enabled checks run *in the browser* — not scroll-into-view + compute centroid + dispatch mouse events across multiple async round-trips. Atomicity in single-threaded JS is what kills flakiness *within an attempt*; **poll-by-default** (every action/getter retries until the deadline — see the dual-API section) is what kills it *across* attempts. We knowingly trade away a class of realism bugs (occlusion, scroll) for speed and stability, and tell users they can drop to `chromedp` when they want the realistic path.

3. **Conciseness via Ginkgo and Gomega.** Biloba does not try to be a standalone library or work outside Ginkgo. Errors become test failures (most methods don't return errors). It hooks Ginkgo for screenshots-on-failure and progress reports, and streams `console.log` to the `GinkgoWriter`.

## Architecture

- **Go ⇄ browser bridge.** `biloba.js` installs a global `window._biloba` object on every page load. It exposes synchronous, atomic primitives (`exists`, `click`, `isVisible`, `setValue`, …). Go methods call them via `runBilobaHandler(name, selector, args...)` in `dom.go`, which JSON round-trips through `b.JSFunc("_biloba." + name).Invoke(...)`. **DOM interaction logic lives in JS; Go wraps it.** When you change behavior, the JS and Go sides move together.
- **Selectors.** A `selector any` is either a CSS string, or an `XPath` (a `string` type built by the `b.XPath()` DSL in `xpath.go`). The bridge prefixes `s` for CSS and `x` for XPath. Never fetch-then-act on an element handle — always pass a selector into the action so the find-and-act happens atomically in one JS snippet.
- **Frames.** `>>>` reaches same-origin iframes. A cross-origin iframe gets a *frame handle* — `b.Frame(query)` in Go, `session.waitForFrame()` in TypeScript — scoped to one frame document: evaluation is pinned to that document's JavaScript context (`engine.ScopeToFrameContext`), and a handle whose document is gone fails as stale rather than acting on its replacement. Same-process frames share their tab's renderer attachment, so pointer points and screenshot clips are translated into the tab (`engine/frame_geometry.go`, used by both clients) and tab-level commands are refused on a frame (`refusedOnFrame` in Go, `tabOnly` in the engine) — otherwise they would act on the embedding page. Out-of-process frames (full Chrome runs cross-site frames in their own target) are reached through an attachment to that target (`engine.AttachFrameTargetContext`). A frame feature lands in both clients together.
- **Tabs.** `b` is the reusable root tab (never closed). `b.NewTab()` makes an isolated tab (its own `BrowserContextID`, i.e. incognito-like). Spawned tabs inherit their opener's context. `b.Prepare()` closes everything but the root and resets state.
- **TypeScript client.** `typescript/` (the `biloba` npm package) spawns one `bilobad` (`cmd/bilobad/`) per Vitest worker and speaks the framed JSON protocol in `protocol/`, whose TypeScript types are generated from the Go wire structs (`go generate ./protocol`). `bilobad` drives Chrome through `engine/`, the runner-neutral core; Vitest's global setup launches the shared Chrome(s) with `bilobad serve-browser`, and each worker attaches to one by `VITEST_POOL_ID`. `engine/biloba.js` is a generated copy of `biloba.js` (and `engine/clock.js` of `clock.js`, the page clock): run `go generate ./engine` after editing either, so a change reaches both clients.
- **chromedp escape hatch.** Every tab exposes `b.Context`; Biloba deliberately does not hide chromedp/cdproto. CDP features Biloba doesn't wrap (e.g. CPU throttling) are expected to be done through `b.Context` until/unless Biloba grows native support. A feature one client has and the other lacks is a parity gap to close through a shared engine helper, not an escape-hatch recipe.

## The dual immediate/matcher API convention

This is the single most important pattern to preserve. **Biloba polls by default**. Many DOM methods have **two forms** keyed on argument count:

- **Fully-applied → POLLS, then fails the test on timeout.** `b.Click("#go")`, `b.SetValue("#x", 3)`, `b.GetProperty(sel, "href")`. These build the method's own matcher and run it through `Eventually` internally via `b.pollOrImmediate(selector, matcher)` (in `polling.go`), bound to `b.gt` (not the global fail handler). `b.Immediate()` is the opt-in escape hatch that reverts to act-once / fail-fast (`Expect`, single evaluation). The wait is tunable per-call with `b.WithTimeout(d)` / `b.WithPolling(d)` / `b.WithContext(ctx)` — shallow clone-with-a-flag views, exactly like `b.Realistic()`.
- **Under-applied → returns a Gomega matcher you poll.** `Eventually("#go").Should(b.Click())`, `Eventually("#x").Should(b.SetValue(3))`. The method calls `b.guardBareMatcher("Method")` here — you configure the `Eventually`/`Expect`, not the matcher, so `WithTimeout`/`Immediate`/etc. on this form is a hard error. Every other method that returns a matcher (`HaveValue`, `BeVisible`, …) guards the same way; the `bareMatchers` table in `polling_guards_test.go` enumerates them by reflection, so a new matcher without a guard fails the suite.

Matchers are built with `gcustom.MakeMatcher` and return `(bool, error)` (commonly via `bilobaJSResponse.MatcherResult()`), using `.WithMessage`/`.WithTemplate` for failure output. A matcher that *reads a value* off the page returns the concrete `*ValueMatcher` (`capture.go`) instead of `types.GomegaMatcher`, which is what gives it `.Capture(&x)` — the value from the winning read, so a spec never has to gate-then-re-read. Matchers that read no value, and the actions-as-matchers, keep the bare interface so `.Capture` does not compile on them; that distinction *is* the API. While polling, both `(false, nil)` (not ready) and `(false, err)` (genuine JS error) retry — errors surface inside Gomega's "Timed out after…" message at the deadline; only `Immediate()` fails fast on them.

**Not everything polls — the four-bucket model** (enforced by `b.guardConfig(name, allowed...)`): **polling** methods (dual actions + `Get*` value-getters) honor all four knobs; **waiting commands** (`Navigate`, screenshots) keep their own default deadline and honor only `WithTimeout`+`WithContext`; **snapshots** (`Current*ForEach`, `HasElement`, `Count`) and **one-shot mutations** (`SetCookie`, `Run`, …) reject every knob.

Underneath all four sits a deadline the buckets say nothing about: every command Biloba sends Chrome goes through `runCDP` (`cdp.go`), which bounds it so an unresponsive browser fails the spec instead of hanging the suite. It is a liveness backstop, not a wait — you don't configure it and `WithTimeout` doesn't shorten it, because on a polling method `WithTimeout` means "how long to keep retrying" and cutting each individual call would fail healthy-but-slow calls that Gomega accepts today. A new call into Chrome goes through `runCDP`, with one exception the file explains: a context must never bound the first `chromedp.Run` on it, since chromedp allocates the browser and target there and that context then owns them.

Also common: a `Get*`/`Current*ForEach`/`*Immediately` family — `Get*` (singular) **polls** the **first** match and returns its value; `Current*ForEach` is a no-poll **snapshot** over **all** matches (returns slices, empty when nothing matches); `*Immediately` acts on **all** current matches without polling (the double-suffix length is an intentional "know what you're doing" smell). The matcher counterpart `EachHaveFoo` asserts over all matches and **fails on empty** (≥1 match AND all satisfy — a vacuous pass is a footgun). The "first vs. all" and "poll vs. snapshot" distinctions are conveyed by the method name.

**A matcher that names a Go type in its doc must hand that type to the sub-matcher.** A specialization built on a generic matcher (`EachHaveInnerText` on `EachHaveProperty`) has to convert the raw JSON-decoded value the way its `Get*`/`Current*ForEach` twin does — `eachHaveProperty`'s `convert` hook is that seam. Skipping it produces the worst kind of bug: `Equal([]string{…})` against a `[]any` compiles, reads correctly, can never pass, and fails with two renderings that are character-identical apart from the type header. Where a generic matcher *can't* honestly convert (heterogeneous property values), say so in the doc and name the element-wise form (`HaveExactElements`) instead.

## Testing

**Every Go test is a Ginkgo spec** (the TypeScript client's tests under `typescript/` are Vitest). The `Makefile` wraps the canonical invocations: `make test` (standard headless parallel run — the `test` plan in `.ginkgo/plans.jsonc`, `ginkgo -plan=test`: the root browser suite and the other suites side by side, scaled to the machine's cores; lower it with `make test TEST_PROCS=8`), `make test-all` (also runs the high-fidelity google-chrome lane CI uses), and `make stress-test` (6 procs under `stress` load, 41 runs — for flushing out timing/concurrency races). `make driver-test`, `driver-parity`, `driver-e2e`, and `packaging-check` cover `engine/`, `protocol/`, `bilobad`, the TypeScript client, and the npm packages. Run `make stress-test` only periodically or when you suspect a change might be flaky; see the `biloba-testing` skill for details.

```
make test     # or: ginkgo -plan=test -plan-proc-scale=fit
```

Repo-specific testing conventions (see `biloba_suite_test.go`):
- A shared `b` is set up in `SynchronizedBeforeSuite` (spin up Chrome — or several, for a large run — on process 1, connect on all). `b.Prepare()` runs in a `BeforeEach` with `OncePerOrdered`.
- Specs serve HTML from `./fixtures/*.html` via a `ghttp` server at `fixtureServer`. Add a fixture file when you need new DOM to test against.
- Biloba is wired to a custom `*bilobaT` (`gt`) that **captures** `Fatal`/`Fatalf` into `gt.failures` instead of aborting. To assert that a Biloba call *should* fail the test, call it and then `ExpectFailures(<string or matcher>...)`. An `AfterEach` guards that every expected failure was asserted.
- Use the `no-browser` label only for specs that never touch the browser. Under a `no-browser` label filter the root and engine suites start no Chrome, so `b` (and engine's `browser`) is nil: a labelled spec must not touch `b`, `ConnectToChrome` or `browser`. `make test-no-browser` (or `--label-filter=no-browser`) is the fast, Chrome-free loop.
- Typical spec shape: `b.Navigate(fixtureServer + "/dom.html")`, then `Eventually("#anchor").Should(b.Exist())` to confirm the page is ready, then exercise behavior.

## Where things live

| Concern | Go | Test |
|---|---|---|
| Setup, config, Chrome lifecycle; how many Chromes a run launches (`ChromeInstances`, `BILOBA_CHROME_INSTANCES`; shared by both clients) | `biloba.go`; engine: `engine/instances.go`; TypeScript: `typescript/src/internal/browser-manager.ts` | `biloba_suite_test.go`, `chrome_instances_test.go`; `engine/instances_test.go`; `typescript/test/chrome-instances.test.ts` |
| Launching one Chrome, its retry, and ending what it leaves behind (by profile name on macOS/Linux, by job object on Windows); used by both clients | engine: `engine/launch.go`, `launch_unix.go`, `launch_windows.go`; TypeScript: `daemon-manager.ts`, `browser-manager.ts`; `cmd/bilobad/stdin.go` | `engine/launch_test.go`, `launch_windows_test.go`; `typescript/test/e2e/cleanup.e2e.test.ts` |
| CDP dispatch, the `runCDP` deadline backstop | `cdp.go` | `cdp_test.go`, `cdp_internal_test.go` |
| Poll config (`WithTimeout`/`WithPolling`/`WithContext`/`Immediate`) and `pollOrImmediate`; the four-bucket guards | `polling.go` | `polling_guards_test.go` |
| DOM query/interaction methods & matchers | `dom.go` | `dom_test.go` |
| Clicking, pointer interactions (buttons, modifiers, `At`), keyboard input, uploads | `clicks.go`, `keyboard.go`, `upload.go` | `interactions_test.go`, `keyboard_test.go` |
| Element/selector locators (`ByCSS`/`ByRole`/`ByText`/...) | `locator.go` | `locator_test.go` |
| Realistic interaction track (`Realistic`, scroll-into-view, real pointer/wheel events) | `realistic.go` | `realistic_test.go` |
| Low-level pointer handle (`Pointer`, `Pen`, `MoveTo`/`MoveToElement`/`Down`/`Up`) | `pointer.go`; engine: `DispatchPointerContext` in `engine/input.go`, `Session.Pointer` (TypeScript's state, held by the daemon) in `engine/pointer.go` | `pointer_test.go`; `engine/pointer_test.go` |
| Property get/set/match | `properties.go` | `properties_test.go` |
| Geometry getters/matchers (GetBoundingBox/GetScrollOffset/GetOffsetTopWithin, pairwise/viewport/document-order, GetComputedStyle) | `geometry.go` | `geometry_test.go` |
| Capturing a matcher's observed value (`*ValueMatcher`/`.Capture`) | `capture.go` | (exercised from each matcher's `*_test.go`) |
| Poll-trajectory failure artifact | `probe_trajectory.go` | `probe_trajectory_internal_test.go` |
| Accessibility tree outline (`A11yOutline`) | `a11y.go` | `a11y_test.go` |
| DOM outline failure artifact | `outline.go` | `outline_test.go` |
| Visual regression (`HaveScreenshot`, baselines, masking, the freeze) | `visual.go` | `visual_test.go` |
| Image diff + the failure diagnosis it renders | `visual_diff.go` | `visual_diff_internal_test.go` |
| Screenshots (capture, inline protocols, to-file) | `screenshots.go` | `screenshots_test.go` |
| Screencasts (`StartScreencast`, frame acks, Stop) | `screencast.go`; engine: `engine/screencast.go`, `Session.StartScreencast`/`StopScreencast` in `engine/screencast_session.go` (TypeScript collects frames in chunks; `screencastChunkOf` in `cmd/bilobad`) | `screencast_test.go`; `engine/screencast_session_test.go` |
| Window size | `windows.go` | `windows_test.go` |
| Emulation (`SetMedia`, `SetUserAgent`, geolocation, permissions, locale, time zone, network state, cache; device options live with `SetWindowSize`) | `emulation.go`; engine: `engine/emulation.go`, `engine/network_handlers.go` | `emulation_test.go` |
| Page clock (`InstallClock`, `*Clock`; fake timers for the page's code, vendored @sinonjs/fake-timers) | `clock.go`, `clock.js` (copied to `engine/clock.js` by `go generate ./engine`); engine: `engine/clock.go`; TypeScript: `installClock`/`clock()` in `typescript/src/internal/client.ts`, the `*_CLOCK*` lifecycle operations in `protocol/` and `cmd/bilobad/` | `clock_test.go`; `engine/clock_test.go`; `typescript/test/parity.test.ts` |
| XPath DSL | `xpath.go` | `xpath_test.go` |
| Tabs / spawned tabs, per-tab listener setup; dropping events from the page a Prepare left behind | `tabs.go`, `listeners.go`; engine: `engine/boundary.go` (`DocumentBoundary`) | `tabs_test.go`, `prepare_test.go`; `engine/boundary_internal_test.go` |
| Cross-origin iframes (`Frame`/`HaveFrame`/`AllFrames`, frame handles, tab-only refusals) | `frames.go`; engine: `engine/frame.go`, `engine/frame_context.go`, `engine/frame_geometry.go` | `frames_test.go`; `engine/frame*_test.go` |
| Dialogs | `dialog_handling.go` | `dialog_handling_test.go` |
| Downloads | `downloads.go` | `downloads_test.go` |
| Cookies (get/set/clear) and cookie matchers (`HaveCookie`, `HaveNumCookies`) | `cookies.go`, `cookie_matchers.go` | `cookies_test.go` |
| Local/session storage | `storage.go` | `storage_test.go` |
| Network requests/stubbing/matchers | `network.go` | `network_test.go` |
| Arbitrary JS (`Run`, `JSFunc`, `JSVar`, `EvaluateTo`) | `javascript.go` | `javascript_test.go` |
| Navigation, console/stack-trace logging, console and page-error snapshots (`AllConsoleMessages`/`AllPageErrors`); the engine's Prepare boundary for the previous document's late events | `navigation.go`, `logging.go`; engine: `engine/console.go`, `engine/page_errors.go`, `engine/boundary.go` | `navigation_test.go`, `logging_test.go`; `engine/observations_test.go` |
| chrome-headless-shell resolution (`BILOBA_CHROME_HEADLESS_SHELL`) | `headless_shell.go` | `headless_shell_test.go` |
| Full-Chrome resolution for high-fidelity/headful (`BILOBA_CHROME`; `engine.LocateFullChrome` serves both clients) | `biloba.go` (`SpinUpChrome`); engine: `engine/chrome.go` | `full_chrome_test.go`; `engine/chrome_test.go` |
| Browser-side primitives | `biloba.js` (copied to `engine/biloba.js` by `go generate ./engine`; captures the real timers so Biloba stays on real time under the page clock) | (exercised via Go tests) |
| TypeScript client, daemon, engine, wire protocol | `typescript/`, `cmd/bilobad/`, `engine/`, `protocol/` | `typescript/test/`, each package's `*_test.go` (`make driver-test`) |

The backlog is GitHub issues on `onsi/biloba`; the `TODO` file predates them and is historical.

## Conventions

- Keep docs in sync by client: Go/Ginkgo/Gomega behavior belongs in `docs/index.md` and godoc comments; TypeScript/Vitest behavior belongs in `docs/vitest.md` and `typescript/README.md`. Shared engine or protocol behavior may require both. Add user-facing changes under `## Unreleased` in `CHANGELOG.md` as you go (keep entries brief).
- **Three skill surfaces — keep the affected ones current.** (1) Repo skills under `.claude/skills/` drive work on Biloba itself. (2) `plugins/biloba-go/skills/` ships Go/Ginkgo/Gomega guidance. (3) `plugins/biloba-vitest/skills/` ships TypeScript/Vitest guidance. Gomega skills name their siblings without a plugin prefix (and carry the note saying to reuse the prefix they were loaded under); Vitest skills use the `biloba-vitest:` prefix. Update only the client(s) whose public behavior changed; if engine/protocol behavior is observable through both clients, update both plugins in the same change. Never route a Gomega skill to a Vitest skill or vice versa. Within a plugin, facts in `write-tests`, `overview`, diagnostics/flake guidance, and any API reference must agree. Run `make check-plugins` before handing off.
- **Never release.** Onsi releases by running the Release workflow (`release.yml`, a `workflow_dispatch` with a patch/minor input): it tests, moves `## Unreleased` into a versioned section, bumps `BILOBA_VERSION`, runs `make sync-plugin-versions` (both plugin manifests plus `typescript/package.json`), tags, creates the GitHub release with `bilobad` binaries, and publishes the npm packages. Only the supervising session (the one Onsi talks to) may run it (`gh workflow run release.yml -f bump=patch|minor`), and only when Onsi asks for that release, in the terminal or in a journey; otherwise never, and no subagent ever. Your job: add brief entries under `## Unreleased` in `CHANGELOG.md` (under `### Features` or `### Fixes`; a raised minimum for a dependency or the `go` directive goes under `### Maintenance`, since it is not a breaking change). Never edit a released section, never bump `BILOBA_VERSION` by hand, and never tag, create a release, or `npm publish` by hand; the workflow does those.
- Match the surrounding style: terse godoc on exported symbols ending with a link to the docs section; JS in `biloba.js` is dense and functional (`one(...)`/`each(...)` combinators) — follow it.
- On-failure artifacts adapt to human vs CI/agent environments; the rules and test seams are in the `biloba-testing` skill.
