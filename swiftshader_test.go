package biloba_test

import (
	"context"
	"encoding/json"
	"fmt"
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

// gpuUnused explains a SwiftShader renderer where this Mac's GPU was expected.
const gpuUnused = "Chrome rendered WebGL in SwiftShader where this Mac's GPU was expected: it could not use the GPU, as in a VM or with a blocklisted GPU"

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
			Ω(renderer).ShouldNot(ContainSubstring("SwiftShader"), gpuUnused+" even with ChromeGPU(true)")
		})
	})

	It("renders WebGL in SwiftShader by default in chrome-headless-shell, even with a GPU present", func() {
		if runtime.GOOS != "darwin" {
			Skip("no GPU to leave unused: only macOS is known to have one here")
		}
		if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
			Skip("the high-fidelity lane runs full headless Chrome, which renders on the GPU on macOS without being asked; this spec is about chrome-headless-shell")
		}
		_, renderer := readWebGL(b)
		Ω(renderer).Should(ContainSubstring("SwiftShader"))
	})

	It("renders WebGL on the GPU by default in full headless Chrome on macOS, with no ChromeGPU", func() {
		if runtime.GOOS != "darwin" {
			Skip("full headless Chrome using the GPU unprompted is known only on macOS")
		}
		if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") == "" {
			Skip("this suite runs chrome-headless-shell; set BILOBA_TEST_HIGH_FIDELITY to run full headless Chrome")
		}
		ok, renderer := readWebGL(b)
		Ω(ok).Should(BeTrue(), "the page could not create a WebGL context")
		Ω(renderer).ShouldNot(ContainSubstring("SwiftShader"), gpuUnused+", though ChromeGPU was not asked for")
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
		})

		It("keeps WebGL on the GPU in full headless Chrome on macOS, which does not need the flag", func() {
			if runtime.GOOS != "darwin" || os.Getenv("BILOBA_TEST_HIGH_FIDELITY") == "" {
				Skip("only full headless Chrome on macOS is known to render on the GPU unprompted")
			}
			ok, renderer := readWebGL(tab)
			Ω(ok).Should(BeTrue(), "the page could not create a WebGL context")
			Ω(renderer).ShouldNot(ContainSubstring("SwiftShader"), gpuUnused)
		})

		It("has no WebGL context, which is what the flag was for", func() {
			if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
				Skip("full headless Chrome can render on a hardware GPU instead, as it does on macOS, which keeps WebGL without the flag")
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

		biloba.AnnounceChromeForTest(reporter, "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)", 1, 1)

		Ω(reporter.alwaysShown).Should(Equal([]string{"Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)"}))
		Ω(reporter.buffer.Contents()).Should(BeEmpty())
	})

	DescribeTable("carries how many Chromes the run launched as the entry's value",
		func(instances, procs int, expectedJSON, expectedText string) {
			reporter := newBilobaT(GinkgoT())

			biloba.AnnounceChromeForTest(reporter, "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)", instances, procs)

			Ω(reporter.alwaysShownValues).Should(HaveLen(1))
			value := reporter.alwaysShownValues[0]
			Ω(json.Marshal(value)).Should(MatchJSON(expectedJSON))
			Ω(reporter.alwaysShown).Should(HaveLen(1))
			var expected chromeRunCounts
			Ω(json.Unmarshal([]byte(expectedJSON), &expected)).Should(Succeed())
			Ω(readChromeReportEntry(reporter.alwaysShown[0], value)).Should(Equal(expected))
			stringer, ok := value.(fmt.Stringer)
			Ω(ok).Should(BeTrue(), "Ginkgo shows String() in the console")
			Ω(stringer.String()).Should(Equal(expectedText))
		},
		Entry("one Chrome", Label("no-browser"), 1, 1, `{"instances": 1, "parallelProcesses": 1}`, "1 Chrome instance for 1 parallel process"),
		Entry("one Chrome for a larger run", Label("no-browser"), 1, 4, `{"instances": 1, "parallelProcesses": 4}`, "1 Chrome instance for 4 parallel processes"),
		Entry("several Chromes", Label("no-browser"), 3, 12, `{"instances": 3, "parallelProcesses": 12}`, "3 Chrome instances for 12 parallel processes"),
	)

	It("goes to the GinkgoWriter when the GinkgoT cannot", Label("no-browser"), func() {
		inner := newBilobaT(GinkgoT())

		biloba.AnnounceChromeForTest(plainT{inner}, "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)", 1, 1)

		Ω(inner.alwaysShown).Should(BeEmpty())
		Ω(string(inner.buffer.Contents())).Should(Equal("Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/shell)\n"))
	})

	It("says nothing when the notice names no Chrome", Label("no-browser"), func() {
		reporter := newBilobaT(GinkgoT())

		biloba.AnnounceChromeForTest(reporter, engine.ChromeNotice(engine.ChromeModeHeadlessShell, "", ""), 1, 1)

		Ω(reporter.alwaysShown).Should(BeEmpty())
		Ω(reporter.buffer.Contents()).Should(BeEmpty())
	})

	It("names the executable Chrome is running, not the wrapper it was launched through", func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("the wrapper is a shell script")
		}
		// The Chrome the suite is already running, launched again in the suite's own mode, so
		// nothing is installed.
		running := b.ChromeConnection.ChromePath
		Ω(running).ShouldNot(BeEmpty(), "the suite's connection names the Chrome it runs")
		wrapper := filepath.Join(GinkgoT().TempDir(), "wrapper-chrome")
		Ω(os.WriteFile(wrapper, []byte("#!/bin/sh\nexec '"+running+"' \"$@\"\n"), 0o755)).Should(Succeed())
		options := []biloba.SpinUpOption{biloba.HeadlessShellPath(wrapper)}
		if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
			options = []biloba.SpinUpOption{biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.NoSandbox, chromedp.ExecPath(wrapper))}
		}

		spinUpT := newBilobaT(GinkgoT())
		connection := biloba.SpinUpChrome(isolatedProcessT{spinUpT}, options...)

		Ω(spinUpT.failures).Should(BeEmpty())
		Ω(connection.ChromePath).Should(Equal(running))
		Ω(spinUpT.alwaysShown).Should(ConsistOf(HaveSuffix("(" + running + ")")))
	})
})

