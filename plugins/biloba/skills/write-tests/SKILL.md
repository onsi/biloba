---
name: write-tests
description: Author good Biloba specs in your own Ginkgo/Gomega suite — the everything-is-a-matcher API (always poll with Eventually; Get* capture matchers vs Have*/Each*/Be* assertions), first-vs-all naming, the navigate-then-readiness-anchor shape, selecting elements (CSS targeting stable hooks as the default, semantic role/text/label locators, the >>> piercing combinator, XPath), the interaction vocabulary (click variants, drag, scroll, tap), realistic mode for occlusion/hover smoke tests, hermetic tests via request stubbing/aborting/modifying, multi-tab flows, and seeding state. Use when writing or reviewing Biloba browser tests.
---

# Writing Biloba specs

Assumes Biloba is already wired into the suite (`biloba:setup`) and you know the principles (`biloba:overview`). For the full method list see `biloba:api`; for XPath see `biloba:xpath`. Docs: <https://onsi.github.io/biloba/#working-with-the-dom>.

## RULE — two decisions to get right on the first draft

1. **Selecting elements.** Interactions and user-facing things → a **Locator** by role/name/text (`b.ByRole("button").WithName("Save")`, `b.ByText("Sign in")`), which doubles as an a11y guard. Structural/state hooks you own → **CSS on a stable `#id`/`[data-testid]`**, never a styling class.
2. **Assert observable outcomes** — visible text, counts, URL/title, network effects — not internal class/structure.

**Smells** to catch in your own draft (the wrong-from-generic-automation-muscle-memory moves): positional/styling-class CSS (`:nth-of-type`, `.btn-primary`); text-matching XPath where `b.ByText`/`b.ByRole().WithName` fits; reinventing a matcher with `b.Run` (`querySelectorAll(...).length` instead of `b.HaveCount`); IIFE-wrapping a script for `return` (use `b.RunAsync`); `SetValue` when you meant keystrokes (use `b.Type`); a **single-shot read** — `b.Run(expr, &x)` immediately followed by `Expect(x)` — which races any async settle (poll it: `Eventually(b.Run).WithArguments(expr)`; see flaky-specs below).

## The one pattern to internalize: everything is a matcher

**Every DOM read, action, and assertion is a Gomega matcher. Biloba never polls itself — you *always* wrap it in `Eventually` (or `Consistently`/`Expect`).** There is no "immediate" form that acts now: the selector is `Eventually`'s actual, and the matcher does the find-and-act atomically on each poll.

```go
Eventually("#go").Should(b.Click())            // poll until clickable, click once, stop
Eventually("#name").Should(b.SetValue("Jane")) // poll until settable, set once
Eventually("#title").Should(b.HaveInnerText("Welcome"))
```

There are **three matcher flavors**:

