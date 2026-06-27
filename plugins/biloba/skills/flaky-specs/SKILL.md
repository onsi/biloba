---
name: flaky-specs
description: Diagnose and prevent flaky Biloba specs — tests that pass locally but fail in CI, fail intermittently under `ginkgo -p`, or fail "somewhere else" than the line that's actually wrong. The throughline — everything is a matcher, so always `Eventually`; never assert on a value you read exactly once — and the concrete smells behind it: single-shot `b.Run(expr,&x)` reads, capture matchers vs. nodes that remount, optimistic-UI/server-reconciliation traps, and async-settling geometry/layout/document-order reads. Note the old immediate-interaction race is now removed by construction (there is no immediate mode). Use when a browser spec is flaky, nondeterministic, order-dependent, or load-sensitive, or when reviewing a suite for latent races.
---

# Avoiding & fixing flaky Biloba specs

The one rule that prevents almost every Biloba flake:

> **Never assert on a value you read exactly once.** A browser is a pile of async settles — a WS frame, a layout/measure pass, an rAF-scheduled DOM injection, an optimistic→authoritative reconciliation. Any single read can land *before* the thing you care about settles. Poll it instead.

Biloba is built to push you the right way: **everything is a matcher, so you always `Eventually` it.** `Get*` matchers *capture* a value into a pointer (`Eventually(sel).Should(b.GetProperty("href", &s))`); `Have*`/`Each*`/`Be*` matchers *assert*; action matchers (`Click`, `SetValue`, …) *act once* when the element is ready. Because reads and actions poll for you, the single-shot footgun now survives in exactly one place — `b.Run`/`RunAsync`, the only immediate reads left — so that's the first thing to suspect when a spec flakes. The smells below are the recurring shapes; each has a polling fix. For the failure-artifact side (reading outlines/screenshots once a spec *has* failed) see `biloba:debug-failures`; for the authoring baseline see `biloba:write-tests`.

## Smell 1 — the single-shot `b.Run` read  (the #1 flake source)

```go
var centered bool
b.Run(`(() => { /* measure geometry / read a store / check doc order */ })()`, &centered)
Expect(centered).To(BeTrue())   // races whatever the expr measured — flakes the instant it settles late
```

`b.Run(expr, &x)` immediately followed by `Expect(x)` reads the world once, at one instant. If anything the expression touches settles asynchronously, it flakes. **Poll the expression instead** — `b.Run` is a plain `func(string, ...any) any`, so it drops straight into `Eventually`:

```go
Eventually(b.Run).WithArguments(`document.querySelector("#card").getBoundingClientRect().top`).
    Should(BeNumerically("~", 40, 1))            // numbers decode to float64 — BeNumerically, not Equal
Eventually(b.Run).WithArguments(`(() => isCentered())()`).Should(BeTrue())          // bool
Eventually(b.Run).WithArguments(`document.title`).Should(Equal("Ready"))            // string
```

No wrapper closure is needed for a scalar/bool/string expression. Remember JSON-decoded numbers are **`float64`** — assert with `BeNumerically`, never `Equal(intLiteral)`.

**Interpolated / multi-line scripts.** `WithArguments` needs a pre-built string, so for an `fmt.Sprintf`-interpolated or multi-line expr, build the string first or wrap a one-line closure that returns the value:

```go
expr := fmt.Sprintf(`document.querySelector(%q).scrollTop`, sel)
Eventually(b.Run).WithArguments(expr).Should(BeNumerically(">", 0))

// or poll a closure when you need Go-side glue around the read:
Eventually(func() float64 {
    var top float64
    b.Run(fmt.Sprintf(`document.querySelector(%q).getBoundingClientRect().top`, sel), &top)
    return top
}).Should(BeNumerically("~", 40, 1))
```

**Grep your own suite for the anti-pattern.** `rg 'b\.Run\(.*&(\w+)\)' -A3 | rg 'Expect\(|Ω\('` finds the *single-line* reads — but the worst offenders are **multi-line**: `b.Run(\`(() => { …several lines… })()\`, &x)` puts the `, &x)` decode-target far from `b.Run(`, so it slips that regex entirely (in practice these — SVG-geometry, document-order reads — are about *half* the findings). Scan in two stages instead: first list every decode target wherever it lands —

```
rg ', &(\w+)\)' -n          # every "…, &x)" — incl. the orphan close-line of a multi-line script
```

