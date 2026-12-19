---
name: write-tests
description: Author Biloba specs in a Go Ginkgo/Gomega suite — the dual immediate/matcher API (act now vs. return a matcher you poll with Eventually), capturing a matcher's observed value with .Capture instead of asserting-then-re-reading, first-vs-all naming, the navigate-then-readiness-anchor shape (gate on the DOM, then read GetLocation), selecting elements (CSS targeting stable hooks as the default, semantic role/text/label locators, anchoring a locator scope so a negative assertion isn't vacuous, the >>> piercing combinator, XPath), the interaction vocabulary (click variants, drag, scroll, tap, text selection), realistic mode for occlusion/hover smoke tests, visual regression with b.HaveScreenshot against a committed baseline, hermetic tests via request stubbing/aborting/modifying/holding, the GetJSValue app-state barrier (and when it gates nothing), multi-tab flows, cross-origin iframes (b.Frame frame handles), time-dependent UI with the page clock (b.InstallClock + PauseAt/RunFor/FastForward), and seeding state. Use when writing or reviewing Biloba browser tests.
---

# Writing Biloba specs

Assume a **Go/Ginkgo** suite, wired with `setup`, and apply the principles in `overview`. Method list → `api`. XPath → `xpath`. Flakes → `flaky-specs`. Docs: <https://onsi.github.io/biloba/#working-with-the-dom>. Sibling skills are named here without a prefix; invoke one with the same plugin prefix you loaded this skill under.

## RULE — get these two right in the first draft

1. **Selecting elements.** Default to **CSS on a stable `#id`/`[data-testid]`** you own, never a styling class. Reach for a **Locator** by role/name/text (`b.ByRole("button").WithName("Save")`, `b.ByText("Sign in")`) when you want to assert the user-perceivable thing (it doubles as an a11y guard) or when the visible label is the natural identifier.
2. **Assert observable outcomes** — visible text, counts, URL/title, network effects — not internal class/structure.

**Smells to catch in your own draft** (generic-automation muscle memory gets these wrong):

| Smell | Instead |
|---|---|
| `:nth-of-type`, `.btn-primary` | `b.ByCSS(sel).Nth(i)`, or a stable `#id`/`[data-testid]` |
| text-matching XPath | `b.ByText(...)` / `b.ByRole(...).WithName(...)` |
| `b.Run("...querySelectorAll(s).length")` | `b.HaveCount(...)` — reinventing a matcher |
| IIFE-wrapping a script to get `return` | `b.RunAsync` |
| `SetValue` when you meant keystrokes | `b.Type` |
| `b.Run(expr, &x)` then `Expect(x)` — single-shot read | `Eventually(b.Run).WithArguments(expr)` |
| matcher assertion, then a getter for the same value | `.Capture(&x)` on the matcher — one read |
| a guarded/conditional interaction ("click X only if…") | fix the spec's state determinism upstream → `flaky-specs` |

## The one pattern: dual, and poll-by-default

Most DOM methods have **two forms keyed on argument count**.

```go
// Fully applied → POLLS until ready, acts/reads exactly once, stops. The everyday form.
b.Click("#go")                     // polls until clickable, clicks once
b.SetValue("#name", "Jane")        // polls until settable, sets once
text := b.GetInnerText("#title")   // polls until present, reads once

// Under-applied → returns a matcher YOU poll. For a custom timeout, a Consistently, or .And().
Eventually("#go").Should(b.Click())
Eventually("#name").Should(b.SetValue("Jane"))
Eventually("#title").Should(b.HaveInnerText("Welcome"))
```

A fully-applied action dispatches **once** on the first success and stops — safe even on a **toggle**, no oscillation, no "fired a frame too early" race.

**Tune or opt out** with shallow `*Biloba` clones: `b.WithTimeout(5*time.Second).Click("#go")`, `b.WithPolling(d)`, `b.WithContext(ctx)`. `b.Immediate()` reverts to act-once/fail-fast — **you almost never want it**. Misapplying a knob (e.g. `WithPolling` on a snapshot, or any knob on the bare matcher form) is a hard error → four-bucket table in `api`.

**First-vs-all naming.** A bare method acts on the **first** match. Plural getters are **snapshots** (no poll — gate presence first); plural actions carry an **`Immediately` suffix** (act now, no poll; the long suffix is a deliberate "know what you're doing" smell). Matchers over all matches are `Each*` and **fail on zero matches**.

| first (polls) | all (snapshot / immediate) | matcher over all |
|---|---|---|
| `GetInnerText` | `CurrentInnerTextForEach` | `EachHaveInnerText` |
| `GetProperty` | `CurrentPropertyForEach` | `EachHaveProperty` |
| `Click` | `ClickEachImmediately` | — |

