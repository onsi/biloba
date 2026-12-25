package engine_test

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba/engine"
)

var _ = Describe("focus and blur events in full Chrome", func() {
	// Full headless Chrome only sends a page focus events while it takes the page to have the system
	// focus, which no headless window does: without focus emulation the handlers silently never run.
	eventsOn := func(ctx SpecContext, session *engine.Session) any {
		GinkgoHelper()
		log, err := session.Evaluate(ctx, `(() => {
			let log = [], input = document.body.appendChild(document.createElement("input"))
			input.onfocus = () => log.push("focus")
			input.onblur = () => log.push("blur")
			input.focus()
			input.blur()
			return log
		})()`)
		Expect(err).NotTo(HaveOccurred())
		return log
	}

	It("fire on a session's own tab, a new tab, a tab the page opens, and after Prepare", func(ctx SpecContext) {
		if engine.LocateFullChrome("") == "" {
			Skip("no full Chrome on this machine")
		}
		chrome, err := engine.StartBrowser(ctx, engine.BrowserConfig{Mode: engine.ChromeModeHeadless})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(chrome.Close)
		session, err := chrome.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		fired := Equal([]any{"focus", "blur"})

		Expect(session.Navigate(ctx, server.URL)).To(Succeed())
		Expect(eventsOn(ctx, session)).To(fired, "the session's own tab")

		tab, err := session.NewTab(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(tab.Navigate(ctx, server.URL)).To(Succeed())
		Expect(eventsOn(ctx, tab)).To(fired, "a new tab")

		_, err = session.Evaluate(ctx, `void window.open("/popup", "_blank")`)
		Expect(err).NotTo(HaveOccurred())
		popup, err := session.WaitForTab(ctx, engine.TabQuery{SpawnedOnly: true, URL: &engine.Expectation{Kind: engine.ExpectSuffix, Expected: "/popup"}}, engine.PollPolicy{Timeout: 5 * time.Second})
		Expect(err).NotTo(HaveOccurred())
		Expect(session.Activate(ctx)).To(Succeed()) // a tab the page opens has the focus until another takes it
		Expect(eventsOn(ctx, popup)).To(fired, "a tab the page opened")

		Expect(session.Prepare(ctx)).To(Succeed())
		Expect(session.Navigate(ctx, server.URL)).To(Succeed())
		Expect(eventsOn(ctx, session)).To(fired, "the session's own tab after Prepare")
	})
})
