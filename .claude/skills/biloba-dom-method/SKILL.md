---
name: biloba-dom-method
description: How to add a new DOM interaction or matcher to Biloba (a browser-action method like Click/SetValue/HaveProperty). Use when adding or modifying a browser-side primitive that touches biloba.js and the Go wrapper, or when implementing the dual immediate/matcher API. Covers the JS bridge, the gcustom matcher pattern (including a matcher whose failure message has a side effect, which embeds CustomGomegaMatcher and overrides FailureMessage), capturable value matchers (*ValueMatcher/.Capture) and the getters' optional decode pointer, missing-element-is-an-error vs silent-retry, when to return gomega.StopTrying, first-vs-all (Each) variants, tests, and docs.
---

# Adding a DOM method/matcher to Biloba

A DOM interaction in Biloba is split across two layers that move together:

1. **`biloba.js`** — a synchronous, atomic primitive on `window._biloba`.
2. **A Go wrapper** (in `dom.go`, `properties.go`, etc.) that calls the primitive via `runBilobaHandler` and exposes it as either an immediate method, a Gomega matcher, or both.

Read `CLAUDE.md` first for the principles. The whole point of doing the work *inside* one JS snippet is atomicity → no flakiness. Never add a Go-side fetch-then-act flow.

## Step 1 — add the browser-side primitive in `biloba.js`

Primitives are registered as `b.<name> = ...` inside the `if (!window["_biloba"])` block. Use the existing combinators — match the dense, functional style:

- `one(...chain)` — operates on the **first** element matching the selector. Each step in the chain is `(n, ...args) => r(...)`; the chain short-circuits if a step's `success` is falsy. Use this for single-element actions/checks. Existence is validated for you (`one` returns an error if `sel(s)` is null).
- `poll(...chain)` — the same shape as `one`, but a missing element returns a bare `{success:false}` (retry) instead of an error. Use it for a getter whose *matcher* counterpart should treat "not there yet" as an ordinary non-match. Prefer `one` when the handler also backs a matcher people will negate (see "missing → error" below) — the geometry probes moved from `poll` to `one` for exactly that reason.
- `each(cb)` — operates on **all** matching elements; `cb` receives the node array. Use this for `*ForEach`/`*Each` behavior; returns an empty result when nothing matches rather than erroring.

`one`/`poll` both stamp a **`found`** boolean onto every response (via `withFound`) reporting whether the selector resolved on that attempt, independent of whether the operation then succeeded. The poll-trajectory recorder reads it so a failure can tell "matched, then stopped matching" (a replaced node) from "never matched", and `HaveProperty`'s presence-only form branches on it to rebuild the missing-selector error that a `poll(...)` response swallows. So it is not purely diagnostic: a `poll(...)` handler that stops reporting `found` changes which not-found errors reach the user. You get it for free by using the combinators — don't hand-roll a handler that skips them.
- Result helpers: `r(success, guardMessage)` for boolean checks (a falsy `success` yields a failure with `guardMessage`), `rErr(msg)` for hard errors, `rRes(value)` to return a value.
- `dispatchInputChange(n)` fires `input`+`change` events — reuse it for anything that mutates form state.

Example shapes already in the file:
```js
b.isVisible = one(n => r(n.offsetWidth > 0 || n.offsetHeight > 0 || n.offsetParent != null, "DOM element is not visible"))
b.click    = one(b.isVisible, b.isEnabled, n => r(n.click()))   // composes guards then acts
b.count    = each(ns => rRes(ns.length))
```

Keep checks atomic and pragmatic (e.g. visibility = `offsetWidth > 0 || offsetHeight > 0 || offsetParent != null`, so a zero-size element still in the layout is visible; no occlusion testing). That is a deliberate stability tradeoff, not a shortcut to fix.

`engine/biloba.js` is a generated copy that `bilobad` embeds. After editing `biloba.js`, run `go generate ./engine`; otherwise the engine suite's drift spec fails (see the `biloba-testing` skill).

**Biloba runs on real time.** A spec's page clock (`clock.js`) replaces the page's `setTimeout`, `requestAnimationFrame`, `Date`, and `performance.now`. biloba.js is installed in every document first, and captures the real ones in `real` at the top of the file; anything in biloba.js that waits on a timer or a frame, or reads the time, uses `real.requestAnimationFrame` and friends — never the globals — or it stops working under a paused clock.

## Step 2 — add the Go wrapper

The Go side calls `b.runBilobaHandler("<jsName>", selector, args...)`, which returns a `*bilobaJSResponse`. **Biloba polls by default**. Internally Biloba builds its matcher form and runs it through Gomega for you (`polling.go`), so the fully-applied form *waits* instead of acting once. Pick the shape that matches the API.

Use the typed result getters when returning a value: `r.ResultString()`, `r.ResultInt()`, `r.ResultBool()`, `r.ResultStringSlice()`, `r.ResultAnySlice()`, or `r.Result` (raw `any`).

**Matcher** (poll-friendly, never fails on its own — returns `(bool, error)`):
```go
func (b *Biloba) BeVisible() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isVisible", selector).MatcherResult()
	}).WithMessage("be visible")
}
```
For matchers that wrap a sub-matcher or need a rich failure message, stash state in a `data` map and use `.WithTemplate(...)` (see `HaveCount`, `HaveProperty`, `HaveClass`). Use `matcherOrEqual(expected)` to accept either a Gomega matcher or a literal value.

