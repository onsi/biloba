---
name: api
description: One-line reference for every Biloba method and matcher, grouped by area — selectors/locators, lifecycle, navigation, cookies/storage, tabs, DOM existence/visibility/contents/properties/forms, clicking and interactions (incl. drag/scroll/tap/modifiers/text-selection), realistic mode, keyboard, uploads, element JS, dialogs, downloads, arbitrary JS, network stubbing/aborting/modifying/observing, and screenshots/outline/window. Use to look up the exact method or matcher name and shape. Every DOM read/action is a matcher you poll with Eventually — Get* capture into a pointer, Have*/Each*/Be* assert.
---

# Biloba API reference

Terse lookup. **Everything DOM is a matcher — there is no immediate mode.** You always wrap it in `Eventually` (preferred) or `Expect`; Biloba itself never polls. Selector goes to `Eventually`/`Expect` as the actual, the matcher is what you `.Should(...)`.

- **(matcher)** = returns a matcher; the selector is the `Eventually` actual.
- **(capture)** = a `Get*` matcher: the selector is the actual, a **trailing pointer** receives the value (type-coerced). Wrong/uncoercible type or absent element ⇒ never matches ⇒ `Eventually` times out (it retries through transient absence). Idiom: `Eventually(sel).Should(b.GetProperty("href", &s))`.
- **(assert)** = a `Have*`/`Each*`/`Be*` matcher that asserts a condition.
- **first** = acts on / asserts the first match; **each** (`Each*`) = asserts over all matches (fails when none match).

Selectors are CSS strings, `XPath` (see `biloba:xpath`), or semantic **`Locator`**s. Full docs: <https://onsi.github.io/biloba/>.

## Selectors / locators
Three pathways, all flow through every method/matcher. **CSS is the default** (target stable `#id`/`[data-testid]` hooks, not styling classes); **locators** second (a11y assertions + readable text/label identifiers); **XPath** the rare power tool (axis/ordinal). CSS fastest, XPath fast, locators slowest (full-document ARIA scan).
- **CSS string** (`"#id"`, `".cls"`, `:has()`); `>>>` pierces open shadow roots / same-origin iframes (one boundary per `>>>`). **XPath** via `b.XPath(...)` (see `biloba:xpath`) — does **not** pierce shadow/iframe.
- **Locator constructors** (all have a `*Contains` variant where text-valued): `b.ByRole(role)`; `b.ByText(t)`/`b.ByTextContains(t)`; `b.ByLabel(t)`/`b.ByLabelContains(t)`; `b.ByPlaceholder(t)`; `b.ByAltText(t)`; `b.ByTitle(t)`; `b.ByTestID(id)` (attr = `biloba.TestIDAttribute`, default `"data-testid"`).
- **Role refinements**: `.WithName(n)`/`.WithNameContains(n)` (accessible name); `.Level(n)` (heading level); ARIA-state filters `.Checked()`/`.Disabled()`/`.Expanded()`/`.Pressed()`/`.Selected()`.
- **Composition** (all accept any CSS/XPath/Locator): `.ContainingText(t)`/`.NotContainingText(t)`; `.Containing(sel)`/`.NotContaining(sel)`; `.And(sel)`/`.Or(sel)` (intersection/union); `.Within(scope)`; `.Nth(i)`/`.First()`/`.Last()`. Example: `b.ByRole("listitem").Containing(b.ByText("Delete")).Within("#cart").First()`.
- Locators **pierce open shadow roots** automatically (no `>>>` needed). Accname covers aria-labelledby/aria-label/`<label>`/alt/placeholder/value/text/figcaption/caption/title.

## Lifecycle / config
- `biloba.SpinUpChrome(GinkgoT(), ...SpinUpOption)` — start Chrome (process 1). Options: `HighFidelityHeadless()`, `AutoInstallHeadlessShell()`, `HeadlessShellPath(p)`, `StartingWindowSize(w,h)`, `ChromeFlags(...)`. See `biloba:setup`.
- `biloba.ConnectToChrome(GinkgoT(), ...BilobaConfig)` — open this process's root tab `b`. Config: see `biloba:debug-failures`.
- `b.Prepare()` — reset the root tab between specs (BeforeEach, `OncePerOrdered`).
- `b.Context` — the tab's `chromedp` context (escape hatch).

