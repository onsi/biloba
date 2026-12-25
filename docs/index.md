---
layout: default
title: Biloba
---
{% raw  %}
![Biloba](./images/biloba.png)
<div class="image-attribution">Ginkgo Tree Graphics Designed By 可行 From <a href="https://lovepik.com/image-401791345/ginkgo-branches-in-autumn.html">LovePik.com</a></div>

This page documents Biloba's Go client for Ginkgo and Gomega. Using TypeScript and Vitest? See [Biloba for Vitest](./vitest.html).

<blockquote>
"Automated browser testing is slow and flaky"
<div class="attribution">- every developer, ever</div>
</blockquote>

Biloba builds on top of [chromedp](https://github.com/chromedp/chromedp) to bring stable, performant, automated browser testing to Ginkgo. It embraces three principles:
  - Performance via parallelization
  - Stability via pragmatism
  - Conciseness via Ginkgo and Gomega

We'll unpack these throughout this document - which is intended as a supplement to the API-level [godocs](https://pkg.go.dev/github.com/onsi/biloba) to give you a mental model for Biloba.

## Getting Started

### Support Policy

Biloba is currently under development.  Until a v1.0 release is made there are no guarantees about the stability of its public API.

### Bootstrapping Biloba

Biloba runs on macOS, Linux, and Windows, and requires you use the latest versions of Ginkgo v2 and Gomega to build your test suite.  You can add Biloba to a project via:

```bash
go get github.com/onsi/biloba
```

and then create a new automated browser testing suite like this:

```bash
mkdir browser
cd browser
ginkgo bootstrap
```

(of course, you can pick any name you want).  This will generate a new Ginkgo bootstrap file called `browser_suite_test.go`. Open it and incorporate Biloba like so:

```go
package browser_test

import (
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
    "github.com/onsi/biloba"
)

func TestBrowser(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Browser Suite")
}

var b *biloba.Biloba

var _ = SynchronizedBeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT())
}, func() {
	b = biloba.ConnectToChrome(GinkgoT())
})

var _ = BeforeEach(func() {
	b.Prepare()
}, OncePerOrdered)
```

Someday, when Biloba hits 1.0, `ginkgo bootstrap` will be updated to support generating this boiler plate for you.  For now you'll have to copy and paste it.

We're now ready to write some tests.  Here's an example test that visits Ginkgo's GitHub page and confirms the doc link takes us to Ginkgo's documentation page:

```go
var _ = Describe("The Ginkgo GitHub page", func() {
	BeforeEach(func() {
		b.Navigate("https://github.com/onsi/ginkgo")
		Eventually("#readme").Should(b.Exist())
	})

	It("should have a link to the docs", func() {
		b.Click(b.XPath("a").WithText("Ginkgo Docs"))
		Eventually(b.XPath("h2").WithTextContains("Getting Started")).Should(b.BeVisible())
		Ω(b.GetLocation()).Should(Equal("https://onsi.github.io/ginkgo/"))
	})
})
```

If we run the suite via `ginkgo` we'll see a little green dot: the test passes!

> "There's a lot going on here!"

Let's break it down briefly.  In the bootstrap file we declare a single shared `*Biloba` variable:

```go
var b *Biloba
```

this will be the entrypoint to Biloba for all our specs.  Unlike Ginkgo and Gomega there is no need to `. import` Biloba - most of what we'll in order to drive the browser and write specs lives on `b`.

Speaking of browsers.  We initialize `b` first by spinning up chrome:

```go
biloba.SpinUpChrome(GinkgoT())
```

and then connecting to it:

```go
b = biloba.ConnectToChrome(GinkgoT())
```

> "But wait, where is all the error handling?"

...there isn't any.  Or, more correctly, it's all happening for you.  In both of these statements, `GinkgoT()` serves as the connection point between Biloba and Ginkgo.  If an error occurs when spinning up or connecting to Chrome, Biloba will tell Ginkgo... and fail the test suite.

> "Why are 'spinning up Chrome' and 'connecting to Chrome' separate commands?"

Good question, we'll dig into that in the [Performance and Stability](#performance-and-stability) section below.

After setting up our `b` instance of Biloba we have one last piece of boilerplate to go:

```go
var _ = BeforeEach(func() {
	b.Prepare()
}, OncePerOrdered)
```

`b.Prepare()` instructs Biloba to get ready for the next test.  This closes all the browser tabs (but one - more on that below), cleans up some internal state, and registers some Ginkgo hooks to get Biloba ready for the next spec.  We use the `OncePerOrdered` decorator to make sure that Biloba doesn't clean up between each `It` in an [`Ordered` Ginkgo container](https://onsi.github.io/ginkgo/#setup-around-ordered-containers-the-onceperordered-decorator).

Several Biloba methods undo themselves when the spec ends - `b.SetWindowSize`, the emulation methods, `b.InstallClock`, and others - by registering a Ginkgo `DeferCleanup`.  Ginkgo takes no `DeferCleanup` in a cleanup, reporting or `DeferOnFailure` node.  A method called there leaves its cleanup to the next `b.Prepare()` instead, or to the end of the suite when no `b.Prepare()` follows.  What that cleanup puts back is what the spec started with, whatever a cleanup of the spec's own changed it to since.

With the boilerplate out of the way we can now write some specs.  For our `"The Ginkgo Github Page"` specs we start by navigating to Ginkgo's GitHub page and waiting for the DOM to render:

```go
BeforeEach(func() {
    b.Navigate("https://github.com/onsi/ginkgo")
    Eventually("#readme").Should(b.BeVisible())
})
```

here `b.Navigate` tells Chrome to go to `https://github.com/onsi/ginkgo`.  Biloba will also assert that the navigation succeeded (status code 200).  But navigation is not quite enough to ensure the page is ready to test against.  For that we wait for a DOM element to appear (in this case, the DOM element matching the query selector `#readme`):

```go
Eventually("#readme").Should(b.Exist())
```

`b.Exist()` is a Gomega matcher that takes a selector (in this case `"#readme"`) and asserts that it exists.  We use `Eventually` to poll the browser until the assertion succeeds.  Once it does we know the page is ready and our test can run:

```go
It("should have a link to the docs", func() {
    b.Click(b.XPath("a").WithText("Ginkgo Docs"))
    Eventually(b.XPath("h2").WithTextContains("Getting Started")).Should(b.BeVisible())
    Ω(b.GetLocation()).Should(Equal("https://onsi.github.io/ginkgo/"))
})
```
here we find and click on the anchor tag containing the text `Ginkgo Docs`.  This will eventually take us to `https://onsi.github.io/ginkgo/` where we should eventually see an `h2` tag with text containing `Getting Started`.  Notice the order: we wait on the **DOM** to prove the navigation landed, and only then read the tab's url with `b.GetLocation()`.  That's the sturdier habit - more on it in [Navigation](#navigation).

> "`b.XPath(...)`?"

Yep.  Biloba supports both css queries (provided as raw strings) like `#readme` and `XPath` queries provided via `b.XPath()` and while you can write out `b.XPath("//h2[contains(text(), 'Getting Started')]")`, Biloba provides a mini-DSL to construct such XPath queries for you.

> "Cute.  What else can Biloba do?  Whet my appetite!"

Here's a partial list:
- Create and manage multiple tabs
- Run and assert on arbitrary javascript
- Fill out forms
- Handle uploads, downloads and dialog boxes
- Set and get cookies and local storage
- Forward all `console.log`s to the `GinkgoWriter`
- Automatically emit inline screenshots (or DOM outlines when an agent is running the tests) to the terminal when a test fails...
- ...or whenever a [Ginkgo Progress Report](https://onsi.github.io/ginkgo/#getting-visibility-into-long-running-specs) is generated
- Run your specs in parallel with `ginkgo -p`

> "But you're obviously missing X, Y, and Z!"

Biloba is maturing fast.  Send in a PR!  Or, if you prefer, just use [`chromedp`](https://github.com/chromedp/chromedp) directly to accomplish what you need.  Or drop down all the way to [`cdproto`](https://pkg.go.dev/github.com/chromedp/cdproto) to use the [Chrome DevTools Protocol](https://chromedevtools.github.io/devtools-protocol/) directly.   Every Biloba tab exposes its `chromedp` context via `b.Context` - so you can mix and match as needed.

> Why should I use this thing when far more mature tools like [Playwright](https://playwright.dev), [puppeteer](https://pptr.dev), [selenium](https://www.selenium.dev), and [capybara](https://github.com/teamcapybara/capybara) exist?"

If you're building something out in Go, using an LLM agent, happen to know and like Ginkgo, and/or want to experiment with a shiny new toy that's aiming to deliver performant non-flakey automated browser tests... Give Biloba a try - and start opening issues and sending in PRs!

> "Who even writes code these days?  Don't the LLMs do it all for you?"

Sure.  And LLMs do best when they have a solid deterministic non-flaky *fast* feedback loop.  Biloba is blazing fast and its DSL is designed to work well with AI toolchains like Claude Code.  It's under active development and use and is being oriented towards enabling both human and agent workflows.

### Performance and Stability

Biloba has a few tricks up its sleeve to make it easy to write browser-based tests that are performant and stable.

They get each spec off to a good start.  For keeping a whole suite fast and stable as it grows, see [Nurturing Maintainable Suites](#nurturing-maintainable-suites) at the end of these docs.  It covers flake hunts, which measure how often each spec fails, and keeping a performance record so you notice when the suite slows down.

#### Parallelization: How Biloba Manages Browsers and Tabs

First up - Biloba embraces parallelization, and leverages Ginkgo's multi-process parallelization and Chrome's per-tab isolation to minimize the risk of your parallel specs stepping on each other's toes.

A standard Biloba-flavored Ginkgo bootstrap file will spin up Chrome and connect to it in a [`SynchronizedBeforeSuite`](https://onsi.github.io/ginkgo/#parallel-suite-setup-and-cleanup-synchronizedbeforesuite-and-synchronizedaftersuite) like so:

```go
var _ = SynchronizedBeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT())
}, func() {
	b = biloba.ConnectToChrome(GinkgoT())
})
```

When running in parallel Ginkgo spins up multiple processes.  The **First Process** is special and is tasked with setting up and tearing down singleton resources.  It will run `biloba.SpinUpChrome` to automatically download (if necessary) and spin up a Chrome process (all using `chromedp` under the hood).  Once this is done all processes connect to that Chrome process and each process creates a new tab.  That tab is represented by `b`: an instance of Biloba that we call the **Root Tab**.  If we're running with 4 parallel processes we end up with one chrome process and 4 separate Root Tabs, each represented by `b` in its own Ginkgo process.  (A run with many more processes gets a few Chromes, each shared by several processes - see [Running Several Chrome Instances](#running-several-chrome-instances).)

This has several benefits - starting several browsers is slow and resource intensive.  Opening up several tabs is not.  And we can rely on Chrome's per-tab isolation to ensure that our tests do not cross-pollute one another.

And while Chrome tabs are fast and lightweight...nit turns out that creating a new tab brings an overhead over reusing an existing tab.  And so, rather than create a new tab for _every_ spec - Biloba prefers to reuse the same Root Tab - `b` - between specs.  To do this successfully we need to do some cleanup before each spec and that's where this bit of boilerplate comes in:

```go
var _ = BeforeEach(func() {
	b.Prepare()
}, OncePerOrdered)
```

This allows Biloba to clean up the Root Tab between each spec.  It does this by clearing out some internal state, closing any other tabs that may have been opened during the last spec, and navigating the Root tab to `about:blank`.

So... Biloba's Root Tab is special: it can't be closed and is intended to be reused between specs.  You can, of course, create new tabs:

```go
tab := b.NewTab()
```

here `tab` is just another `Biloba` instance - however it points to a fresh, isolated, Chrome tab.  `b` and `tab` now represent separate tab universes - whatever you do in `b` won't affect `tab` and vice versa.  This can be useful for testing flows that require multiple tabs (e.g. a comment posted by a user in one tab should eventually appear to a viewer monitoring a different tab).  Unlike `b` - however - Biloba will close `tab` when `b.Prepare()` is called to prepare for the next spec.

This clearing-of-the-decks between specs allows Biloba to naturally conform to Ginkgo's principle of [Spec Independence](https://onsi.github.io/ginkgo/#mental-model-ginkgo-assumes-specs-are-independent): individual specs are completely independent of one-another and so can be run in any order... even in parallel.  And that is the key to Biloba's performance.  By adhering to [established patterns](https://onsi.github.io/ginkgo/#patterns-for-parallel-integration-specs) a well-written Biloba suite can see substantial performance gains by simply running in parallel with `ginkgo -p`  

Consider Biloba's own test suite: at the time of writing it consists of 185 specs.  These take about 10 seconds to run in series on an M1 Max Macbook Pro.  But only about 2 seconds when run with `ginkgo -p`!  We get performance from parallelization and careful resource reuse; and stability from Chrome's per-tab isolation.

#### Serve your app from a stable origin

Biloba's performance story is reuse across specs - a shared Chrome, one reused Root Tab.  There's one more thing worth reusing that isn't Biloba's to reuse for you: **the origin your app is served from.**

The Go reflex is one `httptest.NewServer` per spec.  That hands every spec its own server on an ephemeral port, so **every spec serves the app from a new origin and every asset URL changes** - and the renderer starts cold on each navigation.

The cost is measurable.  On one real suite serving a 1.67 MB bundle: **~31ms of extra renderer work on every `b.Navigate`**, and about **20 seconds off a 1,558-spec `--procs=6` run** once the origin stopped changing.  Note what it *isn't*: turning the HTTP cache off on a stable origin costs nothing, so this is not about re-fetching bytes - the recovered time lands in *script* time.  A suite serving a few kilobytes of static fixtures has far less script work to redo and will see far less; a suite serving a real application bundle should measure its own.

The good news is that you give up nothing to get it.  A brand-new server, with brand-new state and a brand-new on-disk fixture, bound to the **same port**, is exactly as fast as re-navigating the warm one.  Nothing but the origin has to be shared, so per-spec isolation is not the thing you're trading.

The way to get a stable origin is the same pattern Ginkgo uses for [any per-process resource](https://onsi.github.io/ginkgo/#patterns-for-parallel-integration-specs): a shared baseline offset by the process index, rather than an ephemeral port.

```go
port := 4000 + GinkgoParallelProcess()   // 4001, 4002, 4003, ... one per process shard
```

[`GinkgoParallelProcess()`](https://onsi.github.io/ginkgo/#parallel-suite-setup-and-cleanup-synchronizedbeforesuite-and-synchronizedaftersuite) returns a stable 1-based index for the running process, so each shard gets its own port and no two collide - and the port is the same on every run, which makes a served URL something you can open in a browser while debugging.  `httptest.NewServer` picks a random port instead, which is the thing you're moving away from; bind your own listener and hand it over:

```go
l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
Expect(err).NotTo(HaveOccurred())
server := httptest.NewUnstartedServer(handler)
server.Listener.Close()
server.Listener = l
server.Start()
```

From there, two shapes.  They are different trades rather than better and worse, so pick deliberately:

- **Keep one server up per parallel process and reset its state between specs.**  Start it in `SynchronizedBeforeSuite`'s second function, tear it down with `DeferCleanup`, and clear whatever per-spec state it holds in a `BeforeEach`.  This suits a server whose state is a thing you can hand back - an in-memory store, a stub registry, a seeded fixture set.  Biloba's own suite runs one fixture server per process; its fixtures are static files, so there is nothing to reset at all.
- **Bounce the server between specs, over the same port.**  A fresh server per spec, which suits a server whose per-spec isolation *is* a resource it holds open for its lifetime - a `GinkgoT().TempDir()` it opens a store in, say, where "reset the state" would mean re-pointing a live server at a new root.  It also buys you something the first shape can't: restarting a server over the *same* backing directory is how you prove durability, by making the new process re-read from disk what the old one wrote.

Either way the origin stays put, which is the part that matters here.

> **If you pin a port, give each spec's HTTP client its own transport.**  A zero-value `http.Client` uses `http.DefaultTransport`, whose connection pool is process-global and keyed on `host:port`.  Reuse a port and a spec's first request can be handed a keep-alive socket to the *previous* spec's already-closed server.  It surfaces as an `EOF` out of a `BeforeEach`, pointing at nothing.  Give each fixture its own `&http.Transport{}` and call `CloseIdleConnections()` on teardown.  On the suite that hit it, that is the difference between one fire in nine full-suite runs and none in sixty - so the trap is real and the fix is enough.  It belongs to the pinned-port shape alone: a server that stays up for the whole process never has a dead socket to hand out.

#### Pragmatism: How Biloba Interacts with the DOM

There's an additional approach Biloba takes to optimize for stability and performance.  When it comes to interacting with the DOM, Biloba favors pragmatism over realism.  

> Huh?

Let's explain by way of example.  This is a sketch of how Puppeteer and chromedp (inspired by Puppeteer) click on an element - each step here is (typically) at least one roundtrip between the test suite and chrome:

1. Query the document for a DOM element matching the selector passed to `click`
2. Scroll the element into view
3. Compute the `(x,y)` centroid of the element in page coordinates
4. Tell the page to click on `(x,y)`

There are **several** benefits to this approach:  First and foremost, this is a a _realistic_ emulation of how human users will interact with the site under test.  They will scroll to the element to bring it to view, the will position the cursor over the element, and then they will click.  This can help catch all manner of accidental bugs: perhaps a transparent element is masking the element in question, absorbing the click - if so the test will fail.  Moreover, by scrolling and clicking Puppeteer/chromedp can more literally show you what's going on when running in non-headless mode: the page scrolls, the element is clicked.

But.  All this realism comes at a cost.  One is performance - there are several steps at play here; each a separate roundtrip to chrome that may be invoking javascript or calling the DevTools protocol.  Of course, any single click will be fast enough - but this overhead will start to add up as the test suite grows.

> Whatever.  Computers are plenty fast - so the performance concerns here are relatively minor.

True.  But it's the potential stability issues that raise deeper concerns.  Each step during the `click` event is an asynchronous call to Chrome and so the entire click event does not constitute a single atomic unit - all sorts of stuff can happen between those individual steps.  That DOM element you found during your query?  Well, by the time you're scrolling it into view... it's gone, perhaps because [React](https://reactjs.org) or [Mithril](https://mithril.js.org) or what-have-you was performing an asynchronous redraw.  Sure, the _selector_ would still return a valid element.  But the concrete, specific, element identified by it the first time around is no longer present.  Fail.

Or, perhaps you've computed the `(x,y)` centroid and are about to click on the element when some image download/ajax request/what-have-you completes and causes the page to reflow.  The element moves.  The click misses, perhaps hitting some other DOM element, leading to a fairly difficult to debug Heisenbug.

> But surely that would happen so rarely.

Exactly.  That's why it's a _flakey_ testing bug.

None of this is intended to throw shade at how these frameworks have implemented these actions.  The positive benefits to this approach are clear and there is a whole class of bugs/regressions that approaches like this can catch.  But the cost is real.  Every now and then, in a complex-enough web app, Something Will Go Wrong™.

Biloba takes a different, more pragmatic, approach.  Here's how Biloba implements click:

1. Invoke `window['_biloba'].click(selector)`

that's it.

> Wat

Biloba hands Chrome a piece of javascript once per tab, to run at the start of every document that tab creates - so a global `_biloba` object is on `window` before any of the page's own scripts run.  Chrome maintains that, rather than Biloba noticing after each navigation that the object is gone and putting it back; a page that navigates itself mid-command can't leave a command looking at a document that never had it.  It also means a navigation, or the `Prepare` between specs, doesn't cost a second copy of the script being sent to the page.

That covers the tab's child frames as well as its main document.  A tab only ever *uses* the main frame's copy, reaching into a same-origin child frame from there; a [frame handle](#working-with-cross-origin-iframes) uses the copy in its own frame's document (and installs one if Chrome didn't).  Whether Chrome even puts one there depends on the build: `chrome-headless-shell` injects into an opaque origin, full headless Chrome doesn't.  Neither is worth doing anything about; it's noted because "every document" is otherwise easy to read as a promise about frames.

This object provides simple Javascript simulations for a bunch of common actions.  The `click` function does the following:

- Find the element matching `selector`
- Validate that it is visible
- Validate that it is not disabled
- Click on it via Javascripts `element.Click()`

All of these steps happen synchronously, and atomically, in the browser.  And the implementation of each step is simple and pragmatic.  The visibility check simply asserts the element is rendered - it has a non-zero `offsetWidth` or `offsetHeight`, or an `offsetParent` - and there's no scrolling or confirming that it isn't hidden behind some other element.  The interactibility check simply asserts that the element isn't disabled, either by its own `disabled` attribute or by a `<fieldset disabled>` around it.

The result is a fast _simulation_ of a click event that - because of its simplicity (this is not a real user click) and atomicity (nothing asynchronous is going to happen in between each substep because Javascript is single-threaded) - is far less likely to be slow or flakey.

> But that isn't a real user click!  How is this not cheating?

Perhaps "pragmatic" is a better word than "cheating."  Biloba favors pragmatic good-enough simulation over realism.  The higher-level value at play here is prioritizing testing program _logic and behavior_ over precisely validating the correctness of user interactions.  This also happens to lead to faster, less flakey, tests: a virtuous cycle that promotes more logic and behavior testing and less fear and frustration about flakes.

Of course, Biloba's approach and Puppeteer/chromedp's approaches are not mutually exclusive.  You can trivially drop down to chromedp's `Click` implementation... and you may _want_ to do so for a few specs to guard against the kinds of bugs that Biloba's approach might miss ("user failed to click on the element because your CSS media query is borked and prevents it from scrolling into view").  In this way Biloba gives you a bit more choice: you can focus on fast, stable, simulated-testing by default, but then intentionally drop down to perform some sanity user-interaction testing as needed.

This philosophy applies to most of Biloba's DOM interactions: Biloba doesn't type individual characters into input fields.  It simply sets `value` on the associated DOM element and then triggers the relevant Javascript events.  It doesn't scroll to elements and inspect them to tell you they are visible and not occluded.  It simply measures their size to make sure they have a non-zero area.

> OK, cool.  But what if I really need more realistic interactions?  Is Biloba out?

Not at all - you actually get to **choose**.  Biloba defaults to the fast, pragmatic, atomic path described above (and that's what you want for the overwhelming bulk of your specs).  But at any point you can generate a *realistic view* into your tab with `b.Realistic()`: a lightweight handle whose interactions run through **real Chrome DevTools Protocol input** instead of the synchronous Javascript simulations.  In that mode a click scrolls the element into view, waits for it to stop moving, refuses to click through an occluding overlay, moves the real pointer (so hover-gated clicks fire and CSS `:hover` activates), and dispatches a real mouse event.

It's opt-in *per spec*, so the realism (and the cost and timing-sensitivity that come with it) becomes a tool you get to choose how to deploy.  See [Realistic Interactions](#realistic-interactions) for more details.

#### Headless Fidelity: `chrome-headless-shell` by default

The same "pragmatic simulation over slow, flakey exactness" philosophy drives which _browser_ Biloba runs by default.

Chrome ships two headless implementations:

- **`chrome-headless-shell`** - the original, lightweight headless build (a thin wrapper around Chromium's `//content` module).  It's fast, has minimal dependencies, and - crucially - lets one Chrome process drive many isolated browser contexts _concurrently_.
- **"new" headless** (the default meaning of `--headless` in modern Chrome) - the _full, real_ Chrome browser running without a visible window.  It's higher fidelity (pixel-accurate compositing, extensions, the works) but markedly slower per operation, and its real windowing model serializes work on the browser's UI thread - so parallel Ginkgo processes sharing a browser stop scaling.

For automated _logic and behavior_ testing - Biloba's whole reason for being - the lightweight shell is the right tool: in Biloba's own suite it is roughly **an order of magnitude faster** and restores the across-process parallelism that makes a Biloba suite fly.  So, **by default, `SpinUpChrome` drives `chrome-headless-shell`.**  This is the browser-level expression of the same trade Biloba makes everywhere: favor fast, stable, good-enough simulation, and let you opt into realism when you actually need it.

When you _do_ need full-browser realism (precise rendering, a specific Chrome feature, extension testing), opt in:

```go
biloba.SpinUpChrome(GinkgoT(), biloba.HighFidelityHeadless())
```

This runs the full "new" headless Chrome (and Biloba transparently applies the window/viewport workarounds it needs).  You can mix philosophies just like with DOM interactions: keep the bulk of your suite fast on the shell, and run a focused, higher-fidelity suite where it earns its keep.

Biloba looks for the full Chrome in this order:

1. the `BILOBA_CHROME` environment variable: a path to a Chrome or Chromium binary (a bare name is not looked up on your `PATH`), ignored if it doesn't name an existing file, just like `BILOBA_CHROME_HEADLESS_SHELL`,
2. the usual install locations and `PATH` names for your OS (`/Applications/Chromium.app` or `/Applications/Google Chrome.app` on macOS; `google-chrome`, `chromium` and friends on Linux; `chrome.exe` and `msedge.exe` on Windows).

A `chromedp.ExecPath(...)` passed through `biloba.ChromeFlags` still takes precedence.  If none of these turn up a Chrome, `SpinUpChrome` prints a hint naming `BILOBA_CHROME` and leaves the search to chromedp.  The TypeScript client's `mode: "headless"` and `mode: "headful"` use the same search, so both clients launch the same binary.

##### Getting the `chrome-headless-shell` binary

`chrome-headless-shell` is distributed as a standalone binary (via [Chrome for Testing](https://developer.chrome.com/blog/chrome-for-testing)), separate from your regular Chrome install.  Biloba looks for it in this order:

1. an explicit path you provide via `biloba.HeadlessShellPath("/path/to/chrome-headless-shell")`,
2. the `BILOBA_CHROME_HEADLESS_SHELL` environment variable,
3. your `PATH`,
4. the standard download caches (`@puppeteer/browsers` and Biloba's own cache).

If none of those turn it up, Biloba **fails fast with instructions** rather than silently downloading anything (handy for locked-down CI).  The quickest way to install it:

```bash
npx @puppeteer/browsers install chrome-headless-shell@stable
```

Prefer zero-config?  Have Biloba download and cache the binary itself the first time it's needed:

```go
biloba.SpinUpChrome(GinkgoT(), biloba.AutoInstallHeadlessShell())
```

`AutoInstallHeadlessShell` fetches the current Stable `chrome-headless-shell` from Chrome for Testing into Biloba's cache.  It's opt-in precisely because "a test run quietly reaching out to the network" should be a choice you make, not a surprise.

##### Running Chrome without its sandbox on Linux CI

Ubuntu 23.10 and later - including GitHub's `ubuntu-latest` runner - restrict unprivileged user namespaces via AppArmor for any binary that ships no AppArmor profile.  `chrome-headless-shell`, pulled into a cache directory, is one of those binaries, and without the namespaces its own sandbox needs it fails to start with "No usable sandbox".  Chrome run as root has the same problem: its sandbox refuses to start at all unless you pass `--no-sandbox`.

`SpinUpChrome` handles both cases for you.  On Linux, in a headless mode (the default `chrome-headless-shell`, or `HighFidelityHeadless`), it adds `--no-sandbox` automatically when the process is running as root, or when the kernel reports AppArmor is restricting unprivileged user namespaces.  Headful Chrome is left alone either way - `--no-sandbox` shows an "unsupported command-line flag" infobar there, which changes the viewport - and so is every other OS.  This is why Biloba's own CI no longer needs `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0` in every job; a couple of jobs still set it deliberately, to keep exercising Chrome with its sandbox intact.

If you need to override the automatic behavior, pass `biloba.ChromeSandbox`:

```go
biloba.SpinUpChrome(GinkgoT(), biloba.ChromeSandbox(true))  // never add --no-sandbox, even as root
biloba.SpinUpChrome(GinkgoT(), biloba.ChromeSandbox(false)) // always add --no-sandbox
```

Attaching to an already-running Chrome (a shared browser, or a WebSocket URL) launches nothing, so none of this applies - there's no process to add a flag to.

##### WebGL in headless Chrome

From Chrome 159 a headless Chrome with no GPU no longer falls back to a software renderer for WebGL on its own: `getContext('webgl')` returns `null` ("Could not create a WebGL context, VENDOR = 0xffff, DEVICE = 0xffff") unless Chrome is started with `--enable-unsafe-swiftshader`.  So in both headless modes - the default `chrome-headless-shell` and `HighFidelityHeadless` - `SpinUpChrome` passes that flag by default, and WebGL renders through [SwiftShader](https://github.com/google/swiftshader), a CPU implementation of the graphics APIs.  Headful Chrome (`BILOBA_INTERACTIVE`) is left alone: it has a display and a real GPU.

Windows is different: Direct3D 11 comes with a software renderer of its own, WARP, and Chrome uses it when it has neither a GPU nor SwiftShader.  So on Windows a headless Chrome without the flag still has WebGL, and names its renderer `Microsoft Basic Render Driver`.  Biloba passes the flag there too, so WebGL renders in SwiftShader on every platform.

Chrome calls the flag "unsafe" because SwiftShader's JIT compiler is an attack surface for a hostile page.  A test browser that loads only your own suite's pages does not face that, which is why Biloba turns it on.  If your suite does load content you don't control, or you would rather have no WebGL than software WebGL (which on Windows this does not get you), turn it off with `ChromeSwiftShader`:

```go
biloba.SpinUpChrome(GinkgoT(), biloba.ChromeSwiftShader(false)) // never pass --enable-unsafe-swiftshader
biloba.SpinUpChrome(GinkgoT(), biloba.ChromeSwiftShader(true))  // always pass it, headful included
```

`ChromeFlags(chromedp.Flag("enable-unsafe-swiftshader", false))` also turns it off - a flag set to `false` is removed - and wins over `ChromeSwiftShader(true)`.

SwiftShader is a software renderer, so what it draws is stable from run to run on one machine and Chrome build, and far more portable than GPU output, which differs by GPU and driver - though it can still differ across CPU architectures and Chrome builds.  It is slow for heavy scenes.  The TypeScript client has the same default and an option for the same switch, described in [Biloba for Vitest](./vitest.html).

`SpinUpChrome` also says which browser it picked, once per run: the line is a Ginkgo report entry that is always shown, without `-v`, in the output of the `SynchronizedBeforeSuite` that launches Chrome, serial or parallel.  Every failure also includes a one-line `Chrome:` entry naming the same version and executable, whether or not failure screenshots and outlines are on:

```
Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/Users/me/Library/Caches/biloba/chrome-headless-shell/159.0.8154.59/chrome-headless-shell-mac-arm64/chrome-headless-shell)
```

Biloba takes the newest cached `chrome-headless-shell`, so a Chrome release you have downloaded but not thought about can become the one your suite runs on; the line is how you notice.  The path is the executable Chrome reports running, so it is right even when `ChromeFlags` names a different `ExecPath`.  The entry also carries how many Chromes the run launched, [one or several](#running-several-chrome-instances), as its value: the console shows `1 Chrome instance for 1 parallel process` under the line, and a tool that reads Ginkgo's JSON report gets `{"instances": 1, "parallelProcesses": 1}`.  The rest of the name changes with the Chrome and its path, so a tool finds the entry whose name starts with `Biloba: using ` and decodes `Value.AsJSON`, which is a JSON string inside Ginkgo's `{AsJSON, Representation}` wrapper (`JSON.parse(entry.Value.AsJSON).instances`), rather than reading the text.  If you hand `SpinUpChrome` a `GinkgoT` of your own that cannot add report entries, the line goes to the `GinkgoWriter` instead.

##### Hardware (GPU) WebGL in headless Chrome

SwiftShader renders on the CPU, so `chrome-headless-shell` draws WebGL in software even on a machine with a GPU (as it does on macOS and Windows).  `ChromeGPU(true)` opts in to the GPU by passing `--enable-gpu`:

```go
biloba.SpinUpChrome(GinkgoT(), biloba.ChromeGPU(true))
```

SwiftShader stays on as the fallback, so a machine with no GPU - a Linux CI runner, say - still gets WebGL, just in software.  On macOS and Windows, full headless Chrome (`HighFidelityHeadless`) already uses the GPU without it; on Linux it may not, and `ChromeGPU(true)` turns it on there.  Headful Chrome has a display and a GPU of its own.  It is off by default.  On one M1 Max a heavy fragment shader took about 1.3 ms per frame on the GPU against about 19.7 ms in SwiftShader, so it is worth turning on for a WebGL-heavy suite.  A suite that is not WebGL-bound gains little: a real ~5,800-spec end-to-end suite ran about 3% faster with the GPU for its non-visual specs, within noise, while its screenshot specs failed against baselines recorded in SwiftShader.

The cost is reproducibility: GPU output differs from SwiftShader's, and from one GPU and driver to the next.  `b.HaveScreenshot` baselines recorded with `ChromeGPU(true)` will not match a machine without it, CI included.  Use it for suites that are WebGL-heavy and do not depend on pixel baselines of WebGL content.

The TypeScript client has the same option, `chromeGPU`, described in [Biloba for Vitest](./vitest.html).

#### Running Several Chrome Instances

One Chrome can only do so much rendering at once: in our measurements a single `chrome-headless-shell` levels off at around four or five cores' worth of work, however many processes are driving it.  So once a run has more than four parallel processes, `SpinUpChrome` launches more than one Chrome and deals the Ginkgo processes out to them round-robin: process `p` drives Chrome `(p-1) mod k`.

The count `k` is automatic: one Chrome for every four parallel processes, but no more than one for every eight CPU cores, and always at least one.  A run of four or fewer processes, or any run on a machine with eight or fewer cores (most CI runners), keeps a single Chrome.  On a 36-core machine, 16 processes get four Chromes and 35 processes get five.  When it launches more than one, `SpinUpChrome` prints one line saying so:

```
Biloba: launched 5 Chrome instances for 35 parallel processes
```

The count is also recorded, for one Chrome as well as several, in the value of the `Biloba: using ...` report entry (`Value.AsJSON` decodes to `{"instances": 5, "parallelProcesses": 35}`).

Nothing in the bootstrap changes: `SpinUpChrome` writes a connection file for every parallel process, and `ConnectToChrome` reads its own.  Each Chrome has the same flags and its own profile, so they share no cookies or storage, which your specs could not see across processes anyway.  `SpinUpChrome` returns the `ChromeConnection` of process 1's Chrome.

Only a `SpinUpChrome` in a `SynchronizedBeforeSuite` launches several, since that is the one call that serves every process.  Called anywhere else - in a `BeforeSuite`, which runs on every process (see [Bootstrapping: Three Ways](#bootstrapping-three-ways)), or in a spec - it launches one Chrome for its own process.

A headful run (`BILOBA_INTERACTIVE`, see [Debugging](#debugging)) is automatically a single Chrome, however many processes there are: several visible browsers add noise rather than speed.

`biloba.ChromeInstances(n)` asks for exactly `n` instead.  It is clamped to the number of parallel processes, but not to the core cap, so it can ask for more Chromes than the automatic rule would give a small machine:

```go
var _ = SynchronizedBeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT(), biloba.ChromeInstances(1)) // always one shared Chrome
}, func() {
	b = biloba.ConnectToChrome(GinkgoT())
})
```

The `BILOBA_CHROME_INSTANCES` environment variable sets the count too, and it wins over `ChromeInstances`.  Either one still gets what it asks for in a headful run.  That is the reverse of Biloba's other environment variables, where an option set in code wins (`HeadlessShellPath` over `BILOBA_CHROME_HEADLESS_SHELL`, for example).  The right number of Chromes depends on the machine a run is on rather than on the suite, so it is a choice to make when you run: to try counts out on a new machine, or to pin one in CI.

```bash
BILOBA_CHROME_INSTANCES=3 ginkgo -p
```

It is clamped to the number of parallel processes, and a value that is not a positive integer fails `SpinUpChrome`.

More Chromes cost memory and a little start-up time.  On a 5,877-spec suite on a 36-core machine, four Chromes made no difference up to 12 processes, cut a 16-process run from 101s to 88s and a 24-process run from 90s to 72s, and going past four Chromes only added load.  If your suite behaves differently, sweep `BILOBA_CHROME_INSTANCES` and set what you find.

The TypeScript client applies the same rule; see [Biloba for Vitest](./vitest.html).

#### Bootstrapping: Three Ways

We'll close out this section on performance and stability with one last deep-dive into how Biloba suites are bootstrapped - and we'll discuss some options you have to trade-off between additional stability/isolation and performance:

As previously discussed, Biloba's default bootstrapping code looks like this:

```go
var b *Biloba

var _ = SynchronizedBeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT())
}, func() {
	b = biloba.ConnectToChrome(GinkgoT())
})

var _ = BeforeEach(func() {
	b.Prepare()
}, OncePerOrdered)
```

When running in parallel, this results in a **shared** browser (a few, for a large run) and a **reused** root tab and is the most-performant configuration with decent, typically good-enough, isolation.

You can favor stronger isolation by spinning up a new browser for each parallel process:

```go
var b *Biloba

var _ = BeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT())
	b = biloba.ConnectToChrome(GinkgoT())
})

var _ = BeforeEach(func() {
	b.Prepare()
}, OncePerOrdered)
```

such a test suite  will take longer to spin up ("Start all the browsers!") and will be more resource intensive, but comes with the benefit of having stronger isolation between each Ginkgo process.  Here every process launches exactly one Chrome of its own: `ChromeInstances` and `BILOBA_CHROME_INSTANCES` only apply to a `SpinUpChrome` in a `SynchronizedBeforeSuite`.

You can also opt to _not_ use a reusable tab for your specs.  That would look like this:

```go
var rootB *Biloba
var b *Biloba

var _ = SynchronizedBeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT())
}, func() {
	b = biloba.ConnectToChrome(GinkgoT())
})

var _ = BeforeEach(func() {
	rootB.Prepare()
    b = rootB.NewTab() // we make a new tab for every spec and use it in our specs
}, OncePerOrdered)
```

this results in a performance-hit for *every* spec but _theoretically_ yields stronger cleanup/isolation (we say "theoretically" because it would, most likely, be a bug in Chrome for tab state to not be fully cleared out by navigating to a new site).

Of course you can mix and match both of these approaches and have the combination of distinct browsers and non-reusable tabs.  Note that all these scenarios entail simple code changes to the bootstrap file so you can readily try different combinations to see if/how it affects your particular suite.

> Wait a minute.  How does `ConnectToChrome` now how to connect to the browser that `SpinUpChrome` starts?  You aren't passing anything from one function to the other!

Good catch.  `SpinUpChrome` writes the connection information to a known file-location on disk that `ConnectToChrome` reads from.  This avoids us having to write some boilerplate code to connect the two `SynchronizedBeforeSuite` functions and is an example of how Biloba tries to integrate deeply with Ginkgo and Gomega to help your tests be concise and focused on... well... _testing_.

#### Connecting to an externally managed Chrome

If Chrome is already running somewhere else - a hosted browser service, or a browser your CI provisions - you don't need `SpinUpChrome`.  Pass the browser's complete WebSocket URL to `ConnectToChrome` yourself.  Here it comes from an environment variable your runner supplies (add `os` to your bootstrap file's imports):

```go
var b *biloba.Biloba

var _ = BeforeSuite(func() {
	endpoint := os.Getenv("CHROME_WEBSOCKET_URL")
	Expect(endpoint).NotTo(BeEmpty(), "set CHROME_WEBSOCKET_URL")
	b = biloba.ConnectToChrome(GinkgoT(),
		biloba.BilobaConfigWithChromeConnection(biloba.ChromeConnection{WebSocketURL: endpoint}),
	)
})

var _ = BeforeEach(func() {
	b.Prepare()
}, OncePerOrdered)
```

Use the browser-level endpoint your provider issues as is, including its path and query string.  Treat it as a credential: don't check it in or print it (Biloba leaves the user, query and fragment out of its own error messages).

`SpinUpChrome` only launches Chrome and tells `ConnectToChrome` where to find it; everything that sets up `b` happens in `ConnectToChrome`, so nothing is lost by skipping it.  Biloba still creates its own isolated root tab in this browser rather than using a tab that is already open.  When the suite ends Biloba closes its own tabs and connection but leaves the browser running: stopping or releasing it is up to you and your provider.  Use a browser dedicated to testing, and mind your provider's limits on concurrent connections if you run with `ginkgo -p` (each parallel process connects separately).

A browser on another machine changes a few things:

- the page under test has to be reachable from that machine - a fixture server listening on `127.0.0.1` on your test machine won't be;
- [downloads](#managing-downloads) are saved on the browser's machine, so `Download.Content()` can't read them back;
- `SetUpload` hands Chrome paths on your test machine, which a remote browser can't open.

If the provider runs full headless Chrome (rather than chrome-headless-shell), you can opt into the viewport correction `SpinUpChrome` applies under `HighFidelityHeadless` by setting `HighFidelity: true` along with the `WindowWidth` and `WindowHeight` you want on the `ChromeConnection`.

#### When Chrome stops responding

All of the above assumes Chrome answers.  Sometimes it doesn't: a renderer crashes, the browser process gets killed, or a tab wedges under load and never replies to a command.

Biloba puts a **backstop deadline** on every command it sends to Chrome, so that case fails your spec rather than hanging your suite.  The polling knobs don't cover it: `WithTimeout` bounds the `Eventually` loop Biloba polls in, but a command that never returns blocks *inside* the poll's callback, and Gomega can't interrupt a call that is already blocked.  Without a deadline on the command itself the poll deadline never gets a chance to fire, and a suite that hits this ends on Ginkgo's own `--timeout` with no failing spec to point at.

The backstop is generous on purpose — 30 seconds for a command, two minutes for `b.RunAsync`, whose duration is set by the promise your page awaits rather than by Chrome.  A healthy command comes back in milliseconds, so nothing normal gets near it.  It's a liveness check, not a wait you tune.

When it fires — or when Biloba can tell *why* Chrome went away — the failure says which:

```
deadline_exceeded: Chrome did not evaluate JavaScript in the page within 30s.
Biloba bounds every browser command so an unresponsive Chrome fails the spec instead of hanging the suite.
Chrome is wedged, badly overloaded, or the page is stuck in a long-running synchronous script.
```

```
page_crashed: this tab's renderer crashed, so Chrome could not evaluate JavaScript in the page.
Chrome reported Inspector.targetCrashed for this target - everything the page held is gone.
Navigate the tab again to get a fresh renderer, or run the rest of the spec on a new tab.
```

```
browser_gone: the connection to Chrome is closed, so Chrome could not capture the accessibility tree.
The browser process is no longer there - it crashed, ran out of memory, or was killed.
```

```
tab_closed: this tab was closed, so Chrome could not evaluate JavaScript in the page.
Chrome detached the tab's target - the page closed itself (window.close()), its opener closed it, or Close() did.
A closed tab cannot come back: run the rest of the spec on another tab.
```

Chrome answers nothing sent to a tab it has closed, so once it closes, a command on it fails at once with `tab_closed`, a navigation included, and a command that was already waiting on it is interrupted.  The tab's cleanups (restoring its window size or emulation, stopping its screencast) are skipped, since what they would restore went with it, and `Close()` on it still succeeds.

Once Chrome has announced the crash, Biloba sends that tab nothing but a navigation.  Every other command fails at once with `page_crashed`, and a command that was already waiting on the renderer is interrupted when the announcement arrives.  Chrome announces a crash promptly on macOS and can take several seconds to do so on Linux, so a command issued in between waits for the announcement and then reports `page_crashed`; only a crash Chrome never announces runs out the backstop and reports `deadline_exceeded`.  A polling method such as `b.Click` keeps retrying until its own deadline, and its timeout message carries the `page_crashed` cause.

Navigating the tab is how it comes back: the navigation is still sent, gives the tab a fresh renderer, and clears the crash.  Chrome refuses a navigation sent before that new renderer exists, so while a crash is recorded Biloba retries a failed navigation once.  `Prepare` navigates a crashed root tab before it resets anything else.  Wait for `page_crashed` before you navigate: on Linux, a tab navigated before Chrome announced the crash has stayed dead in our testing, with every later command on it failing.  Once Chrome has announced it, navigating brings the tab back on macOS and Linux.  Running the rest of the spec on a new tab (`b.NewTab()`) is always sound too.  A gone browser is not recoverable at all.

You don't configure the backstop and it isn't one of the four poll-config knobs below.  `WithTimeout` still means "how long to keep retrying", which is a different question from "is Chrome still alive": a command that outruns a tight `WithTimeout` on a loaded machine still gets to finish, exactly as it did before.  The one place the two coincide is a [waiting command](#which-methods-honor-which-knobs) like `Navigate`, where the bounded wait *is* your wait — and there `WithTimeout` overrides the deadline, as it always has.

Let's dive into Ginkgo and Gomega integration next.

### Ginkgo and Gomega Integration

Biloba exists to help you write automated browser tests.  It's not trying to be a stand-alone library (👋 chromedp) nor is it trying hard to work in non-Ginkgo test suites - it's designed to be fully integrated with Ginkgo's runtime and Gomega's matcher ecosystem.  If some of what you see in this section feels deeply un-Go like... well, that's because it is!

But.  That's OK.  We're here to write and run some tests.  Let's focus on that.

Here are some of the ways Biloba integrates with Ginkgo and Gomega so you can focus on your tests:

1. Most Biloba functions don't return errors.

	Instead, errors are handled for you and treated as test failures.

2. By default, Biloba provides additional information during failures and progress report requests.

	This happens in `b.Prepare()`.
	
	Biloba registers a Ginkgo [`DeferOnFailure`](https://onsi.github.io/ginkgo/#capturing-failure-state-deferonfailure) callback for each spec.  If the spec fails, the callback runs as soon as the failing node returns, before the spec's `AfterEach` and cleanup nodes, so it sees the page the spec failed on.  It captures a screenshot of every tab associated with that spec.  Screenshots are emitted to the terminal as inline images (Kitty, iTerm2, or Sixel) **only when the terminal supports it** (see [Inline image gating](#inline-image-gating) below).  Biloba can also attach a text DOM outline of every tab on failure; this is off by default for an interactive human but on automatically under CI or an AI agent (see [Failure artifacts](#failure-artifacts-humans-ci-and-agents)).

	In addition, Biloba registers a Ginkgo ProgressReporter that will emit screenshots whenever a [progress report](https://onsi.github.io/ginkgo/#getting-visibility-into-long-running-specs) is requested.  This can happen when a spec times out, or when a spec decorated with `PollProgressAfter(X duration)` has taken longer than `X` to complete.  On MacOS you can get a progress report instantly by sending a `SIGINFO` signal with `^T`.  On Linux you can send a `SIGUSR2` signal.  A progress report can fire while the spec is still running, so these screenshots show each tab's viewport as it stands rather than the whole page: the page sees no resize and no scroll, and the spec's assertions carry on undisturbed.

	Both of these mechanisms make it just a bit easier to debug a failing test by getting visual feedback.

	(Note that the boolean `BilobaConfig` options take an optional bool — `BilobaConfigFailureScreenshots(false)` and `BilobaConfigProgressReportScreenshots(false)` turn those off, and `BilobaConfigFailureOutlines()` turns outlines on.  See [Failure artifacts](#failure-artifacts-humans-ci-and-agents).)

3. All `console.log/info/warn/etc.` output gets immediately streamed to Ginkgo's GinkgoWriter.  Biloba also records it, along with uncaught page errors, for you to [inspect](#console-messages-and-page-errors).

	That means that output will be visible, but only if a test fails or you are running in verbose mode with `ginkgo -v`

4. `console.assert` failures count as test failures.

	This allows you to seamlessly decide whether some assertions are better handled in Javascript vs in Go.

5. Biloba polls by default.  Most DOM interactions keep retrying until they succeed (or time out), and any of them can also hand you a Gomega matcher that _you_ drive with `Eventually`/`Consistently`.

	This means you rarely need a separate readiness check before acting.  A quick example: `b.Click("#submit")` keeps trying to click the element with `id` `submit` - it waits until that element exists, is visible, and is enabled, then clicks it once.  If you'd rather compose the polling yourself, drop the argument and `b.Click()` returns a matcher: `Eventually("#submit").Should(b.Click())` (this, by the way, is exactly what `b.Click("#submit")` is running for you under hte hood.)

	We'll dive into all of this - the configuration knobs (`b.WithTimeout`/`b.WithPolling`/`b.WithContext`) and the `b.Immediate()` escape hatch - in the [Interacting with Elements](#interacting-with-elements) section below.

### Claude Code Skills

Biloba ships a [Claude Code](https://claude.com/claude-code) plugin for its Go/Ginkgo/Gomega client, so an agent writing tests against your app has the right Biloba idioms on hand. The Biloba repo doubles as the plugin marketplace:

```
/plugin marketplace add onsi/biloba
/plugin install biloba-go@biloba
```

(The same can be done non-interactively with `claude plugin marketplace add onsi/biloba` and `claude plugin install biloba-go@biloba`.)

The former `biloba@biloba` plugin has been removed. If you still have it installed, uninstall it and install `biloba-go@biloba` instead.

This installs a family of `biloba-go:*` skills that activate automatically while you write tests and can also be invoked explicitly (for example, `/biloba-go:explore-unfamiliar-page http://localhost:8080`):

| Skill | What it's for |
|---|---|
| `biloba-go:overview` | The mental model — the three principles and how they shape your specs. |
| `biloba-go:setup` | Wiring Biloba into your suite: bootstrap, `chrome-headless-shell`, the bootstrap variations. |
| `biloba-go:write-tests` | Authoring specs: the dual immediate/matcher API, selecting elements, hermetic tests, multiple tabs. |
| `biloba-go:realistic-mode` | The realistic interaction track (`b.Realistic()`) for occlusion/hover/drag/scroll/touch-sensitive flows. |
| `biloba-go:visual-assertions` | Asserting appearance with [`b.HaveScreenshot`](#visual-assertions): baselines, masking, tolerance, and reading a failed comparison. |
| `biloba-go:xpath` | Building selectors with the `b.XPath()` DSL. |
| `biloba-go:api` | A one-line reference for every method and matcher. |
| `biloba-go:explore-unfamiliar-page` | Orienting to a page you haven't seen, then drafting a starter spec. |
| `biloba-go:look-at-pages` | Looking at your own UI while you build it: light/dark, phone/desktop, and the states worth capturing. |
| `biloba-go:debug-failures` | DOM outlines, screenshots, and the env/config knobs that surface them. |
| `biloba-go:flaky-specs` | A spec that's flaky, order-dependent, or only fails under `-p`/CI — the smells and their polling fixes. |
| `biloba-go:flake-hunt` | Running the suite many times to measure each spec's failure rate, reading the JSON reports, and keeping a performance record. |

### `chromedp`: Breaking the Fourth Wall

Biloba is only possible because of all the hard work that's gone into the [Chrome DevTools Protocol](https://chromedevtools.github.io/devtools-protocol/) and the [chromedp](https://github.com/chromedp) [client](https://github.com/chromedp/chromedp) and [Go protocols](https://github.com/chromedp/cdproto).  Biloba wraps all this great stuff to give you a productive testing environment - but it doesn't hide any of it.  You can drop down to `chromedp` and `cdproto` and mix and match Biloba with `chromedp` trivially simply by passing in `b.Context ` to `chromedp`.

For example, Biloba doesn't have a first-class wrapper for throttling the CPU.  You can reach for `chromedp` and `cdproto` to do that yourself:

```go
// run the page four times slower
_, err := chromedp.Call(b.Context, emulation.SetCPUThrottlingRate, emulation.SetCPUThrottlingRateParams{Rate: 4})
```

When a capability is common enough Biloba grows native support for it (see, for example, [Cookies and Storage](#cookies-and-storage) and [Emulating Media and Devices](#emulating-media-and-devices)).  Until then, `b.Context` is always there as an escape hatch.  An override you set this way is yours to undo: Biloba doesn't know about it, so `Prepare()` won't clear it for the next spec.

One thing to know when you use it: `b.Context` carries **no deadline**.  Biloba's own commands run under a [backstop deadline](#when-chrome-stops-responding), but a `chromedp.Call(b.Context, ...)` of yours does not — if Chrome stops answering, that call waits forever and takes the suite with it.  Give it one:

```go
ctx, cancel := context.WithTimeout(b.Context, 30*time.Second)
defer cancel()
_, err := chromedp.Call(ctx, emulation.SetCPUThrottlingRate, emulation.SetCPUThrottlingRateParams{Rate: 4})
```

Derive it from `b.Context` (not `context.Background()`) so chromedp's session for this tab stays in the chain.

Biloba uses chromedp v0.24 and cdproto v0.160.  chromedp changed its API in v0.17, so escape-hatch code written against earlier versions needs updating.  The common patterns, old and new (chromedp's [migration guide](https://github.com/chromedp/chromedp/blob/main/docs/MIGRATION.md) has the rest):

- `chromedp.Run(b.Context, actions...)` becomes `chromedp.Do(b.Context, actions...)`.  `chromedp.Run` now runs one action and returns its value: `title, err := chromedp.Run(b.Context, chromedp.Title())`.
- A command is a value, not a function: `page.Navigate(url).Do(ctx)` becomes `chromedp.Call(b.Context, page.Navigate, page.NavigateParams{URL: url})`, which returns the result struct.  The `With...` setters are gone; set the params fields, and an optional field is a pointer (`new(true)`).
- `chromedp.ActionFunc(func(ctx context.Context) error {...})` becomes `chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {...})`, which sends commands with `cdp.Call(ctx, t, command, params)`.
- A browser-level command, `cmd.Do(cdp.WithExecutor(ctx, chromedp.FromContext(ctx).Browser))`, becomes `chromedp.CallBrowser(b.Context, command, params)`.
- `chromedp.Evaluate(expr, &result)` becomes `result, err := chromedp.Run(b.Context, chromedp.Evaluate[T](expr))`.  A JavaScript `null` is now an error for a `T` that can't be nil; use a pointer type.
- `chromedp.ListenTarget(b.Context, func(ev any) {...})` becomes `err := chromedp.Listen(b.Context, func(ev any) {...})`, which calls the func for every event in the order Chrome sent them, as `ListenTarget` did; the func must return fast and must not run a command.  When one event type is all you need, `for ev, err := range chromedp.Events(b.Context, network.ResponseReceived) {...}` delivers it on an iterator, with no order across event types.  Both start listening when they return, so call them before you trigger the events.

Multi-browser (Firefox/WebKit) is a deliberate non-goal - Biloba is Chrome-only by design.

### The rest of these docs...

...will cover the breadth of Biloba's Go API. The focus is less on exhaustively documenting every function (that's what the [go docs](https://pkg.go.dev/github.com/onsi/biloba) are for) and more on providing mental models and showcasing examples.

## Navigation

You instruct a Biloba tab to navigate to a url via:

```go
b.Navigate("http://example.com/search?q=foo")
```

this navigates the tab and ensures the response was `http.StatusOK`.  If you need to assert a different response code use `NavigateWithStatus("http://example.com/not-found", http.StatusNotFound)`

`Navigate` is a [waiting command](#interacting-with-elements): it does a single bounded wait (~30s by default) for the navigation to complete, rather than polling.  You can override that deadline, or thread in a cancellable context, with `b.WithTimeout(...)` and `b.WithContext(...)` - `b.WithTimeout(60 * time.Second).Navigate(slowURL)`.  (`WithPolling` and `Immediate` don't apply to a one-shot wait and are rejected.)

The DOM will probably not be ready immediately after navigation so a typical next line will be an `Eventually` that looks something like:

```go
b.Navigate("http://example.com/search?q=foo")
Eventually("#content").Should(b.Exist())
```

This will, typically, indicate that the page has loaded and is ready for testing.

Related to navigation, Biloba also lets you query the current URL for the tab (via `url := b.GetLocation()`) and the title (via `title := b.GetTitle()`).  Both are **polling getters** - which is what the `Get` prefix means throughout Biloba: they keep asking Chrome until they get an answer, and they honor the full set of knobs (`WithTimeout`/`WithPolling`/`WithContext`, and `Immediate()` to read exactly once).  So you call them and use the value; you don't wrap them in an `Eventually` yourself:

```go
url := b.GetLocation()
Ω(url).Should(HaveSuffix("/table-of-contents"))
```

> `Eventually(b.GetLocation)` still works - each iteration's inner read succeeds immediately, so the outer `Eventually` does the waiting you asked for - but it's a poll *inside* a poll: redundant, and when it does fail you get the inner read's timeout rather than your own assertion's.  When you want to wait for the url or title to *become* something, use the matchers below instead.

The reason these poll is subtler than "the page might be slow."  A live full-page navigation legitimately makes Chrome throw at the reader mid-flight - `Inspected target navigated or closed (-32000)` - while the target is being swapped out from under you.  It's rare (on the order of 0.03% of reads under concurrent load) which is exactly what makes it maddening: your suite is green for weeks and then one spec goes red on CI.  `GetLocation`/`GetTitle` treat a transient CDP error as a **retryable miss** rather than a failure, so it only ever surfaces if it hasn't cleared by the deadline.  `HaveURL`/`HaveTitle` do the same.

You can apply the `HaveURL()` and `HaveTitle()` matchers to the tab itself.  This reads more naturally and parallels the [tab matchers](#finding-and-managing-spawned-tabs):

```go
b.Navigate("http://example.com/table-of-contents")
Eventually(b.XPath().WithTextStartsWith("Introduction")).Should(b.Click())
Eventually(b).Should(b.HaveTitle(HaveSuffix("Introduction")))
```

this test will:
- navigate to the table of contents url
- keep trying until it successfully clicks on an element that has text that begins with "Introduction"
- assert that the tab eventually ends up on a page whose title ends with "Introduction"

`HaveURL` is the location counterpart, and both accept either a string (for an exact match) or a Gomega matcher:

```go
Eventually(b).Should(b.HaveURL("http://example.com/table-of-contents"))
Eventually(b).Should(b.HaveURL(HaveSuffix("/table-of-contents")))
```

`HaveURL` and `HaveTitle` both [capture](#capturing-values-from-matchers).  A url can change again the moment after you assert on it, so take it from the assertion instead of following up with `GetLocation`:

```go
var url string
Eventually(b).Should(b.HaveURL(ContainSubstring("/docs/")).Capture(&url))
```

#### Prefer a DOM anchor over polling the url

Everything above works.  But when you're waiting for a *navigation* to land, there's a shape that is meaningfully more robust than polling the url: **gate on a DOM readiness anchor first, then read the location.**

```go
b.Click("#submit")
Eventually("#dashboard-root").Should(b.Exist())    // the DOM proves the navigation landed…
Ω(b.GetLocation()).Should(HaveSuffix("/dashboard")) // …so this read is a formality
```

The url changes the instant Chrome commits the new document - before the app has rendered anything you can act on.  So a spec that polls the url is waiting on a signal that arrives *early*, and then races the render it actually cares about.  Waiting on the DOM waits on the thing you actually care about, and turns the location read into a cheap confirmation that can't race anything.  It's a small discipline that removes a whole category of intermittent failure.

## Managing Tabs

Biloba encourages you to reuse the root tab (`b`) for most of your specs.  Of course some tests will require you to interact with multiple tabs.  There are, loosely speaking, three different "kinds" of tabs at play in Biloba:

- `b` the reusable root tab.
- new tabs that you explicitly create.  We'll simply call these "Tabs".
- tabs that are created by the browser as the result of a user interaction.  For example clicking on an anchor tag with `target="_blank"`.  We'll call these "Spawned Tabs".

In all three cases the tab is an instance of `*Biloba` and in general all three kinds of tabs are similar except for the following differences:

1. The reusable root tab is never closed.  It is simply reused between specs.  All other tabs are automatically closed by `b.Prepare()`.
2. Explicitly created Tabs are given their own `BrowserContextID`.  This is an important isolation mechanism in Chrome that allows different tabs to be in different isolated universes.  You can think of it as "incognito mode" where each new tab is in its own incognito mode.
3. Spawned Tabs inherit the `BrowserContextID` of the tab that spawned them.

### Creating and Closing Tabs Explicitly

You create Tabs using `tab := b.NewTab()`.  Here's a pseudocode example that shows us testing a multi-user chat application.  It includes an example of reusable helper function to handle logging in to the site, a well as extensive use of `XPath` selectors to perform complex DOM queries:

```go
func login(tab *Biloba, user string, password string) {
	GinkgoHelper()
	tab.Navigate("/login")
	Eventually("#user").Should(tab.SetValue("sally"))
	tab.SetValue("#password", "yllas")
	tab.Click("#log-in")
	Eventually(".chat-page").Should(tab.Exist())
}

Describe("a simple chat app", func() {
	var tab *Biloba
	BeforeEach(func() {
		login(b, "sally", "yllas")
		tab = b.NewTab()
		login(tab, "jane", "enaj")
	})

	It("shows all logged in users as present", func() {
		userXPath := b.XPath("div").WithID("user-list").Descendant()
		// b should show both users
		Eventually(userXPath.WithText("Sally")).Should(b.HaveClass("online"))
		Eventually(userXPath.WithText("Jane")).Should(b.HaveClass("online"))
		// tab should show both users
		Eventually(userXPath.WithText("Sally")).Should(tab.HaveClass("online"))
		Eventually(userXPath.WithText("Jane")).Should(tab.HaveClass("online"))
	})

	It("shows Jane when Sally is typing", func() {
		lastEntryXPath := tab.XPath("#conversation").Descendant().WithClass("entry").Last()
		b.SetValue("#input", "Hey Jane, how are you?")
		Eventually(lastEntryXPath).Should(SatisfyAll(
			tab.HaveInnerText("Jane is typing..."),
			tab.HaveClass("typing"),
		))

		b.SetValue("#input", "")
		Eventually(lastEntryXPath).ShouldNot(SatisfyAny(
			tab.HaveInnerText("Jane is typing..."),
			tab.HaveClass("typing"),
		))
	})

	It("shows Jane new messages from Sally, and sally new messages from Jane", func() {
		lastEntryXPath := tab.XPath("#conversation").Descendant().WithClass("entry").Last()
		b.SetValue("#input", "Hey Jane, how are you?")
		b.Click("#send")
		Eventually(lastEntryXPath).Should(tab.HaveInnerText("Hey Jane, how are you?"))

		tab.SetValue("#input", "I'm splendid, Sally!")
		tab.Click("#send")
		Eventually(lastEntryXPath).Should(b.HaveInnerText("I'm splendid, Sally!"))
	})

	It("tracks when users aren't online", func() {
		userXPath := b.XPath("div").WithID("user-list").Descendant()
		Eventually(userXPath.WithText("Jane")).Should(b.HaveClass("online"))

		tab.Close()
		Eventually(userXPath.WithText("Jane")).Should(b.HaveClass("offline"))
	})
})
```

Since each created tab is in its own `BrowserContextID` we don't have to worry about cookie pollution and can log Sally and Jane in on the separate tabs.  As you can see we direct matchers and actions towards a given tab by using the version of the matcher/action on that tab instance (e.g. `tab.HaveClass` vs `b.HaveClass`).  You can also see that non-root tabs can be closed via `tab.Close()`.  Note that `tab.Close()` can return an error - it so happens that when an [active download](#going-the-extra-mile-for-stability) is taking place Biloba may be unable to close a tab.  You can use `Eventually(tab.Close).Should(Succeed())` in such cases to wait for the tab to close.

### Finding and Managing Spawned Tabs

If a browser action results in a _new_ tab being opened you'll need to get a Biloba instance that attaches to that tab in order to be able to use it.  There are three methods that support this:

- `tab.AllSpawnedTabs()` returns a list of tabs (wrapped in Biloba instances) that were spawned by a user action performed on `tab`.
- `tab.HaveSpawnedTab()` returns a matcher that asserts whether or not a spawned tab matches (see below)

`tab.HaveSpawnedTab()` returns a chainable `TabQuery`.  A tab has no single primary key, so you describe the tab you want with refinements - chain any of:

- `WithDOMElement(selector)` matches if the tab has a DOM element satisfying `selector`.
- `WithURL(url)` matches if the tab has a matching url.
- `WithTitle(title)` matches if the tab has a matching title.

The same query plays double duty.  As an assertion you hand it to `Should`/`Eventually` and spell it `HaveSpawnedTab` (or `HaveTab`, below).  As a **predicate** you hand it to the `Find`/`Filter` helpers on the `Tabs` slice returned by `AllSpawnedTabs()`/`AllTabs()` and spell it `TabMatching`, which reads as a description of one tab.  The spellings are interchangeable - they build the same query.

Here's an example that builds off our chat application example from above:

```go
Context("when Sally sends Jane a link", func() {
	BeforeEach(func() {
		b.SetValue("#input", "Hey Jane, check this out: https://www.youtube.com/watch?v=dQw4w9WgXcQ")
		b.Click("#send")
	})
	
	It("allows Jane to open the link in a new tab", func() {
		lastEntryXPath := tab.XPath("#conversation").Descendant().WithClass("entry").Last()
		Eventually(lastEntryXPath).Should(tab.HaveInnerText("Hey Jane, check this out: YouTube"))
		tab.Click(lastEntryXPath.Child("a"))
		Eventually(tab).Should(tab.HaveSpawnedTab().WithURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ"))
		youtubeTab := tab.AllSpawnedTabs().Find(tab.TabMatching().WithURL("https://www.youtube.com/watch?v=dQw4w9WgXcQ"))
		Eventually("body").Should(youtubeTab.HaveInnerText(ContainSubstring("Never Gonna Give You Up")))
	})
})
```

As you can see, we poll `tab.HaveSpawnedTab()` until the tab appears and then use `tab.AllSpawnedTabs().Find(tab.TabMatching()...)` to get a reference to it. From here we can make assertions against the spawned tab and/or close it.

Note that `b.HaveSpawnedTab` will have failed.  That's because Biloba associates spawned tabs with the `BrowserContextID` of the tab that opened them.  And both `b` and `tab` (which is an explicitly created tab) have _different_ `BrowserContextID`s.

There are analogous `b.AllTabs()` and `b.HaveTab()` functions that let you search through _all_ tabs associated with this Biloba Chrome connection (`b.HaveTab()` returns the same kind of `TabQuery`, just searched against every tab rather than only spawned tabs).  This won't include any tabs opened by other Ginkgo processes running in parallel - but any tabs that are associated with the current process (whether explicitly created Tabs or Spawned Tabs) will be returned by these methods.

## Working with Cross-Origin Iframes

A same-origin iframe is part of the page as far as Biloba is concerned: `>>>` reaches into it (see [Piercing Shadow DOM and iframes](#piercing-shadow-dom-and-iframes)).  A **cross-origin** iframe is different.  Say your app runs on `localhost:3000` and embeds a checkout form served from `localhost:3001`, or a payment widget from another site.  The browser keeps the embedding page from reading the frame's document, so `>>>`, locators, and `b.Run` can't see inside it.

Biloba reaches the frame from the other side.  It finds the frame in Chrome's frame tree and gives you a **frame handle**: a `*Biloba` whose actions, matchers, getters, and JavaScript all run in the frame's own document.

```go
checkout := b.Frame(b.FrameMatching().WithURL(ContainSubstring("/checkout")).WithDOMElement("#card-number"))

checkout.SetValue("#card-number", "4242424242424242")
checkout.Click("#pay")
Eventually("#receipt").Should(checkout.HaveInnerText(ContainSubstring("Paid")))
```

`b.Frame(query)` polls until a frame matches and returns its handle, and fails the spec if none matches in time.  Like the other polling methods it honors `WithTimeout`, `WithPolling`, `WithContext`, and `Immediate`.  The query is a `FrameQuery` - chain any of:

- `WithURL(url)` matches if the frame's URL matches (a string for an exact match, or a Gomega matcher).
- `WithTitle(title)` matches if the frame document's title matches.
- `WithDOMElement(selector)` matches if the frame's document has an element matching `selector`.  This is the usual way to wait for a frame that is ready to use, not just present.

It works like the [`TabQuery`](#finding-and-managing-spawned-tabs) you use for tabs.  Spell it `b.HaveFrame()` when you poll it as an assertion, and `b.FrameMatching()` when you hand it to `b.Frame` or to the `Find`/`Filter` helpers on the `Frames` slice returned by `b.AllFrames()`:

```go
Eventually(b).Should(b.HaveFrame().WithTitle("Checkout"))
Expect(b.AllFrames()).To(HaveLen(1))
```

`b.AllFrames()` is a snapshot of the cross-origin frames below the tab right now, including frames nested inside them.  Handles nest the same way: `checkout.Frame(...)` finds a frame inside `checkout`.  An iframe with no `src`, or with a `srcdoc`, shares the page's origin, so it is not a frame in this sense - reach into it with `>>>`.

Because a frame handle is a `*Biloba`, the rest of these docs apply to it: `.Capture`, `checkout.Realistic()`, `checkout.Run(...)`, `checkout.SetUpload(...)`, `checkout.LocalStorage()`, screenshots and `HaveScreenshot`.  A few things are specific to frames:

- **Realistic input** is translated through the iframe's position, borders, scrolling, and CSS transforms, so the real pointer lands on the element.  The occlusion check covers the embedding page too: if something in the page covers the frame where the click would land, the click is not dispatched and the action keeps polling, as it would for an overlay inside the frame.  (Out-of-process frames are the exception - see below.)
- **Screenshots** of the frame itself (`checkout.CaptureScreenshot()`, or `Eventually(checkout).Should(b.HaveScreenshot("checkout"))`) capture what the frame shows - its viewport - rather than its whole document.  Element captures and masks are measured inside the frame.
- **Requests**: `checkout.AllRequests()`, `HaveMadeRequest`, and `BeNetworkIdle` cover the requests the frame's document makes after the handle is found.  The tab records them too.
- `GetLocation`, `GetTitle`, `Outline`, and `A11yOutline` describe the frame's document.  `WindowSize` reports the tab's window.

A frame handle is a document, not a tab.  Methods that act on the tab or its browser context - `Navigate`, `Prepare`, `NewTab`, `SetWindowSize`, `SetCookie`/`ClearCookies`, `StubRequest` and the other network handlers, the dialog handlers and `Dialogs`, and the download queries - fail the spec on a frame handle.  Call them on the tab.  The tab's network stubs apply to the frame's requests, and dialogs the frame opens are handled by the tab.

A frame handle also belongs to one document.  If the iframe is removed or navigated, or the tab navigates, the handle's calls fail with `frame_detached`.  Find the frame again with `b.Frame(...)` to get a handle for the new document.  `b.Prepare()` discards every frame handle. Previously recorded request history remains available through `AllRequests()`, but the old handle never records the replacement document's requests. Request and network-idle matchers reject the stale handle.

None of this relaxes the browser's same-origin policy - `checkout.Run("parent.document")` still throws a `SecurityError`.  Biloba talks to the frame directly, the way DevTools does.

### Frames in Another Process

Chrome can run a cross-site frame in a renderer process of its own ("site isolation").  Which frames it does that for depends on the build: `chrome-headless-shell`, Biloba's default, keeps cross-site frames in the tab's process, while full Chrome (`HighFidelityHeadless`) gives them their own.  `b.Frame` finds and drives both kinds the same way, but an out-of-process frame differs in a few places:

- Chrome can't screenshot it directly, so `CaptureScreenshot`, `CaptureScreenshotOf`, and `HaveScreenshot` on its handle fail the spec.  Capture the iframe element from the tab instead: `Eventually("#payment-frame").Should(b.HaveScreenshot("payment"))`.
- The tab's network stubs don't reach its requests - Chrome intercepts requests per renderer - and its requests are recorded on the frame handle but not on the tab.
- Real input goes straight to the frame's renderer, so realistic mode can't check whether something in the embedding page covers the frame.

## Working with the DOM
## Working with the DOM

Most of what you'll be doing with Biloba will involve working with the DOM: selecting DOM elements, clicking on them, making assertions about their properties, changing their properties, etc...

If you haven't yet, you should pause and read the "[Pragmatism: How Biloba Interacts with the DOM](#pragmatism-how-biloba-interacts-with-the-dom)" section above: it covers Biloba's basic approach to DOM interactions and how it differs from other browser automation frameworks.

Assuming you've read that section, we'll dive into problem number one: telling Biloba _which_ DOM element you want to interact with.

### Selecting DOM Elements

Biloba gives you **three** pathways for telling it which element you mean, and throughout this chapter you'll see the word `selector` stand in for any of them:

- **CSS selectors** - a raw `string`, exactly what you'd pass to `document.querySelector()`.
- **Semantic locators** - built with the `b.By*` constructors, matching the way a *user* (or the accessibility tree) perceives an element: by role, name, visible text, form label, and so on.
- **XPath queries** - built with `b.XPath()`, for the structural/axis long tail CSS can't express.

All three flow through every Biloba action and matcher (and through [realistic mode](#realistic-interactions)).  A `string` is interpreted as CSS; a `Locator` or an `XPath` is interpreted as itself.

A selector that can never match fails the test at once instead of waiting out the timeout: a malformed CSS selector or XPath, an empty string, an attribute filter with no name, a [pseudo-element](#computed-style-on-pseudo-elements) handed to anything but a computed-style read, or an [`AllowZeroSize`](#zero-size-boxes) locator handed to anything but a box read.  Biloba checks every selector a call was given before it looks for any of them - the drag target, the scroll container, the other side of a comparison, each slot of `GetBoundingBoxes`, a screenshot mask, a frame or tab query's `WithDOMElement`, and the selectors nested inside a locator - so the check does not depend on whether the first selector matched.  A screenshot's subject and masks are checked together before the subject is looked for, so a mask that can never work is reported even while the subject has not appeared.  The failure is Gomega's `StopTrying`, so it fails an `Eventually` and a `ShouldNot` alike, with or without frames or tabs to ask.  `Tabs.Find`/`Tabs.Filter` and `Frames.Find`/`Frames.Filter` do not poll, so they fail the spec directly.

#### Which one should I use?

- **CSS - the default.**  For an app you own, prefer CSS targeting a **stable, intentional hook**: an `#id` or a `[data-testid]` you put on the element *on purpose* as a test contract.  Avoid coupling tests to *styling* classes (`.btn-primary`, `.col-md-6`) - those exist for visual reasons, get renamed in redesigns, and reintroduce exactly the brittleness you're trying to avoid.  CSS is the fastest pathway, it's just a raw string (no builder to learn), it supports modern selectors like [`:has()`](https://developer.mozilla.org/en-US/docs/Web/CSS/:has), and it pierces shadow/iframe boundaries via the `>>>` combinator.
- **Locators - reach for these second**, in two cases.  (a) When you *want* to assert the user-perceivable thing - a button's accessible name, a heading's level - which doubles as a free accessibility-regression guard.  (b) When adding a hook isn't worth it and the visible label or text is the natural, readable identifier (`b.ByText("Sign in")`, `b.ByLabel("Email")`).  Locators are the most resilient and readable for user-facing elements, at the cost of being the slowest engine.
- **XPath - the rare power tool**, for axis/relationship/ordinal queries CSS can't express (an *ancestor*, a *following-sibling*, "the `ul` that has a child `li` saying X") or exact `text()`-node matching.  It's native and fast but verbose, and - unlike CSS and locators - it does **not** pierce shadow roots or iframes.

| Pathway | Best for | Speed | Pierces open shadow? |
|---|---|---|---|
| **CSS** (string) | `#id` / `[data-testid]`, structure, `:has()` | fastest | yes, via `>>>` |
| **Locator** (`b.By*`) | role / text / label / testid, a11y | slowest | yes, automatically |
| **XPath** (`b.XPath`) | axes / relationships / ordinals | fast | no |

**A note on performance.**  All three are a single atomic round-trip into the browser, so the only difference is in-page CPU: CSS ≳ XPath (both ride native browser engines) ≫ Locators (an interpreted full-document ARIA scan - `b.ByText`/`b.ByLabel` are the heaviest since they read every element's text).  This only matters on large DOMs under tight `Eventually` polling; for typical pages all three are effectively instant.  Don't let it drive your choice - pick the pathway that reads best and resists churn.

#### Selecting by CSS

A `string` selector is interpreted as a CSS query - exactly what you'd pass to `document.querySelector()`:

```go
b.Click("button.submit")          // the first <button class="submit">
b.Click("#go")                    // by id - a stable, intentional hook
b.Click("[data-testid=save]")     // by a test-id you added on purpose
Eventually("tr:has(td.overdue)").Should(b.Exist())  // modern :has()
```

`b.Click("button.submit")` selects the **first** `<button>` with class `submit` and clicks it.  Because Biloba only ever drives Chrome you have the whole modern CSS grammar available, including [`:has()`](https://developer.mozilla.org/en-US/docs/Web/CSS/:has) for "the element that *contains* X" - a structural query that historically required XPath.  If you'd like to learn more about CSS query selectors the [MDN docs](https://developer.mozilla.org/en-US/docs/Web/CSS/CSS_Selectors) are fantastic.

Remember the recommendation above: lean on `#id` and `[data-testid]` hooks you place intentionally, not on styling classes that exist for looks and get renamed.

##### Piercing Shadow DOM and iframes

A plain `querySelector` can't see inside a web component's shadow DOM or inside an `<iframe>` - the DOM is encapsulated.  Biloba's CSS selectors understand a `>>>` combinator that crosses one such boundary:

```go
// reach a button inside <my-widget>'s shadow root
b.Click("my-widget >>> button.submit")

// reach an element inside a same-origin iframe
Eventually("#editor-frame >>> .toolbar .save").Should(b.Click())

// chain it to descend through several boundaries
b.HaveInnerText("app-shell >>> settings-panel >>> .title")
```

Each `>>>` steps across exactly one boundary: the element to its left is the host (a shadow host or an iframe) and the selector to its right is resolved inside that host's shadow root or document.  `>>>` works with every selector-based method (actions, matchers, and the `*Each`/count forms).

A [locator](#selecting-by-locator) built with `b.ByCSS` can use `>>>` too.  Biloba resolves the pierced selector first and then applies the refinements to what it found, so `b.ByCSS("#editor-frame >>> .tab").Visible().Last()` or `b.ByCSS("my-widget >>> .label").PseudoElement("::before")` work as they would on the page itself.  Composition works on what `>>>` found as well: `And`/`Or` combine the pierced elements (in document order, where an element inside a shadow root or an iframe sorts just after its host), and a `Within`/`NotWithin` scope or a `Containing` element holds what lies inside its shadow root or its iframe, so `b.ByCSS("my-widget >>> .label").Within("#sidebar")` and `b.ByText("Save").Within("#editor-frame >>> form")` mean what they say.

This pierces **open shadow roots** and **same-origin iframes**.  It cannot reach into **closed** shadow roots or **cross-origin** iframes - the browser does not expose their contents to JavaScript, so a selector targeting them simply won't match.  For a cross-origin iframe, get a [frame handle](#working-with-cross-origin-iframes) with `b.Frame(...)` and use selectors on that.  `>>>` is a CSS-only feature; XPath selectors do not cross boundaries.  (Locators pierce open shadow roots automatically - see below.)

#### Selecting by Locator

The most robust, readable selectors for user-facing elements describe them the way a *user* perceives them - by accessible role and name, visible text, form label, placeholder, alt text, title, or test id - rather than by brittle structure.  Build a `Locator` with one of the `b.By*` constructors; like any selector it flows through every Biloba action and matcher (and through [realistic mode](#realistic-interactions)):

```go
b.Click(b.ByRole("button").WithName("Save"))                  // accessible role + accessible name
Eventually(b.ByRole("heading").WithNameContains("Getting")).Should(b.BeVisible())
b.SetValue(b.ByLabel("Email"), "jane@example.com")            // the <input> labelled "Email"
Eventually(b.ByText("Welcome back, Jane")).Should(b.Exist())  // the smallest element with that exact text
b.Click(b.ByTextContains("Sign"))
```

##### The constructors

- **`b.ByRole(role)`** matches the element's [ARIA role](https://developer.mozilla.org/en-US/docs/Web/Accessibility/ARIA/Roles) - explicit `role="..."` or the common implicit role of a tag (`button`, `link`, `heading`, `checkbox`, `radio`, `textbox`, `combobox`, `list`, `listitem`, `option`, ...).  Refine a role locator with:
  - **`.WithName(name)` / `.WithNameContains(name)`** - also match the **accessible name** (computed from `aria-labelledby` → `aria-label` → associated `<label>` → `alt` → `placeholder` → `value` → text content → `<figcaption>`/`<caption>` → `title`).
  - **`.Level(n)`** - for `role="heading"`, the heading level (an `aria-level`, or the digit of an `<h1>`-`<h6>` tag): `b.ByRole("heading").Level(2).WithName("Getting Started")`.
  - the **ARIA-state filters** **`.Checked()`**, **`.Disabled()`**, **`.Expanded()`**, **`.Pressed()`**, **`.Selected()`** - narrow to elements in that state (the corresponding property or `aria-*="true"`): `b.ByRole("checkbox").Checked()`, `b.ByRole("button").Disabled()`.
- **`b.ByText(text)`** / **`b.ByTextContains(text)`** match the *smallest* element whose visible text equals / contains `text`.
- **`b.ByLabel(text)`** / **`b.ByLabelContains(text)`** match the form control whose accessible label equals / contains `text`.
- **`b.ByPlaceholder(text)`** / **`b.ByPlaceholderContains(text)`** match the `<input>`/`<textarea>` by its `placeholder`.
- **`b.ByAltText(text)`** / **`b.ByAltTextContains(text)`** match an element (e.g. an `<img>`) by its `alt` text.
- **`b.ByTitle(text)`** / **`b.ByTitleContains(text)`** match an element by its `title` attribute.
- **`b.ByCSS(selector)`** matches a **raw CSS selector** - the entry point that takes an arbitrary CSS selector *into* the Locator algebra below.  The other constructors are semantic; this one is structural, and exists so you can ordinally address or filter a CSS selector (`b.ByCSS(".figure-frame--story").Nth(1)` for "the second story frame") without dropping to a positional `:nth-of-type(2)` selector or to XPath.  Prefer the semantic constructors when they fit; reach for `ByCSS` when you genuinely need CSS structure and the composition.
- **`b.ByTestID(id)`** matches an element by its test-id attribute.  The attribute name is the package variable `biloba.TestIDAttribute`, which defaults to `"data-testid"` (Playwright's convention).  If your app uses a different convention set it once, e.g. in a `SynchronizedBeforeSuite`:

```go
biloba.TestIDAttribute = "data-qa"
b.Click(b.ByTestID("submit-button"))
```

##### Composition

Locators are immutable - every method returns a new `Locator` - and they **compose**.  Crucially, the filters and combinators that take a selector accept **any** selector (a CSS string, an `XPath`, or another `Locator`), so the three pathways mix freely:

```go
// visible-text filter: pick a container by some text inside it (Playwright's filter({hasText}))
b.Click(b.ByRole("listitem").ContainingText("Product 2"))
b.ByRole("listitem").Within("#products").NotContainingText("Remove")

// descendant filter: "...that has a matching descendant" (Playwright's filter({has}))
b.ByRole("listitem").Containing(".del")                                  // a CSS descendant
b.ByRole("listitem").Containing(b.ByRole("button").WithName("Remove"))   // a Locator descendant
b.ByRole("listitem").Within("#products").NotContaining(".del")

// set combination: intersection / union, in document order
b.Click(b.ByRole("button").And(".primary"))                             // matches BOTH (a CSS string!)
b.ByRole("button").WithName("Save").Or(b.ByRole("button").WithName("Submit"))

// scope: restrict to descendants of a matching container (any selector)
b.Click(b.ByRole("button").WithName("Delete").Within("#dialog"))
b.ByText("Continue").NotWithin("#quiz")   // ...and its complement: exclude matches nested in a container

// ordinal: a single element by index among the matches
b.ByRole("listitem").Within("#fruits").First()   // == .Nth(0)
b.ByRole("listitem").Within("#fruits").Nth(2)    // the third match (0-based)
b.ByRole("listitem").Within("#fruits").Last()    // the final match

// start from CSS when you need structure: the second story frame, no :nth-of-type
b.GetAttribute(b.ByCSS(".figure-frame--story").Nth(1), "data-frame-index")
```

- **`.ContainingText(t)` / `.NotContainingText(t)`** keep (or drop) elements whose visible text contains `t`.
- **`.Containing(sel)` / `.NotContaining(sel)`** keep (or drop) elements that have a descendant matching `sel`.
- **`.HavingAttribute(name)` / `.NotHavingAttribute(name)`** keep (or drop) elements that have the attribute `name`, whatever its value (an empty value counts).  Pass a value - `.HavingAttribute("target", "_blank")` - to compare the attribute's value exactly; `.NotHavingAttribute(name, value)` then keeps elements whose attribute is absent or different.  An empty name, or more than one value, fails the test; an explicit empty value, `.HavingAttribute("target", "")`, is valid and matches only an empty attribute.  CSS `[attr=value]` does this for a CSS selector; the filter is for narrowing a role, text, or label locator: `b.Click(b.ByRole("link").HavingAttribute("target", "_blank"))`.
- **`.Visible()` / `.NotVisible()`** keep only the elements that are visible (or only those that are not), by the same test [`BeVisible()`](#visibility) applies.  When a locator matches a hidden and a shown copy of the same thing, `b.Click(b.ByText("Save").Visible())` picks the shown one.  `.Nth`, `.First`, and `.Last` choose among the elements that remain, wherever they come in the chain.
- **`.And(sel)` / `.Or(sel)`** intersect / union with another selector.
- **`.Within(scope)`** restricts matches to descendants of an element matching `scope`.  If `scope` matches nothing the locator matches nothing - the clean way to disambiguate "the Save button *in this dialog*".
- **`.NotWithin(scope)`** is its complement: it drops matches that *are* nested inside `scope`.  This is what you compose with the [document-order matchers](#geometry) to express "follows Y in the flow, and is **not** nested inside it" - since `BePrecededBy`/`BeFollowedBy` report document order alone (X anywhere after Y, *including inside it*), scoping the subject with `NotWithin` is how you exclude the nested case: `Expect(b.ByText("Continue").NotWithin("#quiz")).To(b.BePrecededBy("#quiz"))`.
- **`.Nth(i)` / `.First()` / `.Last()`** pick a single element by ordinal (out-of-range → no match).
- **`.PseudoElement(name)`** points the locator at a [pseudo-element](#computed-style-on-pseudo-elements) of whatever element the rest of the locator resolves to, so the computed-style methods can read it.  See below.
- **`.AllowZeroSize()`** lets the box reads report the element's box even at zero width or height, instead of waiting for it to lay out.  See [Zero-size boxes](#zero-size-boxes).

Because the combinators accept any pathway, you can write things like `b.ByRole("button").And(".primary")` or `b.ByRole("listitem").Containing(b.ByText("Delete")).Within("#cart")` - reaching for whichever pathway reads best at each step.

Locators **pierce open shadow roots** - `b.ByRole("button").WithName("Submit")` will find a button inside a custom element's open shadow DOM with no `>>>` ceremony (closed roots and cross-origin frames are skipped, matching the rest of Biloba - use a locator on a [frame handle](#working-with-cross-origin-iframes) to search inside a cross-origin frame).

Coverage is a pragmatic ARIA subset rather than the full specification - it handles explicit roles plus the common implicit ones, and the common accessible-name sources.  For anything it can't express, CSS `:has()` and the XPath DSL are right there.

#### Selecting by XPath

XPath is the power tool for the structural long tail - axis and relationship queries CSS can't express (an *ancestor*, a *following-sibling*, "the `ul` that has a child `li` saying X"), ordinals, and exact `text()`-node matching.  You pass a Biloba `XPath` object in as `selector`.  An expression that matches several elements yields them in document order, whatever order the expression names them in, so the first match is the first in the document (`//p[@id='b'] | //p[@id='a']` acts on `#a` if `#a` comes first).  Specify the query manually:

```go
b.Click(b.XPath("//button[contains(concat(' ',normalize-space(@class),' '),'submit')]"))
```

or build it with Biloba's mini-XPath DSL:

```go
b.Click(b.XPath("button").WithClass("submit"))
```

The DSL is documented in detail in [The XPath DSL](#the-xpath-dsl) reference section at the end of this chapter - it generates fairly hairy XPath from a simple series of chained calls.  If you'd like to learn more about XPath queries the [MDN docs](https://developer.mozilla.org/en-US/docs/Web/XPath) will give you a good mental model while the [XPath Cheatsheet at devhints.io](https://devhints.io/xpath) is a fantastic, concise reference.

Note that XPath does **not** cross shadow or iframe boundaries.  For "the element that says X" prefer a text locator (`b.ByText`); for "the element that contains X" CSS `:has()` and locator composition usually read better.  Reach for XPath when those genuinely can't express the relationship you need.

Before we go further and explore the catalog of DOM interactions Biloba provides we should pause and point out an important design decision in Biloba.

When you're interacting with the DOM you **don't** ask Biloba to fetch a DOM element and then take action on it:

```go
/* === INVALID === */
el := b.FindElement(selector)
el.Click()
```

you're always passing in a selector to the action:

```go
b.Click(selector)
```

This design decision helps reduce flakiness in your test suite.  It's possible that the concrete DOM element returned by a hypothetical `FindElement` function is gone (perhaps it was asynchronously re-rendered by your front-end view layer) by the time you attempt to `Click()` it.  Instead, Biloba runs a single synchronous snippet of JavaScript in the browser that fetches the element and then performs the action on it.

Finally - some Biloba methods use the **first** element returned by the `selector` while others use **every** element returned by the selector.  The difference is usually clear based on the name of the method.

Now that we know how to `select` DOM elements - let's dig into what we can do with them.

### Interacting with Elements

Now that we can _select_ elements, let's act on them.  Before we walk the catalog of interactions, one idea shapes nearly all of them: **Biloba polls by default.**

#### Poll by default

Browser tests are full of small waits: a button isn't clickable until the page hydrates, an input doesn't exist until a modal opens, text doesn't settle until a render completes.  The classic source of flakiness is acting a beat too early.  So Biloba's DOM methods don't act once and give up - they keep retrying until they succeed or a deadline passes.

This shows up in the **dual immediate/matcher API** that runs through most of Biloba's action and value methods, keyed on how many arguments you pass:

- **Fully applied → Biloba polls for you.**  `b.Click("#go")` keeps trying to click `#go` until it exists, is visible, and is enabled - then clicks it once.  `b.SetValue("#x", 3)`, `b.Type("#search", "gophers")`, and `text := b.GetInnerText("#title")` all behave the same way: they wait for the element to be ready, then do the thing (and the value-getters return the value).  If the deadline passes first the spec fails with Gomega's familiar `Timed out after…` message.
- **Under applied → you get a matcher to poll.**  Drop the selector and the same method returns a Gomega matcher you wrap in `Eventually`/`Consistently`/`Expect` yourself: `Eventually("#go").Should(b.Click())`, `Eventually("#x").Should(b.SetValue(3))`.  Reach for this when you want to compose the assertion - a custom `Consistently`, a `SatisfyAll`, or a polling style of your own.

Because the fully-applied form already polls, you usually don't need a separate readiness check:

```go
b.Navigate("http://example.com/homepage")
b.Click("#login") // waits for #login to be clickable, then clicks - no preceding Eventually needed
```

#### Tuning the poll: `WithTimeout`, `WithPolling`, `WithContext`

By default Biloba's polling inherits Gomega's global `Eventually` settings (the timeout and interval you set with `SetDefaultEventuallyTimeout`/`SetDefaultEventuallyPollingInterval`).  To override them for a single interaction, ask for a lightweight view of the tab - exactly like [`b.Realistic()`](#realistic-interactions) it's a shallow clone-with-a-flag, so you chain it inline:

```go
b.WithTimeout(5 * time.Second).Click("#slow-to-appear")
b.WithPolling(50 * time.Millisecond).Click("#busy")
b.WithContext(ctx).GetInnerText("#title")                            // a cancelled ctx aborts the wait
b.WithTimeout(10*time.Second).WithPolling(time.Second).Click("#go")  // they compose
```

These mirror Gomega's `Eventually(...).WithTimeout(...).WithPolling(...).WithContext(...)` - they configure the poll Biloba runs under the hood.

#### Acting once: `b.Immediate()` (the escape hatch)

Occasionally you really do want act-once / fail-fast behavior - to assert that something is clickable *right now*, with no waiting.  `b.Immediate()` gives you that:

```go
b.Immediate().Click("#go") // click once; fail immediately if #go isn't ready this instant
```

Treat this as a footgun you reach for rarely.  Acting without polling is the classic way to reintroduce flakiness - the very thing poll-by-default exists to prevent.  When you simply want to bound the wait, prefer `b.WithTimeout(...)` over `b.Immediate()`.

> A matcher is driven by the `Eventually`/`Expect` you wrap it in, so passing any of these knobs to a call that returns a bare matcher is an error - configure the `Eventually`, not the matcher.  That covers the under-applied form of a dual method (`b.WithTimeout(d).Click()` with no selector) and every `Have*`/`Be*`/`Each*` matcher (`b.WithTimeout(d).HaveValue("x")`, `b.Immediate().BeVisible()`): write `Eventually("#x").WithTimeout(d).Should(b.HaveValue("x"))` instead.

#### Which methods honor which knobs

Not every Biloba method polls, so not every method accepts these knobs.  Biloba sorts into four buckets, and misapplying a knob is a loud error (so you find out immediately rather than via a silent no-op):

| Bucket | Examples | `WithTimeout` / `WithContext` | `WithPolling` | `Immediate` |
|---|---|---|---|---|
| **Polling** - actions & value-getters | `Click`, `SetValue`, `Type`, `GetProperty`, `GetValue`, `GetInnerText`, `InvokeOn`, `GetLocation`, `GetTitle`, `GetJSValue` | honored | honored | honored |
| **Waiting commands** - one bounded wait | `Navigate`, the `CaptureScreenshot*` family, `HoldResponse(...).Await()`, `Clock().RunFor` | honored (overrides the built-in deadline) | error | error |
| **Snapshot / state queries** | `HasElement`, `Count`, every `Current*ForEach`, `GetCookies`, `AllRequests` | error | error | error |
| **One-shot mutations & raw JS** | `SetWindowSize`, the `*Immediately` family, `Run`, `RunAsync`, `InstallClock` and the other clock methods | error | error | error |

One handle sits across the buckets: [`b.Pointer()`](#driving-the-pointer-directly) accepts every knob and keeps the view it was made from, because its `MoveToElement` polls with them.  Its `MoveTo`, `Down`, and `Up` dispatch immediately, so the knobs have nothing to configure there and are ignored.

The intuition: a method polls (and accepts every knob) when it is *waiting for the DOM to reach a state*.  A **waiting command** like `Navigate` does a single bounded wait for one event, so it keeps a purpose-built default deadline (~30s for navigation and for [awaiting a held response](#holding-a-response-hostage), ~5s for screenshots, 10s for a [page clock's](#controlling-time) `RunFor`) that `WithTimeout` can override - but there's no repeated probe for `WithPolling` to tune.  A **snapshot** reads "what's true right now" and so never waits; when you want to wait for a snapshot to change, gate it on a polling matcher first (`Eventually(sel).Should(b.HaveCount(n))`, *then* read).  A **one-shot mutation** (and the raw-JS `Run`/`RunAsync`) just does its thing once.

### Capturing Values from Matchers

You'll often need to **wait until something is true, then use the value that made it true**: the block id of the figure frame that finally rendered, the url you finally landed on, the count that finally settled.  The obvious way to write that is to assert, then read:

```go
/* === don't do this === */
Eventually(".figure-frame").Should(b.HaveAttribute("data-block-id", Not(BeEmpty())))
blockID := b.GetAttribute(".figure-frame", "data-block-id").(string)
```

But that reads a moving page twice.  Between the assertion and the getter the app can repaint, replace the node, or re-key it - and you end up holding a value that nothing ever asserted on.  The failure doesn't land here, either: the read succeeds, `blockID` is just empty, and the spec fails two assertions later, somewhere else entirely.

So every Biloba matcher that *reads a value off the page* will also hand you that value - the one from the read that satisfied it.  Chain `.Capture(&target)`:

```go
var blockID string
Eventually(".figure-frame").Should(b.HaveAttribute("data-block-id", Not(BeEmpty())).Capture(&blockID))
```

One poll, one read, and `blockID` holds what the matcher saw when it passed.

**Which matchers can capture.**  If a matcher shows you a value in its failure message, it can give you that value:

| | |
|---|---|
| Contents & classes | `HaveInnerText`, `HaveTextContent`, `HaveText`, `HaveClass`, `HaveAttribute`, `HaveJSONAttribute`, `HaveComputedStyle` |
| Counting | `HaveCount`, `HaveDistinctCount` |
| Properties & values | `HaveProperty`, `HaveValue`, `HaveValueLabel` |
| Collections | `EachHaveInnerText`, `EachHaveTextContent`, `EachHaveProperty`, `EachHaveClass` - these capture the whole slice they asserted over |
| [Geometry](#geometry) | `HaveBoundingBox`, `HaveBoundingBoxes`, `HaveScrollOffset`, `HaveOffsetTopWithin`, `HaveOffsetLeftWithin`, `HaveGapBetween`, `HaveComputedStyleNumeric` |
| [JavaScript](#running-arbitrary-javascript) | `EvaluateTo` |
| [Navigation](#navigation) | `HaveURL`, `HaveTitle` |
| [Cookies & storage](#cookies-and-storage) | `HaveCookie`, `HaveNumCookies`, `HaveLocalStorageItem`, `HaveSessionStorageItem`, `HaveNumLocalStorageItems`, `HaveNumSessionStorageItems` |

`HaveProperty`, `HaveAttribute`, `EachHaveProperty`, and the geometry matchers `HaveOffsetTopWithin`/`HaveOffsetLeftWithin`/`HaveGapBetween` capture in **both** their forms - including the existence-only check, which hands you the value it found while it was checking:

```go
var poster string
Eventually("div.comment").Should(b.HaveProperty("dataset.poster").Capture(&poster))

var posters []string
Eventually("div.comment").Should(b.EachHaveProperty("dataset.poster").Capture(&posters))
```

An existence check has to look at the value to answer, so it hands the value over too - that includes the argument-less `EachHaveInnerText()`/`EachHaveTextContent()`, which route through `EachHaveProperty`'s existence-only form and so capture the whole slice.

Matchers that read **no value** - `Exist`, `BeVisible`, `BeEnabled`, `BeClickable`, `BeChecked`, `BeFocused`, `HaveNothingFocused`, the relational [geometry](#geometry) matchers (`BeAbove`, `Encloses`, `BeInViewport`, …) - and the [actions-as-matchers](#interacting-with-elements) (`Click`, `SetValue`, `Type`, …) keep returning a plain Gomega matcher, so `.Capture` doesn't compile on them.  That's deliberate: there's no value for `Eventually(sel).Should(b.BeVisible().Capture(&x))` to hand back, and a compile error beats a zero value.

Two matchers *do* read something and still keep the plain interface.  [`b.MatchColor`](#geometry) runs JavaScript to normalize both colors, but it's a **sub-matcher** you hand to `HaveComputedStyle` - capture off `HaveComputedStyle` itself and you get the resolved style.  [`b.HaveMadeRequest`](#observing-requests) is a builder-style query rather than a value matcher (it chains `.WithMethod(...)`, like `HaveCookie` chains its refinements); it lists the requests it observed in its failure message, and when you want the request itself, `b.AllRequests().Find(b.RequestMatching(...))` is the same query used as a predicate.

**The rules:**

- **Capture writes only when the matcher matches.**  Under `ShouldNot`/`NotTo` the assertion passes precisely when the matcher *didn't* match, so nothing is captured and your variable keeps its zero value.  If you want the value, capture it with a separate `Should`.
- **While polling, the target is overwritten on every successful attempt.**  So when the assertion finally passes, it holds the value from the attempt that passed.
- **The decode is typed.**  Biloba decodes into your pointer the way `encoding/json` does, so a JavaScript number lands in an `*int` as `3` rather than `float64(3)`, and a JSON object lands in your struct.  No casts, no [`float64` gotcha](#running-arbitrary-javascript).
- **A genuine type mismatch fails fast.**  Capturing a string into an `*int` can never come true, so Biloba stops the poll immediately (via Gomega's `StopTrying`) instead of burning the timeout to tell you about a bug in your spec.
- **You can narrow a JavaScript object, but not one of Biloba's structs.**  Capturing a JSON object into a struct that picks out only the fields you care about is a normal, supported thing to do (that's the [`HaveJSONAttribute`](#properties) case).  Capturing a `Box`, `ScrollOffset`, `BoxDelta`, or `Cookie` into a *different* struct is rejected instead: those structs share field names and carry no json tags, so a `Box` would otherwise decode into a `ScrollOffset` in silence, filling `Top`/`Left` and zeroing the rest.  Capture into the matching type (or into an `any`) and read the fields you want off it.
- **`.Capture(&x)` returns a *new* matcher and leaves the original alone.**  So a matcher stashed in a variable can be reused with different targets without the second capture stealing the first's - `Eventually("#a").Should(m.Capture(&idA))` followed by `Eventually("#b").Should(m.Capture(&idB))` does what it looks like.  `HaveCookie`'s `.Capture` behaves the same way, and composes with the `.WithX` refinements in either order.
- `target` must be a non-nil pointer.

**Telling "absent" apart from "zero".**  Because the decode follows `encoding/json`, a JavaScript `null`/`undefined` lands in your target as the Go zero value - so a plain `*string` collapses "the attribute isn't there" and "the attribute is there and empty" into the same `""`.  When that distinction is the point - it usually is under [`b.AllowMissing`](#properties) - decode into a *pointer to a pointer*: absent leaves it `nil`, present allocates.

```go
var key *string
b.GetAttribute(".mark", b.AllowMissing("data-key"), &key)
// key == nil               -> the attribute is absent
// key != nil && *key == "" -> the attribute is present and empty
```

This is guaranteed, not incidental.  It works for every type (`**float64`, `**bool`, `**MyStruct`) and for both `.Capture` and the getters' trailing pointer - they share the same decode.  And it's re-evaluated on every observation, so a poll watching an absent → present transition sets the pointer non-nil on the attempt that actually sees the value, and an observation that goes back to absent sets it back to `nil`.

**One asymmetry to keep in mind:** [`b.EvaluateTo`](#running-arbitrary-javascript) hands its sub-matcher the **raw** JSON-decoded value - a `[]any` of `map[string]any` - while `Capture` gives you the typed value.  So you match with `HaveKeyWithValue` and capture into your struct slice:

```go
type SaveEntry struct {
	Status string `json:"status"`
	Seq    int    `json:"seq"`
}

var log []SaveEntry
Eventually(`window.__saveLog`).Should(b.EvaluateTo(ContainElement(HaveKeyWithValue("status", "saved"))).Capture(&log))
Ω(log[0].Seq).Should(Equal(1))
```

Finally, the same decode rules power an **optional trailing pointer** on the value-getters - `GetProperty`, `GetAttribute`, `GetValue`, `GetValueLabel`, and their `Current*ForEach` snapshots - just like [`b.Run`](#running-arbitrary-javascript) and `b.GetJSValue` have always had:

```go
var width int
b.GetProperty("#row", "offsetWidth", &width)   // width == 3, not float64(3)

var names []string
b.CurrentPropertyForEach(".notice", "dataset.name", &names)
```

The value is still returned as before, so this is purely additive - it just saves you the type assertion.

### Existence, Counting, Visibility, and Interactibility

You can check if a tab has an element matching `selector` using  `b.Exist()` which returns a matcher:

```go
Expect(selector).To(b.Exist()) // assert that the element is there right now
Eventually(selector).Should(b.Exist()) // assert that the element exists, eventually
```

if you want to assert the existence of `selector` on a different tab you would:

```go
Eventually(selector).Should(tab.Exist())
```

note that we use `tab`'s `Exist()` matcher here instead of the reusable root tab `b`.

`Exist()` is as simple as it gets - it succeeds if the `selector` query returns an element.

---

You can count the number of elements that match a selector with:

```go
b.Count(selector)
```

but be aware - this returns its result immediately without polling.  If you need to wait for the DOM to settle and make sure some concrete number of elemnts are present use `HaveCount()`:

```go
Expect("a").To(b.HaveCount(7))
Eventually("img.thumbnail").Should(b.HaveCount(BeNumerically(">", 10)))
```

if no elements match the `selector`, `Count/HaveCount` return `0`.  Obviously.

That "obviously" has a sharp edge when you assert an **upper bound**: `Eventually(".row").Should(b.HaveCount(BeNumerically("<=", 3)))` is satisfied by *zero* rows, so it passes instantly on a page that never rendered the list at all - usually the very failure you were guarding against.  Zero really is `<= 3`, so when you mean "some, but not too many", say both halves:

```go
Eventually(".row").Should(b.HaveCount(And(BeNumerically(">", 0), BeNumerically("<=", 3))))
```

`HaveCount` and `HaveDistinctCount` [capture](#capturing-values-from-matchers), so when you need the settled count afterwards take it from the assertion rather than re-reading with `b.Count`:

```go
var n int
Eventually(".row").Should(b.HaveCount(BeNumerically(">", 0)).Capture(&n))
```

Sometimes the raw count over-counts: a DOM that transiently double-paints a node re-renders the same logical thing twice, and `HaveCount(3)` flakes against a stray fourth copy.  When the nodes carry a stable key (a `data-*` attribute), assert on the number of **distinct** keys instead with `b.HaveDistinctCount(attribute, expected)` - it counts the distinct values the attribute takes across all matches (`expected` is an integer or a Gomega matcher):

```go
Eventually(".mark").Should(b.HaveDistinctCount("data-key", 3))            // three unique keys, duplicates and all
Eventually(".mark").Should(b.HaveDistinctCount("data-key", BeNumerically(">=", 3)))
```

---

To assert that an element is visible use `BeVisible()`:

```go
Eventually(selector).Should(b.BeVisible())
```

Biloba's visibility check performs the following javascript as one atomic unit:

- query the selector and grab the first matching element
- fail if no element is returned (validate existence)
- check the element's visibility and return the result

Biloba's visibility check is simple and pragmatic.  The element must satisfy:

```js
el.offsetWidth > 0 || el.offsetHeight > 0 || el.offsetParent != null
```

This will catch cases where the DOM element has `display:none` or if its parent is hidden.  An element with no size at all that is still part of the layout (an empty `<div>`, say) has an `offsetParent`, so it counts as visible.  It will not cover the case where the DOM element has `visibility:hidden`, is transparent, is off-screen, or is occluded by some other element.

Since `BeVisible()` validates existence you do not need to have an `Eventually(selector).Should(b.Exist())` before checking `BeVisible()`

`BeVisible()` operates on the **first** element found by `selector`.  To assert that **every** matching element is visible use `EachBeVisible()` (it requires **at least one** match and that every match be visible - it fails, rather than passing vacuously, when nothing matches):

```go
Eventually(selector).Should(b.EachBeVisible())
```

---

To assert that an element can be interacted with use `BeEnabled()`:

```go
Eventually(selector).Should(b.BeEnabled())
```

This performs the following javascript as one atomic unit:

- query the selector and grab the first matching element
- fail if no element is returned (validate existence)
- check that the element is not disabled and return the result

Biloba's disabled check is simply:

```js
!el.disabled && !el.matches(":disabled")
```

The `:disabled` half is what catches a control that has no `disabled` attribute of its own but sits inside a `<fieldset disabled>` (the fieldset's first `<legend>` is exempt, as in the browser).  Every action that requires an enabled element - `Click`, `SetValue`, and the rest, in fast and realistic mode - refuses such a control.

As with `BeVisible()` you don't need to assert existence before asserting `BeEnabled()` - existence is implicitly validated by `BeEnabled()`

`BeEnabled()` operates on the **first** element found by `selector`.  To assert that **every** matching element is enabled use `EachBeEnabled()` (it requires **at least one** match and that every match be enabled - it fails, rather than passing vacuously, when nothing matches):

```go
Eventually(selector).Should(b.EachBeEnabled())
```

---

`BeVisible()` checks that an element is rendered - but an element can be visible and still be impossible to actually click: another element might be sitting on top of it (a modal overlay, a sticky header, a transparent catch-all), or it might be scrolled out of view.  To assert that an element could really receive a click use `BeClickable()`:

```go
Eventually(selector).Should(b.BeClickable())
```

This performs the following javascript as one atomic unit:

- query the selector and grab the first matching element
- fail if no element is returned (validate existence)
- fail if the element is not visible or is disabled
- compute the element's center point and check that `document.elementFromPoint(...)` returns that element (or a descendant) - i.e. nothing is covering it - and that the center lies within the viewport

Because `elementFromPoint` is synchronous this stays a single atomic check with no extra roundtrips, and - true to Biloba's [pragmatism](#pragmatism-how-biloba-interacts-with-the-dom) - it is deterministic and fails fast: it does **not** wait for animations to settle.

`BeClickable()` is a guard you opt into.  Biloba's plain `Click()` does **not** run this check - it dispatches `el.click()` directly and will happily click an element that is covered or off-screen (that's the fast, pragmatic default).  Use `BeClickable()` when you specifically want to catch occlusion, or use [realistic interactions](#realistic-interactions) when you want a click that actually routes around it.

### Contents and Classes

You can get the `innerText` of an element with `GetInnerText()`:

```go
text := b.GetInnerText(selector) //returns string
```

Like all of Biloba's value-getters, `GetInnerText` [polls](#interacting-with-elements): it waits until an element matching `selector` is present, then returns its `innerText` (an empty `innerText` is a perfectly valid result - it does not wait for the text to become non-empty).  If the element never appears it times out and fails the spec.  If you want to make an assertion on the text - and, especially, if you want to poll until the text matches an assertion - use `HaveInnerText()`:

```go
Eventually(selector).Should(b.HaveInnerText("Expected text goes here"))
```

you can pass `b.HaveInnerText` a string to require an exact match, or an appropriate Gomega Matcher:


```go
Eventually(selector).Should(b.HaveInnerText(ContainSubstring("text")))
Eventually(selector).Should(b.HaveInnerText(HavePrefix("Expected")))
//etc...
```

Both `HaveInnerText` and `GetInnerText` always operate on the **first** element matching `selector.

`HaveInnerText` requires an _exact_ match (modulo any Gomega matcher you provide).  This can be annoying when templating introduces incidental whitespace - leading/trailing spaces, newlines, or runs of spaces that you don't care about.  For those cases reach for `HaveText()`, which trims and collapses all internal whitespace runs down to single spaces _before_ matching:

```go
//if the element's innerText is "\n  Hello   there\n\n  Biloba!\n"
Eventually(selector).Should(b.HaveText("Hello there Biloba!")) //passes
Eventually(selector).Should(b.HaveText(ContainSubstring("there Biloba"))) //passes
```

Like `HaveInnerText`, `HaveText` accepts either a string (for an exact, post-normalization match) or a Gomega matcher, and operates on the **first** element matching `selector`.

`innerText` reflects the _rendered_ text - it depends on layout and CSS - which is exactly what you want when you're asserting on what the user actually sees.  But it has a sharp edge in headless Chrome: because it's computed from layout, freshly-added or just-changed dynamic content can come back stale or partial before a paint settles - and an `Eventually(...).Should(b.HaveInnerText(...))` can then spin until it times out even though the content is plainly in the DOM.  For those cases reach for `GetTextContent()`/`HaveTextContent()` (and `CurrentTextContentForEach()`/`EachHaveTextContent()`), which read the element's `textContent` instead - computed straight from the DOM tree, so it's layout-independent and robust against that timing:

```go
text := b.GetTextContent(selector) //returns string
Eventually(selector).Should(b.HaveTextContent("Expected text goes here"))
Eventually(selector).Should(b.HaveTextContent(ContainSubstring("text")))
```

The tradeoff: `textContent` is _not_ the rendered text.  It includes the text of hidden elements and of `<script>`/`<style>` tags, does not collapse whitespace, and does not reflect CSS `text-transform`.  So reach for `GetInnerText`/`HaveInnerText` (or `HaveText`) when you specifically want the visible, normalized text, and reach for `GetTextContent`/`HaveTextContent` (or a plain existence assertion) when you want a robust check on dynamic content.  The whole `TextContent` family mirrors the `InnerText` family exactly, including the `ForEach`/`Each` variants below.

You can fetch the content for a bunch of elements simultaneously with `CurrentInnerTextForEach()`:

```go
texts := b.CurrentInnerTextForEach(selector) // returns []string
```

returns a slice of strings for all elements matching selector.  For example:

```go
list := b.CurrentInnerTextForEach("ol.movies li")
```

will return the individual inner texts for each list element under all `<ol>`s with class `movies`.  If no elements are found `list` will be an empty slice.  The `Current*ForEach` getters are **snapshots** - they read the matches as they are *right now* and never poll.  When the elements appear asynchronously, gate on their count first with `Eventually("ol.movies li").Should(b.HaveCount(n))` and *then* read - but be careful to avoid flakes here as the DOM may have changed between the two atomic operations.

That "empty slice when nothing matches" is a timing hazard, and it is also a **vacuity** hazard: an empty slice satisfies every negated collection matcher.

```go
/* === passes when zero rows rendered === */
Expect(b.CurrentInnerTextForEach(".row")).NotTo(ContainElement("Error"))
```

A spec that meant "none of the rows says Error" has quietly become "there were no rows" - the white-screen failure it was written to catch.  The `HaveCount` gate fixes both problems at once; it's what gives the negation something to be about:

```go
Eventually(".row").Should(b.HaveCount(3))
Expect(b.CurrentInnerTextForEach(".row")).NotTo(ContainElement("Error"))
```

(The positive direction is already safe: Gomega's `HaveEach` errors on an empty slice rather than passing, and Biloba's own `Each*` matchers fail on zero matches - see below.)

You can assert on the set of inner texts with `b.EachHaveInnerText()` like so:

```go
Expect(selector).To(b.EachHaveInnerText("A", "B", "C")) //uses Gomega's HaveExactElements matcher to assert the texts match, in order
Eventually(selector).Should(b.EachHaveInnerText(ContainElement("B"))) //passes the entire slice to the matcher
```

The slice your matcher receives is a `[]string` - the same slice `CurrentInnerTextForEach` returns (and `EachHaveTextContent` does the same with `CurrentTextContentForEach`).  So `Equal([]string{...})` and `HaveExactElements(...)` both mean what they look like they mean:

```go
Eventually(selector).Should(b.EachHaveInnerText(Equal([]string{"A", "B", "C"})))
Eventually(selector).Should(b.EachHaveInnerText(HaveExactElements("A", "B", "C")))
```

(The generic [`EachHaveProperty`](#properties) hands your matcher the raw `[]any` instead.)

use `b.EachHaveInnerText` with `Eventually` in lieu of `CurrentInnerTextForEach` if you want to poll and assert that the inner texts of these DOM elements eventually match your expectation - this approach gives you an atomic operation that is less susceptible to flakiness.  And if you need the texts themselves afterwards, [capture](#capturing-values-from-matchers) them off the assertion instead of following up with a snapshot read:

```go
var texts []string
Eventually("ol.movies li").Should(b.EachHaveInnerText(ContainElement("Arrival")).Capture(&texts))
```

Like every `Each*` matcher, `EachHaveInnerText` requires **at least one** match: it fails (rather than passing vacuously) when nothing matches, which keeps it honest under `Eventually`/`Consistently`.  To assert that *nothing* matches a selector, use `Eventually(selector).Should(b.HaveCount(0))` (or `ShouldNot(b.Exist())`) instead.

**Two text-assertion recipes worth knowing**:

- *The ordered collection of an element group's text* - assert the visible text of every match, in document order - is exactly `EachHaveInnerText` with a slice (or `EachHaveTextContent` for the layout-independent variant): `Expect(".step").To(b.EachHaveInnerText("Pick", "Pay", "Done"))`.
- *Negation - "no element (in this scope) says X"* - is cleanest as a [text locator](#selecting-by-locator) + `ShouldNot(b.Exist())`, rather than a JS scan.  Scope it with `.Within` when you only care about a region - **and anchor the scope first**:

  ```go
  Eventually("#published-list").Should(b.Exist())     // the anchor: prove the scope is really there
  Consistently(b.ByTextContains("Draft").Within("#published-list")).ShouldNot(b.Exist())
  ```

  The anchor earns its keep.  A locator whose `.Within`/`.Containing` scope doesn't resolve [matches nothing](#selecting-by-locator) - so if `#published-list` never renders, the unanchored `Consistently` passes instantly and keeps passing for its full duration, having observed nothing at all.  That's the white-screen failure this guard exists to catch, sailing right through it.  Anchor every scoped negation, and `Consistently` most of all: a long green `Consistently` reads like *more* evidence when it can be none.

---

You can assert that an element has a given set of CSS classes using the `HaveClass()` matcher.  You can either pass `HaveClass` a Gomega matcher or a string.  The matcher will receive the entire list of classes associated with the object as a slice of strings.  That means you can do things like:

```go
Expect(selector).To(b.HaveClass(ConsistOf("blue", "heading", "published")))
Expect(selector).To(b.HaveClass(ContainElements("blue", "heading")))
```

When passed a single string:

```go
Eventually(selector).Should(b.HaveClass("published"))
```

the behavior is equivalent to:

```go
Eventually(selector).Should(b.HaveClass(ContainElement("published")))
```

i.e. the class list should include `published`.  `HaveClass` always operates on the **first** element found by `selector`.

To assert that **every** matching element has a given class use `EachHaveClass(string)` (it requires **at least one** match and that every match have the class - it fails, rather than passing vacuously, when nothing matches):

```go
Eventually(selector).Should(b.EachHaveClass("published"))
```

---

A handful of additional matchers cover common assertions on the **first** element matching `selector`:

`HaveAttribute()` asserts on an element's HTML _attribute_ (via `getAttribute`).  This is distinct from `HaveProperty` ([below](#properties)), which asserts on a javascript _property_ - the two frequently diverge (e.g. the `href` attribute is the raw `"/about"` whereas the `href` property is the resolved absolute URL).  Pass just a name to assert the attribute exists, or a name and an expected value (string or Gomega matcher):

```go
Eventually(selector).Should(b.HaveAttribute("href")) //the attribute is present
Eventually(selector).Should(b.HaveAttribute("href", "/about")) //exact value
Eventually(selector).Should(b.HaveAttribute("href", HaveSuffix("about"))) //matcher
```

When you want an attribute value in a Go variable for *control-flow* (rather than to assert on) use the getter `b.GetAttribute(selector, name)` - the attribute sibling of [`b.GetProperty`](#properties).  It returns the raw markup attribute as type `any`:

```go
href := b.GetAttribute("#link", "href") // "/about" - the raw attribute, not the resolved property
theme := b.GetAttribute("html", "data-theme")
```

Pass an optional trailing pointer and Biloba decodes for you, so you don't have to type-assert (the value is still returned as well):

```go
var href string
b.GetAttribute("#link", "href", &href)
```

And when you're waiting for the attribute *and* want its value, don't do both.  `HaveAttribute` [captures](#capturing-values-from-matchers), in either form:

```go
var blockID string
Eventually(".figure-frame").Should(b.HaveAttribute("data-block-id", Not(BeEmpty())).Capture(&blockID))
```

Like the property getters, `GetAttribute` is a **two-axis** poller: it waits until an element matching `selector` is present **and** the named attribute is present, then returns it.  If you want an *absent* attribute to come back as `nil` rather than blocking the poll, wrap the name in [`b.AllowMissing`](#properties):

```go
b.GetAttribute("#link", b.AllowMissing("data-role")) // nil if data-role isn't set, no waiting
```

`AllowMissing`'s whole point is to make absence a *value* rather than a timeout, so don't throw that value away on the decode: a plain `*string` target turns an absent attribute into `""`, which is also what a present-but-empty attribute gives you.  Decode into a [pointer to a pointer](#capturing-values-from-matchers) to keep the two apart:

```go
var role *string
b.GetAttribute("#link", b.AllowMissing("data-role"), &role) // role == nil when the attribute is absent
```

To fetch several attributes from one element at once use `b.GetAttributes(selector, names...)`, which returns a [`Properties`](#properties) map (and polls the same way, with `AllowMissing` available per name):

```go
a := b.GetAttributes("#link", "href", "data-role")
a.GetString("href") // "/about"
```

`b.CurrentAttributeForEach(selector, name)` is the **snapshot** for-each variant: it returns a `[]any` with the attribute for every matching element *right now* (`nil` entries where the attribute is absent, an empty slice when nothing matches) - mirroring `b.CurrentPropertyForEach`.  Its plural sibling `b.CurrentAttributesForEach(selector, names...)` returns a [`SliceOfProperties`](#properties).  Neither polls (there is no `AllowMissing` axis), so gate on a count first when the elements appear asynchronously:

```go
Expect(b.CurrentAttributeForEach(".notice", "data-name")).To(HaveExactElements("henry", "bob", BeNil()))
```

When an attribute holds a **JSON blob** - a widget serializing its state into `data-widget-state`, say - decode it in one step instead of hand-rolling a `Run` + `JSON.parse`.  `b.GetJSONAttribute(selector, attribute, &out)` polls until the element is present, the attribute is set, **and** its value parses as JSON, then decodes into `out` (a pointer, exactly like the pointer form of [`b.Run`](#running-arbitrary-javascript)).  Because it's a matcher poll under the hood, it retries cleanly through a mid-render change - you never read a half-written blob:

```go
var state struct {
	Open  bool `json:"open"`
	Count int  `json:"count"`
}
b.GetJSONAttribute("#widget", "data-widget-state", &state)
```

Its matcher sibling `b.HaveJSONAttribute(attribute, matcher)` parses the attribute and hands the decoded value (a `map[string]any`/`[]any`/`float64`, as `encoding/json` produces for an `interface{}`) to `matcher`, so it composes with Gomega and `gstruct`:

```go
Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("open", true)))
Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state",
	gstruct.MatchKeys(gstruct.IgnoreExtras, gstruct.Keys{"count": BeNumerically(">", 0)})))
```

`BeChecked()` asserts that a checkbox or radio button is checked (it's sugar for `b.HaveProperty("checked", true)`):

```go
Eventually("input[type='checkbox']").Should(b.BeChecked())
Eventually("input[type='radio']").ShouldNot(b.BeChecked())
```

`BeFocused()` asserts that the element is the document's `activeElement`:

```go
Eventually(selector).Should(b.BeFocused())
```

`HaveNothingFocused()` is the page-level counterpart: it passes when the document's `activeElement` is `null` or the `<body>`, which is what a page reports when nothing has focus.  The actual is the tab, as with `HaveTitle`:

```go
Eventually(b).Should(b.HaveNothingFocused())
```

A focused `<iframe>` counts as something, so the matcher fails.  The failure names the element that holds focus, for example `Expected nothing to be focused, but <input#name.search> has focus`.

`HaveComputedStyle(property, expected)` asserts on the element's computed CSS style (via `getComputedStyle`).  Biloba's notion of visibility is deliberately pragmatic (a non-zero `offsetWidth` or `offsetHeight`, or an `offsetParent`) - when you need to assert on an explicit style use `HaveComputedStyle`.  `expected` can be a string or a Gomega matcher:

```go
Eventually(selector).Should(b.HaveComputedStyle("display", "none"))
Eventually(selector).Should(b.HaveComputedStyle("color", "rgb(255, 0, 0)"))
Eventually(selector).Should(b.HaveComputedStyle("color", ContainSubstring("255")))
```

When you need the resolved value itself — to do Go-side math on it (relative luminance, hex→RGB, resolving a design-token custom property) — reach for the getter counterpart `b.GetComputedStyle(selector, property)`.  It polls until the element is present and hands you the computed value as a string.  Property names follow `getPropertyValue` semantics (kebab-case, and CSS custom properties resolve too):

```go
hex := b.GetComputedStyle(".rail", "--stage")   // -> "#DCE4E1"
z := b.GetComputedStyle(selector, "z-index")     // -> "7"
```

When the value is **numeric** and you were only going to strip the `px` and `parseFloat` it, skip the dance: `b.GetComputedStyleNumeric(selector, property)` returns the leading number as a `float64` (`"16px"` → `16`, a unitless `z-index` → `7`), and `b.HaveComputedStyleNumeric(property, expected)` is its matcher counterpart (a plain number compares with `BeNumerically`, so `7` matches the `float64` the getter produces).  A non-numeric value (`"none"`, `"auto"`) fails rather than waiting:

```go
pad := b.GetComputedStyleNumeric("#card", "padding-top")   // 24
Eventually("#panel").Should(b.HaveComputedStyleNumeric("width", BeNumerically(">", 320)))
```

**Comparing colors** across syntaxes is its own small trap: a design token resolves to a `var()` chain while `getComputedStyle` yields a resolved `rgb(...)`, so a naive string compare fails even when the colors are identical.  `b.NormalizeColor(color)` normalizes *any* CSS `<color>` — named, hex, or a `var(--token)` chain (resolved against the document's `:root`-scoped custom properties) — to canonical `rgb()`/`rgba()`.  It takes no selector and reads no element of the page under test — it's a pure transform of a color string (the `var()` resolution works by briefly appending a throwaway `<span>` to `<body>` and reading its computed color):

```go
b.NormalizeColor("var(--tok-teal)")   // -> "rgb(20, 184, 166)"
b.NormalizeColor("teal")              // -> "rgb(0, 128, 128)"
```

And `b.MatchColor(x)` is a matcher that normalizes **both** sides before comparing — pass it as the expected argument to `HaveComputedStyle` so a token matches a computed color regardless of how each is written:

```go
Eventually(".leader path").Should(b.HaveComputedStyle("stroke", b.MatchColor("var(--tok-teal)")))
Expect(".badge").To(b.HaveComputedStyle("background-color", b.MatchColor("#14b8a6")))
```

`NormalizeColor` is a one-shot snapshot (a pure transform that rejects the poll knobs); `GetComputedStyleNumeric` polls like the other getters.

To assert that two elements share a style, use `b.HaveSameComputedStyleAs(otherSelector, properties...)` rather than comparing two `GetComputedStyle` reads, which can see the page at two different moments.  It reads every named property on both elements in one probe, trims surrounding whitespace (custom properties can come back with a leading space), and passes once every property agrees.  The failure lists each property that differs with both values, and a missing element on either side is an error naming which:

```go
Eventually("#title").Should(b.HaveSameComputedStyleAs("#subtitle", "font-family"))
Eventually(".card .body").Should(b.HaveSameComputedStyleAs(".card .footer", "padding-left", "padding-right", "--accent"))
```

When the two sides keep the value under different names, pass `b.StylePair(here, there)` in place of a name: `here` is read on the subject and `there` on the other element.  Names and pairs mix freely, and a differing pair is reported under both names (`--sc / --c: "teal" vs "navy"`):

```go
Eventually("span.mark").Should(b.HaveSameComputedStyleAs(".card", b.StylePair("--sc", "--c")))
Eventually("svg.ring").Should(b.HaveSameComputedStyleAs(".card", b.StylePair("stroke", "--c"), "opacity"))
```

It reads two values per property rather than one, so it has no `.Capture`; read a value with `GetComputedStyle` when you need it.

#### Computed style on pseudo-elements

A `::before` that draws an icon, a `::marker` that colours a bullet, a `::placeholder`, a `::selection` highlight - none of these are elements, so no selector reaches them, but `getComputedStyle(el, "::before")` reads them.  Point a `Locator` at one with `.PseudoElement(name)`, and the computed-style methods read it:

```go
card := b.ByCSS("#card")
Expect(b.GetComputedStyle(card.PseudoElement("::before"), "content")).To(Equal(`"★"`))
Eventually(card.PseudoElement("::before")).Should(b.HaveComputedStyle("color", b.MatchColor("var(--accent)")))
Eventually(card.PseudoElement("::after")).Should(b.HaveSameComputedStyleAs("#card", "color"))   // a pseudo-element against its host
Eventually("#card").Should(b.HaveSameComputedStyleAs(card.PseudoElement("::before"), "color"))   // or on the other side
```

`.PseudoElement` applies to whichever element the rest of the locator resolves (after `.Nth` and the filters), calling it again replaces the name, and the locator prints as `css=#card::before` in failure messages.  The name goes straight to `getComputedStyle`, so it is whatever Chrome resolves there; it has to start with `::` and anything else fails the test as soon as the locator is used.

Only `GetComputedStyle`, `GetComputedStyleNumeric`, `HaveComputedStyle` (with `MatchColor` too), `HaveComputedStyleNumeric`, and either side of `HaveSameComputedStyleAs` accept a pseudo-element locator.  A pseudo-element is not a node, so every other method - `Click`, `GetBoundingBox`, `HaveInnerText`, `Exist`, a `Within` scope, an `And` operand - refuses one, and says so at once (naming the pseudo-element) rather than waiting out the timeout.  That holds wherever the pseudo-element appears - the other side of a geometry matcher, a drag target, an upload input, a frame query - even when the selector it is paired with matches nothing.

What Chrome answers is Chrome's call.  Biloba's specs pin this much, and it can differ from one Chrome release to the next:

- `::before` and `::after` resolve for any element.  One the page does not generate reads as the defaults (`content` is `none`).
- `::marker` (an `<li>`), `::placeholder` (an `<input>`), `::selection`, `::first-line` and `::backdrop` (a modal `<dialog>`) resolve with the author's styles.
- `::highlight(name)` resolves from the registry (`CSS.highlights`), whichever element you ask: an unregistered name reads as the defaults.
- A name Chrome does not recognise (`::not-a-pseudo`) is not an error: every property reads as an empty string.  A spec that asserts on a pseudo-element it misspelled passes or fails on the empty string, so assert on something the real pseudo-element would have.

### Properties

Biloba provides a bunch of methods for getting, setting, and asserting on properties:

You use `GetProperty/SetProperty/HaveProperty` to work with a **single** property on a **single** element (the first returned by `selector`).  You use `CurrentPropertyForEach/SetPropertyForEachImmediately/EachHaveProperty` to work with a **single** property for **all** elements matching `selector`.  You use `GetProperties` to fetch **multiple** properties for a **single** element and `CurrentPropertiesForEach` to fetch **multiple** properties for **all** elements matching `selector`.

All of these methods follow the following rules:

- The **single**-element getters and setters (`GetProperty`, `GetProperties`, `SetProperty`) [poll](#interacting-with-elements).  The getters poll until the element is present *and every named property is defined* (see [`AllowMissing`](#properties) below for the escape hatch); `SetProperty` polls until the element exists and the property is settable.  They fail the spec only if the deadline passes.
- The plural `Current*ForEach` getters are **snapshots** - they read whatever matches *right now* and never poll.  They return an empty slice if no element matches; otherwise a slice matching the number of elements found, with `nil` standing in for any element that lacks the requested property.  Gate on a count first (`Eventually(sel).Should(b.HaveCount(n))`) when the elements appear asynchronously.
- `SetPropertyForEachImmediately` acts on the current set immediately (no poll, no matcher form) - its `*Immediately` suffix is a deliberate "make sure you mean it" smell.
- `GetProperty` and `CurrentPropertyForEach` accept an **optional trailing pointer** to decode into, so you don't have to type-assert or worry about `float64` (see [Capturing values from matchers](#capturing-values-from-matchers)).  The value is still returned as well.
- All methods support `.` property delimiters.  For example you can access `data` attributes using `dataset.key`.  `Set*` methods will fail if the delimiter chain cannot be traversed (e.g. setting `foo.bar.baz` fails if either `foo` or `bar` are not defined on the element.  But `dataset.newKey` will succeed as `dataset` _is_ defined).  The snapshot `Current*ForEach` getters do not fail, but simply return `nil` if the delimiter chain cannot be traversed.
- All properties are returned from JavaScript without type conversions: numbers will be `float64`, booleans will be `bool`, and strings will be `string`.  Arrays will be `[]any` and maps `[any]any`.  Anything `null`/`undefined` will be `nil`.  There are, however, two exceptions:
	- JavaScript properties that are [iterable](https://developer.mozilla.org/en-US/docs/Web/JavaScript/Reference/Iteration_protocols) will be turned into `[]any` when returned (this allows `GetProperty(selector, "classList")` to return a slice).  
	- JavaScript properties of type `DOMStringMap` will be turned into `map[any]any` - this allows you get all `data` attributes via `GetProperty(selector, "dataset")`.

Let's show these in use to cover some additional nuances.  You can get any JavaScript property defined on an element via `GetProperty()` for example:

```go
property := b.GetProperty(selector, "href") //returns type any
```

this returns the property value of the **first** element matching `selector`.  The value will have type `any` and the actual type will depend on what was stored in the property in JavaScript.  `GetProperty` polls: it waits until an element matching `selector` is present **and** the requested property is defined, then returns it (failing the spec only if the deadline passes).

Pass a trailing pointer if you'd rather have it typed:

```go
var width int
b.GetProperty("#row", "offsetWidth", &width) // 3, not float64(3) - no cast needed
```

That "and the property is defined" axis has a **sharp edge** worth knowing: a property that simply doesn't exist on the element *type* - asking for `disabled` on a `<div>`, say, where `"disabled" in div` is `false` - never becomes defined, so the poll will block until it times out.  When you genuinely expect a property may be absent, wrap its name in [`b.AllowMissing`](#properties) (below) to get the old return-`nil`-immediately behavior:

```go
b.GetProperty("div.comment", b.AllowMissing("dataset.poster")) // nil if it's absent, no waiting
```

As with attributes, decode an `AllowMissing` property into a [pointer to a pointer](#capturing-values-from-matchers) when you need to tell "absent" apart from the zero value:

```go
var poster *string
b.GetProperty("div.comment", b.AllowMissing("dataset.poster"), &poster) // poster == nil when it's absent
```

You can fetch subproperties using `.` notation:

```go
property := b.GetProperty(selector, "dataset.name") //returns any
```

will return the `data-name` attribute defined on the element.

To make assertions on properties, and to poll, use the `HaveProperty` matcher.  There are two ways to use `HaveProperty` - to check that the property is defined at all simply provide the property:

```go
Eventually(selector).Should(b.HaveProperty("href"))
Eventually(selector).ShouldNot(b.HaveProperty("dataset.name"))
```

To assert on the _value_ of the property, you can pass in a second argument. If you pass in a Gomega matcher, the returned property value will be matched against it (which can be a convenient way to not have to worry about types and let Gomega deal with them for you).  Alternatively you can pass in anything else to perform a `DeepEqual` match:

```go
Eventually(selector).Should(b.HaveProperty("href", HaveSuffix("toc.html"))) //an assertion on a string
Eventually(selector).Should(b.HaveProperty("hidden", BeFalse())) //an assertion on a bool
Eventually(selector).Should(b.HaveProperty("classList", HaveKeyWithValue("0", "blue"))) //an assertion on a map
Eventually(selector).Should(b.HaveProperty("dataset.name", "henry")) // an assertion on a string
Eventually(selector).Should(b.HaveProperty("dataset.missing", BeNil())) // an assertion on an undefined property
```

You can also set properties with `b.SetProperty()`.  When passed three arguments `b.SetProperty` acts (and, like Biloba's other actions, [polls by default](#interacting-with-elements) until the element exists and the property is settable):

```go
b.SetProperty(selector, "href", "http://www.example.com/")
b.SetProperty(selector, "dataset.name", "Bob")
```

when passed two arguments, it returns a matcher that you can poll yourself:

```go
Eventually(selector).Should(b.SetProperty("dataset.name", "George"))
```

`SetProperty` fails if a delimited property (e.g. `foo.bar.baz`) can't be accessed.

To operate on every element returned by the `selector` use `CurrentPropertyForEach/EachHaveProperty/SetPropertyForEachImmediately`.  Here's how they work:

```go
b.CurrentPropertyForEach(".notice", "id")
```

will return a **snapshot** **slice** of type `[]any` that contains the `id` property of all elements matching the `.notice` selector *right now* (no polling).  If no elements are found, an empty slice is returned.  If any elements don't have the requested property, the value in the slice for that element will be `nil`.  You can make assertions on the returned value like so:

```go
Expect(b.CurrentPropertyForEach(".notice", "id")).To(HaveExactElements("A", BeNil(), "C"))
Expect(b.CurrentPropertyForEach(".notice", "dataset.name")).To(ContainElement("Bob"))
Expect(b.CurrentPropertyForEach(".does-not-exist", "foo")).To(BeEmpty())
```

(note that you must use `BeNil` instead of `nil` in Gomega's collection matchers)

Alternatively, you can use `EachHaveProperty` to make an assertion directly and/or to poll:

```go
//assert that every .notice has a dataset.name defined on it
Eventually(".notice").Should(b.EachHaveProperty("dataset.name"))

//require an exact match - note that you can specify nil to assert that an element does not have this property
Eventually(".notice").Should(b.EachHaveProperty("dataset.name", "Bob", "George", nil, "John"))

//use a matcher - this ensures that there are is at least a .notice with name Bob and one with name George
Eventually(".notice").Should(b.EachHaveProperty("dataset.name", ContainElements("Bob", "George")))

//if you don't care about order, use ConsistOf 
Eventually(".notice").Should(b.EachHaveProperty("dataset.name", ConsistOf(BeNil(), "John", "Bob", "George")))

// if you want all attribute values to be the same, use Gomega's `HaveEach`:
Eventually(".notice").Should(b.EachHaveProperty("disabled", HaveEach(BeFalse())))
```

The slice your matcher receives is the **raw** JSON-decoded `[]any` Chrome handed back, not a typed slice - properties are heterogeneous, so there's nothing honest to convert them to.  That means `Equal([]string{...})` will always fail here, even against a slice whose contents render identically: Gomega's `Equal` compares dynamic types, and `[]any` is not `[]string`.  When you want to pin order and length, reach for the element-wise `HaveExactElements` instead (`ContainElement`/`ConsistOf`/`HaveEach` are all fine as well - they compare element by element).  [Capturing](#capturing-values-from-matchers) is unaffected: it goes through the JSON decode, so a `*[]string` target works even though the matcher saw `[]any`:

```go
var names []string
Eventually(".notice").Should(b.EachHaveProperty("dataset.name", HaveExactElements("Bob", "George", BeNil(), "John")).Capture(&names))
//names is []string{"Bob", "George", "", "John"} - the JSON decode turns the absent property into the zero value
```

That's the same shape as [`b.EvaluateTo`](#running-arbitrary-javascript) - the sub-matcher sees the raw JSON-decoded value while `Capture` types it for you.  The text specializations [`EachHaveInnerText`/`EachHaveTextContent`](#contents-and-classes) *do* convert, and hand your matcher a `[]string`.

You can use `SetPropertyForEachImmediately` to set the specified property to the specified value for **all** matched elements.  Since we're pointing at the set of _all_ elements matched by a selector it acts immediately on the current set rather than polling (hence the `*Immediately` suffix), and so has no matcher variant.  You can use it like this:

```go
b.SetPropertyForEachImmediately(b.XPath("li").WithText("Seventeen"), "count", 17)
b.SetPropertyForEachImmediately(".notice", "dataset.name", "John")
```

Now all elements matching `<li>Seventeen</li>` will have a `count` property set to `17`; and all elements with class `notice` will have a `name` data attribute with value `John`.  If no elements match... nothing happens.  The only way `SetPropertyForEachImmediately` fails is if you provide a delimited property that it cannot traverse (e.g. `foo.bar.baz` - if either `foo` or `bar` do not already exist).

Often it can be more convenient, and efficient, to work with multiple properties at once.  You can do this with `GetProperties` (polling) and `CurrentPropertiesForEach` (snapshot).  Unlike the other property-related methods in this section these return type `biloba.Properties` and `biloba.SliceOfProperties` to help with managing types (which can quickly get unwieldy when you're working with `[]map[string]any`).

You use `GetProperties` to get multiple properties for a `selector` at once:

```go
props := b.GetProperties(".notice", "classList", "tagName", "disabled", "offsetWidth", "dataset.name")
```

Like `GetProperty`, this polls until an element matches `selector` and every requested property is defined (wrap names you expect may be absent in [`b.AllowMissing`](#properties), and recall the [sharp edge](#properties) above - a property like `disabled` that doesn't exist on the element type would otherwise block the poll).  The object returned, `props`, will have `type Properties map[string]any` - you can access defined properties with map notation: e.g. `props["classList"]`.  However this will always return type `any`.  You can, instead, use `Properties`' various getters to force a type conversion:

```go
props.GetString("tagName") //returns a string
props.GetInt("offsetWidth") //returns an integer
props.GetFloat64("offsetWidth") //returns a float64
props.GetBool("disabled") //returns a bool
props.GetStringSlice("classList") //returns []string - any `nil` entries in the original []any slice are converted to the empty string ""
```

all of these always return the zero or empty value if the requested property does not exist or came back as `nil` from JavaScript.  e.g. `props.GetFloat64("offsetHeight")` will return `0.0` in our example since we did not request `offsetHeight` in our call to `GetProperties`.  If you choose the wrong type, Biloba will panic - which Ginkgo will catch and fail the test.

Lastly, to fetch multiple properties from multiple elements use the snapshot for-each getter:

```go
propsForEach := b.CurrentPropertiesForEach(".notice", "classList", "tagName", "disabled", "offsetWidth", "dataset.name")
```

here `propsForEach` is `type SliceOfProperties []Properties` and will have zero length if no elements are found (it reads the current set and does not poll - gate on a count first when the elements appear asynchronously).  You can, of course, use index notation to access a particular property and then fetch a particular key: `propsForEach[0].GetString("tagName")` **or** you can generate a typed slice of a particular key for all elements:

```go
propsForEach.GetString("tagName") //returns a []string
propsForEach.GetInt("offsetWidth") //returns a []integer
propsForEach.GetFloat64("offsetWidth") //returns a []float64
propsForEach.GetBool("disabled") //returns a []bool
propsForEach.GetStringSlice("classList") //returns [][]string
```

if you ask for a key that isn't defined you'll get the empty slice of the relevant type:

```go
propsForEach.GetBool("missing") //returns []bool{}
```

also - while constructing the slice - `SliceOfProperties` calls the relevant type-getter on `Properties`.  that means `nil` values are turned into their zero/empty value in the slice.  For example, say our DOM looks like this:

```html
<div class="notice" id="new-user-1">Hi Newcomer</div>
<div class="notice extrovert" id="jane-127", data-name="jane">Hey Jane!</div>
<a class="notice introvert" id="molly-4" data-name="molly" href="nod.html">Sup</a>
```

then the following will succeed:

```go
p := b.CurrentPropertiesForEach(".notice", "id", "classList", "tagName", "data.name", "href")
Expect(p.GetString("tagName")).To(Equal([]string{"DIV", "DIV", "A"}))
Expect(p.GetString("data.name")).To(Equal([]string{"", "jane", "molly"})
Expect(p.GetString("id")).To(Equal([]string{"new-user-1", "jane-127", "molly-4"})
Expect(p.GetString("href")).To(Equal([]string{"", "", "nod.html"})
Expect(p.GetStringSlice("classlist")).To(Equal([][]string{{"notice"}, {"notice", "extrovert"}, {"notice", "introvert"}})
```
of course you can also use Gomega's collection matchers which obviate the need for all this type extraction.  if you use `p.Get` you'll get `[]any`:

```go
Expect(p.Get("classList")).To(ContainElement(ConsistOf("notice", "extrovert")))
```

You can look up the first element whose key matches a value or matcher, or filter the :

```go
p.Find("id", "jane-127") //returns the matching `Properties`
p.Find("id", ContainSubstring("new-user")) //returns the matching `Properties`
p.Filter("tagName", "DIV") //returns `SliceOfProperties` containing only elements that match
p.Filter("id", Not(ContainSubstring("new-user"))) //returns `SliceOfProperties` containing only elements that match
```

`Find` returns the matching `Properties` object or `nil` if none is found; `Filter` returns `SliceOfProperties` with matching elements (possibly empty if none matched).  This lets you fetch all the properties you might need to assert on and then efficiently dig through the `SliceOfProperties` in your test to make assertions.

> **Don't chain `Find` straight into a getter.**  `Find` returns `nil` when nothing matches, and the typed getters on `Properties` return the zero value for anything they don't have.  Chain them and "no such element" reads as a perfectly plausible answer:
>
> ```go
> /* === passes when there is no element named Bob at all === */
> Expect(p.Find("dataset.name", "Bob").GetBool("disabled")).To(BeFalse())
> ```
>
> A missing element and a present-but-enabled element look identical at the assertion.  Split the two questions so the first one actually gets asked:
>
> ```go
> bob := p.Find("dataset.name", "Bob")
> Expect(bob).NotTo(BeNil())
> Expect(bob.GetBool("disabled")).To(BeFalse())
> ```

### Geometry

Some specs need to assert on **layout**: where an element ended up, how far it sits from the top of a scroll container, whether a panel scrolled to the bottom.  The temptation is to reach for `b.Run` and a hand-rolled `getBoundingClientRect()` blob — but that read happens *once*, and layout settles asynchronously, so it's the single most common residual flake source (see [`biloba-go:flaky-specs`](#claude-code-skills)).  Biloba's geometry getters fold readiness in and poll by default, exactly like [`GetProperty`](#properties): they wait until the element is present **and actually laid out** (a non-degenerate box, `width` and `height` > 0) before reading, so you never measure a zero box mid-layout.

`b.GetBoundingBox(selector)` returns the first match's viewport-relative `Box` (`Top`, `Left`, `Width`, `Height`, `Bottom`, `Right`, `CenterX`, `CenterY` — all CSS pixels):

```go
box := b.GetBoundingBox(".hero .sec")
Ω(box.Width).Should(BeNumerically("==", 320))
```

`Width`/`Height` (and `Bottom`/`Right`) are the **border-box**, straight from `getBoundingClientRect` — they include border and any scrollbar gutter.  When you want the *content area* of a scroll container — "how wide is the scroller, excluding its scrollbar" — read `ClientWidth`/`ClientHeight` on the same `Box` (the element's `clientWidth`/`clientHeight`: content + padding, border and scrollbar excluded):

```go
box := b.GetBoundingBox(".scroller")
Ω(box.ClientWidth).Should(BeNumerically("<", box.Width))   // narrower by the scrollbar gutter
```

`b.GetScrollOffset(selector)` treats the match as a scroll container and returns its `ScrollOffset` (`Top`, `Left`, plus `MaxTop`/`MaxLeft`, the largest reachable offsets — so `Top == MaxTop` means "scrolled to the bottom").

`b.GetOffsetTopWithin(selector, container)` returns how far the element's top sits below the container's top — `element.top - container.top` — which is the measurement a "scrolled near the top of the pane" spec actually wants.  `b.GetOffsetLeftWithin` is its horizontal sibling.

Like the rest of the [dual API](#interacting-with-elements), each getter polls-and-reads-once and has a **matcher** counterpart you hand to `Eventually` when you want to assert on geometry that settles asynchronously — this is the form to reach for when the value is converging:

```go
// poll until the box is laid out and satisfies a sub-matcher (compose with Gomega's HaveField):
Eventually(".hero .sec").Should(b.HaveBoundingBox(HaveField("Top", BeNumerically("<", 120))))
Eventually(".scroller").Should(b.HaveScrollOffset(HaveField("Top", BeNumerically("==", 0))))

// poll until the element settles near the top of its scroll container:
Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("<", 120)))
```

`HaveOffsetTopWithin`/`HaveOffsetLeftWithin` take the container plus an expected matcher (or a plain value, compared with `Equal`).  Called with just the container, they're existence-only: they pass once both selector and container have resolved and the element is laid out, without asserting anything about the offset's value (and you can still `.Capture` it):

```go
Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller"))
```

All of the getters honor `WithTimeout`/`WithPolling`/`WithContext` and `Immediate()`; the matcher forms are configured through the `Eventually`/`Expect` that polls them.

**A geometry matcher asks *where* an element is, not *whether* it is.**  An element that isn't there at all is an **error**, and so is an element that is present but has no layout box to measure (zero width or height).  Gomega never counts an assertion satisfied while its matcher is erroring - in either direction - so neither can satisfy `ShouldNot`, while `Eventually(...).Should(...)` keeps retrying through late layout as before.  The error names the element and the box it read (`the other element #grip was present but had no layout box (width 0, height 120)`), or, for an element with no box at all, `display: none` or `display: contents`, says so and names the display value.  When a zero-size box is the answer you want, see [Zero-size boxes](#zero-size-boxes).  That's what keeps `Ω("#toast").ShouldNot(b.BeInViewport())` from passing forever against a page that never rendered `#toast`.  It also means a **wait-for-teardown** spec needs a different verb:

```go
/* === no longer works: it used to pass the moment the toast left the DOM; now it times out === */
Eventually("#toast").ShouldNot(b.BeInViewport())

/* === use the matchers that are about existence === */
Eventually("#toast").ShouldNot(b.Exist())
Eventually("#toast").Should(b.HaveCount(0))
```

The same applies to `HaveBoundingBox`, `HaveBoundingBoxes`, `HaveScrollOffset`, `HaveOffsetTopWithin`/`HaveOffsetLeftWithin`, `HaveGapBetween`, the pairwise matchers below, and to `Consistently(sel).ShouldNot(...)` where `sel` is conditionally rendered.  Use `Exist`/`HaveCount` for "is it there", and the geometry matchers for "where is it".  [`BeVisible`/`BeEnabled`/`BeClickable`](#existence-counting-visibility-and-interactibility) have always worked this way, so the convention is uniform.  (When a pairwise or offset probe is the one that can't find something, the failure names *which* selector went missing - subject, container, or other.)

Layout is where a second read is most likely to disagree with the first, so when you need the measurement after asserting on it, [capture](#capturing-values-from-matchers) it off the matcher instead of following up with a getter:

```go
var box biloba.Box
Eventually(".hero .sec").Should(b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 100))).Capture(&box))
Ω(box.CenterY).Should(BeNumerically("~", 440, 1))
```

#### Element-to-element geometry

Absolute boxes and offset-within-a-container cover "where is this element," but a great many layout assertions are *relational* — "the tab sits above its tile," "the frame encloses the tab," "this span centers within the card."  Reading two separate `GetBoundingBox`es and comparing in Go **loses the single-frame atomic poll**: the two boxes come back on different round-trips, so a mid-layout frame can satisfy neither-yet-both.  Biloba's pairwise matchers read **both** elements in one probe, so the relation is judged at a single layout instant:

```go
Eventually(tabSel).Should(b.BeAbove(tileSel))      // subject.Bottom <= other.Top
Eventually(barSel).Should(b.BeBelow(toolsSel))     // subject.Top    >= other.Bottom
Eventually(aSel).Should(b.BeLeftOf(bSel))           // subject.Right  <= other.Left
Eventually(aSel).Should(b.BeRightOf(bSel))          // subject.Left   >= other.Right
Eventually(frameSel).Should(b.Encloses(tabSel))     // subject contains other on all four edges
Eventually(iconSel).Should(b.Overlaps(buttonSel))   // the two boxes intersect
```

For the numeric cases (centering, parity), the getter `b.GetGapBetween(selector, otherSelector)` returns a `BoxDelta` — the subject's box fields minus the other's (`Top`, `Left`, `Bottom`, `Right`, `Width`, `Height`, `CenterX`, `CenterY`).  `CenterX ~ 0` means the two share a vertical center line; `Width ~ 0` means they're the same size.  Its matcher counterpart `b.HaveGapBetween(otherSelector, matcher)` polls the delta:

```go
delta := b.GetGapBetween(spanSel, cardSel)
Ω(delta.CenterX).Should(BeNumerically("~", 0, 1))

Eventually(spanSel).Should(b.HaveGapBetween(cardSel, HaveField("CenterX", BeNumerically("~", 0, 1))))
```

Called with just `otherSelector`, `HaveGapBetween` is existence-only: it passes once both elements are laid out, without asserting anything about the delta (and you can still `.Capture` it):

```go
Eventually(spanSel).Should(b.HaveGapBetween(cardSel))
```

When the arithmetic spans three or more elements ("the three columns are evenly spaced"), `b.GetBoundingBoxes(selectors...)` reads the first match of every selector in one probe and returns their `Box`es in order.  It polls until every selector matches an element that is laid out, and a selector that matches nothing is an error naming it (`could not find DOM element matching selector: #col-2 (selector 2 of 3)`).  Its matcher counterpart `b.HaveBoundingBoxes(expected)` takes the list of selectors as its actual (a `[]any`, which can hold `Locator`s and `XPath`s, or a `[]string`) and hands the `[]Box` to `expected`:

```go
boxes := b.GetBoundingBoxes("#col-1", "#col-2", b.ByTestID("col-3"))
Ω(boxes[1].Left - boxes[0].Right).Should(BeNumerically("~", boxes[2].Left-boxes[1].Right, 1))

evenlySpaced := func(boxes []biloba.Box) bool { /* compare the gutters */ }
var columns []biloba.Box
Eventually([]any{"#col-1", "#col-2", b.ByTestID("col-3")}).Should(b.HaveBoundingBoxes(Satisfy(evenlySpaced)).Capture(&columns))
```

Wrap a selector in `b.AllMatches(selector)` to expand its slot into the box of **every** element it matches, in document order, inline with the other slots and still in the same probe.  It suits min/max reductions over a row of elements next to a few single boxes.  A slot that matches nothing fails like any other, and an element in it with no layout box is named by its position (`match 3 of #tabs button (selector 2 of 2)`).  The getter's timeout (or `Immediate()` failure) names an element with no layout box the same way, in both forms.  `AllMatches` only means something in these slots; passed to any other method it is an error:

```go
boxes := b.GetBoundingBoxes("#rail", b.AllMatches("#tabs button"))   // [rail, tab1, tab2, ...]
rail, tabs := boxes[0], boxes[1:]
```

`AllMatches` takes two options, which are independent and can be combined:

- `b.AllowNoMatches()` lets the slot match nothing.  It then contributes no boxes, so a count of zero is a result the read can settle on.
- `b.SkipZeroSize()` drops the matches whose box has zero width or height (`display:none` members, folded sections), so they don't hold the read up.  If it drops every match the slot has nothing to read and the read keeps polling, unless `AllowNoMatches` is given too.

```go
// the cards in view of the scroller, which may be none
Eventually([]any{".scroller", b.AllMatches(".scroller .card", b.AllowNoMatches())}).Should(b.HaveBoundingBoxes(Satisfy(noCardInView)))

// the frames that are laid out, leaving out the hidden and folded ones
frames := b.GetBoundingBoxes(b.AllMatches(".figure-frame", b.SkipZeroSize(), b.AllowNoMatches()))
```

Since a slot can now contribute any number of boxes, including none, index the result from the slots whose size you know.

#### Zero-size boxes

Some elements are meant to have zero width or height: a `width: 0` separator stretched to its row's height, an empty SVG path, a collapsed caret.  By default every box read treats such an element as not laid out yet and keeps waiting.  Mark the locator with `AllowZeroSize()` to read its box as it stands once the element is present, even 0×0:

```go
grip := b.ByTestID("pin-grip").AllowZeroSize()
Ω(b.GetBoundingBox(grip).Left).Should(BeNumerically("~", 412, 1))
Expect("#tab").NotTo(b.Overlaps(grip))     // a real straddle test on the measured line
boxes := b.GetBoundingBoxes("#column", grip, b.AllMatches("#rail .tab"))
```

The flag belongs to the locator, so in a read of several boxes only that slot is let through and the others still wait for layout.  An element with no layout at all (`display: none`) reads as a 0×0 box at the origin.  `b.AllMatches(locator.AllowZeroSize())` reports every match's box, zero-size ones included; combining that with `SkipZeroSize()` is contradictory and fails at once.

`AllowZeroSize` is for elements that are laid out with zero width or height.  It is not for elements with no box at all (`display: none`, or `display: contents`, whose box belongs to its children): it would only read a 0×0 box at the origin, and a negated assertion would pass on that without measuring anything.  So when a geometry matcher meets such an element it says so instead of suggesting `AllowZeroSize` (`the other element tr.row was present but has no box of its own (display: contents), so there was nothing to compare`); assert on a child, or on the structure with `Within`/`Exist`, instead.

`AllowZeroSize` is honoured by the box reads: `GetBoundingBox`/`HaveBoundingBox`, each slot of `GetBoundingBoxes`/`HaveBoundingBoxes`, either side of `BeAbove`/`BeBelow`/`BeLeftOf`/`BeRightOf`/`Encloses`/`Overlaps` and `GetGapBetween`/`HaveGapBetween`, either side of `GetOffsetTopWithin`/`GetOffsetLeftWithin`/`HaveOffsetTopWithin`/`HaveOffsetLeftWithin`, and `BeInViewport`.  Any other method fails at once, naming the locator, the way a [pseudo-element](#computed-style-on-pseudo-elements) locator does outside the computed-style reads.

#### On-screen-ness and document order

`b.BeInViewport()` passes once the element is laid out **and** its box intersects the visible layout viewport — the "after the scroll the target is actually on screen" assertion.  It is distinct from `BeVisible`, which only checks the element is rendered at all (an element can be laid out yet scrolled entirely out of view):

```go
Eventually(noteSel).Should(b.BeInViewport())              // any overlap with the window counts
Eventually(noteSel).Should(b.BeInViewport(b.Fully()))     // require the whole box on screen
```

By default *any* overlap with the viewport passes (the element is partly on screen).  Pass `b.Fully()` to require the element be **entirely** within the viewport — all four edges on screen.

`b.BePrecededBy(otherSelector)` / `b.BeFollowedBy(otherSelector)` assert structural ordering via `compareDocumentPosition` — useful for "the note renders between section 1 and section 2," "the quiz box renders after the note," and other ordering checks on dynamically-inserted nodes.

These read backwards to most people, so **read the subject first** and keep this table handy:

```go
Eventually(X).Should(b.BePrecededBy(Y))   // X comes AFTER  Y
Eventually(X).Should(b.BeFollowedBy(Y))   // X comes BEFORE Y
```

So "the quiz renders after the note" is `Eventually(noteSel).Should(b.BeFollowedBy(quizSel))` — the note is followed by the quiz:

```go
Eventually(noteSel).Should(b.BePrecededBy(section1Sel))   // the note comes after section 1
Eventually(noteSel).Should(b.BeFollowedBy(quizSel))       // the quiz comes after the note
```

**The hazard: a backwards order assertion does not announce itself.**  Get the direction wrong on a fixture that happens to satisfy the *inverted* relation and the matcher simply passes — the spec goes green without ever testing what you meant.  There is no error to notice.  The guard is to write the assertion so it would fail on the wrong fixture: assert the inverse does **not** hold, too.

```go
Eventually(noteSel).Should(b.BePrecededBy(sectionSel))
Ω(noteSel).ShouldNot(b.BeFollowedBy(sectionSel))
```

When one of these *does* fail, the failure message reports the order it actually observed — `Actually: #note comes BEFORE #section.` (and it spells out containment too: `#note is CONTAINED BY #section (and so comes after it)`) — which is usually enough to spot an inverted assertion at a glance.

One more subtlety: document order alone means "anywhere after, **including inside**."  An element nested within `Y` is also preceded by `Y`.  When you mean "after `Y` but not contained by `Y`," scope the subject with [`NotWithin`](#selecting-by-locator):

```go
Eventually(b.ByRole("listitem").NotWithin(sectionSel)).Should(b.BePrecededBy(sectionSel))
```

> A geometry poll that times out *consistently* under load — not intermittently — usually means the **product** computed a position once and never reconciled, not a test that needs a wider timeout.  The DOM you're polling is real, but if the page never re-runs the computation `Eventually` can't save you: the value is stably wrong.  The [poll trajectory](#outline) attached on failure is the tell — a flat line is a product bug, a monotone approach is latency, a dip-then-rebound is a late reflow.

### Form Elements

Biloba provides three methods to help you get and set the values of input elements. `b.GetValue` gets values, `b.SetValue` sets values, and `b.HaveValue` matches against values.  All three operate on the **first** element that matches their `selector`.

For most input elements you use them like this:

```go
val := b.GetValue("#my-text-input")
b.SetValue("#my-text-input", "your new value")
Eventually("#my-text-input").Should(b.HaveValue("some other value"))
Eventually("#my-text-input").Should(b.HaveValue(ContainSubstring("other")))
```

`GetValue` [polls](#interacting-with-elements) until it finds a DOM element matching the selector, then returns that element's value even if the element is hidden or disabled (an empty value is a valid result - it does not wait for the value to become non-empty).  Similarly, `HaveValue` will fail to match if it can't find an element - but will proceed if the element is hidden or disabled.  There is also a snapshot for-each getter, `b.CurrentValueForEach(selector)`, which returns a `[]any` of the values for every matching element *right now* (no polling).

`SetValue`, on the other hand, requires that the element exist, be visible, and be enabled - and, like Biloba's other actions, it **polls by default** until all three hold:

```go
b.SetValue("#my-temporarily-hidden-numeric-input", 3) // waits until the input is present, visible, and enabled, then sets it
```

You can also use `b.SetValue` _as a matcher_ - drop the value's selector and poll it yourself:

```go
Eventually("#my-temporarily-hidden-numeric-input").Should(b.SetValue(3))
```

If `SetValue` has two arguments it acts (polling by default); if it has one argument it returns a matcher that you drive with `Eventually`/`Consistently`.  (If you specifically want the old act-once behavior - fail immediately when the input isn't ready this instant - reach for `b.Immediate().SetValue(...)`.)

> What about types?  I see you sending both strings and integers to SetValue.

Good question.  `SetValue` will take most things and translate them to valid javascript to send to the input element.  You can stick with strings if you'd like, but you don't need to.

Similarly, `GetValue` returns `any`.  That means you'll need to do a type-check or type-assertion if you want to use the return value directly:

```go
val := b.GetValue("#my-text-input").(string)
```

...or you can hand `GetValue` (and `CurrentValueForEach`) an optional trailing pointer and let Biloba decode for you:

```go
var val string
b.GetValue("#my-text-input", &val)
```

but you probably won't need to as you can just use `b.HaveValue` and let Gomega manage the types for you:

```go
Expect("#my-text-input").To(b.HaveValue(WithPrefix("hello")))
```

> Why doesn't `GetValue` just always return `string`.  After all, these are input elements.  Their values are always strings.

Not quite.  And this is where `GetValue`, `SetValue`, and `HaveValue` do some extra lifting to try to make your life easier.

In general, most input types take and return strings (e.g. `text`, `numeric`, `color`, `date`, `email`, etc... inputs).  `textarea`s do as well.  As do `select` elements that don't have `multiple` set.  For all these you can `GetValue`, `SetValue`, and `HaveValue` with strings.  (Recall that the value of a `select` element is `value` attribute on the selected `option`).

Because the value of a `<select>` is the `value` attribute of the selected `<option>` - and **not** its visible label - `b.SetValue("#model", "claude-sonnet-4-6")` matches on the option value.  When it's more natural to pick by the label the user sees, wrap the argument in `b.ValueLabel`:

```go
b.SetValue("#model", b.ValueLabel("Sonnet")) // selects the <option> labelled "Sonnet"
```

`ValueLabel` works for single- and multi-select elements (for a `<select multiple>` pass a slice whose entries are `ValueLabel`s; you may mix labels and raw values).  A label names one option: when several options share a value, even an empty one, `ValueLabel("Second")` selects the option labelled "Second", not the first option with its value.  `ValueLabel` on anything but a `<select>`, like a checkbox given anything but a boolean, fails at once rather than polling until the timeout: no amount of waiting makes the element take that value.

To read the label back, use `b.GetValueLabel` and `b.HaveValueLabel`, which are to `b.GetValue` and `b.HaveValue` what `ValueLabel` is to `SetValue`:

```go
Eventually("#model").Should(b.HaveValueLabel("Sonnet"))                // the visible label of the chosen option
Expect("#model").To(b.HaveValueLabel(ContainSubstring("Son")))         // any Gomega matcher works
Expect("#model").To(b.HaveValue("claude-sonnet-4-6"))                  // the value attribute, as before

label := b.GetValueLabel("#model")                                     // "Sonnet" (an any; pass a *string to decode)
var labels []string
b.GetValueLabel("#away-team", &labels)                                 // a <select multiple>: the labels in document order
```

The label is what the browser shows for the option, exactly as `ValueLabel` matches it: the `<option>`'s `label` attribute when it has one (`<option label="Sonnet">claude-sonnet-4-6</option>`), otherwise its text with the whitespace collapsed.  A single `<select>` yields a `string` (`""` when nothing is selected) and a `<select multiple>` a `[]string` (empty when nothing is selected), so `b.HaveValueLabel(ConsistOf("Riker", "Geordi"))` works as you would expect.  `b.HaveValueLabel` supports `.Capture(&label)` like `b.HaveValue`, and `b.CurrentValueLabelForEach(selector)` snapshots the label(s) of every matching `<select>`.  The element must be a `<select>`: pointing these at an `<input>` or a `<div>` is an error that names what Biloba found (a polling call keeps retrying until the timeout, `b.Immediate()` fails at once).  Asserting on the `option:checked` element's text is the alternative only for options without a `label` attribute: when `label` differs from the text, the text is not what the browser shows.

But `checkboxes`, `radio` buttons, and `<select multiple>` elements all behavior differently.  Biloba rationalizes all these differences for you through `GetValue`/`SetValue`/`HaveValue`

When Biloba sets a value it does the following:
- focus the element
- update its value (either by setting `el.value` or `el.checked` or `el.selected` etc.)
- dispatch an `input` event
- dispatch a `change` event

`SetValue` updates `value` through the element's _native_ prototype setter rather than a plain `el.value = v`.  That matters for **controlled** React/Vue/Solid inputs, whose `value` is bound to component state: a raw assignment gets reconciled away by the framework's value tracker (the change looks fake), whereas the native setter makes it look genuine so `onChange` fires and state updates.  You don't need to make an input uncontrolled for Biloba's sake.

For text inputs `SetValue` focuses the element and dispatches `input`/`change`, but it does **not** blur the element afterwards.  So an `onBlur` handler - commit-on-blur, an inline editor that unmounts on blur - will **not** fire as a side effect of `SetValue`.  When you _do_ want that, pair it with [`b.Blur`](#hovering-focusing-and-scrolling): `b.SetValue("#name", "New"); b.Blur("#name")` (the text input is left focused, so the blur fires).  (The `<select>` path still blurs - that's load-bearing for its `change` semantics.)

That should get _most_ web applications to realize that a form input has been set.  Some applications, though, are wired up to real keyboard events (search-as-you-type fields, rich-text editors, hotkeys).  `SetValue` does **not** fire `keydown`/`keypress`/`keyup` - it sets the value directly.  For those cases reach for [Keyboard Input](#keyboard-input) (`b.Type` and `b.SendKeysToWindowImmediately`), which dispatch genuine key events.

#### Working with Checkboxes

When `selector` refers to a checkbox:

- `b.GetValue(selector)` returns a boolean denoting whether or not the checkbox is selected
- `b.SetValue(selector, true/false)` and `Expect(select).To(b.SetValue(true/false))` will check the box if passed `true` and uncheck the box if passed `false`.  If you want to toggle the box use `b.Click(selector)` instead.
- `b.HaveValue()` will receive a boolean.  So you can use `b.HaveValue(true)` or `b.HaveValue(BeTrue())` to assert the box is checked (and `false`/`BeFalse()` to assert it is not checked).

If you want to set/get the Checkboxes' `intermediate` property - or if you prefer to work with the `checked` property directly, use `b.GetProperty/b.SetProperty/b.HaveProperty`.


### Working with Radio buttons

Radio buttons are a bit trickier.  Recall that the browser groups radio buttons by their `name` attribute and that the value of the radio button is associated with its `value` attribute and whether or not the radio button is selected is determined by its `checked` property.

Biloba finds a radio's group the way the browser does: the radio buttons with the same `name` and the same form owner, in the same document, shadow root, or `>>>` frame.  Two forms can each hold a group called `size` and Biloba keeps them apart, as it does a group outside any form, and a radio with no `name` is a group of one.  A radio with no `value` attribute has the value `"on"`, and values may contain quotes and backslashes.

When `selector` refers to a radio button (any radio button in a given radio button group) then:

- `b.GetValue(selector)` returns the `value` attribute of the `checked` radio button in the named group associated with `selector`, or `nil` when none is checked
- `b.SetValue(selector, "value")` and `Expect(select).To(b.SetValue("value"))` will check the radio button in the associated named group that has value "value".
- `b.HaveValue()` will receive the `value` attribute of the `checked` radio button.

Let's look at a concrete example.  Let's say you've got:

```html
<input type="radio" name="jedi" value="luke" id="luke" checked><label for="luke">Luke</label>
<input type="radio" name="jedi" value="yoda" id="yoda"><label for="yoda">Yoda</label>
<input type="radio" name="jedi" value="obi-wan" id="obi-wan"><label for="obi-wan">Obi-Wan</label>
```

Then you can interact with this group of radio buttons like so:

```go
val := b.GetValue("[name='jedi']") //val will be "luke"
Expect("[name='jedi']").To(b.HaveValue("luke"))
Expect("#yoda").To(b.HaveValue("luke")) // #yoda refers to a radio button in the 'jedi' group, Biloba will find the value of the checked radio button in the group and return it

//we can use have property to validate that luke is checked and obi-wan is not
Expect("#luke").To(b.HaveProperty("checked", true))
Expect("#obi-wan").To(b.HaveProperty("checked", false))
Expect("[name='jedi']").To(b.SetValue("obi-wan")) //We set the value to obi-wan...
Expect("[name='jedi']").To(b.HaveValue("obi-wan")) //..so the value of the group is now obi-wan
//...and the underlying checked properties have changed
Expect("#luke").To(b.HaveProperty("checked", false))
Expect("#obi-wan").To(b.HaveProperty("checked", true))
```

Note that the `HaveProperty("checked", ...)` calls are just there for illustrative purposes.  With Biloba you don't have to worry about managing the radio buttons individually - just reference the group and get/set it's value.

Lastly, `SetValue` will fail if the value does not exist (i.e. no matching radio button in the named group has the specified value) or if the radio button with the desired value is hidden or disabled.

### Working with Multi-Select Inputs

`<select multiple>` inputs can have more than one associated `<option>` `selected`.  Recall that each `<option>` has a `value` attribute that denotes its value.  Biloba handles multi-select inputs by returning and setting `[]string{}` values.  When `selector` refers to a `<select multiple>` element:

- `b.GetValue(selector)` returns a `[]string` that contains the `value` attributes of all of the `selected` options.  If none are selected then `[]string{}` is returned
- `b.SetValue(selector, []string{"value1", "value2"})` and `Expect(select).To(b.SetValue([]string{"value1", "value2"}))` will ensure that exactly the options with values of `"value1"` or `"value2"` are selected.
- `b.HaveValue()` will receive the same `[]string` slice returned by `GetValue` and match against it, so `Equal([]string{"value1", "value2"})` works, and `.Capture(&values)` fills a `[]string`.  `b.CurrentValueForEach(selector)` holds a `[]string` for each multi-select match.
- `b.GetValueLabel(selector)` and `b.HaveValueLabel()` do the same with the options' visible labels instead of their `value` attributes - see [`ValueLabel`](#form-elements) above.


Let's look at a concrete example.  Let's say you've got:

```html
<select id="away-team" multiple>
	<option value="picard">Picard</option>
	<option value="riker" selected>Riker</option>
	<option value="geordi" selected>Geordi</option>
	<option value="data">Data</option>
</select>
```

Then you can interact with this multi-select like so:

```go
Expect("#away-team").To(b.HaveValue(ConsistOf("riker", "geordi"))) // we use gomega's ConsistOf to make assertions on the return slice of values

b.SetValue("#away-team", []string{"picard", "riker"}) // we set a different selection
Expect("#away-team").To(b.HaveValue(ConsistOf("picard", "riker"))) // note that we didn't have to deselect Geordi - Biloba does that for us

b.SetValue("#away-team", []string{}) // we clear the selection
Expect("#away-team").To(b.HaveValue(BeEmpty())) // nothing is selected
```

One last note, `SetValue` will fail if it can't find an option with the specified value _or_ if the option it finds is `disabled`.

### Clicking on Things

You can click on elements with `b.Click()`.  If you run

```go
b.Click(selector)
```

Biloba [polls](#interacting-with-elements): it waits until the **first** element matching `selector` exists, is visible, and is enabled, and then it calls `element.click()`.  If the deadline passes before all three hold, `b.Click` fails the spec.

You can, alternatively, use `b.Click()` as a matcher:

```go
Eventually(selector).Should(b.Click())
```

this polls the browser until `selector` points to an element that exists, is visible, and is enabled - at which point the element is clicked (just once) and the assertion succeeds.  Reach for this form when you want to compose the polling yourself.

Because the fully-applied form already polls, you don't need a separate `Eventually` to wait for the page to load or the element to appear:

```go
b.Navigate("http://example.com/homepage")
b.Click("#login") // waits for #login to be clickable, then clicks
```

> **Driving a *cycling* control to a target state? Don't click inside an `Eventually` body.**  It's tempting to write `Eventually(func(g Gomega) { if state != want { b.Click("#toggle") }; g.Expect(state).To(Equal(want)) })` to push a multi-state toggle (a 3-way theme switch, a sort-direction cycler) into a particular state.  This is a footgun: `Eventually` re-runs its body every polling interval, so it **rapid-fires a click each poll** before the state has settled - bursting extra clicks that sail past your target and can land on unrelated UI mid-rerender.  The body of an `Eventually`/`Consistently` must be **idempotent**; a side effect that fires every poll is a bug.  The correct shape is *click once, then wait for the change before reconsidering*:
>
> ```go
> // click-until-condition: one effect, one wait, repeat
> for b.GetAttribute("html", "data-theme") != "dark" {
>     before := b.GetAttribute("html", "data-theme")
>     b.Click("#theme-toggle")
>     Eventually(func() any { return b.GetAttribute("html", "data-theme") }).ShouldNot(Equal(before))
> }
> ```
>
> Each iteration clicks exactly once and then blocks until the control actually advances, so you never burst clicks past your target.

You can also click on every element matching `selector` using:

```go
b.ClickEachImmediately(selector)
```

unlike `Click`, `ClickEachImmediately` acts on the current set immediately - it does not poll and has no matcher variant (hence the `*Immediately` suffix).  It clicks on all the matching elements that are also visible and enabled; elements that are not visible or enabled are silently skipped, and if nothing matches it's a no-op.  Gate it on a count first (`Eventually(selector).Should(b.HaveCount(n))`) when the elements appear asynchronously.

#### Pointer Options: Offsets and Modifiers

`Click`, `DblClick`, `RightClick`, `MiddleClick`, and `Tap` all accept **pointer options** after the selector.  Two kinds are available, and they compose:

```go
b.Click("#canvas", b.At(30, 40))            // click at a point offset from the top-left corner
b.Click("#row", b.Shift())                  // shift-click
b.Click("#row", b.Ctrl(), b.Meta())         // ctrl+meta-click
b.Click("#canvas", b.At(30, 40), b.Shift()) // both at once
```

`b.At(offsetX, offsetY)` targets a point measured in CSS pixels from the element's **top-left corner** (matching Playwright's `position` option), instead of the center.  `b.Shift()`, `b.Ctrl()`, `b.Alt()`, and `b.Meta()` hold a keyboard modifier down during the click (`Meta` is Command on macOS and the Windows key elsewhere) - these are the same modifier options you can hold during [keyboard input](#holding-modifiers-shift-enter-cmd-a).

Because options are a distinct type from selectors, they work in the **matcher form** too - just drop the selector, and `Eventually`/`Expect` supplies it:

```go
Eventually("#canvas").Should(b.Click(b.At(30, 40), b.Shift()))
```

**Clicking away (dismissing popovers/menus).**  To dismiss an open popover, dropdown, or menu the way a user does - by clicking empty space - `b.Click(sel, b.At(x, y))` *is* the blessed idiom: target a large background region (a layout gutter, the `<body>`, a backdrop) and click an offset that lands on the backdrop rather than on any interactive child.  This replaces the `b.Run("...dispatchEvent(new MouseEvent('click'))...")` reach-arounds:

```go
b.Click("body", b.At(5, 5))      // click the top-left gutter to close an open menu
Eventually("#menu").ShouldNot(b.BeVisible())
```

**A fidelity note.**  A plain `b.Click(sel)` calls `element.click()` - the most faithful path, because it fires the browser's native default actions (form submit, `<label>` association, and the like).  But `element.click()` carries no coordinates and no modifier state, so the moment you add *any* option the fast path switches to dispatching a synthetic `mousedown`/`mouseup`/`click` sequence carrying the real `clientX`/`clientY` and the modifier flags - so an app reading `e.clientX`/`e.shiftKey` (a `<canvas>` painter, a map, a custom slider) sees exactly what you targeted.  That's a deliberate fidelity-for-control trade: if you need a maximally-faithful click, pass no options (or use [realistic mode](#realistic-interactions), which always uses real CDP input and honors the options natively).  `Tap` ignores keyboard modifiers - they don't apply to touch - but honors `b.At`.

`b.At` also positions a [low-level pointer](#driving-the-pointer-directly): `p.MoveToElement("#canvas", b.At(30, 40))`.

#### Double-Clicking and Right-Clicking

Alongside `Click`, Biloba provides `b.DblClick` and `b.RightClick`, following the same dual immediate/matcher convention, the same visible+enabled checks, and the same [pointer options](#pointer-options-offsets-and-modifiers):

```go
b.DblClick("#row")                       // fires two click events plus a dblclick
b.RightClick("#row")                     // fires mousedown/mouseup/contextmenu

Eventually("#row").Should(b.DblClick())  // matcher forms poll until clickable
Eventually("#row").Should(b.RightClick())
```

Like `Click` and `Hover`, the default (fast) versions are pragmatic simulations: `DblClick` calls `element.click()` twice and dispatches a `dblclick` event; `RightClick` dispatches `mousedown`/`mouseup`/`contextmenu` with the secondary button.  In [realistic mode](#realistic-interactions) both scroll into view, wait for the element to stop moving, refuse to click through an overlay, and dispatch real CDP mouse input (a genuine double-click and a genuine right-button click that fires the browser's native context menu event).

#### Dragging and Dropping

`b.DragTo` drags one element onto another:

```go
b.DragTo("#card", "#column")             // drags #card's center onto #column's center
```

`DragTo` is **pointer-based**: it drives a drag with `pointerdown`/`pointermove`/`pointerup` (plus the matching `mouse` events) from the source's center to the target's center.  This is what modern drag-and-drop libraries - [@dnd-kit](https://dndkit.com), Sortable, and friends - listen for, so `DragTo` exercises them.  In [realistic mode](#realistic-interactions) it brings both elements into view *at one scroll position*, checks their actionability, and drives the same drag with real CDP mouse input - so a drag between two rows of the same scrolling list works, and a drag between endpoints that can't share a screen fails and says so instead of collapsing into a click.

`DragTo` also has a **matcher form** whose subject is the *source*: pass only the target, and poll the source with `Eventually`.  This waits until both elements are present and the drag can be performed - folding the readiness wait into the action, instead of asserting both endpoints exist first:

```go
Eventually("#card").Should(b.DragTo("#column"))
```

**`DragTo` is the whole gesture.**  The press, the moves, and the release all happen inside the one call, so there is no seam to assert in.  That's fine when the thing you're testing is the *drop* - but a spec whose subject is the **mid-drag** state needs the legs by hand: a tree row that auto-expands after a hover dwell, a drop-target highlight, a spring-loaded folder.  Drive those with a [low-level pointer](#driving-the-pointer-directly).  `b.GetBoundingBox` reports in viewport CSS pixels, the space `Pointer.MoveTo` takes, so `CenterX`/`CenterY` are the coordinates to send:

```go
src, tgt := b.GetBoundingBox("#row"), b.GetBoundingBox("#folder")   // measure BOTH before pressing
p := b.Pointer()
p.MoveTo(src.CenterX, src.CenterY)
p.Down()
p.MoveTo(tgt.CenterX, tgt.CenterY)

Eventually("#folder").Should(b.HaveAttribute("aria-expanded", "true"))   // asserted with the button still down

p.Up()
```

Measure both endpoints *before* the press, the way `DragTo` does, and for the same reason: a measurement taken between the legs can be taken after something moved.

`DragTo` does **not** drive native HTML5 drag-and-drop (the `draggable` attribute and the `dragstart`/`dragover`/`drop` event family).  Synthesizing the native protocol convincingly requires the real OS-level drag machinery, which is outside Biloba's atomic model.  If you need to test a native HTML5 `draggable` interaction, drop down to chromedp via `b.Context`.

#### Scrolling the Mouse Wheel

`b.ScrollWheel` scrolls the mouse wheel over an element:

```go
b.ScrollWheel("#scroll-box", 0, 200)     // scrolls down 200px
b.ScrollWheel("#scroll-box", 50, 0)      // scrolls right 50px
```

Positive `deltaY` scrolls down and positive `deltaX` scrolls right (the standard wheel convention).  The fast version dispatches a synthetic `wheel` event at the element's center (so the app's `wheel` handlers fire) and then - because synthetic wheel events don't actually move the page - manually scrolls the nearest scrollable ancestor, *unless* a handler called `preventDefault()` (mirroring how a real browser suppresses scrolling).  In [realistic mode](#realistic-interactions) it scrolls the element into view and dispatches a real CDP wheel event, which is genuine trusted input and so scrolls the page itself.

`ScrollWheel` is a dual method: when you drop the selector it returns a matcher you can poll, so you can fold readiness-waiting into the scroll:

```go
Eventually("#scroll-box").Should(b.ScrollWheel(0, 200))
```

It fails the spec if the element can't be found (or, in realistic mode, isn't actionable).

#### Middle-Clicking

`b.MiddleClick` middle-clicks (auxiliary-clicks) an element, following the same dual immediate/matcher convention, visible+enabled checks, and [pointer options](#pointer-options-offsets-and-modifiers) as `Click`:

```go
b.MiddleClick("#row")                       // fires mousedown/mouseup/auxclick

Eventually("#row").Should(b.MiddleClick())  // matcher form polls until clickable
```

The fast version dispatches `mousedown`/`mouseup`/`auxclick` events with the middle button (a middle click fires `auxclick`, not `click`).  In [realistic mode](#realistic-interactions) it scrolls into view, waits for stability, checks for occlusion, and dispatches a real middle-button click.

On Windows, Chrome starts its autoscroll when the middle button goes down over anything that scrolls, the page included, and then sends the page `mousedown` and `mouseup` but no `auxclick`.  A user's click does the same, so realistic mode does not hide it: `b.Realistic().MiddleClick` fires `auxclick` there only on a link, when nothing under the pointer scrolls, or when the page calls `preventDefault()` on the `mousedown`.  Autoscroll stays on after the click, and the next realistic click, of any button, only ends it: the page gets its `mouseup` but no `click`.  A page that has to see `auxclick` from Windows users should prevent the `mousedown`.  The fast version fires all three events on every platform.

To shift-click, ctrl-click, and so on, hold modifiers with `b.Shift()`/`b.Ctrl()`/`b.Alt()`/`b.Meta()` - see [Pointer Options](#pointer-options-offsets-and-modifiers).

#### Tapping (Touch)

`b.Tap` taps (touches) an element, following the same dual immediate/matcher convention and visible+enabled checks as `Click`:

```go
b.Tap("#row")                       // dispatches a synthetic touch tap

Eventually("#row").Should(b.Tap())  // matcher form polls until tappable
```

The fast version simulates a touch tap at the element's center: it dispatches `pointerdown`/`pointerup` (with `pointerType: 'touch'`) and `touchstart`/`touchend` `TouchEvent`s, then a culminating `click` (a tap normally ends in a click).  In [realistic mode](#realistic-interactions) it scrolls into view, waits for stability, checks for occlusion, and dispatches a real CDP touch (`touchStart`/`touchEnd`) - genuine trusted touch input.

### Hovering, Focusing, and Scrolling

Alongside `Click`, Biloba provides a few more first-class interactions, all following the same dual immediate/matcher convention:

```go
b.Focus("input.search")          // focuses the first matching element (must be visible and enabled)
b.Blur("input.search")           // blurs the first matching element (fires its blur/onBlur handler)
b.Hover(".menu")                 // fires hover events at the first matching element (must be visible)
b.ScrollIntoView("#footer")      // scrolls the first matching element into view
```

Each also returns a matcher when called with no arguments, so you can poll:

```go
Eventually("input.search").Should(b.Focus())
Eventually("input.search").Should(b.Blur())
Eventually(".menu").Should(b.Hover())
Eventually("#footer").Should(b.ScrollIntoView())
```

To blur whatever holds focus without naming it, use `b.BlurFocused()`.  It blurs the document's `activeElement`, firing its blur handler, and does nothing (and succeeds) when no element is focused or the `<body>` is.  It blurs a focused `<iframe>` element from the embedding page and does not reach into the frame.  On a [frame handle](#working-with-cross-origin-iframes) it acts on the frame's own document.

```go
b.BlurFocused()                                   // whatever has focus loses it
Eventually(b).Should(b.HaveNothingFocused())      // assert that nothing does
```

`BlurFocused` blurs once and does not wait for anything, so it is a one-shot mutation like `Run` and `SetCookie`: configuring it with `WithTimeout`, `WithPolling`, `WithContext`, or `Immediate` is an error.  It does not wait for focus to be gone, either.  When the page reacts to the blur, assert on the reaction (`Eventually("html").ShouldNot(b.HaveClass("kb-dockless"))`); when you need the focus itself gone, add the `HaveNothingFocused` assertion.

`b.Blur` is handy for firing commit-on-blur handlers after a `SetValue` - `b.SetValue("#name", "New"); b.Blur("#name")` - since `SetValue` no longer blurs text inputs for you.  A blur event only fires if the element is actually focused; `SetValue` leaves the text input focused, so that pairing works.

Bare `ScrollIntoView` delegates to the browser's native `scrollIntoView()`, which scrolls every scrollable ancestor until the element is in view.  `ScrollOption`s take control of the scroll when you need it — this is the deterministic, *instant* middle ground between the no-scroll fast track and the full `Realistic()` scroll:

```go
b.ScrollIntoView("#row", b.WithinScroller(".virtual-list"))   // scroll a specific container, not the nearest ancestor
b.ScrollIntoView("#section", b.AtTopOffset(96))               // land the target 96px below the container top
b.ScrollIntoView("#section", b.WithinScroller(".pane"), b.AtTopOffset(96))
b.ScrollIntoView("#row", b.Centered())                        // center it vertically
b.ScrollIntoView("#thumb", b.Aligned(biloba.ScrollNearest, biloba.ScrollCenter))   // center it horizontally; move vertically only if it is out of view
```

`b.WithinScroller(container)` scrolls the given container (any CSS/XPath/Locator) rather than letting the browser pick; `b.AtTopOffset(px)` lands the target `px` pixels below the container's top edge instead of flush against it — the "clear the sticky header" case.

`b.Aligned(block, inline)` says where the element lands on each axis, with the values of the DOM's `scrollIntoView({block, inline})`: `biloba.ScrollStart`, `biloba.ScrollCenter`, `biloba.ScrollEnd`, and `biloba.ScrollNearest` (scroll as little as it takes, and not at all if the element is already in view).  `block` is the vertical axis and `inline` the horizontal one.  `b.Centered()` is shorthand for `b.Aligned(biloba.ScrollCenter, biloba.ScrollNearest)`.  Without `WithinScroller` an alignment goes to the browser's own `scrollIntoView`, so it still scrolls every scrollable ancestor: a bar inside a card body that scrolls itself, inside a scrolling page, ends up centered in both.  With `WithinScroller` Biloba aligns the element against that one container, on both axes, and leaves everything else where it is.  An alignment and `AtTopOffset` say contradictory things, so combining them fails the spec at once.

Options work in the matcher form too (`Eventually("#section").Should(b.ScrollIntoView(b.AtTopOffset(96)))`).  Every one of these scrolls is instant, even on a page whose CSS sets `scroll-behavior: smooth`, so the element is where it was sent as soon as `ScrollIntoView` returns.  It pairs naturally with [`b.BeInViewport()`](#geometry) as the assertion half.  This is a good-enough, occlusion-*un*aware scroll; when you need the animated, hit-tested version, drop to [realistic interactions](#realistic-interactions).

### Scrolling an Element

To put a scroller at a given position, or move it by an amount, use `b.ScrollTo` and `b.ScrollBy` instead of writing `scrollTop` from JavaScript:

```go
b.ScrollTo(".scroller", b.ScrollTop(400))                 // scrollTop = 400
b.ScrollTo(".gallery", b.ScrollLeftMax())                // all the way to the right
b.ScrollTo(".pane", b.ScrollLeft(0), b.ScrollTop(0))      // both axes
b.ScrollTo(".picker__list", b.ScrollTopMax())            // to the bottom
b.ScrollBy(".scroller", 0, 40)                            // scrollTop += 40
b.ScrollBy(".scroller", 0, -150)                          // negative deltas scroll up (and left)
```

`ScrollTo` takes the axes you want to set, `b.ScrollTop(y)` and `b.ScrollLeft(x)`, and leaves an axis you don't name where it is.  It needs at least one.  `b.ScrollTopMax()` and `b.ScrollLeftMax()` scroll to the end of that axis: `b.ScrollTopMax()` does what `scrollTop = scrollHeight` does.  `ScrollBy(selector, dx, dy)` moves both axes by the deltas you give.

The `html` element is the page, as it is for [`b.GetScrollOffset`](#geometry): `b.ScrollTo("html", b.ScrollTop(400))` is `window.scrollTo(0, 400)`, and `b.ScrollBy("html", 0, 200)` is `window.scrollBy(0, 200)`.

Both write the scroll position instantly, whatever the page's CSS `scroll-behavior` says, and return as soon as the write is done.  The page's `scroll` event fires on its own a frame later.  Biloba does not wait for it, so a spec that needs the page to have handled the scroll waits for whatever the handler does, the usual way:

```go
b.ScrollBy(".scroller", 0, 300)
Eventually("#reading-anchor").Should(b.HaveInnerText("Chapter 2"))
```

`ScrollTo` and `ScrollBy` are dual methods.  The fully-applied form polls until the element is present, then writes (`Immediate()`, `WithTimeout()`, and the other knobs apply as usual), and dropping the selector gives you a matcher:

```go
Eventually(".scroller").Should(b.ScrollTo(b.ScrollTop(0)))
Eventually(".scroller").Should(b.ScrollBy(0, 40))
```

Finding the element and writing to it happen in one atomic step in the browser, so an attempt that doesn't find the element writes nothing: only the attempt that succeeds scrolls, and a poll scrolls once.  Like the other DOM methods, they reach into same-origin iframes through `>>>` and work on a [frame handle](#working-with-cross-origin-iframes).

`Hover` is, like `Click`, a pragmatic simulation: it synchronously dispatches the pointer/mouse events associated with hovering (`pointerover`, `mouseover`, `pointerenter`, `mouseenter`, `mousemove`).  This triggers JavaScript hover handlers - for example a menu that opens on `mouseenter` - but it does **not** activate CSS `:hover` styling, which only responds to a real pointer.  If you need to exercise CSS `:hover`, use [realistic interactions](#realistic-interactions) (or drop down to chromedp's input domain yourself).

### Selecting Text

A whole class of UIs - annotation tools, rich-text editors, "highlight a phrase → floating menu → Define" affordances - key off the user *selecting text*.  Biloba gives you first-class primitives for this so you don't have to hand-roll `document.createRange()` + `window.getSelection()`:

```go
b.SelectText("#passage")         // selects all of the element's text
b.SelectRange("#passage", 4, 9)  // selects characters [4, 9) - across the element's text nodes
b.ClearSelection()               // clears the active selection
```

Both `SelectText` and `SelectRange` produce a genuine `window.getSelection()` range - the same object the browser builds when a user drags across text - and then dispatch a `mouseup` on the element, since selection-driven toolbars typically open on `mouseup`.  `SelectRange`'s offsets count characters into the element's text content (start inclusive, end exclusive) and are mapped across nested text nodes, so selecting across a `<strong>` in the middle of a paragraph works as you'd expect.  It fails the spec if the range is out of bounds.

`SelectRange` covers offset-based selection; when you'd rather select a _word_ - say, to drive a "highlight a phrase → floating menu → Define" affordance - hand `SelectText` the substring instead.  It selects the first occurrence by default, and a `b.Occurrence(n)` option (1-based) disambiguates a word that repeats:

```go
b.SelectText("#passage", "fox")                    // selects the first "fox"
b.SelectText("#passage", "fox", b.Occurrence(2))   // selects the second "fox"
```

This saves you the hand-rolled `TreeWalker`/`Range` dance for "select the Nth occurrence of a word and fire the selection menu".  The matcher form **requires** an explicit `b.Occurrence(n)` so it can't be confused with the existing select-all immediate form (`b.SelectText("#passage")`):

```go
Eventually("#passage").Should(b.SelectText("fox", b.Occurrence(2)))
```

Like the other interactions they follow the dual immediate/matcher convention (`SelectRange`'s matcher form drops the selector):

```go
Eventually("#passage").Should(b.SelectText())
Eventually("#passage").Should(b.SelectRange(4, 9))
```

To assert on *what* ended up selected, read the selection back as a plain expression:

```go
b.SelectRange("#passage", 4, 9)
Eventually("window.getSelection().toString()").Should(b.EvaluateTo("quick"))
```

These are pragmatic simulations on both tracks (they build the range directly rather than dragging a real pointer); for a genuine pointer-drag selection drop to chromedp via `b.Context`.

### Realistic Interactions

Biloba's interactions are fast, atomic [pragmatic simulations](#pragmatism-how-biloba-interacts-with-the-dom) by default - and for the overwhelming majority of your specs that is exactly what you want.  But the realism Biloba trades away (occlusion, scroll-into-view, genuine CSS `:hover`) is occasionally the very thing you want to guard against regressing.  Rather than make you hand-roll chromedp for those cases, `b.Realistic()` gives you a view of the tab whose interactions are performed with **real Chrome DevTools Protocol input**:

```go
rb := b.Realistic()
rb.Click("#submit")                    // scrolls into view, refuses to click through an overlay, dispatches a real mouse click
Eventually(".menu").Should(rb.Hover()) // moves the real mouse, activating CSS :hover
```

`b.Realistic()` returns a `*Biloba` that shares this tab's Chrome connection and state - it's the *same tab*, just with `Click` and `Hover` routed through CDP.  The default `b` is untouched, so the rest of your suite keeps Biloba's fast behavior.  This is meant to be used per-spec, for the handful of "smoke tests" where realism matters; realistic interactions cost real CDP roundtrips and can reintroduce the timing sensitivity Biloba's atomic model avoids - that's the deliberate cost, which is why it's opt-in.

In realistic mode:

- **`Click`** scrolls the element to the center of the viewport - unless it is already entirely on screen and topmost at its center, in which case the page stays where it is - **waits for its box to stop moving**, verifies it is enabled and is the topmost element at its center point (so an occluding overlay or an off-screen element does **not** click through - the matcher form keeps polling, the immediate form fails the spec), moves the real pointer to it (so hover-gated clicks register), looks at the target once more (moving the pointer runs the page's own `pointerenter`/`mousemove` handlers, which can move, cover, disable or select it), then dispatches a real `mousePressed`/`mouseReleased` where it now is.  If the page changed the target on the way, the attempt is refused with `the page changed the target when the pointer moved onto it: ...` and tried again; a checkbox or radio the page put in the desired state is left alone.  This is the inverse of plain `Click`, which clicks the element directly regardless of what's on top of it.  Clicks through `>>>` same-origin iframe boundaries are translated to top-level viewport coordinates (through the frame's border, padding, and a CSS scale, so a frame shown at half size still gets its click on the right control; a frame that is rotated or skewed is refused, saying so) so the real mouse lands in the right place, and the translated point must land on the iframe in each parent document too: something in the page that covers the frame there is refused like an overlay inside the frame.  [Pointer options](#pointer-options-offsets-and-modifiers) are honored natively: `b.At(x,y)` retargets to the offset point, which is then held to the same checks as a centre click: the element must be enabled, the point must be in view, and the element must be the topmost thing at that exact point, in its own document and through every parent frame (so a point under a cover is refused even when the element's centre is clear), and `b.Shift()`/etc. hold a real CDP modifier bitmask down.
- **`ClickEachImmediately`** clicks every matching element with real input, scrolling and re-measuring each in turn, and skipping any that are hidden, disabled, off-screen, or obscured.
- **`DblClick`** / **`RightClick`** / **`MiddleClick`** apply the same scroll/stability/occlusion machinery as `Click`, then dispatch a real double-click (two click sequences with an incrementing click-count, so Chrome fires a genuine `dblclick`), right-button click (firing the browser's native `contextmenu`), or middle-button click (firing `auxclick`, except where Windows [starts autoscroll instead](#middle-clicking)) - all honoring pointer options.
- **`DragTo`** measures stable, actionable points for *both* the source and target **at one scroll position**, then drives a real CDP pointer drag - press at the source, several interpolated moves toward the target, release at the target - so pointer-based drag-and-drop libraries see genuine pointer input (it still does not drive native HTML5 `draggable`).  The single scroll position matters: measuring one endpoint at a time scrolls the target into view and moves the source out from under the coordinate already recorded for it, and for two rows of one `overflow: auto` list both coordinates land on the pane's center - where the press and release arrive together and the page receives a click on the target.  So Biloba tries the current scroll position first (the common case, and it disturbs nothing), then the pair framed around their midpoint, then each endpoint scrolled in with the other scrolled second (which is what endpoints in separate panes need).  If no position shows both - endpoints further apart than their pane is tall - it fails and names both endpoints rather than dispatching a drag it knows is wrong.
- **`ScrollWheel`** scrolls the element into view, measures a stable, actionable point, then dispatches a real CDP wheel event there - genuine trusted input that actually scrolls the page (unlike the synthetic fast `ScrollWheel`, which dispatches a `wheel` event and then manually scrolls the nearest scrollable ancestor).
- **`Tap`** applies the same scroll/stability/occlusion machinery as `Click`, then dispatches a real CDP touch (`touchStart`/`touchEnd`) at the element's center (or `b.At` offset) - genuine trusted touch input (unlike the synthetic fast `Tap`, which dispatches touch/pointer events plus a `click`).
- **`Hover`** scrolls into view and moves the real mouse to the element's center, which - unlike the synthetic `Hover` - activates genuine CSS `:hover` (e.g. a menu that only appears via a `:hover` rule).
- **`SetValue`** drives form controls with real input: a text input is focused with a real click, cleared, and typed with real key events (then blurred to fire `change`); a checkbox is toggled with a real click, and a radio group is set with a real click on the option holding the value (both are left alone if already in the desired state).  The click goes through the same actionability checks as `Click`, so a covered checkbox or radio is refused rather than set.  Biloba decides whether to click after the control has stopped moving, so a checkbox or radio the page changed, replaced, or turned into something else in the meantime is not clicked on stale information: it is left alone or the action tries again.  A text input types a string as it is, a number as the digits it was written with (`12345678901`, not `1.2345678901e+10`), a boolean as `true` or `false`, and `nil` as nothing; `ValueLabel` is for a `<select>` and is refused at once on anything else.  `<select>` and multi-selects fall back to the fast JS path, because a native picker can't be driven by a real pointer (Playwright's `selectOption` sets them programmatically too).
- **`Type`** / **`SendKeysToWindowImmediately`** already use real CDP key events; in realistic mode they additionally scroll the element into view before typing.

**What "topmost at its center" means.**  Biloba takes the center of the part of the element that is inside the viewport and asks the page what is there with `document.elementFromPoint`.  The element is topmost when the answer is the element itself or something inside it, shadow DOM included.  When a sticky header, a modal backdrop, a cookie banner, or a tooltip covers that point, it isn't: Biloba scrolls the element to the center of the viewport and checks again.  If it is still covered there, the interaction keeps polling and, at the deadline, fails with the reason the last attempt was refused (see below).  Biloba checks that one point, not the whole box, so an element with a covered edge but a clear center is topmost.  An overlay with `pointer-events: none` doesn't count, because `elementFromPoint` sees through it.

**Why a click was refused.**  A refused attempt says why, in one line, and the timeout (or the `Immediate()` failure) shows the last one:

```
#toolbar-btn is not actionable: hit-test at offset (2,2) → viewport (499.6,121.3) landed on div.toolbar-float-anchor, not the target; target rect 497.6,119.3 145×39
```

The reason names the point it tested (the centre, or the `b.At` offset), what was at that point, and the target's rect, so you can tell an overlay from a point that is simply not on the target.  Two readings get a hint of their own.  When the thing at the point is an *ancestor* of the target, it is usually a rounded corner, padding, or a part of the target that does not hit-test, rather than something laid over it.  When the point is within a pixel of the target's edge, the line adds that text and inline boxes hit-test against pixel-snapped bounds, so the offset should move inward.  The other refusals read `the target is disabled` (including through a `<fieldset disabled>`), `the point is outside the viewport`, and, for a frame, `the point is covered in the embedding document by <element>`.  Elements are described by tag, `#id`, the first classes, and `data-testid` when there is one.

All keep Biloba's dual immediate/matcher API (`rb.Click("#go")` vs `Eventually("#go").Should(rb.Click())`).  For a custom gesture - drawing a stroke, scrubbing a slider - [drive the pointer directly](#driving-the-pointer-directly) with `b.Pointer()`.  For anything else you can still [drop down to chromedp](#codechromedpcode-breaking-the-fourth-wall) via `b.Context`.

#### Using realistic mode across a spec or a suite

`b.Realistic()` is the single mechanism for opting into realism; it composes at whatever scope you need:

- **One interaction** - call it inline; the handle is cheap to make: `b.Realistic().Click("#submit")`.
- **A whole spec** - grab a handle once and use it throughout: `rb := b.Realistic()`.
- **A group of specs** - swap the shared tab in a `BeforeEach`, gated on a Ginkgo [label](https://onsi.github.io/ginkgo/#spec-labels) so you can run or skip the realistic smoke tests as a set:

```go
var _ = Describe("checkout (realistic smoke)", Label("realistic"), func() {
    var rb *biloba.Biloba
    BeforeEach(func() { rb = b.Realistic() })

    It("rejects a click through the cookie banner", func() {
        rb.Click("#purchase")
        // ...
    })
})
```

Then `ginkgo --label-filter='realistic'` runs only the realistic lane and `--label-filter='!realistic'` skips it (handy for keeping the slow/flake-prone realism checks out of the fast inner loop).

#### The interaction capability matrix

Biloba's interactions run on two tracks: the fast default (`b`) is an atomic Javascript simulation optimized for speed and stability; the realistic track (`b.Realistic()`) drives real Chrome DevTools Protocol input.  This table is the honest contract - what each track actually does, and where the fast track deliberately is *not* realistic.  (Selection - `b.ByRole`/`ByText`/`ByLabel`, CSS, XPath, `>>>` - is track-agnostic: it works identically through either handle.)

| Interaction | Fast track (default `b`) | Realistic track (`b.Realistic()`) |
|---|---|---|
| `Click` | visible + enabled, then `el.click()` - **clicks through overlays and off-screen elements** | scroll into view → stability wait → topmost-at-point (occlusion) check → real pointer move + `mousePressed`/`mouseReleased` |
| `Click(…, b.At(x,y))` | synthetic `click` at the offset's `clientX/clientY` (any option switches off `el.click()`) | real CDP click at the offset point (iframe-translated), with the same enabled, in-view and topmost checks as a centre click, made at that point |
| `Click(…, b.Shift()…)` | synthetic click carrying the modifier flags | real click with the modifier bitmask held in CDP |
| `ClickEachImmediately` | `el.click()` on every visible+enabled match | real click on each, re-measured; skips hidden/disabled/off-screen/obscured |
| `DblClick` | two `el.click()`s + a `dblclick` event | real double-click (incrementing click-count) with full actionability |
| `RightClick` / `MiddleClick` | synthetic `mousedown`/`mouseup` + `contextmenu` / `auxclick` | real right/middle-button click (native `contextmenu` / `auxclick`; on Windows a middle click on something that scrolls [starts autoscroll instead](#middle-clicking)) |
| `DragTo(src,tgt)` | synthetic pointer drag sequence, both centers measured in one atomic read | real CDP pointer drag (press → interpolated moves → release), both endpoints measured at one scroll position; fails if none shows both. Neither drives native HTML5 `draggable` |
| `ScrollWheel(dx,dy)` | `wheel` event, then manually scrolls the nearest scrollable ancestor | real trusted CDP wheel event |
| `Tap` | synthetic touch + pointer events + `click` | real CDP touch (`touchStart`/`touchEnd`) |
| `Hover` | synthetic pointer/mouse events - **does not** trigger CSS `:hover` | real pointer move - activates genuine CSS `:hover` |
| `SetValue` | sets `value`/`checked` + fires `input`/`change` | text: real click-focus + typed keys + blur; checkbox and radio: real click; `<select>`: JS (a native picker can't be driven by a real pointer) |
| `Type` / `SendKeysToWindowImmediately` | real CDP key events (both tracks) | same, plus scroll-into-view first |
| `Focus` | `el.focus()` (both tracks - real engines focus without a side-effecting click) | `el.focus()` |
| `ScrollIntoView` | real `scrollIntoView()` (both tracks) | real `scrollIntoView()` |
| `SetUpload` | CDP `DOM.setFileInputFiles` (both tracks - cannot be simulated in JS) | same |

A couple of deliberate gaps are worth calling out, both reachable via [chromedp](#codechromedpcode-breaking-the-fourth-wall) on `b.Context`:

- **Occlusion on the fast track.** Plain `Click` intentionally clicks through overlays (the atomic, no-scroll default).  When you want to *assert* an element is genuinely clickable without paying for full realistic mode, use the deterministic [`b.BeClickable()`](#existence-counting-visibility-and-interactibility) matcher (visible + enabled + topmost-at-its-center); it stays opt-in rather than changing `Click`'s default, so existing click-through behavior is never silently broken.
- **Native HTML5 drag-and-drop and native `<select>` realism** are not driven by either track by design - drop to chromedp for those.  Device emulation is separate from both tracks: see [Emulating Media and Devices](#emulating-media-and-devices).  Both tracks work inside a cross-origin iframe through a [frame handle](#working-with-cross-origin-iframes): `checkout.Realistic().Click(...)` translates the point into the tab and checks that nothing in the embedding page covers it.

And one asymmetry to expect when you move a spec from one track to the other: **a `position: fixed` footer or banner is invisible to the fast track and perfectly solid to the realistic one.**  `element.click()` does no hit-testing, so the fast track reaches an element the footer is sitting on top of; real pointer input lands on the footer.  A spec that has passed for months can fail the moment it switches to `b.Realistic()`, because a row near the bottom of a short list is genuinely underneath the footer.  Both tracks are right - the realistic one is telling you a user could not reach that element either.  Scroll it clear of the footer (`b.ScrollIntoView(sel, b.AtTopOffset(px))`) rather than assuming your interaction code is wrong.

#### Driving the pointer directly

The realistic track measures, scrolls, and waits before every interaction, and `DragTo` is a single gesture from one element to another.  When you need a gesture of your own - a pen stroke on a drawing canvas, a slider scrubbed at 60Hz while you record the screen - `b.Pointer()` gives you a real pointer to drive one event at a time:

```go
pen := b.Pointer(b.Pen())
pen.MoveTo(100, 200)
pen.Down()
for i := 1; i <= 14; i++ {
    time.Sleep(16 * time.Millisecond)
    pen.MoveTo(100+float64(i)*10, 200)
}
pen.Up()
```

The pointer has four methods:

- `MoveTo(x, y)` moves to a point in CSS pixels from the top-left of the viewport.
- `MoveToElement(selector)` moves to the element's center, or to `b.At(x, y)` from its top-left corner: `p.MoveToElement("#track", b.At(0, 10))`.
- `Down()` presses the primary button where the pointer is, and `Up()` releases it.  Pressing a pressed pointer, or releasing a released one, fails the spec.

The handle remembers its position (it starts at `0, 0`) and whether it is pressed.  Moves while it is pressed carry `buttons: 1`, so the page sees a drag.  `b.Pointer()` is a mouse; `b.Pointer(b.Pen())` is a pen, and every event it dispatches reaches the page as a `PointerEvent` with `pointerType` `"pen"`, reporting a `pressure` of `0.5` while it touches and `0` while it hovers.  A pen works on a page emulating a tablet (`b.SetWindowSize(820, 1180, b.Mobile(), b.TouchScreen())`).

Every call dispatches real CDP input immediately - `MoveTo`, `Down`, and `Up` are one round trip each on a tab.  Nothing scrolls, nothing waits for the page to settle, and nothing is checked for occlusion, so the timing is yours: pace the calls with `time.Sleep` or a `time.Ticker`.  `MoveToElement` is the one call that polls - it waits for the element to exist and be visible, honoring the knobs of the view you made the pointer from (`b.WithTimeout(5 * time.Second).Pointer()`), then dispatches.  It reads the element where it is, so an element whose point is outside the viewport fails the spec instead of receiving input it could never get: scroll it into view first with `b.ScrollIntoView`.  `MoveTo`, `Down`, and `Up` have no wait to tune, so they ignore those knobs.

On a [frame handle](#working-with-cross-origin-iframes), `frame.Pointer()` works in the frame's viewport: Biloba translates each point through the iframe's position (without scrolling the iframe into view), and the frame's page sees the coordinates you passed.

If a spec ends with the pointer still pressed, Biloba releases it, so the next spec does not start with a held button.

### Uploading Files

To attach files to a file input (`<input type="file">`) use `b.SetUpload`:

```go
b.SetUpload("input[type=file]", "/absolute/path/to/avatar.png")
b.SetUpload("#attachments", "./a.txt", "./b.txt") // the input needs the `multiple` attribute for more than one file
```

Setting a file input's files is one of the very few things that genuinely **cannot** be simulated in JavaScript - the browser forbids it for security reasons.  So, unlike most Biloba interactions, `SetUpload` reaches through the Chrome DevTools Protocol (`DOM.setFileInputFiles`) instead of running a snippet in the page.  It fires the input's `change` event just as a real selection would, so your `onchange` handlers run:

```go
b.SetUpload("#avatar", avatarPath)
Eventually("#preview").Should(b.HaveAttribute("src", ContainSubstring("blob:")))
```

`SetUpload` fails the spec if no element matches the selector.  The paths are resolved by the Chrome process, so they must exist on the machine running Chrome.

`SetUpload` is a dual method: drop the selector and it returns a matcher you can poll, so you can wait for the file input to mount before attaching files.  In the matcher form a single file is just a path; multiple files are passed as a `[]string` (bare variadic paths would be indistinguishable from the immediate selector+paths form):

```go
Eventually("#avatar").Should(b.SetUpload(avatarPath))
Eventually("#attachments").Should(b.SetUpload([]string{aPath, bPath}))
```

### Keyboard Input

`b.SetValue` sets an input's value directly and dispatches `input`/`change` events.  That satisfies most applications, but some are wired up to **real keyboard events** - search-as-you-type fields, rich-text editors, and hotkey handlers all listen for `keydown`/`keypress`/`keyup`.  Biloba cannot synthesize those atomically in JavaScript (the browser forbids synthetic key events from actually typing into the page), so it drops down to `chromedp`'s input domain for you.  There are two methods:

- **`b.Type`** is the element-targeted keyboard method - it focuses an element and sends text, named keys, and modifiers to it.  Like Biloba's other actions it [polls](#interacting-with-elements).
- **`b.SendKeysToWindowImmediately`** is the focus-free method - it fires keys at whatever currently has focus (or the document/window for global hotkeys), with no selector and no polling.

#### Typing into an element with `b.Type`

`b.Type` focuses an element and then sends genuine keystrokes - one `keydown`/`keypress`/`keyup` sequence per character.  As on a real keyboard, a page that cancels a key's `keydown` (`preventDefault()`, as terminal emulators such as xterm.js do) sees no `keypress` and nothing is typed for that key.  It is the one keyboard method you reach for to drive a specific element: it takes plain text, named keys from the `biloba.Keys` namespace, and held modifiers, in any mix.

```go
b.Type("input.search", "gophers")                    // type "gophers"
b.Type("input.search", "gophers", biloba.Keys.Enter) // type "gophers" then press Enter (submit)
b.Type("input.search", biloba.Keys.Enter)            // press Enter into the search box
```

Biloba waits until the **first** element matching `selector` exists, is visible, and is enabled, focuses it, and then types the payload (polling by default; use `b.Immediate()` to act once, or `b.WithTimeout(...)` to bound the wait).  Unlike `SetValue`, `Type` **appends** to whatever is already in the field (it types as a user would) and triggers any key-event listeners.

`Type` chooses between its two forms by its arguments (after held modifiers are stripped out):

- **A selector followed by a payload** (two or more arguments, the first a `string`/`XPath`) → the **immediate** form above: the first argument is the element, the rest is what to type.
- **Just a payload** - a single string, or one or more named `Keys` → the **matcher** form: it returns a Gomega matcher you poll yourself, with the selector supplied by `Eventually`:

```go
Eventually("input.search").Should(b.Type("gophers"))
Eventually("#editor").Should(b.Type(biloba.Keys.Enter))
```

(One consequence of that rule: the matcher form can't mix *leading text with trailing keys* - `b.Type("hello", biloba.Keys.Enter)` is read as the immediate form with selector `"hello"`.  That's fine, because the immediate form already polls; reach for the matcher form only when you need a custom `Consistently` or composition.)

The available named keys are exposed on `biloba.Keys`.  These cover the editing, navigation, lock, and function keys you reach for in a browser test: `Backspace`, `Tab`, `Enter`, `Escape`, `Space`, `Delete`, `Insert`; the navigation cluster `ArrowUp`/`ArrowDown`/`ArrowLeft`/`ArrowRight`, `Home`, `End`, `PageUp`, `PageDown`; the locks `CapsLock`, `NumLock`, `ScrollLock`; the misc control keys `ContextMenu`, `PrintScreen`, `Pause`, `Help`, `Clear`; and the function keys `F1` through `F24`.  Each is a `biloba.Key` - for an exotic key that isn't listed (media, IME, launch keys) you can drop down to `chromedp` via `b.Context` and the [chromedp/kb](https://pkg.go.dev/github.com/chromedp/chromedp/kb) package.

#### Sending keys to the focused element with `b.SendKeysToWindowImmediately`

When you want to fire keys at whatever already has focus - a global hotkey handled at the document level, or a follow-up on an element you've just focused - use `b.SendKeysToWindowImmediately`.  It is **focus-free**: there's no selector, the keys land on the document's `activeElement` (or on `document`/`window` if nothing is focused).

```go
b.Click("#editor")                                // focuses the editor
b.SendKeysToWindowImmediately(biloba.Keys.Escape) // Escape, sent to the focused editor
b.SendKeysToWindowImmediately("/")                // a "/" hotkey handled at the document level
```

As the name says, it acts **immediately and never polls** - only you know what *should* be focused when it fires.  When the target appears asynchronously, gate it on a readiness anchor first and then send once:

```go
Eventually("input.search").Should(b.BeFocused()) // wait until it really has focus
b.SendKeysToWindowImmediately(biloba.Keys.Enter) // then send
```

(To type into a *specific* element, use `b.Type`, which focuses it for you and polls.)

#### Holding modifiers (Shift-Enter, Cmd-A)

To hold a keyboard modifier down while typing or sending keys, pass `b.Shift()`, `b.Ctrl()`, `b.Alt()`, or `b.Meta()` alongside the keys (in any position).  These are the **same** modifier options you hold during a [pointer interaction](#pointer-options-offsets-and-modifiers) (`Meta` is Command on macOS and the Windows key elsewhere):

```go
b.Type("textarea", biloba.Keys.Enter, b.Shift())            // Shift-Enter (e.g. soft newline)
b.Type("input", "a", b.Meta())                              // Cmd-A (select all)
Eventually("textarea").Should(b.Type("a", b.Meta()))        // the matcher form takes modifiers too
b.SendKeysToWindowImmediately(biloba.Keys.Enter, b.Meta())  // Cmd-Enter to the focused element (e.g. submit)
```

The modifier flags ride on every dispatched key event, so an app reading `e.shiftKey`/`e.metaKey`/`e.ctrlKey`/`e.altKey` in a `keydown` handler sees exactly the combo you sent.  This is the path to reach for when your app is wired to hotkeys.

A key sent with `Ctrl`, `Alt`, or `Meta` held is a shortcut, and behaves like one in Chrome: it fires `keydown` and `keyup` but no `keypress`, and no text is typed.  `b.Type("input", "a", b.Meta())` leaves the input's value alone; it does not select the text or replace it with an "a".  `Shift` alone still types: `b.Type("input", "a", b.Shift())` fires `keypress` and types the character.  `Alt` is treated this way on every platform.  Biloba encodes keys for a fixed US layout and does not model the characters Option produces on macOS, so to type one (an "é", say) send the character itself.

### Invoking JavaScript on and with selected elements

At the end of the day, Biloba can give you a pile of DOM methods and matchers but you'll still come across a usecase that isn't implemented.  For that, you can head straight to JavaScript and get the job done yourself.  The [Running Arbitrary Javascript](#running-arbitrary-javascript) chapter below discusses how to run JavaScript with Biloba in _general_.  But in this section we focus on how to use Biloba to run JavaScript against selected DOM elements (which - of course, you can do with arbitrary JavaScript, but the API outlined here does the work of selecting elements for you using the same `selector` infrastructure we've discussed throughout this chapter).

You can invoke a method defined on a DOM element (e.g. `focus()` or `scrollIntoView()`) with:

```go
b.InvokeOn(selector, methodName, <optional args>)
```

`InvokeOn` operates on the **first** matching element and returns whatever the called method returns.  Like the other value-getters it [polls](#interacting-with-elements): it waits until an element matching `selector` is present before invoking the method (a method that is undefined or throws surfaces as a spec failure - at the deadline under polling, or immediately under `b.Immediate()`).  You can also pass arguments in - some examples:

```go
b.InvokeOn("#submit", "click") //though you should really just use b.Click("#submit")
b.InvokeOn("input[type='text']", "focus") //finds the first matching element then calles el.focus()
b.InvokeOn("input[type='text']", "scrollIntoView") //finds the first matching element then calles el.scrollIntoView()
b.InvokeOn("h1.title", "append", " - Hello") //calls el.append(" - Hello")
r := b.InvokeOn(".notice", "getAttributeNames") // r has type any but is a slice of strings containing all attribute names
b.InvokeOn(".notice", "setAttribute", "data-age", "17") // calls el.setAttribute("data-age", "17")
Expect(b.InvokeOn(".notice", "getAttribute", "data-age")).To(Equal("17")) // will now pass
```

Similarly, you can use `InvokeOnEachImmediately` to invoke a method and arguments on **all** matching elements.  Like the rest of the `*Immediately` family it acts on the current set immediately (no poll), nothing happens if no elements match, and there is no way, currently, to specify different arguments for different matching elements.

The upshot is that `InvokeOn/InvokeOnEachImmediately` find elements then call `el[methodName](...args)`.  This works well if the element has a relevant method defined on it.

If you want to do something more complex with the element - or you want to call several methods atomically - you can use `InvokeWith/InvokeWithEachImmediately`.  These take a callable snippet of JavaScript and invoke it - passing in the element along with any optional arguments you've provided, and returning the result.  `InvokeWith` polls for its element just like `InvokeOn`; `InvokeWithEachImmediately` is the immediate snapshot for-each variant.  Here's an example:

```go
countCharacters := `(el) => len(el.innerText)`
Expect(b.InvokeWith(".notice", countCharacters)).To(Equal(12.0))
Expect(b.InvokeWithEachImmediately(".notice", countCharacters)).To(HaveExactElements(12.0, 4.0, 73.0))

appendLi := `(el, text) => {
	let li = document.createElement('li')
	li.innerText = text
	el.appendChild(li);
}`
b.InvokeWith("ul", appendLi, "Another Item") //runs on the first <ul>
b.InvokeWithEachImmediately("ul", appendLi, "Another Item For All") //runs on all <ul>s
```

### The XPath DSL

XPath queries provide a powerful way to select DOM elements.  As mentioned above, if you're new to XPath queries you can check out the [MDN docs](https://developer.mozilla.org/en-US/docs/Web/XPath) or the [XPath Cheatsheet at devhints.io](https://devhints.io/xpath).  This will not be an exhaustive XPath tutorial.

XPath queries can be a bit fiddly to write and read.  To promote their use, Biloba provides a mini-DSL for constructing them.

You start building an XPath query with `b.XPath()` and then chain together additional XPath components.

If you call `b.XPath()` with no arguments the query will begin with `//*` (i.e. "find any element in the document").  If you call with a tag-name e.g. `b.XPath("div")` the query will begin with `//div`.  You can also simply provide a full fledged query (anything that begin with `/` or `./`) like so: `b.XPath("//div[@id='foo']")`.

Once you've started your query you layer on additional components using the DSL.  Here's a few examples:

```go
// find a div
b.XPath("div")

//by id
// find any element with id "submit"
b.XPath().WithID("submit")

//by CSS class
// find any element with class "red"
b.XPath().WithClass("red")
// find a button with CSS classes "red" and "highlight"
b.XPath().WithClass("red").WithClass("highlight")

// attributes
// find a disabled button
b.XPath("button").HasAttr("disabled") 
// find an input with attribute name that begin with "astro"
b.XPath("input").WithAttr("type", "text") 
// find an input with attribute name that begin with "astro"
b.XPath("input").WithAttrStartsWith("name", "astro") 
// find any element with attribute name that contains the string "bueller"
b.XPath().WithAttrContains("name", "bueller") 

// textual content
// find a button with text "Next"
b.XPath("button").WithText("Next") 
// find an li with text that starts with "Table of Contents"
b.XPath("li").WithTextStartsWith("Table of Contents") 
// find an quote elment with text that contains "have a dream"
b.XPath("quote").WithTextStartsWith("have a dream") 

// boolean logic
// note we need to use b.XPredicate() to build the predicate to pass to the boolean operators
// find a button with text Add Comment that is not disabled
b.XPath("button").WithText("Add Comment").Not(b.XPredicate().HasAttr("disabled"))
//find a radio button that is disabled
b.XPath("input").WithAttr("type", "radio").HasAttr("disabled")
//find a radio button that is disabled using And
b.XPath("input").And(b.XPredicate().WithAttr("type", "radio"), b.XPredicate().HasAttr("disabled"))
//find a div that is either red with the text Error or orange with the text Warning but without attr "fire-drill"
b.XPath("div").Or(
	b.XPredicate().And(
		b.XPredicate().WithClass("red"),
		b.XPredicate().WithText("Error"),
	),
	b.XPredicate().And(
		b.XPredicate().WithClass("orange"),
		b.XPredicate().WithText("Warning"),
	),
).Not(b.XPredicate().HasAttr("fire-drill"))
```

> Hey now,  that "mini-dsl" of yours ain't looking so "mini" any more.

Yes, yes, all that `XPredicate()` stuff gets verbose and all those boolean operations can pile on.  But it still beats:

```
//div[((contains(concat(' ',normalize-space(@class),' '),' red ')) and (text()='Error')) or ((contains(concat(' ',normalize-space(@class),' '),' orange ')) and (text()='Warning'))][not(@fire-drill)]
```

Back to some more examples.  Let's look at how you can navigate the DOM tree with XPath:

```go
//moving down the DOM hierarchy
//find any (direct) child of a <div> with class "comments"
b.XPath("div").WithClass("comments").Child()
//find any (direct) <p> child of a div with class "comments"
b.XPath("div").WithClass("comments").Child("p")
//find any (direct) <p> child with class "higlight" and text "User" of a div with class "comments"
b.XPath("div").WithClass("comments").Child("p").WithClass("highlight").WithText("User")

//find any descendant of the <div> with id "top"
b.XPath("div").WithID("top").Descendant()
//find any <li> descendant of the <div> with id "top"
b.XPath("div").WithID("top").Descendant("li")
//find any <a> descendant with "target='_blank'" of the <div> with id "top"
b.XPath("div").WithID("top").Descendant("a").WithAttr("target", "_blank")

//moving up the DOM hierarchy
//find the (direct) parent of a <div> with class "comments"
b.XPath("div").WithClass("comments").Parent()

//find any ancestor of the <div> with id "bottom"
b.XPath("div").WithID("bottom").Ancestor()
//find any <section> ancestor of the <div> with id "bottom"
b.XPath("div").WithID("bottom").Ancestor("section")
//find any <section> ancestor with class "outer" of the <div> with id "bottom"
b.XPath("div").WithID("bottom").Ancestor("section").WithClass("outer")
//the nearest <section> ancestor: matches come back in document order, outermost first, so ask for First()
b.XPath("div").WithID("bottom").Ancestor("section").First()

//moving left and right across the DOM hierarchy
//find the next sibling of the <li> with class "red"
b.XPath("li").WithClass("red").FollowingSibling()
//find the next sibling <quote> of the <li> with class "red"
b.XPath("li").WithClass("red").FollowingSibling("quote")
//find the next sibling <li> with class "blue" of the <li> with class "red"
b.XPath("li").WithClass("red").FollowingSibling("li").WithClass("blue")
//ditto but for the preceding sibling
b.XPath("li").WithClass("red").PrecedingSibling()
b.XPath("li").WithClass("red").PrecedingSibling("quote")
b.XPath("li").WithClass("red").PrecedingSibling("li").WithClass("blue")

//selecting elements with children that satisfy a property
//note that we need to use b.RelativeXPath - which constructs a "./" XPath - when using WithChildMatching
//find the <ul> that has a child <li> with text "igloo"
b.XPath("ul").WithChildMatching(b.RelativeXPath("li").WithText("igloo"))

//indexing into elements
//find the last child <li> of the second <ul> on the page
b.XPath("ul").Nth(2).Descendant("li").Last()
```

#### Matching text with the XPath DSL

For "the element that says X" prefer a [text locator](#selecting-by-locator) - `b.ByText`/`b.ByTextContains` match on *visible* text (what the user actually perceives) rather than a raw XPath `text()` node.  Reach for the XPath DSL's text predicates only when you need to scope an exact `text()` match to a specific tag:

```go
b.XPath("button").WithText("Submit")       // only <button> elements
b.XPath("button").WithTextContains("Subm") // only <button> elements
```

Under the hood, `b.XPath()` returns an object of `type XPath string`.  You can use `fmt.Println(x)` to see the XPath query generated by the DSL.

And since the DSL always returns an `XPath` string you can do things like this (from our example above):

```go
//build out a partial XPath query that selects descendants of the div with id "user-list"
userXPath := b.XPath("div").WithID("user-list").Descendant()

//we can now select specific users by adding onto userXPath:
Eventually(userXPath.WithText("Sally")).Should(b.HaveClass("online"))
Eventually(userXPath.WithText("Jane")).Should(b.HaveClass("online"))
```


## Cookies and Storage

A huge fraction of browser suites need to seed some browser state before exercising the app - most commonly an authentication cookie or a `localStorage` entry - so they can skip the login flow and get straight to the behavior under test.  Biloba provides first-class helpers for cookies, `localStorage`, and `sessionStorage`.

Everything in this section is scoped to the tab's isolated `BrowserContextID`.  Since each Biloba tab lives in its own incognito-like browser context, cookies and storage set on one tab never leak into another - so parallel specs (and multi-tab specs) stay isolated for free.

> **You must navigate to a real origin first.**  Cookies and web storage are associated with an origin, and `about:blank` has an _opaque_ origin that cannot hold either.  Always `b.Navigate(...)` to a real URL before setting cookies or storage.

### Cookies

Set, read, and clear cookies with `b.SetCookie`, `b.GetCookies`, and `b.ClearCookies`:

```go
BeforeEach(func() {
	b.Navigate("http://localhost:8080/home")

	// seed the login cookie so we skip the login flow
	b.SetCookie(biloba.Cookie{Name: "user", Value: "Joe"})

	// clear all cookies after each spec so state doesn't leak
	DeferCleanup(b.ClearCookies)
})

It("is logged in", func() {
	b.Navigate("http://localhost:8080/home")
	Eventually("#user-name").Should(b.HaveInnerText("Joe"))
})
```

A `biloba.Cookie` only requires a `Name` and `Value`.  Whenever you don't provide a `Domain`, Biloba associates the cookie with the tab's current URL (an explicit `Path` still applies on top of that origin).  Because of this, **the tab must be on a real origin when you set such a cookie** - a cookie can't attach to `about:blank`, so `SetCookie` fails the spec with a clear message if you try (navigate first, or set the `Domain` explicitly).  You can also set `Domain`, `Path`, `Secure`, `HTTPOnly`, and `SameSite` (one of `"Strict"`, `"Lax"`, or `"None"`) explicitly.  Provide an `Expires` time to set a persistent cookie - leave it as the zero `time.Time` to set a session cookie:

```go
b.SetCookie(biloba.Cookie{
	Name:    "user",
	Value:   "Joe",
	Domain:  "localhost",
	Expires: time.Now().Add(180 * 24 * time.Hour),
})
```

You can pass multiple cookies to a single `SetCookie` call.  `b.GetCookies()` returns a `biloba.Cookies` slice for all the cookies in the tab's browser context (the returned `Cookie`s have their `Session` field set to `true` for session cookies and a populated `Expires` for persistent ones).

#### Asserting on Cookies

`b.HaveCookie(name)` is a matcher you assert against the tab itself.  It passes if the tab has a cookie whose name matches - `name` may be a string (exact match) or a Gomega matcher:

```go
Eventually(b).Should(b.HaveCookie("session"))
Expect(b).To(b.HaveCookie(ContainSubstring("my_guid")))
```

You can chain refinements onto the matcher to further constrain the _same_ cookie.  Each refinement takes a string (exact match) or a Gomega matcher:

```go
Expect(b).To(b.HaveCookie("session").WithValue("abc123").WithPath("/"))
Expect(b).To(b.HaveCookie(ContainSubstring("my_guid")).WithValue(ContainSubstring("ABCD-1")))
Expect(b).To(b.HaveCookie("session").WithDomain("localhost").WithSecure())
```

The available refinements are `WithValue`, `WithPath`, `WithDomain`, `WithSameSite`, and the boolean flag refinements `WithSecure(...)` and `WithHTTPOnly(...)`.  The flag refinements take an optional bool: called with no argument they assert the flag is `true` (`WithSecure()` is shorthand for `WithSecure(true)`), and `WithSecure(false)` asserts the cookie is _not_ Secure.  All of the refinements must hold for a single cookie - if two cookies each satisfy some-but-not-all of the refinements the matcher does not pass.

The same query plays double duty.  As an assertion you hand it to `Should`/`Eventually` and spell it `HaveCookie` (above); as a **predicate** you hand it to the `Find`/`Filter` helpers on the `Cookies` slice returned by `b.GetCookies()` and spell it `CookieMatching`.  `Find` returns the matching `Cookie` and a bool reporting whether one was found:

```go
cookie, ok := b.GetCookies().Find(b.CookieMatching("session").WithPath("/admin"))
admins := b.GetCookies().Filter(b.CookieMatching(ContainSubstring("session")))
```

`HaveCookie` [captures](#capturing-values-from-matchers) too - chain `.Capture(&cookie)` (in any order relative to the refinements) to keep the cookie that satisfied *every* refinement, instead of polling for it and then looking it up again with `GetCookies().Find`:

```go
var cookie biloba.Cookie
Eventually(b).Should(b.HaveCookie("session").WithSecure().Capture(&cookie))
Expect(cookie.Value).To(HavePrefix("v2."))
```

`b.HaveNumCookies(expected)` asserts on the number of cookies on the tab.  `expected` may be an int (exact match) or a Gomega matcher:

```go
Expect(b).To(b.HaveNumCookies(2))
Expect(b).To(b.HaveNumCookies(BeNumerically(">", 0)))
```

### Local and Session Storage

`b.LocalStorage()` and `b.SessionStorage()` return typed handles for interacting with the corresponding web-storage area:

```go
b.LocalStorage().Set("count", 3)

var count int
b.LocalStorage().Get("count", &count) // count == 3
```

Both handles expose the same methods: `Set(key, value)`, `Get(key, ...pointer)`, `GetAll()`, `Remove(key)`, `Clear()`, and `Length()`.

**Type handling:** values are JSON-encoded on `Set` and JSON-decoded on `Get`, so you can round-trip any JSON-serializable Go value:

```go
b.LocalStorage().Set("user", map[string]any{"name": "Joe", "admin": true})

var user struct {
	Name  string
	Admin bool
}
b.LocalStorage().Get("user", &user)
```

`Get` takes an optional pointer argument to decode into a specific type (just like [`b.Run`](#running-arbitrary-javascript)).  Without it, `Get` returns the decoded value as type `any` (so numbers come back as `float64`).  `Get` returns `nil` for a missing key.  Values written to storage by the page itself that aren't valid JSON (e.g. a plain `localStorage.setItem("k", "v")`) are returned as their raw string.

> **A missing key leaves your variable at its zero value.**  `Get` is not an assertion - when the key isn't there it simply doesn't write.  So `var count int; b.LocalStorage().Get("count", &count)` leaves `count` at `0`, and `Expect(count).To(Equal(0))` passes for two very different reasons.  When the key's *presence* is part of what you're testing, assert it with `Expect(b).To(b.HaveLocalStorageItem("count"))`, or capture straight off the matcher (below) so the value you hold is one that was really there.

#### Asserting on Storage

`b.HaveLocalStorageItem` and `b.HaveSessionStorageItem` are matchers you assert against the tab.  With a single argument they pass if the key exists; with a second argument they pass if the stored value matches (a string for an exact match, or a Gomega matcher):

```go
Expect(b).To(b.HaveLocalStorageItem("user"))            // key exists
Expect(b).To(b.HaveLocalStorageItem("user", "Joe"))     // exact value
Eventually(b).Should(b.HaveLocalStorageItem("count", BeNumerically(">", 0)))

Expect(b).To(b.HaveSessionStorageItem("token", ContainSubstring("ABCD")))
```

Both of these [capture](#capturing-values-from-matchers), so "wait for it, then use it" stays a single read - and unlike `Get`, a captured value is one the assertion actually observed:

```go
var count int
Eventually(b).Should(b.HaveLocalStorageItem("count", BeNumerically(">", 0)).Capture(&count))
```

`b.HaveNumLocalStorageItems` and `b.HaveNumSessionStorageItems` assert on the number of items in the corresponding storage area.  `expected` may be an int (exact match) or a Gomega matcher:

```go
Expect(b).To(b.HaveNumLocalStorageItems(2))
Expect(b).To(b.HaveNumSessionStorageItems(BeNumerically(">", 0)))
```

## Dialogs and Downloads

Biloba provides support for handling JavaScript dialogs (`alert`, `prompt`, etc.) and file downloads.  There is some amount of complexity here, though so each warrants its own section:

### Handling Dialogs

JavaScript is single-threaded.  Which means that when a dialog box (one of `alert`, `beforeunload`, `confirm`, and `prompt`) pops up... absolutely nothing can be executed until the dialog is handled.

Biloba and the Chrome DevTools Protocol more generally operates by _doing things_ - none of which can be done so long as a dialog is open and unhandled.

That, unfortunately, means that this sort of imperative pattern is not possible:

```go
/* === INVALID === */
b.Click("button")
Eventually(b).Should(b.HaveAlertDialog("Hello there!"))
b.AcceptAlertDialog()
```

as soon as the dialog box appears, nothing else can run.

So, instead, the handling of Dialog boxes needs to be configured _before_ they come up.

To make sure your suite doesn't accidentally get blocked by a dialog box Biloba has a set of default rules for dialog boxes:

- `alert` dialog are automatically acknowledged
- `confirm` and `prompt` dialogs are automatically cancelled
- `beforeunload` is automatically accepted

One dialog is exempt from all of this: `b.Prepare()` ends by navigating the reused tab to `about:blank`, and if the previous spec's page registered a `beforeunload` handler that navigation raises its dialog.  Biloba accepts that one silently - it is not recorded in the new spec's `b.Dialogs()` and it does not print the "you should add an explicit dialog handler" warning.  It belongs to the spec that just ended, not the one about to run.

You can override these by registering a series of dialog handlers.  You can have as many handlers as you'd like and more recently registered handlers get first dibs on new dialog boxes.  All handlers are reset by `b.Prepare()` so you'll need to re-register them between specs (which you typically do, anyway, in a `BeforeEach` or `It`).

You register a handler by calling any of the following:

- `b.HandleAlertDialogs()`
- `b.HandleBeforeunloadDialogs()`
- `b.HandleConfirmDialogs()`
- `b.HandlePromptDialogs()`

each of these return a `DialogHandler` that you then further configure in the following ways:

1. `MatchingMessage(message)` allows you to specify a message matcher so that the handler only applies for a given message.
2. `WithResponse(response)` allows you to provide a response - either `true` or `false` to indicate that you want Biloba to accept or cancel the dialog
3. `WithText(text)` allows you to provide text for Biloba to enter into prompt dialogs.  If no text is provided and the response is set to `true`, `Biloba` will use the prompt's default text.

Here's what this looks like in practice:

```go
//accept any confirm dialogs that ask if the user is ready to proceed
b.HandleConfirmDialogs().MatchingMessage("Are you ready to proceed?").WithResponse(true)

//cancel any confirm dialogs that ask if the user is would like to delete something
b.HandleConfirmDialogs().MatchingMessage(ContainSubstring("delete")).WithResponse(false)

//cancel any confirm dialogs that ask if the user is would like to delete something, unless that something is a pink bunny
//note that order matters here, the latter registration takes precedence
b.HandleConfirmDialogs().MatchingMessage(ContainSubstring("delete")).WithResponse(false)
b.HandleConfirmDialogs().MatchingMessage("Do you want to delete the pink bunny?").WithResponse(true)

//deny any prompts asking for a preferred dessert
b.HandlePromptDialogs().MatchingMessage("What dessert would you prefer?").WithResponse(false)

//accept any prompts asking for a dinner preference, and use the default prompt
b.HandlePromptDialogs().MatchingMessage("What dinner entree would you prefer?").WithResponse(true)

//accept any prompt asking for a beverage preference, and provide the text "coffee"
b.HandlePromptDialogs().MatchingMessage("What beverage would you prefer?").WithResponse(true).WithText("Coffee")

//deny any onbeforeunload dialogs - note that `MatchingMessage` will not work with `beforeunload` dialogs as a custom message cannot be set.
b.HandleBeforeunloadDialogs().WithResponse(false) 
```

if you hang on to the `DialogHandler` reference you can remove it later like so:

```go
coffeeResponder := b.HandlePromptDialogs().MatchingMessage("What beverage would you prefer?").WithResponse(true).WithText("Coffee")
b.RemoveDialogHandler(coffeeResponder)
```

Remember that, in practice, you need to set up your handler _before_ you invoke an action that will bring up the dialog.  Otherwise the default handlers will kick in:

```go
/* === INVALID === */
b.Click("#specify-beverage")
b.HandlePromptDialogs().MatchingMessage("What beverage would you prefer?").WithResponse(true).WithText("Coffee")
Ω("#beverage").Should(b.HaveInnerText("Coffeee")))
```

do this instead:

```go
b.HandlePromptDialogs().MatchingMessage("What beverage would you prefer?").WithResponse(true).WithText("Coffee")
b.Click("#specify-beverage")
Ω("#beverage").Should(b.HaveInnerText("Coffeee")))
```

Note that dialogs are scoped to a tab.  You'll need to register separate handlers for any new tabs you create (or are spawned) in your spec.

### Inspecting Handled Dialogs

In addition to handling dialogs you can also get a list of all dialogs that have appeared in the current spec (this list is cleared out between specs by `b.Prepare()`).

You get the list of dialogs like so:

```go
dialogs = b.Dialogs()
```

you can then filter this list by message and type, and ask for the most recent dialog.  For example:

```go
//get the most recent dialog
b.Dialogs().MostRecent()

//get the most recent prompt dialog
b.Dialogs().OfType(biloba.DialogTypePrmopt).MostRecent()

//get all confirm dialogs that mention deleting things
b.Dialogs().OfType(biloba.DialogTypeConfirm).MatchingMessage(ContainSubstring("delete"))
```

The `Dialog` struct is fairly straightforward:

```go
type Dialog struct {
	Type           page.DialogType 
	Message        string // the message displayed to the user
	DefaultPrompt  string // the default prompt provided to the user (prompt type only)
	HandleResponse bool   // the response Biloba provided while handling this dialog
	HandleText     string // the text Biloba provided while handling this dialog
	Autohandled    bool   // true if no registered handler was found and Biloba's default handlers were used
}
```

and you can make assertions on these various fields a needed.

### Managing Downloads

Actions performed on a tab can result in a file being downloaded.  Biloba automatically tracks these downloads for you and makes them available to query and explore.  Downloads are scoped by tab so you'll need to invoke these methods on the correct tab object to identify them.  Biloba automatically attaches download hooks whenever a tab is created or a spawned tab is attached-to (and, of course, to the reusable root tab).

When a download begins, Biloba starts associates it with its originating tab and starts tracking it.  Downloads eventually will either complete or be cancelled.  Biloba tracks those events as well and updates its download object appropriately.  Once completed Biloba gives you access to the contents of the download, as well as the filename proposed by the browser.

To get a list of all downloads associated with a tab, use:

```go
downloads := b.AllDownloads()
```

this will include active (in-progress) downloads a well as completed and cancelled downloads.

To grab just the completed downloads, use:

```go
downloads := b.AllCompleteDownloads()
```

You can combine this eventually to assert that a download has occurred:

```go
b.Click("#download")
Eventually(b.AllCompleteDownloads).Should(HaveLen(1))
```

Of course, asserting on length can be brittle and lead to unsatisfying failure messages.  Instead, you should use `b.HaveDownloaded` like so:

```go
// we should get a download with the specified filename
Eventually(b).Should(b.HaveDownloaded("hello.pdf"))

// ...optionally refined by URL and/or content
Eventually(b).Should(b.HaveDownloaded("hello.pdf").WithContent([]byte("hello world")))

// ...or matched on content alone (a download has no single primary key, so the filename is optional)
Eventually(b).Should(b.HaveDownloaded().WithContent(ContainSubstring("hello world")))
```

`b.HaveDownloaded()` returns a chainable `DownloadQuery`.  The optional filename argument and the `WithURL`/`WithContent` refinements each take a string/[]byte (exact match) or a Gomega matcher, and only **complete** downloads are considered.  Note that the filename is the _suggested_ filename provided by the browser; the actual filename on disk is opaque and not something you'll need to worry about.

Once the download has completed you can get a reference to it by accessing `b.AllCompleteDownloads()` directly or using its `Find()` method - which takes the same query, spelled `b.DownloadMatching` to read as a predicate:

```go
dl := b.AllCompleteDownloads()[0]
dl := b.AllCompleteDownloads().Find(b.DownloadMatching("hello.pdf"))
```

Once you've got a reference to the download you can do the following:

```go
url := dl.URL //get the originating URL of the download
fname := dl.Filename //get the recommended filename fo the download

dl.IsComplete() //true if complete
dl.IsCancelled() //true if cancelled
dl.IsActive() //true if the download is still in progress

dl.Content() //returns the downloaded content as a []byte array.
```

Behind the scenes, Biloba is setting up temporary directories, managing GUIDs, and keeping track of downloads for you.  And all these pieces get cleaned up between spec runs and after the suite ends.

#### Going the Extra Mile for Stability

There are a couple of gotchas that exist in Chrome that Biloba tries to paper over for you:

1. We'll spare you the details, but it turns out that the bit of configuration that tells Chrome to emit download events gets blown away if you close a tab in the same `BrowserContextID` as another tab.

	OK, fine.  Some details: since Biloba's created tabs all live in separate `BrowserContextID` universes this is typically not a problem.  However if you spawn a tab, and then close it, the download configuration for all other tabs in that `BrowserContextID` (including, potentially, the reusable root tab) will be blown away.  This will immediately cancel any in-flight downloads and prevent any future downloads from happening.  Biloba prevents this by preventing a spawned tab from closing _until_ all downloads associated with its `BrowserContextID` are complete.  Once closed, Biloba reregisters the download configuration for all the sibling tabs.

	**Good news**: you can forget that you read that last paragraph and just use Biloba's APIs without worrying about such things.  Just make sure to use `Eventually(tab.Close).Should(Succeed())` to retry closing a spawned tab in the presence of downloads.

2. Did you know that Chrome limits downloads to a maximum of 10 downloads per tab within any given second?  This can lead to all sorts of fascinating flaky specs.  All is well - until you add that extra spec that does that extra download and the spec randomization happens to align it with the other 5 specs that do a bunch of downloads and they all run within a second and **bam**: failure.

    Biloba prevents this from happening.  It keeps track of the number of downloads in a sliding time window and rate-limits any actions that might generate more downloads for you.  There are limits to what Biloba can do, though, without cluttering up the API.  If you have a single action (example a button click) that generates 8 different downloads it may be possible for flaky specs to resurface.

	If demand warrants (and someone someday opens a GitHub issue) - we can add a `b.BlockUntilSafeToDownload(8)` method.  Or some such.


## Running Arbitrary Javascript

We covered running JavaScript that's scoped to a particular element using `b.InvokeOn/b.InvokeWith` - but Biloba will also happily allow you to run arbitrary JavaScript on the page for any tab.  This can often be a convenient shortcut to make a more complex assertion in JavaScript, or to make assertions on the state of your web application that may be overly difficult/complex to make simply by interrogating the DOM alone.

> **Before you reach for `b.Run`, check for a first-class matcher.**  `b.Run` is the escape hatch - but the things people reinvent with it usually already exist, and the matcher version polls cleanly under `Eventually` where a raw `b.Run` does not.  The single most-reinvented one is **counting elements**: if you're writing `b.Run("document.querySelectorAll(sel).length", &n)`, you want [`b.HaveCount`](#existence-counting-visibility-and-interactibility) - `Eventually(sel).Should(b.HaveCount(7))` (or `b.HaveCount(BeNumerically(">", 10))`).  Likewise, reach for [`b.GetAttribute`](#contents-and-classes)/[`b.GetProperty`](#properties) instead of `getAttribute`/property reads, [`b.HaveInnerText`/`b.HaveTextContent`](#contents-and-classes) instead of reading `innerText`/`textContent`, and a [text locator](#selecting-by-locator) + `ShouldNot(b.Exist())` instead of scanning text in JS.  Keep `b.Run` for genuinely app-specific state.

To run JavaScript:

```go
b.Run(`<your script>`)
```

some examples:

```go
// print something to the GinkgoWriter
b.Run(`console.log("number of records:", app.numRecords)`)

//make an assertion.  The Ginkgo test will fail if this assertion fails
b.Run(`
	var count = document.querySelectorAll("h1").length
	console.assert(count == 17, "%o", {count: count, msg: "is not 17"})
`)

// set up some internal state - this shortcut might be much faster than
// logging in and loading data from a server and will help us focus on testing
// how the web app renders the fixture data vs all the network/auth plumbing instead
b.Run(`
	app.load(` + jsonEncodedFixtureData + `)
	mithril.redraw()
`)
Eventually("#doc-name").Should(b.HaveInnerText("My Fixture Data"))
```

You can also get the result of a JavaScript invocation.  There are two ways to do this.  You can just use the return value which will have type `any`:

```go
result := b.Run("[1+2, 4]") // here result has type `any` and can be hard to work with...
Expect(result).To(Equal([]float64{3.0, 4.0}) // fails - type mismatch
Expect(result).To(HaveExactElements(3.0, 4.0)) // works
```

Because the result is JSON-decoded, **numbers always come back as `float64`** - even a scalar.  So `b.Run("1+3")` returns `float64(4)`, and `Eventually("count").Should(b.EvaluateTo(4))` (an `int`) will *not* match.  Either assert with a numeric matcher - `b.EvaluateTo(BeNumerically("==", 4))` - or decode into a typed pointer as shown below.

or you can provide a typed pointer for Biloba to decode the result into:

```go
var result []int
b.Run("[1+2, 4]", &result)
Expect(result[0] + result[1]).To(Equal(7))
```

You can also save a step by using Biloba's `EvaluateTo` matcher:

```go
Expect("[1+2], 4]").To(b.EvaluateTo(HaveExactElements(3.0, 4.0)))
```

When you run a script purely for its side effects you don't need a decode target at all - just omit it:

```go
b.Run("app.redraw()") // the return value is discarded
```

(passing `nil` explicitly - `b.Run("app.redraw()", nil)` - does the same thing.)  If you *do* pass a non-nil pointer the script must return a JSON-serializable value; a script that evaluates to `undefined` will fail with a directive error reminding you to either drop the decode target or `return` a value.  This is a common stumble with side-effect-only snippets - a bare `(() => { installObserver() })()` evaluates to `undefined` - make sure toomit the target for these.

That covers how we get values _out_ of a JavaScript invocation.  What if you want to _provide_ arguments to a JavaScript function?  Biloba has a nifty little helper for that: `b.JSFunc()`.  Reach for it whenever a Go value goes into the script: `b.Run`'s extra argument is a decode target, not a JavaScript argument, and building the script with `%q` or string concatenation is fragile because Go's `%q` is not JavaScript escaping.  Write `b.Run(b.JSFunc("(sel, n) => document.querySelectorAll(sel).length > n").Invoke(sel, n))` instead; `Invoke` JSON-encodes each argument.

`b.JSFunc(script)` takes an **invocable** snippet of JavaScript.  Invocable simply means that:

```go
"(" + script + ")()"
```

is a valid JavaScript invocation.  `JSFunc` lets you populate the JavaScript invocation with arguments using `.Invoke()`.  Here are some examples:

```go
//this will run console.log(1, [2,3,4], "hello", true, null)
b.Run(b.JSFunc("console.log").Invoke(1, []int{2, 3, 4}, "hello", true, nil))

//here we save off a reusable JSFunc:
adder := b.JSFunc("(...nums) => nums.reduce((s, n) => s + n, 0)")
//and use it to sum up numbers:
var result int
b.Run(adder.Invoke(1, 2, 3, 4, 5, 10), &result)
Ω(adder.Invoke(1, 2, 3.7, 4, 5)).Should(b.EvaluateTo(15.7))
```

`Invoke` simply takes the arguments you pass to it, JSON encodes them, and then invokes the function.  In the case of our `adder` example the literal JavaScript code that is invoked looks like:

```js
((...nums) => nums.reduce((s, n) => s + n, 0))(...[1,2,3,4,5,10])
```

If you want to refer to an existing JavaScript variable or add a JavaScript expression to your function invocation, use `b.JSVar`:

```go
adder := b.JSFunc("(...nums) => nums.reduce((s, n) => s + n, 0)")
//first we define a variable
b.Run("var counter = 10")
//and now we reference it using b.JSVar
Ω(adder.Invoke(1, 2, 3.7, 4, 5, b.JSVar("counter"))).Should(b.EvaluateTo(25.7))
//JS expressions work too
Ω(adder.Invoke(1, 2, 3.7, 4, 5, b.JSVar("counter * 2"))).Should(b.EvaluateTo(35.7))
```

For that last expression the evaluated JavaScript is:

```js
((...nums) => nums.reduce((s, n) => s + n, 0))(...[1,2,3,4,5,counter * 2])
```

if you hadn't used `b.JSVar` the invocation

```go
/* === INVALID === */
Ω(adder.Invoke(1, 2, 3.7, 4, 5, "counter * 2")).Should(b.EvaluateTo(35.7))
```

would have turned into

```js
/* === INVALID === */
((...nums) => nums.reduce((s, n) => s + n, 0))(...[1,2,3,4,5,"counter * 2"])
```

which would evaluate to `"15counter * 2"` 🤦‍♀️

You can always inspect the generated JavaScript with `fmt.Println(b.JSFunc(...).Invoke(...))` a `Invoke` simply returns a string.

> Wait slow down - what happened in that example up there.  Why was `adder` able to access `counter`?

Great catch. all this Javascript runs on the global window object.  That means you can do stuff like this:

```go
var _ = Describe("rendering documents", func() {
	BeforeEach(func() {
		// short-cut to set up the fixture data
		b.Run(`
			var document = {
				"Name": "My Document",
				"Content": "The quick brown fox"
			}
			app.load(document)
		`)
	})

	It("has a green status if the content is short enough", func() {
		Expect("app.contentStatus()").To(b.EvaluateTo("green"))
	})

	It("has a red status if the content is too long", func() {
		b.Run(`
			document.Content += " jumps over the lazy dog"
			app.update(document)
		`)
		Expect("app.contentStatus()").To(b.EvaluateTo("red"))
	})
})
```

> Wait.  Are you writing Javascript unit tests in Ginkgo?

You said it, not me.

### The app-state barrier: `b.GetJSValue`

`b.Run` is a one-shot read - it evaluates once and hands you whatever was there.  `b.GetJSValue(expression)` is its **polling** sibling: it evaluates a JavaScript expression - typically a global path your app exposes - and keeps retrying until that expression is *defined*, then returns the value.

```go
var log []string
b.GetJSValue("window.__storeLog", &log)
Ω(log).Should(HaveExactElements("saving", "saved"))
```

That's a small API.  The reason it exists is not small, and it's worth slowing down for, because it names a trap that eats entire afternoons.

**When you assert that "the app handled the server's response," there are two obvious signals that both look like proof - and neither one is.**

- **The DOM.** In any app with optimistic UI, the click handler writes the new value *synchronously*, before a single byte goes over the wire.  So `Eventually("#name").Should(b.HaveInnerText("Jane"))` passes the instant the click handler runs.  It proves your click handler ran.  It says nothing about whether a response ever came back, let alone whether the app applied it.
- **A Go-side HTTP read.**  Reaching out from your spec to `GET /api/users` and checking the payload bypasses the browser's event loop *entirely*.  It proves the **server** persisted something.  It does not prove the **tab** ever processed the response.

Both of these can be green while the tab has done nothing at all with the result.  That's the flake: the spec's next step assumes reconciliation has happened, and most of the time it has.

The fix is to make the app say so itself.  Have it log its own decisions to a `window.__x` path, and poll *that* - which is a one-liner:

```go
// have the app record each store update as it happens
b.Run(`app.store.on("update", () => {
	window.__storeLog = window.__storeLog || []
	window.__storeLog.push(app.store.state)
})`)

b.Click("#save")

var log []string
b.GetJSValue("window.__storeLog", &log)   // blocks until the tab actually applies the response
Ω(log).Should(HaveExactElements("saving", "saved"))
```

Now the barrier is a *renderer-side* fact: the value can't exist unless the browser ran the code that produced it.

#### That example only works because the log is created *lazily*

Notice where `window.__storeLog` comes into existence: the subscriber creates it, on the first update.  So "the global is defined" and "at least one update has landed" are the same event, which is what makes the comment on that line true.

**`GetJSValue` waits for the value to be defined and nothing more.**  It doesn't know what the value means.  Point it at a log your app creates *eagerly* and you're waiting for nothing:

```go
/* === looks identical.  gates nothing. === */
b.Run(`window.__storeLog = []`)                  // created up front...
b.Run(`app.store.on("update", () => window.__storeLog.push(app.store.state))`)

b.Click("#save")

var log []string
b.GetJSValue("window.__storeLog", &log)          // returns [] on the very first tick
Ω(log).Should(HaveExactElements("saving", "saved"))   // ...and now this races
```

`window.__storeLog` is defined immediately, so `GetJSValue` returns on its first evaluation.  The one signal that couldn't be faked has become a no-op - and on a fast machine the spec is green every time, so nothing ever draws your attention to it.

Eager creation is also the normal way to write a log your app actually ships: a ring buffer that has to be live for a real session gets assigned at store construction, not on first use.  So if you're gating on a real diagnostic rather than one your spec installed a moment ago, assume it's eager until you've read the code.

When your readiness condition is a **predicate over the value** rather than its mere existence, use [`b.EvaluateTo`](#running-arbitrary-javascript) plus [`.Capture`](#capturing-values-from-matchers) - one poll, one read, typed result:

```go
var log []string
Eventually(`window.__storeLog`).Should(b.EvaluateTo(HaveLen(2)).Capture(&log))
Ω(log).Should(HaveExactElements("saving", "saved"))
```

Rule of thumb: `GetJSValue` when *existence* is the fact you're waiting on, `EvaluateTo(...).Capture(...)` when the value has to reach some state.  If you can't say in one sentence why the global cannot exist before the thing you care about has happened, use the second one.

#### When absence is meaningful, use `b.Run` instead

`GetJSValue` **waits** for existence, so it can't express a probe where a missing global is itself a valid reading - its only way to report "not there" is to burn the timeout and fail the spec.  These all want a plain [`b.Run`](#running-arbitrary-javascript) with a defensive `|| []`:

```go
// a write ledger that legitimately doesn't exist on about:blank between navigations -
// "missing" has to read as *quiet*, not as "wait for it"
var writes []string
b.Run(`window.__writeLedger || []`, &writes)
Ω(writes).Should(BeEmpty())

// a render-error channel that is missing on any page that never booted the app -
// "missing" means *no errors*
var errs []string
b.Run(`window.__renderErrors || []`, &errs)
Ω(errs).Should(BeEmpty())

// a flag planted before a JS-only tab switch, where the assertion is that it SURVIVED -
// waiting for it would invert the test
var survived bool
b.Run(`window.__sentinel === "planted"`, &survived)
Ω(survived).Should(BeTrue())

// a baseline taken before an action, which may legitimately be zero
var before int
b.Run(`(window.__saveLog || []).length`, &before)
```

In each of these the `|| []` *is* the assertion, not sloppiness to be tidied up into a "proper" barrier.  `b.Run` is a one-shot read that reports what's there right now, including nothing - which is what a probe over an optional global needs.  The third one especially: `GetJSValue` would happily wait for the sentinel to *appear*, which is the opposite of proving it was never cleared.

A few more details that make `GetJSValue` pleasant to use:

- **It retries through `undefined` *and* through a thrown error.**  `window.__storeLog` doesn't exist yet, so evaluating it may `ReferenceError` - that's a not-ready condition, not a bug, so `GetJSValue` keeps polling.  If it never resolves, the error surfaces in Gomega's `Timed out after…` message at the deadline.
- **`null` is a legitimate value** and returns immediately.  Only `undefined` means "not yet."
- **The optional pointer decodes into a concrete type**, exactly like `b.Run` - which is how you sidestep the JSON-`float64` gotcha (`var n int; b.GetJSValue("app.numRecords", &n)`).  Without a pointer you get `any`, and numbers arrive as `float64`.
- **It's a [polling method](#interacting-with-elements)**, so it honors `WithTimeout`/`WithPolling`/`WithContext` and `Immediate()`.

Finally, the distinction both traps above turn on: `GetJSValue` *fetches a value once it exists*.  When you'd rather poll until a **condition** holds, reach for its sibling matcher [`b.EvaluateTo`](#running-arbitrary-javascript), and [`.Capture`](#capturing-values-from-matchers) the value that satisfied it so you don't re-read the page:

```go
Eventually("window.__storeLog.length").Should(b.EvaluateTo(BeNumerically(">", 0)))

var log []string
Eventually("window.__storeLog").Should(b.EvaluateTo(HaveLen(2)).Capture(&log))
```

### Running asynchronous Javascript

`b.Run` evaluates a _synchronous_ expression.  Modern web applications, however, often expose `async` APIs (`fetch`, dynamic `import`, `await app.load()`).  To work with these use `b.RunAsync` (and its error-returning sibling `b.RunErrAsync`).

`RunAsync` runs your script inside an async function, so you can `await` freely.  A script that is a single expression returns its value, just as it would with `b.Run`:

```go
// await an application API
b.RunAsync(`await app.load()`)

// the status of a request
status := b.RunAsync(`(await fetch("/api/entries/X", {method: "DELETE"})).status`)
```

Anything longer becomes the **body of the function**, and you `return` the value you care about:

```go

// fetch from the network and decode the response
users := b.RunAsync(`
	const response = await fetch("/api/users")
	return await response.json()
`)
```

Everything you've learned about `b.Run` applies: you can decode the result into a typed pointer...

```go
var users []User
b.RunAsync(`return await app.load()`, &users)
```

...and a non-promise value works just fine too (`b.RunAsync("1 + 2")` returns `3`).

A script that uses `return` anywhere runs as the function body.  Any other script is tried as a single expression first; if it doesn't parse as one (it has statements or `const`), nothing has run yet, and Biloba runs it as the function body.  So an expression that only uses `return` inside a callback (`items.map(x => { return x.id })`) is a function body too, and resolves to `undefined` - drop the braces (`items.map(x => x.id)`) to get its value.  A function body that doesn't `return` resolves to `undefined`.  If a single expression's value can't be sent back from the browser (a cyclic object, say), `RunAsync` returns `nil` as it would have for a function body; with a decode pointer it fails with Chrome's error.

`b.Run`, by contrast, only takes an expression: a top-level `return` in `b.Run` is a syntax error (`Illegal return statement`), because `b.Run` evaluates a bare expression.  When you hit that, reach for `b.RunAsync` (which wraps your script in a function body) rather than wrapping it in an IIFE yourself - Biloba's failure message points you here.

If the script throws, or the promise you `await` (or `return`) rejects, the spec fails (use `RunErrAsync` if you'd like to handle the error yourself):

```go
// fails the spec with the rejection's message
b.RunAsync(`return await Promise.reject(new Error("boom"))`)
```

One last thing before we leave the subject of running Javascript.  The Chrome DevTools basically run these JavaScript snippets via `eval`.  There is one small gotcha.  The following:

```go
var result map[string]int
b.Run("{a:1, b:2}", &result)
```

will fail with a syntax error.  That's because `eval("{a:1, b:2}")` interprets the `{}` as a [block statement and not an object literal](https://github.com/chromedp/chromedp/issues/1275#issuecomment-1459079119).  You can work around this with:

```go
var result map[string]int
b.Run("({a:1, b:2})", &result)
```

### Init Scripts

`b.AddInitScript` installs JavaScript that runs at the start of every document the tab loads from then on, before the page's own scripts and in each of its frames.  Use it to seed globals or install shims the page reads while it boots:

```go
b.AddInitScript(`window.__featureFlags = {newCheckout: true}`)
b.Navigate("/checkout")
```

It does not run in the document that is already loaded, so call it before `b.Navigate`.  The script stays installed across navigations until the spec ends, when a `DeferCleanup` removes it.

### Console Messages and Page Errors

Biloba streams the page's console output to the `GinkgoWriter` as it happens.  It also records it: `b.AllConsoleMessages()` returns every console message the tab has logged since the last `Prepare()`, oldest first.  Each `ConsoleMessage` has a `Type` (`"log"`, `"info"`, `"warning"`, `"error"`, `"debug"`, ...), a `Text` that joins the call's arguments with spaces, a `Timestamp`, and a `Stack`.

The list also holds the messages Chrome adds to the console itself, the ones DevTools shows next to the page's own: a resource that failed to load, an intervention, a performance violation, a deprecation warning.  These have a `Source` naming where they came from (`"network"`, `"intervention"`, `"violation"`, `"deprecation"`, ...) and a `Type` that is their level; the page's own console calls have an empty `Source`.  Chrome's messages are recorded on the tab rather than on a frame handle.  Its warnings and errors stream to the `GinkgoWriter` the way `console.warn` and `console.error` do, prefixed with their source (`[network] Failed to load resource: the server responded with a status of 404 (Not Found) (http://localhost:8080/missing.json)`), but they are not replayed at the top of the failure block.  Its lower-level messages are only recorded.

`b.AllPageErrors()` returns the uncaught exceptions and unhandled promise rejections the tab has seen since the last `Prepare()`.  Each `PageError` has a `Message` that reads the way DevTools prints it (`"Uncaught TypeError: x is not a function"`, `"Uncaught (in promise) Error: boom"`), the `URL`, `Line`, and `Column` it was thrown from, a `Stack`, and a `Timestamp`.  Page errors stream to the `GinkgoWriter` in red, like `console.error`, and when a spec fails they are replayed with the [console errors](#outline) at the top of the failure block.  The `Line` and `Column` fields, here and in each `StackFrame`, are zero-based, as Chrome reports them.  The locations Biloba prints (`app.js:12:5`, in the streamed output, stack traces, and the failure replay) are one-based, as your editor and DevTools show them.

Both are snapshots: they don't poll and take none of the poll-config knobs.  To wait for something to be logged, poll the snapshot:

```go
Eventually(b.AllPageErrors).Should(BeEmpty())
Eventually(b.AllConsoleMessages).Should(ContainElement(HaveField("Text", "ready")))
```

Biloba keeps the most recent 1000 of each.  Both start empty for each spec: what the previous spec's page logs, throws, or requests while `Prepare()` navigates it away (a fetch it had in flight failing with `Failed to fetch`, say) is dropped, not printed, recorded, or replayed.  A [frame handle](#working-with-cross-origin-iframes) records only its own document's messages and errors, from the moment it is found; the tab records its frames' as well.

Together with the request outcomes [recorded for each request](#observing-requests), these make it easy to build an error report after loading a page:

```go
b.Navigate("/dashboard")
Eventually("#loaded").Should(b.Exist())

report := []string{}
for _, pageError := range b.AllPageErrors() {
	report = append(report, "page error: "+pageError.Message)
}
for _, req := range b.AllRequests() {
	if req.Failure != "" {
		report = append(report, fmt.Sprintf("failed request: %s (%s)", req.URL, req.Failure))
	} else if req.Status >= 400 {
		report = append(report, fmt.Sprintf("HTTP %d: %s", req.Status, req.URL))
	}
}
for _, message := range b.AllConsoleMessages() {
	// Chrome's own "Failed to load resource" messages repeat the request outcomes above
	if message.Source == "" && (message.Type == "error" || message.Type == "warning") {
		report = append(report, message.Type+": "+message.Text)
	}
}
```

## Stubbing and Observing the Network

Real browser tests usually talk to a backend.  This is a good thing as you _really_ want rich and expressive tests that are running against the _actual_ backend.  Such an approach _can_ lead to slow (every spec waits on real network round-trips) and flaky (the backend has to be up, seeded, and deterministic) tests if you aren't disciplined.  In general you should lean into discipline and stick with a real backend; investing effort to make it more performant and stable.

If all else fails, or if setting up an edge condition is too tricky from the outside-in, Biloba lets you **stub** responses, **observe** the requests a tab makes, and **wait for the network to settle** - so your specs can be fast, deterministic, and hermetic.

### Stubbing requests

`b.StubRequest` intercepts requests whose URL matches and fulfills them with a canned response instead of letting them hit the network:

```go
b.StubRequest(ContainSubstring("/api/users"), biloba.StubResponse{
	Body:    `[{"name": "Jane"}, {"name": "Bob"}]`,
	Headers: map[string]string{"Content-Type": "application/json"},
})
b.Navigate("/app")
Eventually(".user").Should(b.HaveCount(2))
```

The first argument is a URL matcher: a string (exact match) or any Gomega matcher (`ContainSubstring`, `HaveSuffix`, `MatchRegexp`, …).  The `StubResponse` lets you set the `Status` (defaults to `200`), the `Body`, and any `Headers`.

Requests that don't match any stub are passed through to the real network, so you can stub just the endpoint you care about and let everything else load normally:

```go
// only the users API is faked; the page's HTML, JS, and other XHRs load for real
b.StubRequest(ContainSubstring("/api/users"), biloba.StubResponse{Status: 500})
```

A few things to keep in mind:

- **Stubs are per-tab and reset by `Prepare()`.**  Each spec starts with no stubs.
- **Registering the first stub turns on request interception for that tab.**  Under the hood Biloba pauses and resumes *every* request the tab makes so it can decide whether to fulfill or pass each one through.  That has a small per-request cost, so interception is only enabled once you register a stub (and is torn down at the next `Prepare()`).
- **Turning interception on also disables the browser cache** (and `Prepare()` turns it back on).  This is not an optimization knob - it's a correctness requirement.  A response served out of Chrome's cache never traverses the network stack, so it raises no interception event at all: the request would still show up in `HaveMadeRequest` while silently skipping every stub/abort/modify handler.  Concretely, a second fetch of a `Cache-Control: max-age=3600` resource would hand your `ModifyResponse` transform a **stale cached body** while the origin server was never contacted.  Interception has to mean interception, so Biloba trades the cache away for as long as it's on (and it disables the cache *before* enabling interception, so there's no window where the two disagree).
- **Stubbed requests are still observed.**  `HaveMadeRequest` and `AllRequests` (below) see stubbed requests just like real ones.

`StubRequest` returns a `*biloba.RequestStub`.  You can ignore it - every example in these docs does - or keep it and assert that the stub actually fired:

```go
stub := b.StubRequest(ContainSubstring("/api/users"), biloba.StubResponse{Body: `[]`})
b.Click("#refresh")
Eventually(stub.Count).Should(Equal(1))
```

That line earns its keep because the alternative failure is silent: a typo'd URL matches nothing, the request sails through to the real network, and the spec passes for the wrong reason.  `Count` is a snapshot (it takes no poll knobs) but it's safe to poll.  It's also a fact about *that handler*, not about the URL - handlers are first-match-wins, so a stub shadowed by an earlier registration stays at `0`.

`StubRequest` is one of a family of network handlers.  All of them are registered the same way - on a tab, scoped to it, cleared by `Prepare()` - and consulted in **registration order, first-match-wins**.  A request that matches no handler passes through to the real network.  Each of them hands back a handle with a `Count()` of its own, and it means the same thing everywhere: how many dispatches *that* handler claimed.  The rest of the family is below.

### Aborting requests

`b.AbortRequest` fails any request whose URL matches, simulating a network failure: the page's `fetch`/XHR rejects exactly as it would if the request couldn't be made.  Use it to exercise your app's error paths:

```go
b.AbortRequest(ContainSubstring("/api/users"))
b.Click("#load-users")
Eventually("#error").Should(b.HaveText("Couldn't reach the server"))
```

The `url` argument is a string (exact match) or any Gomega matcher.  Like all the network handlers, aborts are per-tab and reset by `Prepare()`.  `AbortRequest` returns a `*biloba.RequestAbort` whose `Count()` reports how many requests it aborted - `Eventually(abort.Count).Should(Equal(1))`, for [the same reason](#stubbing-requests) it's worth asserting on a stub's.

### Modifying requests (continue with overrides)

`b.ModifyRequest` lets the request reach the real network but rewrites parts of it on the way out.  It returns a chainable builder; only the overrides you set are applied:

```go
b.ModifyRequest(ContainSubstring("/api/users")).
	WithURL("/api/v2/users").          // rewrite the destination (not observable by the page)
	WithMethod("POST").                // override the HTTP method
	WithHeader("Authorization", tok).  // set a header (call repeatedly to add more)
	WithBody(`{"name":"Jane"}`)        // override the request body
```

Each `WithHeader` accumulates, so you can build up several headers.  Anything you don't set passes through unchanged.  The builder also carries a `Count()` - hold on to it and `Eventually(mod.Count).Should(Equal(1))` proves the modification actually ran, [as with a stub](#stubbing-requests).

A request you send elsewhere with `WithURL` still reaches [`ModifyResponse`](#modifying-responses) and `HoldResponse`: they match its response under the URL the page requested and under the URL it was sent to.

### Modifying responses

`b.ModifyResponse` intercepts the **real** response coming back and hands the page a modified version of it.  Use the chainable form to override pieces of the response:

```go
b.ModifyResponse(ContainSubstring("/api/users")).
	WithStatus(503).
	WithHeader("Content-Type", "text/plain").
	WithBody("service unavailable")
```

Or supply a transform with `Using` that receives the real response (status, headers, and body) and returns a replacement `StubResponse` - handy when you want to tweak the real payload rather than replace it wholesale:

```go
b.ModifyResponse(ContainSubstring("/api/users")).Using(func(r biloba.InterceptedResponse) biloba.StubResponse {
	// e.g. inject a field into the real JSON, or corrupt it to test a parse-error path
	return biloba.StubResponse{Status: r.Status, Headers: r.Headers, Body: strings.Replace(r.Body, `"active"`, `"disabled"`, 1)}
})
```

Response interception is a heavier mode than the request-stage handlers: the tab pauses each matching request twice (once on the way out, once when the response arrives) so Biloba can read the real body.  As with the others, it's per-tab, reset by `Prepare()`, and first-match-wins - and its builder carries the same `Count()`, which is the cheapest way to prove your transform ran at all ([as with a stub](#stubbing-requests)).

Chrome refuses to hand over a redirect's body, so a redirect never reaches `Using` or a static `WithStatus`/`WithHeader`/`WithBody` override - Biloba continues it unmodified, and the page follows it as if nothing were registered.  Any other read failure (a timeout, a lost reply, a body over the limit) fails the request instead, since the body may already be gone.  Either way `Count()` still counts the dispatch - the handler claimed the URL before Biloba tried to read the body - and the failure output names the handler and says what happened; see [Outline](#outline).

> **First-match-wins has a sharp edge inside an `Ordered` container.**  Handlers are consulted in registration order and the first one whose URL matches claims the request - later handlers for that same URL are never consulted.  `Prepare()` is what clears them, and in an `Ordered` container with `BeforeEach(..., OncePerOrdered)` **`Prepare()` does not run between the `It`s**.  So handlers *accumulate*: a handler registered by the first `It` is still registered when the second `It` runs, and an identical handler registered there is silently dead code.  No error, no warning - it simply never runs, and you're left staring at a spec that behaves as though your stub isn't there.
>
> Two fixes.  The better one is usually to **drive both orderings from a single `It`** - if two specs need to install competing handlers for the same URL, that's often a sign they're really one scenario, and it reads better as one spec.  Failing that, give the second spec **its own `b.NewTab()`**: the handler list is per-tab, so a fresh tab starts empty.
>
> Biloba now names this for you: when a handler never fires *and* an earlier handler claimed its URL, the failure output reports both registration sites.  That catches the dead-handler case.

> **A shadowed handler can also fail by looking like success.**  A *stateless* shadowed handler does nothing, so the spec that registered it usually fails somewhere obvious.  A **stateful** one can be half-firing - still doing its job for the earlier spec's state while doing nothing for yours - and that looks like everything working.
>
> The usual shape is a hand-rolled first-only gate:
>
> ```go
> var intercepted int32
> b.ModifyResponse(ContainSubstring("/home")).Using(func(r biloba.InterceptedResponse) biloba.StubResponse {
> 	if atomic.AddInt32(&intercepted, 1) == 1 { <-release }   // holds only the FIRST match
> 	return biloba.StubResponse{Status: r.Status, Body: r.Body, Headers: r.Headers}
> })
> ```
>
> Its counter already reached `1` in the earlier `It`.  So in the later `It` the leftover handler still *claims* the response - and passes it straight through, unheld.  The page behaves normally: nothing hangs, nothing 500s, no request goes missing.  The only thing that stays at zero is the *later* spec's own counter.  From the app's side a shadowed hold and a working hold look the same, which is why this one survives review.
>
> The dead-handler report above doesn't catch it - the handler *did* fire, just for someone else.  What catches it is asserting that your gate engaged: `Eventually(hold.Count).Should(Equal(1))`.  Always count the interceptions you expect - and prefer [`b.HoldResponse`](#holding-a-response-hostage) over hand-rolling the gate, since it carries that counter for you.

### Holding a response hostage

`b.HoldResponse(url)` intercepts the real response to a matching request and **holds it in flight** until you let it go.  While it's held the browser has genuinely not received the response - so you can drive the app into the racy window in between, deterministically.

```go
hold := b.HoldResponse(ContainSubstring("/api/users"))
b.Click("#refresh")     // kicks off the fetch
hold.Await()            // block until the response is actually being held
b.Click("#rename")      // drive the app into the racy window
hold.Release()          // now let the stale response land
Eventually(".user").Should(b.HaveInnerText("Jane"))
```

This is **the** tool for testing optimistic-UI reconciliation, which is the dominant flake class in any app with a server: a response arrives while the user has already moved on, and the app has to decide whether to apply it or drop it on the floor.  Forcing the arrival order is the only honest way to test that decision.  At a 1% natural rate, "I ran it 30 times and it was green" proves essentially nothing - you need to *make* the race happen, every time.

**Know the default, it shapes the rest of the spec: a hold freezes *every* matching response, not just the first.**  Register a hold on `/api/save` and the second save's response is frozen too, sitting behind the first.  A bare `Release()` frees all of them at once and *stops holding* - it's terminal.  That's right for the common case (one request, one response, one race), but the two more interesting orderings need a knob.

The API:

| | |
|---|---|
| `b.HoldResponse(url)` | register the hold; `url` is a string (exact match) or a Gomega matcher.  Returns a `*ResponseHold`. |
| `.Limit(n)` | hold at most `n` matching responses **at a time**.  While `n` are held, further matches pass straight through untouched (they still count).  Releasing one re-opens capacity.  Set it when you build the hold: the limit is consulted as each response *arrives*, so lowering it later never releases responses already held, and raising it never retroactively holds one that already flew past. |
| `hold.Await()` | block until a matching response is being **held**, and return it (an `InterceptedResponse` with `Status`, `Headers`, `Body`).  Returns immediately if one is already held; returns the *oldest* one still held. |
| `hold.Release()` | terminal: release everything currently held **and** stop holding future matches.  Idempotent. |
| `hold.Release(r)` | release just that response - the one `Await()` handed you - and stay **armed** for future matches. |
| `hold.ReleaseNext()` | release the oldest response still held, and stay **armed**.  Fails the spec if nothing is currently held (`Await()` first). |
| `hold.Count()` | how many matching responses have been intercepted so far - held *or* passed through under a `Limit`.  A snapshot, but safe to poll: `Eventually(hold.Count).Should(Equal(1))`. |
| `hold.Held()` | how many of those the hold actually froze - cumulative, including ones it has since released. |
| `hold.PassedThrough()` | how many reached the hold and were never frozen: they arrived while it was at its `Limit`, or after a bare terminal `Release()`. |

`Held() + PassedThrough() == Count()`, always.  All three are snapshots and all three are safe to poll.

A response whose body Chrome refuses to hand over - a redirect's, most commonly - is never held: it is counted and passed straight through, exactly like one that arrived at the `Limit`, and `Await()` never sees it.  The failure output names the hold's registration site and the URL; see [Outline](#outline).

**`Limit(1)` is how you say "hold #1 while #2 lands."**  Two rapid saves where the *first* response must resolve *last* is an ordering a default hold can never produce, since it freezes the second response as well:

```go
hold := b.HoldResponse(ContainSubstring("/api/save")).Limit(1)

b.Click("#save")                                   // the first save's response is held
hold.Await()
b.Click("#save")                                   // the second save's response goes straight through
Eventually(hold.PassedThrough).Should(Equal(1))    // ...and the counter proves it did

hold.Release()                                     // now the FIRST response lands - last
Eventually("#status").Should(b.HaveInnerText("Saved"))
```

Assert on `PassedThrough` rather than `Count` here.  The fixture this spec is built on is that response #2 was *not* frozen, and `Count() == 2` can only say that by inference from the limit - so a regression that raises the limit to 2 leaves the spec green while destroying the ordering it was written to pin.  `PassedThrough` says it directly, and fails when the limit moves.

**`ReleaseNext()` is how you step responses through one at a time.**  Registering a *second* `HoldResponse` for the same URL to catch the next response does not work - handlers are [first-match-wins](#modifying-responses), so the second registration is dead code.  Re-arm the hold you already have instead:

```go
hold := b.HoldResponse(ContainSubstring("/home"))

b.Click("#reload")
hold.Await()          // the first GET /home is held
hold.ReleaseNext()    // let it land - the hold stays armed

b.Click("#reload")
hold.Await()          // blocks until the SECOND GET /home is held
```

`hold.Release(r)` does the same thing when you're holding several and want to pick one out by value: pass back a response `Await()` returned and only that one goes.  (Responses are matched by value, oldest first - two byte-identical held responses are genuinely indistinguishable.)

**`Release` and `Count` are facts about the *network*, not about the page.**  `Count` says the response reached this tab's interceptor; `Release` returns once the release has been signalled.  Neither says the renderer has done anything with it yet.  So when the assertion is really about what the app *did* with the response, pair them with an [app-state barrier](#the-app-state-barrier-codebgetjsvaluecode) - the DOM the response produces, or state the app exposes on `window` for you to poll with `b.GetJSValue` - rather than a sleep.

`Await` is a [waiting command](#interacting-with-elements): it keeps its own generous default deadline (~30s) and honors `WithTimeout`/`WithContext` - set them on the tab you build the hold from, `b.WithTimeout(5*time.Second).HoldResponse(url).Await()`.  `WithPolling` and `Immediate` are a hard error.  On timeout it fails the spec and tells you how many matching responses it *did* see.

A held response is a real Chrome pause, so Biloba **force-releases every hold at the end of the spec** (and again in `Prepare()`).  A failing spec - or a panicking one - can never wedge the tab for the specs that follow.

Before this existed, this shape had to be hand-rolled, roughly like so:

```go
/* === the old way - you don't need this anymore === */
release := make(chan struct{})
var intercepted int32
b.ModifyResponse(ContainSubstring("/home")).Using(func(r biloba.InterceptedResponse) biloba.StubResponse {
	if atomic.AddInt32(&intercepted, 1) == 1 { <-release }
	return biloba.StubResponse{Status: r.Status, Body: r.Body, Headers: r.Headers}
})
```

...plus a separate gate to prove the request was actually intercepted before you proceeded.  A channel, an atomic first-only counter, a pass-through echo, and a gate - four moving parts, each easy to get subtly wrong.  `HoldResponse` is that, correct, in one line.

**One sharp edge worth knowing.**  Matching is **tab-wide and URL-based**, and a URL substring does not identify a page *generation*.  If the tab loaded `/home` earlier in the spec, a hold registered on `ContainSubstring("/home")` can catch a response belonging to that earlier load rather than the one you're driving.  Two ways to keep it honest: assert `hold.Count()` so a surprise extra match can't hide, or drive the flow in a dedicated `b.NewTab()` whose network history is its own.

`HoldResponse` builds on `ModifyResponse`, so all the same rules apply: it's per-tab, cleared by `Prepare()`, it enables response-stage interception, and it participates in the same first-match-wins handler list (including the `Ordered`-container trap above).

### Observing requests

Biloba records every request each tab makes.  Use `b.HaveMadeRequest(url)` to assert (and poll for) a request - `url` is a string (exact match) or a Gomega matcher:

```go
b.Navigate("/app")
b.Click("#load-users")
Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/users")))
```

`HaveMadeRequest` returns a chainable query.  Refine it to a more specific request by chaining `WithMethod` (every refinement applies to the same request):

```go
Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/users")).WithMethod("POST"))
```

The same query plays double duty.  As an assertion you hand it to `Should`/`Eventually` (above) and spell it `HaveMadeRequest`, which reads as a claim about the tab.  As a **predicate** you hand it to the `Find`/`Filter` helpers on the `Requests` slice returned by `b.AllRequests()` (each `*Request` has `URL`, `Method`, `Headers`, and `ResourceType`) and spell it `RequestMatching`, which reads as a description of one request.  The two spellings are interchangeable - they build the same query:

```go
req := b.AllRequests().Find(b.RequestMatching(ContainSubstring("/api/users")).WithMethod("GET"))
Expect(req.Method).To(Equal("GET"))

apiCalls := b.AllRequests().Filter(b.RequestMatching(ContainSubstring("/api/")))
```

The recorded requests are scoped to a single tab and are reset by `Prepare()`, so each spec starts with a clean slate.

Each request also records its outcome.  `Status` is the HTTP status of the response: it is `0` until the response headers arrive, and stays `0` for a request that failed before it got a response.  `Failure` is empty unless the request failed, in which case it holds Chrome's error text - `net::ERR_CONNECTION_REFUSED`, `net::ERR_BLOCKED_BY_CLIENT` for a request `AbortRequest` failed, and so on.  A redirect is recorded as one request per hop, and the hop that was redirected has the redirect's status (a `302`, say).  Refine a query on the outcome with `WithStatus` (an `int` or a Gomega matcher) and `Failed`:

```go
Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/users")).WithStatus(200))
Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/flaky")).Failed())

serverErrors := b.AllRequests().Filter(b.RequestMatching(ContainSubstring("/api/")).WithStatus(BeNumerically(">=", 500)))
```

An HTTP error status is not a failure - the request got a response - so a `404` has `Status: 404` and an empty `Failure`.  One wrinkle: Chrome reports `net::ERR_ABORTED` for a request whose body the page abandons, so a `fetch` whose response body is never read (or a download cut short by a navigation) can have both a `Status` and a `Failure`.

`AllRequests` is a snapshot: each `*Request` it returns is a copy, and its `Status` and `Failure` are what Biloba knew when you called it.  To wait for an outcome, poll `HaveMadeRequest` with `WithStatus` or `Failed`.

### Waiting for the network to settle

`BeNetworkIdle` passes when a tab has no in-flight requests.  Pair it with `Eventually` to wait for a burst of activity to finish:

```go
b.Click("#refresh")
Eventually(b).Should(b.BeNetworkIdle())
```

In keeping with Biloba's pragmatism, "idle" means the in-flight count has reached zero - Biloba does not wait for a quiet period (à la `networkidle0`).  If you need to wait for one specific request to complete, assert on its effect directly instead.

> **That example has a hole in it, on the *leading* edge.**  `Eventually` evaluates its matcher immediately, at `t=0` - before Chrome's `requestWillBeSent` for the click's fetch has reached Biloba.  The in-flight count is still zero, so `BeNetworkIdle` passes on its first evaluation, having observed no network activity at all.  On a fast machine it's green every time, and it waited for nothing.
>
> Anchor on the request you're actually waiting for, *then* wait for quiet:
>
> ```go
> b.Click("#refresh")
> Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/users")))   // it started
> Eventually(b).Should(b.BeNetworkIdle())                                   // ...and it finished
> ```
>
> This is a different hazard from the no-quiet-period caveat above, which is about the *trailing* edge: a later request that hasn't started yet can still slip in after idle.  Both come down to the same thing - "idle" only means something relative to activity you've independently pinned down - and both are why an effect-based assertion (`Eventually(".user").Should(b.HaveCount(2))`) beats a network-shaped one whenever you can write one.

`BeNetworkIdle` tracks **HTTP** requests only - its in-flight count is keyed on the `Network.requestWillBeSent`/`Network.loadingFinished` request IDs Chrome reports.  A long-lived **WebSocket** does not register as an in-flight request, so it will not keep `BeNetworkIdle` perpetually busy (nor will `BeNetworkIdle` wait for a particular WS frame to arrive - wait on that frame's observable effect instead).

A request also stops counting when the page that made it is navigated away.  Chrome cancels that page's pending requests, and those of the iframes inside it, but reports neither a finish nor a failure for them, so Biloba drops them when the new page commits.  Navigating away from a page with a fetch in flight leaves the tab idle once the new page's own requests settle.  A `keepalive` fetch or `sendBeacon`, which can outlive its page, also stops counting at that point.

Chrome reports a request only once the JavaScript task that made it has finished.  A fetch started in the middle of a long synchronous task reaches the server right away, but Chrome doesn't tell Biloba about it until the task returns.  Until then `HaveMadeRequest` doesn't see it and `BeNetworkIdle` passes.  The same holds for a frame handle.

## Window Size, Screenshots, Configuration, and Debugging

There are a few other odds and ends to cover, let's dive in

### Window Size

Biloba's default window size is `1024x768`.  You can change this for an entire suite by passing in the `StartingWindowSize(width, height)` configuration to `SpinUpChrome`:

```go
var _ = SynchronizedBeforeSuite(func() {
	biloba.SpinUpChrome(GinkgoT(), biloba.StartingWindowSize(640, 480))
}, func() {
	b = biloba.ConnectToChrome(GinkgoT())
})
```

Now every tab that is opened will default to `640x480`.  Note that this is a global property of the Chrome _process_.

Once you have a tab, you can resize it using:

```go
b.SetWindowSize(width, height)
```

this also accepts device options after `height` - see [Emulating Media and Devices](#emulating-media-and-devices).  `b.SetWindowSize` automatically sets up a Ginkgo `DeferCleanup` to reset the window size when the spec ends.  You can query the window size of a tab at any time using `b.WindowSize()`.

One quick hack to speed up a test suite is to use the _smallest_ viable window size to run the tests.  You can then pass `BilobaConfigFailureScreenshotsSize(width, height)` to `ConnectToChrome(...)` to configure the size of Biloba's automatically generated screenshots.  Biloba will scale the window up on failure, take a screenshot, then scale it back down to proceed with other tests.  As an anecdotal data-point a 30% speed-up was observed for a Biloba test suite against a complex web-app running in parallel when the screen-size was minimized in this way.

### Emulating Media and Devices

`b.SetWindowSize` takes options that turn the tab into an emulated device:

```go
b.SetWindowSize(1194, 834, b.DeviceScaleFactor(2), b.Mobile(), b.TouchScreen(), b.Landscape())
```

- `b.DeviceScaleFactor(f)` sets `window.devicePixelRatio`, and screenshots come back at `f` times their CSS size.
- `b.Mobile()` emulates a mobile browser: the page's `<meta name="viewport">` is honoured, and a page without one lays out 980 CSS pixels wide, as on a phone.
- `b.TouchScreen()` makes `navigator.maxTouchPoints` positive and the `(pointer: coarse)` and `(hover: none)` media queries match.
- `b.Landscape()` reports a landscape `screen.orientation`.

These are chromedp's `EmulateViewportOption`s, so chromedp's own options work here too.  When the spec ends the window size and every option are reset together.

`b.SetUserAgent` overrides the user agent a tab reports, both `navigator.userAgent` and the `User-Agent` request header.  A document reads its user agent when it loads, so call it before `b.Navigate`:

```go
b.SetUserAgent("Mozilla/5.0 (iPad; CPU OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1")
b.Navigate("/draw")
```

It is restored when the spec ends.

`b.SetMedia` emulates CSS media for a tab - `prefers-color-scheme`, `prefers-reduced-motion`, and the media type:

```go
b.SetMedia(biloba.Media{ColorScheme: "dark", ReducedMotion: "reduce"})
b.SetMedia(biloba.Media{Type: "print"})
```

Each call replaces the tab's previous media (an empty field leaves that aspect to the browser), and the media holds across navigations.  Like `b.SetWindowSize` and `b.SetUserAgent`, `b.SetMedia` registers a `DeferCleanup` that undoes it when the spec ends.  All three apply to a tab and every frame in it; calling them on a frame handle fails the spec.

[Visual assertions](#visual-assertions) render in the tab's media.  `b.InColorSchemes(...)` overrides only the colour scheme for its own captures and then restores the tab's media, so a spec running in dark mode with reduced motion stays that way after it.

The rest of this section covers the tab's environment: where it is, what it is allowed to do, what language and time zone it runs in, and what network it is on.  Every one of these methods works the same way as `b.SetMedia`: it applies to the tab and every frame in it, holds across navigations, and registers a `DeferCleanup` that restores the previous value when the spec ends.  Calling one on a frame handle fails the spec.  If a cleanup doesn't land (say a cancelled context), the next `Prepare()` clears the override, and a spec that never touches these pays nothing for that.

#### Location and permissions

`b.SetGeolocation` sets the position `navigator.geolocation` reports.  The page also needs the geolocation permission to read it, which `b.SetPermissions` grants without a prompt:

```go
b.SetPermissions(appURL, map[biloba.Permission]biloba.PermissionState{
	biloba.PermissionGeolocation: biloba.PermissionGranted,
})
b.SetGeolocation(biloba.Geolocation{Latitude: 48.8584, Longitude: 2.2945, Accuracy: 10})
```

A latitude outside [-90, 90], a longitude outside [-180, 180], or a negative accuracy fails the spec.  `b.ClearGeolocation()` removes the emulated position.

`b.SetPermissions(origin, permissions)` sets each permission to `PermissionGranted`, `PermissionDenied`, or `PermissionPrompt` for one origin (`"http://localhost:8080"`), or for every origin when you pass `""`.  Calls add up, and `b.ResetPermissions()` removes them all.  Biloba provides constants for geolocation, notifications, camera, microphone, and the clipboard; any name `navigator.permissions.query` accepts works.  Permissions belong to the tab's browser context, so a tab the page opens shares them, while a tab from `b.NewTab()` has its own.

#### Locale and time zone

```go
b.SetLocale("fr-FR")
b.SetTimezone("Europe/Paris")
```

`b.SetLocale` sets the default locale of the page's `Intl` APIs and `toLocaleString()`, so dates, numbers, and sorting come out in French.  It does not change `navigator.language` or the `Accept-Language` header.  `b.SetTimezone` takes an IANA time zone name and changes what `Date` and `Intl.DateTimeFormat` report.  Both fail the spec on a name Chrome doesn't recognize, and `""` removes the override.  To set the time itself, see [Controlling Time](#controlling-time).

#### Network conditions and the HTTP cache

`b.SetNetworkState` emulates a network condition:

```go
b.SetNetworkState(biloba.NetworkState{Latency: 400 * time.Millisecond, DownloadThroughput: 50_000})
b.SetOffline(true)
```

`Offline` sets `navigator.onLine` to false and makes the tab's requests fail.  `Latency` delays every request, `DownloadThroughput` and `UploadThroughput` cap throughput in bytes per second (0 leaves it alone), and `ConnectionType` is what the page sees in `navigator.connection`.  Each call replaces the previous state.  `b.SetOffline(true)` takes the tab offline and keeps the rest of its state, and `b.SetOffline(false)` brings it back.  `b.NetworkState()` returns the state the tab is emulating.

`b.SetCacheEnabled(false)` turns off the tab's HTTP cache, so every request goes to the network.  [Network interception](#stubbing-and-observing-the-network) turns the cache off too, because a response served from the cache would skip the stubs: once a spec registers a stub, abort, modification, or hold, the cache stays off until the spec ends, whatever `b.SetCacheEnabled` says.

### Controlling Time

Time-dependent UI is slow and flaky to test on real time: a countdown, a "5 minutes ago" label, a debounced save, a session that expires after half an hour.  `b.InstallClock` gives the tab a page clock - fake timers for the page's own code - so a spec can move time forward instead of waiting for it:

```go
It("expires the session after 30 minutes", func() {
	clock := b.InstallClock(time.Date(2024, 2, 2, 8, 0, 0, 0, time.UTC))
	clock.PauseAt(time.Date(2024, 2, 2, 8, 0, 0, 0, time.UTC))
	b.Navigate(fixtureServer + "/dashboard")
	Eventually("#welcome").Should(b.Exist())

	clock.RunFor(29 * time.Minute)
	Ω("#session-warning").ShouldNot(b.Exist())
	clock.RunFor(time.Minute)
	Eventually("#session-expired").Should(b.BeVisible())
})
```

The page clock replaces the page's `Date` (every constructor form, and `Date.now`; `Date.parse` and `Date.UTC` behave as usual), `performance.now`, `setTimeout`/`clearTimeout`, `setInterval`/`clearInterval`, `requestAnimationFrame`/`cancelAnimationFrame`, and `requestIdleCallback`/`cancelIdleCallback`.  It does not touch CSS animations and transitions or the Web Animations API (`element.animate`), which run on the compositor's timeline - the [screenshot freeze](#freezing-animations-for-a-capture) is the tool for those.  Nothing changes until a spec installs the clock, and it is removed when the spec ends.

Once installed, time flows from the start time at the real rate.  The clock's methods move it:

- `clock.PauseAt(t)` stops time at `t`: no timer or animation frame runs until you call `RunFor`, `FastForward`, or `Resume`.  When `t` is ahead of the clock it gets there the way `FastForward` does.  When `t` is behind it - time flows after `InstallClock`, so pausing at the start time usually goes back a few milliseconds - the clock moves back without firing anything.
- `clock.RunFor(d)` advances the clock by `d` and runs every timer and animation frame that falls due, in order.  Each runs in its own task, so the page's promise callbacks run in between, as they would on real time.  `RunFor` returns once they have all run.
- `clock.FastForward(d)` jumps ahead by `d` and fires each timer that fell due along the way once, at the new time - the way a laptop's timers catch up when it wakes from sleep.  An interval that should have fired ten times fires once.
- `clock.Resume()` lets time flow again at the real rate.
- `clock.SetFixedTime(t)` pins what `Date` reports to `t`, while timers and animation frames keep running on the clock's own time.
- `clock.SetSystemTime(t)` moves the clock's time to `t`, forwards or backwards, without firing anything: a pending timer keeps the delay it had left.  It also unpins `SetFixedTime`.

Times have millisecond resolution.  `RunFor`, `FastForward`, and `PauseAt` work the same whether time is flowing or paused, and leave it the way it was (except `PauseAt`, which pauses).

`b.Clock()` returns the installed clock, so a helper doesn't have to be handed it.  It acts through the view it is called on, which is how you give `RunFor` more time: it is a [waiting command](#which-methods-honor-which-knobs) that gives up after 10 seconds of real time by default, and fails with how far it got.  A page that keeps scheduling work (a 1ms interval, a busy animation loop) makes a long `RunFor` slow; `b.WithTimeout(time.Minute).Clock().RunFor(time.Hour)` allows it longer, and `FastForward` skips ahead without running every callback.  `WithContext` aborts it.  `InstallClock` and the other clock methods are one-shot mutations that take no knobs.

#### Installing before or after Navigate

Install the clock before `Navigate` to cover everything the page does.  It also works on a page that has already loaded: the clock replaces the timers in the current document, and `performance.now` carries on from where it was rather than starting again at zero.  But timers the page scheduled before `InstallClock` keep running on real time, and code that kept a reference to the real `Date` or `setTimeout` keeps using it.

Every document the tab loads after `InstallClock` - a navigation, a reload, an iframe - gets the clock in the state it is in, so a page that loads while the clock is paused at noon starts paused at noon.

#### Frames and tabs

The clock covers the tab and its frames: each document has its own fake timers, and every clock method advances all of them, the tab's own document first and then its frames.  Frames in another process - in full Chrome, a cross-site iframe runs in its own process (see [Frames in Another Process](#frames-in-another-process)) - are not covered and keep running on real time.  `InstallClock` applies to a tab, so calling it (or `b.Clock()`) on a frame handle fails the spec.  A tab the page opens (a spawned tab) and a tab from `b.NewTab()` don't share the clock; install one on that tab if it needs it.  A second `InstallClock` on the same tab fails.

#### Biloba keeps running on real time

The clock controls the page's code, not Biloba's.  Biloba's polling, realistic interactions, and screenshot captures run on real time whether the clock is flowing or paused.  That means polling does not move a paused clock: `Eventually("#countdown").Should(b.HaveInnerText("9"))` against a page whose clock is paused will time out, because the page's interval never runs.  Call `RunFor` (or `FastForward`, or `Resume`) first.  When a poll times out while the tab's clock is paused, Biloba adds a line to the failure:

```
This tab's page clock is paused at 2024-02-02T08:00:00.000Z; timers and animation frames won't run until you call RunFor, FastForward, or Resume.
```

A `b.Get*` or action that times out carries it in its own failure message; when the timeout came from your own `Eventually`, it appears in the failure report as "Page clock paused".

While time flows, the page's clock advances in steps of up to a frame (about 16ms), so code that spins in a loop waiting for `Date.now()` to change does not see it change.  An exception thrown by a callback the clock runs is reported as an uncaught page error, as it would be on real time.

### Capturing Screenshots

As discussed above, Biloba automatically emits screenshots when a spec fails or a progress report is requested.  (It can also attach a text [DOM outline](#outline) on failure — off for an interactive human, on automatically under CI or an AI agent.  See [Failure artifacts](#failure-artifacts-humans-ci-and-agents) for how the defaults are resolved.)

You can also manually capture a screenshot of a tab:

```go
b.CaptureScreenshot()
```

returns a `[]byte` array (typically a `.png`) representation of the browser.  And

```go
b.CaptureImgcatScreenshot()
```

returns a `string` representation in [iTerm's ImgCat format](https://iterm2.com/documentation-images.html).  If you'd like to have your spec emit additional screenshots at specific points in time the recommended pattern is to use Ginkgo's `AddReportEntry` for example:

```go
AddReportEntry("some description", b.CaptureImgcatScreenshot())
```

You can use the `ReportEntryVisibilityFailureOrVerbose` decorator to only emit the screenshot if the spec fails:

```go
AddReportEntry("some description", b.CaptureImgcatScreenshot(), ReportEntryVisibilityFailureOrVerbose)
```

#### Capturing only what is on screen

`b.CaptureScreenshot()` captures the whole document.  When the document is taller or wider than the viewport, Chrome lays the page out again at the document's full size to do that, and a responsive page can notice: media queries flip, resize handlers run, and the capture may not look like what the user sees.  `b.Viewport()` captures exactly what is on screen and never resizes the viewport:

```go
b.CaptureScreenshotToFile("above-the-fold.png", b.Viewport())
```

`b.Clip(x, y, width, height)` captures one region of the viewport, measured in CSS pixels from its top-left corner.  It also never resizes the viewport, and a region that reaches outside it fails the spec:

```go
b.CaptureScreenshot(b.Clip(0, 0, 400, 300))
```

On a frame handle both are measured in the frame's viewport.  `b.Viewport()` also works on `b.CaptureScreenshotOf`, where it refuses an element that is not entirely in view instead of expanding the viewport to reach it.

#### Freezing animations for a capture

Every capture method takes `b.Frozen()`, which captures the page the way a [visual assertion](#visual-assertions) does: it waits for web fonts to load and, for the duration of the capture, turns off CSS animations and transitions and hides the text caret.

```go
b.CaptureScreenshotToFile("home.png", b.Frozen())
b.CaptureScreenshotOf("#hero", b.Frozen())
```

Animations on a scroll or view timeline (`animation-timeline: scroll()`) keep running, since they depend only on the scroll position.  Animations started from JavaScript (`element.animate`, `requestAnimationFrame` loops) are not touched; pausing the [page clock](#controlling-time) stops the `requestAnimationFrame` loops and timers.

To hide only the blinking text caret and leave animations running, pass `b.HideCaret()` instead.

#### Saving screenshots to files

If you want to save a screenshot to a file (for example, to open it in an image viewer or to share it), use:

```go
path := b.CaptureScreenshotToFile("/path/to/screenshot.png")
```

This writes the PNG to the given path (creating any missing parent directories), prints the absolute path to the test output, and returns the absolute path.  This is particularly useful in environments that can render image files directly — for example, [Claude Code](https://claude.ai/claude-code) will render PNG files it reads from disk.

#### Capturing a single element

The capture methods above shoot the whole tab.  To capture just the first element matching a [selector](#working-with-the-dom) — clipped to its bounding box — use the `...Of` variants:

```go
b.CaptureScreenshotOf("#chart")                       // []byte (PNG), clipped to the element
b.CaptureImgcatScreenshotOf("#chart")                 // string, iTerm imgcat format
path := b.CaptureScreenshotOfToFile("#chart", "/tmp/chart.png") // PNG file, returns the absolute path
```

These accept any Biloba selector (CSS, `XPath`, `Locator`, or a `>>>`-pierced shadow-DOM/iframe selector).  An element below the fold is captured without scrolling, and a same-origin `>>>`-pierced iframe element is translated into top-level page coordinates.  Each fails the spec if no element matches or the element has zero area.

#### Writing failure screenshots to a directory automatically

Pass `BilobaConfigScreenshotsToDir(dir)` to `ConnectToChrome` to have Biloba automatically write each tab's failure screenshot to a PNG file in the given directory:

```go
b = biloba.ConnectToChrome(GinkgoT(), biloba.BilobaConfigScreenshotsToDir("/tmp/screenshots"))
```

When a spec fails, Biloba writes `screenshot-<spec>-<tab>.png` to the configured directory and prints the absolute path alongside any inline imgcat output.  The directory is created if it does not already exist, and the files survive the spec (unlike Ginkgo's `TempDir()`) so they can be opened after the run.

#### Inline image gating

Biloba emits inline image escape sequences **only when the terminal supports them**.  It auto-detects the terminal and picks the best protocol it can: the [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/) where available (best quality; kitty, Ghostty), the [iTerm2 `OSC 1337` protocol](https://iterm2.com/documentation-images.html) (iTerm2, WezTerm, Konsole, …), or [Sixel](https://en.wikipedia.org/wiki/Sixel) (VS Code's integrated terminal, plus older terminals).

Detection uses environment variables that terminals set for themselves — `TERM_PROGRAM` (`iTerm.app`, `vscode`, `WezTerm`, `ghostty`, `rio`), `KITTY_WINDOW_ID`, `TERM=xterm-kitty`, `LC_TERMINAL=iTerm2`, and `KONSOLE_VERSION`.  Note that VS Code maps to Sixel — its integrated terminal renders Sixel but not the iTerm2 protocol.  When none of these match, inline images are off unless you opt into probing or force a protocol.

You can also control the behavior explicitly:

- `BILOBA_INLINE_SCREENSHOTS=iterm|kitty|sixel` — force a specific protocol regardless of the detected terminal.  `BILOBA_INLINE_SCREENSHOTS=none` disables inline images entirely (useful in CI or terminals such as Claude Code where the base64 blob is pure noise).
- `BILOBA_PROBE_TERMINAL=true` — when env-var detection finds nothing, actively query the terminal (Primary Device Attributes) for Sixel support.  This is opt-in because it briefly puts the controlling TTY into raw mode; it lets Sixel-capable terminals that don't advertise themselves via environment variables (xterm, foot, mlterm, …) light up.
- Pass `BilobaConfigInlineScreenshots(false)` to `ConnectToChrome` to disable inline images programmatically for a specific connection.

When inline images are disabled:

- The inline-image escape sequence is **never emitted**, eliminating ~70 KB of unreadable output per tab per failure.
- If `BilobaConfigScreenshotsToDir` is configured, the file path is still printed and included in the failure report so that tools that can render PNG files (e.g. Claude Code's `Read` tool) can show the screenshot.
- A failed [visual assertion](#visual-assertions) stops drawing its diff image, but still writes the `.actual.png` and `.diff.png` files and still prints its written diagnosis — what changed, where, and by how much.
- The DOM text outline (see [Outline](#outline)), if you've enabled it, is attached on failure regardless of this setting.

#### Failure artifacts: humans, CI, and agents

When a spec fails, the *kind* of artifact that's useful depends on who's looking.  A human at a terminal wants a screenshot rendered inline; a CI log or an AI agent wants text it can read and image *files* it can open — not a base64 blob smeared across the output.  So Biloba picks a sensible default based on where it's running, and lets you override any piece of it.

**Biloba detects the environment automatically.**  Out of the box, with no configuration:

| | Interactive (human) | Automation (CI or an AI agent) |
|---|---|---|
| Screenshot on failure | yes, inline | yes, written to a directory |
| DOM outline on failure | no | yes |
| Inline image blob | yes (if terminal supports) | no |

"Automation" is detected when `CI` is set, or when an AI coding agent is detected (Claude Code, Cursor, Gemini CLI, Codex, … via [agentdetection](https://github.com/jehiah/agentdetection), which reads signals like `CLAUDECODE` and `AI_AGENT`).  Under automation, screenshots are written to `./biloba-screenshots` by default; point that elsewhere with `BILOBA_SCREENSHOTS_DIR` (handy on CI, where you'd then upload that directory as a build artifact).

So a typical agent or CI run needs **zero configuration** — just run the suite, and failures come back as a DOM outline plus screenshot files on disk.

Riding along with these, and needing no configuration at all, is a set of **diagnostic annotations** Biloba emits only when a spec fails: replayed console errors, the [poll trajectory](#outline), the [detached-node signal](#outline), the [occluded-click diagnosis](#outline), the [shadowed-network-handler note](#outline), and the [`AllowMissing` enrichment](#outline).  They're covered in [Outline](#outline) below.

**Explicit configuration always wins, per knob.**  Anything you set in the suite overrides just that piece of the environment-derived default; everything you leave alone still follows it.  Each toggle takes an optional bool (no argument means `true`):

- `BilobaConfigFailureOutlines()` / `BilobaConfigFailureOutlines(false)` — force outlines on (e.g. for an interactive debugging run) or off (e.g. suppress them under CI).
- `BilobaConfigInlineScreenshots()` / `BilobaConfigInlineScreenshots(false)` — force the inline image blob on or off.
- `BilobaConfigScreenshotsToDir(dir)` — write screenshots to `dir` (this also makes inline and on-disk complementary).
- `BilobaConfigFailureScreenshots(false)` — turn failure screenshots off entirely.
- `BilobaConfigPollTrajectory(false)` — turn off the [poll-trajectory](#outline) artifact (it is on by default for everyone).

For example, a CI user who only wants screenshots in a specific folder sets `BilobaConfigScreenshotsToDir("./artifacts")` (or `BILOBA_SCREENSHOTS_DIR`) and *still* gets the automation default of outlines-on — they only overrode the directory.

### Recording a Screencast

`b.StartScreencast` records the frames Chrome draws for a tab until you stop it:

```go
rec := b.StartScreencast(biloba.ScreencastOptions{Format: "jpeg", Quality: 92})
// ... drive the page ...
frames := rec.Stop() // []biloba.ScreencastFrame
```

`ScreencastOptions` takes a `Format` (`"jpeg"`, the default, or `"png"`), a JPEG `Quality` from 0 to 100 (0 leaves it to Chrome), `MaxWidth` and `MaxHeight` to shrink the frames (Chrome keeps the aspect ratio and never enlarges them), and `EveryNthFrame` to keep only one frame in every n.

Each `ScreencastFrame` carries the encoded image in `Data` and a `Timestamp`: the moment Chrome expects to display that frame.  From Chrome 156 that is about one frame (16ms at 60 frames a second) after the page drew it, so the last frame's timestamp can be a little later than the moment `Stop` returns.  Earlier versions of Chrome stamp the frame when they send it instead.  The timestamp is wall-clock time on the machine running Chrome, so on the same machine you can line frames up against `time.Now()` readings you took while driving the page.  The frame also carries the metadata that maps the image onto the page: `DeviceWidth` and `DeviceHeight` (the viewport the image shows, in CSS pixels), `PageScaleFactor`, `ScrollOffsetX` and `ScrollOffsetY`, and `OffsetTop`.

`rec.Stop()` stops the screencast and waits for Chrome to confirm it, so no frame arrives after it returns.  It returns the frames in `Timestamp` order, and calling it again returns the same frames.  If the spec never calls `Stop`, a `DeferCleanup` stops the recording when the spec ends, and its frames stay available: calling `Stop` afterwards still returns them.  A tab records one screencast at a time - starting a second before stopping the first fails the spec - and, like the other tab-level methods, `StartScreencast` fails the spec when called on a frame handle.

Some things to know:

- **Chrome sends frames only when the page changes.**  You get the frame already on screen when the recording starts (so its timestamp can be a little earlier than your call to `StartScreencast`), and then one frame each time the page draws a new one, up to the display's 60 frames a second.  A page that isn't changing yields one frame and then nothing.  Chrome can send that same image again, though, when it redraws the page for reasons of its own: on Linux and Windows it redraws every page when a client disconnects from the browser, as other test processes sharing it do.  So compare the images rather than counting frames to tell whether the page changed.
- **Frames are the size of the window, in CSS pixels.**  An emulated device scale factor (`b.DeviceScaleFactor(2)`) changes how the page renders but does not enlarge the frames.  Use `b.CaptureScreenshot` for a full-resolution still.
- **Frames are held in memory** until `Stop` returns them.  At 1024x768 a JPEG frame is roughly 40-60KB, a PNG frame 500KB or more, so ten seconds of a busy page at 60 frames a second is tens of megabytes as JPEG.  Shrink the frames with `MaxWidth`/`MaxHeight`, or record fewer with `EveryNthFrame`, for long recordings.
- **The two Chrome builds behave differently.**  `chrome-headless-shell` (the default) delivers frames steadily, in order, each timestamped a consistent interval after being drawn (one frame from Chrome 156, a millisecond or two before that) - even while other parallel processes drive their own tabs.  Full Chrome (`HighFidelityHeadless`) encodes frames on several threads and slows down when other tabs in the same browser are busy: frames can arrive out of order (which is why `Stop` sorts them), a recording can go a few hundred milliseconds without a frame, a frame can be timestamped hundreds of milliseconds after it was drawn, the first frame can be at the window's real size (the viewport without the browser's toolbar) rather than the size you set, and with an emulated device scale factor the first frame or two can ignore `MaxWidth`/`MaxHeight`.  For frame timing you intend to rely on, record in `chrome-headless-shell`.

### Visual Assertions

Sometimes the thing you want to assert is "this still looks the way it looked."  `b.HaveScreenshot(name)` is a Gomega matcher that captures the subject and compares it, pixel by pixel, against a committed baseline image:

```go
Eventually(".librarian").Should(b.HaveScreenshot("librarian-rail"))  // just this element
Eventually(b).Should(b.HaveScreenshot("home-desktop"))               // the whole page
```

Apply it to a [selector](#working-with-the-dom) to compare a single element — clipped to its bounding box, exactly like [`b.CaptureScreenshotOf`](#capturing-screenshots) — or to the tab itself to compare the whole document.  An element's box is rounded outward to whole CSS pixels, so an element at a fractional position or size is captured with every pixel it touches.  It's an ordinary matcher, so it composes with the others:

```go
Eventually(".card").Should(SatisfyAll(b.BeInViewport(b.Fully()), b.HaveScreenshot("card")))
```

Baselines are read from `./biloba-baselines` as `<name>.png`.  The name may contain `/` — `b.HaveScreenshot("checkout/step-2")` looks for `biloba-baselines/checkout/step-2.png` — so a large suite can organize its baselines into folders.

**What this catches that nothing else does.**  Every other assertion in this document reads something the page reports about itself: text content, an attribute, a property, a bounding box.  A visual assertion reads what the page actually drew.  That difference only matters for one class of bug — the ones where everything you can query is correct and the rendering still isn't:

- **Text clipped by a box that was measured too early.**  A container sized to fit its label before the web font arrived keeps the fallback font's measurements.  The DOM holds the whole string, `innerText` returns the whole string, and the last few characters are cut off on screen.
- **Content that isn't in the DOM at all.**  A `<canvas>`, a WebGL scene, a chart library that rasterizes rather than emitting nodes.  There is nothing to select.
- **Colour and contrast.**  A cascade change that recolours text to within a shade of its background leaves every selector, class, and computed-style read you'd think to write looking healthy.
- **Layering.**  An element painted over another by a stacking-context change: both are present, both have real boxes, and one of them can't be read.

A suite made entirely of DOM assertions passes all of these, because none of them move a selector, a property, or a box.  That's the argument for spending a baseline on something — not "assert everything visually", but "assert visually the places where the pixels are the only place the bug can show up."  Everywhere else, the ordinary matchers are cheaper to write, cheaper to read, and fail with a better message.

#### The comparison is what polls

Note the `Eventually`.  `HaveScreenshot` returns a matcher you poll, and *every attempt captures the subject afresh and compares it again*.

That matters more here than anywhere else in Biloba.  A screenshot assertion is the most layout-sensitive thing in a suite: a web font finishes loading and every text run reflows, an image decodes and the column below it moves, a `ResizeObserver` re-applies and shifts a border by a pixel, an animation frame loop takes a few frames to settle.  A single capture-and-compare would land somewhere in the middle of all that, and it would be the flakiest assertion you own.

Because the comparison polls, the first attempt that matches is by construction the settled one.  You don't have to hand-roll a barrier for each of those reflows — the matcher waits out exactly the ones that would have moved your pixels.  Do give it a realistic deadline, though: Gomega's default `Eventually` timeout is one second, and a capture-and-compare is not free.

```go
Eventually(b).WithTimeout(10 * time.Second).Should(b.HaveScreenshot("home-desktop"))
```

Since you own the poll, configuring the matcher itself (`b.WithTimeout(d).HaveScreenshot(...)`) is a hard error — the same rule as every other [bare matcher](#which-methods-honor-which-knobs).  Configure the `Eventually`.

#### Baselines and artifacts: two directories, two lifecycles

Two kinds of PNG come out of this feature, and they want opposite things:

- **Baselines** are the reference images.  They are few, small, reviewed, and **checked into git**.  They live in `./biloba-baselines`.
- **Artifacts** are what a *failure* produces: `<name>.actual.png` (what Biloba just saw) and `<name>.diff.png` (that same image, washed out, with every differing pixel painted magenta).  They are throwaway and **gitignored**.  They ride along with the failure screenshots in `./biloba-screenshots`, or wherever `BilobaConfigScreenshotsToDir`/`BILOBA_SCREENSHOTS_DIR` points.  Unlike a failure screenshot — which an interactive human gets inline and never on disk — these always go to a file, so a failing comparison creates that directory whether or not you're running under automation.  The diff is *also* drawn inline for a human at a capable terminal; see [Reading the diagnosis](#reading-the-diagnosis).

Conflating the two is how a repository ends up with a history that is mostly rejected PNGs.  So ignore the artifacts directory:

```
# .gitignore
biloba-screenshots/
```

and commit `biloba-baselines/`.  Point the baselines somewhere else with `BilobaConfigScreenshotBaselinesDir(dir)` or `BILOBA_SCREENSHOT_BASELINES_DIR`.

Artifact filenames are flat, so a baseline name with a `/` in it collapses to a single file — a failing `checkout/step-2` writes `checkout_step-2.actual.png`, rather than growing a directory tree in a folder nobody committed.

#### The first run fails

A brand new assertion has no baseline yet, and Biloba will not write one and pass.  It fails, and says exactly what to do:

```
There is no screenshot baseline for home-desktop.

Expected to find one at:
  /Users/you/app/biloba-baselines/home-desktop.png

The screenshot Biloba just captured was written to:
  /Users/you/app/biloba-screenshots/home-desktop.actual.png

Review that image, then create the baseline by re-running with:
  BILOBA_UPDATE_SCREENSHOTS=1

Biloba will not create a missing baseline and pass: a spec that has never compared anything would read green in CI.
```

The reason is worth stating plainly.  If a missing baseline were written-and-passed, the first CI run of a new visual assertion would certify whatever the page happened to look like at that moment — including a broken page — and the spec would be green from birth, so nobody would ever go and look.  A loud failure the first time you run the spec is the only moment you are guaranteed to actually look at the image.

#### The baseline workflow

A baseline is a golden master: a human decided, once, that this is what the page should look like, and every later run is measured against that decision.  The workflow exists to make sure that decision actually gets made.

**Creating a baseline.**

1. Write the assertion and run the suite the normal way.  It fails with the no-baseline message above, and that message names the PNG Biloba just captured.
2. **Open that `.actual.png` and decide whether it is correct.**  This is the step that matters.  It is your sign-off on the golden master, and it is the only point in the life of this assertion where you are guaranteed to be looking at the image.  The failure exists to hand it to you.  Don't skip it — and if you are an agent working on someone's suite, don't skip it on their behalf either; look at the image and say what you saw.
3. Once you're satisfied, write the baseline by re-running with `BILOBA_UPDATE_SCREENSHOTS=1 ginkgo -r -p`.  Every visual assertion the run touches captures, waits for the page to settle (see below), writes its baseline, and passes.  A baseline that already exists is left alone when a capture matches it (see below).
4. `git add` the baselines directory and commit it.  A baseline that isn't committed is regenerated from the current build on every machine, which means it always matches and the assertion asserts nothing.

**Updating a baseline after an intentional change.**

1. The normal run fails with the [diagnosis](#reading-the-diagnosis).  Read it and confirm the change is the one you meant to make.  This is the same sign-off as step 2 above; the diagnosis and the `.diff.png` are what you're signing off on.
2. Re-run with `BILOBA_UPDATE_SCREENSHOTS=1`.
3. Biloba prints a one-line summary of what it changed.  Put that line in the pull request description — git renders a changed PNG as a binary blob, so the sentence is the only part of the change a reviewer can actually read.

```
Updated the screenshot baseline for home-desktop:
  /Users/you/app/biloba-baselines/home-desktop.png
screenshot "home-desktop" updated — 38,160 of 1,017,600 pixels changed (3.75%), one box at (0,14)-(1272,44)
```

**Update mode waits for the page to settle before it writes.**  Writing a baseline is not a single capture, and it is worth knowing why.  Everywhere else in this section the `Eventually` is what waits out a font swapping in or a `ResizeObserver` re-applying — the first attempt that matches the baseline is by construction a settled one.  Update mode has no `Eventually` behind it: it passes on the first attempt no matter what it saw.  A baseline written mid font-load would bake that transient frame in, and every later run would then poll for a rendering that never comes back.  The assertion would be waiting to settle onto something that was never settled.

So update mode captures repeatedly until **three captures in a row compare equal** (under whatever tolerance you configured), and writes that one.  Three rather than two: a page cycling through a handful of renderings shows any two captures the same often enough to fool a pair.  The pause before each capture grows, and every gap is a different length — 100ms, 140, 200, 280, 380, 500, 640 — because a *fixed* sampling period is the whole problem: sample a 160ms animation every 160ms and every pair matches, so the page looks settled while it plainly isn't.  Since the gaps grow by a different amount each time, no animation period can line up with a run of three.  The loop is bounded at eight captures.

Update mode runs the same attempts an assertion does, in the same order, and only settles a scheme those attempts keep failing on.  With [`b.InColorSchemes`](#light-and-dark-in-one-assertion), an assertion attempt captures the schemes in turn and stops at the first one that doesn't match, so it retries a failing light capture back to back and only captures dark right after a light that passed.  That order matters because what Chrome paints can depend on what it painted just before: an edge can rasterize a level or two differently right after a colour-scheme switch than after a capture in the same scheme.  Settling the schemes in any other order could write a rendering the assertion never sees.

**Update mode leaves a baseline alone when the assertion would accept it.**  If an attempt matches the existing baselines under the assertion's tolerance, the files are left as they are: the assertion would accept them, and rewriting would only churn them.  On an unchanged tree, an update run leaves `git status` clean.

**A settle can't see a change that hasn't started.**  The rule above defeats anything *periodic*, which is what it's for.  It is powerless against a one-shot change that hasn't begun: three captures agree because nothing has happened yet, the baseline is written, and the change lands afterwards.  Mid-load is caught; *pre*-load is not — and pre-load is the more common race, since a cold `display: swap` fetch hasn't even started when the first capture fires.  So Biloba awaits `document.fonts.ready` before every capture, on both paths, which removes the overwhelmingly common case.  Anything else that lands late and isn't a font — a lazy image decode, a late `ResizeObserver` — you still have to gate yourself before generating.  Worth holding onto as a general shape: **the poll protects the comparison, not the write.**

This is the same "consecutive equal reads" rule Biloba already uses to decide an element has stopped moving before a [realistic interaction](#realistic-interactions).  It costs about half a second for a page that settles at once, and around two seconds of waiting in the worst case.  That's a deliberate trade: update mode is a rare, explicit operation, and an untrustworthy baseline is paid for on every run afterwards.

If the page never settles, Biloba **still writes the last capture** and says so:

```
The screenshot for home-desktop never settled: no 3 captures in a row matched, across 8 captures over 2.6s.
Biloba wrote the last one, but a baseline captured from a page that is still changing will fail on every later run.
Mask the changing region with b.Mask(...), or track down what is still moving.
```

It's a warning rather than a failure because the next normal run will fail on its own, and that's the right place to enforce it.  What that run can't tell you is that the baseline it's comparing against was never settled in the first place — this warning is that diagnosis, and it almost always means the spec needs a [`b.Mask`](#determinism).

**Three things about update mode that are easy to get wrong.**

- **It is suite-wide.**  `BILOBA_UPDATE_SCREENSHOTS` rewrites every baseline the run touches that no longer matches, not just the one you were looking at.  When you're accepting one intentional change, scope the run — `ginkgo --focus="the receipt"` or a Ginkgo label — instead of rewriting everything and hoping the rest was already correct.
- **Never set it in CI.**  With it set, every visual assertion captures and passes, so the whole visual suite goes green without comparing anything.  It's an environment variable, so it's easy to add to a CI config once and never notice; a visual suite that can't fail is worse than no visual suite, because it reads like coverage.
- **Nothing prunes orphaned baselines.**  Biloba only ever reads and writes baselines by name; it never deletes one.  Delete a spec, or rename it, and its PNG stays in the repository forever — and a rename quietly produces a second baseline rather than moving the first.  Delete the old file by hand when you rename or remove an assertion.

**On spelling the variable.**  `BILOBA_UPDATE_SCREENSHOTS` takes the usual boolean words, case-insensitively and ignoring surrounding whitespace: `1`, `t`, `true`, `y`, `yes`, and `on` turn it on; `0`, `f`, `false`, `n`, `no`, `off`, and leaving it unset turn it off.  Set it to anything else and Biloba treats it as off **and tells you**:

```
BILOBA_UPDATE_SCREENSHOTS is set to "sure", which Biloba does not recognise as a boolean - treating it as off.  Use 1/true/yes/on to turn it on.
```

A knob like this one only does anything when it's set, so a spelling Biloba doesn't understand has to be a visible no-op rather than a silent one — "I ran with the update flag and nothing happened" is a miserable thing to debug.

#### Reading the diagnosis

When a comparison fails Biloba writes the two artifacts and puts a diagnosis in the failure message:

```
screenshot "home-desktop" differs from baseline
  38,160 of 1,017,600 pixels differ (3.75%), max channel delta 221
  changed region: one box, (0,14)-(1272,44)  [100% of the width, 4% of the height, at its top edge]
  unchanged: everything below y=44
  baseline: /Users/you/app/biloba-baselines/home-desktop.png
  actual:   /Users/you/app/biloba-screenshots/home-desktop.actual.png
  diff:     /Users/you/app/biloba-screenshots/home-desktop.diff.png
```

If you're a human at a terminal that can render images, the diff is drawn right below that block, so you can see what changed without opening anything.  It's the same knob as every other inline image — `BilobaConfigInlineScreenshots` and `BILOBA_INLINE_SCREENSHOTS`, see [Inline image gating](#inline-image-gating) — so under CI or an AI agent the drawing is skipped.  The words above are printed either way; they're the half a CI log and an agent can read.  Only the diff is drawn: the baseline and the actual stay as paths, since three full-page PNGs in one failure message is a lot of terminal to scroll past.

The images are right there when you want them.  But the *shape* of the change usually tells you what happened before you open anything, and that's what the middle lines are for:

| The diagnosis says | What it usually means |
|---|---|
| `one box`, full width, at the top edge | the header or banner changed, and nothing else did |
| `one box` in the middle, a small part of the image | the component you actually touched |
| `changed regions: 3 boxes` | several independent changes — each is listed with its own pixel count, largest first (capped at five, then `… and N more`) |
| `scattered — 25 regions spread across the image` | every text run moved a little: a web font failed to load, or rendered differently |
| `uniform shift of the whole image, 1px down (dx=0, dy=1)` | nothing changed *inside* the subject; something above or before it grew or moved |
| `baseline is 800x600, actual is 800x640 (40px taller)` | the box itself resized, and there is no per-pixel story to tell on top of that |

The last two exist because bounding boxes alone can't distinguish them from an ordinary change.  A page that moved down one pixel produces one enormous region covering the whole image — true, and completely unhelpful; a font that failed to load produces a hundred tiny ones.  Both readings are conservative: a shift is only reported when applying that offset explains most of the difference, and "scattered" needs many regions, all small, spread across both axes.  The shift verdict also has a size floor — an image thinner than about sixteen pixels on either axis never gets one, because at that size every candidate offset slides most of the image off the edge and the winner would describe the search rather than the page.  So an element capture of a thin rule, a focus ring, or a slim progress bar falls through to the box reading instead.  If no signature holds you get the plain box list, which is what you would have read for yourself anyway.

The `unchanged:` line is the complement, and it is often the faster read — "everything below y=44" rules out the entire body of the page in one line.  It's printed only when a clear majority of the image really is untouched, and it stays quiet on a shift or a scattered change, where the bounding box isn't the story.

`max channel delta` is the worst single-channel difference anywhere in the image, counted across *all* pixels including the ones a channel tolerance absorbed.  It's how you tell "the tolerance is doing its job" from "the tolerance is one notch away from hiding a real change."

When that number is in the low single digits it is a verdict rather than a statistic, so Biloba says it as one:

```
  1,264 of 166,848 pixels differ (0.76%), max channel delta 3
  every differing pixel differs by <= 3 — a rasterisation or compositing difference, not a content
  change (absorb it with b.ChannelTolerance(3), or look for a shadow or gradient bleeding into the
  capture)
```

The distinction decides your whole response — tolerate this, or go find what moved — and it is easy to walk past a small number while hunting for an element that never changed.  A change to what is *on* the page moves a channel by dozens or hundreds; subpixel antialiasing, a dithered gradient, or a composited shadow landing on a clipped capture moves one by a handful.  The threshold is deliberately low, so a faint real change is still reported as an ordinary one.

This is the [poll trajectory](#outline) idea applied to pixels.  The artifact is useful, but saying in words what shape the failure had is what turns it into a diagnosis.

#### A capture tries not to disturb the page it is capturing

Reaching content outside the viewport is not free.  Chrome does it by expanding the layout viewport and putting it back, and **the page observes that**: `matchMedia` queries flip, `resize` fires, and an app that renders off its breakpoint will re-run the effect that owns a subtree and unmount it.  If the subject being captured lives in that subtree, the capture destroys its own subject — and the spec fails on whatever it does *next*, polling for an element that was there a line ago.  That reads as a mystery flake, and it points nowhere near the capture.

So Biloba expands the viewport only when it actually has to:

| Capture | Expands the viewport? |
|---|---|
| An element already fully in view | **No** |
| An element outside the viewport | Yes — that's the only way to reach it |
| A full page whose document fits the viewport (the app-shell case: an inner pane scrolls, the document never does) | **No** |
| A full page taller or wider than the viewport | Yes |

The clip is interpreted in page coordinates either way, so the pixels are identical — the only difference is whether the page gets told its viewport moved.  For a suite that captures what it can see, that's every capture.

When the expansion *is* unavoidable and the page does re-render itself out from under the capture, Biloba says so rather than leaving you to find it:

```
the element matching .card__swatches was present before this capture and gone after it.
Reaching content outside the viewport requires expanding it, and a responsive page can observe
that: a matchMedia flip or a resize handler that re-renders on the breakpoint will unmount the
subtree being captured, taking component-local state with it.
Capture a subject that is already fully in view (b.ScrollIntoView, then gate on
b.BeInViewport(b.Fully())) and Biloba will not touch the viewport at all.
```

Do what it says: scroll the subject in and gate on it, and the expansion — and the flap — stop happening.

#### An element capture can only contain what the browser painted

`b.CaptureScreenshotOf` and an element-subject `HaveScreenshot` clip to the element's box and work fine **below the document fold** — Biloba expands the main frame's viewport for the capture, so nothing needs scrolling.

That expansion applies to the **document** scroller.  It does nothing for an **inner** one.  In an app-shell layout — fixed chrome, and a `overflow: auto` pane that does the scrolling, which is most SPAs — an element scrolled out of that pane's visible band was never painted, and the capture comes back as a flat rectangle of the pane's background.

This is worth a section because of what happens next: **a blank capture is perfectly stable.**  Written as a baseline it matches itself on every run, on every machine, forever.  It is a green assertion comparing nothing.

So Biloba checks.  Before an element capture it walks the subject's ancestors for the first one that clips (`overflow` anything but `visible`, `<html>` and `<body>` excluded — that's the case already handled) and measures how much of the subject survives:

- **Nothing survives** → the visual comparison refuses.  On an assertion it's an ordinary retryable failure, because an element may legitimately still be scrolling in while the `Eventually` polls; under `BILOBA_UPDATE_SCREENSHOTS` it stops dead rather than writing the blank PNG.
- **Some of it survives** → a warning, once per assertion, and the comparison proceeds.  Capturing a subject that straddles the edge of a pane is occasionally what you meant.
- `b.CaptureScreenshotOf` only ever warns — it's a debugging tool, and an honest blank PNG with a note beats a failed spec.

The message names the clipping ancestor, which is the part you can't see from the call site:

```
NONE of the element matching .figure was painted: it is inside div#reader-pane, which clips it, and
only 0% of the element falls within that clip.
A screenshot can only contain what the browser actually rendered, so the rest of this capture is
whatever div#reader-pane paints behind it - not the element.
Scroll it into the container's visible band before capturing:
  b.ScrollIntoView(".figure", b.WithinScroller("div#reader-pane"))
```

Do what it says.  `b.ScrollIntoView` with `b.WithinScroller` scrolls the pane rather than the page; gate on `b.BeInViewport(b.Fully())` afterwards if the scroll is animated.

An `overflow: hidden` ancestor that isn't actually cutting the subject off — a card clipping its own rounded corners — is not reported.  The check is about what got painted, not about what could clip in principle.

**Triaging a partial clip.**  The warning tells you *how much* was painted; it can't tell you whether the rest could ever have been, and that's the difference between a fact about your design and a bug.  Compare two numbers — the subject's own height, and the pane's visible band:

- **Subject taller than the band.**  No scroll position paints all of it.  The warning will fire on every run forever, and it is describing the design rather than reporting a fault: capture a smaller subject, or accept the crop and know what the baseline covers.
- **Subject fits in the band.**  The missing part *is* reachable — the pane is simply scrolled somewhere else.  That's the fixable case: `b.ScrollIntoView(subject, b.WithinScroller(pane))` before the capture, gate on `b.BeInViewport(b.Fully())`, and the warning goes away.

`b.GetBoundingBox` on the subject and on the ancestor the warning names gives you both numbers, and `b.GetScrollOffset` on the ancestor tells you where the pane currently sits.

#### Determinism

A baseline is only as good as the page's ability to render the same pixels twice.  Biloba handles some of the usual obstacles for you; others it doesn't, and it's better to know which is which.

**Regions that legitimately change every run — mask them.**  `b.Mask(selectors...)` paints every matching element flat gray before the comparison:

```go
Eventually(b).Should(b.HaveScreenshot("dashboard", b.Mask(".relative-timestamp", b.ByTestID("avatar"))))
```

A relative timestamp is the case that kills a naive baseline on the first day: "3 minutes ago" becomes "4 minutes ago" and a perfectly healthy dashboard starts failing for no reason at all.  Mask it and the rest of the dashboard is still under assertion.  The same paint is applied before a baseline is written and before every comparison, so both sides are always masked identically, and a selector that matches nothing is a no-op — masking an element that's only sometimes on the page must not fail the assertion.

**Animations, transitions, and the blinking text caret — handled.**  For the duration of each capture Biloba injects a stylesheet that sets `animation: none`, `transition: none`, a transparent `caret-color`, and `scroll-behavior: auto`, and removes it again afterwards.  (It's `animation: none` rather than pausing the animations: pausing freezes each one at whatever frame it happened to reach, which is the nondeterminism we're trying to remove.)  CSS animations on a scroll or view timeline are left running: they depend only on the scroll position, and turning them off would render a scrolled page as if it were at the top.  If the animation *is* the thing you're asserting on, and you've made it deterministic yourself, opt out with `b.Animated()`.

That stylesheet goes into **every open shadow root** as well as into the document, and is removed from all of them afterwards.  A `*` rule in a document stylesheet doesn't cross a shadow boundary, so a web component would otherwise keep animating — and keep blinking its caret — right through the capture.  A **closed** shadow root can't be reached from script at all, so a component that uses one is left alone; if a capture of such a component won't settle, that's a likely cause.

**A page that never stops changing — only partly handled.**  The settle rule that update mode runs (three consecutive equal captures, at deliberately unequal intervals) defeats any page animating on a fixed period.  It cannot certify a page that has only two or three distinct renderings: something alternating between two frames can come out the same three times in a row by chance, and no sampling schedule fixes that.  The freeze above already removes CSS animations, transitions, and the caret, so what's left in practice is a hand-rolled JavaScript pulse — a `setInterval` swapping a class, a canvas redrawing itself.  Pausing the [page clock](#controlling-time) stops those at the source.  The backstop is the never-settled warning plus the fact that the next normal run fails; when either shows up, mask the region rather than re-running the update.

**A late one-shot change — mostly handled, and the exception is worth knowing.**  Web fonts are the common case, and Biloba waits for `document.fonts.ready` before every capture, on both paths.  What the settle rule *cannot* see is a one-shot change that has not started yet from some other source — a lazy image decode, a late `ResizeObserver`: three captures 100ms and 140ms apart all agree because nothing has happened, the baseline is written, and the change lands at 400ms.  This is the one place where the two paths have genuinely different guarantees: **the poll protects the comparison, not the write.**  An assertion re-captures on every attempt and rides a late change out; a baseline write passes on the first settled capture it takes and has no second chance.  If a subject depends on something that lands late and isn't a font, gate the update on it yourself before generating the baseline.

**Nondeterminism that belongs to no element — use tolerance, not `b.Mask`.**  `b.Mask` takes selectors, so it can only paint out things that *are* elements.  A composited box-shadow bleeding into a clipped capture, a gradient dithered a shade differently, an antialiased edge — none of these have a node to name, and there is no rectangle to paint.  `b.ChannelTolerance(delta)` is the tool for those, and the [diagnosis](#reading-the-diagnosis) tells you when you're looking at one: a `max channel delta` in the low single digits means no pixel changed meaningfully.  Measure the amplitude out of the failure and write that number at the call site.

**Scrollbars — not handled.**  Whether a scrollbar is drawn as an overlay or takes real layout width depends on the platform, on an OS setting, and on macOS on whether a mouse happens to be attached.  A classic scrollbar takes width away from the content next to it, so the same page lays out differently and a baseline captured on one machine can be wrong on another for reasons that have nothing to do with your app.  Prefer element captures over whole-page ones where you can — they're clipped to the element's box.  When you do need the whole page, hide the scrollbars yourself: a `::-webkit-scrollbar { display: none }` rule in the page, or `chromedp.Call(b.Context, emulation.SetScrollbarsHidden, emulation.SetScrollbarsHiddenParams{Hidden: true})` through the [chromedp escape hatch](#codechromedpcode-breaking-the-fourth-wall).

**Font rendering across machines — not handled either.**  Text rendering is not portable.  Subpixel antialiasing, hinting, and font fallback all differ between macOS, Linux, and Windows, so the same page rendered on your Mac and on a Linux CI box produces images that differ in every glyph — which shows up as exactly the scattered diff described above.  The honest model is that **a baseline belongs to the platform that produced it.**  Either generate baselines on the same platform CI runs on, or give each platform its own directory:

```go
b = biloba.ConnectToChrome(GinkgoT(),
	biloba.BilobaConfigScreenshotBaselinesDir(filepath.Join("baselines", runtime.GOOS)),
)
```

Tolerance absorbs same-platform antialiasing — two runs on one machine, or a Chrome upgrade that nudges a few edges.  It does not absorb Mac↔Linux: the tolerance you would need for that is large enough to absorb real changes too.

#### Tolerance

Two independent knobs, both exact (`0`) by default:

- **`b.ChannelTolerance(delta)`** decides which pixels *count* as different: a pixel is only counted when one of its R/G/B/A channels differs by more than `delta`.  This is the antialiasing and subpixel-rendering absorber — a text edge that shifts by a few levels doesn't change what the page looks like.
- **`b.Tolerance(fraction)`** decides how many of those pixels are acceptable: at most `fraction` (0..1) of the compared pixels may differ.

They compose: channel tolerance filters, fraction tolerance counts what's left.  Set both once for the whole suite:

```go
b = biloba.ConnectToChrome(GinkgoT(),
	biloba.BilobaConfigScreenshotTolerance(0.001),     // up to 0.1% of the pixels may differ…
	biloba.BilobaConfigScreenshotChannelTolerance(4),  // …counting only those off by more than 4 levels
)
```

and override per assertion only where one comparison genuinely needs different slack:

```go
Eventually(".prose").Should(b.HaveScreenshot("prose", b.ChannelTolerance(8)))
```

That's the shape on purpose.  A suite-wide default is one number, tuned once, with the whole suite as evidence — and when a browser upgrade shifts antialiasing everywhere you change it in one place.  A tolerance number written out at two hundred call sites is a suite nobody can reason about, and each of those numbers is easy to quietly widen until the assertion can no longer fail.

#### Light and dark in one assertion

`b.InColorSchemes(schemes...)` captures and compares the subject once per scheme, with `prefers-color-scheme` emulated to each value, and requires all of them to match:

```go
Eventually(b).Should(b.HaveScreenshot("home", b.InColorSchemes("light", "dark")))
```

Each scheme gets its own baseline — `home-light.png` and `home-dark.png` — and a failure names the scheme it belongs to (`home (prefers-color-scheme: dark)`).  Without the option the capture renders in the tab's own media (see [Emulating Media and Devices](#emulating-media-and-devices)) and stores a single `home.png`.  With it, each scheme overrides only `prefers-color-scheme`, and the tab's own media is restored afterwards.

**The emulation drives the media query, so your app has to be listening to it.**  An app with a manual theme override — a tri-state `system`/`light`/`dark` toggle that puts `data-theme` on `<html>` — only follows `prefers-color-scheme` while it's in its follow-the-system state.  A spec that has pinned the theme (directly, through a helper, or through a leftover stored preference) captures **the same rendering twice** and writes it to both `home-light.png` and `home-dark.png`.  Both baselines look right.  Both comparisons pass.  Forever.  The filename is the only thing claiming the dark rendering was ever exercised.

Biloba warns when it sees it — if two schemes in one assertion produce byte-identical captures, you get a note saying so, once per assertion, on the write path as well as the assert path.  There's no legitimate reason to want two identical baselines under two names, so treat it as a real finding: check what pinned the theme.

This retires a helper family that every themed app ends up writing: the `captureBothThemes(name)` that flips an emulation override, shoots twice, and forgets to reset the override on the failure path.  Biloba resets it for you, on every path — and there's a second line of defense behind that, because the override is a *target-level* one that survives navigation, so a single dropped teardown would leave every later spec in that process rendering in the emulated scheme with nothing to show for it.  If the reset fails Biloba prints a warning naming the scheme the tab is stuck in, and the next `b.Prepare()` clears the leftover override.  A warning like that in your output means a teardown was dropped; the following spec has already been cleaned up for you.

### Outline

`b.Outline()` returns the current page DOM as indented, human-readable text — a compact structural view of what's on the page.  This is the primary tool for understanding _why_ a selector didn't match when a spec fails:

```go
fmt.Println(b.Outline())
```

might produce something like:

```
<div id="app">
  <h1>
    Welcome
  </h1>
  <button id="submit" disabled="">
    Save
  </button>
</div>
<script>…</script>
```

`Outline()` automatically prunes the content of `<script>`, `<style>`, and `<svg>` elements (keeping the tags, replacing bodies with `…`) to keep the output compact even on complex SPAs. Runs of whitespace inside text nodes are collapsed to a single space. Output is capped at ~32 KB; if truncated, a `... [truncated]` marker is appended.

When you're debugging a failure whose interesting DOM lands past the cap, override it with the `BILOBA_OUTLINE_MAX` environment variable: set it to a byte count (e.g. `BILOBA_OUTLINE_MAX=131072`) to raise the cap, or to `0`/`off` to disable truncation entirely and emit the whole DOM.

**Attachment on failure.** Biloba can attach a DOM Outline for every open tab when a spec fails.  This gives you a readable, text-based view of the page state, which is especially useful in environments that cannot render images.  It is **off for an interactive human** (the screenshot is the more useful artifact) but **on automatically under CI or an AI agent**; force it either way with `BilobaConfigFailureOutlines()` / `BilobaConfigFailureOutlines(false)` (see [Failure artifacts](#failure-artifacts-humans-ci-and-agents)).  When enabled, the entry appears under "DOM Outline for: '<title>'" in the Ginkgo report.

**Console errors on failure.** Biloba streams the page's `console` output to the `GinkgoWriter` as it happens, but on a failure the originating `console.error` (say, the exception behind a React error boundary) is easily lost in the timeline.  So whenever a spec fails Biloba *also* replays every `console.error`/`console.assert` the page logged during the spec, and every uncaught exception or unhandled promise rejection ([page errors](#console-messages-and-page-errors)), gathered across all tabs, under **"Console errors logged before this failure"** at the **top** of the failure block - usually the fastest path to the root cause.  (This requires no configuration and rides along with the failure-artifact hook.)

**Poll trajectory on failure.** When an `Eventually(...)` over a *polled read* times out, the message Gomega prints is a snapshot of the final value — `Timed out … Expected <int>: 120` — and that single number hides three completely different root causes:

| What the polled value did over the deadline | Root cause | Fix |
|---|---|---|
| held at `587` across every poll | the product computed it once and never reconciled | fix the product |
| `587 → 540 → … → 130`, didn't quite land | latency — it nearly made it | widen the timeout |
| reached `~24`, then rebounded to `300` | a late reflow shoved it back | bounded `ResizeObserver` |

The *trajectory* is the diagnosis, so Biloba records it.  Every read that observes a value and compares it — a value matcher like [`b.HaveInnerText`](#working-with-the-dom) or [`b.HaveCount`](#working-with-the-dom), a [geometry matcher](#geometry), [`b.EvaluateTo`](#running-arbitrary-javascript), [`b.GetJSValue`](#running-arbitrary-javascript) — appends its `(elapsed, value)` to a small per-tab recorder keyed by the probe.  On failure Biloba attaches the series, run-length-collapsed so a string of identical values folds into one row:

```
Poll trajectory
Probe: EvaluateTo document.querySelector("#card").getBoundingClientRect().top
18 samples over 2.00s, 1 distinct values — flat (value never changed: the page is not re-evaluating this probe):
  +0.00s  587   (held ×18 through +2.00s)
```

A flat line points straight at "compute-once product bug, no source-reading required"; a monotone staircase reads as latency; a dip-then-climb reveals the late reflow.  This is **on by default** and rides the same failure-artifact hook as the outline and screenshot, so a passing spec records and emits nothing.

Recording is not free - each poll sample takes a lock and renders the observed value - so it's fair to ask what leaving it on costs.  Measured on a 1,558-spec suite that leans hard on the instrumented matchers (2,470 call sites across `HaveCount`, `HaveTextContent`, `HaveAttribute`, `HaveProperty`, `HaveInnerText` and the `Each*` forms, including gates that assert on whole paragraphs of rendered prose): turning it **off** saved **under a second across the whole run**, inside that suite's own run-to-run spread.  That is the case built to be expensive, so a suite asserting on short values will see less.  Turn it off with `BilobaConfigPollTrajectory(false)` if you want it off, but not for the performance.

**The entry always belongs to the assertion that failed.**  Biloba claims the series at the moment Gomega asks the failing matcher for its message, so what you read is what *that* read did over its own deadline — never a leftover from an earlier one.  The corollary is that plenty of failures get no `Poll trajectory` entry at all: a read that passed leaves nothing behind, and neither does a failure with no polled value read underneath it — a `b.Click` that timed out because the selector never matched, a [`b.Run`](#running-arbitrary-javascript) setup line, a getter that timed out because the value was never there to read (the [`AllowMissing` enrichment](#outline) covers that one).  A missing entry means there was no value trajectory to show, not that something went wrong; an entry describing a read you did not fail on would be worse than silence, so Biloba does not print one.  To watch an arbitrary expression over a deadline and get a trajectory when it times out, poll it with `b.EvaluateTo` (or `b.GetJSValue`) rather than hand-rolling an `Eventually` around `b.Run`.

**Detached-node signal.**  "The selector never matched" and "the selector matched, and then the node was yanked out from under it" produce the *same* timeout - and they have completely different fixes.  So when a poll's selector matched at least once and then stopped, Biloba says so:

```
⚠ Selector "#row-4" matched 6× during this poll (+0.00s to +0.41s) then stopped matching
  — the node was likely replaced, or its identifying attribute changed in place.
```

That's the signature of a re-render that swapped the node (or swapped the attribute you're selecting on) rather than mutating it - the thing you were holding onto stopped being the thing on the page.  A selector that *never* matched gets no annotation: the ordinary "could not find DOM element" message already says exactly that, and an extra note would only add noise.

**Occluded-click diagnosis.**  Biloba's plain `b.Click` is [occlusion-blind by design](#pragmatism-how-biloba-interacts-with-the-dom) - it clicks the element even when something covers it, and this has not changed.  The click still succeeds.  But a click that the *browser* swallowed fails **downstream**, several assertions later, pointing nowhere useful.  So the click now records a hit-test as it dispatches, and reports it only if the spec goes on to fail:

```
⚠ Click on "#submit" was dispatched while <div#overlay.modal-scrim> was the topmost
  element at its centre — the click may have been swallowed.
  Consider Eventually("#submit").Should(b.BeClickable()) or b.Realistic().Click("#submit").
```

The check is genuinely about *occlusion*, not merely "something else is on top": a button whose centre is covered by its own `<span>` label is correctly not flagged.  Nothing is emitted when the spec passes.

**`AllowMissing` timeout enrichment.**  When [`GetProperty`/`GetProperties`/`GetAttribute`/`GetAttributes`](#properties) time out there are two very different causes - the *element* never appeared, or the element was there the whole time and the *property* never became defined.  Once the poll has actually seen the element, the timeout stops being ambiguous and the message says which one it was, quoting the name so the fix pastes straight into your spec:

```
The element <div#card> was present the whole time - it was the property that never appeared.
"disabled" is not defined on it, so the poll had nothing to wait for.  This is AllowMissing's
sharp edge: if this property can never be defined on this element, wrap the name -
b.AllowMissing("disabled") - to get nil back instead of waiting for it.
```

**Document-order matchers report what they saw.**  `BePrecededBy`/`BeFollowedBy` append the relationship they actually observed to their failure message (`Actually: #o-first comes BEFORE #o-second.`, including the containment cases) - see [Geometry](#geometry) for why that matters.

**Network handler never ran.**  Network handlers are [first-match-wins](#modifying-responses), so a handler registered for a URL an earlier handler already claims is dead code - it never runs, and it never says so.  That's mostly invisible inside a single spec, and *very* confusing across an `Ordered` container, where `Prepare()` doesn't run between the `It`s and handlers accumulate.  Biloba now names both call sites:

```
⚠ A ModifyResponse handler registered at network_test.go:231 never ran — an earlier ModifyResponse
  handler (registered at network_test.go:223) claimed 1 matching response(s) first.
```

A handler is only reported when it **never fired** *and* was shadowed at least once - so a catch-all that loses one URL to a specific stub while happily claiming others stays silent.

**Network handler could not read a response body.**  Chrome pauses a redirect at the response stage like any other response, but refuses to hand its body over - so a `ModifyResponse`/`HoldResponse` handler that matched it never gets to run `Using`, apply a static override, or hold it: Biloba continues the redirect unmodified.  Any other read failure (a timeout, a lost reply, a body over the limit) fails the request instead, since the body may already be gone from Chrome.  Either way, the handler that would have run says so:

```
⚠ A ModifyResponse handler registered at checkout_test.go:42 could not read the response body for http://localhost:8080/login (status 302):
  Can only get response body on requests captured after headers received. (-32000)
  Biloba continued the response unmodified.
```

The same note covers the other end of the handler: if Chrome refuses the response a handler resolved to (an out-of-range status, for example), Biloba fails the request and the note says the handler `could not deliver its response`.

All six of these are **diagnostic only**: none of them changes whether a spec passes, and none appears unless it fails.

You can also call `b.Outline()` directly in a spec to capture a snapshot at any point:

```go
AddReportEntry("DOM before click", b.Outline(), ReportEntryVisibilityFailureOrVerbose)
b.Click("#submit")
```

### Accessibility Outline

`b.A11yOutline()` is a companion to `b.Outline()`.  Instead of the raw DOM, it returns the page's **accessibility tree** as indented text - one line per node, showing each node's ARIA role and accessible name:

```go
fmt.Println(b.A11yOutline())
```

```
RootWebArea "My App"
  heading "Welcome"
    StaticText "Welcome"
  textbox "Search"
  button "Submit"
```

This is the same role/name view a screen reader works from (and that reasoning models increasingly rely on), so it's often *more* useful than raw HTML for understanding a page: nodes that are ignored for accessibility (and presentational `InlineTextBox` noise) are elided, while semantics like roles, names, and values are surfaced.  Use it when you want to reason about what the page *means* rather than how it's marked up.  Like `Outline()`, the output is capped at ~32 KB.  It is not auto-attached on failure - call it explicitly when you want it.

### Configuration

Both `SpinUpChrome` and `ConnectToChrome` support a variety of configuration options.

`SpinUpChrome(GinkgoT(), ...)` accepts a set of `SpinUpOption`s:

- `biloba.HighFidelityHeadless()` runs the full ("new") headless Chrome instead of the default `chrome-headless-shell` (see [Headless Fidelity](#headless-fidelity-codechrome-headless-shellcode-by-default)); the `BILOBA_CHROME` environment variable points it at a specific Chrome or Chromium binary.
- `biloba.AutoInstallHeadlessShell()` downloads `chrome-headless-shell` via Chrome for Testing if it can't be found locally, instead of failing with instructions.
- `biloba.HeadlessShellPath(path)` points Biloba at a specific `chrome-headless-shell` binary (the `BILOBA_CHROME_HEADLESS_SHELL` environment variable does the same).
- `biloba.StartingWindowSize(width, height)` sets the default window size for all tabs.
- `biloba.ChromeSwiftShader(enabled)` and `biloba.ChromeGPU(enabled)` control WebGL in headless Chrome: the first overrides the default `--enable-unsafe-swiftshader`, the second opts in to hardware rendering with `--enable-gpu` (see [WebGL in headless Chrome](#webgl-in-headless-chrome)).
- `biloba.ChromeInstances(n)` sets how many Chromes the parallel processes are spread across, in place of the automatic count; `BILOBA_CHROME_INSTANCES` overrides it (see [Running Several Chrome Instances](#running-several-chrome-instances)).
- On Windows, avoid passing `biloba.ChromeFlags(chromedp.UserDataDir(...))` a new directory on each run.  Full Chrome tries a blank password for the current user the first time it uses a profile, and Windows locks an account after ten failed sign-ins in ten minutes by default.  Biloba prepares the temporary profiles it makes itself so that Chrome does not do this, and leaves a directory of yours alone.  A directory you reuse costs one failed sign-in, the first time.
- `biloba.ChromeFlags(...)` passes raw [`chromedp.ExecAllocatorOption`s](https://pkg.go.dev/github.com/chromedp/chromedp#ExecAllocatorOption) through to the Chrome process, letting you control [all manner of Chrome settings](https://github.com/chromedp/chromedp/blob/696afbda1c13788a234e9ebc0f4cd5e19e744f02/allocate.go#L56-L84).  They come after most of Biloba's own flags, so they can override them - `chromedp.Flag("enable-unsafe-swiftshader", false)` turns off the [SwiftShader default](#webgl-in-headless-chrome).  Three of Biloba's choices come after them and win: the `chrome-headless-shell` path (use `HeadlessShellPath`), the `--no-sandbox` Biloba adds on its own (use `ChromeSandbox`), and `--headless=false` under `BILOBA_INTERACTIVE`.

For example, to watch the browser by running headful (which implies high fidelity):

```go
SpinUpChrome(GinkgoT(), biloba.ChromeFlags(chromedp.Flag("headless", false)))
```

and sit back and watch those windows appear and disappear as you run your specs.  (You can also just set `BILOBA_INTERACTIVE=true` - see [Debugging](#debugging).)

`ConnectToChrome(GinkgoT(), ...)` supports a more limited set of options that are more specific to Biloba.  Here's a quick summary:

The boolean options take an optional bool — calling them with no argument means `true`, and you pass `false` to turn the feature off (e.g. `BilobaConfigFailureScreenshots(false)`).

- `BilobaConfigDebugLogging(...bool)` will send all Chrome DevTools protocol traffic to the `GinkgoWriter`.  This can be useful when debugging specs and/or implementing your own more advanced `chromedp` behavior.  Fair warning, though: these logs are verbose!
- `BilobaConfigWithChromeConnection(cc ChromeConnection)` allows you to specify your own Chrome connection settings (typically a `WebSocketURL`).  A bare address of a Chrome debugging port (`ws://host:9222`, with no query and no path beyond `/`, `/json` or `/json/version`) is looked up at `/json/version` for the browser's WebSocket address, over `https` for `wss://`; if that lookup does not answer `200 OK` the address is used as given.  Any other address is used as given, so a hosted browser's complete address (`wss://browser.example.com/session/ID?token=...`) works as is - including paths that used to be looked up, such as `/json/list` or `/devtools/page/ID`.  A host name is replaced by its IP address only for a `ws://` `/devtools/browser/` address and for the lookup of a bare address (Chrome rejects any other `Host`); every other address keeps its name, and so does `wss://`, which TLS needs.  An error, and every error it wraps, shows the address without its user, query or fragment, and an address that is not a valid URL is reported without being quoted, with any quoted part of the reason dropped (a password with a `/` in it would otherwise show there).
- `BilobaConfigFailureScreenshots(...bool)` controls Biloba's screenshots on failure (on by default)
- `BilobaConfigFailureOutlines(...bool)` controls the DOM outline attached on failure (off for an interactive human, on under automation - see [Failure artifacts](#failure-artifacts-humans-ci-and-agents))
- `BilobaConfigProgressReportScreenshots(...bool)` controls Biloba's screenshots when progress reports are requested (on by default)
- `BilobaConfigInlineScreenshots(...bool)` controls the inline-image blob in failure and progress-report output (on for a supported interactive terminal, off under automation - see [Inline image gating](#inline-image-gating))
- `BilobaConfigFailureScreenshotsSize(width, height)` specifies the window size to use when generating a screenshot on failure
- `BilobaConfigProgressReportScreenshotSize(width, height)` specifies the window size to use when generating a screenshot when progress reports are requested.  This resizes each tab and restores it while the spec is running, which the page can observe, and the report says so.  Leave it unset to keep progress reports from changing the page
- `BilobaConfigScreenshotsToDir(dir)` writes each tab's failure screenshot to a PNG file in the given directory and prints the absolute path to test output (see [Saving screenshots to files](#capturing-screenshots))
- `BilobaConfigScreenshotBaselinesDir(dir)` says where [`b.HaveScreenshot`](#visual-assertions)'s committed baselines live (default `./biloba-baselines`)
- `BilobaConfigScreenshotTolerance(fraction)` sets the suite-wide default for how much of a [visual comparison](#visual-assertions) may differ — at most `fraction` (0..1) of the pixels (default `0`, exact)
- `BilobaConfigScreenshotChannelTolerance(delta)` sets the suite-wide default per-channel slack — a pixel only counts as differing when one of its R/G/B/A channels differs by more than `delta` (default `0`, exact)

A few environment variables round these out:

- `BILOBA_SCREENSHOT_BASELINES_DIR` does the same thing as `BilobaConfigScreenshotBaselinesDir` at runtime (the option wins if both are set)
- `BILOBA_UPDATE_SCREENSHOTS=1` makes every [visual assertion](#visual-assertions) capture and write its baseline instead of comparing against it, printing what changed.  It accepts `1`/`t`/`true`/`y`/`yes`/`on` (and `0`/`f`/`false`/`n`/`no`/`off`), case-insensitively; a value it doesn't recognise is treated as off and warns rather than doing nothing quietly
- `BILOBA_SCREENSHOTS_DIR`, `BILOBA_INLINE_SCREENSHOTS`, `BILOBA_OUTLINE_MAX`, and `BILOBA_PROBE_TERMINAL` are covered above in [Failure artifacts](#failure-artifacts-humans-ci-and-agents), [Inline image gating](#inline-image-gating), and [Outline](#outline)

### Debugging

The configuration outlined above has to be added to your code.  But sometimes you just want to focus a single failing test, run chrome with headless mode turned off, watch as the test fails, and then play with the browser.  You can do this by setting the `BILOBA_INTERACTIVE=true` environment variable:

```bash
BILOBA_INTERACTIVE=true ginkgo
```

Biloba will run with `headless` set to `false` and will emit the failure message when a spec fails and then pause until you send a `^C` signal to end the suite.  The pause comes before the spec's `AfterEach` and cleanup nodes, so the browser still shows the page the spec failed on.  You should generally do this with a small handful of focused spec and only in serial (running in non-headless mode in parallel is... a lot, which is why a headful run launches a single Chrome unless you ask for more with [`BILOBA_CHROME_INSTANCES`](#running-several-chrome-instances)).

## Nurturing Maintainable Suites

Biloba does what it can to make each spec fast and stable.  Keeping a whole suite that way as it grows from dozens of specs to thousands takes some tending, and that part is up to you (and your agents).  This section covers the practices we've found work.  Most of them come out of a real suite that grew past 1,500 Biloba specs, and most of them center on one habit: the **flake hunt**.

### Flake Hunts

A flake is a spec that fails some of the time.  The trouble is in "some of the time": one green run tells you very little, and one red run tells you something went wrong without telling you how often.  The question that decides what to do next is **how often does each spec fail?**

A flake hunt answers it.  You run the whole suite many times (60 is a good default), let every run finish, and keep one JSON report per run.  Then you read the reports.

Ginkgo's `--repeat` and `--until-it-fails` look like the obvious tools for this, but both stop at the first failure.  You learn that something flaked but not how often, and the first frequent flake hides every rarer one behind it.  So a hunt is a plain loop instead:

```bash
#!/usr/bin/env bash
# Run the browser suite RUNS times, every run to completion, one JSON report per run.
set -uo pipefail
PKG=${PKG:-./e2e}
RUNS=${RUNS:-60}
PROCS=${PROCS:-6}
DIR=${DIR:-.ginkgo-report/flake}
GINKGO="go run github.com/onsi/ginkgo/v2/ginkgo"

rm -rf "$DIR" && mkdir -p "$DIR"
DIR=$(cd "$DIR" && pwd)              # absolute: the test binary runs in its package directory
$GINKGO build "$PKG" >/dev/null || exit 1
BIN="$PKG/$(basename "$PKG").test"   # compiled once; every run replays it

failed=0
for i in $(seq 1 "$RUNS"); do
  n=$(printf '%03d' "$i")
  if BILOBA_SCREENSHOTS_DIR="$DIR/run-$n" $GINKGO --procs="$PROCS" --randomize-all --no-color \
      --poll-progress-after=10s \
      --json-report="run-$n.json" --output-dir="$DIR" \
      "$BIN" >"$DIR/run-$n.log" 2>&1; then
    echo "run $n/$RUNS  ok"
  else
    failed=$((failed + 1)); echo "run $n/$RUNS  FAIL  ($DIR/run-$n.log)"
  fi
done
echo "$failed of $RUNS runs failed"
[ "$failed" -eq 0 ]
```

A few details worth knowing:

- The suite is compiled **once** with `ginkgo build` and every run replays the same binary.  Sixty runs aren't sixty compiles, and the code under test can't change halfway through the hunt.
- Every run writes its own [JSON report](https://onsi.github.io/ginkgo/#generating-machine-readable-reports).  Each report records the run's random seed, every failure's message and location, the spec's `GinkgoWriter` output (which is where Biloba streams `console.log`), and Biloba's [failure artifacts](#failure-artifacts-humans-ci-and-agents): the poll trajectory, the DOM outline, and the screenshot path.  Everything you need to diagnose a failure is still there after the hunt is over.
- Every run gets its own `BILOBA_SCREENSHOTS_DIR`.  Failure screenshots are named after the spec and the tab, so in a shared directory a later run would overwrite an earlier run's screenshot of the same spec.
- `--poll-progress-after=10s` gets you a progress report, including a screenshot of every open tab, for any spec that hangs.

With the reports in hand, a little `jq` gives you a failure count per spec:

```bash
jq -r '.[0].SpecReports[] | select(.State | IN("failed", "panicked", "timedout"))
       | (.ContainerHierarchyTexts + [.LeafNodeText]) | join(" > ")' .ginkgo-report/flake/run-*.json \
  | sort | uniq -c | sort -rn
```

The [`biloba-go:flake-hunt`](#claude-code-skills) skill has a fuller version of this that also lists the runs and seeds behind each failure and flags runs that were interrupted (a truncated run had less chance to flake, so it shouldn't count toward a clean streak).

#### Reading a failure

When a hunt turns up a failure, **work from the evidence in the report rather than trying to reproduce it.**  Re-running a failed seed rarely reproduces a race.  The seed fixes the order of the specs, but not which process picks up each one or how the browser schedules its work, so a rerun usually comes back green and tells you nothing.  Pull the failure's message, poll trajectory, DOM outline, and output out of the report, look at the screenshot, form a hypothesis about what happened, fix it for a reason you can state, and then hunt again.

A few patterns come up again and again:

- **Different specs fail in each run.**  If a few hunts turn up several distinct failing specs with no repeats, all in one area of your app, you're probably looking at a single race.  The failing specs are just the ones that happened to be running when some shared mechanism misfired, so fixing them one at a time won't help.  Look for the mechanism instead.  (On the suite mentioned above it was a component remounting and resetting its local state, which quietly undid any click that landed before the tree settled.)
- **The timeout is far over its budget.**  Gomega checks its deadline between polls, so `Timed out after 8.3s` on a 2 second `Eventually` means a single call into the browser took seconds to come back.  That points to a stalled tab or an overloaded machine (see [When Chrome stops responding](#when-chrome-stops-responding)).  The failure screenshot can even show the right state, because the page caught up after the assertion gave up.
- **The poll trajectory is flat.**  The value was computed once and never changed, so waiting longer wouldn't have helped.  The race decided which path the app took, and once it was on the wrong one the result was the same every time.
- **A fix exposes the next race.**  Once the line that used to fail passes, the spec reaches later lines that never ran under failure, and those can have races of their own.  Hunt again after every fix.

What you *shouldn't* do is paper over the flake: widening the timeout, adding `FlakeAttempts`, or re-running until green all hide the failure rather than fixing it.  The [`biloba-go:flaky-specs`](#claude-code-skills) skill catalogs the usual causes and their fixes.

#### How many clean runs is enough?

More than you'd think.  A flake that fails in a fraction `p` of runs will still pass `n` runs in a row with probability `(1 - p)^n`:

| Failure rate | Chance of 30 clean runs anyway | Chance of 60 clean runs anyway |
|---|---|---|
| 5% | 21% | 4.6% |
| 3% | 40% | 16% |

So "I ran it 30 times and it was green" doesn't tell you much about a flake that fires a few percent of the time.  A good rule of thumb is that you need about `3 / p` clean runs to call a flake with failure rate `p` dead: 60 runs for a 5% flake, 100 for a 3% flake.  You also want a root cause you can write down.  If you can't say why it flaked, the clean runs may just be luck.

#### Keeping the measurement valid

A hunt is a measurement, and a few things can spoil it:

- **Run one hunt at a time, on an otherwise idle machine.**  Two hunts at once, or a hunt next to a build or a second test run (or a second agent), overload the machine and fail unrelated specs all over the suite.  Those failures say nothing about your code.
- **Don't edit the tree during a hunt.**  Compiling once protects your Go code but not fixtures or assets read from disk at run time.  If many unrelated specs fail in one run and pass in the next, or a run's log has no `SUCCESS!`/`FAIL!` verdict at the end, suspect the run rather than the specs and throw it out.
- **Hunt at the right parallelism.**  Parallelism widens race windows, which is why a hunt runs with `--procs`.  But Biloba specs spend most of their time waiting on the shared Chrome, so once Chrome saturates the machine's cores, adding processes just produces timeouts that come from the machine.  Run the suite once each at 2, 4, 6, and 8 processes (and on a many-core machine, where a big run gets [several Chromes](#running-several-chrome-instances), 12, 16, and 24) and watch the wall clock: it drops and then flattens.  Hunt where it flattens.  If failures show up only in a big run, hunt again with `BILOBA_CHROME_INSTANCES=1` at the same `--procs` to rule the several-Chrome topology in or out.
- **A focused hunt can't confirm a fix.**  Hunting a single file with `--focus-file` is a fine way to iterate, but it puts every process behind a handful of specs and never produces the cross-file interleavings a full randomized suite does.  On the suite mentioned above, a refactor of a shared test helper passed 20 out of 20 focused runs and then flaked repeatedly in full-suite runs.  For anything that touches shared helpers or fixtures, only a full-suite hunt counts.
- **Check your visual baselines before you start.**  A failing [`b.HaveScreenshot`](#visual-assertions) uses its entire timeout before it fails.  One visual flake in a hunt costs little, but a stale baseline fails every visual spec on every run and turns a hunt of minutes into hours.  A single run of the suite will tell you if a baseline is stale.

#### When to hunt

A hunt takes 60 times as long as your suite, so it's not something to run on every change - the normal gate is still a single `ginkgo -p`.  Hunt before you call a flake fixed, after you change shared test helpers or fixtures, and at the end of a batch of work.  If agents are doing the work, have one of them own the hunts and run them only when nothing else is touching the tree, and send each flake back to the agent whose change introduced it along with the evidence from the report.

### Keeping an Eye on Performance

Every report in a hunt records every spec's duration, so a hunt also hands you 60 timing samples per spec instead of one.  That's enough to see things a single run can't show:

- **Your noise floor.**  On the suite mentioned above, wall clock varied by about 6% from run to run with no code change at all.  A change smaller than your noise floor is noise.
- **Where the time actually goes.**  With good parallel efficiency, wall clock is roughly the summed spec time divided by the number of processes.  So shaving 6 seconds off your specs saves about 1 second of wall clock at `--procs=6`.  Do that division before deleting slow specs to speed things up; the payoff is usually smaller than it looks.
- **Setup costs.**  A `BeforeAll` is charged to whichever spec runs first in its `Ordered` container, so the "slowest spec" might just be paying for its container's setup.  The report's `SpecEvents` let you tell the two apart.
- **Outliers cluster by run.**  When a spec's worst run is many times its median, check which run it was.  On a 60-run hunt of the suite above, the slowest outliers piled up in a handful of runs, one of which held seven where chance would predict fewer than one.  Several unrelated specs spiking in the same run tells you about that run (the machine or the browser stalled) and very little about those specs.

It's also worth **keeping a record.**  At the end of each hunt, append a row to a committed file (say `perf/history.tsv`) with the date, the commit, the Biloba version, the number of processes and runs, the spec count, the median wall clock, and the **per-spec cost**: the sum of each spec's median duration divided by the number of specs.  Commit it along with the change the hunt was checking.

The per-spec cost is the number to watch.  A growing suite gets slower just by growing, and wall clock alone can't tell "we added specs" apart from "every spec got slower".  Per-spec cost can.  And when the wall clock grows by more than the spec count alone would explain, something in the change had an outsized effect.

When you do go looking for the cause of a slowdown, **divide before you blame.**  Take the size of the effect, divide by the cost of a single operation of the thing you suspect, and ask whether that many operations per spec is plausible.  For scale: a round trip to Chrome costs about 0.2ms, a spec in Biloba's own suite sends about a dozen commands to Chrome, and `b.NewTab()` costs about 41ms.  If your explanation needs thousands of operations per spec, it's the wrong explanation - go measure instead.

The [`biloba-go:flake-hunt`](#claude-code-skills) skill has scripts for all of this: the failure report, a timing summary, and the performance record.

{% endraw  %}
