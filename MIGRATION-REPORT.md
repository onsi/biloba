# Migration Report — "Drop Immediate Mode" (branch `drop-immediate-mode`)

## TL;DR

The redesign collapses Biloba's dual immediate/matcher DOM API into a **single matcher-only
surface**. Every interaction and query is now a Gomega matcher you wrap in `Eventually`/`Expect`,
with the selector supplied by the assertion. The library, `biloba.js`, docs (README + `docs/index.md`)
and skills were migrated in an earlier run; **this run migrated the test suite and verified the whole
branch green**. No production code was changed during the test-migration run (only two spec assertion
strings), and the final verification gates all passed clean.

## Verification results

| Gate | Result |
|---|---|
| `go build ./...` | PASS (exit 0) |
| `go vet ./...` | PASS (clean) |
| Test compile (`go test -run NONE -vet=off ./`) | PASS |
| `make test` (headless-shell, 9 procs, `-p --randomize-all`) | PASS — 574/574 in ~5.3s |
| `make test-all` default lane | PASS — 574/574 in ~6.3s |
| `make test-all` google-chrome high-fidelity lane (`BILOBA_TEST_HIGH_FIDELITY=true`) | PASS — 574/574 in ~81s |
| `make stress-test` (6 procs, 41 runs, under `stress --cpu 4 --io 1`) | PASS — all 41 runs 574/574, no flakes/timeouts/panics (run twice for confidence) |

Note on the stress lane: the trailing `stress: FAIL ... got signal 15` lines are the Makefile's
`pkill`/`kill` cleanup reaping the load-generator workers after the suite finishes — expected
teardown, printed after "Test Suite Passed", not a failure.

Build/vet/compile were re-confirmed in this run before committing.

## What changed, by area

### New file: `capture.go`
The heart of the new read/capture machinery, shared by every `Get*` matcher and the `Invoke*`
capture path:
- `assignCaptured(dest, value)` — coerces a JSON-decoded JS value into a destination pointer with
  explicit rules (see idioms below). `dest == nil` is the documented "discard the return value" no-op.
- `captureMatcher(dest, allowNil, description, read)` — builds a `Get*` matcher. A read error or a
  nil value (unless `allowNil`) is reported as a *failed, retrying* attempt so `Eventually` keeps
  polling; otherwise the value is coerced via `assignCaptured`. `allowNil` is set for `GetValue`
  (where `false`/`""`/empty are legitimate form values).
- `validateCaptureDest(dest)` — enforces the `Invoke*` trailing argument is `nil` or a pointer.
- `failingMatcher(format, args...)` — a matcher that always errors. Used so construction-time
  programmer errors (missing capture pointer, etc.) surface through `Eventually`/`Expect` instead of
  panicking or aborting — preserving Biloba's "never act immediately, never panic at construction"
  contract now that there is no immediate path.

### `dom.go`, `properties.go` — matcher-only conversions, removals, additions
- All interactions/queries return `types.GomegaMatcher`. Removed the immediate forms and the
  `gt.Fatalf` calls inside them.
- `GetProperty`, `GetAttribute`, `GetValue` reshaped from `(selector, name) → value` immediate reads
  into capture matchers `(name, dest) → matcher` (selector supplied by the assertion).
- New page-/element-level capture matchers: `GetInnerText`, `GetTextContent` (and `GetLocation`,
  `GetTitle` in `navigation.go`).
- New `EachHaveAttribute` matcher (all-matches variant of `HaveAttribute`), backed by a new
  `eachHasAttribute` combinator in `biloba.js`.
- `SetProperty`/`SetValue` are matcher-only with fixed arity (`SetProperty(property, value)`,
  `SetValue(value)`).
- `InvokeOn`/`InvokeWith` became matchers with the trailing-pointer convention (see idioms).
- **Removed**: the `Properties` and `SliceOfProperties` types and all their accessor/Find/Filter
  methods; `GetProperties`/`GetPropertiesForEach`/`SetPropertyForEach`; the standalone reads
  `Count`, `InnerText`(`ForEach`), `TextContent`(`ForEach`), `HasElement` (now internal
  `hasElement`); `ClickEach`, `InvokeOnEach`, `InvokeWithEach`. Their `biloba.js` handlers
  (`getProperties`, `getPropertiesForEach`, `setPropertyForEach`, `clickEach`, `invokeOnEach`,
  `invokeWithEach`) were deleted too.

### `clicks.go`, `keyboard.go`, `upload.go`, `realistic.go`
- `parsePointerArgs`/`pointerInteraction` simplified — no more `immediate` return value or
  `notActionable` message; they just parse options and build a matcher.
- Pointer/keyboard/upload actions (`Click`, `DblClick`, `RightClick`, `MiddleClick`, `Tap`, `Hover`,
  `DragTo`, `ScrollWheel`, `Focus`, `Blur`, `ScrollIntoView`, `SelectRange`, `Type`, `SetUpload`)
  are matcher-only; fixed-arity ones lost their `args ...any` shims.
- `realistic.go` dropped `realisticClickEach` (the realistic backing for the removed `ClickEach`).

### `navigation.go`, `tabs.go`
- `Location()`/`Title()` (immediate, `Fatalf`-on-error) became internal `location()`/`title()` that
  return `(string, error)`. They back `HaveURL`/`HaveTitle` (which now propagate the error so the
  matcher keeps polling) and the new `GetLocation`/`GetTitle` capture matchers.
- `tabs.go` updated to consume the internal `title()`/`location()`/`hasElement()` (errors swallowed
  where a tab-query just needs a best-effort value).

### Test suite (this run's focus)
The bulk spec migration was already on disk when this run started (package compiled cleanly,
`go vet` clean). Only **two specs failed at runtime**, both in `selection_test.go`
(`SelectText` substring-not-found and not-enough-occurrences).

