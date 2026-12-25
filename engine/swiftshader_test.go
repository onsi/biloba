package engine_test

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba/engine"
)

var _ = Describe("UnsafeSwiftShaderEnabled", Label("no-browser"), func() {
	boolPtr := func(v bool) *bool { return &v }

	DescribeTable("the default, per mode",
		func(mode engine.ChromeMode, expected bool) {
			Expect(engine.UnsafeSwiftShaderEnabled(mode, nil)).To(Equal(expected))
		},
		Entry("is on for chrome-headless-shell", engine.ChromeModeHeadlessShell, true),
		Entry("is on for full headless Chrome", engine.ChromeModeHeadless, true),
		Entry("is off for headful Chrome, which has a real display and GPU", engine.ChromeModeHeadful, false),
	)

	DescribeTable("an override",
		func(mode engine.ChromeMode, override bool) {
			Expect(engine.UnsafeSwiftShaderEnabled(mode, boolPtr(override))).To(Equal(override))
		},
		Entry("turns it off in chrome-headless-shell", engine.ChromeModeHeadlessShell, false),
		Entry("turns it off in full headless Chrome", engine.ChromeModeHeadless, false),
		Entry("turns it on in headful Chrome", engine.ChromeModeHeadful, true),
		Entry("keeps it on in chrome-headless-shell", engine.ChromeModeHeadlessShell, true),
	)
})

var _ = Describe("GPUEnabled", Label("no-browser"), func() {
	boolPtr := func(v bool) *bool { return &v }

	It("is off unless asked for", func() {
		Expect(engine.GPUEnabled(nil)).To(BeFalse())
		Expect(engine.GPUEnabled(boolPtr(false))).To(BeFalse())
		Expect(engine.GPUEnabled(boolPtr(true))).To(BeTrue())
	})
})

var _ = Describe("DescribeChrome", Label("no-browser"), func() {
	It("names the product and the executable", func() {
		Expect(engine.DescribeChrome("HeadlessChrome/159.0.8154.59", "/cache/chrome-headless-shell")).To(Equal("HeadlessChrome/159.0.8154.59 (/cache/chrome-headless-shell)"))
	})

	It("names whichever of the two is known", func() {
		Expect(engine.DescribeChrome("HeadlessChrome/159.0.8154.59", "")).To(Equal("HeadlessChrome/159.0.8154.59"))
		Expect(engine.DescribeChrome("", "/cache/chrome-headless-shell")).To(Equal("/cache/chrome-headless-shell"))
		Expect(engine.DescribeChrome("", "")).To(BeEmpty())
	})
})

var _ = Describe("ChromeNotice", Label("no-browser"), func() {
	DescribeTable("the line that names the Chrome a client launched",
		func(mode engine.ChromeMode, expected string) {
			Expect(engine.ChromeNotice(mode, "HeadlessChrome/159.0.8154.59", "/opt/chrome")).To(Equal(expected))
		},
		Entry("for chrome-headless-shell", engine.ChromeModeHeadlessShell, "Biloba: using chrome-headless-shell HeadlessChrome/159.0.8154.59 (/opt/chrome)"),
		Entry("for full headless Chrome", engine.ChromeModeHeadless, "Biloba: using full Chrome HeadlessChrome/159.0.8154.59 (/opt/chrome)"),
		Entry("for headful Chrome", engine.ChromeModeHeadful, "Biloba: using full Chrome HeadlessChrome/159.0.8154.59 (/opt/chrome)"),
	)

	It("is empty when neither the product nor the executable is known", func() {
		Expect(engine.ChromeNotice(engine.ChromeModeHeadlessShell, "", "")).To(BeEmpty())
	})
})

var _ = Describe("LaunchMetadata.ReportedExecutable", Label("no-browser"), func() {
	It("is the executable Chrome reports running, else the one it was asked to launch", func() {
		Expect(engine.LaunchMetadata{ExecutablePath: "/opt/wrapper", Executable: "/opt/real"}.ReportedExecutable()).To(Equal("/opt/real"))
		Expect(engine.LaunchMetadata{ExecutablePath: "/opt/wrapper"}.ReportedExecutable()).To(Equal("/opt/wrapper"))
	})
})