`EachHaveInnerText`/`EachHaveTextContent`'s sub-matcher and `.Capture` see a typed `[]string` (same slice their `Current*ForEach` getter returns) — `Equal([]string{...})` works. The generic `EachHaveProperty` hands over the raw JSON-decoded `[]any` (properties are heterogeneous) — `Equal([]string{...})` always fails there; reach for `HaveExactElements(...)`. Same shape as `EvaluateTo`'s raw-vs-typed asymmetry, below.

## The spec shape

```go
var _ = Describe("the search page", func() {
	BeforeEach(func() {
		b.Navigate("http://localhost:8080/search")
		Eventually("#results").Should(b.Exist()) // readiness anchor
	})

	It("finds matches", func() {
		b.SetValue("#q", "biloba")
		b.Click(b.ByRole("button").WithName("Search"))
		Eventually(".result").Should(b.HaveCount(BeNumerically(">", 0)))
	})
})
```

- `b.Navigate(url)` asserts the response was `200` (`NavigateWithStatus` for other codes).
- Pick a **stable, meaningful** anchor (a heading, a key container) with `b.Exist()`/`b.BeVisible()`.

**For an in-app navigation, gate on a DOM anchor and *then* read the location — don't poll the URL.** The URL flips the instant the router pushes it, so it's the weakest proof the destination rendered.

```go
b.Click("#submit")
Eventually("#dashboard-root").Should(b.Exist())     // proves the navigation landed…
Ω(b.GetLocation()).Should(HaveSuffix("/dashboard")) // …so this is a formality
```

`b.GetLocation()`/`b.GetTitle()` are polling getters honoring all four knobs, and a transient CDP error mid-navigation (`Inspected target navigated or closed`) is a retryable miss — so `Eventually(b.GetLocation)` is safe, just weaker.

## Pocket matcher cheat-sheet — reach here before `b.Run`

| Want to assert… | Matcher |
|---|---|
| present / visible | `b.Exist()` / `b.BeVisible()` |
| how many match | `b.HaveCount(BeNumerically(">", 0))`; distinct by key: `b.HaveDistinctCount("data-key", 3)` |
| visible text | `b.HaveInnerText("…")` / `b.HaveTextContent(…)` / `b.HaveText(…)` (whitespace-collapsed) |
| a DOM/JS property | `b.HaveProperty("href", …)` / `b.HaveClass("active")`; JSON attr `b.HaveJSONAttribute("data-state", HaveKeyWithValue(…))` (getter `b.GetJSONAttribute(sel, attr, &out)`) |
| actually clickable (visible+enabled+topmost) | `b.BeClickable()` |
| form value | `b.HaveValue(…)`; a `<select>`'s chosen label: `b.HaveValueLabel(…)` |
| tab URL / title / spawned tab | `b.HaveURL(…)` / `b.HaveTitle(…)` / `b.HaveSpawnedTab(…)`; getters `b.GetLocation()`/`b.GetTitle()` |
| the app applied a server response | `b.GetJSValue("window.__storeLog", &log)` — app-state barrier (below); *not* the DOM, *not* a Go-side HTTP read |
| a network request was made | `Eventually(b).Should(b.HaveMadeRequest(…))` |
| layout / box / scroll | `b.HaveBoundingBox(HaveField("Top", …))` / `b.HaveOffsetTopWithin(container, …)` / `b.HaveScrollOffset(…)`. `Box.Width`/`Height` = border-box; `ClientWidth`/`ClientHeight` = scrollbar-excluded content box |
| A relative to B | `b.BeAbove` / `BeBelow` / `BeLeftOf` / `BeRightOf` / `b.Encloses` / `b.Overlaps`; numeric `b.GetGapBetween(a,b)` → `BoxDelta`; three or more boxes in one read `b.GetBoundingBoxes(a, b, c)` / `b.HaveBoundingBoxes(…)` |
| on screen / document order | `b.BeInViewport()` (partial; `b.BeInViewport(b.Fully())` = whole box) / `b.BePrecededBy` / `b.BeFollowedBy` |
| computed style | `b.HaveComputedStyle(prop, …)` / `b.HaveComputedStyleNumeric(prop, …)`; color across syntaxes `b.HaveComputedStyle(prop, b.MatchColor("var(--tok)"))`; getters `b.GetComputedStyle`/`GetComputedStyleNumeric`/`NormalizeColor`; two elements agree `b.HaveSameComputedStyleAs(other, props...)`; a pseudo-element `b.ByCSS("#card").PseudoElement("::before")` as the selector of any of these (and nothing else) |
| zero-size boxes | a `width:0` separator or empty svg path: `b.GetBoundingBox(b.ByTestID("grip").AllowZeroSize())`, `Expect(tab).NotTo(b.Overlaps(grip))` (box reads only); an element with no layout box is an error for every geometry matcher, so a negation never passes unmeasured. `AllowZeroSize` is for elements laid out with zero size, not for ones with no box at all (`display: none`/`contents`, which the message names): assert on a child or use `Within`/`Exist` instead. `b.AllMatches(sel, b.AllowNoMatches(), b.SkipZeroSize())` for slots that may be empty or hold hidden members |
| scroll a target into view (instant) | `b.ScrollIntoView(sel)` — options `b.WithinScroller(container)`, `b.AtTopOffset(px)`, `b.Centered()`, `b.Aligned(block, inline)` (`biloba.ScrollStart`/`ScrollCenter`/`ScrollEnd`/`ScrollNearest`) |
| set / move a scroll position (instant) | `b.ScrollTo(sel, b.ScrollTop(y))` (`b.ScrollLeft(x)`; an axis left out is untouched; `b.ScrollTopMax()`/`b.ScrollLeftMax()` = the end) / `b.ScrollBy(sel, dx, dy)`; `"html"` is the page. Not `scrollTop +=` in `b.Run` |
| an arbitrary JS expression | `Eventually(expr).Should(b.EvaluateTo(matcher))` |
| it still *looks* like this | `b.HaveScreenshot("name")` against a committed baseline → `visual-assertions` |

