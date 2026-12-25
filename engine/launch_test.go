package engine_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/chromedp/chromedp"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba/engine"
	"github.com/onsi/biloba/internal/chrometest"
)

// silentChrome is a stand-in for Chrome that never prints a DevTools line and leaves a child behind.
// When real is not empty, every launch after the first runs it instead.
func silentChrome(real string) chrometest.StandIn {
	GinkgoHelper()
	chrome, err := chrometest.Silent(GinkgoT().TempDir(), GinkgoT().Setenv, real)
	Expect(err).NotTo(HaveOccurred())
	return chrome
}

// exitingChrome is a stand-in for Chrome that records how it was launched and exits, so a launch fails
// at once.
func exitingChrome() chrometest.StandIn {
	GinkgoHelper()
	chrome, err := chrometest.Exiting(GinkgoT().TempDir(), GinkgoT().Setenv)
	Expect(err).NotTo(HaveOccurred())
	return chrome
}

// wrapperChrome is a wrapper that runs the Chrome at real.
func wrapperChrome(real string) chrometest.StandIn {
	GinkgoHelper()
	chrome, err := chrometest.Wrapping(GinkgoT().TempDir(), GinkgoT().Setenv, real)
	Expect(err).NotTo(HaveOccurred())
	return chrome
}

// processesNaming lists the running processes whose command line names path.
func processesNaming(path string) []string {
	GinkgoHelper()
	matches, err := chrometest.ProcessesNaming(path)
	Expect(err).NotTo(HaveOccurred())
	return matches
}

var _ = Describe("launching Chrome", func() {
	It("retries once with a fresh profile when Chrome prints no DevTools line, then fails and kills what is left", func(ctx SpecContext) {
		DeferCleanup(engine.SetLaunchAttemptTimeoutForTest(time.Second))
		chrome := silentChrome("")

		started := time.Now()
		browser, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chrome.Path})

		Expect(browser).To(BeNil())
		var engineErr *engine.Error
		Expect(errors.As(err, &engineErr)).To(BeTrue())
		Expect(engineErr.Code).To(Equal(engine.CodeBrowserStart))
		Expect(engineErr.Message).To(And(
			ContainSubstring("two attempts, each with a fresh profile"),
			ContainSubstring("websocket url timeout reached after 1s"),
		))
		Expect(time.Since(started)).To(BeNumerically("<", 10*time.Second))

		profiles := chrome.Profiles()
		Expect(profiles).To(HaveLen(2))
		Expect(profiles[0]).NotTo(Equal(profiles[1]))
		for _, profile := range profiles {
			Expect(filepath.Base(profile)).To(HavePrefix("biloba-engine-profile-"))
			Expect(processesNaming(profile)).To(BeEmpty(), "a process still names %s", profile)
			Expect(profile).NotTo(BeADirectory())
		}
	})

	It("starts Chrome on the second attempt when the first prints no DevTools line", func(ctx SpecContext) {
		DeferCleanup(engine.SetLaunchAttemptTimeoutForTest(5 * time.Second))
		chrome := silentChrome(chromePath())

		browser, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chrome.Path})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(browser.Close)
		session, err := browser.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		value, err := session.Evaluate(ctx, "1 + 1")
		Expect(err).NotTo(HaveOccurred())
		Expect(fmt.Sprint(value)).To(Equal("2"))

		profiles := chrome.Profiles()
		Expect(profiles).To(HaveLen(2))
		Expect(processesNaming(profiles[0])).To(BeEmpty(), "the failed attempt left a process behind")
		Expect(profiles[0]).NotTo(BeADirectory())
		Expect(profiles[1]).To(BeADirectory())
	})

	It("hands Track each attempt's kill before Chrome starts, and the kill ends a launch still waiting for the DevTools line", func() {
		chrome := silentChrome("")
		kills := make(chan func(), 2)
		launched := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			_, err := engine.LaunchChrome(context.Background(), engine.LaunchOptions{
				ProfilePrefix:  "biloba-engine-profile-",
				Allocator:      append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chrome.Path)),
				AttemptTimeout: 20 * time.Second,
				Start:          engine.PingContext,
				Track:          func(kill func()) { kills <- kill },
			})
			launched <- err
		}()
		var kill func()
		Eventually(kills).Should(Receive(&kill))
		Eventually(chrome.Profiles).WithTimeout(10 * time.Second).Should(HaveLen(1))
		profile := chrome.Profiles()[0]
		DeferCleanup(func() { chrometest.KillNaming(profile) })
		Eventually(processesNaming).WithArguments(profile).WithTimeout(10 * time.Second).Should(ContainElement(ContainSubstring(chrometest.SilentChild)))
		Expect(launched).NotTo(Receive())

		kill()

		Expect(processesNaming(profile)).To(BeEmpty())
		Expect(profile).NotTo(BeADirectory())
		Eventually(launched).Should(Receive(HaveOccurred()))
		Expect(kills).NotTo(Receive(), "the launch is not retried")
		kill() // a second call does nothing
	})

	It("ends a launch whose context is cancelled while Chrome prints no DevTools line, and kills what is left", func() {
		DeferCleanup(engine.SetLaunchAttemptTimeoutForTest(20 * time.Second))
		chrome := silentChrome("")
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		started := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			_, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chrome.Path})
			started <- err
		}()
		Eventually(chrome.Profiles).WithTimeout(10 * time.Second).Should(HaveLen(1))
		profile := chrome.Profiles()[0]
		DeferCleanup(func() { chrometest.KillNaming(profile) })
		Eventually(processesNaming).WithArguments(profile).WithTimeout(10 * time.Second).Should(ContainElement(ContainSubstring(chrometest.SilentChild)))

		cancel()

		Eventually(started, 5*time.Second).Should(Receive(HaveOccurred()))
		Expect(processesNaming(profile)).To(BeEmpty())
		Expect(profile).NotTo(BeADirectory())
		Expect(chrome.Profiles()).To(HaveLen(1), "the launch is not retried")
	})

	It("leaves no process and no profile behind once Chrome is cancelled", func() {
		launched, err := engine.LaunchChrome(context.Background(), engine.LaunchOptions{
			ProfilePrefix: "biloba-engine-profile-",
			Allocator:     append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(chromePath())),
			Start:         engine.PingContext,
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(launched.Cancel)
		Expect(launched.Profile).To(BeADirectory())
		Expect(processesNaming(launched.Profile)).NotTo(BeEmpty())

		launched.Cancel()

		Expect(launched.Profile).NotTo(BeADirectory())
		Expect(processesNaming(launched.Profile)).To(BeEmpty())
	})

	It("does not retry a launch that fails for another reason", func(ctx SpecContext) {
		chrome := exitingChrome()

		_, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chrome.Path})

		var engineErr *engine.Error
		Expect(errors.As(err, &engineErr)).To(BeTrue())
		Expect(engineErr.Code).To(Equal(engine.CodeBrowserStart))
		Expect(engineErr.Message).NotTo(ContainSubstring("attempts"))
		Expect(chrome.Profiles()).To(HaveLen(1))
	})
})
