## Unreleased

### Features

### Fixes

## 0.29.2

### Fixes

- TypeScript: `bilobad` no longer sometimes reports work that ran out of time as cancelled (`CANCELLED`, or `context canceled` in a message), for example while listing or waiting for frames and tabs.

### Maintenance

- Go: Biloba can be used with any Go 1.26 release: its `go.mod` asks for Go 1.26.0 instead of 1.26.7.
- Go: Biloba requires cdproto v0.162.8 or later, Ginkgo v2.41.2 or later and Gomega v1.47.8 or later.

## 0.29.1

### Maintenance

- Go: Biloba requires chromedp v0.25.0 or later, cdproto v0.162.7 or later, Ginkgo v2.40.4 or later and Gomega v1.47.5 or later.
- Go: the Ginkgo and Gomega minimums went up again before this release, to Ginkgo v2.40.5 and Gomega v1.47.6.

## 0.29.0

### Features

- Go: Windows is supported. Biloba's suites now run on Windows x64 in CI.
- TypeScript: Windows on x64 is supported. `npm install -D vitest biloba` installs the `bilobad` daemon from the new `biloba-win32-x64` package, and the GitHub release carries a `windows_amd64` archive. Windows on arm64 is not supported.

### Fixes

- Go and TypeScript: on Windows, Chrome no longer outlives the process that launched it. Chrome runs in a job object, so Windows ends it and everything it started when that process exits or is killed, and a Chrome that hangs during launch is ended before the retry. The TypeScript client lets `bilobad` shut down by itself rather than killing it, so the temporary profile directory is removed too, also when the process that called `startSharedBrowser` or `connect` exits or is killed.
- Go and TypeScript: on Windows, launching full Chrome (`HighFidelityHeadless()`, `mode: "headless"`, or a headful run) no longer makes a failed sign-in to the current user's account. Chrome tries a blank password the first time it uses a profile, and Biloba gives it a new one for every launch, so ten launches in ten minutes could lock the user out.
- TypeScript: focus and blur events now fire in full Chrome (`mode: "headless"` or `"headful"`), as they already did in the Go client and in `chrome-headless-shell`. Full Chrome only sends them to a page it takes to have the system focus, so `focus()`, `blur()` and `blurFocused()` moved the focus but `onFocus` and `onBlur` handlers never ran.
- TypeScript: closing a session just after a download began no longer leaves an empty `biloba-engine-downloads-*` directory behind in the temporary directory, which happened mostly on Windows.

## 0.28.1

### Fixes

- Go: `SpinUpChrome` no longer leaves Chrome running when an interrupt, or the suite's `--timeout`, arrives while it waits for Chrome to start. It now registers the cleanup that kills Chrome (and any process naming its profile) before it starts Chrome, so the cleanup Ginkgo runs for the abandoned node ends the launch too.
- Go: a method that registers its own `DeferCleanup` (`SetOffline`, `SetWindowSize`, `SetUserAgent`, `InstallClock`, `StartScreencast`, ...) no longer makes Ginkgo exit the process when it runs in a cleanup, reporting or `DeferOnFailure` node, where Ginkgo takes no `DeferCleanup`. The next `Prepare()` runs its cleanup instead, or the end of the suite when no `Prepare()` follows. A `SetUserAgent` or `SetWindowSize` cleanup left that way puts back the value the spec started with, not the one it replaced; every queued cleanup runs even if one fails, and the first failure is reported once `Prepare()` is done.
- Go: a user agent set for the whole suite, in `BeforeSuite`, `SynchronizedBeforeSuite` or `BeforeAll`, now survives a spec that sets its own. `Prepare()` used to forget it while Chrome kept it, so the spec's undo cleared the override, and which later specs lost the suite's user agent depended on spec order.

### Maintenance

- Go: Biloba requires cdproto v0.162.3 or later, Ginkgo v2.40.0 or later and Gomega v1.47.2 or later, and its `go` directive is `go 1.26.7`, a patch release of the oldest supported Go.
- Biloba's own tests now run as Ginkgo plans (`.ginkgo/plans.jsonc`, `make test`), on Ginkgo v2.40.0.

## 0.28.0

### Breaking Changes

- Go and TypeScript: a negated geometry assertion no longer passes on an element that has no layout box. `Expect(tab).NotTo(b.Overlaps(zeroWidthEl))` passed without measuring anything; now an element present but not laid out is an error naming it and the box read (`the other element #grip was present but had no layout box (width 0, height 120)`), so the assertion keeps retrying and fails at the deadline, in either direction. An element with no box at all (`display: none` or `contents`) is reported as such, naming the display value, and is not advised to use `AllowZeroSize`, which would only read a 0×0 box at the origin. This covers the pairwise matchers, `HaveGapBetween`, `HaveBoundingBox`, `HaveBoundingBoxes`, `HaveOffsetTopWithin`/`HaveOffsetLeftWithin`, and `BeInViewport` in Go; TypeScript already refused the negation and now gives the same reason.

### Features

- Go and TypeScript: blur and check the focused element at the page level. Go's `b.BlurFocused()` and TypeScript's `session.blurFocused()` blur the document's `activeElement` (firing its blur handler), and do nothing when no element is focused or the `<body>` is; a focused `<iframe>` is blurred from the embedding page without reaching into it. Go's `b.HaveNothingFocused()` (`Eventually(b).Should(b.HaveNothingFocused())`) and TypeScript's `session.expectNothingFocused()` pass when the `activeElement` is `null` or the `<body>`, and a failure names the element that holds focus. Both act on a frame handle's own document. The blur does not wait for focus to be gone; assert that separately.
- Go and TypeScript: align `ScrollIntoView`. Go's `b.Aligned(block, inline)` (with `biloba.ScrollStart`, `ScrollCenter`, `ScrollEnd`, `ScrollNearest`) and `b.Centered()`, and TypeScript's `scrollIntoView({block, inline})`, take the DOM's alignments. Without a container they use the native `scrollIntoView`, which scrolls every scrollable ancestor; with `WithinScroller`/`within` the element is aligned against that container on both axes. An alignment combined with a top offset is refused at once.
- Go and TypeScript: write scroll positions. Go's `b.ScrollTo(selector, b.ScrollTop(y), b.ScrollLeft(x))` sets the axes you name and `b.ScrollBy(selector, dx, dy)` moves by an offset; `b.ScrollTopMax()` and `b.ScrollLeftMax()` scroll to the end of an axis. TypeScript has `locator.scrollTo({left, top})` (`"max"` for the end) and `locator.scrollBy({left, top})`. They are instant whatever the CSS `scroll-behavior`, don't wait for the page's `scroll` event, poll until the element is present, and treat `html` as the page.
- Go and TypeScript: read zero-size boxes. Go's `Locator.AllowZeroSize()` and TypeScript's `locator.allowZeroSize()` let the box reads (bounding boxes, each slot of `GetBoundingBoxes`/`boundingBoxes`, either side of the pairwise matchers and the gap and offset reads, in-viewport) report an element's box even at zero width or height, instead of waiting for it to lay out. Other slots of the same read still wait, and every other method refuses such a locator at once, naming it.
- Go and TypeScript: `AllMatches` slots take options. `b.AllowNoMatches()` / `{allowNone: true}` lets a slot match nothing, contributing no boxes; `b.SkipZeroSize()` / `{skipZeroSize: true}` drops matches with zero width or height. Skipping zero-size matches of an `AllowZeroSize` locator is refused at once.

### Fixes

- Go and TypeScript: `ScrollIntoView`'s scrolls are instant on a page whose CSS sets `scroll-behavior: smooth`. They followed the CSS, so the element was still on its way when the call returned.

### Maintenance

- Go: Biloba requires Ginkgo v2.39.0 or later and Gomega v1.47.0 or later.

## 0.27.0

### Breaking Changes