- `EvaluateTo`/`Run` decode JS numbers to **float64** — `BeNumerically("==", n)`, not `Equal(intLiteral)`.
- **`BePrecededBy`/`BeFollowedBy` read subject-first**: `Eventually(X).Should(b.BeFollowedBy(Y))` ⇔ X comes **BEFORE** Y. A backwards one passes silently — also assert the inverse doesn't hold.
- **Geometry matchers error on a missing element**, so `Eventually(sel).ShouldNot(b.BeInViewport())` times out. Assert disappearance with `ShouldNot(b.Exist())` / `Should(b.HaveCount(0))`.

## `.Capture(&x)` — don't re-read what you just asserted on

```go
var blockID string
Eventually(".figure-frame").Should(b.HaveAttribute("data-block-id", Not(BeEmpty())).Capture(&blockID))
b.Click("#block-" + blockID)
```

Asserting and *then* calling the getter is two reads of a page that may have changed in between. `Capture` hands you the value from the winning read, decoded into your Go type, and writes only on a match (`ShouldNot` captures nothing). Value-less matchers (`Exist`, `BeVisible`, `BeInViewport`, the relational ones) and actions-as-matchers deliberately don't compile with it.

Decode rules (typed-decode mismatches, absent-vs-zero via `**T`, the new-matcher-each-time behavior, narrowing a JS object vs. a Biloba struct) → `flaky-specs` §1. Full capturable list → `api`.

## Selecting elements — the vocabulary

A `selector` is a **CSS string** (fastest; `:has()`; `>>>` pierces shadow/iframe), a **`Locator`** (`b.By*`; most resilient, slowest — full-document ARIA scan), or an **`XPath`** (`xpath`; axis/ordinal; pierces neither).

```go
b.Click("#go")                                     // CSS by id — the preferred default
b.Click("[data-testid=save]")                      // CSS by intentional test-id
Eventually("tr:has(td.overdue)").Should(b.Exist()) // CSS :has() — "the row that contains X"
b.Click(b.ByRole("button").WithName("Save"))       // Locator — role + accessible name (a11y guard)
b.Click(b.ByText("Submit"))                        // Locator — visible text (ByTextContains for substring)
b.SetValue(b.ByLabel("Email"), "jane@acme.com")    // Locator — a control by its label
b.Click(b.XPath("li").WithText("OK").Ancestor("ul"))// XPath — an axis query nothing else expresses
```

Constructors (each text-valued one has a `*Contains` variant): `b.ByRole`, `b.ByText`, `b.ByLabel`, `b.ByPlaceholder`, `b.ByAltText`, `b.ByTitle`, `b.ByTestID` (attr = `biloba.TestIDAttribute`, default `data-testid`), `b.ByCSS(sel)` (raw CSS into the algebra — the structural escape hatch). Locators resolve inside the browser in one pass, so their filters take strings, not Gomega matchers: `WithName(ContainSubstring("Acme"))` won't compile; write `WithNameContains("Acme")`. Refine a role with `.WithName(n)` (exact) or `.WithNameContains(n)` (substring), `.Level(n)`, or ARIA states `.Checked()`/`.Disabled()`/`.Expanded()`/`.Pressed()`/`.Selected()`.

