package biloba_test

import (
	"path/filepath"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Finding a full Chrome for HighFidelityHeadless", Label("no-browser"), func() {
	BeforeEach(func() {
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(time.Second))
	})

	It("launches the binary BILOBA_CHROME names", func() {
		chrome := exitingChrome()
		GinkgoT().Setenv("BILOBA_CHROME", chrome.Path)

		spinUpT := newBilobaT(GinkgoT())
		connection := biloba.SpinUpChrome(spinUpT, biloba.HighFidelityHeadless())

		Ω(connection.WebSocketURL).Should(BeEmpty())
		Ω(spinUpT.failures).Should(ConsistOf(ContainSubstring("failed to spin up chrome")))
		Ω(chrome.Launches()).Should(HaveLen(1), "Biloba launched something other than BILOBA_CHROME's binary")
	})

	It("lets a chromedp.ExecPath passed to ChromeFlags win over BILOBA_CHROME", func() {
		flagChrome := exitingChrome()
		envChrome := filepath.Join(GinkgoT().TempDir(), "env-"+filepath.Base(flagChrome.Path))
		Ω(flagChrome.CopyTo(envChrome)).Should(Succeed())
		GinkgoT().Setenv("BILOBA_CHROME", envChrome)

		spinUpT := newBilobaT(GinkgoT())
		biloba.SpinUpChrome(spinUpT, biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.ExecPath(flagChrome.Path)))

		Ω(flagChrome.Launches()).Should(ConsistOf(HaveField("Path", flagChrome.Path)))
	})

	It("hints at BILOBA_CHROME when none is found, leaving the launch to chromedp's search or ChromeFlags' ExecPath", func() {
		DeferCleanup(biloba.SetLocateFullChromeForTest(func(string) string { return "" }))
		chrome := exitingChrome()

		spinUpT := newBilobaT(GinkgoT())
		biloba.SpinUpChrome(spinUpT, biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.ExecPath(chrome.Path)))

		// ChromeFlags' ExecPath stands in for chromedp's own search, which would otherwise launch a real Chrome
		Ω(chrome.Launches()).Should(HaveLen(1))
		Ω(spinUpT.failures).Should(ConsistOf(ContainSubstring("failed to spin up chrome")))
		Ω(string(spinUpT.buffer.Contents())).Should(SatisfyAll(
			ContainSubstring("BILOBA_CHROME=/path/to/chrome"),
			ContainSubstring("unless ChromeFlags names a binary"),
		))
	})
})
