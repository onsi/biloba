---
name: biloba-testing
description: How to write and run Biloba's own Ginkgo test suite. Use when adding or modifying specs in this repo, asserting that a Biloba call should fail the test, working with the fixture server, or running the suite (including the driver, parity, e2e, and npm packaging lanes). Covers the run commands, the failure-capturing gt/bilobaT harness, ExpectFailures, fixtures, and spec structure.
---

# Testing Biloba

Every Go test in this repo is a **Ginkgo spec** (Gomega for assertions). There is no `go test`-style table testing here — write `Describe`/`Context`/`It`. The TypeScript client's tests under `typescript/` are Vitest.

## Running the suite

The `Makefile` wraps the canonical invocations — prefer these:

| Command | What it runs | When |
|---|---|---|
| `make test` | headless (chrome-headless-shell), parallel + randomized | your default, every change |
| `make test-all` | `make test`, then the same suites, minus `engine` and `cmd/bilobad` (they always run the shell), in full ("new") headless google-chrome (`BILOBA_TEST_HIGH_FIDELITY=true`) | before changes touching tab/Chrome lifecycle, DOM interaction, focus, input, viewport, or scrolling — behavior differs between the lanes, and CI runs both |
| `make stress-test` | 6 procs under moderate CPU/IO load (`stress`), 41 runs, generous total budget | **only periodically, when you suspect a change might be flaky, or after adding specs that drive asynchronous page state** — it's slow and needs `stress` (`brew install stress`) |
| `make driver-test` | the Go driver packages (`./engine ./protocol ./cmd/bilobad`, including the generated-protocol and biloba.js drift specs) and the TypeScript unit suites | when touching `engine/`, `protocol/`, `cmd/bilobad/`, or `typescript/` |
| `make driver-parity` | the Go/TypeScript parity contract: a real `bilobad` driving a real shared Chrome, asserted against the same fixture from both languages. `BILOBA_TEST_HIGH_FIDELITY=true make driver-parity` runs it in full Chrome, as CI also does | same, plus before trusting a new vertical slice |
| `make driver-e2e` | the shipping topology: three vitest worker *processes*, one `bilobad` each, dealt across two shared Chromes | before anything touching session isolation, daemon lifecycle, or shared-browser attach/detach |
| `make packaging-check` | `make npm-pack` (the six npm packages, with `bilobad` cross-compiled), then installs the tarballs into an empty project the way a user would and runs `tsc`, `npx biloba install-chrome`, and one Vitest spec (`VITEST=vitest@3` to try another version) | when touching packaging, the `biloba` CLI, daemon resolution, `typescript/package.json`, or anything a fresh `npm install biloba` depends on — CI runs it on Node 20 + vitest@3 and Node 22 + vitest@latest |
| `make check-plugins` | both plugin manifests (`biloba-go` and `biloba-vitest`), versions, namespaces, skill names, and client-separation rules | whenever changing `plugins/`, marketplace metadata, docs links, or the release version |

Under the hood every Go target runs a named Ginkgo plan from `.ginkgo/plans.jsonc` (`make test` is `ginkgo -plan=test`; CI runs `ci` and `ci-high-fidelity`, and `stress`, `no-browser`, `driver`, `parity` back their targets). The `test` plan runs the root browser suite at 32 procs with `engine` beside it at 8, then the small suites (`protocol`, `cmd/bilobad`, the release tool) at 4, sized for 40 cores; `make` scales it with `-plan-proc-scale=fit` to this machine, or to `TEST_PROCS` procs when you set it (`make test TEST_PROCS=8`). To narrow a run, pass flags through make (`make test GINKGO_FLAGS='--focus=...'`) or type them after the plan (`.bin/ginkgo -plan=test -plan-proc-scale=fit --focus=...`). Parallel is the realistic mode — Biloba is built for it (a shared Chrome, one isolated root tab per process); `--randomize-all` enforces spec independence.