Locators **compose**, and every filter accepts **any** selector (CSS/XPath/Locator):

```go
b.ByRole("listitem").ContainingText("Product 2")        // .ContainingText / .NotContainingText
b.ByRole("listitem").Containing(b.ByText("Delete"))     // .Containing / .NotContaining (a descendant)
b.ByRole("link").HavingAttribute("target", "_blank")    // .HavingAttribute / .NotHavingAttribute (name alone = present)
b.ByText("Save").Visible()                              // .Visible / .NotVisible (BeVisible's test): the shown one among copies
b.ByRole("button").And(".primary")                      // .And / .Or — intersection / union
b.ByRole("button").WithName("Delete").Within("#dialog") // .Within / .NotWithin
b.ByText("Item").Nth(2)                                 // .Nth(i) / .First() / .Last()
b.ByCSS(".story").Nth(1)                                // the 2nd .story
```

**Trap — an unresolved `.Within`/`.Containing` scope matches nothing, so a negative assertion is vacuous** — it passes instantly and forever if the scope never renders. Anchor the scope first:

```go
Eventually("#published-list").Should(b.Exist())                                       // the scope is real…
Consistently(b.ByTextContains("Draft").Within("#published-list")).ShouldNot(b.Exist()) // …so this bites
```

Locators **pierce open shadow roots automatically**; CSS needs `>>>` (one boundary each, open shadow / same-origin iframe only); XPath crosses neither. Nothing crosses into a **cross-origin** iframe (another port counts) — get a frame handle with `b.Frame(...)` instead (§ Cross-origin iframes).

```go
b.Click("my-widget >>> button.submit")
Eventually("#editor-frame >>> .toolbar .save").Should(b.Click())
```

Never fetch-then-act — pass the selector *into* the action so find-and-act is one atomic JS snippet.

## The interaction vocabulary

All dual unless noted; all work on both the fast and realistic tracks.

```go
b.DblClick(sel); b.RightClick(sel); b.MiddleClick(sel)
b.Click(sel, b.At(x, y))                          // click at a top-left-origin offset; canvas/map/slider
b.Click(sel, b.Shift(), b.Meta())                 // modifiers held; composes with b.At(...)
b.DragTo(source, target)                          // pointer-based drag — Eventually(src).Should(b.DragTo(tgt))
b.ScrollWheel(sel, deltaX, deltaY)                // +Y down, +X right
b.Tap(sel)                                        // touch tap; takes b.At(...), ignores modifiers
b.Focus(sel); b.Blur(sel); b.Hover(sel)           // Hover fires pointer events, NOT CSS :hover
b.BlurFocused()                                   // blur whatever has focus; a no-op when nothing does (one-shot, no knobs)
Eventually(b).Should(b.HaveNothingFocused())      // activeElement is null or <body>; a focused <iframe> counts as something
b.ScrollIntoView(sel, b.AtTopOffset(96))          // also b.WithinScroller(container)
b.ScrollIntoView(sel, b.Centered())               // block center, inline nearest; b.Aligned(block, inline) for others
b.ScrollTo(".scroller", b.ScrollTop(400))         // b.ScrollLeft(x) too; b.ScrollTopMax() = the end; "html" = the page
b.ScrollBy(".scroller", 0, -150)                  // instant; neither waits for the page's scroll event
b.Type(sel, "abc"); b.Type(sel, biloba.Keys.Enter)// real keystrokes — SetValue does NOT type
b.Type("textarea", biloba.Keys.Enter, b.Shift())  // Shift-Enter — modifiers work on the keyboard too
```

**Never write `b.Run("document.activeElement?.blur()")` or a hand-rolled `document.activeElement === document.body` check.** `b.BlurFocused()` blurs the focused element (a focused `<iframe>` too, from the parent; a no-op when nothing is focused) and `Eventually(b).Should(b.HaveNothingFocused())` asserts focus is gone, naming the element that still holds it. The two are separate on purpose: `BlurFocused` does not wait, so assert the page's own reaction to the blur, or add `HaveNothingFocused` when the focus itself is the point.

**`b.Type` is THE element-targeted keyboard method** — text, named `biloba.Keys.*`, and held modifiers. `b.Type(sel, payload...)` polls; `b.Type(payload)` returns a matcher (a lone string, or one-or-more `Keys.*`). Exact disambiguation → `api`.

