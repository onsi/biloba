---
name: biloba-testing
description: How to write and run Biloba's own Ginkgo test suite. Use when adding or modifying specs in this repo, asserting that a Biloba call should fail the test, working with the fixture server, or running the suite. Covers the run command, the failure-capturing gt/bilobaT harness, ExpectFailures, fixtures, and spec structure.
---

# Testing Biloba

All tests in this repo are **Ginkgo specs** (Gomega for assertions). There is no `go test`-style table testing here — write `Describe`/`Context`/`It`.

## Running the suite

The `Makefile` wraps the canonical invocations — prefer these:

| Command | What it runs | When |
|---|---|---|
| `make test` | headless (chrome-headless-shell), parallel + randomized | your default, every change |
| `make test-all` | `make test`, then the same suite in full ("new") headless google-chrome (`BILOBA_TEST_HIGH_FIDELITY=true`) | before changes touching tab/Chrome lifecycle — both lanes are what CI runs |
| `make stress-test` | 6 procs under moderate CPU/IO load (`stress`), 41 repeats, generous total budget | **only periodically, or when you suspect a change might be flaky** — it's slow and needs `stress` (`brew install stress`) |

Under the hood `make test` is just `ginkgo -r -p --randomize-all`. `-p` (parallel) is the realistic mode — Biloba is built for it (one shared Chrome, one isolated root tab per process); `--randomize-all` enforces spec independence.

`make stress-test` exists because Biloba's flakes are timing/concurrency races in the Chrome DevTools target lifecycle that a single clean run won't surface. It runs `ginkgo -procs=6 --repeat 40 --timeout=1500s --poll-progress-after=45s` under background `stress` load: the load perturbs scheduling so races show up, `--poll-progress-after` dumps the wedged goroutine stack within 45s of any hang, and the generous `--timeout` is a *total* budget across all repeats (so size it above repeats × per-run, or a healthy run looks like a timeout). Don't run it on every change — reach for it after touching tab create/close, `AllTabs`, `ConnectToChrome`, or anything in the chromedp bridge.

To focus while debugging, run in serial and optionally non-headless/interactive:

```
ginkgo --focus="..."                 # serial, easier to read
BILOBA_INTERACTIVE=true ginkgo       # headed; pauses on failure until ^C (serial, few specs)
```

## Suite setup (`biloba_suite_test.go`)