**The suite's Chrome count follows the machine.** `SpinUpChrome` launches one Chrome per four processes, at most one per eight cores (`engine.ChromeInstanceCount`, shared with `bilobad serve-browser`). On a many-core box `-p` therefore runs the suite on several Chromes (35 procs on 36 cores: five) while a laptop or CI runner gets one (so does a `BILOBA_INTERACTIVE` run: headful is automatically one Chrome, though an explicit count or the env var still wins). Run `BILOBA_CHROME_INSTANCES=1 ginkgo -p .` to prove the single-Chrome path on such a box, or `BILOBA_CHROME_INSTANCES=n` to force several on a small one. Only a `SpinUpChrome` in `SynchronizedBeforeSuite` launches several (`spinUpServesEveryProcess` in `biloba.go`), so the specs that spin up a Chrome of their own inside an `It` get one and write only their own process's connection file. `chrome_instances_test.go` stands in for process 1 with `SetSpinUpServesEveryProcessForTest(true)`, fakes the core count with `SetNumCPUForTest`, and works in a scratch directory (`inScratchDir`) so the files it writes for processes 1..N never replace the suite's own.

`make stress-test` exists because Biloba's flakes are timing/concurrency races in the Chrome DevTools target lifecycle that a single clean run won't surface. It runs the `stress` plan (`--procs` 6, `--randomize-all --repeat 40 --timeout=2400s --poll-progress-after=45s`) under background `stress` load: the load perturbs scheduling so races show up, `--poll-progress-after` dumps the wedged goroutine stack within 45s of any hang, and the generous `--timeout` is a *total* budget across all repeats (so size it above repeats × per-run, or a healthy run looks like a timeout). Don't run it on every change — reach for it after touching tab create/close, `AllTabs`, `ConnectToChrome`, or anything in the chromedp bridge, and after adding specs that drive asynchronous page state (network interception, fetch-then-render fixtures, anything with two DOM writes): it finds races in newly written specs that both normal lanes pass.

**Don't run two root-package `ginkgo` invocations from the same checkout at once** (say, a focused probe while `make test-all` runs in the background). `SpinUpChrome` writes `./.biloba-config-<process>` and its cleanup deletes it, so the second run's Chrome takes over — and then removes — the connection file the first run's specs read whenever they `ConnectToChrome` a fresh root. Those specs then panic on a nil `*Biloba`, which reads like a real regression. The `./engine` suite doesn't share the file.

To focus while debugging, run in serial and optionally non-headless/interactive:

```
ginkgo --focus="..."                 # serial, easier to read
BILOBA_INTERACTIVE=true ginkgo       # headed; pauses on failure until ^C (serial, few specs)
```

### The driver lanes, and why they refuse to skip

CI runs every one of these (`.github/workflows/test.yml`). Two rules keep them honest:

- **The engine suite fails rather than skips when it cannot get Chrome.** Process 1 resolves the
  binary through the same search the Go suite and `bilobad` use (explicit path →
  `BILOBA_CHROME_HEADLESS_SHELL` → `$PATH` → the newest build in the puppeteer/Biloba caches) and
  installs Chrome for Testing's stable shell when none is found. It is the only guard that
  `engine/biloba.js` and `engine/clock.js` still match the canonical `biloba.js` and `clock.js`, so a quiet skip there would let the
  copy drift unnoticed. If the install fails, run `make update-chrome`.
- **`typescript/test/parity.test.ts` fails rather than skips when `BILOBA_DAEMON_EXECUTABLE` is
  unset.** It is the only test that exercises the real daemon end to end; "4 skipped, exit 0" is
  indistinguishable from "4 passed" at a glance. Run it via `make driver-parity` (which builds the
  daemon first). To opt out on purpose, set `BILOBA_SKIP_PARITY=true`.

`bilobad` resolves Chrome itself, so neither lane needs a browser environment variable.

Two scheduled workflows watch for upstream changes. `chrome-tracking.yml` runs the Go suite daily
against whatever Chrome just shipped. `chromedp-tracking.yml` runs daily, checks whether a newer
chromedp or cdproto than `go.mod`'s has been released, and if so calls `test.yml` with
`chromedp: latest`. That input makes every job that builds Go code `go get` the newest versions
first (and skips the module-tidiness and docs jobs). It stays red until Biloba is ported to the new
versions, and a scheduled failure opens an issue titled "chromedp-tracking CI is failing".