- **Root cause — not a bug.** `biloba.js`'s `one(...)` combinator annotates the *final* chain
  result's error with the selector (`biloba.js:227`), so `SelectText` now returns
  `could not find occurrence 1 of "zzz" (found 0 occurrence(s)): #repeated`. The two specs were
  written against the pre-annotation message.
- **Fix applied.** Updated the expected `MatchError` strings in `selection_test.go` (lines 68 and 74)
  to include the `: #repeated` selector annotation. More-informative and consistent with the existing
  "no element found" message that already carried the selector. **No library code changed.**

## Key design idioms (for future maintainers)

1. **Carrier-actual page reads — `GetLocation`/`GetTitle`.** These are page-level: they ignore the
   matcher's actual and read from the tab each poll. Apply them to the tab itself as a carrier:
   ```go
   var url string
   Eventually(b).Should(b.GetLocation(&url))
   ```
   `HaveURL`/`HaveTitle` follow the same carrier pattern (`Eventually(b).Should(b.HaveURL(...))`).

2. **`Invoke*` trailing-pointer convention.** The selector comes from the assertion; the **last**
   element of `args` is the capture pointer — or `nil` to discard the return value. Everything before
   it is passed to the JS call. A missing trailing argument is a programmer error reported via
   `failingMatcher` ("InvokeOn/InvokeWith requires a trailing capture pointer or nil"):
   ```go
   var rect map[string]any
   Eventually(sel).Should(b.InvokeOn("getBoundingClientRect", &rect))
   Eventually(sel).Should(b.InvokeOn("setAttribute", "data-age", "17", nil)) // 2 args, discard
   Eventually(sel).Should(b.InvokeWith("(el,t)=>el.append(t)", "hi", nil))
   ```

3. **Capture coercion rules (`assignCaptured`).** `dest==nil` → no-op; otherwise a non-nil pointer is
   required. `*any` takes the value as-is; `*string`/`*bool` require a matching JS type; the numeric
   pointer kinds require a numeric value (coerced through `float64`); `*[]string`/`*[]any` require a
   JS array; anything else falls back to reflection (assignable/convertible, else error). A coercion
   error becomes a *retrying* attempt, so a wrong/uncoercible type makes `Eventually` **time out with
   a clear message** (e.g. `cannot capture string into *int`) rather than returning a zero value or
   aborting.

4. **Never poll, never abort at construction.** Matchers are built with `gcustom.MakeMatcher` and
   return `(bool, error)`; Biloba returns matchers and lets the user wrap them. Construction-time
   programmer errors return a `failingMatcher` so they surface through the assertion.

## Specs dropped or reshaped

- **`selection_test.go`** (lines 68, 74): updated expected error strings for the selector annotation
  (the only runtime change this run; see root-cause above).
- **`properties_test.go`**: the largest reshape. All specs for the removed `Properties`/
  `SliceOfProperties` types and `GetProperties`/`SetPropertyForEach` were dropped; `GetProperty`/
  `GetAttribute`/`GetValue` specs rewritten as capture-matcher assertions covering success,
  absent-element retry, not-present retry, and wrong-type/uncoercible time-out cases.
- **`ExpectFailures`-on-immediate cases across the suite**: every spec that called an immediate method
  and then asserted `ExpectFailures(...)` (relying on the old `gt.Fatalf` path) was reshaped into an
  `Eventually(...).Should(...)`/`Expect(...)` assertion, since errors no longer fatal-abort — they now
  fail the wrapping assertion. This touched `dom_test.go`, `properties_test.go`, `clicks`/
  `interactions_test.go`, `keyboard_test.go`, `locator_test.go`, `tabs_test.go`, and others.
- **Coverage confirmed present** in the migrated suite: `Get*` capture success / absent-retry /
  not-present-retry (`properties_test.go`), wrong-type-times-out / cannot-coerce
  (`properties_test.go`, `dom_test.go:831`), `EachHaveAttribute` (`dom_test.go:701`), and the full
  `Invoke*` trailing-pointer matrix — capture, `nil` opt-out, and missing-trailing-pointer error
  (`dom_test.go:1117-1180`).

## Left undone / needs human judgment

- **None blocking.** Build, vet, all three gates (test / google-chrome / stress) are green.
- The `selection_test.go` message change documents an *intentional* library behavior (selector now
  appended to the final-result error). If the maintainer prefers the old terser message, that is a
  library decision (`biloba.js:227`), not a test fix — flagging it for awareness.
- This is a **pre-1.0 breaking API change**. Per repo policy I did **not** release: no
  `BILOBA_VERSION` bump, no `CHANGELOG.md` edit, no tag, no push. The branch is committed locally only.

## Staged `CHANGELOG-TMP.md` entry

A `### Breaking Changes` block was added to `CHANGELOG-TMP.md` (above the existing Features/Fixes
sections):

- Immediate mode is gone — the DOM API is now matcher-only; no dual forms; no `gt.Fatalf` from
  methods (programmer errors surface via failing matchers).
- `Get*` reads are capture matchers taking a trailing destination pointer (incl. new page-level
  `GetInnerText`/`GetTextContent`/`GetLocation`/`GetTitle`), retrying on absent/uncoercible values.
- `InvokeOn`/`InvokeWith` are matchers with the trailing-pointer (or `nil`) convention.
- Removed: `Properties`/`SliceOfProperties` and `GetProperties`/`GetPropertiesForEach`/
  `SetPropertyForEach`; `Location`/`Title`/`Count`/`InnerText`/`TextContent` (+`*ForEach`) and
  `HasElement`; `ClickEach`/`InvokeOnEach`/`InvokeWithEach` (incl. realistic `ClickEach`).
- Added: `EachHaveAttribute` matcher.