`b.At(x,y)`/`b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` (⌘/Win) are **pointer options** on `Click`/`DblClick`/`RightClick`/`MiddleClick`/`Tap` — after the selector, or in place of it in the matcher form (`Eventually(sel).Should(b.Click(b.At(x,y), b.Shift()))`). The modifiers double as keyboard modifiers on `b.Type`/`b.SendKeysToWindowImmediately`, where `Ctrl`/`Alt`/`Meta` make a shortcut: `keydown`/`keyup` fire but there is no `keypress` and no text is typed (`Shift` alone still types).

**Two interactions don't poll — gate them by hand:** `b.SendKeysToWindowImmediately(...)` (focus-free global keystrokes — routes to the focused element, else `document`/window) and the `*Immediately` plural verbs.

```go
Eventually("input.search").Should(b.BeFocused()); b.SendKeysToWindowImmediately(biloba.Keys.Enter)
```

To send keys *into* an element use `b.Type(sel, ...)` — it focuses and polls. Reserve `SendKeysToWindowImmediately` for genuine global hotkeys.

**Fast interactions act in place** — `element.click()` after a visibility check, no `scrollIntoView`, no focus move — so a fast click never shifts the page out from under a scroll/layout assertion. Scroll-into-view comes only from `b.Realistic()` and from focus-bearing ops (`b.Focus`/`b.SetValue`/`b.Type`, because `.focus()` scrolls). If a scroll position moves around a fast click, the cause is app-side.

**`b.SetValue` and frameworks.** It writes through the input's native value setter, so it drives **controlled** React/Vue/Solid inputs (`onChange` fires, state updates) — no need to make an input uncontrolled. It does **not** blur, so an `onBlur` commit / inline-edit-unmount handler won't fire; pair with `b.Blur(sel)`.

**`<select>`.** `b.SetValue(sel, v)` matches the option's underlying **`value`**, not its visible label (`input`+`change` fire with `bubbles:true`, so React `onChange` runs — no realistic mode needed). Pick by label with `b.SetValue("#model", b.ValueLabel("Sonnet"))`. Assert the chosen label with `b.HaveValueLabel("Sonnet")` (a `[]string` for `<select multiple>`; `b.GetValueLabel` reads it) and the chosen value with `b.HaveValue(id)`.

### Selecting text (highlight / annotation / editor UIs)

Each produces a genuine `window.getSelection()` range and dispatches `mouseup`, so selection-driven toolbars fire.

```go
b.SelectText("#passage")                          // all of the element's text (dual, polls)
b.SelectText("#passage", "fox")                   // the first "fox"
b.SelectText("#passage", "fox", b.Occurrence(2))  // the 2nd "fox" (1-based)
b.SelectRange("#passage", 4, 9)                   // chars [4,9) across text nodes; fails if out of bounds
b.ClearSelection()

Eventually("#passage").Should(b.SelectText())                       // matcher forms
Eventually("#passage").Should(b.SelectText("fox", b.Occurrence(2))) // REQUIRES an explicit Occurrence
Eventually("#passage").Should(b.SelectRange(4, 9))
```

Read back what's selected: `Eventually("window.getSelection().toString()").Should(b.EvaluateTo("quick"))`.

## Asserting appearance → `visual-assertions`

When the contract really is "it still looks like this" (a chart, a themed rail, a print layout), `b.HaveScreenshot(name)` compares the subject against a **committed** baseline PNG. Always under `Eventually` — every attempt re-captures and re-compares, so the poll waits out font loading, a `ResizeObserver`, and rAF settling.

```go
Eventually(".chart").WithTimeout(10*time.Second).Should(b.HaveScreenshot("revenue-chart"))
Eventually(b).Should(b.HaveScreenshot("home", b.Mask(".relative-timestamp"), b.InColorSchemes("light", "dark")))
```

The **first run fails** — Biloba never writes a missing baseline and passes. Look at the `.actual.png` it wrote, then create the baseline with `BILOBA_UPDATE_SCREENSHOTS=1 ginkgo -r -p`. Baselines go in `./biloba-baselines` (commit them); the `.actual.png`/`.diff.png` a failure writes are gitignored artifacts. Options: `b.Mask`, `b.Tolerance`, `b.ChannelTolerance`, `b.Animated`, `b.InColorSchemes`. Animations, transitions, and the caret are frozen for you (inside open shadow roots too), and an update run settles the page before writing; scrollbars, cross-platform font rendering, and closed shadow roots are not covered — details in `visual-assertions`.

Keep it a wide net used narrowly: it fails on every change, intended or not. Text, counts, and state still belong to the ordinary matchers.

## Realistic mode — a handful of smoke tests → `realistic-mode`