`make driver-test` deliberately does *not* run `go generate ./engine` — regenerating
`engine/biloba.js` there would silently repair the drift the engine suite exists to catch. Run
`go generate ./engine` yourself after editing `biloba.js` or `clock.js`.

**Page-clock specs** (`clock_test.go`, `engine/clock_test.go`, and the "page clock" block of
`typescript/test/parity.test.ts`, which serves the same `fixtures/clock.html`) install the clock and `PauseAt` *before*
`Navigate`, so the fixture's timers are fake from the first line of the page and every assertion
is on exact fake times (`RunFor(300ms)` → exactly 18 animation frames).  A spec that lets time
flow waits on real time, so give its `Eventually` a few seconds rather than Gomega's 1s default.

### The e2e suite tests the real topology

`typescript/test/e2e/` is the only place the shipping arrangement — N worker processes, one daemon
each, shared Chromes — exists as such. `globalSetup` starts two Chromes in the main process
(`chromeInstances: 2` for three workers) and provides their connection; each test *file* becomes its
own forked worker with its own daemon, and `connect` deals it a Chrome by `VITEST_POOL_ID`.

- **`expectDealtChrome` proves the dealing.** Each worker finds which Chrome is showing its page
  (each page URL carries `?worker=<name>`; every Chrome lists its pages at `/json/list`), checks it
  is Chrome `(VITEST_POOL_ID - 1) mod 2`, and the rendezvous checks the three workers used both.
  Two workers share one Chrome, so the isolation assertions still cover two contexts in one browser.

- **The `rendezvous()` barriers in `test/e2e/harness.ts` are the proof of concurrency.** They order
  the workers so an assertion happens while the others are demonstrably live, and a serial run
  blocks until it times out, so a green run is evidence of the topology. If you add a worker file,
  update the expected count in every `rendezvous()` call — a stale count releases the barrier early
  and it quietly stops proving anything.
- **The isolation assertion is self-evidencing.** All three workers set `owner=<name>` on the *same*
  origin, so three different values coexisting is what browser-context isolation means.
- **`crash.e2e.test.ts` runs in a second vitest invocation with its own Chrome**, because it kills
  things on purpose. Its specs run in source order: the recoverable crashes first, killing Chrome
  last.
- **`cleanup.e2e.test.ts` runs beside it and proves nothing outlives the launcher.** A plain node
  process running the compiled client launches Chrome, then stops it, exits, or is killed; each must
  leave no Chrome and no profile directory. `processes.ts` finds a run's Chrome processes, by process
  group on macOS and Linux and by descent on Windows.
- **Every crash case pins a diagnosis.** A crash reported as an assertion timeout sends the reader to
  debug a test that was fine. The cases: a crashed renderer (`PAGE_CRASHED`, recoverable by
  navigating once Chrome has announced the crash, which the spec waits for), a dead browser (`BROWSER_GONE`), a worker killed without teardown (its daemon reaps
  itself; Chrome and the other workers are untouched), and Chrome unreachable at daemon startup
  (`DRIVER_CLOSED` with the daemon's stderr attached). Two of them carry timing bounds; don't loosen
  them. CDP stops answering calls against a dead renderer or browser instead of failing them, so a
  loose bound lets the crash come back as a timeout.

### Guards on the wire protocol

`protocol/` is the Go↔TypeScript boundary. Extend its guards rather than work around them:

- `protocol/encoding_test.go` marshals every response type and compares the keys that appear against
  the keys the **generated** TypeScript declares required. It catches `omitempty` on a struct (a
  no-op in Go: the field ships on every response while TypeScript calls it optional — make the Go
  field a pointer). When you add a wire field, add its type to the table.
- `typescript/test/protocol-golden.test.ts` asserts the goldens with `toEqual`, not
  `toMatchObject`, so a field the daemon starts or stops emitting fails.
- `protocol/generated_test.go` renders the generated TypeScript and golden frames from the Go wire
  structs and compares them with what is on disk. It deliberately doesn't ask git (that would pass a
  staged divergent file and fail a correctly regenerated working tree). After editing the wire
  structs, run `go generate ./protocol` and commit the generated files with the change.