- **Action matchers** — `Click`, `DblClick`, `SetValue`, `Type`, `DragTo`, `ScrollWheel`, `SelectText`, `Focus`, … : `Eventually(sel).Should(b.Click())`. The matcher folds readiness-waiting into the action: it **polls until the element exists and is clickable (visible + enabled), dispatches exactly one atomic click on the first success, then succeeds and stops.** It does *not* re-fire on later polls, so it is **safe even on a toggle** — there is no oscillation, because the successful dispatch is what ends the poll.
- **Assert matchers** — `Have*` / `Each*` / `Be*` : `Eventually(sel).Should(b.HaveInnerText("Welcome"))`.
- **Capture matchers** — `Get*` (`GetProperty`, `GetAttribute`, `GetValue`, `GetInnerText`, `GetTextContent`, `GetLocation`, `GetTitle`) : the selector is the actual; a **trailing pointer** receives the value, type-coerced. An absent element or missing value **retries**; a wrong/uncoercible destination type never matches and **times out** with a clear message — so a capture inside `Eventually` waits out async settle instead of snapshotting a racing read.

  ```go
  var s string
  Eventually("#title").Should(b.GetInnerText(&s))         // capture text into &s
  Eventually("a.cta").Should(b.GetAttribute("href", &s))  // an attribute
  var qty int
  Eventually("#qty").Should(b.GetValue(&qty))             // current form value, coerced to int
  var title string
  Eventually(b).Should(b.GetTitle(&title))                // page-level: b is just the carrier actual
  ```

  `GetLocation`/`GetTitle` are **page-level** (no selector) — pass `b` as `Eventually`'s actual; the matcher ignores it and reads the page each poll. `b.InvokeOn`/`b.InvokeWith` call a method (or arbitrary callable) on the matched element and follow the **same trailing-pointer convention** — the *last* arg captures the return value; pass `nil` to discard it:

  ```go
  var names []string
  Eventually(sel).Should(b.InvokeOn("getAttributeNames", &names))           // capture the return value
  Eventually(sel).Should(b.InvokeOn("setAttribute", "data-age", "17", nil)) // method args, discard return
  var n int
  Eventually(sel).Should(b.InvokeWith("el=>el.children.length", &n))
  ```

  Capture coerces the JS return value (string/number/bool/array → your pointer's type). A host object whose fields live on a prototype — notably a `DOMRect` from `getBoundingClientRect()` — serializes to `{}`, so capture the scalar you need or return a plain object literal: `b.InvokeWith("el=>{const r=el.getBoundingClientRect();return {top:r.top,left:r.left}}", &box)`.

**The matcher form has no downside — there is no immediate form to weigh it against.** Firing a read or action a frame too early (right after a re-render, a list load, an injected node) used to no-op or hit a stale element and surface the failure downstream; with everything polling inside `Eventually`, that footgun is gone by construction. Full catalog of remaining flake smells + fixes: `biloba:flaky-specs`.

**First-vs-all naming.** A bare matcher acts on / asserts the **first** match; the `Each*` sibling asserts over **all** matches (and fails when nothing matches): `HaveInnerText` vs `EachHaveInnerText`; `HaveProperty` vs `EachHaveProperty`; `HaveAttribute` vs `EachHaveAttribute`; `HaveClass` vs `EachHaveClass`. The name tells you which. (Capture matchers have only a first-match form — to read *every* match, assert with an `Each*` matcher instead.)

## The spec shape

Navigate, gate on a **readiness anchor**, then exercise behavior:

```go
var _ = Describe("the search page", func() {
	BeforeEach(func() {
		b.Navigate("http://localhost:8080/search")
		Eventually("#results").Should(b.Exist()) // page is ready once this appears
	})

	It("finds matches", func() {
		Eventually("#q").Should(b.SetValue("biloba"))                    // matcher form — the default
		Eventually(b.ByRole("button").WithName("Search")).Should(b.Click())
		Eventually(".result").Should(b.HaveCount(BeNumerically(">", 0)))
	})
})
```

- `b.Navigate(url)` also asserts the response was `200` (use `NavigateWithStatus` for other codes).
- Pick a **stable, meaningful** anchor (a heading, a key container) — `b.Exist()` or `b.BeVisible()`.
- **Assert on observable outcomes**, not implementation: visible text (`HaveInnerText`/`HaveText`), counts (`HaveCount`), URL/title (`HaveURL`/`HaveTitle`), or network effects (`HaveMadeRequest`).

**Pocket matcher cheat-sheet** — reach here before `b.Run`:

| Want to assert… | Matcher |
|---|---|
| element is present / visible | `b.Exist()` / `b.BeVisible()` |
| how many match | `b.HaveCount(BeNumerically(">", 0))` |
| visible text | `b.HaveInnerText("…")` / `b.HaveText(…)` (textContent) |
| a DOM/JS property | `b.HaveProperty("href", …)` / `b.HaveClass("active")` |
| it's actually clickable (visible+enabled+topmost) | `b.BeClickable()` |
| form value | `b.HaveValue(…)` (also `b.HaveSpawnedTab`, `b.HaveURL`, `b.HaveTitle`) |
| a network request was made | `Eventually(b).Should(b.HaveMadeRequest(…))` |
| an arbitrary JS expression | `Eventually(expr).Should(b.EvaluateTo(matcher))` |

To **capture** a value rather than assert it, reach for the `Get*` matchers with a trailing pointer — `Eventually(sel).Should(b.GetProperty("value", &v))`, `b.GetAttribute("href", &s)`, `b.GetValue(&v)`, `b.GetInnerText(&s)`, `b.GetTextContent(&s)`, and the page-level `b.GetLocation(&url)`/`b.GetTitle(&t)`.

`EvaluateTo`/`Run` JSON-decode numbers to **float64** — assert with `BeNumerically("==", n)`, not `Equal(intLiteral)`.

## Selecting elements — the vocabulary

The *decision* is the RULE above; here are the mechanics. A `selector` is a **CSS string** (fastest; `:has()`; pierces shadow/iframe via `>>>`), a **semantic `Locator`** (`b.By*`; most resilient, slowest — full-document ARIA scan), or an **`XPath`** value (`biloba:xpath`; axis/ordinal/`text()` queries; pierces neither boundary).

```go
Eventually("#go").Should(b.Click())                                       // CSS by id — stable hook (preferred default)
Eventually("[data-testid=save]").Should(b.Click())                        // CSS by intentional test-id
Eventually("tr:has(td.overdue)").Should(b.Exist())                        // CSS :has() — "the row that contains X"
Eventually(b.ByRole("button").WithName("Save")).Should(b.Click())         // Locator — role + accessible name (a11y guard)
Eventually(b.ByText("Submit")).Should(b.Click())                          // Locator — visible text (b.ByTextContains for substring)
Eventually(b.ByLabel("Email")).Should(b.SetValue("jane@acme.com"))        // Locator — a form control by its label
Eventually(b.XPath("li").WithText("OK").Ancestor("ul")).Should(b.Click()) // XPath — axis query no CSS/locator expresses
```

**Locator constructors** (each text-valued one has a `*Contains` variant): `b.ByRole`, `b.ByText`, `b.ByLabel`, `b.ByPlaceholder`, `b.ByAltText`, `b.ByTitle`, `b.ByTestID` (attr = `biloba.TestIDAttribute`, default `data-testid`). Refine a role with `.WithName(n)`, `.Level(n)` (heading), or ARIA states `.Checked()`/`.Disabled()`/`.Expanded()`/`.Pressed()`/`.Selected()`.

Locators **compose** — and the filters/combinators accept **any** selector (CSS/XPath/Locator), so pathways mix:

```go
b.ByRole("listitem").ContainingText("Product 2")             // .ContainingText / .NotContainingText
b.ByRole("listitem").Containing(b.ByText("Delete"))          // .Containing / .NotContaining (a descendant)
b.ByRole("button").And(".primary")                           // .And / .Or — set intersection / union
b.ByRole("button").WithName("Delete").Within("#dialog")      // .Within(scope)
b.ByText("Item").Nth(2)                                      // .Nth(i)/.First()/.Last() — ordinal
```

Locators **pierce open shadow roots automatically** (no `>>>`); CSS needs the `>>>` combinator (one boundary each, open shadow / same-origin iframe only); XPath crosses neither.

```go
Eventually("my-widget >>> button.submit").Should(b.Click())
Eventually("#editor-frame >>> .toolbar .save").Should(b.Click())
```

Never fetch-then-act — always pass the selector *into* the action so find-and-act is one atomic JS snippet.

## The interaction vocabulary

`b.Click` is the everyday verb: `Eventually(sel).Should(b.Click())`. The fuller set — all matchers, all working on both the fast and realistic tracks:

```go
Eventually(sel).Should(b.DblClick())                        // also b.RightClick(), b.MiddleClick()
Eventually(sel).Should(b.Click(b.At(x, y)))                 // click at top-left-origin offset; canvas/map/slider
Eventually(sel).Should(b.Click(b.Shift(), b.Meta()))       // modifiers held; composes with b.At(...)
Eventually(src).Should(b.DragTo(targetSel))                 // pointer-based drag (target selector is the matcher arg)
Eventually(sel).Should(b.ScrollWheel(deltaX, deltaY))       // wheel/scroll, +Y down +X right
Eventually(sel).Should(b.Tap())                             // touch tap; takes b.At(...), ignores modifiers
Eventually(sel).Should(b.Type("abc"))                          // real keystrokes (SetValue does NOT type)
Eventually(sel).Should(b.Type("x", biloba.Keys.Enter, b.Shift())) // text + named keys + modifiers — all in Type
b.SendKeys(biloba.Keys.Escape)                                // SendKeys is immediate — sends to the FOCUSED element
```

**`b.SendKeys` and `b.ClearSelection` are the lone immediate exceptions — but neither takes a selector, so there's no element-readiness race to gate.** `SendKeys` sends to whatever currently has **focus**; `ClearSelection` acts on the whole document. To send keys *to a specific element*, prefer the `b.Type` matcher (it polls, focuses, then sends — in one step). If you really want `SendKeys`, focus the element first with a matcher, then send:

```go
Eventually("#editor").Should(b.Focus());  b.SendKeys(biloba.Keys.Escape)  // focus a target, then send to it
Eventually("input.search").Should(b.Type(biloba.Keys.Enter))              // …or just use Type in one polled step
```

`b.At(x,y)` / `b.Shift()` / `b.Ctrl()` / `b.Alt()` / `b.Meta()` (⌘/Win) are **pointer options** accepted by `Click`/`DblClick`/`RightClick`/`MiddleClick`/`Tap` — pass them to the matcher: `Eventually(sel).Should(b.Click(b.At(x,y), b.Shift()))`. In fast mode any option switches a click off native `el.click()` to a synthetic event carrying the coords/flags. The **modifiers double as keyboard modifiers**: pass `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` to `b.Type`/`b.SendKeys` (in any position) for Shift-Enter, ⌘-A, etc.

**Fast interactions act in place — no scroll, no focus move.** A fast `b.Click`/`b.Tap` is `element.click()` after a visibility check; it does **not** `scrollIntoView` and does **not** move focus, so it never shifts the page out from under a scroll/layout assertion. Scroll-into-view comes only from `b.Realistic()` (deliberately) and from **focus-bearing ops** — `b.Focus`/`b.SetValue`/`b.Type` — because the browser's `.focus()` scrolls its target into view (`b.SendKeys` does not focus — it targets the already-focused element). If a scroll position moves around a fast click, the cause is app-side, not Biloba.

**`b.SetValue` and frameworks.** `SetValue` writes through the input's native value setter, so it drives **controlled** React/Vue/Solid inputs (whose `value` is bound to state) — `onChange` fires and state updates; no need to make an input uncontrolled for Biloba's sake. For text inputs it focuses + dispatches `input`/`change` but does **not** blur — an `onBlur` commit/inline-edit-unmount handler won't fire from `SetValue`; pair with `b.Blur()` when you want it (`Eventually("#name").Should(b.SetValue("New")); Eventually("#name").Should(b.Blur())`).

**`<select>` form values.** `b.SetValue(v)` matches `v` against the option's underlying **`value`**, not its visible label: `Eventually("#model").Should(b.SetValue("claude-sonnet-4-6"))` (and `b.SetValue` on a native `<select>` already fires `input`+`change` with `bubbles:true`, so React `onChange` runs — no realistic mode needed). To pick by the label the user sees, wrap it: `Eventually("#model").Should(b.SetValue(b.ValueLabel("Sonnet")))`. Assert labels via `option.textContent` and the selection via the `<select>`'s `value` (`b.HaveProperty("value", id)`).

### Selecting text (highlight / annotation / editor UIs)

For "highlight text → floating menu → Define"-style interactions, use the first-class selection primitives — no `Range`/`getSelection` archaeology needed. Each produces a genuine `window.getSelection()` range and dispatches a `mouseup` so selection-driven toolbars fire:

```go
Eventually("#passage").Should(b.SelectText())     // select all of the element's text
Eventually("#passage").Should(b.SelectRange(4, 9))// select chars 4..8 across text nodes
b.ClearSelection()                                // drop the selection (immediate — no selector)
```

Assert on what's selected by reading it back: `Eventually("window.getSelection().toString()").Should(b.EvaluateTo("quick"))`.

**Always wrap `SelectText`/`SelectRange` in `Eventually`** (like every Biloba matcher). Against content that appears asynchronously or nondeterministically (e.g. streamed/agent output), the matcher polls until the element is present before selecting — `Eventually(".blocks p").Should(b.SelectText())` — so there's no race to lose.

## Realistic mode — for a handful of smoke tests

By default every interaction is a fast, atomic **simulation** (`element.click()` after synchronous visibility/enabled checks — no scroll, no occlusion test, no real `:hover`; see `biloba:overview` principle 2). That's what you want for the overwhelming bulk of specs.

`b.Realistic()` returns a `*Biloba` view of the **same tab** whose interactions run through **real Chrome DevTools Protocol input** instead. A realistic click scrolls the element into view, waits for it to stop moving, **refuses to click through an occluding overlay**, moves the **real pointer** (so hover-gated clicks fire and CSS `:hover` activates), and dispatches a genuine mouse/touch/key event. The whole interaction vocabulary above works on both tracks.

It's **opt-in** because it costs real round-trips and can reintroduce timing flake — quarantine it to a handful of smoke tests that guard the realism the fast path trades away (a drag, an overlay, a `:hover` menu). There is deliberately **no per-call decorator**; the handle is the one seam. It composes at three scopes:

```go
Eventually("#submit").Should(b.Realistic().Click())                                   // inline — the handle is cheap to make
rb := b.Realistic(); Eventually(".menu").Should(rb.Hover()); Eventually(".menu .item").Should(rb.Click())  // per-spec

var _ = Describe("checkout (realistic)", Label("realistic"), func() {  // per-suite
    var rb *biloba.Biloba
    BeforeEach(func() { rb = b.Realistic() })
    // ...use rb throughout...
})
```

With a `Label("realistic")`, `ginkgo --label-filter='realistic'` runs only the realistic lane and `--label-filter='!realistic'` keeps it out of the fast inner loop. For the full fast-vs-realistic **capability matrix** (what each track actually does, per interaction) and the deep dive, see `biloba:realistic-mode` and <https://onsi.github.io/biloba/#realistic-interactions>. To merely *assert* an element isn't occluded without paying for realistic mode, use the deterministic `b.BeClickable()` matcher (visible + enabled + topmost-at-its-center).

## Run with real backends.  But stub the network if all else fails.

Favor testing against real backends whenever possible and focus on fixing flakes and performance there.  But, if you must stub, stub the endpoints you don't want to depend on; everything unmatched passes through to the real network (`#stubbing-and-observing-the-network`):

```go
b.StubRequest(ContainSubstring("/api/users"), biloba.StubResponse{
	Body:    `[{"name":"Jane"},{"name":"Bob"}]`,
	Headers: map[string]string{"Content-Type": "application/json"},
})
b.Navigate("/app")
Eventually(".user").Should(b.HaveCount(2))
```

Stubs are per-tab and reset by `Prepare()`. Beyond `StubRequest` you can `b.AbortRequest(url)` (fail it), `b.ModifyRequest(url).WithURL/.WithMethod/.WithHeader/.WithBody(...)` (continue with overrides), and `b.ModifyResponse(url).WithStatus/.WithHeader/.WithBody/.Using(func(biloba.InterceptedResponse) biloba.StubResponse)` (rewrite a real response) — all share one first-match-wins handler list with `StubRequest`. Observe requests with `Eventually(b).Should(b.HaveMadeRequest(...))` and wait for quiet with `Eventually(b).Should(b.BeNetworkIdle())`.

## Seed state to skip slow flows

Set an auth cookie or `localStorage` to jump past login (navigate to a real origin first — `about:blank` can't hold cookies/storage):

```go
b.Navigate("/home")
b.SetCookie(biloba.Cookie{Name: "user", Value: "Joe"})
DeferCleanup(b.ClearCookies)
```

Or shortcut straight through your app's JS API (`#running-arbitrary-javascript`):

```go
b.Run(`app.load(` + jsonFixture + `); app.redraw()`)
Eventually("#doc-name").Should(b.HaveInnerText("My Fixture Data"))
```

**`b.Run` returns the decoded value directly** — `n := b.Run("app.users.length")` feeds Gomega without a wrapper, and `b.Run("expr", &typed)` decodes into a pointer. Don't write `runInt`/`runStr` helpers. `b.Run` is a synchronous *expression*, so a top-level `return` is illegal — use `b.RunAsync` (which wraps a function body, so `return`/`await` work) for `fetch`/`await`. `b.EvaluateTo` asserts on a JS expression directly. Remember numbers decode to `float64` (use `BeNumerically`).

**Poll a `b.Run` read instead of snapshotting it.** `b.Run` is a plain `func(string, ...any) any`, so it drops straight into `Eventually` — this is the antidote to the single most common flake (a one-shot read that races an async settle), and it needs no wrapper closure for a scalar expr:

```go
Eventually(b.Run).WithArguments(`isReady()`).Should(BeTrue())                         // bool
Eventually(b.Run).WithArguments(`document.querySelectorAll(".card").length`).Should(BeNumerically("==", 3)) // float64!
Eventually(b.Run).WithArguments(`document.title`).Should(Equal("Done"))               // string
```

For an interpolated/multi-line expr, pre-build the string (`expr := fmt.Sprintf(...)`; `Eventually(b.Run).WithArguments(expr)…`) or poll a closure that returns the decoded value. See `biloba:flaky-specs` for why single-shot reads flake.

## Multi-tab flows

```go
tab := b.NewTab()                // isolated, incognito-like context; closed by Prepare()
login(b, "sally"); login(tab, "jane")
Eventually(userXPath.WithText("Jane")).Should(b.HaveClass("online"))
```

Tabs opened *by the page* (e.g. `target="_blank"`) are **spawned tabs** — find them with the `HaveSpawnedTab`/`AllSpawnedTabs` (or `HaveTab`/`AllTabs`) queries:

```go
Eventually(linkXPath).Should(tab.Click())
Eventually(tab).Should(tab.HaveSpawnedTab().WithURL("https://youtube.com/..."))
yt := tab.AllSpawnedTabs().Find(tab.TabMatching().WithURL("https://youtube.com/..."))
```

A DOM method always operates on the tab it's invoked on (`tab.Click`, not `b.Click`). Dialogs and downloads are per-tab too — register dialog handlers **before** the action that triggers them.

## When Biloba can't express it

For realism (occlusion, scroll-into-view, real CSS `:hover`) reach for `b.Realistic()` (above) before chromedp. For everything else — cross-origin frames, geolocation, any CDP feature without a wrapper — drop to chromedp via `b.Context` (the escape hatch in `biloba:overview`). For real keystrokes use `b.Type`/`b.SendKeys` rather than `SetValue`.

Propose opening an issue if a common pattern is missing.