## Navigation
- `b.Navigate(url)` — navigate, assert `200`.
- `b.NavigateWithStatus(url, code)` — navigate, assert a specific status.
- `b.GetLocation(&dest)` (capture) / `b.GetTitle(&dest)` (capture) — page-level capture of current URL / title. These ignore the actual and read the live page each poll, so `b` is just a carrier: `Eventually(b).Should(b.GetTitle(&t))`.
- `b.HaveURL(string|matcher)` (assert) — assert tab URL.
- `b.HaveTitle(string|matcher)` (assert) — assert tab title.

## Cookies & storage  (navigate to a real origin first)
- `b.SetCookie(...Cookie)` — set one or more cookies (default domain = current URL).
- `b.GetCookies()` → `Cookies` — all cookies in this context.
- `b.ClearCookies()` — clear them.
- `b.HaveCookie(name|matcher)` (matcher) — chain `.WithValue/.WithPath/.WithDomain/.WithSameSite/.WithSecure(...)/.WithHTTPOnly(...)`.
- `b.CookieMatching(...)` — same query as a predicate for `Cookies.Find/Filter`.
- `b.HaveNumCookies(int|matcher)` (matcher).
- `b.LocalStorage()` / `b.SessionStorage()` → handle with `Set(k,v)`, `Get(k,&ptr)`, `GetAll()`, `Remove(k)`, `Clear()`, `Length()` (JSON round-tripped).
- `b.HaveLocalStorageItem(key[, value])` / `b.HaveSessionStorageItem(...)` (matcher).
- `b.HaveNumLocalStorageItems(...)` / `b.HaveNumSessionStorageItems(...)` (matcher).

## Tabs
- `b.NewTab()` → `*Biloba` — new isolated tab (own context); closed by `Prepare()`.
- `tab.Close()` — close a tab (returns error; `Eventually(tab.Close).Should(Succeed())` during downloads).
- `b.AllTabs()` / `b.AllSpawnedTabs()` → `Tabs`.
- `b.HaveTab()` / `b.HaveSpawnedTab()` (matcher) — chain `.WithURL/.WithTitle/.WithDOMElement(selector)`.
- `b.TabMatching()` — same query as a predicate for `Tabs.Find/Filter`.

## Existence, count, visibility, enabled
- `b.Exist()` (assert) — element matches. (No `HasElement` — use `Eventually(sel).Should(b.Exist())`.)
- `b.HaveCount(int|matcher)` (assert) — number of matches. (No `Count` — use `HaveCount`.)
- `b.BeVisible()` (assert) — non-zero `offsetWidth`/`offsetHeight`. / `b.EachBeVisible()` (assert) — every match visible (fails if none match).
- `b.BeEnabled()` (assert) — `!el.disabled`. / `b.EachBeEnabled()` (assert) — every match enabled (fails if none match).
- `b.BeClickable()` (assert) — visible + enabled + topmost at its center (deterministic occlusion guard; opt-in, `Click` does **not** run it).

## Contents, classes, attributes, state
- `b.GetInnerText(&dest)` (capture) — `innerText` of the first match. / `b.HaveInnerText(string|matcher)` (assert, exact) / `b.EachHaveInnerText(...)` (assert, over all matches).
- `b.GetTextContent(&dest)` (capture) — `textContent` of the first match. / `b.HaveTextContent(string|matcher)` (assert) / `b.EachHaveTextContent(...)` (assert).
- `b.HaveText(string|matcher)` (assert) — trims & collapses whitespace before matching.
- `b.HaveClass(string|matcher)` (assert) — string ⇒ "list contains"; matcher receives `[]string`. / `b.EachHaveClass(string)` (assert) — every match has the class (fails if none match).
- `b.HaveAttribute(name[, string|matcher])` (assert) — HTML attribute via `getAttribute`. / `b.EachHaveAttribute(name[, ...])` (assert) — every match has the attribute (0 args), or a matcher / `HaveExactElements` over the `[]any` of values (1+ args) — mirrors `EachHaveProperty`.
- `b.HaveComputedStyle(prop, string|matcher)` (assert) — via `getComputedStyle`.
- `b.BeChecked()` (assert) — checkbox/radio checked.
- `b.BeFocused()` (assert) — is `document.activeElement`.

