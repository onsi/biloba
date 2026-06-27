---
name: biloba-dom-method
description: How to add a new DOM interaction or matcher to Biloba (a browser-action method like Click/SetValue/HaveProperty/GetProperty). Use when adding or modifying a browser-side primitive that touches biloba.js and the Go wrapper, or when implementing a matcher (assert, capture, or action). Covers the JS bridge, the gcustom matcher pattern, capture matchers (Get*), first-vs-all (Each) variants, tests, and docs.
---

# Adding a DOM method/matcher to Biloba

A DOM interaction in Biloba is split across two layers that move together:

1. **`biloba.js`** — a synchronous, atomic primitive on `window._biloba`.
2. **A Go wrapper** (in `dom.go`, `properties.go`, etc.) that calls the primitive via `runBilobaHandler` and exposes it as a Gomega matcher.

Read `CLAUDE.md` first for the principles. The whole point of doing the work *inside* one JS snippet is atomicity → no flakiness. Never add a Go-side fetch-then-act flow.

## Everything is a matcher; the user always `Eventually`s

There is **no immediate mode**. Every DOM read or action is a Gomega matcher; Biloba itself never polls — the user wraps it in `Eventually`/`Consistently`. The selector (CSS string or `XPath`) is the matcher's *actual*:

```go
Eventually("#go").Should(b.Click())
Eventually("#x").Should(b.SetValue(3))
Eventually("#name").Should(b.GetValue(&name))
```

This is the load-bearing convention: it lets a read/act retry until the element exists and the page settles, instead of acting once and racing async settles. (Biloba used to also offer fully-applied methods that acted immediately and hard-failed via `gt.Fatalf` — that was a chronic flake footgun and is gone. Do not reintroduce a selector-first/immediate branch.)

There are three matcher flavors:

- **Assert** — `Have*` / `Each*` / `Be*`. Boolean checks (`HaveProperty`, `BeVisible`, `EachHaveClass`).
- **Capture** — `Get*`. The selector is the actual; a **trailing pointer** receives the read value, type-coerced (`GetProperty`, `GetValue`, `GetInnerText`).
- **Action** — verbs that mutate (`Click`, `SetValue`, `SetProperty`, `Type`, `DragTo`, `ScrollWheel`, `SetUpload`, …). Matcher-only; they succeed when the action lands.

## Step 1 — add the browser-side primitive in `biloba.js`

Primitives are registered as `b.<name> = ...` inside the `if (!window["_biloba"])` block. Use the existing combinators — match the dense, functional style:

- `one(...chain)` — operates on the **first** element matching the selector. Each step in the chain is `(n, ...args) => r(...)`; the chain short-circuits if a step's `success` is falsy. Use this for single-element actions/checks. Existence is validated for you (`one` returns an error if `sel(s)` is null).
- `each(cb)` — operates on **all** matching elements; `cb` receives the node array. Use this for `Each*` matcher behavior (e.g. the `getPropertyForEach`/`getAttributeForEach` handlers that back `EachHaveProperty`/`EachHaveAttribute`); `selEach` returns an empty node list rather than erroring when nothing matches, and every `Each*` matcher treats zero matches as a failure.
- Result helpers: `r(success, guardMessage)` for boolean checks (a falsy `success` yields a failure with `guardMessage`), `rErr(msg)` for hard errors, `rRes(value)` to return a value.
- `dispatchInputChange(n)` fires `input`+`change` events — reuse it for anything that mutates form state.

Example shapes already in the file:
```js
b.isVisible = one(n => r(n.offsetWidth > 0 || n.offsetHeight > 0 || n.offsetParent != null, "DOM element is not visible"))
b.click    = one(b.isVisible, b.isEnabled, n => r(n.click()))   // composes guards then acts
b.count    = each(ns => rRes(ns.length))
```

Keep checks atomic and pragmatic (e.g. visibility = non-zero offset, not occlusion testing). That is a deliberate stability tradeoff, not a shortcut to fix.