var _ = Describe("ConnectToChrome with a connection assembled by hand", func() {
	It("asks Chrome which one it reached, so failures can name it", func() {
		handBuilt := biloba.ChromeConnection{
			WebSocketURL: b.ChromeConnection.WebSocketURL, HighFidelity: b.ChromeConnection.HighFidelity,
			WindowWidth: b.ChromeConnection.WindowWidth, WindowHeight: b.ChromeConnection.WindowHeight,
		}
		hostedT := newBilobaT(GinkgoT())

		tab := biloba.ConnectToChrome(hostedT, biloba.BilobaConfigWithChromeConnection(handBuilt))

		Ω(hostedT.failures).Should(BeEmpty())
		Ω(tab.ChromeConnection.ChromeProduct).Should(Equal(b.ChromeConnection.ChromeProduct))
		Ω(tab.ChromeConnection.ChromePath).Should(Equal(b.ChromeConnection.ChromePath))
		hostedT.onFailure = nil
		tab.Prepare()
		Ω(hostedT.onFailure).ShouldNot(BeEmpty())
		hostedT.onFailure[0](context.Background())
		Ω(hostedT.reportEntries).Should(ContainElement(MatchRegexp(`^Chrome: \w*Chrome/\d+\.\d+\.\d+\.\d+ \(.+\)$`)))
	})

	It("leaves what the connection already says alone", func() {
		told := biloba.ChromeConnection{
			WebSocketURL: b.ChromeConnection.WebSocketURL, HighFidelity: b.ChromeConnection.HighFidelity,
			WindowWidth: b.ChromeConnection.WindowWidth, WindowHeight: b.ChromeConnection.WindowHeight,
			ChromeProduct: "HeadlessChrome/1.2.3.4", ChromePath: "/told/chrome",
		}
		toldT := newBilobaT(GinkgoT())

		tab := biloba.ConnectToChrome(toldT, biloba.BilobaConfigWithChromeConnection(told))

		Ω(toldT.failures).Should(BeEmpty())
		Ω(tab.ChromeConnection.ChromeProduct).Should(Equal("HeadlessChrome/1.2.3.4"))
		Ω(tab.ChromeConnection.ChromePath).Should(Equal("/told/chrome"))
	})
})

// plainT is a GinkgoT that offers nothing beyond biloba.GinkgoTInterface.
type plainT struct{ biloba.GinkgoTInterface }