Conventions the wire specs enforce:

- **A bad request costs the request, not the daemon.** One worker's daemon owns every session that
  worker drives, so an unknown method, mis-shaped params, a duplicate in-flight id, a zero id, or an
  unparseable frame body is answered as an error and the loop keeps going. Only a desynced stream
  (short read, bad length prefix) ends it. `protocol/stdio_test.go` pins each case with a
  `stillServing()` call afterwards — follow that shape.
- **A stub daemon and the real one answer to one contract.** `typescript/test/support/assertions.ts`
  holds the invariants a timed-out operation owes; both `client.test.ts` (fast, stub) and
  `parity.test.ts` (slow, real `bilobad`) assert through it. Generated types constrain the *shape* a
  stub can send, not its *behaviour* (it caught the stub reporting a timed-out click with an empty
  trajectory, which the real daemon cannot produce). Put invariants there and payload specifics at
  the call site.
- **Some failures are not worth retrying.** `engine.Poll` stops immediately on a fatal attempt error
  — the engine's counterpart to `gomega.StopTrying`, which the Go API uses for the same reason (a
  decode into the wrong pointer type, a missing baseline, a selector that will never parse). Mark one
  with `engine.Fatal(err)`, or give an `engine.Error` a code whose `Fatal()` is true (`CodeInvalidArgument` is one: an argument the caller got wrong never comes good, so something the page can still change, such as an attribute that is not valid JSON yet, is `CodeActionFailed`). Getting it
  wrong burns the whole budget and then blames the page with a *timeout*. A `ReferenceError` or
  `TypeError` is the ordinary shape of "not there yet" (biloba.js not installed, an element not
  rendered) and stays retryable; a `SyntaxError` can't start parsing later, so it is fatal, as is a
  malformed *expectation* (invalid `expectedJson` is the caller's bug).
- **Meaning goes on the wire, not into inference.** `evaluate` carries an explicit `invoke` flag
  rather than guessing from whether the argument array is empty. If you find yourself deriving one
  field's meaning from another's emptiness, add the field instead.

## Suite setup (`biloba_suite_test.go`)

- A single shared `b *biloba.Biloba` is created in `SynchronizedBeforeSuite` (process 1 runs `SpinUpChrome`, every process runs `ConnectToChrome`).
- `b.Prepare()` runs in a `BeforeEach` decorated `OncePerOrdered` (so it doesn't reset between `It`s inside an `Ordered` container).
- Specs are served HTML fixtures from `./fixtures/*.html` by a `ghttp` server reachable at the package var `fixtureServer`. Add a `.html` file there when you need new DOM to test against.
- `crossOriginFixtureServer` serves the same fixtures from another port — a different origin on the same site — for cross-origin iframe specs (`fixtures/frames.html?child=<url>` embeds any URL). Swap `127.0.0.1` for `localhost` to make it cross-*site*; whether that runs out of process depends on the lane (chrome-headless-shell keeps it in the tab's renderer, full Chrome doesn't). `frames_test.go`'s "Out-of-process iframes" container pins the out-of-process path in both lanes by starting its own `--site-per-process` chrome-headless-shell with `engine.StartBrowser` and connecting a fresh root to it with `biloba.ConnectToChrome(gt, biloba.BilobaConfigWithChromeConnection(...))`. Start that browser with `context.Background()`, not the node's `SpecContext`: the context ends with the node and takes the browser with it.

## Typical spec shape

```go
var _ = Describe("...", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())   // confirm the page is ready before exercising it
	})

	It("does the thing", func() {
		Ω("#hello").Should(b.BeVisible())
	})
})
```

Navigate, then `Eventually(<anchor>).Should(b.Exist())` to gate on readiness, then exercise behavior. `Ω` and `Expect` are interchangeable.

## Poll-by-default changes how you assert failures

**Biloba polls by default.** The fully-applied form of a DOM method (`b.Click("#go")`, `b.GetValue("#x")`) *waits*: it runs the method's matcher under `Eventually` bound to `gt`. Two consequences for specs:

- **A not-found / not-actionable call doesn't fail immediately.** It polls until a deadline and then surfaces a Gomega **"Timed out after…"** failure that wraps the matcher message (and, for a genuine JS error, the error text inside that wrapper). So drive these specs with a *short* timeout and assert the timeout substring, **not** an exact message:
  ```go
  b.WithTimeout(time.Millisecond * 60).GetInnerText("#non-existing")
  ExpectFailures(ContainSubstring("Timed out after"))
  ```
- **`b.Immediate()` acts once and fails fast** (it uses `Expect`, a single evaluation). Reach for it when you want to assert the bare matcher message without waiting out a poll:
  ```go
  Ω(b.Immediate().GetInnerText("#non-existing")).Should(Equal(""))
  ExpectFailures(ContainSubstring(`have property "innerText"`))
  ```

## Asserting that a Biloba call SHOULD fail the spec

This is the non-obvious part. Biloba normally turns errors into Ginkgo failures via `GinkgoT().Fatalf`. In this suite, Biloba is wired to a custom `*bilobaT` (the package var `gt`) that **captures** `Fatal`/`Fatalf` into `gt.failures` instead of aborting the spec. So to test Biloba's own failure behavior:

```go
It("errors when the selector is malformed", func() {
	b.HasElement(b.XPath("//[blarg]"))                       // would normally fail the spec
	ExpectFailures(ContainSubstring("is not a valid XPath expression"))
})
```

- `ExpectFailures(expected ...any)` is **`ConsistOf`-based**: it expects **one matcher per captured failure** (each arg is a Gomega matcher or a string compared with `Equal`), then clears the buffer. To assert **two substrings against a single failure**, pass one `SatisfyAll(...)`, not two args:
  ```go
  b.WithTimeout(time.Millisecond*60).SetValue("#non-existing", "foo")
  ExpectFailures(SatisfyAll(
  	ContainSubstring("Timed out after"),
  	ContainSubstring("could not find DOM element matching selector: #non-existing"),
  ))
  ```
- An `AfterEach` asserts `gt.failures` is empty — **if a spec triggers a Biloba failure and you don't consume it with `ExpectFailures`, the spec fails** with "Did you forget to call ExpectFailures?".
- **A spec under a `SpecTimeout` must not leave Biloba calls running.** On a timeout Ginkgo cancels the spec's `ctx` and waits out the grace period (30s by default); a node still running after that is left behind, and every failure it records goes into the shared `gt` while some later spec runs, which then fails in `AfterEach` for no reason of its own. So bind each Biloba call in such a spec to the context (`b.WithContext(ctx).Click(...)`, `tab.WithContext(ctx).Navigate(...)`, `Eventually(ctx, ...)`), which makes it return within the grace period. `ConnectToChrome` takes no context, so a spec that connects its own Biloba passes it a `bilobaT` of its own (`otherT := newBilobaT(GinkgoT())`) and asserts `otherT.failures` itself, as the "simulating multiple processes" download spec does. When a node is left behind anyway, the harness names that spec in the `AfterEach` and `ExpectFailures` failures of the specs that follow it on that process.

This `gt`/`ExpectFailures` path is also how you assert **hard errors from the four-bucket guards** — e.g. configuring a method that doesn't support a knob (`b.WithPolling(...).Navigate(...)`, `b.Immediate().Count(...)`) or configuring a bare matcher (`b.WithTimeout(d).Click()`). These are `gt.Fatalf` calls, so capture them with `ExpectFailures(ContainSubstring("does not support WithPolling"))` (or `ContainSubstring("returns a matcher")` for the bare-matcher guard). The `bareMatchers` table in `polling_guards_test.go` asserts that every matcher-returning `*Biloba` method rejects all four knobs, and a reflection spec fails if a new matcher is not in the table: add an entry (a thunk building the matcher, using the under-applied args for a dual method) when you add a matcher.

For **matchers**, you usually don't go through `gt` — call `Match` directly and inspect the returned error:
```go
match, err := b.BeVisible().Match("#non-existing")
Ω(match).Should(BeFalse())
Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
```

### The `FailureMessage` gotcha

gcustom matchers render their template from data populated **during `Match`**. So to assert a matcher's `FailureMessage`, reuse the **same matcher instance** the assertion already `Match`-ed — calling `FailureMessage` on a *fresh* matcher renders against empty data:
```go
m := b.EachBeVisible()
Ω(".non-existing").ShouldNot(m)                 // this Match populates m's template data
Ω(m.FailureMessage(".non-existing")).Should(ContainSubstring("Expected at least one element to match"))
```
(See the `HaveCount`/`EachBeVisible` specs.)

### Half-coverage of a two-sided API reads as coverage

A spec that composes a *view* (`Realistic()`, `WithTimeout(d)`, `WithPolling(d)`, `Immediate()`) with a method that registers or mutates state has two halves: the knob has to take effect, **and** the registration has to land on the tab. This spec proves only the first:

```go
It("fails the spec with a directive message when Await times out", func() {
    b.WithTimeout(60 * time.Millisecond).HoldResponse(ContainSubstring("/api/never-requested")).Await()
    ExpectFailures(ContainSubstring("Timed out after 60ms waiting for HoldResponse to intercept..."))
})
```

The URL is never requested, so registration is never exercised — `0 matching response(s) have been intercepted so far` sits in the expected output as a *success* condition. Registration through a view was broken at nine call sites while this spec stayed green.

The smell: **an assertion on a timeout, a status, an empty tally, or an error path, where the happy path it implies is never taken.** Ask of any zero in an expected output whether it could ever have been non-zero in this spec; if not, the spec is asserting its fixture rather than the code. The fix is a **second spec from the opposite direction** (one proves the deadline is honoured, another proves the handler fires), not a bigger assertion on the first.

## Spec-authoring idioms (reach for these before `b.Run`)

`b.Run` is the escape hatch; most things people reinvent with it already exist as a matcher that polls cleanly under `Eventually`. Keep `b.Run` for genuinely app-specific state.

- **Counting:** `Eventually(sel).Should(b.HaveCount(7))` (or `b.HaveCount(BeNumerically(">", 10))`) — not `b.Run("...querySelectorAll(sel).length", &n)`.
- **Attributes/properties:** `b.GetAttribute`/`b.GetProperty` (or the `b.HaveAttribute`/`b.HaveProperty` matchers) — not `getAttribute`/property reads in JS.
- **Text:** `b.HaveInnerText`/`b.HaveTextContent`; the ordered text of a group is `Expect(".step").To(b.EachHaveInnerText("Pick", "Pay", "Done"))`. For **negation** ("nothing here says X"), use a text locator + `ShouldNot(b.Exist())` — but **anchor the scope first**, because a `Within`/`Containing` whose scope doesn't resolve matches *nothing*, so the negation passes instantly and permanently against a page that never rendered the scope:
  ```go
  Eventually("#published-list").Should(b.Exist())                                   // the scope is real…
  Eventually(b.ByTextContains("Draft").Within("#published-list")).ShouldNot(b.Exist()) // …so this means something
  ```
- **Capturing a value you also assert on:** `Eventually(sel).Should(b.HaveAttribute("data-id", Not(BeEmpty())).Capture(&id))` — one read. Asserting and *then* calling the getter is two reads of a page that may have changed in between. Under `ShouldNot` nothing is captured (by design), so a spec that needs the value uses a `Should`.
- **Dismissing a popover/menu (click-away):** `b.Click(sel, b.At(x, y))` is the blessed idiom — target a background region and offset onto the backdrop: `b.Click("body", b.At(5, 5))`.

**Never put a side effect in an `Eventually`/`Consistently` body** — the body re-runs every poll, so a `b.Click` inside it rapid-fires clicks before state settles (a real footgun for cycling controls like a 3-way toggle). The body must be idempotent. To drive a cycling control to a target state, click *once* then wait for the change before reconsidering:

```go
for b.GetAttribute("html", "data-theme") != "dark" {
    before := b.GetAttribute("html", "data-theme")
    b.Click("#theme-toggle")
    Eventually(func() any { return b.GetAttribute("html", "data-theme") }).ShouldNot(Equal(before))
}
```

## On-failure artifacts adapt to the environment

Resolved in `ConnectToChrome`. Interactive human → inline screenshot, no outline, no disk. Automation (`automationDetected()` = `CI` set OR `agentdetection.IsAgent()`) → outlines on, inline off, screenshots to `defaultAutomationScreenshotsDir` (`./biloba-screenshots`) or `BILOBA_SCREENSHOTS_DIR`.

**Explicit `ConnectToChrome` options always win, per knob** — automation only fills knobs the suite left untouched (`failureOutlinesSet`/`inlineScreenshotsSet` track explicit). The boolean options are variadic positive-sense (`BilobaConfigFailureScreenshots`, `BilobaConfigFailureOutlines`, `BilobaConfigInlineScreenshots`, `BilobaConfigProgressReportScreenshots`, `BilobaConfigDebugLogging`) — no arg = `true`, pass `false` to disable (see `boolArg`). The struct fields are positive-sense too (`failureScreenshots`/`progressReportScreenshots`/`inlineScreenshots` default `true`, initialized in `newBiloba`).

Inline protocol is env-selected via `BILOBA_INLINE_SCREENSHOTS=iterm|kitty|sixel|none`. The gating lives in `attachFailureArtifactsIfFailed` (`biloba.go`); the detection seam is the `automationDetected` package var (override in tests via `SetAutomationDetectedForTest`). This suite pins it false in `biloba_suite_test.go` so inline specs are deterministic.

## Other conventions

- **Internal tests are Ginkgo specs too.** Specs in package `biloba` (the ones that reflect over unexported fields or exercise a pure function) import Ginkgo and Gomega under their **package names** rather than dot-importing, which is all it takes to avoid colliding with biloba's own exported names: `ginkgo "github.com/onsi/ginkgo/v2"` / `gomega "github.com/onsi/gomega"`, then `ginkgo.Describe`/`ginkgo.It`/`gomega.Expect`. Both test packages compile into one binary, so these run under the same `RunSpecs`. Label them `no-browser` if they never touch the browser. `tab_state_internal_test.go` is the model.
- Label a spec `no-browser` only if it never touches the browser. Under `--label-filter=no-browser` (or `make test-no-browser`, the fast Chrome-free loop) the root and engine suites start no Chrome, so `b` (and engine's `browser`) is nil: a labelled spec must not touch `b`, `ConnectToChrome` or `browser`. Such specs also skip the `b.Prepare()` in `BeforeEach`.
- Put new specs in the `*_test.go` file matching the source file (`dom.go` → `dom_test.go`, etc.).
- `console.log`/`console.assert` from the page stream to the `GinkgoWriter`; a failing `console.assert` counts as a spec failure.  Uncaught page exceptions stream there too, and land in the replayed console errors (`SafeAllTabConsoleErrorsForTest` reads that list); Chrome's own warning/error log entries stream but stay out of that list.
- Besides `./fixtures`, the fixture server answers `/status/<code>` with that status, `/redirect/<path>` with a 302 to `/<path>`, `/cached/<anything>` with a fresh value and `Cache-Control: max-age=3600` (use a unique path per spec), and `/hang` never answers (it holds the request until the browser gives up).
- **Testing what `Prepare` resets.** `fixtures/stragglers.html` logs, throws, and fetches from inside Prepare's `localStorage.clear()`, so a spec can produce events from the page a Prepare leaves behind. `LeakEmulationForTest` applies environment overrides without their `DeferCleanup`s, so a spec can check that Prepare clears them. A spec that needs to know Chrome really sent an event can register its own `engine.ListenTarget` after Biloba's (a target's listeners run in the order they were registered, before chromedp acts on a later message).
- **Source-level guard specs** live in `*_internal_test.go` (package `biloba`, labelled `no-browser`) and grep Biloba's own `*.go` for a class the compiler and `go vet` can't see: `format_verbs_internal_test.go` (a `%w` outside `fmt.Errorf`), `tab_state_internal_test.go` (a `Biloba` field a view copies rather than shares), `cdp_internal_test.go` (a `chromedp.Run`/`Do`/`Call(b.Context, ...)` with no deadline). When one fires, fix the code — reaching for the regex is only right if the exempt form is genuinely correct, and then say why in the failure message.
- **A stand-in for Chrome.** `internal/chrometest` makes the test binary itself act as a Chrome that hangs before its DevTools line and leaves a child behind (`Silent`), that exits at once (`Exiting`), or that wraps a real Chrome (`Wrapping`), keeps the arguments of every launch (`Launches`, `Profiles`), and lists the processes whose command line names a profile (`ProcessesNaming`). It works on Windows, where a `#!/bin/sh` script does not. The three stand-ins set an environment variable through `GinkgoT().Setenv`, so any other process the spec starts from the test binary acts the part too. `IsolateCaches` hides the machine's downloaded Chromes from a spec on every platform (setting only `HOME` does not on Windows). The TypeScript counterpart is `writeFakeDaemon` in `typescript/test/support/fake-daemon.ts`.
- **Windows.** CI's two Windows jobs run the `ci` plan, the TypeScript unit, parity and e2e tests, and the packaging check. The suites run there without `make` (`go run github.com/onsi/ginkgo/v2/ginkgo -plan=test -plan-proc-scale=fit`). Skip a spec by platform only for a reason that is true of the platform, and prefer asserting what the platform does (`runtime.GOOS == "windows"` in `realistic_test.go`'s middle click). Give Chrome a made-up host only with `ignoreSystemProxy` (`engine/frame_discovery_regression_test.go`): Windows' proxy detection can hold up the first request to a host that is not loopback for seconds.
- **Count round trips, don't guess them.** Prepare runs before every spec, so a command added to it is paid by the whole suite. `engine/prepare_cost_test.go` shows how to count: attach a second engine `Browser` to the suite's Chrome with a `DebugSink`, bracket the operation with marker evaluations (the sink is asynchronous), and match the `"method"` of each sent message. Assert `DebugDropped()` is zero so a full queue can't hide a command.
- **Simulating a fault beats reproducing one** when the real thing is slow or unrecoverable. The seams live in `export_test.go` and follow one shape — set, return a restore func, `DeferCleanup` it: `SetNavigationTimeoutForTest`, `SetTransientReadErrorForTest`, `SetCDPTimeoutsForTest` (shrinks the CDP backstop so a wedge spec runs in milliseconds), `SetWedgedCDPForTest` (a Chrome that accepts a command and never answers — a real wedged renderer would peg a CPU for the rest of the run), `SetGinkgoTakesCleanupForTest` (Ginkgo refusing a method's `DeferCleanup`, from a node that takes one). For the real refusal, call the method inside a `DeferCleanup` body: Ginkgo takes no cleanup in a cleanup node. Such a method's cleanup waits for the next `Prepare` (or the end of the suite) and puts back the spec's starting value, not the one it replaced. Reach for real Chrome when the fault is recoverable: the crash e2e (`typescript/test/e2e/crash.e2e.test.ts`) kills a renderer, waits for `PAGE_CRASHED`, and navigates it back. The Go suite's real-crash spec (the bottom of `cdp_test.go`) does the same on a `b.NewTab()`: it navigates to `chrome://kill`, which has the browser kill just that tab's renderer (the shared Chrome can't be SIGKILLed per tab, since CDP doesn't map tabs to pids), waits for `page_crashed`, then navigates and checks the tab works. Keep the wait: an older spec navigated before Chrome's late Linux announcement, the tab stayed dead, and its teardown failures leaked into the next spec. If the tab doesn't recover, the spec fails naming that and closes the tab so `Prepare` never sees it.