— then for each captured var, check whether an `Expect(x)`/`Ω(x)` follows within a few lines (that's the single-shot read). The decode target, not the `b.Run(` token, is the reliable anchor.

**`Get*` capture matchers also produce a `, &x)` — and those are *safe*.** `Eventually(sel).Should(b.GetProperty("dataset.side", &s))` decodes into `&s` too, but it polls (the matcher re-runs the read every iteration and retries until the value shows up and type-coerces), so it is the *fix*, not the smell. When triaging the grep, the dangerous form is `&x` fed by an **immediate** `b.Run(...)` and then asserted; a `&x` that's a trailing pointer inside a `Get*` matcher under `Eventually` is exactly what you want. Reads that used to be immediate (`b.GetProperty`, `b.GetAttribute`, `b.GetValue`, `b.GetInnerText`, `b.GetTextContent`, `b.GetTitle`, `b.GetLocation`) are now capture matchers — prefer one of those over a hand-rolled `b.Run` read whenever a built-in covers it.

## Smell 2 — interactions race a re-render (the old immediate footgun, now removed by construction)

Older Biloba had a second, *immediate* form of every interaction — `b.Click(sel)`, `b.SetValue(sel, …)`, `b.Tap(sel)`, `b.SelectText(sel)` — that acted *now* and **never polled** (Biloba never polls itself). Fired a frame too early — right after a re-render, a list load, a hero/card injection — it no-oped or hit a stale element, then **failed somewhere else**: not at the interaction, but later, at a downstream `Eventually(...class…)` that timed out or a `null is not an object` from the app's own handler, with nothing pointing back at the racing call. Worse, the immediate form hard-failed the test (`gt.Fatalf`) the instant it raced — aborting even an enclosing `Eventually`.

**That footgun is gone by construction. There is no immediate interaction mode anymore.** Every interaction is a matcher you poll, and the matcher *is* the fix:

```go
Eventually(sel).Should(b.Click())           // poll until clickable, click once, stop — then…
Eventually(out).Should(b.HaveClass("open")) // …assert the observable outcome
```

`Eventually(sel).Should(b.Click())` **polls until the element exists and is clickable (visible + enabled), dispatches exactly one atomic click on the first success, then succeeds and stops.** It does *not* re-click on later polls — the successful dispatch *is* the matcher's success condition, so `Eventually` stops the instant the click lands. That makes it safe everywhere — including on a **toggle**: it never oscillates, because it fires once and the poll ends. (It re-fires only if you wrap it in `Consistently`, or `.And()` it with a condition that never settles — neither is a normal form.)

This is the whole interaction vocabulary — `Click/DblClick/RightClick/MiddleClick`, `Tap`, `SetValue`, `SetProperty`, `SelectText`, `SelectRange`, `Type`, `Focus`, `Blur`, `Hover`, `ScrollIntoView`, `ScrollWheel`, `SetUpload`, `DragTo`. Selector-only verbs are `Eventually(sel).Should(b.Verb())`; verbs with trailing args keep the selector in `Eventually` and the rest in the matcher (`Eventually(sel).Should(b.SetValue(v))`; `Eventually(sel).Should(b.ScrollWheel(dx, dy))`; `Eventually(sel).Should(b.SetUpload(path))`, with multiple files passed as a `[]string`; `Eventually(src).Should(b.DragTo(targetSel))`).

**The set-and-confirm-it-stuck pattern (for optimistic fields that silently revert — Smell 3).** An action matcher acts *once* and stops, which is wrong when the value can reconcile away after you set it. Put the action matcher *and* its confirmation inside one `Eventually(func(g Gomega){...})` closure — the closure is the poll, so the matcher re-fires each iteration until the value is observed to have stuck:

```go
Eventually(func(g Gomega) {
    g.Expect("#qty").To(b.SetValue(3))          // matcher acts each poll…
    g.Expect("#qty").To(b.HaveValue("3"))       // …until the value actually sticks
}).Should(Succeed())
```

Don't "simplify" this to a bare `Eventually("#qty").Should(b.SetValue(3))` — that sets *once*; here you want to keep re-setting against a value that may revert.

**The action matcher does not check occlusion — keep an explicit `BeClickable` gate when an overlay may cover the target.** `Eventually(sel).Should(b.Click())` gates on visible + enabled, but a fast click is `element.click()`; it does **not** verify the element is the topmost thing at its center, so it will happily "click" through a modal/overlay sitting on top. When occlusion is possible, gate with `Eventually(sel).Should(b.BeClickable())` (which adds the topmost-at-center check) before acting, or use `b.Realistic()` (which refuses to click through an overlay). The matcher form alone won't catch it.

**`SendKeys` has no matcher form — but it targets the *focused* element, so there's no selector to race.** It acts immediately, sending to whatever currently has focus. To send keys to a *specific* element, prefer the `b.Type` matcher (it polls, focuses, then sends). If you do use `SendKeys`, make sure the right element is focused first — via a matcher — so the focus step is the thing that polls:

```go
Eventually("input.search").Should(b.Type(biloba.Keys.Enter))   // one polled step — preferred
// or, when you specifically want SendKeys:
Eventually("#editor").Should(b.Focus());  b.SendKeys(biloba.Keys.Escape)
```

## Smell 2b — a passing assert is not a promise the node survives (remounts)

A `Have*`/`Be*` assert tells you the node matched *at that instant* — it does **not** guarantee the same node is still in the DOM a moment later. Frameworks remount or replace nodes (re-render, list reorder, key change), so reading from a node you "know" is there because an assert just passed races the swap:

```go
Eventually(sel).Should(b.HaveClass("ready"))      // node A matched…
var href string
b.Run(`document.querySelector("a").href`, &href)  // …but A may have been replaced by now
```

The capture matchers are built for exactly this: a `Get*` matcher re-runs its find-and-read every poll, and if the element is absent it returns a *retry* (not a hard failure), so it **retries through a remount** and captures from whatever node is live when the read finally lands:

```go
var href string
Eventually(sel).Should(b.GetAttribute("href", &href))   // retries through remounts, then captures
```

Prefer a capture matcher over a one-shot read whenever the value lives on a node that can be replaced. (A wrong/uncoercible capture type also keeps the matcher from matching, so `Eventually` retries and then times out with a clear message — never a silent wrong read.)

## Smell 3 — optimistic UI + server reconciliation (the DOM lies)

If your app renders **optimistically** and then a server frame (WS/poll) reconciles to the authoritative state, the DOM you see right after an action is the *pre-confirmation* copy. It can momentarily revert or reorder ("1-frame blink"), and under load can even settle stably-wrong (two async write paths racing). Asserting on the DOM right after the action catches the blink — and **`Eventually` on the DOM cannot save you, because the DOM *is* the optimistic copy** it keeps re-reading.

**Fix: wait on a *server-authoritative* signal, not on anything visible.** Either (a) poll an endpoint your app exposes (`Eventually(func() string { …GET /sessions/{id}… }).Should(Equal("confirmed"))`), or (b) ensure the action is durably acknowledged before the next step. This is not a Biloba bug — but Biloba specs are uniquely exposed to it, so name it when a "waited and still flaky" mystery appears.

## Smell 4 — async-settling geometry / layout / document-order reads

`getBoundingClientRect`, `scrollHeight`/`clientHeight` overflow checks, computed `display`/`getComputedStyle`, and `compareDocumentPosition` of rAF-injected nodes all settle **after the element exists**. A spec that gates on "element exists" and *then* reads geometry races the *measure* — a distinct category from "is it there yet." These are exactly the reads to wrap in `Eventually(b.Run)` (Smell 1): the element being present does not mean it's been laid out.

```go
Eventually("#card").Should(b.Exist())                       // present...
Eventually(b.Run).WithArguments(`document.querySelector("#card").offsetHeight`).
    Should(BeNumerically("<=", 0.8*viewportH))              // ...but measure must still be polled
```

## Fast interactions act in place — they don't scroll or move focus

A useful non-flake fact, since the opposite is easy to assume: **fast-track `b.Click()`/`b.Tap()` do *not* `scrollIntoView` and do *not* move focus** — a plain fast click is `element.click()` after a visibility check, nothing more. So a fast click never moves the page out from under a scroll/layout assertion; if a scroll position changes around a click, the cause is app-side (a click handler) — don't blame Biloba. Scroll-into-view comes only from **`b.Realistic()`** (which scrolls deliberately) and from **focus-bearing ops** — `b.Focus`, `b.SetValue`, `b.Type` — because the browser's `.focus()` scrolls its target into view by default (`b.SendKeys` does not focus — it sends to the already-focused element). If a spec asserts on scroll position, keep focus-bearing ops away from the element under test (or read scroll + act in one atomic `b.Run`).

## The throughline, restated

Every smell above is one read at one instant. Gate readiness, poll outcomes, wait on authoritative signals — and a browser test stops being a coin flip. When you've localized a flake but need to *see* the state at failure (full DOM, console errors, app-store snapshot), go to `biloba:debug-failures`.
