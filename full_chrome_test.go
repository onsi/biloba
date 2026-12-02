package biloba_test

import (
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Finding a full Chrome for HighFidelityHeadless", Label("no-browser"), func() {
	// writeRecordingChrome writes a stand-in Chrome that records that it ran and exits without
	// printing a DevTools line, so a launch fails fast and the spec learns which binary it tried.
	writeRecordingChrome := func(dir, name string) (script, record string) {
		GinkgoHelper()
		script = filepath.Join(dir, name)
		record = filepath.Join(dir, name+".ran")
		Ω(os.WriteFile(script, []byte("#!/bin/sh\necho ran >> '"+record+"'\nexit 1\n"), 0o755)).Should(Succeed())
		return script, record
	}

	BeforeEach(func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("the stand-in Chrome is a shell script")
		}
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(time.Second))
	})

	It("launches the binary BILOBA_CHROME names", func() {
		dir := GinkgoT().TempDir()
		script, record := writeRecordingChrome(dir, "env-chrome")
		GinkgoT().Setenv("BILOBA_CHROME", script)

		spinUpT := newBilobaT(GinkgoT())
		connection := biloba.SpinUpChrome(spinUpT, biloba.HighFidelityHeadless())

		Ω(connection.WebSocketURL).Should(BeEmpty())
		Ω(spinUpT.failures).Should(ConsistOf(ContainSubstring("failed to spin up chrome")))
		Ω(record).Should(BeARegularFile(), "Biloba launched something other than BILOBA_CHROME's binary")
	})

	It("lets a chromedp.ExecPath passed to ChromeFlags win over BILOBA_CHROME", func() {
		dir := GinkgoT().TempDir()
		envScript, envRecord := writeRecordingChrome(dir, "env-chrome")
		flagScript, flagRecord := writeRecordingChrome(dir, "flag-chrome")
		GinkgoT().Setenv("BILOBA_CHROME", envScript)

		spinUpT := newBilobaT(GinkgoT())
		biloba.SpinUpChrome(spinUpT, biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.ExecPath(flagScript)))

		Ω(flagRecord).Should(BeARegularFile())
		Ω(envRecord).ShouldNot(BeAnExistingFile())
	})

	It("hints at BILOBA_CHROME when none is found, leaving the launch to chromedp's search or ChromeFlags' ExecPath", func() {
		DeferCleanup(biloba.SetLocateFullChromeForTest(func(string) string { return "" }))
		script, record := writeRecordingChrome(GinkgoT().TempDir(), "flag-chrome")

		spinUpT := newBilobaT(GinkgoT())
		biloba.SpinUpChrome(spinUpT, biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.ExecPath(script)))

		// ChromeFlags' ExecPath stands in for chromedp's own search, which would otherwise launch a real Chrome
		Ω(record).Should(BeARegularFile())
		Ω(spinUpT.failures).Should(ConsistOf(ContainSubstring("failed to spin up chrome")))
		Ω(string(spinUpT.buffer.Contents())).Should(SatisfyAll(
			ContainSubstring("BILOBA_CHROME=/path/to/chrome"),
			ContainSubstring("unless ChromeFlags names a binary"),
		))
	})
})