## Properties  (`.` paths like `dataset.name`; JS types preserved — numbers are `float64`)
- `b.GetProperty(name, &dest)` (capture) — capture a property of the first match, coerced into `dest`: `Eventually(sel).Should(b.GetProperty("dataset.side", &s))`.
- `b.SetProperty(name, value)` (matcher) — set a property on the first match: `Eventually(sel).Should(b.SetProperty("foo", 3))`.
- `b.HaveProperty(name[, value|matcher])` (assert) — assert a property of the first match.
- `b.EachHaveProperty(name[, ...])` (assert) — over all matches: 0 args = each has the property; 1+ args = matcher / `HaveExactElements` over the `[]any` of values.
- (Removed: `GetPropertyForEach`/`SetPropertyForEach`/`GetProperties`/`GetPropertiesForEach` and the `Properties`/`SliceOfProperties` types — assert with `EachHaveProperty`, or capture per-element with `GetProperty` after selecting via `.Nth(i)`.)

## Form values  (rationalizes text/checkbox/radio/multi-select)
- `b.GetValue(&dest)` (capture) — capture the first match's value into `dest` (bool for checkbox, checked radio's `value`, `[]string` for multi-select). Succeeds as soon as the element exists; `false`/`""`/empty slice are valid values.
- `b.SetValue(value)` (matcher) — `Eventually(sel).Should(b.SetValue(3))`. Requires visible+enabled; focuses, sets, blurs, fires `input`+`change`. Does **not** type real keys. For a `<select>` the value is matched against the **option `value`**, not its visible label (assert labels via `option.textContent`).
- `b.ValueLabel(label)` — wrap a `SetValue` arg to target a `<select>` option by its **visible label** instead of its value: `Eventually(sel).Should(b.SetValue(b.ValueLabel("Sonnet")))`. Multi-select: pass a slice whose entries are `ValueLabel`s (labels and raw values may be mixed). `<select>` only.
- `b.HaveValue(value|matcher)` (assert).

## Clicking & interactions  (pragmatic simulations; all matcher-only — `Eventually(sel).Should(b.Verb(opts...))`)
- `b.Click(opts...)` (matcher) — visible+enabled, then `el.click()`: `Eventually("#go").Should(b.Click())`.
- `b.DblClick(opts...)` (matcher) — two clicks + `dblclick`. `b.RightClick(opts...)` (matcher) — `mousedown`/`mouseup`/`contextmenu`. `b.MiddleClick(opts...)` (matcher) — `mousedown`/`mouseup`/`auxclick`.
- `b.Tap(opts...)` (matcher) — synthetic touch/pointer events + `click` (realistic: real CDP `touchStart`/`touchEnd`); accepts `b.At(...)`, ignores modifiers.
- **Pointer options** — `b.At(x,y)` (offset from top-left, à la canvas/map/slider), `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` (⌘/Win) — passed to `Click`/`DblClick`/`RightClick`/`MiddleClick`/`Tap`. They compose: `Eventually(sel).Should(b.Click(b.At(30,40), b.Shift()))`. In fast mode any option switches a click off native `el.click()` to a synthetic event carrying coords+flags; realistic uses real CDP input natively.
- `b.DragTo(target)` (matcher) — pointer-based drag (`pointerdown`/`move`/`up`); drives @dnd-kit-style DnD, not native HTML5 `draggable`. Matcher subject is the source: `Eventually(src).Should(b.DragTo(tgt))`.
- `b.ScrollWheel(deltaX, deltaY)` (matcher) — `wheel` event then scrolls nearest scrollable ancestor (realistic: real CDP wheel); +deltaY=down, +deltaX=right: `Eventually(sel).Should(b.ScrollWheel(0, 200))`.
- `b.Focus(opts...)` / `b.Blur(opts...)` / `b.Hover(opts...)` (fires pointer/mouse events, not CSS `:hover`) / `b.ScrollIntoView(opts...)` — all (matcher).
- `b.SelectText(opts...)` (matcher) — select all of the element's text as a real `window.getSelection()` range, dispatching `mouseup` (drives highlight→menu/annotation UIs).
- `b.SelectRange(start, end)` (matcher) — select chars `[start, end)` across the element's text nodes; same range+mouseup. Read back with `Eventually("window.getSelection().toString()").Should(b.EvaluateTo(…))`.
- `b.ClearSelection()` — clear any active selection (no selector, no matcher).
- (Removed: `ClickEach` — assert presence then drive each match, or click via a `.Nth(i)` locator.)