## Step 2 — add the Go wrapper

The Go side calls `b.runBilobaHandler("<jsName>", selector, args...)`, which returns a `*bilobaJSResponse`. Every wrapper returns a `types.GomegaMatcher`. Pick the flavor that matches the API:

**Assert matcher** (boolean check; never fails on its own — returns `(bool, error)`):
```go
func (b *Biloba) BeVisible() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isVisible", selector).MatcherResult()
	}).WithMessage("be visible")
}
```
For matchers that wrap a sub-matcher or need a rich failure message, stash state in a `data` map and use `.WithTemplate(...)` (see `HaveCount`, `HaveProperty`, `HaveClass`). Use `matcherOrEqual(expected)` to accept either a Gomega matcher or a literal value. `HaveProperty(property, expected ...any)` (existence-only at 0 args vs value-matching at 1) is the template for variadic-expected assert matchers.

**Action matcher** (mutates; matcher-only — succeeds when the action lands). Pointer/keyboard actions flow through the shared `pointerInteraction` helper; non-pointer actions look like an assert matcher whose JS handler does the mutation:
```go
func (b *Biloba) SetProperty(property string, value any) types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("setProperty", selector, property, value).MatcherResult()
	}).WithMessage("have its property set")
}
```
Do **not** add a `len(args) > 0` selector-first branch and do **not** call `b.gt.Fatalf` from a matcher — returning `(false, err)` is what makes `Eventually` retry until the element appears and the page settles. (A `gt.Fatalf` panics and aborts even an enclosing `Eventually`.) The only acceptable hard-fail is a true programmer error surfaced as the matcher's returned `error` (e.g. a caller passing a selector where an option was expected).

**Capture matcher** (`Get*`; reads a value into a trailing pointer). Use the typed result getters or `r.Result` (raw `any`) and hand the value to `assignCaptured(dest, value)` (in `capture.go`/`properties.go`), which coerces the JSON-decoded JS value into the pointee, retries cleanly on type mismatch, and treats `dest == nil` as a no-op:
```go
func (b *Biloba) GetProperty(property string, dest any) types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getProperty", selector, property)
		if r.Error() != nil {
			return false, r.Error()        // element absent → retry
		}
		if r.Result == nil {
			return false, nil              // value not present yet → retry
		}
		if err := assignCaptured(dest, r.Result); err != nil {
			return false, err              // wrong/uncoercible type → retry, then time out
		}
		return true, nil
	}).WithTemplate("Failed to capture property {{.Data}}")
}
```
Rules for capture matchers: element absent ⇒ `(false, r.Error())`; `nil`/undefined read ⇒ `(false, nil)` (a capture wants a real value — **exception:** `GetValue` succeeds as soon as the element exists, since `false`/`""`/empty-slice are valid form values); `assignCaptured` error ⇒ `(false, err)`. `assignCaptured` reuses the `to*`/`asFloat64` converters in `properties.go` (keep those — response decoders use them too). A capture into a wrong-typed pointer never matches, so `Eventually` times out with a clear message rather than hard-failing. Page-level captures (`GetLocation`, `GetTitle`) ignore the actual and read via `chromedp.Location`/`chromedp.Title` each poll; idiom is `Eventually(b).Should(b.GetTitle(&t))`, where `b` is just a carrier actual.

**`InvokeOn`/`InvokeWith`** are matcher-only with a firm convention: **the last element of `args` is the capture pointer (or `nil` to discard the return value)**; everything before it is passed to the method/script. Split `dest := args[len-1]` / `invokeArgs := args[:len-1]`, validate `dest` is a pointer or nil, and on success `assignCaptured(dest, r.Result)`. `len(args)==0` is a programmer error the matcher reports.

```go
Eventually(sel).Should(b.InvokeOn("getAttributeNames", &names))           // capture the return value
Eventually(sel).Should(b.InvokeOn("setAttribute", "data-age", "17", nil)) // 2 method args, discard return
Eventually(sel).Should(b.InvokeWith("el=>el.children.length", &n))
```

