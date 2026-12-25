package biloba_test

import (
	"fmt"
	"net/url"
	"sync"
	"time"

	"github.com/onsi/biloba"
	"github.com/onsi/biloba/internal/chrometest"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ConnectToChrome", func() {
	It("finds the browser's endpoint itself when handed only its debugging address", func() {
		endpoint, err := url.Parse(b.ChromeConnection.WebSocketURL)
		Ω(err).ShouldNot(HaveOccurred())
		connection := b.ChromeConnection
		connection.WebSocketURL = "http://" + endpoint.Host + "/"

		tab := biloba.ConnectToChrome(gt, biloba.BilobaConfigWithChromeConnection(connection))
		Ω(tab).ShouldNot(BeNil())
		tab.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(tab.Exist())
	})
})

// silentChrome is a stand-in for Chrome that never prints a DevTools line and leaves a child behind.
func silentChrome() chrometest.StandIn {
	GinkgoHelper()
	chrome, err := chrometest.Silent(GinkgoT().TempDir(), GinkgoT().Setenv, "")
	Ω(err).ShouldNot(HaveOccurred())
	return chrome
}

// exitingChrome is a stand-in for Chrome that records how it was launched and exits, so a launch fails
// at once.
func exitingChrome() chrometest.StandIn {
	GinkgoHelper()
	chrome, err := chrometest.Exiting(GinkgoT().TempDir(), GinkgoT().Setenv)
	Ω(err).ShouldNot(HaveOccurred())
	return chrome
}

// wrapperChrome is a wrapper that runs the Chrome at real.
func wrapperChrome(real string) chrometest.StandIn {
	GinkgoHelper()
	chrome, err := chrometest.Wrapping(GinkgoT().TempDir(), GinkgoT().Setenv, real)
	Ω(err).ShouldNot(HaveOccurred())
	return chrome
}

// processesNaming lists the running processes whose command line names path.
func processesNaming(path string) []string {
	GinkgoHelper()
	matches, err := chrometest.ProcessesNaming(path)
	Ω(err).ShouldNot(HaveOccurred())
	return matches
}

// cleanupHoldingT keeps the cleanups registered through it, for the spec to run when it chooses.
type cleanupHoldingT struct {
	*bilobaT
	lock     sync.Mutex
	cleanups []func()
}

func (t *cleanupHoldingT) DeferCleanup(args ...any) {
	t.lock.Lock()
	defer t.lock.Unlock()
	switch cleanup := args[0].(type) {
	case func():
		t.cleanups = append(t.cleanups, cleanup)
	case func() error:
		t.cleanups = append(t.cleanups, func() { _ = cleanup() })
	default:
		Fail(fmt.Sprintf("unexpected cleanup %T", args[0]))
	}
}

// runCleanups runs the cleanups registered so far, newest first, as Ginkgo does.
func (t *cleanupHoldingT) runCleanups() {
	t.lock.Lock()
	cleanups := t.cleanups
	t.cleanups = nil
	t.lock.Unlock()
	for i := len(cleanups) - 1; i >= 0; i-- {
		cleanups[i]()
	}
}

var _ = Describe("SpinUpChrome", Label("no-browser"), func() {
	It("retries once when Chrome prints no DevTools line, then fails and kills what is left", func() {
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(time.Second))
		chrome := silentChrome()

		// Its own bilobaT, so nothing this launch does can reach the suite's shared gt.
		spinUpT := newBilobaT(GinkgoT())
		connection := biloba.SpinUpChrome(spinUpT, biloba.HeadlessShellPath(chrome.Path))

		Ω(connection.WebSocketURL).Should(BeEmpty())
		Ω(spinUpT.failures).Should(ConsistOf(SatisfyAll(
			ContainSubstring("failed to spin up chrome"),
			ContainSubstring("two attempts, each with a fresh profile"),
			ContainSubstring("websocket url timeout reached after 1s"),
		)))
		Ω(chrome.Profiles()).Should(HaveLen(2))
		for _, profile := range chrome.Profiles() {
			Ω(processesNaming(profile)).Should(BeEmpty())
			Ω(profile).ShouldNot(BeADirectory())
		}
	})

	It("registers its cleanup before Chrome starts, so an interrupt during spin-up leaves no Chrome behind", func() {
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(20 * time.Second))
		chrome := silentChrome()
		DeferCleanup(func() {
			for _, profile := range chrome.Profiles() {
				chrometest.KillNaming(profile)
			}
		})

		spinUpT := &cleanupHoldingT{bilobaT: newBilobaT(GinkgoT())}
		spunUp := make(chan biloba.ChromeConnection, 1)
		go func() {
			defer GinkgoRecover()
			spunUp <- biloba.SpinUpChrome(spinUpT, biloba.HeadlessShellPath(chrome.Path))
		}()
		Eventually(chrome.Profiles).WithTimeout(10 * time.Second).Should(HaveLen(1))
		profile := chrome.Profiles()[0]
		Eventually(processesNaming).WithArguments(profile).WithTimeout(10 * time.Second).Should(ContainElement(ContainSubstring(chrometest.SilentChild)))
		Ω(spunUp).ShouldNot(Receive(), "Chrome printed no DevTools line, so SpinUpChrome is still waiting")

		// An interrupt abandons the node SpinUpChrome is waiting in and runs the cleanups it registered.
		spinUpT.runCleanups()

		Ω(processesNaming(profile)).Should(BeEmpty())
		Ω(profile).ShouldNot(BeADirectory())
		var connection biloba.ChromeConnection
		Eventually(spunUp).Should(Receive(&connection))
		Ω(connection.WebSocketURL).Should(BeEmpty())
		Ω(spinUpT.failures).Should(BeEmpty(), "Ginkgo has moved on from the abandoned node, so SpinUpChrome reports nothing to it")
		Ω(chrome.Profiles()).Should(HaveLen(1), "the launch is not retried")
	})
})