**A failure message with a SIDE EFFECT can't be a template.** A template renders state; it cannot *produce* state. When rendering the message has to do work — `HaveScreenshot` writes the `.actual.png` and `.diff.png` artifacts as it explains the comparison — the matcher stops being a plain `gcustom.MakeMatcher(...)` value and becomes a struct that **embeds `gcustom.CustomGomegaMatcher`** (so `Match` and the negated form come for free) and **overrides `FailureMessage`** (see `screenshotMatcher` in `visual.go`):

```go
type screenshotMatcher struct {
	gcustom.CustomGomegaMatcher
	// …state the failing attempt left behind…
}

func (m *screenshotMatcher) match(actual any) (bool, error) { /* …stash the failing comparison… */ }
func (m *screenshotMatcher) FailureMessage(actual any) string { /* …write artifacts, then render… */ }

m := &screenshotMatcher{...}
m.CustomGomegaMatcher = gcustom.MakeMatcher(m.match)
```

The reason to bother is that `FailureMessage` runs **once**, at the deadline, while `Match` runs on every poll attempt — so the disk write happens for the one comparison that actually failed rather than for each of the dozens that merely hadn't settled yet. Keep the side effect best-effort and quiet (a failing spec should report the assertion, not a disk error) and stash whatever the message needs on the struct during `Match`.

**Decide what a missing element means for your matcher.** `(false, nil)` is "not ready, retry" — which is right under `Eventually`, but it also means `ShouldNot(yourMatcher)` **passes vacuously** against a page that never rendered the element at all. When the matcher's whole point is that the element is there and has some quality, make a genuine not-found an **error** — from the JS side (`one(...)`, or a hand-rolled `sel()` + `notFound(...)` for a two-selector probe, as the geometry handlers do) or from the Go side (`notFoundSelectorError(selector)`, which is how the existence-only `HaveProperty` restores the error its `poll(...)`-backed handler swallows). Make it a deliberate choice, not a default.

### Value-bearing matchers return `*ValueMatcher` (`capture.go`)

A matcher that **reads a value off the page** returns `*ValueMatcher` rather than a bare `types.GomegaMatcher`, so callers can chain `.Capture(&x)` and keep the value from the winning read. This exists to kill gate-then-re-read: asserting with a matcher and *then* calling a getter is two reads of a page that may have changed in between. Wrap the gcustom matcher on the way out:

```go
func (b *Biloba) HaveProperty(property string, expected ...any) *ValueMatcher {
	data := map[string]any{}
	// ...
	return capturableResult(gcustom.MakeMatcher(func(selector any) (bool, error) {
		// ...
		data["Result"] = r.Result       // the same slot the failure template renders
		return matcher.Match(data["Result"])
	}).WithTemplate(..., data), data)
}
```

- `capturableResult(matcher, data)` is the common case: the matcher already stashes what it observed in `data["Result"]` so its template can render it, and `Capture` reads that same slot. **Stash the observed value in `data["Result"]` and the matcher is capturable for free.**
- `capturable(matcher, observed func() any)` is for a matcher whose value doesn't live in `data` — e.g. the existence-only `HaveLocalStorageItem` has no sub-matcher (and so no `Result` for its template) and closes over a local instead (`storage.go`).

**Capturable vs. bare is part of the API — the type is the documentation.** `.Capture` must not compile on a matcher with nothing to hand back. Keep returning `types.GomegaMatcher` for:
- matchers that read no value — `Exist`, `BeVisible`, `BeEnabled`, `BeClickable`, `BeFocused`, `BeChecked`, `BeInViewport`, and the relational geometry matchers (`BeAbove`/`Encloses`/`Overlaps`/`BePrecededBy`/…);
- the actions-as-matchers (`Click`, `SetValue`, `Type`, `DragTo`, `SelectText`, …) — including the under-applied form of every dual method.

