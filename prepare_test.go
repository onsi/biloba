package biloba_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/runtime"
	"github.com/onsi/biloba"
	"github.com/onsi/biloba/engine"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Prepare resets per-spec state so it does not leak between specs", func() {
	// The root tab is reused across specs within a process, so Prepare() (which runs in the
	// BeforeEach) must reset everything a spec might have touched. These exercise Prepare()
	// directly rather than relying on cross-spec ordering, which -p --randomize-all does not
	// guarantee.

	Describe("a method called where Ginkgo takes no DeferCleanup", func() {
		It("does not register one, which would make Ginkgo exit the process", func() {
			b.Navigate(fixtureServer + "/dom.html")
			Eventually("#hello").Should(b.Exist())
			DeferCleanup(func() {
				// Ginkgo refuses a DeferCleanup from a cleanup node and exits the process, as it does for
				// one from a goroutine still running after an interrupt abandoned its node.
				b.SetUserAgent("biloba-refused-cleanup")
				b.Navigate(fixtureServer + "/dom.html")
				Ω(`navigator.userAgent`).Should(b.EvaluateTo("biloba-refused-cleanup"))
				Ω(gt.failures).Should(BeEmpty())
			})
		})

		It("leaves its cleanup to the next Prepare", func() {
			b.Navigate(fixtureServer + "/dom.html")
			Eventually("#hello").Should(b.Exist())
			original := b.Run(`navigator.userAgent`)
			restore := biloba.SetGinkgoTakesCleanupForTest(func() bool { return false })
			b.SetUserAgent("biloba-refused-cleanup")
			restore()
			b.Navigate(fixtureServer + "/dom.html")
			Ω(`navigator.userAgent`).Should(b.EvaluateTo("biloba-refused-cleanup"))

			b.Prepare()
			b.Navigate(fixtureServer + "/dom.html")
			Ω(`navigator.userAgent`).Should(b.EvaluateTo(original), "Prepare does not reset the user agent itself")
		})
	})

	Describe("a method called in a cleanup node", Ordered, func() {
		var originalAgent string
		var originalWidth, originalHeight int

		BeforeAll(func() {
			originalAgent = b.Run(`navigator.userAgent`).(string)
			originalWidth, originalHeight = b.WindowSize()
		})

		It("changes the user agent and window size in the spec and again in a cleanup", func() {
			b.SetUserAgent("ua-from-spec")
			b.SetWindowSize(800, 600)
			DeferCleanup(func() {
				b.SetUserAgent("ua-from-cleanup")
				b.SetWindowSize(400, 300)
			})
		})

		It("starts the next spec from where the first one started", func() {
			b.Prepare()
			Ω(`navigator.userAgent`).Should(b.EvaluateTo(originalAgent))
			width, height := b.WindowSize()
			Ω([]int{width, height}).Should(Equal([]int{originalWidth, originalHeight}))
		})
	})

	It("runs every queued cleanup before it reports the first failure", func() {
		b.Navigate(fixtureServer + "/dom.html")
		var ran []string
		for _, name := range []string{"oldest", "middle", "newest"} {
			biloba.QueueCleanupForTest(b, func() {
				ran = append(ran, name)
				if name != "oldest" {
					panic(name + " failed")
				}
			})
		}
		Ω(b.Prepare).Should(PanicWith("newest failed"))
		Ω(ran).Should(Equal([]string{"newest", "middle", "oldest"}))
		Ω(`location.href`).Should(b.EvaluateTo("about:blank"), "Prepare's own reset still ran")
	})

	It("runs the cleanups still queued when ConnectToChrome's own cleanup runs, as at the end of the suite", func() {
		ran := false
		DeferCleanup(func() { Ω(ran).Should(BeTrue()) })
		tab := biloba.ConnectToChrome(gt, biloba.BilobaConfigWithChromeConnection(b.ChromeConnection))
		biloba.QueueCleanupForTest(tab, func() { ran = true })
	})

	It("clears cookies, localStorage, and sessionStorage", func() {
		// Cookies and web storage live on the browser context / origin and survive an about:blank
		// navigation, so Prepare() must clear them explicitly.
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())

		b.SetCookie(biloba.Cookie{Name: "spec_cookie", Value: "v"})
		b.LocalStorage().Set("spec_ls", "v")
		b.SessionStorage().Set("spec_ss", "v")

		Expect(b).To(b.HaveCookie("spec_cookie"))
		Expect(b).To(b.HaveLocalStorageItem("spec_ls"))
		Expect(b).To(b.HaveSessionStorageItem("spec_ss"))

		b.Prepare()
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())

		Expect(b).To(b.HaveNumCookies(0))
		Expect(b).To(b.HaveNumLocalStorageItems(0))
		Expect(b).To(b.HaveNumSessionStorageItems(0))
	})

	It("drops what the previous spec's page raises after Prepare navigates it away", func() {
		b.Navigate(fixtureServer + "/stragglers.html")
		Eventually("#hello").Should(b.Exist())

		// Watch the raw CDP events.  This listener is registered after Biloba's, and a target's
		// listeners run in order (engine.ListenTarget), so once it has seen an event Biloba has already
		// handled it.
		var watching atomic.Bool
		watching.Store(true)
		DeferCleanup(func() { watching.Store(false) })
		var hangID, stragglerID atomic.Value
		seen := make(chan string, 20)
		Expect(engine.ListenTarget(b.Context, func(ev any) {
			if !watching.Load() {
				return
			}
			switch ev := ev.(type) {
			case *network.EventRequestWillBeSent:
				if strings.HasSuffix(ev.Request.URL, "/hang") {
					hangID.Store(ev.RequestID)
				}
				if strings.HasSuffix(ev.Request.URL, "/api/straggler") {
					stragglerID.Store(ev.RequestID)
					seen <- "request"
				}
			case *network.EventLoadingFinished, *network.EventLoadingFailed:
				var id network.RequestID
				if finished, ok := ev.(*network.EventLoadingFinished); ok {
					id = finished.RequestID
				} else {
					id = ev.(*network.EventLoadingFailed).RequestID
				}
				if hang, ok := hangID.Load().(network.RequestID); ok && hang == id {
					seen <- "hang ended"
				}
				if straggler, ok := stragglerID.Load().(network.RequestID); ok && straggler == id {
					seen <- "straggler ended"
				}
			case *runtime.EventConsoleAPICalled:
				seen <- "console"
			case *runtime.EventExceptionThrown:
				if ev.ExceptionDetails != nil && ev.ExceptionDetails.Exception != nil && strings.Contains(ev.ExceptionDetails.Exception.Description, "straggler") {
					seen <- "thrown"
				}
			}
		})).To(Succeed())

		// a fetch that never answers stays in flight into Prepare
		b.Run(`window.hang()`)
		Eventually(b).ShouldNot(b.BeNetworkIdle())

		b.Prepare()
		// The page logs, throws, and sends a request as Prepare navigates it away.  Chrome may or may
		// not report the abort of /hang (it sends that event from a renderer task that usually lands
		// just before the about:blank commit, and under load the commit wins), and it never reports
		// the requests the navigation itself cancels.  So the wait is on what the page does, not on
		// how its requests end.  An abort Chrome did report was delivered before Prepare returned, so
		// nothing can arrive later.
		var events []string
		Eventually(func() []string {
			for {
				select {
				case event := <-seen:
					events = append(events, event)
				default:
					return events
				}
			}
		}).Should(ContainElements("console", "thrown", "request"))

		Ω(b.AllPageErrors()).Should(BeEmpty())
		Ω(b.AllConsoleMessages()).Should(BeEmpty())
		Ω(b.AllRequests()).Should(BeEmpty())
		Ω(b).Should(b.BeNetworkIdle())
		Ω(b.SafeAllTabConsoleErrorsForTest()).Should(BeEmpty())
		Ω(string(gt.buffer.Contents())).ShouldNot(ContainSubstring("straggler"))

		// and the next page's own events still count
		b.Navigate(fixtureServer + "/page-errors.html")
		Eventually("#hello").Should(b.Exist())
		Eventually(b.AllPageErrors).Should(HaveLen(2))
		Eventually(b.AllRequests).ShouldNot(BeEmpty())
	})

	It("closes tabs opened during the spec", func() {
		b.NewTab()
		b.NewTab()
		Expect(len(b.AllTabs())).To(BeNumerically(">", 1))

		b.Prepare()
		Expect(b.AllTabs()).To(HaveLen(1)) // only the reusable root tab remains
	})

	It("clears the recorded dialogs list", func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
		b.Run("alert('between-spec dialog')") // recorded and auto-handled
		Eventually(b.Dialogs).ShouldNot(BeEmpty())

		b.Prepare()
		Expect(b.Dialogs()).To(BeEmpty())
	})

	It("does not attribute the outgoing page's beforeunload to the next spec", func() {
		// Prepare ends by navigating to about:blank, which unloads the page the previous spec left
		// behind - and dialogs.html registers a beforeunload handler.  That dialog is raised after the
		// state reset, so it used to land in the next spec's Dialogs() and print "you should add an
		// explicit dialog handler" against a spec that never opened a dialog.  That is what flaked
		// DialogHandling's `Ω(gt.buffer).ShouldNot(gbytes.Say("unhandled dialog"))` whenever
		// --randomize-all happened to schedule a dialogs.html spec immediately before it.
		b.Navigate(fixtureServer + "/dialogs.html")
		Eventually("#status").Should(b.HaveInnerText("Green Alert!"))
		gt.reset()

		b.Prepare()

		Expect(b.Dialogs()).To(BeEmpty())
		Expect(string(gt.buffer.Contents())).NotTo(ContainSubstring("unhandled dialog"))
	})

	It("resets dialog handlers", func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
		// register a handler that would ACCEPT confirms (the default is to cancel)
		b.HandleConfirmDialogs().WithResponse(true)

		b.Prepare()
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())

		// with the handler reset, the confirm falls back to the default (cancel) and returns false;
		// if the handler had leaked across Prepare it would have returned true
		var accepted bool
		b.Run("confirm('proceed?')", &accepted)
		Expect(accepted).To(BeFalse())
	})

	It("clears tracked downloads", func() {
		b.Navigate(fixtureServer + "/downloads.html")
		Eventually("#download").Should(b.Exist())
		b.Click("#download")
		Eventually(b.AllCompleteDownloads).Should(HaveLen(1))

		b.Prepare()
		Expect(b.AllDownloads()).To(BeEmpty())
	})

	It("clears observed network requests", func() {
		b.Navigate(fixtureServer + "/network.html")
		Eventually("#hello").Should(b.Exist())
		b.Click("#fetch-users")
		Eventually(b).Should(b.HaveMadeRequest(ContainSubstring("/api/users")))

		b.Prepare()
		Expect(b.AllRequests()).To(BeEmpty())
	})

	It("clears request stubs and disables interception", func() {
		b.Navigate(fixtureServer + "/network.html")
		Eventually("#hello").Should(b.Exist())
		b.StubRequest(ContainSubstring("/api/users"), biloba.StubResponse{Body: `{"stubbed": true}`})
		b.Click("#fetch-users")
		Eventually("#result").Should(b.HaveInnerText(ContainSubstring("stubbed")))

		b.Prepare()
		b.Navigate(fixtureServer + "/network.html")
		Eventually("#hello").Should(b.Exist())

		// with the stub cleared, the request now reaches the real echoing backend
		b.Click("#fetch-users")
		Eventually("#result").Should(b.HaveInnerText(ContainSubstring("/api/users")))
		Expect("#result").NotTo(b.HaveInnerText(ContainSubstring("stubbed")))
	})
})