`b.Realistic()` returns a `*Biloba` view of the **same tab** routed through real Chrome DevTools Protocol input: it scrolls into view, waits for stability, **refuses to click through an occluding overlay**, moves the **real pointer** (CSS `:hover` activates). Opt-in — it costs round-trips and can reintroduce timing flake, so quarantine it to smoke tests guarding a drag, an overlay, a `:hover` menu. No per-call decorator.

```go
b.Realistic().Click("#submit")                                   // inline
rb := b.Realistic(); rb.Hover(".menu"); rb.Click(".menu .item")  // per-spec

var _ = Describe("checkout (realistic)", Label("realistic"), func() {   // per-suite
    var rb *biloba.Biloba
    BeforeEach(func() { rb = b.Realistic() })
})
```

With the label, `ginkgo --label-filter='realistic'` runs only that lane; `'!realistic'` keeps it out of the fast inner loop. To merely *assert* an element isn't occluded, use `b.BeClickable()` — deterministic, no realistic round-trips.

## Prefer real backends; stub the network when you must

Favor real backends and fix flakes/perf there. When you must stub, stub only the endpoints you don't want to depend on — everything unmatched passes through.

```go
b.StubRequest(ContainSubstring("/api/users"), biloba.StubResponse{
	Body:    `[{"name":"Jane"},{"name":"Bob"}]`,
	Headers: map[string]string{"Content-Type": "application/json"},
})
b.Navigate("/app")
Eventually(".user").Should(b.HaveCount(2))
```

Stubs are per-tab and reset by `Prepare()`. Also `b.AbortRequest(url)`, `b.ModifyRequest(url).WithURL/.WithMethod/.WithHeader/.WithBody(...)`, and `b.ModifyResponse(url).WithStatus/.WithHeader/.WithBody/.Using(func(biloba.InterceptedResponse) biloba.StubResponse)`. All share one **first-match-wins** handler list. While interception is on Biloba disables the HTTP cache (a cached response raises no interception event), restoring it in `Prepare()`.

A response whose body Chrome won't hand over (a redirect's, most commonly) never reaches a `ModifyResponse` transform and is never held by a `HoldResponse` (below): Biloba continues it unmodified and the page follows it (a genuine read failure fails the request instead). `Count()` still ticks either way, and a hold counts it toward `PassedThrough()` like one that arrived at the `Limit`, so `Await()` never sees it. See `debug-failures` for the report entry this leaves on a spec that expected its handler to run.

Every registration returns a handle — `stub.Count()`/`abort.Count()`/`mod.Count()` — reporting how many dispatches *that handler* claimed. **Assert it fired:** `Eventually(stub.Count).Should(Equal(1))`. A typo'd URL otherwise matches nothing, passes through to the real network, and the spec passes for the wrong reason.

Three traps, detailed in `flaky-specs`:

- **Observe in order:** `Eventually(b).Should(b.HaveMadeRequest(...))` **first**, *then* `Eventually(b).Should(b.BeNetworkIdle())`. Idle means "nothing in flight right now", so alone it passes at t=0.
- **Handlers accumulate in an `Ordered` container** (`Prepare()` is `OncePerOrdered`), so an earlier `It`'s handler silently shadows a later identical one — sometimes a timeout, sometimes a spec that just passes. Request and response handlers are separate lists, but a stub or an abort still keeps a `HoldResponse` from firing.
- **Assert your own interception state** (`Eventually(hold.Count).Should(Equal(1))`) so you'd notice either.

**Waiting for the request your action triggered.** Don't add a busy flag to the app. In order of preference:

1. **Wait for the UI the response produces** (the row appears, the selection shows as selected). It is the barrier the user sees, and it catches apps that act before the response lands.
2. With no visible outcome, wait for the response itself: `Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/entries")).WithMethod("POST").WithStatus(201))`. Status is 0 until the response arrives.
3. `HaveMadeRequest` sees every request of the spec, so a **repeat** of an earlier request passes on the first one. Count instead:

```go
q := b.RequestMatching(ContainSubstring("/api/entries")).WithMethod("POST").WithStatus(201)
Eventually(func() biloba.Requests { return b.AllRequests().Filter(q) }).Should(HaveLen(2))
```

**`b.HoldResponse(url)` holds a real response hostage** so you can force an arrival order — the honest way to test optimistic-UI reconciliation, where the bug only shows when a stale response lands *after* the next action.

```go
hold := b.HoldResponse(ContainSubstring("/api/settings"))
b.Click("#refresh")            // fires the request…
hold.Await()                   // …blocks until its response is actually being held
b.Click("#rename")             // drive the app into the racy window
hold.Release()                 // now let the stale response land
Ω(hold.Count()).Should(Equal(1))
```