## Realistic mode  (opt-in; real CDP input instead of fast JS simulation)
- `b.Realistic()` → `*Biloba` — a view of the **same tab** whose interactions run through real Chrome DevTools Protocol input: scrolls into view, waits for stability, refuses to click through an occluding overlay, moves the real pointer (CSS `:hover` activates), dispatches genuine mouse/touch/key input. Per-spec opt-in (real round-trips, can reintroduce flake); the whole interaction vocabulary above works on it. No per-call decorator.
- Compose inline (`b.Realistic().Click(sel)`), per-spec (`rb := b.Realistic()`), or per-suite (`Label("realistic")` + `BeforeEach{ rb = b.Realistic() }`, then `ginkgo --label-filter='realistic'`/`'!realistic'`). Fast-vs-realistic capability matrix: <https://onsi.github.io/biloba/#realistic-interactions>.

## Keyboard  (real key events, via chromedp)
- `b.Type(parts..., opts...)` (matcher) — focus the selected element, then send genuine keystrokes; **appends**. `parts` are text strings and/or named `biloba.Keys` (mixable). Focusing scrolls the element into view: `Eventually(sel).Should(b.Type("hello"))`, `Eventually(sel).Should(b.Type("gophers", biloba.Keys.Enter))`.
- `b.SendKeys(...parts)` — IMMEDIATE (kept; targets the **focused** element — not an element-action footgun, there is no selector): send text + named keys to whatever has focus. No matcher form. To send keys to a *selected* element, use the `b.Type` matcher instead (it polls, focuses, then sends).
- `biloba.Keys.{Enter,Tab,Escape,Backspace,Delete,Arrow{Up,Down,Left,Right},Home,End,PageUp,PageDown}`.
- **Modifiers** `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` work here too (same values as the pointer modifiers): pass them to `Type` or `SendKeys` for Shift-Enter, ⌘-A, etc. — `Eventually(sel).Should(b.Type(biloba.Keys.Enter, b.Shift()))`.