- Go: configuring a call that returns a bare matcher now fails the spec instead of silently ignoring the knob. `b.WithTimeout(d).HaveValue("x")`, `b.Immediate().BeVisible()`, and the like were accepted and did nothing; every method that returns a matcher (`Have*`, `Be*`, `Each*`, `Exist`, `MatchColor`, `EvaluateTo`, the cookie, storage, network, download, frame, and tab queries, ...) now rejects `WithTimeout`, `WithPolling`, `WithContext`, and `Immediate`, as the under-applied form of a dual method and `HaveScreenshot` already did. Configure the `Eventually` instead: `Eventually(sel).WithTimeout(d).Should(b.HaveValue("x"))`.
- Go: a `<select multiple>`'s value is now a `[]string`, as the docs said, from `GetValue`, the sub-matcher and `.Capture` of `HaveValue`, and the entries of `CurrentValueForEach`; it was the JSON-decoded `[]any`, so `HaveValue(Equal([]string{...}))` could never pass. A spec that wrote `Equal([]any{...})` must change to `[]string`; a checkbox's `bool`, a radio's string or `nil`, and a text value are unchanged. Only a `<select multiple>`'s array is converted: biloba.js marks it, so an array held by anything else (a custom element's `value`) comes back untouched as a `[]any`.
- Go and TypeScript: an XPath that matches several elements now resolves them in document order, so the first match, `AllMatches`, and the `*ForEach` reads agree with the documentation for a union written in another order, such as `//p[@id='b'] | //p[@id='a']`. A reverse axis (`Ancestor`, `PrecedingSibling`) now lists its matches in document order too, so a bare `b.XPath(...).Ancestor("div")` acts on the outermost div rather than the nearest; add `.First()` for the nearest.

### Features

- Go and TypeScript: a refused realistic click says why. A realistic click, tap, double-click, right-click, `SetValue` click or wheel with a centre or `At`/`position` point that is not actionable now reports the reason instead of only "to be clickable": `hit-test at offset (2,2) → viewport (499.6,121.3) landed on div.toolbar-float-anchor, not the target; target rect 497.6,119.3 145×39`. An ancestor at the point is flagged as likely a rounded corner or padding, a point within a pixel of the edge adds that inline boxes hit-test against pixel-snapped bounds, and the other reasons are `the target is disabled`, `the point is outside the viewport`, and `the point is covered in the embedding document by <element>`. Go shows it in the timeout and under `Immediate()`; TypeScript carries it as the attempt's `retryReason`.
- Go: the always-shown `Biloba: using ...` report entry from `SpinUpChrome` now carries how many Chromes the run launched, including one, as its value. A tool reading Ginkgo's JSON report finds the entry whose name starts with `Biloba: using ` and decodes `Value.AsJSON` (`{"instances": 3, "parallelProcesses": 12}`). The entry's name is unchanged.
- Go and TypeScript: locators filter by attribute. Go's `Locator.HavingAttribute(name, value...)` and `NotHavingAttribute(name, value...)`, and TypeScript's `filter({hasAttribute, notHasAttribute})` (a name, or `{name, value}`), keep elements that have the attribute, or whose attribute equals the value exactly, so a role, text, or label locator can be narrowed the way CSS `[attr=value]` narrows a CSS selector. `NotHavingAttribute` with a value keeps elements whose attribute is absent or different. An empty name, or more than one value in Go, is an error in both clients; an explicit empty value is valid.
- Go and TypeScript: locators filter by visibility. Go's `Locator.Visible()` and `NotVisible()`, and TypeScript's `filter({visible: true | false})`, keep the elements that are visible by the test `BeVisible`/`expectVisible` applies (or those that are not), so a locator matching a hidden and a shown copy narrows to the one you mean; `Nth`/`First`/`Last` choose among what remains.
- Go and TypeScript: read a `<select>`'s chosen option by its visible label, the label `ValueLabel`/`optionLabel` pick by. Go has `b.GetValueLabel` (a `string`, or a `[]string` for `<select multiple>`; takes the usual trailing decode pointer), `b.HaveValueLabel` (a capturable matcher), and the `b.CurrentValueLabelForEach` snapshot. TypeScript has `locator.selectedLabel()`, `expectSelectedLabel(expected)`, and `currentSelectedLabels()`. Pointing them at something other than a `<select>` is an error that names the element.
- Go and TypeScript: realistic `SetValue` now sets a radio group with a real click on the option holding the value, so a covered radio is refused like any realistic click and a radio that is already selected is left alone. `<select>` and multi-select stay set in the page, since a native picker can't be driven by a real pointer.
- Go and TypeScript: read the boxes of three or more elements in one atomic snippet, so arithmetic such as "the columns are evenly spaced" is judged at one layout instant. Go has `GetBoundingBoxes(selectors...)` and the matcher `HaveBoundingBoxes(expected)`, whose actual is the selector list; TypeScript has `session.boundingBoxes([...])` and `session.expectBoundingBoxes([...], expected)`. A selector that matches nothing fails naming it. Wrapping a slot in `AllMatches(selector)` (Go) or `allMatches(locator)` (TypeScript) expands it into the boxes of every element it matches.
- Go and TypeScript: compare computed style across two elements in one atomic read with `HaveSameComputedStyleAs(other, properties...)` in Go and `locator.expectSameComputedStyleAs(other, names)` in TypeScript. Values are trimmed before comparing, and the failure lists each differing property with both values. `b.StylePair(here, there)` in Go and `{here, there}` in TypeScript read a different property on each side.
- Go and TypeScript: read computed style on a pseudo-element. Go's `Locator.PseudoElement(name)` and TypeScript's `locator.pseudoElement(name)` point a locator at `::before`, `::after`, `::marker`, `::placeholder`, `::selection`, `::backdrop`, `::highlight(name)`, or whatever else `getComputedStyle` resolves, for the computed-style reads (`GetComputedStyle`, `GetComputedStyleNumeric`, `HaveComputedStyle`, `HaveComputedStyleNumeric`, `MatchColor`, and either side of `HaveSameComputedStyleAs`, and their TypeScript counterparts). Every other method refuses a pseudo-element locator at once, naming it, instead of waiting out the timeout; a name that does not start with `::` is rejected the same way. In Go, a selector that cannot be encoded (this, or a nameless attribute filter) now also fails at once rather than retrying until the timeout.

### Fixes

- Go and TypeScript: a realistic click looks at its target again after the pointer has moved onto it, before it presses. The pointer move runs the page's `pointerenter`/`mousemove` handlers, and a realistic checkbox or radio click decided its state and identity before that, so a handler that checked the box, replaced the target or revealed a cover still got a click on the old picture of the page. A checkbox or radio the page set on the way is now left alone, and a target the page moved, covered, or disabled is retried as `the page changed the target when the pointer moved onto it: ...`. The same look applies to realistic clicks, double and right clicks, text-input focus clicks, and each match of a realistic click-all.
- Go and TypeScript: a realistic click, tap, or `SetValue` click through a same-origin `>>>` iframe that a CSS transform scales now lands on the right control. The point was mapped by the frame's position and border alone, so a frame shown at half size could take the click on a different control and still pass the check; it is now mapped through the border, padding, and rendered scale. A frame that is rotated or skewed is refused with `the frame is rotated or skewed; realistic clicks can't map points through it` rather than guessed at.
- Go and TypeScript: locator composition works across the boundaries `>>>` crosses. An `And`/`Or` operand that pierces `>>>` into a shadow root or a same-origin iframe is combined rather than dropped, and a `Within`/`NotWithin` scope or a `Containing`/`has` element now holds what lies inside its shadow root or iframe, so a semantic locator `Within` a scope reached through `>>>` searches inside it.
- TypeScript: a realistic `dragTo()` measures both endpoints at one scroll position, as the Go client does. It measured them one at a time, so scrolling the target into view could move the source out from under its coordinate, and two rows of one scrolling list collapsed into a click on the target; a drag whose endpoints no scroll position shows together now fails naming both.
- Go and TypeScript: `SetValue` with a `ValueLabel`/`optionLabel` on anything but a `<select>`, or a non-boolean on a checkbox, fails at once in both the fast and realistic modes instead of retrying until the timeout (the fast mode no longer waits for the element to become visible first). TypeScript reports it as `INVALID_ARGUMENT`.
- TypeScript: an argument the daemon refuses as invalid (`INVALID_ARGUMENT`) inside a retrying operation now fails at once instead of retrying until the timeout.
- TypeScript: a `{mode: "consistently"}` assertion that held no longer fails because its last attempt was cut by the deadline and came back as a deadline or cancellation error before the poll noticed its deadline had passed. A retrying assertion that times out reports the last read that finished, not a final `context deadline exceeded` attempt.
- TypeScript: methods that take a second locator (the geometry, relation, gap, document-order, and offset assertions and reads, `dragTo`, `scrollIntoView({within})`, and `and`/`or`/`within`/`notWithin`/`filter({has, notHas})`, and the `has` of `waitForTab`/`waitForFrame`/`findTab`) refuse one from another session instead of evaluating it in this one.
- Go and TypeScript: a realistic click or tap with an offset (`b.At(x, y)`, `position`) now checks the point it lands on rather than the element's centre. It used to ignore a disabled element (including one in a `<fieldset disabled>`) and anything covering the offset point, in the page or in a parent frame; both are now refused like a centre click.
- Go and TypeScript: a realistic `SetValue` on a checkbox decides whether to click after the checkbox has stopped moving, as it does for a radio. A checkbox the page put in the desired state meanwhile is left alone instead of being toggled back, and one the page replaced is not clicked at the obsolete one's position.
- Go and TypeScript: realistic `SetValue` types the same text in both clients. A number types its digits (`12345678901`), a boolean types `true` or `false`, and `nil`/`null` types nothing; a `ValueLabel`/`optionLabel` on anything but a `<select>` is refused, where the TypeScript client typed `map[__biloba_value_label:Sonnet]` into a text input.
- Go and TypeScript: a radio's group is now found the way the browser finds it - the radios with the same `name` and form owner in the same document, shadow root, or `>>>` frame - for `GetValue`, `SetValue`, and realistic `SetValue`. Same-named groups in two forms no longer collide, an unnamed radio is a group of its own, a radio with no `value` attribute has the value `"on"`, and values with quotes or backslashes work. A realistic `SetValue` also decides whether to click after the radio has stopped moving, so a radio that became selected meanwhile is left alone.
- Go and TypeScript: a control disabled by an enclosing `<fieldset disabled>` is now treated as disabled. `Click`, `SetValue`, `BeEnabled`, and the realistic actions refuse it, as they already refused a control with its own `disabled` attribute (the fieldset's first `<legend>` stays exempt, as in the browser).
- Go and TypeScript: `ValueLabel`/`optionLabel` and the label reads (`GetValueLabel`, `selectedLabel()`, ...) use the option's `label` attribute when it has one, which is what the browser displays, and its text otherwise. An option such as `<option label="Sonnet">internal</option>` is now selected by `"Sonnet"`, not by `"internal"`.
- Go: `GetBoundingBoxes`' failure now names the selector, or the match of an `AllMatches` slot, that had no layout box on the last attempt, as `HaveBoundingBoxes` already did; it showed only a generic message.
- Go: the `GetValue` doc said an unselected radio group reads as `""`; it reads as `nil`.
- Go and TypeScript: `SetValue`/`selectOption` on a `<select>` finds the option by its value and selects it by index, so a value with a quote in it works and an `<option>` with no `value` attribute can be set to the text `GetValue` reads for it. It used to build a CSS attribute selector from the value, which threw on a `"` and refused the value of an option with no attribute.
- TypeScript: a realistic `clickAll()` skips the matches that are disabled, off-screen, or covered (in the page, or by the page that embeds their frame), as the Go client already did, instead of clicking whatever is at their point.
- TypeScript: `scrollIntoView({within: ""})` is refused instead of ignoring the empty container.
- Go: a realistic `SetValue` on a checkbox accepts a named bool type (`type Checked bool`), as the fast path does.
- Go and TypeScript: realistic `SetValue` on a text input types a non-string value's text (`42` types "42") in both clients, where the Go client panicked and the TypeScript client typed `<nil>` for a null value. Both clients now share one implementation of realistic `SetValue`.
- TypeScript: `expectBoundingBoxes`, `expectBoundingBox`, and the other geometry assertions no longer pass against an element that has no layout box yet. `expectBoundingBoxes(["#hidden"], anything())` used to pass at once, as did the negation of any matcher; both now retry until the element is laid out. A read that fails having observed nothing is no longer handed to the expectation.
- Go: an empty string selector is refused with an `invalid selector` error naming the problem, instead of panicking.
- TypeScript: an invalid attribute filter on a selector in a secondary position (a box slot, the other side of a gap, relation, or style comparison, a drag target, a scroll container, a screenshot mask, an upload input) is refused like one on the primary selector.
- Docs: `BeVisible`/`expectVisible` are described by their full test, `offsetWidth > 0 || offsetHeight > 0 || offsetParent != null` (a zero-size element still in the layout is visible); the radio and multi-select examples are corrected.
- Go and TypeScript: a realistic action through `>>>` into a same-origin iframe now refuses the click when the embedding page covers the iframe where the click would land. It used to check only the frame's own document, so a parent-page overlay received the real click while Biloba reported success.
- Go and TypeScript: selecting a `<select>` option by label (`ValueLabel`/`optionLabel`) now selects the option the label names. It used to select the first option sharing that option's value, so duplicate values, including duplicate empty values, picked the wrong one.
- Go and TypeScript: a realistic `SetValue` on a radio checks that the subject is still a radio after it stops moving, and retries rather than clicking if the page changed it into something else.
- Go and TypeScript: a selector that can never work - a malformed CSS selector or XPath, an empty one, an attribute filter with no name, or a pseudo-element outside a computed-style read - now fails at once wherever it appears, rather than retrying until the timeout. That covers a secondary selector (a drag target, a scroll container, the other side of a comparison, a box slot, a screenshot mask), one nested in a locator behind a scope that matches nothing, an upload input, and a frame query's `WithDOMElement`/`has`, and it no longer depends on whether the selectors before it matched. A negated `HaveFrame().WithDOMElement(...)` or `HaveSpawnedTab().WithDOMElement(...)` with such a selector now fails instead of passing, `Frames.Find`/`Filter` and `Tabs.Find`/`Filter` fail the spec rather than matching nothing, TypeScript's `waitForTab`/`findTab` refuse it even with no tab to ask, and an invalid screenshot mask is reported even while the subject has not appeared.
- Go and TypeScript: a `>>>` selector keeps piercing when it is refined. `b.ByCSS("#frame >>> .card").Visible()`, `session.locator("#frame >>> .card").filter({visible: true})`, an attribute filter, and `PseudoElement` used to find nothing (or fail) because the refinement checked the selector with `Element.matches`; they now resolve the `>>>` selector first and narrow what it found.

## 0.26.0

### Features

- A large parallel run now gets several Chromes: one per four parallel processes (Ginkgo processes or Vitest workers), at most one per eight CPU cores, so runs of four or fewer processes, machines with eight or fewer cores, and headful runs keep one. Processes are dealt to Chromes round-robin with no change to either client's bootstrap. Go's `ChromeInstances(n)` and TypeScript's `chromeInstances` on `startSharedBrowser` set the count, and the `BILOBA_CHROME_INSTANCES` environment variable overrides both. `startSharedBrowser` also takes `maxWorkers`, to plan for the run's real worker count.

## 0.25.0

### Breaking Changes

- TypeScript: `Permission` no longer includes `top-level-storage-access`, and `setPermissions` rejects it, because Chrome 159 no longer accepts it.

### Features

- Go and TypeScript: Biloba names the Chrome it launched, with the executable Chrome reports running. `SpinUpChrome` (as a report entry Ginkgo always shows) and TypeScript's `startSharedBrowser` (to stderr, or to its new `output` function) give its version and path once per run, and failure output includes a `Chrome:` line. Biloba takes the newest cached shell, so a forgotten download can be the one that runs.
- Go and TypeScript: `ChromeGPU(true)` in Go and `chromeGPU: true` in TypeScript (`--chrome-gpu` on `bilobad`) opt in to hardware WebGL in headless Chrome with `--enable-gpu`, keeping SwiftShader as the fallback. `ChromeSwiftShader(enabled)` in Go and `chromeSwiftShader` in TypeScript (`--chrome-swiftshader` on `bilobad`) set `--enable-unsafe-swiftshader` on or off.

### Fixes

- Go and TypeScript: WebGL works again on `chrome-headless-shell` 159 and later, and in headless Chrome without a GPU. Chrome 159 stopped falling back to SwiftShader for WebGL on its own, so `getContext('webgl')` returned `null`; Biloba now passes `--enable-unsafe-swiftshader` in both headless modes (not headful). To opt out, pass `biloba.ChromeSwiftShader(false)` in Go or `chromeSwiftShader: false` in TypeScript.
- Go and TypeScript: a typed key whose `keydown` the page cancels no longer fires `keypress` and `input` anyway, so Enter into a handler that cancels it, such as xterm.js, arrives once rather than twice.
- Go: `HaveGapBetween`, `HaveBoundingBox`, `HaveOffsetTopWithin`/`HaveOffsetLeftWithin` and `HaveJSONAttribute` no longer fail to render their failure message when the last attempt read nothing (an element present but not laid out, or an attribute not set). They now say what the last attempt saw. Before, the message handed nothing to the sub-matcher, which crashed composites such as `SatisfyAll` and gave a misleading message otherwise.

### Maintenance

- Go: Biloba requires chromedp v0.24.8 or later, cdproto v0.161.7 or later, Ginkgo v2.37.0 or later and Gomega v1.45.0 or later, and its `go` directive is `go 1.26.7`, a patch release of the oldest supported Go.

## 0.24.1

### Fixes

- Go: screenshot update mode now runs the same attempts as the assertion, in the same order, and only rewrites a baseline those attempts keep failing on. With several color schemes, 0.24.0 captured light right after dark on every round, while the assertion retries a failing light back to back. Light baselines the assertion accepted could still be rewritten on an unchanged tree.

## 0.24.0

### Breaking Changes

- Go: Biloba requires chromedp v0.24.3 or later.

### Features

- Go and TypeScript: the `BILOBA_CHROME` environment variable points Biloba at a full Chrome or Chromium binary, the way `BILOBA_CHROME_HEADLESS_SHELL` does for `chrome-headless-shell`. `HighFidelityHeadless()` now finds its Chrome through the same search as the TypeScript client's `headless` and `headful` modes, so both launch the same binary. A `chromedp.ExecPath` passed to `ChromeFlags` still wins, and when the search finds nothing Biloba prints a hint naming `BILOBA_CHROME` and leaves it to chromedp. The TypeScript client now also falls back to Microsoft Edge on Windows when no Chrome is installed, as the Go client already did. On Linux, `HighFidelityHeadless()` no longer picks a `headless_shell` or `headless-shell` binary when a full Chrome or Chromium is present (chromedp's search used to try those first); with no full Chrome found, chromedp's search still runs.

### Fixes

- Go and TypeScript: screenshot update mode leaves a baseline untouched when any capture matches it within the configured tolerance, so an update run on an unchanged tree no longer rewrites baselines. With several color schemes it now captures them in the same order a comparison does, so it no longer writes a rendering that only back-to-back captures of one scheme produce, which the comparison could then fail to match.
- Go: `ConnectToChrome` can now attach to a hosted browser through a `wss://` address that carries its own path and token, such as `BilobaConfigWithChromeConnection(ChromeConnection{WebSocketURL: "wss://browser.example.com/session/ID?token=..."})`. Biloba follows chromedp v0.24.2's rule: only a bare address of Chrome's debugging port (no query, and a path of nothing, `/`, `/json` or `/json/version`) is looked up at `/json/version` - over `https` for `wss`, and an answer other than 200 OK means the address is used as given. Any other address is used as given - including paths that used to be looked up, such as `/json/list` or `/devtools/page/ID`. A host name is replaced by its IP only for a `ws` `/devtools/browser/` address and for the lookup of a bare address; every other address keeps its name, and `wss` always does, so TLS still sees it. An error, and every error it wraps, no longer shows the address's user, query or fragment, which can hold a token (chromedp v0.24.3 stops its own dial errors from showing them), and an address that is not a valid URL is reported without being quoted, with any quoted part of the reason dropped (a password with a `/` in it would otherwise show there).

## 0.23.0

### Breaking Changes

- Go: Biloba requires chromedp v0.23.0 or later.
- `engine.TrackFrameWorlds` is gone: a context from `engine.NewTabContext` already tracks its frames' JavaScript contexts.

### Fixes

- Go: Biloba now uses chromedp v0.23.0, which ends a command still waiting on a tab that closes and reports the close only after the tab has handled every message Chrome sent before it, so Biloba no longer does either itself. Code that drops to chromedp gets an error wrapping `chromedp.ErrTargetDetached` in that case, and can wait for the close with `chromedp.Detached`.

## 0.22.0

### Breaking Changes

- Go: Biloba requires chromedp v0.22.0 or later (see Features).
- `engine.ListenTarget` and `engine.ListenBrowser` no longer take method names to filter on: the listener gets every event and type-switches on the ones it wants.

### Features

- Go: Biloba now uses chromedp v0.22.0, so code that drops to chromedp needs v0.22.0 or later. v0.22.0 brings back an ordered listener, `chromedp.Listen(b.Context, fn)`, the replacement for `ListenTarget` when you need events in order across types. Biloba's behavior does not change; it now uses that listener in place of its own.

### Fixes