Capture coerces via `assignCaptured`, so the return value must JSON-round-trip: a `DOMRect` (`getBoundingClientRect()`) serializes to `{}` because its fields live on the prototype — capture a scalar field, or return a plain object literal from `InvokeWith`.

**First-vs-all naming.** A bare matcher acts on the **first** match; the `Each*` counterpart asserts over **all** matches (over the `[]any` of values). When you add a first-element matcher, consider its `Each*` sibling, mirroring `HaveProperty`/`EachHaveProperty`, `HaveAttribute`/`EachHaveAttribute`, `HaveClass`/`EachHaveClass`. The `Each*` two-mode shape (0 args = every match has it; 1+ args = a single matcher applied to the slice, or `HaveExactElements` over the values) is the template — `EachHaveAttribute` was added by mirroring `EachHaveProperty` exactly and reusing the `getAttributeForEach` JS handler. (There is no `Get*ForEach` capture-into-slice family — capture a slice with `GetProperty(prop, &[]string{...})` or assert with `EachHaveProperty`.)

**Options (offsets & modifiers) are a distinct type, not a named verb.** Pointer/keyboard options — `b.At(x, y)` and the modifiers `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` (defined in `clicks.go`) — are the *only* arguments a pointer verb takes (`b.Click(opts...)`), *not* a `ClickAt`/`ShiftClick` method, and never a selector (the selector is the matcher's actual). `parsePointerArgs(verb, args)` collects them into the `pointerConfig`; a non-option arg (e.g. a stray selector) is a programmer error the matcher reports. The modifiers are deliberately shared across both pointer (`Click`/`Tap`/...) and keyboard (`Type`/`SendKeys`, in `keyboard.go`) interactions — if you add a new interaction that should honor them, reuse those helpers rather than inventing a parallel option set. (Keyboard methods drop to chromedp's input domain rather than `runBilobaHandler`, since synthetic JS key events can't type into the page.)

**Godoc.** Add a terse comment to every exported symbol, ending with a `Read https://onsi.github.io/biloba/#... ` link to the relevant docs section, matching the existing comments.

## Step 3 — test it

Tests are Ginkgo specs. Add specs to the matching `*_test.go` file (e.g. `dom_test.go`). Use the `biloba-testing` skill for the harness details (`gt`, `ExpectFailures`, fixtures). Prefer `Eventually` over `Expect` to dogfood the philosophy. Cover at minimum:
- the happy path, polled with `Eventually(sel).Should(matcher)`,
- the not-found / error path — confirm the matcher *retries* (returns `(false, err)`) rather than aborting, by inspecting `matcher.Match(...)`'s returned `err`; use `ExpectFailures(...)` only for genuine programmer-error paths,
- for capture matchers: capture success, capture into a wrong-typed pointer (never matches → times out), and absent-element retries,
- failure-message text where you wrote a custom template.

If you need new DOM to exercise, add or extend a fixture in `./fixtures/*.html`.

Run with:
```
ginkgo -r -p -randomize-all
```

## Step 4 — docs, skills, and changelog

- Update the narrative docs in `docs/index.md` (this is the source of truth for usage; godoc only links to it). User-facing behavior also needs a terse godoc comment ending in a `Read https://onsi.github.io/biloba/#...` link.
- **Update these plugin skills when you change behavior.** They are part of the project's surface and go stale silently — e.g. when keyboard modifiers shipped, the skills weren't updated. If your change adds/alters a method family, an option, or a convention, reflect it here in the same PR. When in doubt, update the skill.
- Stage a brief entry in `CHANGELOG-TMP.md`. **Never release:** do not bump `BILOBA_VERSION`, do not edit `CHANGELOG.md`, do not tag. Onsi releases via `shipit`, which folds `CHANGELOG-TMP.md` into `CHANGELOG.md` and bumps the version (see `CLAUDE.md`).