## Uploads
- `b.SetUpload(path)` or `b.SetUpload([]string{...})` (matcher) — set `<input type=file>` files via CDP (paths must exist on Chrome's machine); fires `change`: `Eventually(sel).Should(b.SetUpload("/abs/path"))`. Multiple files must be a single `[]string`.

## Run JS on selected elements  (matcher-only; **last arg is the capture pointer, or `nil` to discard**)
- `b.InvokeOn(method, ...args, dest)` (matcher) — `el[method](...invokeArgs)` on the first match. Trailing `dest` is a pointer the return value is coerced into, or `nil`: `Eventually(sel).Should(b.InvokeOn("getAttributeNames", &names))`; `Eventually(sel).Should(b.InvokeOn("setAttribute", "data-age", "17", nil))`.
- `b.InvokeWith(jsFn, ...args, dest)` (matcher) — `jsFn(el, ...invokeArgs)` on the first match; same trailing-pointer convention: `Eventually(sel).Should(b.InvokeWith("el=>el.children.length", &n))`; `Eventually(sel).Should(b.InvokeWith("(el,t)=>el.append(t)", "hi", nil))`.
- The trailing `dest` is **required** (a pointer or `nil`) — there is no zero-arg form. (Removed: `InvokeOnEach`/`InvokeWithEach`.)
- Capture coerces the return *by value*: a `DOMRect` (`getBoundingClientRect()`) serializes to `{}` (its fields are prototype getters) — capture a scalar field or return a plain object literal from `InvokeWith`.

## Dialogs  (register handlers BEFORE the triggering action; per-tab; reset by Prepare)
- `b.HandleAlertDialogs()` / `HandleConfirmDialogs()` / `HandlePromptDialogs()` / `HandleBeforeUnloadDialogs()` → `DialogHandler`.
- chain `.MatchingMessage(string|matcher)`, `.WithResponse(bool)`, `.WithText(s)`.
- `b.RemoveDialogHandler(h)`.
- `b.Dialogs()` → filter `.OfType(biloba.DialogType...)`, `.MatchingMessage(...)`, `.MostRecent()`.
- `b.HaveAlertDialog(...)` etc. (matcher). Defaults: alerts accepted; confirm/prompt cancelled; beforeunload accepted.

## Downloads  (per-tab; auto-tracked)
- `b.AllDownloads()` / `b.AllCompleteDownloads()` → `Downloads`.
- `b.HaveDownloaded([filename])` (matcher) — chain `.WithURL(...)`, `.WithContent([]byte|matcher)`; complete downloads only.
- `b.DownloadMatching(...)` — predicate for `Downloads.Find`.
- `Download`: `.URL`, `.Filename`, `.IsComplete()/.IsCancelled()/.IsActive()`, `.Content()` → []byte.

## Arbitrary JS  (runs on the global `window`; wrap object literals in parens)
- `b.Run(script[, &ptr])` → any — synchronous **expression**; returns the decoded value (no `return` allowed at top level — it errors with a hint pointing to `RunAsync`/IIFE). Pollable: `Eventually(b.Run).WithArguments(expr).Should(matcher)` (it's a `func(string,...any) any`) — the fix for a single-shot read that races an async settle (`biloba:flaky-specs`).
- `b.RunAsync(script[, &ptr])` / `b.RunErrAsync(...)` — body of an async fn; you `return` the awaited value (use this for `await`/`fetch`).
- `b.EvaluateTo(value|matcher)` (matcher) — assert a JS expression's result. Numbers decode to `float64` — use `BeNumerically`, not `Equal(intLiteral)`.
- `b.JSFunc(script)` → `.Invoke(...args)` string — JSON-encodes args into an invocable snippet.
- `b.JSVar(nameOrExpr)` — reference a JS variable/expression as a `JSFunc` argument (don't quote it).

## Network  (per-tab; reset by Prepare)
- `b.StubRequest(url string|matcher, biloba.StubResponse{Status,Body,Headers})` — first handler enables interception; unmatched requests pass through. Handlers below share one ordered, first-match-wins list.
- `b.AbortRequest(url string|matcher)` — fail matching requests (page's fetch rejects).
- `b.ModifyRequest(url string|matcher)` → builder `.WithURL(u).WithMethod(m).WithHeader(n,v).WithBody(b)` — continue to the real network with overrides (only what you set).
- `b.ModifyResponse(url string|matcher)` → builder `.WithStatus(s).WithHeader(n,v).WithBody(b)` or `.Using(func(biloba.InterceptedResponse) biloba.StubResponse)` — rewrite the real response (reads real status/headers/body; heavier: pauses twice).
- `b.HaveMadeRequest(url string|matcher)` (matcher) — chain `.WithMethod(m)`.
- `b.AllRequests()` → `Requests` (each `*Request` has `.URL/.Method/.Headers/.ResourceType`); `b.RequestMatching(...)` predicate for `.Find/.Filter`.
- `b.BeNetworkIdle()` (matcher) — zero in-flight requests. Tracks **HTTP** requests only (keyed on `Network.requestWillBeSent`/`loadingFinished` request IDs); a long-lived **WebSocket** does not keep it busy, so it won't wait for WS frames.

## Screenshots, outline, window  (details in biloba:debug-failures)
- `b.Outline()` → string — indented DOM text.
- `b.A11yOutline()` → string — accessibility tree (role + name).
- `b.CaptureScreenshot()` → []byte (PNG) / `b.CaptureImgcatScreenshot()` → string / `b.CaptureScreenshotToFile(path)` → abs path.
- `b.CaptureScreenshotOf(selector)` → []byte / `b.CaptureImgcatScreenshotOf(selector)` → string / `b.CaptureScreenshotOfToFile(selector, path)` → abs path — clipped to the first matching element (any selector; works below the fold and across `>>>` boundaries).
- `b.SetWindowSize(w, h, ...opt)` (auto-resets via DeferCleanup) / `b.WindowSize()`. Because it registers its own `DeferCleanup` to restore the prior size, you don't need a manual restore — and you must **not** call it from inside another `DeferCleanup` (Ginkgo forbids nesting), so call it bare in `BeforeEach`/`BeforeAll`.