- Go: page console output, page errors, and the unhandled-dialog notice that contain `%` are written to the GinkgoWriter as they are. A `%d` in a console message used to come out as `%!d(MISSING)`.
- Go: once Chrome announces that a tab's renderer crashed, every command on that tab except a navigation fails at once with `page_crashed`, and a command already waiting on the dead renderer is interrupted. They used to wait out the 30s backstop. `Prepare` navigates a crashed root tab before resetting it, instead of sending its reset commands to the dead renderer.
- Go: navigating a crashed tab now retries once when Chrome refuses the navigation because the new renderer doesn't exist yet, as the TypeScript client already did.
- A command on a tab or frame whose target goes away before Chrome answers it (an evaluation that closes its own popup, for one) now fails at once with Chrome's `Inspected target navigated or closed` error. Chrome sometimes sends no answer then, and the command used to wait for its deadline, or for ever without one.
- Go: once a tab closes (the page closed itself, its opener closed it, or `Close()` did), every command on it fails at once with `tab_closed`, a navigation included, and a command already waiting on it is interrupted. They used to wait out the 30s backstop. Its cleanups (window size, emulation, init scripts, page clock, screencast) skip the closed tab, and `Close()` on it still succeeds. A popup that closes while Biloba is attaching to it is left out of `AllTabs()`, which could otherwise hang on it.
- Go: downloads keep working after a spec in which a popup closed by itself or was closed by its opener. Chrome resets a browser context's download behaviour when one of its tabs closes, and `Prepare` now sets it again then too, not only after closing tabs itself.
- TypeScript: an action still waiting on a tab or frame when Chrome closes it now fails at once with `TARGET_NOT_FOUND`, and an action that fails is run again only when the page was missing biloba.js, as in Go. A click on a popup's close button could wait for ever, because the action ran again on the closed popup. A popup that closes while Biloba is attaching to it is now left out of the tab list, where it could stall every session on the daemon.

## 0.21.0

### Breaking Changes