Sharp edges the existing code already handles — copy them:
- **An existence-only form should capture too — teach the handler to return the value it already had in hand.** A "is it there?" matcher usually *has* to touch the value to answer, so make the round-trip carry it back and `.Capture` works uniformly across both forms of the same matcher. `HaveProperty(name)` (no expected) calls `getPropertiesP` rather than the boolean `hasProperty`, keeping presence-not-truthiness semantics while making the value available; `HaveAttribute(name)` likewise; `eachHasProperty` returns `{count, values}` — `count` drives the fail-on-empty message, `values` is the very same `[]any` the value-matching form produces — so `EachHaveProperty(name)` (and the no-arg `EachHaveInnerText()`/`EachHaveTextContent()` that route through it) hand back the whole slice; and the geometry matchers `HaveGapBetween`/`HaveOffsetTopWithin`/`HaveOffsetLeftWithin` follow the same shape for their zero-arg form (presence of a computable `BoxDelta`/offset, not a value assertion). **A `*ValueMatcher` whose `Capture` leaves the target at zero is a bug, not a signature convenience** — if you find yourself about to document that a form "returns a ValueMatcher for consistency but captures nothing," go make the JS return the value instead.
- **A variadic `expected ...any` matcher must branch on `len(expected) == 0` explicitly — never default the missing case to a `nil` sub-matcher.** `matcherOrEqual(nil)` produces `gomega.BeNil()`, which asserted against a struct or a `float64` can never pass — so the zero-arg form compiles, reads correctly, and is permanently broken. That shape shipped on `HaveGapBetween`/`HaveOffsetTopWithin`/`HaveOffsetLeftWithin` (issue #13). Give `len(expected) == 0` its own branch with real presence semantics, the way every other variadic matcher here does; don't reject the call with a `Fatalf`.
- **`Capture` writes only on a successful match**, so `ShouldNot`/`NotTo` captures nothing; while polling, the target is overwritten on each successful attempt.
- **`Capture` returns a new matcher and leaves the receiver alone**, so a matcher held in a variable can be reused with different targets (`m.Capture(&idA)`, then `m.Capture(&idB)`).
- **Decoding is `decodeCapture`**: direct assign when the types already line up (the typed results — `Box`, `ScrollOffset`, `BoxDelta`, `Cookie`, `[]string`), otherwise a JSON round-trip, which is what makes a JS number land in an `*int` as `3` rather than `float64(3)`. A mismatch JSON can't honestly bridge returns `gomega.StopTrying` — a wrong target type is a spec bug, not a not-yet condition, so it must not wait out the timeout. Decoding one concrete Go struct into a *different* concrete Go struct is refused outright (`rejectStructToStruct`): those structs share field names and carry no json tags, so JSON would half-fill the target in silence.
- **`null`/`undefined` zeroes the target, on purpose, with one guaranteed exception.** A JS `null`/`undefined` decodes to the Go zero value for any target — except a `**T` (pointer-to-pointer), which `decodeCapture` leaves `nil` instead of allocating a zeroed `*T`. That's what lets a caller decode into `**T` to tell "absent" apart from "present but empty" (`var key *string; b.GetAttribute(sel, b.AllowMissing("data-key"), &key)`). This is guaranteed behavior, not an accident of the JSON round-trip — keep it working for every target type if you touch `decodeCapture`.
- **A query matcher with its own builder chain grows its own `Capture`.** `CookieMatcher` (`cookie_matchers.go`) carries `.WithValue/.WithPath/.WithSecure/…`, so it can't be a `*ValueMatcher`; it defines `Capture(&cookie)` that copies the matcher like `ValueMatcher.Capture` does, calls the same `decodeCapture`, and composes with the refinements in either order (`withField` carries `captureTarget` forward onto each refinement). Follow that shape for a new builder-style matcher rather than forcing it into `ValueMatcher`.

### The canonical poll-by-default wiring (`polling.go`)

`polling.go` provides the three helpers every dual/poll method routes through. Build the gcustom matcher **once**, then fork on whether a selector was supplied:

- `b.pollOrImmediate(selector, matcher) bool` — the fully-applied (immediate-looking) branch. By default it runs `Eventually(selector).Should(matcher)` (honoring any `WithTimeout`/`WithPolling`/`WithContext`); under `b.Immediate()` it runs `Expect(selector).To(matcher)` (act once, fail fast). It binds to `b.gt` via `NewWithT` — never the global fail handler — so the failure-capture harness and `Helper()` offsets keep working.
- `b.guardBareMatcher("Method")` — the under-applied (bare-matcher) branch. You configure the `Eventually`/`Expect`, not the matcher, so this rejects every `WithTimeout`/`WithPolling`/`WithContext`/`Immediate` knob with a hard error.
- `b.guardConfig("Method", allowed...)` — for the non-polling buckets (snapshots, waiting commands, one-shot mutations). See the four-bucket model below.

**Dual immediate/matcher** — dispatch on argument count using `args ...any`. Fully-applied POLLS via `pollOrImmediate`; under-applied returns the bare matcher *and* guards it. This is the shape every Cat-1 action shares (`clicks.go pointerInteraction` is the reference impl):
```go
func (b *Biloba) pointerInteraction(verb, matcherMessage string, args []any, act func(...) (bool, error)) types.GomegaMatcher {
	b.gt.Helper()
	selector, cfg, immediate := b.parsePointerArgs(verb, args)
	matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
		return act(selector, cfg)
	}).WithMessage(matcherMessage)
	if immediate {
		b.pollOrImmediate(selector, matcher)   // fully-applied: POLLS (or Expects under Immediate())
		return nil
	}
	b.guardBareMatcher(verb)                   // under-applied: return bare matcher, reject config knobs
	return matcher
}
```
`SetValue`/`SetProperty`/`DragTo`/`ScrollWheel`/`ScrollTo`/`ScrollBy`/`Focus`/`Blur` etc. follow the same fork directly in `dom.go`.

**A polled action must write only on the attempt that succeeds.** The poll re-runs the handler, so a handler that mutates the page and *then* reports `{success:false}` writes once per attempt — a relative write like `ScrollBy` lands several times, and the page sees an event per write. Keep every check before the mutation and make the mutation the handler's last step (`scrollToP`/`scrollByP` are `one(n => { write; return r() })`: an attempt either misses the element and writes nothing, or writes and wins). `HaveProperty(property, expected ...any)` (existence-only vs value-matching) is a pure matcher, so it has no fork.

### Value-extracting getters poll-until-found (`Get*`)

A `Get*` getter (`GetProperty`, `GetAttribute`, `GetValue`, `GetInnerText`, `GetTextContent`, `GetProperties`, `GetAttributes`, `InvokeOn`/`InvokeWith`) returns a value but still **polls until the element is found**. Build an **unexported** matcher (not part of the public matcher API) that captures the value into a closure variable, then drive it through `pollOrImmediate` and return the captured value (pattern from `dom.go GetProperty`):
```go
func (b *Biloba) GetProperty(selector any, property any) any {
	b.gt.Helper()
	name := nameOf(property)
	var result any
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getPropertiesP", sel, []any{property})
		if r.Error() != nil {
			return false, r.Error()   // genuine JS error
		}
		if !r.Success {
			return false, nil          // not ready yet → retry
		}
		result = newProperties(r.Result).Get(name)
		return true, nil
	}).WithMessage(fmt.Sprintf("have property %q", name))
	b.pollOrImmediate(selector, matcher)
	return result
}
```
The get-handler is a **single atomic JS op** that returns `found + value` in one round-trip (no `Exist`-then-`get` race). "Success" means "element found"; the value may legitimately be `nil`.

**Optional trailing decode pointer.** A getter whose static type is `any`/`[]any` takes one optional trailing pointer so the caller doesn't have to type-assert: `b.GetProperty("#row", "offsetWidth", &n)`. The pattern is `args ...any` → `target, ok := b.decodeTarget("GetProperty", args)` (hard-errors on more than one arg, or a nil/non-pointer) → `b.decodeResult("GetProperty", target, result)` *after* a successful read. `decodeResult` routes through the same `decodeCapture` as `ValueMatcher.Capture`, so the coercion rules are identical, and the value is still returned as before. It's wired into `GetProperty`/`GetAttribute`/`GetValue`/`GetValueLabel` and their `CurrentPropertyForEach`/`CurrentAttributeForEach`/`CurrentValueForEach`/`CurrentValueLabelForEach` snapshots. A getter that already returns a concrete type (`GetBoundingBox` → `Box`, `GetInnerText` → `string`) doesn't need one.

**Readiness can be more than "element found."** A getter may keep polling (`{success:false}` with no error) until the value is *usable*, not just present — the handler adds its own gate on top of finding the element. The two-axis property getters gate on "property defined"; the **geometry getters** (`geometry.go` / `boundingBoxP`/`scrollOffsetP`/`offsetWithinP` in `biloba.js`) gate on a *non-degenerate layout box* (`width`/`height` > 0), so a getter never reads a zero box mid-layout. A locator built with `AllowZeroSize()` (`q.allowZeroSize`, read by `zeroOK(s)`) skips that gate. It is a locator-level flag like `PseudoElement`, and is refused the same way: `checkArgs` lets it through only at argument positions of kind `"box"`/`"boxes"` in `selectorArgs`, so a new box read that should honour it lists its selectors as `"box"`.

**Split the cases deliberately: missing → error, and "could not measure" is never a plain `false`.** The geometry handlers are the reference. They're built on `one(...)` (or hand-rolled `sel()` + `notFound(...)` for the two-selector probes) rather than `poll(...)`, so a **missing** element returns an error — which under `Eventually` is still just a failed attempt, but keeps `ShouldNot(b.BeInViewport())` from passing instantly against an element that never rendered. A **degenerate box** comes back as `{success:false, result: {unmeasured: {width, height, side|slot|match|skipped}}}` (`unmeasured(n, s, extra)` in `biloba.js`). The `Get*` getters treat it as a plain retry; every **matcher** turns it into an error naming the element (`unmeasuredError` in `geometry.go`, `unmeasured` in `engine/dom_surface.go`), so the positive direction still polls through late layout but `NotTo(b.Overlaps(zeroWidth))` can't pass on a box that was never measured. A `(false, nil)` is only right when `false` is a real answer (`Exist`, `BeVisible`, an off-screen `BeInViewport`). Same rule elsewhere: `isChecked` errors when the node has no `checked` property at all (the "I selected the label, not the input" bug) instead of coercing `undefined` to `false`. Whenever you write a `poll(...)`-backed handler, ask what a negated assertion on it would do against an empty page.

**A read that failed has no value for the TypeScript client's expectation to judge.** The daemon (`cmd/bilobad/engine_adapter.go`) runs an expectation against what a read observed, and `clearedReadError` lets a satisfied expectation swallow a `CodeConditionNotMet` ("the handler answered no", right for `expectNotVisible`). A geometry read that fails on a degenerate box observed nothing, and judging JSON `null` made `anything()` and every negated matcher pass. So an engine read returns its value only on success, and the adapter skips the expectation when the read failed without one (`readObserved`). A new read that can fail with condition-not-met must do the same.

**Selectors that are arguments need validating, and the empty string is not a selector.** `runHandler` validates the selector a handler runs against (`Selector.Err()`); a second selector (a box slot, the other side of a gap, a drag target, a mask) never passes through it, so encode those with `encodedArguments` in `engine/selector.go`. On the Go side `encodeSelector` refuses `""` rather than indexing it.

**And say what the negation should be instead.** An error is never a satisfied assertion in *either* direction, so making missing-is-an-error also breaks the legitimate wait-for-teardown spec (`Eventually(sel).ShouldNot(b.BeInViewport())` on a toast that gets removed). Whenever you flip a matcher this way, the docs/skills/changelog entry must name the replacement idiom — assert disappearance with the matchers that are *about* existence, `ShouldNot(b.Exist())` / `Should(b.HaveCount(0))` — not just the vacuous pass it fixed.

**The shape of a geometry getter.** Each is a `Get*` following the pattern above plus a `Have*`-matcher counterpart: one decodes the struct into a closure var, the other runs a caller-supplied sub-matcher against the decoded value. Both turn the JS map into a typed struct (`Box`/`ScrollOffset`/`BoxDelta`) through a small `newBox`/`newScrollOffset`/`newBoxDelta`, à la `newProperties`. **Element-to-element** probes (`relativeBoxesP`, `documentOrderP`) take a *second* selector — Go encodes it with `encodeSelector` and passes the encoded string so the JS `sel()` resolves it directly, and both elements are read in ONE eval so the relation is judged at a single layout instant; splitting it into two getters loses that atomic frame. They back the relational matchers (`BeAbove`/`Encloses`/`Overlaps`/`BePrecededBy`/…) plus the `GetGapBetween`/`HaveGapBetween` dual. **N-element** reads go through the `many(cb)` combinator in `biloba.js`: the handler receives the subject plus an array of already-encoded selectors, resolves them all in one eval (slots listed in its `all` argument expand into every match, which is how `b.AllMatches` works), and a selector that matches nothing returns the not-found error with `result.missing` set to its index (unless the slot is in `many`'s `allowNone` list, when it contributes no nodes). `boundingBoxesP` takes a fourth argument `{allowNone, skipZeroSize}` of slot indexes, the `AllMatchesOption`s (`AllowNoMatches`/`SkipZeroSize`) and the wire's `allMatchesAllowNone`/`allMatchesSkipZeroSize`. Go calls it through `runManyHandler` (`geometry.go`) and the engine through `Session.manyHandler` (`engine/dom_surface.go`); both reword that error through a caller-supplied namer so it names the selector in their own terms (a Locator's `String()` in Go, `Description()` in the engine). `GetBoundingBoxes`/`HaveBoundingBoxes` (actual is the selector list) and `HaveSameComputedStyleAs` (`computedStylesP`, which names the missing side as subject or other) are the references; reuse `many` rather than hand-rolling another multi-`sel()` probe. `BeInViewport` is a single-selector matcher reading the rect against `window.innerWidth/Height`.

**The validation pre-pass, and the fatal response.** Every exported handler is wrapped by `guarded(name, f)`, which first runs `checkArgs(name, args)`: it validates every selector the handler was handed - the one it runs against, each secondary one, and every selector nested in a locator (`within`, `operands`, filter `selector`s) - *before anything resolves*, so a refusal never depends on whether an earlier selector matched. It refuses a malformed CSS selector (each `>>>` segment is parsed on a document fragment) or XPath (`document.createExpression`), an empty selector, a nameless attribute filter, and a pseudo-element anywhere but the top level of a computed-style read. **A handler that takes a selector anywhere but its first argument must say so in `selectorArgs`** (`"sel"`, `"sels"`, `"opts"` for an options object's `container`, `"style"`/`"styles"` where a top-level pseudo is allowed, `[]` for no selector); an unlisted handler takes one selector, first. Forgetting the entry lets a bad secondary selector through to resolution again. `refuse(message)` throws, and `guarded` turns the throw into `{error, fatal: true}`; Go's `bilobaJSResponse.Error()` returns `gomega.StopTrying` for it and the engine maps it to `CodeInvalidSelector` (in `runHandler` and `handlerCallError`), so a programmer error stops the poll instead of burning the timeout. Reuse `refuse` for any "this can never work, however long we wait" refusal from biloba.js; for an argument the element can never take rather than a selector (a `ValueLabel` on a text input, a non-boolean for a checkbox in `setValue`), use `refuseArgument`, which adds `argument: true` so the engine reports `CodeInvalidArgument` (also fatal) instead of `CodeInvalidSelector`. The computed-style handlers are the one family that may be handed a pseudo-element: they build with `styleRead(combinator, read)` (or, for `computedStylesP`, split each side) which `splitPseudo`s the locator into its host selector and the pseudo name, and `computedStyleValue(n, p, pseudo)` is the single `getComputedStyle` call site; `sel`/`selEach` still refuse a pseudo (`notPseudo`) as a backstop. `_biloba.validate(sel)` is the pre-pass alone, for a client about to use a selector outside a handler (`SetUpload`'s node, a frame or tab query's element before discovery, a screenshot's subject and masks before the subject is resolved: `validateCaptureSelectors` in `visual.go` and `engine/visual.go`).  The non-polling snapshots that take such a selector (`Tabs.Find`/`Filter`, `Frames.Find`/`Filter`) call `b.refuseSelector`, which fails the spec through `gt`; a matcher returns the `StopTrying` instead. On the Go side every selector a handler will resolve, primary or secondary, is encoded through `encodeSelectorArg`, which turns an encoding failure into `gomega.StopTrying` (`fatalResponse` wraps it as a handler response); don't call `encodeSelector` directly for a handler argument.

**`>>>` inside a locator.** A `by: "css"` locator whose value contains `>>>` resolves through `selEach("s" + value)` (the piercing path) and is then narrowed by the scope, filters, ordinal and pseudo-element like any other leaf - `Element.matches` cannot express `>>>`.

**Recording for the poll-trajectory artifact (`probe_trajectory.go`) takes TWO calls, not one.** A read that observes a value and compares it calls `b.recordProbe(probeKey(method, sel), value)` in the matcher body, **and** its matcher is wrapped in `b.probing(method, ...)` at construction — with the *same* `method` string, so `probeKey` lines up. Both are no-ops unless `BilobaConfigPollTrajectory` is on (the default).

`recordProbe` alone renders nothing, deliberately. The recorder keeps one series per tab, so "the current series" and "the series that failed" are different things: without the mark, a read that passed and moved on would be attached to whatever failed next, complete with a `flat (the page is not re-evaluating this probe)` diagnosis over a value nobody was waiting on. `probing` marks the series at the one moment Gomega reveals which assertion failed, by asking that matcher for its `FailureMessage`/`NegatedFailureMessage`. Only a marked series renders. So: **add a `recordProbe` without a `probing` wrap and your trajectory is dead weight; wrap with a mismatched `method` and it is dead weight too.** Cover it with a spec that drives the read to a real timeout (`NewWithT(gt)` + a short `WithTimeout`) and asserts on `b.PollTrajectoryForTest()` — `probe_trajectory_test.go` is the model.

Record only where there is a *value trajectory* to show: a matcher that read a value and rejected it (`HaveProperty`, `HaveCount`, `HaveComputedStyleNumeric`, `EvaluateTo`, …). A getter whose failure mode is "no value at all" (the element never appeared, the property was never defined) has nothing to plot — the ordinary failure message and the `AllowMissing` enrichment already say what happened, and a one-row trajectory over a value the poll never saw is a confident wrong answer. One-shot mutations (`b.Run`/`b.RunAsync`) record nothing at all; `b.EvaluateTo`/`b.GetJSValue` are the polling forms that do.

**Two-axis polling (`GetProperty`/`GetProperties`/`GetAttribute`/`GetAttributes`).** These poll until the element is present **and every named property/attribute is defined**. The name params widen `string`/`...string` → `any`/`...any` so each can be a bare `string` or an `AllowMissing`. `b.AllowMissing("name")` exempts one name from the "defined" axis — it comes back `nil` instead of blocking the poll. **Sharp edge:** a name the element type simply can't have (e.g. `disabled` on a `<div>`) would otherwise block the poll forever; it *must* be wrapped in `AllowMissing`. `GetValue`/`GetInnerText`/`GetTextContent` have no "defined" axis (an empty string is a valid value, and so is `nil` for a radio group with nothing checked) — element-present only, no `AllowMissing`.

That sharp edge is **self-explaining**, and a new two-axis getter must keep it that way. The JS handler's not-ready return carries a diagnostic instead of a value — `{success:false, result:{element, undefined:[names]}}` — and the Go side folds it in with `noteUndefinedAxis` + `undefinedAxisTemplate` (`dom.go`), swapping `.WithMessage` for `.WithTemplate`. The timeout then says the element was present the whole time, that it was the *property* that never appeared, and names the exact `b.AllowMissing("...")` call to copy. `{success:false}` still means "retry" — nothing branches on the diagnostic.

**A polling getter doesn't have to be about an element.** `GetLocation`/`GetTitle` (`navigation.go`) and `GetJSValue` (`javascript.go`) are `Get*` getters that poll the *tab*: build the gcustom matcher over `*Biloba` (or over the expression string) and hand `b` itself to `pollOrImmediate` as the actual. The `Get` prefix tracks "polls and returns a value", not "takes a selector". Crucially, these read through CDP, and **a transient CDP error must be a retryable miss** — returning `(false, err)` — never a `Fatalf`. A `Fatalf` inside a poll is a Ginkgo `Fail`, which *panics out* of the surrounding `Eventually` instead of counting as a failed attempt, so the getter can't be polled at all. Any internal caller that needs a single-shot read gets an unguarded `location()`/`title()`-style substrate (cf. `Run`/`run`) so snapshot and failure-rendering paths never poll or fail.

### Atomic JS handler / MatcherResult semantics

Keep the not-found/ready/error distinction inside one round-trip so polling stays clean:
- `(false, nil)` = **not ready** → `Eventually` retries.
- `(false, err)` = **genuine JS error** → Gomega does NOT abort the poll; it retries and surfaces the error inside the "Timed out after…" message at the deadline. True fail-fast on a real error happens only under `Immediate()` (which uses `Expect` = single evaluation). Do **not** special-case errors to abort the poll — that re-introduces the flake.
- `(false, gomega.StopTrying(msg))` = **a condition that can never come true** → stop the poll now and report `msg`. Reserve it for exactly that: a state no amount of waiting can change. The reference cases are `HaveScreenshot`'s **missing baseline file** (the file will not appear because the spec kept asking) and an undecodable PNG, alongside `decodeCapture`'s wrong-target-type. Waiting out a full timeout to say "there is no baseline" would bury the one instruction the user needs. A page that hasn't settled yet is *never* one of these — keep it `(false, nil)`.

### State a method mutates must live in `tabState`

`b.Realistic()`, `b.WithTimeout(d)`, `b.WithPolling(d)`, `b.WithContext(ctx)` and `b.Immediate()` are **shallow copies** of the `Biloba` struct (`nb := *b; nb.flag = true`). So anything a method reads or writes on the tab has to be reachable through a copy:

- **Maps and pointers are fine** — the copy shares them.
- **Slices and bools declared on `Biloba` are NOT.** An `append` through a copy updates the copy's slice header and nothing else, and a read through a copy sees the list frozen at the moment the copy was made. Both directions fail silently.

So a method that registers or accumulates per-tab state puts that state in **`tabState`** (`biloba.go`), which every view shares by pointer. Its membership rule is "what `Prepare()` resets" — `newTabState()` is both the fresh-tab state and the reset, so a field added there can't be forgotten by `Prepare`. `Prepare` resets *through* the pointer (`*b.state = ...`), never by swapping in a new one, or the views would keep the old.

Fields that stay on `Biloba` itself: identity (`Context`, `targetID`, `root`), suite config (the failure-artifact knobs, `downloadDir`), and the view flags themselves — which is the whole point, since those are *supposed* to differ per view.

`go vet` will not catch a mistake here: its copylocks check is what would otherwise flag `nb := *b`, and `lock` is a `*sync.Mutex` so it stays quiet. **`tab_state_internal_test.go` is the guard** — it reflects over `Biloba` and fails on any field a view copies that isn't classified as `reasonIdentity`, `reasonViewFlag`, or `reasonRootOwned`, so adding one forces the decision. The behavioural test is a spec that registers through a *held* view (`rb := b.Realistic()`) and asserts the bare tab sees it — see "registering through a view of the tab" in `network_test.go` and `dialog_handling_test.go`.

### Every command to Chrome goes through `b.runCDP` (`cdp.go`)

`b.Context` carries no deadline, so `chromedp.Do(b.Context, ...)` (or `Call`, `CallBrowser`, `Run`) waits on a wedged Chrome forever — and because a blocked call sits *inside* the poll's callback, Gomega can't preempt it and the `Eventually` deadline never fires. The suite then dies on Ginkgo's own `--timeout` with no failing spec (issue #9). So:

```go
if err := b.runCDP("dispatch keyboard input", chromedp.KeyEvent(keys, opts...)); err != nil { ... }
```

`what` reads as the tail of "Chrome did not ___". `runCDP` applies the backstop deadline (`cdpTimeout`, 30s; `runCDPWithin(cdpAwaitTimeout, ...)` for an awaited promise, where the page's JS sets the duration) and diagnoses the failure as `page_crashed` / `browser_gone` / `deadline_exceeded`, wrapping the original error so `errors.Is` still works.

The backstop is **not** a fifth knob: it deliberately ignores `WithTimeout` (which bounds retries, not liveness) and applies in every bucket, including the two that reject every knob. A Cat 5a waiting command is the exception — there the bound *is* the user's wait, so it builds its context with `waitingContext(default)` (which is `cdpContext` plus the `WithTimeout` override) and runs it with `runCDPIn`.

**`cdp_internal_test.go` is the guard**: it greps the package source and fails on any `chromedp.Run`/`Do`/`Call`/`CallBrowser(b.Context, ...)`. Two traps worth knowing before you work around it:

- **Never bound a context chromedp will allocate on.** The first `chromedp.Run`/`Do`/`Call` on a context is where chromedp starts the browser and the target's event loop, tying both to *that* context — so a deadline there kills Chrome rather than bounding a hang. That's why `cdpContext` calls `ensureChromedpAllocated` first, and why the connect-time probes in `SpinUpChrome`/`bootstrapIsolatedTab` are deliberately left unbounded.
- **Parent on `b.Context`**, never `context.Background()`, or chromedp's executor for the tab drops out of the chain.

### Frame handles get your method for free — if it goes through the bridge

A cross-origin frame handle (`b.Frame(...)`, `frames.go`) is a `*Biloba` whose `Context` is pinned to one frame document with `engine.ScopeToFrameContext`. `engine.EvaluateRawContext` reads that pin, so anything that evaluates through `runBilobaHandler`, `runErr`/`Run`, or an engine `*Context` helper on `b.cdpContext` runs in the frame with no extra code. Three things do need care:

- **Evaluate through the engine.** A raw `chromedp.Evaluate`/`runtime.Evaluate` ignores the pin and runs in the *tab's* main document — silently the wrong page.
- **Coordinates that feed real CDP input or a screenshot clip** come out of biloba.js in the frame's own viewport/document. Pass pointer points through `b.tabClickPoint`/`b.toTabPoint` (translates into the tab and hit-tests the embedding page, so an overlay there reads as not hittable) and clip rectangles through `b.toTabClip`. A caller that owns the scroll position and dispatches exactly where it is told (the low-level `Pointer`) uses `b.toTabPointInPlace`, which neither scrolls the iframe into view nor hit-tests. An out-of-process frame needs no translation — its input lands in its own target — and cannot be screenshotted (`refuseOutOfProcessCapture`). In biloba.js, `measurePoint` (center, or the `b.At` point via `scrollToStableOffsetPoint`) and `measureCorner` walk up the `frameElement` chain only as far as the session's own `window`.
- **Tab-level methods** — navigation, emulation, cookie writes, network interception, dialogs, downloads — start with `if b.refusedOnFrame("Name") { return ... }` so they fail on a frame handle instead of acting on the page that embeds it. Return right away: under the failure-capturing `gt` the spec keeps running. The engine's counterpart is `s.tabOnly(operation)`, and the engine's frame geometry lives in `engine/frame_geometry.go`, shared by both clients.

If the method has frame-specific behavior, add a spec to `frames_test.go` (same-process frames) and, where it differs, to its "Out-of-process iframes" container.

### The four-bucket model and `guardConfig`

Not every method polls. `guardConfig(name, allowed...)` enforces which config knobs (`knobTimeout`/`knobPolling`/`knobContext`/`knobImmediate`) a method accepts:

| Bucket | Examples | Allowed knobs |
|---|---|---|
| **Polling** (Cat 1 actions, Cat 2 `Get*`) | `Click`, `SetValue`, `GetProperty` | all four — skip the guard, route through `pollOrImmediate` |
| **Waiting command** (Cat 5a) | `Navigate`, `Capture*Screenshot*` | `guardConfig(name, knobTimeout, knobContext)` — keep own default deadline; `WithPolling`/`Immediate` hard-error |
| **Snapshot** (Cat 3 `Current*ForEach`, `HasElement`/`Count`) | `CurrentPropertyForEach` | `guardConfig(name)` — no knobs |
| **One-shot mutation** (Cat 4 `*Immediately` actions, Cat 5b, `Run`/`RunAsync`) | `SetCookie`, `ClickEachImmediately`, `Run` | `guardConfig(name)` — no knobs |

Snapshot/one-shot methods call `b.guardConfig("Name")` (no knobs) right after `b.gt.Helper()`; waiting commands pass `knobTimeout, knobContext`. A bare-matcher method (Cat 6) or the under-applied form of a dual method uses `guardBareMatcher` instead.

**Every exported `*Biloba` method that returns a matcher** (`types.GomegaMatcher`, `*ValueMatcher`, or a `*...Query`/`*CookieMatcher` that implements it) calls `b.guardBareMatcher("Name")` as its first statement, so `b.WithTimeout(d).HaveValue(x)` fails instead of silently ignoring the knob. A new matcher also needs an entry in the `bareMatchers` table in `polling_guards_test.go`: the spec after it reflects over `*Biloba` and fails if a matcher-returning method is missing, so an unguarded matcher cannot slip in. A matcher that delegates to another (`HaveInnerText` -> `HaveProperty`, `CookieMatching` -> `HaveCookie`, `HaveDownloaded` -> `DownloadMatching`) guards under its own name and builds the result through an unguarded private helper (`haveProperty`, `haveCookie`), never by calling the other public method: that spec asserts the one recorded failure names the method being constructed (the pointer verbs name themselves in lowercase, `click`, `double-click`, ... - the `pointerVerbs` map), so a method that dropped its own guard cannot pass on its delegate's.

**Naming conventions (poll-by-default).**
- `Get*` (singular) → **polls** until the one element/value you asked about is present.
- `Current*ForEach` → **snapshot** plural getter; no poll, `nil` per missing entry, empty slice when nothing matches (`CurrentPropertyForEach`, `CurrentAttributesForEach`, `CurrentValueForEach`, `CurrentInnerTextForEach`, `CurrentTextContentForEach`). Blessed wait pattern: `Eventually(sel).Should(b.HaveCount(n))` *then* read.
- `*Immediately` → plural action (a one-shot mutation); acts on the current set, no-op on zero, no poll (`ClickEachImmediately`, `SetPropertyForEachImmediately`, `InvokeOnEachImmediately`, `InvokeWithEachImmediately`, `SendKeysToWindowImmediately`). The double-suffix length is an intentional "know what you're doing" smell.

**First-vs-all naming.** If you add a first-element polling getter `GetFoo`, consider its snapshot `CurrentFooForEach` (returns a slice, empty when nothing matches) and/or `EachHaveFoo` matcher counterparts, mirroring `GetProperty`/`CurrentPropertyForEach` and `HaveProperty`/`EachHaveProperty`. The name tells the user which it is.

**`*Each` matchers fail on empty.** `EachBeVisible`/`EachBeEnabled`/`EachHaveClass`/`EachHaveProperty`/`EachHaveInnerText`/`EachHaveTextContent` mean "**≥1 match AND all matches satisfy**." Zero matches **fails** (a vacuous pass is a silent false-positive — exactly the footgun class poll-by-default exists to kill). The `each(cb)` JS combinator still returns empty on no match; the fail-on-empty lives in the Go matcher (return `false` with an "at least one element" message).

**Options (offsets & modifiers) are a distinct type, not a named verb.** Trailing pointer/keyboard options — `b.At(x, y)` and the modifiers `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` (defined in `clicks.go`) — are a separate `any`-typed argument the method peels off, *not* a `ClickAt`/`ShiftClick` method. A method that accepts them takes `args ...any` and splits options from the selector (see `applyPointerOption` in `clicks.go`, and `splitModifiers` for the keyboard side). The modifiers are deliberately shared across both pointer (`Click`/`Tap`/...) and keyboard (`Type`/`SendKeysToWindowImmediately`, in `keyboard.go`) interactions — if you add a new interaction that should honor them, reuse those helpers rather than inventing a parallel option set. (Keyboard methods drop to chromedp's input domain rather than `runBilobaHandler`, since synthetic JS key events can't type into the page.)

**Godoc.** Add a terse comment to every exported symbol, ending with a `Read https://onsi.github.io/biloba/#... ` link to the relevant docs section, matching the existing comments.

## Step 3 — test it

Tests are Ginkgo specs. Add specs to the matching `*_test.go` file (e.g. `dom_test.go`). Use the `biloba-testing` skill for the harness details (`gt`, `ExpectFailures`, fixtures, and the poll-by-default assertion idioms). Cover at minimum:
- the happy path (the fully-applied form, and the matcher form polled with `Eventually`),
- the not-found / timeout path: the fully-applied form polls, so assert it with a short `b.WithTimeout(...)` and `ExpectFailures(ContainSubstring("Timed out after"))` rather than an exact message; add an `Immediate()` spec when you want the fail-fast message,
- failure-message text where you wrote a custom template (reuse the matcher instance that was already `Match`-ed — see the testing skill's `FailureMessage` gotcha),
- for a `*ValueMatcher`: a `.Capture(&x)` spec (the captured value equals what the page held), a `ShouldNot` spec (target untouched), and a wrong-target-type spec (fails fast rather than timing out) — mirror the existing capture specs in `dom_test.go`/`geometry_test.go`.

If you need new DOM to exercise, add or extend a fixture in `./fixtures/*.html`.

Run `make test`, and `make test-all` since DOM interaction can differ between the two Chrome lanes. If you changed `biloba.js`, regenerate `engine/biloba.js` and run `make driver-test` too. The full set of canonical invocations, and when to reach for each, is in the `biloba-testing` skill.

## Step 4 — docs, skills, and changelog

- Update the narrative docs in `docs/index.md` (this is the source of truth for usage; godoc only links to it), and `docs/vitest.md` if the TypeScript client exposes the behavior. User-facing behavior also needs a terse godoc comment ending in a `Read https://onsi.github.io/biloba/#...` link.
- **Update the skills in the same change** when you add or alter a method family, an option, or a convention: the repo skills under `.claude/skills/`, and the shipped Go skills under `plugins/biloba-go/skills/` (plus `plugins/biloba-vitest/skills/` if the TypeScript client exposes the behavior). They go stale silently; when in doubt, update.
- Add a brief entry under `## Unreleased` in `CHANGELOG.md`. **Never release:** do not bump `BILOBA_VERSION`, do not edit a released section of `CHANGELOG.md`, do not tag. Onsi releases via the Release workflow (see `CLAUDE.md`).