var _ = Describe("the browser product", func() {
	It("is read from a browser attached by WebSocket URL, which launched nothing", func(ctx SpecContext) {
		attached, err := engine.StartBrowser(ctx, engine.BrowserConfig{WebSocketURL: browser.WebSocketURL()})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(attached.Close)
		Expect(attached.LaunchMetadata().Attached).To(BeTrue())
		Expect(attached.LaunchMetadata().Product).To(Equal(browser.LaunchMetadata().Product))
		Expect(attached.LaunchMetadata().Executable).To(Equal(browser.LaunchMetadata().Executable))
		Expect(attached.LaunchMetadata().Executable).NotTo(BeEmpty())
	})

	It("names the executable Chrome is running, beside the wrapper it was launched through", func(ctx SpecContext) {
		wrapper := wrapperChrome(chromePath()).Path

		wrapped, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: wrapper})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(wrapped.Close)

		launch := wrapped.LaunchMetadata()
		// The resolved chrome-headless-shell can itself be a wrapper on PATH, so the executable it
		// runs is the one the shared browser, launched from the same path, reports.
		running := browser.LaunchMetadata().Executable
		Expect(running).NotTo(BeEmpty())
		Expect(launch.ExecutablePath).To(Equal(wrapper))
		Expect(launch.Executable).To(Equal(running))
		Expect(launch.ReportedExecutable()).To(Equal(running))
	})
})

var _ = Describe("the --enable-unsafe-swiftshader launch flag", Label("no-browser"), func() {
	const flag = "--" + engine.UnsafeSwiftShaderFlag

	// launchedArguments starts a stand-in Chrome that records the arguments it was launched with and
	// exits, so the launch fails fast and the spec reads exactly what StartBrowser passed.
	launchedArguments := func(ctx SpecContext, config engine.BrowserConfig) []string {
		GinkgoHelper()
		chrome := exitingChrome()
		config.ExecutablePath = chrome.Path
		_, err := engine.StartBrowser(ctx, config)
		Expect(err).To(HaveOccurred())
		Expect(chrome.Launches()).To(HaveLen(1))
		return chrome.Launches()[0].Arguments
	}

	boolPtr := func(v bool) *bool { return &v }

	It("is passed to chrome-headless-shell by default", func(ctx SpecContext) {
		Expect(launchedArguments(ctx, engine.BrowserConfig{})).To(ContainElement(flag))
	})

	It("is passed to full headless Chrome by default", func(ctx SpecContext) {
		Expect(launchedArguments(ctx, engine.BrowserConfig{Mode: engine.ChromeModeHeadless})).To(ContainElement(flag))
	})

	It("is not passed to headful Chrome", func(ctx SpecContext) {
		Expect(launchedArguments(ctx, engine.BrowserConfig{Mode: engine.ChromeModeHeadful})).NotTo(ContainElement(flag))
	})

	It("is left off by SwiftShader: false, in both headless modes", func(ctx SpecContext) {
		Expect(launchedArguments(ctx, engine.BrowserConfig{SwiftShader: boolPtr(false)})).NotTo(ContainElement(flag))
		Expect(launchedArguments(ctx, engine.BrowserConfig{Mode: engine.ChromeModeHeadless, SwiftShader: boolPtr(false)})).NotTo(ContainElement(flag))
	})

	It("is passed to headful Chrome by SwiftShader: true", func(ctx SpecContext) {
		Expect(launchedArguments(ctx, engine.BrowserConfig{Mode: engine.ChromeModeHeadful, SwiftShader: boolPtr(true)})).To(ContainElement(flag))
	})

	It("is not turned off by a chrome argument that sets it to false, which Chrome reads as set", func(ctx SpecContext) {
		arguments := launchedArguments(ctx, engine.BrowserConfig{Arguments: []string{flag + "=false"}})
		Expect(arguments).To(ContainElement(flag + "=false"))
		Expect(arguments).NotTo(ContainElement(flag))
	})

	const gpuFlag = "--" + engine.GPUFlag

	DescribeTable("--enable-gpu",
		func(ctx SpecContext, mode engine.ChromeMode, gpu *bool, expected bool) {
			arguments := launchedArguments(ctx, engine.BrowserConfig{Mode: mode, GPU: gpu})
			if expected {
				Expect(arguments).To(ContainElement(gpuFlag))
				Expect(arguments).To(ContainElement(flag), "SwiftShader stays on as the fallback")
			} else {
				Expect(arguments).NotTo(ContainElement(gpuFlag))
			}
		},
		Entry("is off by default in chrome-headless-shell", engine.ChromeModeHeadlessShell, nil, false),
		Entry("is off by default in full headless Chrome", engine.ChromeModeHeadless, nil, false),
		Entry("is off by default in headful Chrome", engine.ChromeModeHeadful, nil, false),
		Entry("is off when GPU is false", engine.ChromeModeHeadlessShell, boolPtr(false), false),
		Entry("is passed to chrome-headless-shell by GPU: true", engine.ChromeModeHeadlessShell, boolPtr(true), true),
		Entry("is passed to full headless Chrome by GPU: true", engine.ChromeModeHeadless, boolPtr(true), true),
	)

	It("is passed once when a chrome argument already names --enable-gpu", func(ctx SpecContext) {
		arguments := launchedArguments(ctx, engine.BrowserConfig{GPU: boolPtr(true), Arguments: []string{gpuFlag}})
		Expect(slices.DeleteFunc(arguments, func(argument string) bool { return argument != gpuFlag })).To(HaveLen(1))
	})

	It("is passed once when a chrome argument already names it", func(ctx SpecContext) {
		arguments := launchedArguments(ctx, engine.BrowserConfig{Arguments: []string{flag}})
		Expect(slices.DeleteFunc(arguments, func(argument string) bool { return argument != flag })).To(HaveLen(1))
	})
})