var _ = Describe("biloba.js is not re-sent after a navigation", func() {
	// Chrome runs biloba.js at the start of every document (installBilobaOnEveryDocument), so a
	// navigation must not make the next query send the whole script again.  The first query on a tab
	// does send it once, for the document that was open before the registration; these start after it.
	It("on the root tab, after Prepare", func() {
		b.Navigate(fixtureServer + "/dom.html")
		Expect(b.HasElement("#hello")).To(BeTrue())

		b.Prepare()
		before := biloba.BilobaReloadsForTest()

		b.Navigate(fixtureServer + "/dom.html")
		Expect(b.HasElement("#hello")).To(BeTrue())
		b.Navigate(fixtureServer + "/dom.html")
		Expect(b.HasElement("#hello")).To(BeTrue())

		Expect(biloba.BilobaReloadsForTest()).To(Equal(before))
	})

	It("only when Chrome took the registration: otherwise each navigation costs a re-send", func() {
		restore := biloba.SetBilobaRegistrationForTest(func(context.Context, string) error { return errors.New("registration refused") })
		tab := b.NewTab()
		restore()
		tab.Navigate(fixtureServer + "/dom.html")
		Expect(tab.HasElement("#hello")).To(BeTrue())
		before := biloba.BilobaReloadsForTest()

		tab.Navigate(fixtureServer + "/dom.html")
		Expect(tab.HasElement("#hello")).To(BeTrue())
		tab.Navigate(fixtureServer + "/dom.html")
		Expect(tab.HasElement("#hello")).To(BeTrue())

		Expect(biloba.BilobaReloadsForTest()).To(Equal(before + 2))
	})

	It("on a new tab", func() {
		tab := b.NewTab()
		tab.Navigate(fixtureServer + "/dom.html")
		Expect(tab.HasElement("#hello")).To(BeTrue())
		before := biloba.BilobaReloadsForTest()

		tab.Navigate(fixtureServer + "/dom.html")
		Expect(tab.HasElement("#hello")).To(BeTrue())

		Expect(biloba.BilobaReloadsForTest()).To(Equal(before))
	})
})
