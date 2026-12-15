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
)

const swiftShaderFlag = "--" + engine.UnsafeSwiftShaderFlag
const gpuFlag = "--" + engine.GPUFlag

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

	DescribeTable("ChromeSwiftShader",
		func(enabled *bool, headless bool, expected bool) {
			if !headless {
				GinkgoT().Setenv("BILOBA_INTERACTIVE", "true")
			}
			options := []biloba.SpinUpOption{}
			if enabled != nil {
				options = append(options, biloba.ChromeSwiftShader(*enabled))
			}
			if expected {
				Ω(launchedArguments(options...)).Should(ContainElement(swiftShaderFlag))
			} else {
				Ω(launchedArguments(options...)).ShouldNot(ContainElement(swiftShaderFlag))
			}
		},
		Entry("unset keeps the default in chrome-headless-shell", nil, true, true),
		Entry("true passes the flag in chrome-headless-shell", new(true), true, true),
		Entry("false leaves it out of chrome-headless-shell", new(false), true, false),
		Entry("unset leaves it out of headful Chrome", nil, false, false),
		Entry("true passes it to headful Chrome", new(true), false, true),
		Entry("false leaves it out of headful Chrome", new(false), false, false),
	)

	It("is passed or left out under HighFidelityHeadless by ChromeSwiftShader", func() {
		Ω(launchedArguments(biloba.HighFidelityHeadless(), biloba.ChromeSwiftShader(true))).Should(ContainElement(swiftShaderFlag))
		Ω(launchedArguments(biloba.HighFidelityHeadless(), biloba.ChromeSwiftShader(false))).ShouldNot(ContainElement(swiftShaderFlag))
		Ω(launchedArguments(biloba.HighFidelityHeadless())).Should(ContainElement(swiftShaderFlag))
	})

	DescribeTable("ChromeGPU",
		func(enabled *bool, mode string, expected bool) {
			options := []biloba.SpinUpOption{}
			switch mode {
			case "full headless":
				options = append(options, biloba.HighFidelityHeadless())
			case "headful":
				GinkgoT().Setenv("BILOBA_INTERACTIVE", "true")
			}
			if enabled != nil {
				options = append(options, biloba.ChromeGPU(*enabled))
			}
			if expected {
				Ω(launchedArguments(options...)).Should(ContainElement(gpuFlag))
			} else {
				Ω(launchedArguments(options...)).ShouldNot(ContainElement(gpuFlag))
			}
		},
		Entry("is off by default in chrome-headless-shell", nil, "shell", false),
		Entry("is off by default in full headless Chrome", nil, "full headless", false),
		Entry("is off by default in headful Chrome", nil, "headful", false),
		Entry("true passes it to chrome-headless-shell", new(true), "shell", true),
		Entry("true passes it to full headless Chrome", new(true), "full headless", true),
		Entry("false leaves it out of chrome-headless-shell", new(false), "shell", false),
	)

	It("keeps SwiftShader on beside the GPU flag, as the fallback", func() {
		Ω(launchedArguments(biloba.ChromeGPU(true))).Should(And(ContainElement(gpuFlag), ContainElement(swiftShaderFlag)))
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

	Describe("in a Chrome launched with ChromeGPU(true)", Ordered, func() {
		var tab *biloba.Biloba

		BeforeAll(func() {
			if runtime.GOOS != "darwin" {
				Skip("no hardware renderer to assert on: only macOS is known to have a GPU here, and Linux CI runners have none")
			}
			spinUpT := newBilobaT(GinkgoT())
			options := []biloba.SpinUpOption{biloba.AutoInstallHeadlessShell()}
			if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
				options = []biloba.SpinUpOption{biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.NoSandbox)}
			}
			options = append(options, biloba.ChromeGPU(true))
			connection := biloba.SpinUpChrome(isolatedProcessT{spinUpT}, options...)
			Ω(spinUpT.failures).Should(BeEmpty())

			otherT := newBilobaT(GinkgoT())
			tab = biloba.ConnectToChrome(otherT, biloba.BilobaConfigWithChromeConnection(connection))
			Ω(otherT.failures).Should(BeEmpty())
		})

		It("renders WebGL on the GPU, not in SwiftShader", func() {
			ok, renderer := readWebGL(tab)
			Ω(ok).Should(BeTrue(), "the page could not create a WebGL context")
			Ω(renderer).ShouldNot(ContainSubstring("SwiftShader"))
		})
	})

	It("renders WebGL in SwiftShader by default in chrome-headless-shell, even with a GPU present", func() {
		if runtime.GOOS != "darwin" {
			Skip("no GPU to leave unused: only macOS is known to have one here")
		}
		if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
			Skip("full Chrome uses the GPU without being asked")
		}
		_, renderer := readWebGL(b)
		Ω(renderer).Should(ContainSubstring("SwiftShader"))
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

		It("names the Chrome it picked once, as a report entry Ginkgo always shows", func() {
			Ω(spinUpT.alwaysShown).Should(ConsistOf(MatchRegexp(`^Biloba: using (chrome-headless-shell|full Chrome) \w*Chrome/\d+\.\d+\.\d+\.\d+ \(.+\)$`)))
			Ω(spinUpT.alwaysShown[0]).Should(HaveSuffix("(" + tab.ChromeConnection.ChromePath + ")"))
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

var _ = Describe("the notice naming the Chrome", func() {
	It("goes in as a report entry when the GinkgoT can add one", Label("no-browser"), func() {
		reporter := newBilobaT(GinkgoT())

		biloba.AnnounceChromeForTest(reporter, "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)")

		Ω(reporter.alwaysShown).Should(Equal([]string{"Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)"}))
		Ω(reporter.buffer.Contents()).Should(BeEmpty())
	})

	It("goes to the GinkgoWriter when the GinkgoT cannot", Label("no-browser"), func() {
		inner := newBilobaT(GinkgoT())

		biloba.AnnounceChromeForTest(plainT{inner}, "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)")

		Ω(inner.alwaysShown).Should(BeEmpty())
		Ω(string(inner.buffer.Contents())).Should(Equal("Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)\n"))
	})

	It("names the executable Chrome is running, not the wrapper it was launched through", func() {
		realShell, err := biloba.ResolveHeadlessShellForTest(newBilobaT(GinkgoT()), "", true)
		Ω(err).ShouldNot(HaveOccurred())
		wrapper := filepath.Join(GinkgoT().TempDir(), "wrapper-chrome")
		Ω(os.WriteFile(wrapper, []byte("#!/bin/sh\nexec '"+realShell+"' \"$@\"\n"), 0o755)).Should(Succeed())

		spinUpT := newBilobaT(GinkgoT())
		connection := biloba.SpinUpChrome(isolatedProcessT{spinUpT}, biloba.HeadlessShellPath(wrapper))

		Ω(spinUpT.failures).Should(BeEmpty())
		Ω(connection.ChromePath).Should(Equal(realShell))
		Ω(spinUpT.alwaysShown).Should(ConsistOf(HaveSuffix("(" + realShell + ")")))
	})
})

// plainT is a GinkgoT that offers nothing beyond biloba.GinkgoTInterface.
type plainT struct{ biloba.GinkgoTInterface }