- Go: Biloba now uses chromedp v0.21.1 and cdproto v0.159.0, whose API changed in chromedp v0.17. Code that [drops to chromedp](https://onsi.github.io/biloba/#codechromedpcode-breaking-the-fourth-wall) through `b.Context` needs updating: `chromedp.Run` with several actions is `chromedp.Do`, a cdproto command is called with `chromedp.Call(b.Context, page.Navigate, page.NavigateParams{...})`, `ActionFunc` is `chromedp.Func`, and `ListenTarget` is `chromedp.Events`. The docs list the old and new forms. Chrome's launch flags no longer include the ignored `site-per-process` entry in `--disable-features`.
- A key sent with Ctrl, Alt, or Meta held no longer types its character or fires `keypress`, matching Chrome and chromedp: `keydown` and `keyup` still fire with the modifier set. Shift still types. This applies to Go's `b.Type` and `b.SendKeysToWindowImmediately` and TypeScript's `type()` and `sendKeys()`. Alt behaves this way on every platform, so to type a character Option makes on macOS, send the character itself.

### Fixes

- When Chrome hangs at launch without printing its DevTools line, `SpinUpChrome` (Go) and a self-launching daemon (TypeScript) now kill every process left using that launch's profile directory and try once more with a fresh one, within the same 60s budget. A hung launch used to fail after 60s and leave a Chrome process running.
- `BeNetworkIdle` (Go) and `expectNetworkIdle()` (TypeScript) no longer wait forever on requests a page left in flight when it navigated away. Chrome cancels them without reporting a finish or a failure. A `keepalive` fetch or `sendBeacon` that outlives its page now stops counting when the page navigates.
- The first query after a navigation no longer re-sends all of biloba.js, which cost about 1.4ms per navigation. Go's `Prepare` dropped the record that Chrome already runs it on every new document, and the TypeScript client never registered it.

## 0.20.0

### Fixes

- Go: failure artifacts (screenshots, DOM outlines, and the rest) are now captured as soon as the spec fails, before its `AfterEach` and cleanup nodes run, using Ginkgo's new `DeferOnFailure`. They used to be captured after the spec's teardown, which could already have navigated away from or cleared the page. `BILOBA_INTERACTIVE`'s pause moves to the same point. Biloba now requires Ginkgo v2.34.0 or later, and `GinkgoTInterface` gains a `DeferOnFailure` method.
- Go: a progress report's screenshots now reach the report when screenshots are written to a directory, which is the default under CI and AI agents. Writing the file used to hang until Ginkgo's 5-second deadline, stalling the spec's reporting and dropping the report's screenshots.
- A request that `ModifyRequest(...).WithURL` (Go) or `modifyRequest()` with a `url` (TypeScript) sends to another URL now reaches response handlers and holds that match either the URL the page requested or the one it was sent to. In Go it reached neither, so a `HoldResponse` never held it; in TypeScript only the destination URL matched.

## 0.19.1

### Fixes

- Go: a progress report's screenshot no longer disturbs a running spec. It used to lay the page out at full size and back, firing resize events and resetting scroll positions under the spec's assertions; it now shows each tab's viewport as it stands. `BilobaConfigProgressReportScreenshotSize` still resizes the page, since that is the only way to render at that size, and the report now says so.

## 0.19.0

### Features

- Go: `b.RunAsync`/`RunErrAsync` return the value of a script that is a single expression, so `b.RunAsync("(await fetch(url)).status")` works without a `return`. A script with statements or a `return` runs as a function body, as before.
- New `biloba-go:look-at-pages` skill for looking at your own UI while you build it: a scratch spec that screenshots light/dark × phone/desktop, the text views, the states worth capturing, and turning what you saw into assertions.

## 0.18.3

### Fixes

- A tab's first network handler or hold now returns only once Chrome is intercepting the page's requests. Before, a request the page started from keyboard or pointer input straight afterwards could escape interception on a busy page (both clients).

## 0.18.2

### Fixes

- Screencast frame timestamps are documented as Chrome 156 reports them: when Chrome expects to display the frame, about one frame after the page drew it, so the last frame can be stamped a little after `Stop()`/`stop()` returns. Earlier versions of Chrome stamp the frame when they send it (both clients).

## 0.18.1

### Fixes

- Go: `HoldResponse` and `ModifyResponse` no longer leave the page's request hanging when the response they deliver has an empty body (a `202` with no body, say, or `WithBody("")`), matching the TypeScript client. If Chrome refuses the response a handler resolved to, Biloba now fails the request and notes it in the failure report instead of silently leaving it unresolved (#45).

## 0.18.0

This release brings the Go and TypeScript clients to parity and adds, in both:

- **Emulation**: media, user agent, device metrics, geolocation, permissions, locale, time zone, network conditions, and the HTTP cache, each per tab and undone when a test ends.
- **Captures**: what is on screen or a region of it, without resizing the viewport, with an optional freeze; element captures round outward to whole pixels.
- **Input and recording**: a real pointer (mouse or pen) for custom gestures, and a screencast recorder that keeps Chrome's frame timestamps.
- **Time**: a page clock that fakes the page's `Date`, timers, and animation frames.
- **Diagnostics**: request outcomes, the page's console including Chrome's own messages, and uncaught exceptions, each attributed to the test it belongs to.

### Behaviour changes

- **Baseline-affecting:** element captures round the element's box outward to whole CSS pixels, as Playwright does. An element baseline whose element has a fractional size or position comes out a pixel larger and needs regenerating once with `BILOBA_UPDATE_SCREENSHOTS=1` (both clients).
- Uncaught exceptions and unhandled rejections are reported. Go prints them to the `GinkgoWriter` and replays them with the console errors when a spec fails; the Vitest hooks replay them. Go also prints Chrome's own warnings and errors (failed loads, interventions) but does not replay them.
- TypeScript `captureScreenshot()` no longer freezes the page by default, matching Go. The `animated` option is removed; pass `frozen: true` for the old capture. `expectScreenshot()` still freezes.
- Realistic interactions scroll a target only when it is not already fully on screen and topmost at its center (both clients).
- What the previous test's page does while `Prepare()`/`prepare()` navigates it away - a fetch rejecting, console output, requests - is dropped instead of landing in the next test (both clients).
- Go: `AllRequests()` returns copies. `InColorSchemes` restores the tab's emulated media after its captures instead of clearing it. `SetWindowSize`'s cleanup restores the original screen orientation instead of forcing portrait.
- Go: printed source locations (page errors, stack traces) are one-based; the `Line` and `Column` fields stay zero-based.

### Features

- **Emulation.** Go gains `SetMedia`, `SetUserAgent`, `SetGeolocation`, `SetPermissions`, `SetLocale`, `SetTimezone`, `SetNetworkState`/`SetOffline`, `SetCacheEnabled`, and device options on `SetWindowSize` (`DeviceScaleFactor`, `Mobile`, `TouchScreen`, `Landscape`). TypeScript gains `setUserAgent()` and the `touch` and `landscape` device metrics.
- **Init scripts.** Go `b.AddInitScript(js)` runs before the page's own scripts in every document the tab loads afterwards.
- **Capture options.** `Viewport`/`viewport` captures exactly what is on screen, `Clip`/`clip` a region of it, `Frozen`/`frozen` applies the visual-assertion freeze to one capture, and `HideCaret`/`hideCaret` hides only the caret.
- **Pointer.** Go `b.Pointer()` and TypeScript `session.pointer()` drive a real mouse or pen one event at a time (move, move to an element, down, up), with no scrolling or stability wait.
- **Screencast.** Go `b.StartScreencast` and TypeScript `session.startScreencast()` record a tab's frames with Chrome's frame-swap timestamps and return them sorted.
- **Page clock.** Go `b.InstallClock(t0)` and TypeScript `session.installClock(t0)` fake the page's `Date`, `performance.now`, timers, and animation frames for one tab, with pause, resume, run-for, fast-forward, fixed time, and system time. Biloba itself stays on real time, and a poll that times out while the clock is paused says so.
- **Request outcomes.** Requests carry a status and a failure (`Status`/`Failure` in Go, `status`/`failure` in TypeScript), and request queries filter on them.
- **Console and page errors.** Go `AllConsoleMessages()` and `AllPageErrors()`; TypeScript `pageErrors()`, `onPageError()`, and `expectPageError()`. Console messages include Chrome's own, marked with a source.

### Fixes

- Emulated network conditions apply to the tab's requests; they used to change only `navigator.onLine` and `navigator.connection` (both clients).
- The visual-assertion freeze leaves CSS animations on a scroll or view timeline running (both clients).
- `BeNetworkIdle` and `expectNetworkIdle()` failures name each request still in flight. Go's count used to be taken when the matcher was built.
- TypeScript: `setPermissions()` takes the names Chrome accepts (`"camera"`, `"microphone"`, `"clipboard-read"`, ...); most of the old names were rejected.
- TypeScript: `responses({status})` filters on the status; the filter was ignored.
- TypeScript: `prepare()` clears only the emulation a test set, saving about eight round trips per test.

## 0.17.0

### Features

- Go: drive cross-origin iframes with frame handles. `b.Frame(query)` polls for a frame matching a `FrameQuery` (`WithURL`/`WithTitle`/`WithDOMElement`) and returns a `*Biloba` scoped to its document, so the whole DOM, matcher, JavaScript, realistic-input, upload and screenshot API works inside it; `b.HaveFrame()` and `b.AllFrames()` mirror the tab queries. Tab-level methods fail on a frame handle, and a handle whose document is gone fails with `frame_detached`. Out-of-process frames are supported too.
- TypeScript `Session.frames()` and `waitForFrame()` now cover same-site cross-origin iframes as well as nested OOPIF targets. Frame locators, trusted pointer input, uploads, actions, assertions, and JavaScript evaluation run in the correct CDP-scoped document without relaxing the browser's same-origin policy. Frame evaluation uses the document's normal JavaScript environment, so it can read and update globals created by the frame's own scripts. Additive `frameId` metadata distinguishes multiple frames sharing one renderer target. Independently acquired and nested handles have independent lifetimes. Removed, replaced, navigated, and parent-navigated frame documents fail predictably as stale handles, while owner close/prepare continues to invalidate every descendant.

### Fixes

- Two processes auto-installing chrome-headless-shell at once no longer launch a half-extracted copy: the cache search skips installs still being extracted (both clients).
- A command given an already-cancelled context (a Go `WithContext`, or an engine request) fails before it reaches Chrome, instead of sometimes running.
- Old frame handles no longer discover replacement documents or record their requests. Live frame matchers stop when their document is gone, while saved request history remains available.
- Frame accessibility reads reject navigation during the read instead of returning the replacement document's tree (both clients).
- TypeScript `routeResponse()` callbacks get their full `timeoutMs` after the response body arrives; the body read has its own timeout of five seconds, or `timeoutMs` if longer. A body transfer interrupted by a timeout fails the request instead of leaving it stuck.
- Frame discovery includes sandboxed documents and can find a responsive frame while an unrelated renderer is stuck. Frame element screenshots, masks, animation cleanup, and accessibility outlines now stay scoped to the selected frame.
- TypeScript frame handles reject tab and browser-context controls (`navigate`, `prepare`, `addInitScript`, emulation, cookie writes, network interception and state, `handleDialogs`) with `INVALID_ARGUMENT` instead of acting on the parent page.
- A realistic action in a same-process frame fails when the embedding page covers the target, instead of clicking the covering element and reporting success.
- A frame handle's page screenshot captures the frame's viewport instead of the whole tab, and screenshots of out-of-process frames fail with a clear error naming the workaround.
- Same-process frame handles record their own console messages and requests.
- `SetUpload` resolves relative paths before handing them to Chrome. A relative path attached the file but left the tab's next navigation hanging until it timed out (both clients).
- An `<iframe>` with no `src`, or with a `srcdoc`, is no longer listed as a cross-origin frame: it shares the page's origin and `>>>` reaches it.
- Go: `ModifyResponse` and `HoldResponse` no longer replace or hold a redirect, whose body Chrome won't hand over; the page follows it, as in the TypeScript client. Any other unreadable body fails the request instead of reaching the handler with an empty body. A new failure report entry, "Network handler could not read a response body", names the handler and URL (#41).

## 0.16.2

### Fixes

- The Release workflow publishes `biloba` after waiting for the platform packages, rather than trying to republish one of them. The v0.16.1 run failed this way before `biloba@0.16.1` reached npm, so `biloba` goes from 0.16.0 to 0.16.2.

## 0.16.1

### Features

- New "Nurturing Maintainable Suites" section at the end of the docs: flake hunts (run the whole suite many times with one JSON report per run, read each spec's failure rate and evidence from the reports, know how many clean runs it takes to call a flake dead) and tracking suite performance from the same reports. "Performance and Stability" links to it, and the Vitest docs link back to it.
- New `flake-hunt` skill in both plugins (`biloba-go:flake-hunt`, `biloba-vitest:flake-hunt`) with scripts for the hunt loop, the failure report, a timing summary, and a committed performance record. The Vitest version also covers the failed runs Vitest's JSON reporter records as clean. The `overview` and `flaky-specs`/`flaky-tests` skills point to it.
- The deprecated `biloba@biloba` plugin has been removed. Install `biloba-go@biloba` or `biloba-vitest@biloba` instead; if you still have `biloba@biloba` installed, uninstall it first.

### Fixes

- The Release workflow now waits until npm serves each platform package before publishing `biloba`, so an install right after a release no longer skips the daemon.

## 0.16.0

### Features

- `biloba` is now on npm: `npm install -D vitest biloba` installs the TypeScript client and, via a per-platform optional dependency, the `bilobad` daemon for macOS and Linux (x64 and arm64) — no Go toolchain required.
- `npx biloba install-chrome` (and `bilobad install-chrome` directly) downloads and caches the `chrome-headless-shell` build the daemon needs. `bilobad version` reports the daemon's own version.
- The TypeScript client supports Vitest 3, 4, and 5.
- The "Chrome not found" error now names `npx biloba install-chrome` as the fix.
- On Linux, in a headless mode, Biloba now launches Chrome with `--no-sandbox` automatically when it's running as root or the kernel reports AppArmor is restricting unprivileged user namespaces — the state Ubuntu 23.10+ (including GitHub's `ubuntu-latest`) ships by default, where a cached `chrome-headless-shell` otherwise fails to start with "No usable sandbox". Headful Chrome and every other OS are untouched. Override with `biloba.ChromeSandbox(enabled)` in Go, `--chrome-sandbox=true|false` on `bilobad`, or `chromeSandbox` in TypeScript.

### Fixes

- When several cached `chrome-headless-shell` builds are present, Biloba now uses the newest one instead of the first cache it finds, comparing versions numerically rather than lexically.

## 0.15.4

### Fixes

- The docs and the `biloba:setup` skill now cover a suite-level cost that has nothing to do with Biloba's own overhead: one `httptest.NewServer` per spec puts every spec on a new ephemeral port, so every asset URL changes and the renderer starts cold on each navigation. Measured on one real suite (a 1.67 MB bundle), a stable origin was worth ~31ms per `b.Navigate` and ~20s off a 1,558-spec `--procs=6` run. It is not the HTTP cache - disabling that on a stable origin costs nothing. Keep one server per parallel process, or bind a fresh per-spec server to the same port; per-spec state can stay fresh either way, since only the origin has to be shared. If you pin a port, give each fixture its own `&http.Transport{}`: `http.DefaultTransport`'s pool is process-global and keyed on `host:port`, so a spec's first request can be handed a keep-alive socket to the previous spec's closed server.
- The docs no longer claim the poll-trajectory artifact costs "a few nanoseconds per poll" - it takes a lock and renders the observed value per sample, so that was asserted rather than measured. Replaced with a real number: on a 1,558-spec suite with 2,470 call sites across the instrumented matchers, turning recording off saved under a second across the whole run, inside that suite's own run-to-run spread. Leave it on.
- `biloba.js` is now installed by Chrome at the start of every document, rather than by Biloba after it notices the previous copy is gone. Each tab registers the script once (`Page.addScriptToEvaluateOnNewDocument`), so `window._biloba` is in place before any of the page's own scripts run - in the main frame and in every same-origin child frame. This closes a real window: a page that navigated itself between Biloba's "is it installed?" check and the command that followed left that command looking at a document which never had the bridge, recoverable only by matching on a "_biloba is not defined" error string and reinstalling. That repair path is still there as a safety net, and a tab whose registration does not take falls back to the old reinstall-after-each-navigation behaviour, so nothing depends on the new mechanism silently working. A navigation also no longer re-sends the script, which saves about 2ms per navigation.
- A note for apps that sandbox untrusted content: the every-document install covers child frames, but whether it reaches a frame with an OPAQUE origin (`sandbox="allow-scripts"` without `allow-same-origin`) depends on the Chrome build - `chrome-headless-shell` injects into one, full headless Chrome does not. Either way the frame keeps running its own scripts and keeps talking to its parent, and Biloba never uses a copy there (`>>>` cannot pierce an opaque origin by design), so nothing depends on which way it lands.

## 0.15.3

- Biloba no longer hangs when Chrome stops responding. Every command it sends the browser now runs under a backstop deadline (30s; 2 minutes for `RunAsync`, whose duration is set by the promise your page awaits), so a wedged Chrome fails the spec instead of blocking a worker until the whole suite times out. `WithTimeout` could not cover this: it bounds Gomega's `Eventually` loop, but a command that never returns blocks inside the poll's callback where Gomega cannot interrupt it. The backstop is not a new knob - you do not configure it, and `WithTimeout` does not shorten it - and it applies in every bucket, including the snapshots and one-shot mutations that reject every knob.
- Failures from an unresponsive browser now say why: `deadline_exceeded` (Chrome accepted the command and never answered), `page_crashed` (Chrome reported the renderer crash - recoverable, navigating gives it a fresh renderer), and `browser_gone` (the browser process is no longer there).  Which of the first two you get is Chrome's call: it announces a crash promptly on macOS and several seconds later on Linux, so a command in between reports `deadline_exceeded`.  Both are bounded and both name a cause.  Note that a crashed tab is not dependably recoverable - it comes back on a navigation on macOS, and in our testing stays dead on Linux - so continue on a fresh `b.NewTab()` rather than the crashed one.
- Note for anyone [dropping to chromedp](https://onsi.github.io/biloba/#codechromedpcode-breaking-the-fourth-wall): `b.Context` still carries no deadline. Wrap your own `chromedp.Run` in a `context.WithTimeout` derived from `b.Context`.
- `Prepare()` no longer attributes the previous spec's `beforeunload` dialog to the next spec.  Its closing `about:blank` navigation unloads the page the last spec left behind; the dialog that raises is now accepted silently instead of appearing in the new spec's `Dialogs()` and printing an "unhandled dialog" warning against it.
- `DragTo(source, target)`'s "target not found" failure now names the missing target selector instead of the source selector (which was found).
- `HaveGapBetween`, `HaveOffsetTopWithin`, and `HaveOffsetLeftWithin` now have a real zero-arg (existence-only) form: calling them with no expected value used to compile but always fail (it asserted the `BoxDelta`/offset was `nil`). Now the zero-arg form passes once the geometry resolves - both elements laid out, or the element laid out within its container - without asserting on the value, and you can still `.Capture` it. This matches the zero-arg presence semantics `HaveProperty`/`HaveAttribute` already had.
- The `Poll trajectory` failure artifact now covers the DOM value matchers (`HaveInnerText`/`HaveTextContent`/`HaveProperty`, `HaveValue`, `HaveClass`, `HaveText`, `HaveAttribute`, `HaveCount`, `HaveDistinctCount`, `HaveComputedStyle`, `HaveJSONAttribute`, the `Each*` forms) and `EvaluateTo` - the assertions specs actually write most, which previously got no trajectory at all.
- A trajectory is now attached only to the assertion that actually failed. It used to render whichever series was most recent, so a read that had already *passed* - or a `b.Run` setup line - could be attached to an unrelated later failure, under the "value never changed: the page is not re-evaluating this probe" diagnosis. A failure with no polled value read behind it now gets no entry rather than someone else's. `b.Run`/`b.RunAsync` no longer record (they are one-shot mutations, not polls); poll an expression with `b.EvaluateTo` or `b.GetJSValue` to get a trajectory for it.
- A single-sample series no longer claims the "value never changed" diagnosis - one sample cannot tell that apart from "only read once".
- `b.Realistic().DragTo(source, target)` can now drag between two rows of the same scroll container. It used to scroll and measure each endpoint in turn, so scrolling the target into view moved the source out from under the coordinate already recorded for it - and for two rows of one `overflow: auto` list both coordinates landed on the pane's center, where the press and release arrive together and the page receives a click on the target rather than a drag. Both endpoints are now measured at a single scroll position: Biloba tries where things already are (the common case, and it disturbs nothing), then the pair framed around their midpoint, then each endpoint scrolled in with the other scrolled second, which is what endpoints in two separate panes need.
- When no scroll position can show both drag endpoints - rows further apart than their pane is tall - realistic `DragTo` now fails and names both endpoints, along with why each one is unreachable (off-screen, obscured, or scrolled out of view inside the pane it names). It used to dispatch the drag anyway. The failure is retryable, so a list still settling still gets there; the diagnosis appears in the timeout message.
- The docs and the `biloba:realistic-mode` skill now name a fast-vs-realistic asymmetry worth knowing when you switch tracks: a `position: fixed` footer is invisible to the fast click track (`element.click()` does no hit-testing) and perfectly solid to real pointer input, so a spec that passed for months can fail the moment it goes realistic. Both tracks are correct; the realistic one is reporting that a user couldn't reach the element either.
- The visual-regression partial-clip warning now has a documented triage step (docs and the `biloba:visual-assertions` skill): compare the subject's height against the clipping pane's visible band to tell "the subject is taller than its pane", which is a fact about the design and will warn forever, from "the pane is scrolled somewhere else", which `b.ScrollIntoView(subject, b.WithinScroller(pane))` fixes.
- The docs and the `biloba:realistic-mode` skill now say that `DragTo` is the whole gesture - press, moves and release inside one call - so a spec asserting on the *mid-drag* state (a tree row that auto-expands on a hover dwell, a drop-target highlight, a spring-loaded folder) drops to the three CDP legs on `b.Context`, with a worked example. `b.GetBoundingBox` already reports in the coordinate space CDP mouse events use, so `CenterX`/`CenterY` are the coordinates to send.

## 0.15.2

### Features

- TypeScript polling options now accept `{immediate: true}` as the action-friendly shorthand for `{mode: "immediate"}`, matching Go's `b.Immediate()` spelling while using the existing one-attempt protocol mode.

### Fixes

- A handler registered through a *view* of a tab now actually registers on that tab.  Every lightweight view - `b.Realistic()`, `b.WithTimeout(d)`, `b.Immediate()`, and the rest - is a shallow copy of the Biloba struct, and the handler lists were plain slice fields on it, so an append through a view updated the copy's slice header and nothing else.  `b.WithTimeout(15*time.Second).HoldResponse(url)` intercepted nothing and `Await` burned exactly the deadline you tuned; `b.Realistic().StubRequest(...)`, `.AbortRequest`, `.ModifyRequest`, `.ModifyResponse` and `.HandleAlertDialogs(...)` were all silently registered nowhere.  Reads were affected too - a list read through a view was frozen at the instant the view was made, so `rb.Dialogs()` and `rb.AllRequests()` went stale, and a view held across a navigation could report `window._biloba` still installed after the page had taken it away.  The state a tab owns now lives behind a pointer, the way `lock` already did, so a view and its tab reach the same state - which is what every view's documentation already promised.

## 0.15.1

## Features

- A failed `b.HaveScreenshot` now draws its diff image inline in the terminal, underneath the written diagnosis, when a human is driving a terminal that renders inline images.  It is gated by the same `BilobaConfigInlineScreenshots` / `BILOBA_INLINE_SCREENSHOTS` knob as the failure screenshots, so CI and AI agents still get words and file paths.  The written diagnosis - what changed, where, and by how much - is printed either way, and only the diff is drawn: the baseline and actual stay as paths.

- A capture no longer disturbs the page it is capturing unless it has to.  Reaching content outside the viewport means expanding the viewport, and a responsive page observes that - `matchMedia` flips, `resize` fires, and an app that re-renders on its breakpoint can unmount the very subtree being captured, so the spec fails on the line *after* the capture, polling for an element its own capture destroyed.  Biloba now skips the expansion for an element already fully in view, and for a full-page capture of a document that fits the viewport (the app-shell case).  The clip is interpreted in page coordinates either way, so the pixels are unchanged.  When the expansion is unavoidable and the subject does disappear across the capture, Biloba says so: `the element matching X was present before this capture and gone after it`.

- An element capture that an inner scroll container has clipped out of existence is no longer silently blank.  An element capture works below the *document* fold, but a subject scrolled outside an inner `overflow: auto` pane was never painted and comes back as flat container background - and a blank capture is stable, so as a baseline it would pass forever while comparing nothing.  `b.HaveScreenshot` now refuses that comparison (and refuses to write the baseline under `BILOBA_UPDATE_SCREENSHOTS`), naming the clipping ancestor and the `b.ScrollIntoView(..., b.WithinScroller(...))` that fixes it.  A partly clipped subject warns and still compares; `b.CaptureScreenshotOf` warns rather than failing.

- Every visual capture now awaits `document.fonts.ready`.  Update mode's settle defeats anything periodic but cannot see a one-shot change that has not started - three captures agree while a cold `display: swap` fetch is still in flight, and the swap lands afterwards.  The poll protects the comparison, not the write, and this closes the common case on the write path.

- Two colour schemes in one `b.InColorSchemes` assertion that capture byte-identical images now produce a warning.  `prefers-color-scheme` emulation only reaches an app while that app is following the system scheme, so a suite with a pinned theme writes the same pixels to `<name>-light.png` and `<name>-dark.png`: both baselines look right, both comparisons pass, and the dark assertion cannot fail.

- The visual diagnosis now reads a low `max channel delta` as a verdict rather than leaving it as a statistic: `every differing pixel differs by <= 3 — a rasterisation or compositing difference, not a content change`.  That distinction decides the whole response to a failure - absorb it with `b.ChannelTolerance`, or go find what moved.

## 0.15.0

### Features

- Visual regression: `Eventually(sel).Should(b.HaveScreenshot("name"))` (or `Eventually(b).Should(...)` for the whole page) compares the subject against a committed baseline on every poll attempt, so the poll waits out fonts, `ResizeObserver`, and rAF settling.  Configure it with `b.Mask(...)`, `b.Tolerance(...)`, `b.ChannelTolerance(...)`, `b.Animated()`, and `b.InColorSchemes(...)`; set suite-wide defaults with `BilobaConfigScreenshotBaselinesDir`, `BilobaConfigScreenshotTolerance`, and `BilobaConfigScreenshotChannelTolerance`.  Every capture freezes CSS animations, transitions, the text caret, and smooth scrolling — in the document and in every open shadow root (`b.Animated()` opts out).  Baselines live in `./biloba-baselines` (`BILOBA_SCREENSHOT_BASELINES_DIR`) and are meant to be committed; a missing one fails loudly and tells you to re-run with `BILOBA_UPDATE_SCREENSHOTS=1`, which also reports in words what an update changed.  Update mode captures until three in a row come out the same before writing, so a baseline isn't caught mid font-load; if the page never settles it writes the last capture and warns that the baseline will fail on every later run.  A failing comparison writes the gitignored `.actual.png`/`.diff.png` next to the failure screenshots and says what moved, where, and by how much — the "uniform shift" verdict is withheld on captures too thin for the offset search to mean anything.  `BILOBA_UPDATE_SCREENSHOTS` accepts `1/t/true/y/yes/on` (and `0/f/false/n/no/off`) and warns on a value it doesn't recognise instead of silently doing nothing.  A `prefers-color-scheme` override that fails to clear is reported, and `b.Prepare()` clears the leftover.
- `AllowMissing` (and `Capture`) can now keep "absent" and "present but empty" apart: decode into a pointer to a pointer (`var key *string; b.GetAttribute(sel, b.AllowMissing("data-key"), &key)`) and absent leaves it nil while present allocates.  This always worked; it is now guaranteed and documented.

## 0.14.1

## Features

- Every network handler now hands back a handle with a `Count()`, so a spec can assert its handler actually fired instead of trusting that it did: `b.StubRequest` returns a `*RequestStub`, `b.AbortRequest` a `*RequestAbort`, and `Count()` joins the `*RequestModification`/`*ResponseModification` builders.  A typo'd URL that passes silently to the real network is now one `Eventually(stub.Count).Should(Equal(1))` away from being caught.
- `HoldResponse` splits its counter: `hold.Held()` and `hold.PassedThrough()` sit alongside the total `Count()` (and always sum to it).  `PassedThrough()` is how a spec states "this response was *not* frozen" directly, instead of inferring it from the total plus the `Limit`.
- `AllowMissing` (and `Capture`) can now keep "absent" and "present but empty" apart: decode into a pointer to a pointer (`var key *string; b.GetAttribute(sel, b.AllowMissing("data-key"), &key)`) and absent leaves it nil while present allocates.  This always worked; it is now guaranteed and documented.

## Fixes

- `EachHaveInnerText`/`EachHaveTextContent` now hand their sub-matcher the `[]string` their godoc promised (and that `CurrentInnerTextForEach`/`CurrentTextContentForEach` already return), instead of the raw `[]any`.  `Equal([]string{"a", "b"})` against them used to be impossible to satisfy while looking exactly right.  The generic `EachHaveProperty` still passes the raw `[]any` - properties are heterogeneous - and now says so, and names `HaveExactElements` as the ordered-exact form.
- `EachHaveInnerText`/`EachHaveTextContent` failures now name themselves rather than reporting as `EachHaveProperty "innerText"`.

## 0.14.0

## Breaking Changes

- **A missing element no longer vacuously satisfies a negated geometry assertion.**  The relational
  geometry matchers used to report "no" for an element that isn't there, which `ShouldNot` happily
  accepted - so `ShouldNot(b.BeAbove(...))` passed on a page where neither element had rendered.  A
  selector that doesn't resolve is now an error in both directions.  Likewise `b.BeChecked()` on an
  element that has no `checked` property (a `<div>`, a mis-typed selector) errors instead of quietly
  reading `false` and satisfying `ShouldNot`.

  **This takes a legitimate spec with it, so here is the replacement idiom.**  Gomega counts an
  assertion satisfied only when the matcher answers as desired AND does not error - in *either*
  direction - so a geometry matcher can no longer be satisfied by an element going away:

      // used to pass the moment the toast left the DOM; now it times out
      Eventually("#toast").ShouldNot(b.BeInViewport())

      // assert disappearance with the matchers that are ABOUT existence
      Eventually("#toast").ShouldNot(b.Exist())
      Eventually("#toast").Should(b.HaveCount(0))

  The same goes for `HaveBoundingBox`, `HaveScrollOffset`, `HaveOffsetTopWithin`/`HaveOffsetLeftWithin`,
  `HaveGapBetween`, the pairwise matchers, and any `Consistently(sel).ShouldNot(...)` on a
  conditionally-rendered `sel`.  `Exist`/`HaveCount` answer "is it there?"; the geometry matchers
  answer "where is it?" and presuppose it is.  That is how `BeVisible`/`BeEnabled`/`BeClickable` have
  always behaved, so the convention is now uniform rather than split.
- Every matcher that reads a value off the page now returns `*biloba.ValueMatcher` rather than
  `types.GomegaMatcher` (see Features).  `*ValueMatcher` *is* a `types.GomegaMatcher`, so call sites
  and variable assignments are unaffected; only code that type-switches on the concrete return needs
  attention.  Two value-reading matchers deliberately keep the bare interface: `MatchColor` (it does
  run JS to normalize both colors, but it is a *sub-matcher* you hand to `HaveComputedStyle` - capture
  off that instead) and `HaveMadeRequest` (a builder-style `*RequestQuery` with its own `.WithMethod`
  chain, which already renders the requests it observed in its failure message).

## Features

- **`.Capture(&target)` on the value-bearing matchers.**  Asserting with a matcher and *then*
  calling a getter for the value is two reads of a page that may have changed in between - the
  classic TOCTOU shape, and one that fails two assertions later pointing nowhere.  Capture hands you
  the value from the winning read:

      var blockID string
      Eventually(".figure-frame").Should(b.HaveAttribute("data-block-id", Not(BeEmpty())).Capture(&blockID))

  It writes only on a successful match (so nothing is captured under `ShouldNot`), decodes into the
  Go type you asked for (a JS number lands in an `*int` as `3`, not `float64(3)`), and fails fast on
  a genuine type mismatch rather than waiting out the timeout.  Matchers that read no value - `Exist`,
  `BeVisible`, the relational geometry matchers - and the actions-as-matchers keep returning a bare
  matcher, so `.Capture` does not compile on them, by design.  `HaveCookie` gained it too.

  Two rules worth knowing up front: the target lives **on the matcher** (`.Capture` records it and
  hands the matcher back), so build a fresh matcher per assertion rather than reusing a stored one
  that would keep writing into the first target; and you can narrow a *JavaScript object* into a
  struct that reads a subset of its fields, but capturing one of Biloba's own structs (`Box`,
  `ScrollOffset`, `BoxDelta`, `Cookie`) into a *different* struct is rejected rather than half-filled
  in silence - capture into the matching type, or an `any`.

  Existence-only matcher forms capture too: `HaveProperty(name)`, `HaveAttribute(name)`, and
  `EachHaveProperty(name)` (and so the argument-less `EachHaveInnerText()`/`EachHaveTextContent()`)
  read the value in the same round-trip they use to answer "is it there?", and hand it back.
- **Optional trailing decode pointers on the getters.**  `GetProperty`, `GetAttribute`, `GetValue`,
  and the `CurrentPropertyForEach`/`CurrentAttributeForEach`/`CurrentValueForEach` snapshots now take
  an optional trailing pointer, like `GetJSValue`/`Run` always have: `b.GetProperty("#row",
  "offsetWidth", &n)` puts `3` in an `int`.  They still return the value too.
- **`b.HoldResponse` can hold one response while another passes through.**  A hold used to be
  all-or-nothing and terminal - it froze *every* match, and `Release()` freed them all and stopped
  holding forever - which left two orderings inexpressible (and a spec written naively for one of
  them passing vacuously).  Now:
  - `.Limit(n)` holds at most n matching responses concurrently; further matches pass straight
    through untouched (still counted), and capacity re-opens on release.  `Limit(1)` is how you say
    "hold response #1 while response #2 lands and folds".  The limit is consulted as each response
    arrives, so set it when you build the hold: lowering it later never releases responses already
    held, and raising it never retroactively holds one that already flew past.
  - `hold.Release(r)` releases just the response `Await()` handed you and stays **armed**.
  - `hold.ReleaseNext()` releases the oldest response still held and stays armed - which is what
    makes "hold, release, then hold the *next* response for the same URL" work in one `It` (a second
    `HoldResponse` for the same URL is dead code under first-match-wins).
  - `Await()` returns the oldest response still *held*, skipping ones that passed through under a
    `Limit`.

  Bare `hold.Release()` keeps exactly its previous release-everything-and-stop semantics.

## Fixes

- **`b.NewTab()` could return a nil tab under heavy parallel load, so `b.NewTab().Navigate(...)`
  panicked on a nil receiver.**  Registering a tab probes the fresh target to force chromedp to
  attach, guarded by a watchdog that existed to catch a target wedged mid-teardown - and that
  watchdog shared the 5s budget used for detecting a target going away.  But the attach waits on a
  brand-new target's first evaluation, which contends with every other Ginkgo process driving the
  same shared Chrome, so under `-p` in the full-headless lane a perfectly healthy attach could exceed
  5s.  It was then discarded as wedged, and once all three re-creation attempts were spent `NewTab`
  handed back the nil tab it promises never to return.  The attach probe now has its own, far more
  generous budget, so only a real wedge trips it.

## Docs

- Fixed a wrong method name in the docs: the beforeunload dialog handler is
  `b.HandleBeforeunloadDialogs()` (lowercase `u`), not `HandleBeforeUnloadDialogs()`.  The documented
  spelling did not compile.
- The bundled agent skills (`plugins/biloba/skills/`) were audited and tightened - roughly a third
  smaller overall, with `flaky-specs` restructured around a symptom/cause/fix triage table.  No
  guidance was dropped.  Three gaps were filled along the way: `XPath.AncestorNotSelf`/
  `DescendantNotSelf` were undocumented and `Ancestor()` was described as plain ancestry when it
  emits `ancestor-or-self::`; `SelectText`'s substring form and `b.Occurrence(n)` were missing;
  `b.RunErr` and realistic-mode's `ClickEachImmediately` were absent.
- New **[Capturing values from matchers](https://onsi.github.io/biloba/#capturing-values-from-matchers)**
  section: what captures, what deliberately doesn't, and the exact rules (writes only on a match,
  overwritten each successful polling attempt, typed decode, fail-fast on mismatch, the target lives
  on the matcher, JS objects narrow but Biloba's structs don't).  Includes the
  `EvaluateTo` asymmetry - the sub-matcher sees the raw JSON-decoded value, Capture gives you the
  typed struct.
- **The `b.GetJSValue` app-state barrier now names the detail its own worked example depends on.**
  The blessed pattern only gates because the log is created *lazily*, by the subscriber - so
  "defined" and "at least one fold happened" coincide.  `GetJSValue` gates on definedness and nothing
  else: point it at a log the app creates *eagerly* (the natural implementation for a product-path
  ring buffer) and it returns `[]` on the first tick, gating nothing, in a barrier whose whole
  purpose is to be the signal that cannot be faked - and it never flakes, so nothing draws attention
  to it.  The docs state the trap, give the counter-example, and give the fix: when the readiness
  condition is a *predicate over the value* rather than its definedness, use `b.EvaluateTo(...)` +
  `.Capture(&log)`.
- **`GetJSValue` is the wrong tool wherever absence is meaningful.**  Because it waits for existence
  it cannot express a probe where a missing global is itself a valid reading - a ledger that is
  absent on `about:blank`, a `window.__renderErrors` that is absent on a page that never booted, a
  sentinel whose *survival* is the assertion, a baseline that may legitimately be empty.  Those are
  `b.Run` with a defensive coalesce, and the docs now say so rather than leaving it looking sloppy.
- **Network handler shadowing is silent in both directions.**  Already documented: handlers are
  first-match-wins, so a later handler for a claimed URL is dead code, and inside an `Ordered`
  container handlers accumulate.  Newly documented: a shadowed *stateful* handler can be silently
  **half-firing**, which reads as success.  The `atomic.AddInt32(&n, 1) == 1` gate whose counter
  already reached 1 in an earlier spec still claims the response and passes it through *unheld* - the
  page behaves normally, nothing hangs, and only the later spec's own counter stays 0.  The
  dead-handler report can't catch that one; `Eventually(hold.Count).Should(Equal(1))` can.
- **Vacuous-pass findings, documented where they bite:**
  - A `Locator` whose `.Within`/`.Containing` scope doesn't resolve matches nothing - so the blessed
    negation recipe `Consistently(b.ByTextContains("Draft").Within("#published-list")).ShouldNot(b.Exist())`
    passes instantly and permanently when `#published-list` never renders, which is the exact
    white-screen failure it was written to catch.  The anchored form (assert the scope exists first)
    is now the blessed one.
  - `BeNetworkIdle` passes on the *leading* edge: `b.Click("#refresh")` then
    `Eventually(b).Should(b.BeNetworkIdle())` evaluates at t=0, before `requestWillBeSent` arrives,
    having observed nothing.  Anchor with `HaveMadeRequest` first, then wait for idle.
  - The `Current*ForEach` getters return an empty slice on no match, which silently satisfies negated
    collection matchers.  The `HaveCount` gate the docs already recommended for *timing* reasons is
    also what keeps a *negative* assertion honest.
  - `SliceOfProperties.Find` returns nil and every typed getter on a nil `Properties` returns a zero
    value - so `p.Find("dataset.name", "Bob").GetBool("disabled")` compares equal to `false` when
    there is no such element at all.  Both halves were documented; the composition now is.
  - `Storage.Get(key, &out)` leaves your variable at its zero value when the key is absent.
  - Upper-bound count assertions are satisfied by zero matches; when you mean "some, but not too
    many", use a two-sided bound.

## 0.13.0

## Breaking Changes

- `b.Location()` is now `b.GetLocation()` and `b.Title()` is now `b.GetTitle()`.  Both are now
  *polling* getters (they honor `WithTimeout`/`WithPolling`/`WithContext`/`Immediate`), and the
  `Get` prefix is how Biloba spells a polling getter.  Rename call sites; there are no aliases.

## Features

- `b.HoldResponse(url)` holds a matching response hostage so you can force an arrival order and
  turn an optimistic-UI reconciliation race into a deterministic red-then-green test.  `Await()`
  blocks until a response is intercepted (and hands it to you), `Release()` lets it through
  unchanged, `Count()` reports how many matched.  Held responses are force-released at the end of
  the spec, so a failing spec can never wedge the tab.  It replaces a hand-rolled channel + atomic
  first-only counter + pass-through echo + interception gate - four things that were each easy to
  get subtly wrong.
- `b.GetJSValue(expression, &optionalTypedTarget)` polls a JavaScript expression - typically a
  `window.__x` path your app writes to - until it is defined, then returns it.  This is the blessed
  *app-state barrier*: proof the browser actually processed something.  The DOM only shows the
  optimistic value a click handler set synchronously, and a Go-side HTTP read bypasses the tab's
  event loop entirely - neither proves your client folded the response.  The optional pointer
  decodes into a concrete type, dodging the JSON `float64` gotcha.

## Fixes

- `b.GetLocation`/`b.GetTitle`/`b.HaveURL`/`b.HaveTitle` no longer fail the spec on a *transient*
  CDP error.  Previously any chromedp error called `Fatalf`, so a Ginkgo `Fail` panicked out of an
  `Eventually(b.Location)` instead of counting as a failed attempt - which defeats the entire point
  of polling a URL.  It bit exactly where you most want to poll one: a live full-page navigation
  legitimately throws `Inspected target navigated or closed (-32000)` while the target is swapped
  (measured at ~0.03% of reads under contention).  A transient error is now a retryable miss and
  only surfaces if it never clears by the deadline.
- Enabling network interception now also disables the browser cache for the tab (restored by
  `Prepare()`).  `ModifyResponse(...).Using(...)` could be handed a *stale cached body* - the origin
  server was never contacted on a second fetch of a `max-age` resource, yet the handler ran and saw
  the cached payload.

## Failure output

Three new on-failure diagnostics.  All are diagnostic only: none changes whether a spec passes, and
none says anything unless the spec fails.

- **Detached-node signal.**  A selector that resolved and then had its node replaced (or its
  identifying attribute swapped in place) used to fail identically to "never matched".  Now the
  failure says: `Selector "#row-4" matched 6x during this poll (+0.00s to +0.41s) then stopped
  matching - the node was likely replaced, or its identifying attribute changed in place.`
- **Occluded clicks.**  Plain `b.Click` stays occlusion-blind by design and still succeeds - but a
  swallowed click fails *downstream*, pointing nowhere useful.  Every click now records a hit-test
  and reports it only on failure, naming the occluder and pointing at `b.BeClickable()` /
  `b.Realistic().Click()`.
- **`AllowMissing`'s sharp edge is now self-explaining.**  When a two-axis getter times out because
  the *property* never became defined (rather than the element never appearing), the message says
  the element was present the whole time, names the undefined property, and suggests the exact
  `b.AllowMissing("...")` call to copy.
- Document-order matcher failures (`BePrecededBy`/`BeFollowedBy`) now report the order they
  *actually* observed ("Actually: #note comes BEFORE #section", including containment), so a
  reversed order assertion is self-correcting rather than merely confusing.
- **A network handler that never ran because an earlier one claimed its URL now says so**, naming
  both registration sites.  Handlers are first-match-wins, so a later handler for an already-claimed
  URL is dead code - previously silent dead code, which is what made the `Ordered`-container trap
  below so hard to diagnose.  Reported only when a handler never fired *and* was shadowed, so a
  catch-all that loses one URL to a specific stub while claiming others stays quiet.

## Docs

- `ModifyResponse`'s first-match-wins contract is now documented, along with the trap it creates:
  `Prepare()` is what clears handlers, so inside an `Ordered` container (where a
  `BeforeEach(..., OncePerOrdered)` does not run between the `It`s) handlers **accumulate** and an
  identical handler registered by a later spec is silently dead code.  The signature is distinctive:
  an interception gate that times out only when run with the rest of the suite and passes when
  focused alone.

## 0.12.1

### Fixes

- Renamed `b.GetResolvedColor` → `b.NormalizeColor` (it takes no selector and reads no element of the page under test — it's a pure color-string transform, not a getter) and the `b.Color(x)` matcher → `b.MatchColor(x)` (matches Gomega's `Match*` matcher convention).

## 0.12.0

### Features

- `b.ScrollIntoView` now accepts `ScrollOption`s: `b.WithinScroller(container)` to scroll a specific container and `b.AtTopOffset(px)` to land the target N pixels below the container top (the "under the sticky header" case).
- `b.GetResolvedColor(color)` normalizes any CSS `<color>` (including a `var(--token)` chain) to canonical `rgb()`; `b.Color(x)` is a matcher that normalizes both sides before comparing, so `HaveComputedStyle("stroke", b.Color("var(--tok-teal)"))` works.
- `b.GetJSONAttribute(sel, attr, &out)` polls until a JSON-valued attribute is present and parses, decoding into `out`; `b.HaveJSONAttribute(attr, matcher)` is the matcher sibling.
- `Locator.NotWithin(scope)` narrows a locator to elements NOT nested inside `scope` - composes with `BePrecededBy`/`BeFollowedBy` to express "follows in flow, not nested".
- `b.HaveDistinctCount(attr, n)` asserts on the number of distinct values an attribute takes across matches (dedupe transient double-painted nodes by a stable key).
- `b.GetComputedStyleNumeric(sel, prop)` returns the leading numeric part of a computed style as a `float64`; `b.HaveComputedStyleNumeric(prop, expected)` is the matcher sibling.

## 0.11.0

### Features

- `b.ByCSS(selector)` — a raw-CSS Locator constructor, the entry point that takes an arbitrary CSS selector into the Locator algebra (`b.ByCSS(".story").Nth(1)` for "the 2nd", no `:nth-of-type`/XPath).
- `Box` now carries `ClientWidth`/`ClientHeight` (the scrollbar-excluded client box) alongside the border-box `Width`/`Height` — for "content width of a scroll container" without dropping to `b.Run`.
- `b.BeInViewport(b.Fully())` — `Fully()` tightens the viewport match from "any overlap" (the default) to "the whole box on screen."

## 0.10.0

### Features

- The geometry getters are now `Get`-prefixed for consistency with `GetProperty`/`GetAttribute`/`GetValue`: `b.GetBoundingBox`/`b.GetScrollOffset`/`b.GetOffsetTopWithin`/`b.GetOffsetLeftWithin` (the `Have*` matchers are unchanged).
- Pairwise (element-to-element) geometry matchers: `b.BeAbove`/`b.BeBelow`/`b.BeLeftOf`/`b.BeRightOf`/`b.Encloses`/`b.Overlaps`. Each reads *both* elements in one atomic probe, so the relation is judged at a single layout instant — no more splitting into two `GetBoundingBox` reads and racing a mid-layout frame.
- `b.GetGapBetween(a, b)` returns a `BoxDelta` (the subject's box fields minus the other's: `Top`/`Left`/`Bottom`/`Right`/`Width`/`Height`/`CenterX`/`CenterY`) for the numeric relational cases — `CenterX ~ 0` ⇒ shared center line, `Width ~ 0` ⇒ same size. Matcher counterpart: `b.HaveGapBetween(other, value|matcher)`.
- `b.BeInViewport()` matcher: passes once the element is laid out *and* its box intersects the visible layout viewport (the "after the scroll the target is actually on screen" assertion) — distinct from `BeVisible`, which only checks the element is rendered.
- Document-order matchers `b.BePrecededBy(other)` / `b.BeFollowedBy(other)` via `compareDocumentPosition` — assert structural ordering of dynamically-inserted nodes.
- `b.GetComputedStyle(selector, property)` getter: the value counterpart of `HaveComputedStyle`, returning the resolved computed style as a string for Go-side math (relative luminance, hex→RGB). It resolves CSS custom properties (e.g. `--stage`) via `getPropertyValue`; `HaveComputedStyle` now resolves custom properties too.

### Fixes

## 0.9.0

## Features

- Pollable geometry getters: `b.BoundingBox`/`b.ScrollOffset`/`b.OffsetTopWithin`/`b.OffsetLeftWithin` (and their `HaveBoundingBox`/`HaveScrollOffset`/`HaveOffsetTopWithin`/`HaveOffsetLeftWithin` matchers). They poll until the element is present *and* laid out (non-degenerate box), so you no longer hand-roll `getBoundingClientRect()` through `b.Run` — the #1 residual flake source.
- Poll-trajectory failure artifact: on failure Biloba attaches the `(elapsed, value)` series of the most-recently-polled read (a `b.Run`/`b.RunAsync`, a value getter, or a geometry getter), run-length-collapsed. The shape is the diagnosis — flat = product computed-once, monotone = latency, dip-then-rebound = late reflow. On by default; `BilobaConfigPollTrajectory(false)` to disable.

## 0.8.0

### Poll by default (major change)

Biloba now **polls by default**. Fully-applied DOM interactions and value-getters — `b.Click("#go")`, `b.SetValue("#x", 3)`, `b.GetProperty(sel, "value")`, and friends — retry (finding-and-acting atomically in the browser) until they succeed or time out, instead of acting once and immediately failing the test. The old "Biloba never polls" framing is retired.

Why: immediate, act-once-and-fatal interactions were a pervasive flake footgun. Browsers are asynchronous; an action that fires a hair too early failed the spec even though the page was about to be ready. Polling is the safe default, so users (*cough* agents) no longer have to gate every action behind an `Eventually(...).Should(b.Exist())`.

The opt-outs and config knobs are Gomega-style, modeled on `Realistic()` (shallow clone-with-a-flag, usable per-call):

- `b.Immediate()` — act once / fail fast (the old immediate behavior), the explicit escape hatch.
- `b.WithTimeout(d)` / `b.WithPolling(d)` / `b.WithContext(ctx)` — tune the underlying `Eventually`.

Under the hood a polling call simply runs the method's own matcher through `Eventually` (bound to the tab); `Immediate()` runs it once through `Expect`. The under-applied matcher forms (`Eventually(sel).Should(b.Click())`) are unchanged — you still hand those to Gomega yourself.

### Migration Guide

A mechanical old → new map. Most suites only need the keyboard and rename changes; the behavior change below is source-compatible (same call sites, safer semantics).

#### 1. Fully-applied calls now POLL

No code change required, and most suites can now delete the readiness gates they used to put in front of actions. Every fully-applied interaction and value-getter retries instead of acting once:

```go
b.Click("#go")              // was: act once, Fatalf if not clickable.  now: poll until clickable
b.SetValue("#x", 3)         // polls until present, then sets
v := b.GetProperty(sel, "value") // polls until the element exists AND "value" is defined, then returns
```

This means you can go in and largely replace (e.g.) `Eventually("#go").Should(b.Click())` with `b.Click("#go")`.  🙌

To get the **old act-once / fail-fast behavior**, opt out per-call with `Immediate()`:

```go
b.Immediate().Click("#go")        // act now; Fatalf immediately if not clickable
b.Immediate().GetProperty(sel, "value")
```

#### 2. New config surface + the four-bucket model

`WithTimeout` / `WithPolling` / `WithContext` / `Immediate` apply only to methods that poll. Misapplying config is now a **hard error** (it fails the test), per bucket:

| Bucket | Examples | `WithTimeout`/`WithContext` | `WithPolling` | `Immediate` |
|---|---|---|---|---|
| Polling actions & getters | `Click`, `SetValue`, `GetProperty`, `Type`, `InvokeOn` | ✓ | ✓ | ✓ |
| Waiting commands | `Navigate`, `Capture*Screenshot*` | ✓ (overrides own default) | hard error | hard error |
| Snapshots | `Count`, `HasElement`, `Location`, `Title`, `Current*ForEach` | hard error | hard error | hard error |
| One-shot mutations | `SetWindowSize`, `Handle*Dialogs`, `StubRequest`, `Run`/`RunAsync`, `*Immediately` | hard error | hard error | hard error |

Configuring a call that resolves to a **bare matcher** (e.g. `b.WithTimeout(d).Click()` with no selector) is also a hard error — configure the `Eventually`, not the matcher.

#### 3. Renames

| Was | Now |
|---|---|
| `b.InnerText(sel)` | `b.GetInnerText(sel)` |
| `b.TextContent(sel)` | `b.GetTextContent(sel)` |
| `b.InnerTextForEach(sel)` | `b.CurrentInnerTextForEach(sel)` |
| `b.TextContentForEach(sel)` | `b.CurrentTextContentForEach(sel)` |
| `b.GetPropertyForEach(sel, name)` | `b.CurrentPropertyForEach(sel, name)` |
| `b.GetPropertiesForEach(sel, names...)` | `b.CurrentPropertiesForEach(sel, names...)` |
| `b.GetAttributeForEach(sel, name)` | `b.CurrentAttributeForEach(sel, name)` |
| `b.ClickEach(sel)` | `b.ClickEachImmediately(sel)` |
| `b.SetPropertyForEach(sel, name, v)` | `b.SetPropertyForEachImmediately(sel, name, v)` |
| `b.InvokeOnEach(sel, ...)` | `b.InvokeOnEachImmediately(sel, ...)` |
| `b.InvokeWithEach(sel, ...)` | `b.InvokeWithEachImmediately(sel, ...)` |

Rule of thumb: a singular `Get*` getter **polls** ("wait for the one I asked about"); a plural `Current*ForEach` is a **pure snapshot** ("what's there right now", `nil` per missing). The `*Immediately` suffix on the plural actions is an intentional smell — they act on the current set, no-op on zero, and never poll; gate them yourself when you need a wait.

#### 4. Keyboard split

`SendKeys` is gone, split by intent:

- **Selector-targeted** keystrokes move to `Type`, which now accepts named `Keys.*` (and mixes them with text and modifiers):
  ```go
  b.SendKeys("#input", biloba.Keys.Enter)   // OLD
  b.Type("#input", biloba.Keys.Enter)       // NEW (polls)
  b.Type("#input", "hello", biloba.Keys.Enter)
  Eventually("#input").Should(b.Type(biloba.Keys.Enter)) // matcher form
  ```
  Note: the matcher form can't mix leading text with trailing keys (`b.Type("hello", biloba.Keys.Enter)` is read as the immediate form, selector `"hello"`). Use the immediate form (which now polls) for that case.
- **Focus-free** sends (no selector — land on whatever's focused, else document/window for global hotkeys) move to `SendKeysToWindowImmediately`:
  ```go
  b.SendKeys(biloba.Keys.Escape)                 // OLD focus-free form
  b.SendKeysToWindowImmediately(biloba.Keys.Escape) // NEW
  ```
  This one is immediate by nature — gate it with `Eventually(sel).Should(b.BeFocused())` when the target appears asynchronously.  Watch out, though - to _really_ avoid flakes you should probably `b.Type(sel, "hello")`.

#### 5. `*Each` matchers now FAIL on empty

`EachBeVisible`, `EachBeEnabled`, `EachHaveClass`, `EachHaveInnerText`, `EachHaveTextContent` (and `EachHaveProperty`, which already did) now require **at least one match** and that every match satisfy. A zero-match set is a **failure**, not a vacuous pass — a typo'd selector fails loudly. The no-arg `b.EachHaveInnerText()` / `b.EachHaveTextContent()` forms (which meant `BeEmpty()`) are **removed**. To assert no elements match, use:

```go
Eventually(sel).Should(b.HaveCount(0))   // (or: ShouldNot(b.Exist()))
```

#### 6. New symbols

- `b.GetAttributes(sel, names...)` — multi-attribute sibling of `GetAttribute` (polls until present and every named attribute is defined).
- `b.CurrentAttributesForEach(sel, names...)` and `b.CurrentValueForEach(sel)` — plural snapshot getters.
- `b.AllowMissing("name")` — wrap a property/attribute name in `GetProperty`/`GetProperties`/`GetAttribute`/`GetAttributes` so the poll returns it as `nil` when absent instead of blocking forever.
  - **Sharp edge:** a property that simply doesn't exist on the element type (e.g. `disabled` on a `<div>` — `"disabled" in div` is false) would otherwise block the two-axis poll forever. Wrap such absent-on-type names in `AllowMissing` to get the old nil/zero value back:
    ```go
    b.GetProperty(divSel, b.AllowMissing("disabled"))
    ```
  - `GetValue`/`GetInnerText`/`GetTextContent` have no "defined" axis (empty string is a valid value), so they never need `AllowMissing`.

#### 7. Unchanged

`Run` / `RunAsync` stay immediate and **fail-fast** (config on them is a hard error). A thrown JS error there is usually a real bug Biloba can't distinguish from "not ready", so it won't be masked by an auto-poll — keep using `RunErr`/`RunErrAsync` + `Eventually`, or `EvaluateTo`, for the polling paths. `Close` is unchanged.

## 0.7.3

### Features

- `ScrollWheel` is now a dual method: `Eventually(sel).Should(b.ScrollWheel(dx, dy))` polls until the element is present before scrolling (the immediate `b.ScrollWheel(sel, dx, dy)` form is unchanged).
- `SetUpload` is now a dual method: `Eventually(sel).Should(b.SetUpload(path))` polls until the file input is present before attaching files (the immediate `b.SetUpload(sel, ...paths)` form is unchanged). In the matcher form, multiple files are passed as a single `[]string`.

### Fixes

- Skills/docs: corrected the flaky-spec guidance on the matcher form. `Eventually(sel).Should(b.Click())` (and the other dual verbs) dispatches exactly one atomic action on the first success and then stops — it does **not** re-fire on later polls and is safe on toggles. The matcher form is now documented as the default for interactions, with the immediate form framed as the gated exception. Added explicit gate-then-act guidance for the remaining non-dual interactions (`SendKeys`, `ClickEach`, `SetPropertyForEach`) and added the (already-dual) `Blur` to the API reference.

## 0.7.2

### Features

- `BILOBA_OUTLINE_MAX` overrides the ~32 KB cap on `Outline()` output: set it to a byte count to raise the cap when a failing spec's DOM is truncated right where you need it, or to `0`/`off` to disable truncation and dump the whole DOM.

### Fixes

- `Navigate`/`NavigateWithStatus` are now bounded by a 30s timeout. Previously a wedged navigation (real Chrome occasionally never acknowledges `chromedp.Navigate` under parallel/CI load) could hang on the tab context until the entire Ginkgo suite timeout elapsed; it now fails fast with a clear "timed out navigating" message.

## 0.7.1

Update plugin skills to reflect most recent changes and feedback.

## 0.7.0

### Features

- Add `b.GetAttribute(selector, name)` and `b.GetAttributeForEach(selector, name)` immediate getters - the attribute siblings of `b.GetProperty`/`b.GetPropertyForEach`, for reading raw HTML attributes into a Go variable.

### Fixes

- Harden tab and connection setup against transient failures under heavy parallel load: `NewTab` retries (and fails cleanly instead of returning a nil tab that panics on first use), tab registration retries the attach probe without closing a healthy spawned tab mid-recovery, and the idempotent connect-time setup round-trips (viewport/focus emulation, target info) retry with jittered backoff.
- Give full-page screenshot capture a generous (5s) per-tab timeout instead of a tight 1s, so a slow capture under load no longer spuriously reports "Timed out attempting to fetch screenshot".

## 0.6.0

### Features
- Keyboard modifier combos: hold `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` during `Type`/`SendKeys` for hotkeys like Shift-Enter, Cmd-Enter, and Cmd-A (`b.SendKeys("textarea", biloba.Keys.Enter, b.Shift())`). These are the same shared modifier options you already hold during a click — no more dropping to chromedp for a modifier combo.
- `biloba.Keys` now covers the full editing/navigation/lock/function keyboard: added `Space`, `Insert`, `CapsLock`, `NumLock`, `ScrollLock`, `ContextMenu`, `PrintScreen`, `Pause`, `Help`, `Clear`, and `F1`–`F24`.

### Fixes
- Focus/blur events now fire reliably in full ("new") headless Chrome (e.g. driving `google-chrome`) — Biloba enables focus emulation on every tab, so `Focus`/`Blur` and your `onBlur` handlers work even though the headless window never holds OS focus.

## 0.5.2

### Features
- `SetValue` now writes through the native value setter, so it drives controlled React/Vue/Solid inputs (state-bound values are no longer reconciled away).
- New `Blur()` action + matcher (`b.Blur(sel)` / `Eventually(sel).Should(b.Blur())`) — fire commit-on-blur handlers after a `SetValue`.
- New `TextContent`/`HaveTextContent`/`TextContentForEach`/`EachHaveTextContent` family — layout-independent text reads, robust for dynamic content in headless.
- Occurrence-aware `SelectText`: `b.SelectText(sel, substring, b.Occurrence(n))` selects the Nth (1-based) occurrence of a word.

### Fixes
- **Behavior change:** `SetValue` no longer blurs text inputs — an `onBlur` handler no longer fires as a side effect of `SetValue` (use `b.Blur` to fire it).

## 0.5.1

### Features
- Biloba now warns once at spin-up if the connected Chrome is older than the minimum supported major version, with upgrade instructions. It tracks the latest stable Chrome and never warns on newer versions.

### Fixes
- Fix `ScrollIntoView` (and realistic-mode scroll-before-type) on Chrome 150+, where `Element.scrollIntoView()` now returns a Promise instead of `undefined` and was being shoved into the JS bridge's `success` field.

## 0.5.0

### Features
- `b.ValueLabel(label)` lets `SetValue` target a `<select>` option by its visible label instead of its `value` (works for single- and multi-select; labels and raw values can be mixed in a multi-select slice).

### Fixes
- `b.Run(script, nil)` now treats a nil decode target as "discard the result" instead of failing with `json: Unmarshal(nil)`.
- Decoding an `undefined` JS result into a non-nil pointer now fails with a directive error (omit the decode target for side-effect-only scripts, or return a value) instead of a cryptic JSON error.

## 0.4.0

### Features
- **First-class text selection.** `b.SelectText(selector)` selects all of an element's text and `b.SelectRange(selector, start, end)` selects a character sub-range across the element's text nodes — each producing a genuine `window.getSelection()` range and dispatching a `mouseup` so selection-driven UIs (highlight→menu toolbars, annotation layers, editors) react. Both follow the dual immediate/matcher convention (`Eventually("#p").Should(b.SelectText())`, `b.SelectRange(start, end)` as the matcher form); `b.ClearSelection()` drops the selection. Closes the gap that previously forced users into hand-rolled `document.createRange()`/`getSelection()` scripts.

### Fixes
- **`b.XPath()` / `b.RelativeXPath()` no longer double-prefix already-formed expressions.** A parenthesized/grouped expression like `(//ul[...])[3]` (or a leading `*` wildcard step) was being turned into `//(//ul[...])[3]`, an invalid XPath. They now pass any expression beginning with `/`, `./`, `(`, or `*` through verbatim, only prepending an axis to a bare element name.
- **`b.Run` now hints toward `RunAsync` when a script uses a top-level `return`.** `b.Run` evaluates a synchronous expression, so a top-level `return` is an `Illegal return statement` syntax error; the failure message now points you at `b.RunAsync` (which wraps your script in a function body) or an IIFE instead of leaving the raw V8 error.

### Debugging
- **Console errors are replayed at the top of the failure block.** Whenever a spec fails, Biloba now gathers every `console.error`/`console.assert` the page logged during the spec (across all tabs) and attaches them under "Console errors logged before this failure" — the originating error (e.g. the exception behind a React error boundary) is usually the root cause and was otherwise buried in the streamed timeline. No configuration required.

### Docs
- Documented text selection, the `Run` top-level-`return` rule, and the `float64`-for-numbers gotcha (`EvaluateTo`/`Run` JSON-decode numbers, so use `BeNumerically` not `Equal(intLiteral)`).
- `biloba:*` skills: `setup` now hands off loudly to `biloba:write-tests`; `write-tests` leads with a selector RULE, a "common smells" list, and a pocket matcher cheat-sheet; `debug-failures` documents the console-error surfacing; `api`/`write-tests` document the new selection primitives.

## 0.3.1

New performance comparisons with Playwright now online at [biloba-comparison](https://github.com/onsi/biloba-comparison).  tl;dr Biloba is 2.5-3x faster.

### Fixes

- **Realistic-mode clicks now pierce open shadow roots.** The realistic actionability/hittability check verifies the target (or a descendant) is the topmost element at its center point via `elementFromPoint` — but for an element inside an open shadow root `elementFromPoint` retargets to the shadow *host* and `Node.contains` doesn't cross the shadow boundary, so the check called every shadow-DOM element obscured and `b.Realistic().Click()` (and `DblClick`/`RightClick`/`BeClickable`/etc.) timed out. The hit-test now descends through each host's `shadowRoot.elementFromPoint` and walks the flattened (composed) tree to confirm containment across shadow boundaries, matching the fast track's `>>>`-piercing behavior. ([#5](https://github.com/onsi/biloba/issues/5))

## 0.3.0

0.3.0 keeps pushing Biloba toward being best-in-class for AI-driven browser testing, with two headline additions:

- **Semantic locators** — select elements the way a *user* perceives them (by accessible role + name, visible text, or form label) instead of by brittle CSS/XPath structure, with Playwright-style composition.
- **A realistic interaction track** — `b.Realistic()` routes interactions through *real* Chrome DevTools Protocol input (scroll-into-view, occlusion-aware clicks, genuine CSS `:hover`, real drags/wheel/touch) for the handful of specs that need the realism Biloba's fast atomic default trades away.

Plus a fuller interaction vocabulary (double / right / middle-click, tap, drag, wheel) with composable pointer options, network request **abort / modify**, and element-level screenshots.

Here are all the details, as generated by Claude:

---

## Features

### Selecting elements: semantic locators
- **`b.ByRole` / `b.ByText` / `b.ByLabel` and friends.** Select elements the way a user perceives them — by accessible role + name, visible text, or form label. Constructors: `b.ByRole("button").WithName("Save")` (and `.WithNameContains`), `b.ByText(...)`/`b.ByTextContains(...)`, `b.ByLabel(...)`/`b.ByLabelContains(...)`, plus **`b.ByPlaceholder`/`b.ByPlaceholderContains`**, **`b.ByAltText`/`b.ByAltTextContains`**, **`b.ByTitle`/`b.ByTitleContains`**, and **`b.ByTestID(id)`** (matches `data-testid` by default; the attribute is the package var `biloba.TestIDAttribute`). A `Locator` flows through every DOM method and matcher (and realistic mode), built on an in-page ARIA role + accessible-name engine. Coverage is pragmatic (explicit + common implicit roles; the common accessible-name sources — `aria-labelledby`/`aria-label`/`<label>`/`alt`/`placeholder`/`value`/text/`<figcaption>`/`<caption>`/`title`). Reach for these to assert the user-perceivable thing (a free a11y guard) or when a visible label is the natural identifier; CSS targeting stable `#id`/`[data-testid]` hooks stays the recommended default, and XPath is the rare axis/ordinal power tool.
- **Locators compose — filters, combinators, states, ordinals, and shadow piercing.** Refine a role with **`.Level(n)`** (heading level) and the ARIA-state filters **`.Checked()`**/**`.Disabled()`**/**`.Expanded()`**/**`.Pressed()`**/**`.Selected()`**. Filter by content with **`.ContainingText(t)`/`.NotContainingText(t)`** (visible text) and **`.Containing(sel)`/`.NotContaining(sel)`** (has a matching descendant). Combine with **`.And(sel)`/`.Or(sel)`** (set intersection/union), scope with **`.Within(scope)`**, and pick an ordinal with **`.Nth(i)`/`.First()`/`.Last()`**. Every selector-taking method (`Within`/`Containing`/`And`/`Or`/…) accepts **any** selector — CSS, `XPath`, or another `Locator` — so the pathways compose freely: `b.ByRole("button").And(".primary")`, `b.ByRole("listitem").Containing(b.ByText("Delete")).Within("#cart")`. Locators **pierce open shadow roots** automatically, so `b.ByRole(...)`/`b.ByText(...)` find elements inside open custom-element shadow DOM with no `>>>`.

### A second interaction track: realistic mode
- **`b.Realistic()`** returns a view of the tab whose interactions use *real* CDP input instead of Biloba's fast atomic JavaScript simulations. `Click`/`ClickEach` scroll into view, wait for the element to stop moving, move the real pointer (so hover-gated clicks fire), refuse to click through an occluding overlay, translate `>>>` same-origin iframe coordinates, and dispatch a real mouse click; `Hover` activates genuine CSS `:hover`; `SetValue` types text with real keys and toggles checkboxes with real clicks (native radio/`<select>` fall back to the fast JS path); `Type`/`SendKeys` scroll into view before typing. It's opt-in *per spec* — the same tab, just with its interactions routed through CDP — for the handful of smoke tests where the realism Biloba trades away for speed actually matters; the default `b` keeps its fast, atomic behavior. (Realistic interactions cost real round-trips and can reintroduce timing sensitivity — that's the deliberate, quarantined cost.)

### Richer interactions (across both the fast and realistic tracks)
- **Double-click & right-click** — `b.DblClick` and `b.RightClick` (dual immediate/matcher, same visible+enabled checks as `Click`). Fast mode fires synthetic `dblclick` / `contextmenu` events; realistic mode dispatches real CDP double-clicks and right-button clicks (firing Chrome's native context menu).
- **Middle-click** — `b.MiddleClick` (dual immediate/matcher) middle-clicks an element (fast mode fires `mousedown`/`mouseup`/`auxclick`; realistic mode dispatches a real middle-button click).
- **Tap (touch)** — `b.Tap(selector)` (dual immediate/matcher) taps an element. Fast mode dispatches synthetic touch/pointer events (`pointerdown`/`pointerup` + `touchstart`/`touchend`) plus a culminating `click`; realistic mode dispatches a real CDP touch (`touchStart`/`touchEnd`) — genuine trusted touch input.
- **Drag-and-drop** — `b.DragTo(source, target)` drags one element onto another with a pointer-based drag (`pointerdown`/`pointermove`/`pointerup`), driving modern pointer-based DnD libraries (@dnd-kit and friends). Dual immediate/matcher: pass both selectors to act immediately, or pass only the target and poll the source — `Eventually("#card").Should(b.DragTo("#column"))` — so it waits until both endpoints are present before dragging. Realistic mode drives the same drag with real CDP mouse input. It intentionally does **not** drive native HTML5 `draggable` — drop to `chromedp` via `b.Context` for that.
- **Mouse wheel** — `b.ScrollWheel(selector, deltaX, deltaY)` scrolls the wheel over an element (positive deltaY=down, deltaX=right). Immediate-only (no matcher form). Fast mode dispatches a synthetic `wheel` event and then manually scrolls the nearest scrollable ancestor unless a handler called `preventDefault()`; realistic mode dispatches a real CDP wheel event that scrolls via genuine trusted input.
- **Pointer options (offsets & modifiers)** — `Click`, `DblClick`, `RightClick`, `MiddleClick`, and `Tap` accept composable, typed pointer options after the selector (or in place of it, in the matcher form): `b.At(offsetX, offsetY)` targets a point offset from the element's top-left corner (à la Playwright's `position`; for `<canvas>`/map/slider apps), and `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` hold a keyboard modifier down (`Meta` is Command on macOS / Windows key elsewhere). They compose — `b.Click("#canvas", b.At(30, 40), b.Shift())` — and work in the matcher form — `Eventually("#canvas").Should(b.Click(b.At(30, 40), b.Shift()))`. A plain `b.Click(sel)` still calls native `el.click()`; adding any option switches the fast path to a synthetic `mousedown`/`mouseup`/`click` carrying the real `clientX`/`clientY` and modifier flags (a deliberate fidelity-for-control trade). Realistic mode uses real CDP input and honors the options natively. (`Tap` ignores modifiers — they don't apply to touch — but honors `b.At`.)

### Network: abort & modify
- **`b.AbortRequest` / `b.ModifyRequest` / `b.ModifyResponse`** — building on 0.2.0's stub-and-observe, the request handlers now form one ordered, first-match-wins list (per-tab, reset by `Prepare()`). `b.AbortRequest(url)` fails matching requests (the page's fetch rejects). `b.ModifyRequest(url)` returns a chainable builder (`.WithURL/.WithMethod/.WithHeader/.WithBody`) that continues the request to the real network with overrides. `b.ModifyResponse(url)` rewrites the real response coming back — chain `.WithStatus/.WithHeader/.WithBody`, or `.Using(func(biloba.InterceptedResponse) biloba.StubResponse)` to read the real status/headers/body and return a replacement (enables CDP response-stage interception).

### Screenshots
- **Element-level screenshots** — `b.CaptureScreenshotOf(selector)`, `b.CaptureImgcatScreenshotOf(selector)`, and `b.CaptureScreenshotOfToFile(selector, path)` capture just the first element matching any Biloba selector (clipped to its bounding box). Works for elements below the fold (no scroll needed) and same-origin `>>>`-pierced iframe/shadow elements (coordinates translated to the top-level page).

### New matchers
- **`b.BeClickable()`** — visible + enabled + not obscured: a deterministic, atomic occlusion/hittability check (via `elementFromPoint`) that catches an element being covered by an overlay or scrolled out of the viewport (which plain `Click` would silently click through). A cheap way to assert actionability without paying for realistic mode.
- **`b.EachBeVisible()` / `b.EachBeEnabled()` / `b.EachHaveClass(string)`** — `Each*` counterparts to `BeVisible`/`BeEnabled`/`HaveClass` that assert on **every** element matching `selector` (vacuously true when none match), mirroring `EachHaveProperty`/`EachHaveInnerText`.

### Fixes
- **Realistic-mode wheel/scroll input now works to the bottom of the viewport under `HighFidelityHeadless()`.** Full ("new") headless Chrome composites into a small virtual screen (default 800×600) regardless of `--window-size`, and its compositor's trusted-input surface was clamped to that screen — so an element Biloba reported as `inViewport` (against the taller emulated layout viewport) could sit below the real input surface, where trusted CDP wheel/scroll gestures were silently dropped. Biloba now grows the emulated *screen* to match the viewport and re-asserts it after each navigation, keeping the layout viewport and the real compositor input surface in agreement. No effect on the default `chrome-headless-shell` lane or on the fast track.

### Tooling / docs
- **New `biloba:realistic-mode` skill** and refreshed `biloba:*` skills covering the realistic interaction track and the expanded interaction + locator vocabulary.
- `docs/index.md` now presents the **three selection pathways** (CSS as the recommended default, semantic locators, XPath) with guidance on when to reach for each, plus the fast-vs-realistic interaction capability matrix.

## 0.2.0

Biloba's back after a long hiatus!  I (Onsi) am planning on using this thing to drive development of a new complex single page app with Claude.  Development is now focused on making Biloba best in class for AI coding agents - that means:
- speed, determinism, and a fluent DSL that plays nicely with tokens
- improvements to the feedback channel so agents can "see" failures more easily
- closing coverage gaps to reduce the need to drop to raw `chromedp`

All without losing the human-usability side of the equation.

**Claude Code plugin.** Biloba now ships a set of Claude Code skills as a plugin, with the repo doubling as the marketplace (`/plugin marketplace add onsi/biloba` then `/plugin install biloba@biloba`). The `biloba:*` skills cover the mental model, suite setup, the dual immediate/matcher API, the XPath DSL, a full API reference, orienting to an unfamiliar page, and debugging failures — so an agent writing tests against *your* app has Biloba's idioms on hand. (The repo's own `.claude/skills/` remain contributor-facing.)

> ⚠️ **This is a non-backward-compatible release.** Biloba is pre-1.0 and makes no API-stability guarantees. Several existing signatures changed and one default behavior changed. See the [Migration Guide](#migration-guide) below.

Here are all the details, as generated by Claude:

---

## Features

### Feedback channel (so agents can "see" failures)
- **`b.Outline()`** — returns a pruned, indented text snapshot of the DOM (scripts/styles/svg stripped, whitespace collapsed) so an agent can understand *why a selector didn't match* without vision. Attached on failure automatically under CI/agent (see below); force it with `BilobaConfigFailureOutlines()`.
- **Environment-aware failure artifacts** — Biloba now tailors on-failure output to where it runs. An interactive human gets a screenshot (inline where the terminal supports it) and no DOM outline. **Under CI or an AI agent (auto-detected via [`agentdetection`](https://github.com/jehiah/agentdetection) — `CLAUDECODE`, `AI_AGENT`, Cursor, Gemini, Codex, … — plus `CI`), Biloba flips to text-friendly artifacts**: DOM outlines on, inline blobs off, and screenshots written to disk (`./biloba-screenshots` by default, or `BILOBA_SCREENSHOTS_DIR`) so they can be inspected or uploaded as CI artifacts. So an agent/CI run needs **zero configuration**. Explicit `ConnectToChrome` options always win, per knob.
- **`b.A11yOutline()`** — a compact accessibility-tree snapshot (roles/names) built on CDP's `Accessibility.getFullAXTree`; often more useful to a model than raw HTML.
- **Screenshots to files** — `BilobaConfigScreenshotsToDir(dir)` config and `b.CaptureScreenshotToFile(path)` write PNGs to disk and print the path, so an agent can `Read` the image and literally see the page.
- **Portable inline screenshots** — failure/progress screenshots now auto-detect the terminal and emit the best inline-image protocol it supports: **Kitty**, **iTerm2** (`OSC 1337`, also VS Code/WezTerm/Konsole), or **Sixel** (via [`rasterm`](https://github.com/BourgeoisBear/rasterm)). Detection is env-var based with an opt-in live probe (`BILOBA_PROBE_TERMINAL=true`) for Sixel terminals that don't advertise themselves; `BILOBA_INLINE_SCREENSHOTS=iterm|kitty|sixel` forces a protocol and `=none` disables it (so does `BilobaConfigInlineScreenshots(false)`). Stops dumping ~70 KB of base64 noise into terminals that can't render it. issue #3)*

### New coverage (previously required dropping to chromedp)
- **Cookies** — `b.SetCookie(...)`, `b.GetCookies()`, `b.ClearCookies()`, plus chainable matchers `b.HaveCookie(name).WithValue/WithPath/WithDomain/WithSameSite/WithSecure/WithHTTPOnly(...)`, `b.HaveNumCookies(...)`, and `Cookies.Find/Filter` via `b.CookieMatching(...)`.
- **Web storage** — `b.LocalStorage()` / `b.SessionStorage()` returning a typed `*Storage` (`.Set/.Get/.GetAll/.Remove/.Clear/.Length`), plus matchers `b.HaveLocalStorageItem`, `b.HaveSessionStorageItem`, `b.HaveNumLocalStorageItems`, `b.HaveNumSessionStorageItems`.
- **Real keyboard input** — `b.Type(sel, "text")` (dual immediate/matcher) and `b.SendKeys(sel, biloba.Keys.Enter)` with a `biloba.Keys` namespace of named keys (Enter, Tab, Escape, arrows, Home/End/PageUp/PageDown, …).
- **Network stub & observe** — `b.StubRequest(url, StubResponse{Status, Body, Headers})`, request observation via `b.AllRequests()` / `b.RequestMatching(url)` / `b.HaveMadeRequest(url).WithMethod(...)`, and `b.BeNetworkIdle()` for wait-for-idle. Built on the CDP `Fetch`/`Network` domains.
- **File upload** — `b.SetUpload(sel, paths...)` via `DOM.setFileInputFiles`.
- **First-class hover/focus/scroll** — `b.Hover`, `b.Focus`, `b.ScrollIntoView` (all dual immediate/matcher).
- **iframe + Shadow-DOM piercing** — selectors can now cross same-origin iframe and shadow boundaries via the `>>>` combinator.

### Async
- **`b.RunAsync` / `b.RunErrAsync`** — `await`/Promise support in browser-side JS (wraps in an async IIFE and uses CDP `awaitPromise:true`).

### New matchers & selector sugar
- **`b.HaveText(...)`** — whitespace-normalized text match (trims + collapses), avoiding spurious failures from templating whitespace.
- **`b.HaveAttribute(name, expected...)`** — assert on HTML attributes (distinct from DOM properties).
- **`b.BeChecked()`**, **`b.BeFocused()`** — sugar for common assertions.
- **`b.HaveComputedStyle(prop, expected)`** — assert on `getComputedStyle` values.
- **`b.HaveURL(...)`** / **`b.HaveTitle(...)`** — tab matchers for `Eventually(b).Should(...)`.
- **`b.WithText("Submit")`** / **`b.WithTextContains("Sav")`** — top-level text-selector shortcuts over `b.XPath().WithText(...)`.

### Chrome lifecycle & config
- **`chrome-headless-shell` is now the default** headless mode (the new full `--headless` is ~6.6× slower per CDP op and serializes multi-window work, collapsing Biloba's parallelism). New opt-ins: `HighFidelityHeadless()` (use full headless), `AutoInstallHeadlessShell()`, `HeadlessShellPath(path)`.
- **`StartingWindowSize(w, h)`** and **`ChromeFlags(...chromedp.ExecAllocatorOption)`** spin-up options.
- **`b.Prepare()` now clears cookies and web storage** in addition to closing non-root tabs — for true inter-spec isolation.

### Tooling / docs
- New skills for Claude.  Install with:
```
/plugin marketplace add onsi/biloba
/plugin install biloba@biloba
```
- Expanded `docs/index.md` with details for all the new stuff (storage, keyboard, network, upload, shadow, iframe, outline, interactions)

---

## Migration Guide

This release changes a handful of **existing** signatures and one default. New-in-this-release APIs are listed above and need no migration.

### 1. `SpinUpChrome` no longer takes raw chromedp options

`SpinUpChrome` now takes Biloba `SpinUpOption`s instead of `chromedp.ExecAllocatorOption`s. Wrap raw chromedp options in `ChromeFlags(...)`.

```go
// Before
SpinUpChrome(GinkgoT(), chromedp.WindowSize(1024, 768), chromedp.Flag("hide-scrollbars", true))

// After
SpinUpChrome(GinkgoT(), biloba.ChromeFlags(chromedp.WindowSize(1024, 768), chromedp.Flag("hide-scrollbars", true)))
// (or use the new StartingWindowSize / HighFidelityHeadless options directly)
```

### 2. Default headless changed → `chrome-headless-shell`

Biloba now drives `chrome-headless-shell` by default rather than Chrome's full `--headless`. This is faster and restores parallel suite performance, but the shell binary must be available.

- To have Biloba fetch it for you: `SpinUpChrome(GinkgoT(), biloba.AutoInstallHeadlessShell())`.
- To point at an existing binary: `biloba.HeadlessShellPath("/path/to/chrome-headless-shell")`.
- To keep the old behavior (full headless Chrome): `biloba.HighFidelityHeadless()`.

### 3. Tab matchers/filters → chainable query builder

`HaveSpawnedTab` / `HaveTab` no longer take a `TabFilter`; the `TabWith*` filter constructors are gone. Use the chainable builder returned by `HaveSpawnedTab()` / `HaveTab()` / `TabMatching()`.

```go
// Before
Eventually(b).Should(b.HaveSpawnedTab(b.TabWithURL("/foo")))
Eventually(b).Should(b.HaveTab(b.TabWithTitle("Foo")))
b.AllSpawnedTabs().Find(b.TabWithDOMElement("#x"))

// After
Eventually(b).Should(b.HaveSpawnedTab().WithURL("/foo"))
Eventually(b).Should(b.HaveTab().WithTitle("Foo"))
b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement("#x"))
```

Builder refinements: `.WithURL(...)`, `.WithTitle(...)`, `.WithDOMElement(...)`.

### 4. Download matchers/filters → chainable query builder

`HaveCompleteDownload(DownloadFilter)` and the `DownloadWith*` filter constructors are gone, replaced by `HaveDownloaded(...)` / `DownloadMatching(...)`.

```go
// Before
Eventually(b).Should(b.HaveCompleteDownload(b.DownloadWithFilename("report.csv")))
b.AllDownloads().Find(b.DownloadWithURL("/report"))

// After
Eventually(b).Should(b.HaveDownloaded("report.csv"))               // filename is the positional arg
b.AllDownloads().Find(b.DownloadMatching().WithURL("/report"))
```

Builder refinements: `.WithURL(...)`, `.WithContent(...)` (and the positional filename arg on `HaveDownloaded(...)` / `DownloadMatching(...)`).

### 5. `Tabs.Find` / `Tabs.Filter` / `Downloads.Find` / `Downloads.Filter` signatures

These now take the new `*TabQuery` / `*DownloadQuery` builders instead of the old `TabFilter` / `DownloadFilter` func types — see #3 and #4 for the replacement call sites.

### 6. Boolean `BilobaConfig` options renamed and made variadic

The boolean `ConnectToChrome` options now share one positive-sense, variadic shape: call with no argument for `true`, or pass `false` to disable.

```go
// Before
biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigEnableDebugLogging())
biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigDisableFailureScreenshots())
biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigDisableProgressReportScreenshots())

// After
biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigDebugLogging())
biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigFailureScreenshots(false))
biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigProgressReportScreenshots(false))
```

The two artifact options added during 0.2.0 development follow the same shape: `BilobaConfigFailureOutlines(...bool)` and `BilobaConfigInlineScreenshots(...bool)` (the latter replaces the never-released `BilobaConfigDisableInlineScreenshots`). The inline-protocol environment variable is now `BILOBA_INLINE_SCREENSHOTS=iterm|kitty|sixel|none` (was `BILOBA_IMGCAT` / `BILOBA_NO_IMGCAT`).

---

## 0.1.6

### Fixes
- catch edge case where the _biloba object isn't available because the browser is in the middle of a redirect [d9df233]

### Maintenance
- bump ginkgo [09da081]

## 0.1.5

### Fixes
- Correctly escape quote characters when constructing XPath queries [7ef2785]

## 0.1.4

### Features
- emit failure message when running with BILOBA_INTERACTIVE=true [777f184]

## 0.1.3

### Features
- add ability to specify a default screnshot size for autogenerated screenshots [7670a24]

## 0.1.2

### Maintenance
- bump ginkgo and gomega [37c6e75]

## 0.1.1

### Fixes
- add focus/blur events when setting value [f8963b6]

### Maintenance
- Minor typos found when learning about awesome Biloba and chromedp [47ef44f]

## 0.1.0

- First release!