By default a hold freezes *every* matching response; `.Limit(n)` caps how many are held at once so a later match can fly straight past instead — how you express "hold save #1 while save #2 lands". Method shapes (`Await`/`Limit`/`Release`/`ReleaseNext`/`Count`/`Held`/`PassedThrough`) → `api`. The Limit/Release/ReleaseNext semantics, why `Count`/`Release` are facts about the network and not the page, and the tab-wide/URL-based sharp edge → `flaky-specs` §3.

## Seed state to skip slow flows

Navigate to a real origin first — `about:blank` can't hold cookies/storage.

```go
b.Navigate("/home")
b.SetCookie(biloba.Cookie{Name: "user", Value: "Joe"})
DeferCleanup(b.ClearCookies)
```

Or shortcut through your app's JS API:

```go
b.Run(b.JSFunc("(data) => { app.load(data); app.redraw() }").Invoke(fixture))
Eventually("#doc-name").Should(b.HaveInnerText("My Fixture Data"))
```

**`b.Run` returns the decoded value directly** — `n := b.Run("app.users.length")` feeds Gomega with no wrapper, `b.Run("expr", &typed)` decodes into a pointer, and there is no need for `runInt`/`runStr` helpers. It's a synchronous *expression*, so a top-level `return` is illegal — use `b.RunAsync` for `fetch`/`await`. Numbers decode to `float64`.

**Poll a `b.Run` read instead of snapshotting it.** It's a plain `func(string, ...any) any`, so it drops straight into `Eventually` — the antidote to the most common flake:

```go
Eventually(b.Run).WithArguments(`isReady()`).Should(BeTrue())
Eventually(b.Run).WithArguments(`document.querySelectorAll(".card").length`).Should(BeNumerically("==", 3))
```

**To pass Go values into the script, use `b.JSFunc("(sel, n) => ...").Invoke(sel, n)`**: it JSON-encodes the arguments, whereas `b.Run`'s extra argument is a decode target, and a script built with `%q` or `+` is not escaped for JavaScript (Go's `%q` is not JS escaping). `Eventually(b.Run).WithArguments(b.JSFunc(...).Invoke(...))` polls it. Or poll a closure that returns the decoded value. **A poll that spans a navigation** (a click that loads a new page, say) polls `b.RunErr` instead: `b.Run` fails the spec on any error, including the transient `Inspected target navigated or closed`, while `Eventually(b.RunErr).WithArguments(expr)` retries it.

**Don't hand-roll `getBoundingClientRect`/`scrollTop` through `b.Run`** — to write a scroll position use `b.ScrollTo`/`b.ScrollBy` (instant whatever the CSS `scroll-behavior`, and they return without waiting for the `scroll` event, so wait for what the page's handler does); to read one, the geometry getters (`b.GetBoundingBox`/`GetScrollOffset`/`GetOffsetTopWithin` + `Have*` matchers) wait for layout before reading; relational layout has the pairwise matchers, `b.GetGapBetween`, and `b.GetBoundingBoxes` for three or more; on-screen-ness `b.BeInViewport()`; document order `b.BePrecededBy`/`BeFollowedBy`; computed style `b.GetComputedStyle`, and `b.HaveSameComputedStyleAs(other, props...)` to compare two elements in one read. → `api`

## The app-state barrier: `b.GetJSValue`

`b.GetJSValue(expr[, &ptr])` polls `expr` until it is *defined* and returns it, retrying through both `undefined` and a thrown error; `null` is a legitimate value and returns immediately. Point it at a path the app writes — the only signal that proves the **browser** processed a response (the DOM may be the optimistic copy; a Go-side HTTP read bypasses the tab entirely).

```go
b.Run(`app.store.on("update", () => { window.__storeLog ??= []; window.__storeLog.push(app.store.state) })`)
b.Click("#save")
var log []string
b.GetJSValue("window.__storeLog", &log)   // blocks until the update actually lands
Ω(log).Should(HaveExactElements("saving", "saved"))
```

It gates on *definedness* and nothing else, so it barriers correctly here only because the subscriber creates the log **lazily** (the `??=`) — against a log the app creates **eagerly**, it's permanently vacuous. The eager-path fix (poll the predicate with `b.EvaluateTo`), the `EvaluateTo`/`Capture` decode asymmetry, and the cases where absence itself is meaningful (so `GetJSValue` is the wrong tool) → `flaky-specs` §3.

## Multi-tab flows

```go
tab := b.NewTab()                // isolated, incognito-like context; closed by Prepare()
login(b, "sally"); login(tab, "jane")
Eventually(userXPath.WithText("Jane")).Should(b.HaveClass("online"))
```