- A single shared `b *biloba.Biloba` is created in `SynchronizedBeforeSuite` (process 1 runs `SpinUpChrome`, every process runs `ConnectToChrome`).
- `b.Prepare()` runs in a `BeforeEach` decorated `OncePerOrdered` (so it doesn't reset between `It`s inside an `Ordered` container).
- Specs are served HTML fixtures from `./fixtures/*.html` by a `ghttp` server reachable at the package var `fixtureServer`. Add a `.html` file there when you need new DOM to test against.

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

## Asserting that a Biloba call SHOULD fail the spec

Biloba normally turns errors into Ginkgo failures via `GinkgoT().Fatalf`. In this suite, Biloba is wired to a custom `*bilobaT` (the package var `gt`) that **captures** `Fatal`/`Fatalf` into `gt.failures` instead of aborting the spec.

**There is no immediate mode for DOM reads/actions any more** — every DOM read, action, and capture is a matcher (see below), so those never touch `gt`. The `gt`-capture path is only for the calls that still act immediately: `Run`/`RunAsync`, `SendKeys`, `ClearSelection`, and the page/session/setup calls (cookies, storage, `Navigate`, screenshots, …). To test their failure behavior:

```go
It("fails when a cookie has no usable origin", func() {
	b.Navigate("about:blank")
	b.SetCookie(biloba.Cookie{Name: "user", Value: "Joe"}) // would normally fail the spec
	ExpectFailures(ContainSubstring("a cookie needs an origin"))
})
```

- `ExpectFailures(expected ...any)` asserts the captured failures match (each arg is a Gomega matcher or a string compared with `Equal`) and then clears the buffer.
- An `AfterEach` asserts `gt.failures` is empty — **if a spec triggers a Biloba failure and you don't consume it with `ExpectFailures`, the spec fails** with "Did you forget to call ExpectFailures?".

For **matchers** — i.e. every DOM read/action/capture — you don't go through `gt`; call `Match` directly and inspect the returned error. A malformed selector, an absent element, or a wrong-typed capture all surface here as a `(false, err)` failed attempt (which is exactly why they retry under `Eventually` instead of aborting):
```go
match, err := b.BeVisible().Match("#non-existing")
Ω(match).Should(BeFalse())
Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))

match, err = b.Exist().Match(b.XPath("//[blarg]"))       // malformed XPath now surfaces via the matcher
Ω(match).Should(BeFalse())
Ω(err).Should(MatchError(ContainSubstring("is not a valid XPath expression")))
```

To exercise a **capture matcher's** failure modes, drive it the same way: an absent element or a value that can't be coerced into the destination pointer returns `(false, err)` and (under `Eventually`) times out. You can also assert exact failure-message text for matchers via `matcher.FailureMessage(actual)` (see `HaveCount` specs).

## Spec-authoring idioms (reach for these before `b.Run`)

**Everything is a matcher — there is no immediate mode, so ALWAYS `Eventually`.** A bare selector is `Eventually`'s actual and the Biloba method supplies the matcher: `Eventually(sel).Should(b.Click())`, `Eventually(sel).Should(b.SetValue(3))`, `Eventually(sel).Should(b.BeVisible())`. Three matcher flavors:

- **`Have*` / `Each*` / `Be*` = ASSERT** — `b.HaveProperty`, `b.EachHaveAttribute`, `b.BeVisible`, `b.HaveCount`. Bare acts on the **first** match; `Each*` asserts over **all** matches.
- **`Get*` = CAPTURE** — the value is written into a trailing **pointer**, type-coerced: `Eventually(sel).Should(b.GetProperty("value", &v))`, `Eventually(sel).Should(b.GetAttribute("href", &s))`. A wrong/uncoercible type means the matcher never matches and `Eventually` times out.
- **action matchers** — `b.Click()`, `b.SetValue(...)`, `b.SetProperty(...)`, `b.Type(...)`, etc., all matcher-only.

Prefer `Eventually` over `Expect` everywhere (dogfood the philosophy); `Expect(sel).To(matcher)` still compiles and is fine where the element is already proven present.

`b.Run` is the escape hatch; most things people reinvent with it already exist as a matcher that polls cleanly under `Eventually`. Keep `b.Run` for genuinely app-specific state.

- **Counting:** `Eventually(sel).Should(b.HaveCount(7))` (or `b.HaveCount(BeNumerically(">", 10))`) — not `b.Run("...querySelectorAll(sel).length", &n)`. (There is no `b.Count`/`b.HasElement` — use `b.HaveCount`/`b.Exist`.)
- **Attributes/properties:** assert with `b.HaveAttribute`/`b.HaveProperty` (and `b.EachHaveAttribute`/`b.EachHaveProperty` over all matches); capture a value into a pointer with the `b.GetAttribute(name, &dest)`/`b.GetProperty(prop, &dest)` capture matchers — not `getAttribute`/property reads in JS.
- **Text:** `b.HaveInnerText`/`b.HaveTextContent` to assert, `b.GetInnerText(&s)`/`b.GetTextContent(&s)` to capture; the ordered text of a group is `Expect(".step").To(b.EachHaveInnerText("Pick", "Pay", "Done"))`. For **negation** ("nothing here says X"), use a text locator + `ShouldNot(b.Exist())`: `Eventually(b.ByTextContains("Draft").Within("#published-list")).ShouldNot(b.Exist())` — not a JS text scan.
- **Dismissing a popover/menu (click-away):** `Eventually(sel).Should(b.Click(b.At(x, y)))` is the blessed idiom — target a background region and offset onto the backdrop: `Eventually("body").Should(b.Click(b.At(5, 5)))`.

**Never put a side effect in an `Eventually`/`Consistently` body** — the body re-runs every poll, so an action matcher wrapped in a poll rapid-fires before state settles (a real footgun for cycling controls like a 3-way toggle). The body must be idempotent. To drive a cycling control to a target state, capture the current state, then click *once* and wait for the change before reconsidering:

```go
var theme string
for {
    Eventually("html").Should(b.GetAttribute("data-theme", &theme))
    if theme == "dark" {
        break
    }
    Eventually("#theme-toggle").Should(b.Click())
    Eventually("html").ShouldNot(b.HaveAttribute("data-theme", theme)) // wait for it to change before looping
}
```

## Other conventions

- Label a spec `no-browser` to skip the `b.Prepare()` in `BeforeEach` (used for specs that don't drive the browser).
- Put new specs in the `*_test.go` file matching the source file (`dom.go` → `dom_test.go`, etc.).
- `console.log`/`console.assert` from the page stream to the `GinkgoWriter`; a failing `console.assert` counts as a spec failure.
