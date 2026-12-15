package biloba_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba"
	"github.com/onsi/biloba/engine"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
)

const swiftShaderFlag = "--" + engine.UnsafeSwiftShaderFlag

var _ = Describe("SpinUpChrome and --enable-unsafe-swiftshader", Label("no-browser"), func() {
	// launchedArguments launches a stand-in Chrome that records the arguments it was started with and
	// exits, so the launch fails fast and the spec reads what SpinUpChrome passed.
	launchedArguments := func(options ...biloba.SpinUpOption) []string {
		GinkgoHelper()
		dir := GinkgoT().TempDir()
		record := filepath.Join(dir, "arguments")
		script := filepath.Join(dir, "recording-chrome")
		Ω(os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> '"+record+"'\nexit 1\n"), 0o755)).Should(Succeed())
		GinkgoT().Setenv("BILOBA_CHROME", script)
		options = append(options, biloba.HeadlessShellPath(script))
		biloba.SpinUpChrome(newBilobaT(GinkgoT()), options...)
		contents, err := os.ReadFile(record)
		Ω(err).ShouldNot(HaveOccurred())
		return strings.Fields(string(contents))
	}

	var optOut = chromedp.Flag(engine.UnsafeSwiftShaderFlag, false)

	BeforeEach(func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("the stand-in Chrome is a shell script")
		}
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(time.Second))
		GinkgoT().Setenv("BILOBA_INTERACTIVE", "")
	})

	It("passes the flag to chrome-headless-shell by default", func() {
		Ω(launchedArguments()).Should(ContainElement(swiftShaderFlag))
	})

	It("passes the flag to full headless Chrome by default", func() {
		Ω(launchedArguments(biloba.HighFidelityHeadless())).Should(ContainElement(swiftShaderFlag))
	})

	It("does not pass the flag to a headful, interactive Chrome", func() {
		GinkgoT().Setenv("BILOBA_INTERACTIVE", "true")
		Ω(launchedArguments()).ShouldNot(ContainElement(swiftShaderFlag))
	})

	It("is turned off by ChromeFlags(chromedp.Flag(\"enable-unsafe-swiftshader\", false)), with no other option", func() {
		Ω(launchedArguments(biloba.ChromeFlags(optOut))).ShouldNot(ContainElement(swiftShaderFlag))
	})

	It("is turned off the same way under HighFidelityHeadless", func() {
		Ω(launchedArguments(biloba.HighFidelityHeadless(), biloba.ChromeFlags(optOut))).ShouldNot(ContainElement(swiftShaderFlag))
	})

	It("lets the caller's other flags through alongside it", func() {
		Ω(launchedArguments(biloba.ChromeFlags(chromedp.Flag("lang", "es")))).Should(And(ContainElement(swiftShaderFlag), ContainElement("--lang=es")))
	})
})

// isolatedProcessT keeps a second SpinUpChrome's connection file off the suite's own, which is named
// for the Ginkgo process and which a cleanup would otherwise delete out from under later specs.
type isolatedProcessT struct{ *bilobaT }

func (isolatedProcessT) ParallelProcess() int { return 1000 + GinkgoParallelProcess() }

var _ = Describe("WebGL", func() {
	// readWebGL loads the fixture on the given Biloba and reports what the page saw.
	readWebGL := func(tab *biloba.Biloba) (ok bool, renderer string) {
		GinkgoHelper()
		tab.Navigate(fixtureServer + "/webgl.html")
		Eventually("#status").Should(tab.HaveInnerText(ContainSubstring("webgl")))
		tab.Run("window.webglOK", &ok)
		tab.Run("window.webglRenderer", &renderer)
		return ok, renderer
	}

	It("creates a context in the default browser", func() {
		ok, renderer := readWebGL(b)
		Ω(ok).Should(BeTrue(), "the page could not create a WebGL context")
		Ω(renderer).ShouldNot(BeEmpty())
	})

	Describe("in a Chrome launched with the flag turned off", Ordered, func() {
		var spinUpT *bilobaT
		var tab *biloba.Biloba
		var major int

		BeforeAll(func() {
			spinUpT = newBilobaT(GinkgoT())
			options := []biloba.SpinUpOption{biloba.AutoInstallHeadlessShell()}
			if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
				options = []biloba.SpinUpOption{biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.NoSandbox)}
			}
			options = append(options, biloba.ChromeFlags(chromedp.Flag(engine.UnsafeSwiftShaderFlag, false)))
			connection := biloba.SpinUpChrome(isolatedProcessT{spinUpT}, options...)
			Ω(spinUpT.failures).Should(BeEmpty())

			otherT := newBilobaT(GinkgoT())
			tab = biloba.ConnectToChrome(otherT, biloba.BilobaConfigWithChromeConnection(connection))
			Ω(otherT.failures).Should(BeEmpty())

			product := strings.SplitN(connection.ChromeProduct, "/", 2)
			Ω(product).Should(HaveLen(2), "the connection names the Chrome it launched: %q", connection.ChromeProduct)
			var err error
			major, err = strconv.Atoi(strings.SplitN(product[1], ".", 2)[0])
			Ω(err).ShouldNot(HaveOccurred())
		})

		It("names the Chrome it picked once, with its version and path", func() {
			Ω(spinUpT.buffer).Should(gbytes.Say(`Biloba: using (chrome-headless-shell|full Chrome) \w*Chrome/\d+\.\d+\.\d+\.\d+ \(.+\)\n`))
			Ω(spinUpT.buffer).ShouldNot(gbytes.Say(`Biloba: using `))
		})

		It("has no WebGL context, which is what the flag was for", func() {
			if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
				Skip("full Chrome may have a hardware GPU to fall back on")
			}
			if major < 159 {
				Skip("this Chrome still falls back to SwiftShader without the flag")
			}
			ok, _ := readWebGL(tab)
			Ω(ok).Should(BeFalse())
		})
	})
})