Tabs opened *by the page* (`target="_blank"`) are **spawned tabs**:

```go
tab.Click(linkXPath)
Eventually(tab).Should(tab.HaveSpawnedTab().WithURL("https://youtube.com/..."))
yt := tab.AllSpawnedTabs().Find(tab.TabMatching().WithURL("https://youtube.com/..."))
```

A DOM method always operates on the tab it's invoked on (`tab.Click`, not `b.Click`). Dialogs and downloads are per-tab too — register dialog handlers **before** the action that triggers them.

## Cross-origin iframes

A frame from another origin — a form on `localhost:3001` inside an app on `localhost:3000`, a payment widget — is out of reach of `>>>`, locators, and `b.Run` from the page. Ask for a **frame handle**: a `*Biloba` scoped to the frame's document, so the whole API works through it.

```go
checkout := b.Frame(b.FrameMatching().WithURL(ContainSubstring("/checkout")).WithDOMElement("#email")) // polls
checkout.SetValue("#email", "ada@example.com")
checkout.Realistic().Click("#pay")
Eventually("#receipt").Should(checkout.HaveInnerText(ContainSubstring("Paid")))
```

- `b.Frame` is the one-step wait-and-get — don't gate with `Eventually(b).Should(b.HaveFrame()...)` and then re-find with `b.AllFrames().Find(...)`. Use `WithDOMElement` so the frame is ready, not just present.
- Tab-level methods fail on a frame handle (`Navigate`, `Prepare`, `SetWindowSize`, cookie writes, `StubRequest`/`HoldResponse`/…, dialog handlers, downloads): call them on `b`. The tab's stubs and dialog handlers cover its frames.
- A handle belongs to one document. After the iframe navigates or is replaced (or the tab navigates) its calls fail with `frame_detached`; call `b.Frame(...)` again rather than reusing it.
- On a stale handle `HaveMadeRequest` and `BeNetworkIdle` stop polling with `frame_detached`; `AllRequests()` still returns the original document's requests.
- Realistic input inside a frame fails (and keeps polling) when something in the embedding page covers the frame — same contract as an overlay inside the page.
- Under full Chrome (`HighFidelityHeadless`) a **cross-site** frame runs out of process: same API, but screenshot its `iframe` element from the tab rather than the frame, and don't expect the tab's `StubRequest` to catch its requests.

## When Biloba can't express it

Realism (occlusion, scroll-into-view, real CSS `:hover`) → `b.Realistic()`. Real keystrokes → `b.Type`, not `SetValue`. Cross-origin iframes → `b.Frame(...)` (above). Geolocation, permissions, locale, time zone, offline/latency, and the HTTP cache → `b.SetGeolocation`/`SetPermissions`/`SetLocale`/`SetTimezone`/`SetNetworkState`/`SetOffline`/`SetCacheEnabled` (`api`). Time-dependent UI (a countdown, "5 minutes ago", a debounce, a session expiry) → the page clock, below. Everything else — a CDP feature without a wrapper — drop to chromedp via `b.Context` (`overview`). When you do, wrap it: `b.Context` carries no deadline, and Biloba's backstop covers only its own commands, so `ctx, cancel := context.WithTimeout(b.Context, 30*time.Second)` is what keeps a wedged Chrome from hanging the suite (derive from `b.Context`, not `context.Background()`, so the tab's executor stays in the chain). Propose an issue if a common pattern is missing.

## Time-dependent UI: the page clock

Don't wait real seconds for a timer, and don't race one. Install the page clock before `Navigate`, pause it, and move time yourself:

```go
clock := b.InstallClock(time.Date(2024, 2, 2, 8, 0, 0, 0, time.UTC))
clock.PauseAt(time.Date(2024, 2, 2, 8, 0, 0, 0, time.UTC))
b.Navigate(appURL + "/checkout")
Eventually("#hold-timer").Should(b.HaveInnerText("10:00"))

clock.RunFor(9 * time.Minute)               // every timer and frame that falls due, in order
Ω(b.GetInnerText("#hold-timer")).Should(Equal("1:00"))
clock.FastForward(time.Hour)                // like waking a laptop: each due timer fires once
Eventually("#hold-expired").Should(b.BeVisible())
```

Biloba itself stays on real time, so **polling never moves a paused clock**: `Eventually("#countdown").Should(b.HaveInnerText("9"))` with the clock paused times out (the failure says the clock is paused). Advance first, then assert. `SetFixedTime(t)` pins `Date` while timers run; `SetSystemTime(t)` moves the time without firing timers. CSS animations are not the clock's — those are the screenshot freeze's. Method details → `api`.

