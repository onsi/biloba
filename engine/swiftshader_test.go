package engine_test

import (
	"os"
	"path/filepath"
	"runtime"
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

var _ = Describe("the --enable-unsafe-swiftshader launch flag", Label("no-browser"), func() {
	const flag = "--" + engine.UnsafeSwiftShaderFlag

	// launchedArguments starts a stand-in Chrome that records the arguments it was launched with and
	// exits, so the launch fails fast and the spec reads exactly what StartBrowser passed.
	launchedArguments := func(ctx SpecContext, config engine.BrowserConfig) []string {
		GinkgoHelper()
		dir := GinkgoT().TempDir()
		record := filepath.Join(dir, "arguments")
		script := filepath.Join(dir, "recording-chrome")
		Expect(os.WriteFile(script, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> '"+record+"'\nexit 1\n"), 0o755)).To(Succeed())
		config.ExecutablePath = script
		_, err := engine.StartBrowser(ctx, config)
		Expect(err).To(HaveOccurred())
		contents, err := os.ReadFile(record)
		Expect(err).NotTo(HaveOccurred())
		return strings.Fields(string(contents))
	}

	BeforeEach(func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("the stand-in Chrome is a shell script")
		}
	})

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

	It("reports the product and the flag in the launch metadata", func() {
		launch := browser.LaunchMetadata()
		Expect(launch.Product).To(HavePrefix("HeadlessChrome/"))
		Expect(launch.Arguments).To(ContainElement("--" + engine.UnsafeSwiftShaderFlag))
	})

	It("has no WebGL when SwiftShader is forced off, on a Chrome that has no GPU fallback", func(ctx SpecContext) {
		// Chrome 159 dropped the implicit SwiftShader fallback.  An older shell, or a machine with a GPU
		// the headless shell can use, still creates a context, which says nothing about the flag.
		off := false
		isolated, err := engine.StartBrowser(ctx, engine.BrowserConfig{ExecutablePath: chromePath(), SwiftShader: &off})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(isolated.Close)
		major, err := strconv.Atoi(strings.SplitN(strings.TrimPrefix(isolated.LaunchMetadata().Product, "HeadlessChrome/"), ".", 2)[0])
		Expect(err).NotTo(HaveOccurred(), "the launch metadata names the product: %q", isolated.LaunchMetadata().Product)
		if major < 159 {
			Skip("this Chrome still falls back to SwiftShader without the flag")
		}
		session, err := isolated.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.Navigate(ctx, server.URL)).To(Succeed())

		created, err := session.Evaluate(ctx, `document.createElement("canvas").getContext("webgl") !== null`)

		Expect(err).NotTo(HaveOccurred())
		Expect(created).To(BeFalse())
	})
})