var _ = Describe("WebGL in the default headless browser", func() {
	It("creates a WebGL context", func(ctx SpecContext) {
		session, err := browser.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.Navigate(ctx, server.URL)).To(Succeed())

		created, err := session.Evaluate(ctx, `document.createElement("canvas").getContext("webgl") !== null`)

		Expect(err).NotTo(HaveOccurred())
		Expect(created).To(BeTrue())
	})

	// rendererOf is the renderer behind a WebGL context in browser, or nil when it has no WebGL.
	rendererOf := func(ctx SpecContext, browser *engine.Browser) any {
		GinkgoHelper()
		session, err := browser.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.Navigate(ctx, server.URL)).To(Succeed())
		renderer, err := session.Evaluate(ctx, `(() => { const gl = document.createElement("canvas").getContext("webgl"); if (!gl) return null; const info = gl.getExtension("WEBGL_debug_renderer_info"); return String(gl.getParameter(info ? info.UNMASKED_RENDERER_WEBGL : gl.RENDERER)); })()`)
		Expect(err).NotTo(HaveOccurred())
		return renderer
	}

	It("renders in SwiftShader by default, whether or not there is a GPU", func(ctx SpecContext) {
		if runtime.GOOS == "linux" {
			Skip("no GPU to leave unused: the Linux machines this runs on, CI runners, have none")
		}
		plain, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chromePath()})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(plain.Close)
		Expect(rendererOf(ctx, plain)).To(ContainSubstring("SwiftShader"))
	})

	It("renders on the GPU once GPU is true", func(ctx SpecContext) {
		if runtime.GOOS != "darwin" {
			Skip("a Linux or Windows machine may have no GPU, as CI runners do not; only a Mac is known to have one")
		}
		on := true
		accelerated, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chromePath(), GPU: &on})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(accelerated.Close)
		Expect(rendererOf(ctx, accelerated)).NotTo(Or(BeNil(), BeEmpty(), ContainSubstring("SwiftShader")), "Chrome rendered WebGL in SwiftShader where this Mac's GPU was expected even with GPU: true: it could not use the GPU, as in a VM or with a blocklisted GPU")
		Expect(accelerated.LaunchMetadata().Arguments).To(ContainElement("--" + engine.GPUFlag))
	})

	It("reports the product and the flag in the launch metadata", func() {
		launch := browser.LaunchMetadata()
		Expect(launch.Product).To(HavePrefix("HeadlessChrome/"))
		Expect(launch.Arguments).To(ContainElement("--" + engine.UnsafeSwiftShaderFlag))
	})

	It("reports a flag the caller passed once", func(ctx SpecContext) {
		own, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chromePath(), Arguments: []string{"--" + engine.UnsafeSwiftShaderFlag}})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(own.Close)
		Expect(own.LaunchMetadata().Arguments).To(ConsistOf("--" + engine.UnsafeSwiftShaderFlag))
	})

	It("does not render in SwiftShader when it is forced off: there is no WebGL, except on Windows, which has a software renderer of its own", func(ctx SpecContext) {
		// Chrome 159 dropped the implicit SwiftShader fallback; an older shell still falls back, which
		// says nothing about the flag.
		off := false
		isolated, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chromePath(), SwiftShader: &off})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(isolated.Close)
		major, err := strconv.Atoi(strings.SplitN(strings.TrimPrefix(isolated.LaunchMetadata().Product, "HeadlessChrome/"), ".", 2)[0])
		Expect(err).NotTo(HaveOccurred(), "the launch metadata names the product: %q", isolated.LaunchMetadata().Product)
		if major < 159 {
			Skip("this Chrome still falls back to SwiftShader without the flag")
		}
		if runtime.GOOS == "windows" {
			// WARP, the software renderer that is part of Direct3D 11
			Expect(rendererOf(ctx, isolated)).To(ContainSubstring("Microsoft Basic Render Driver"))
			return
		}
		Expect(rendererOf(ctx, isolated)).To(BeNil())
	})
})
