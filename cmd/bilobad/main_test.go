package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/onsi/biloba/engine"
	"github.com/onsi/biloba/internal/chrometest"

	"github.com/onsi/biloba/protocol"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "github.com/onsi/gomega/gstruct"
)

func TestBilobad(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "Bilobad Suite")
}

// The daemon specs below start the daemon without --chrome-path, so it resolves Chrome itself -
// the path a TypeScript worker actually takes - which means the box needs a chrome-headless-shell
// before they run.  Provision one here rather than inheriting whatever another suite happened to
// install: `ginkgo -r` randomizes suite order, and this suite is also the first thing a fresh
// clone can hit.  Only process 1 installs, so parallel processes never race on the same download.
var _ = SynchronizedBeforeSuite(func() []byte {
	_, _, err := engine.ResolveHeadlessShell(context.Background(), "", true)
	Expect(err).NotTo(HaveOccurred(),
		"bilobad's daemon specs need a chrome-headless-shell binary and one could not be installed.\n"+
			"Install one with `make update-chrome`, put it on your PATH, or set %s=/path/to/chrome-headless-shell.", engine.ChromeEnvVar)
	return nil
}, func([]byte) {})

var _ = Describe("bilobad", func() {
	Describe("eventful binary wire bounds", func() {
		It("accepts the decoded boundary and rejects one byte beyond it", func() {
			atLimit := base64.StdEncoding.EncodeToString(make([]byte, protocol.MaxDecodedBodySize))
			body, err := decodeBoundedBody(atLimit)
			Expect(err).NotTo(HaveOccurred())
			Expect(body).To(HaveLen(int(protocol.MaxDecodedBodySize)))
			overLimit := base64.StdEncoding.EncodeToString(make([]byte, protocol.MaxDecodedBodySize+1))
			_, err = decodeBoundedBody(overLimit)
			Expect(err).To(MatchError(ContainSubstring("exceeds limit")))
		})
		It("rejects malformed base64", func() {
			_, err := decodeBoundedBody("%%%")
			Expect(err).To(MatchError(ContainSubstring("valid base64")))
		})
	})
	Describe("screencast chunks", func() {
		frames := []engine.ScreencastFrame{
			{Data: make([]byte, 40), Timestamp: time.UnixMilli(1_000).Add(500 * time.Microsecond), DeviceWidth: 800, DeviceHeight: 600, PageScaleFactor: 1, ScrollOffsetY: 12},
			{Data: make([]byte, 40)},
			{Data: make([]byte, 100)},
			{Data: make([]byte, 10)},
		}

		It("fills each chunk up to the budget and always sends at least one frame", func() {
			first, err := screencastChunkOf(frames, 0, 90)
			Expect(err).NotTo(HaveOccurred())
			Expect([]int{first.Count, first.Offset, len(first.Frames)}).To(Equal([]int{4, 0, 2}))
			second, err := screencastChunkOf(frames, 2, 90)
			Expect(err).NotTo(HaveOccurred())
			Expect(second.Frames).To(HaveLen(1), "a frame over the budget goes out on its own")
			last, err := screencastChunkOf(frames, 3, 90)
			Expect(err).NotTo(HaveOccurred())
			Expect(last.Frames).To(HaveLen(1))
			empty, err := screencastChunkOf(frames, 4, 90)
			Expect(err).NotTo(HaveOccurred())
			Expect(empty.Frames).To(BeEmpty())
			_, err = screencastChunkOf(frames, 5, 90)
			Expect(err).To(MatchError(ContainSubstring("offset 5 is past the recording's 4 frames")))
		})

		It("carries Chrome's timestamp in fractional milliseconds, and 0 when Chrome sent none", func() {
			chunk, err := screencastChunkOf(frames, 0, 1<<20)
			Expect(err).NotTo(HaveOccurred())
			Expect(chunk.Frames[0]).To(Equal(protocol.WireScreencastFrame{DataBase64: base64.StdEncoding.EncodeToString(make([]byte, 40)), TimestampMS: 1_000.5, DeviceWidth: 800, DeviceHeight: 600, PageScaleFactor: 1, ScrollOffsetY: 12}))
			Expect(chunk.Frames[1].TimestampMS).To(BeZero())
		})
	})

	It("says how far an overrunning runFor got in the TypeScript client's names", func() {
		message := clockRunExceededMessage(&engine.ClockRunExceeded{Duration: time.Hour, Budget: 50 * time.Millisecond, Fired: 7, Reached: time.Date(2024, 2, 2, 8, 0, 0, 120_000_000, time.UTC)})
		Expect(message).To(HavePrefix("run the page clock: runFor(3600000) did not finish within 50ms: after 7 timer and animation-frame callbacks the page clock had reached 2024-02-02T08:00:00.120Z."))
		Expect(message).To(ContainSubstring("fastForward skips ahead firing each due timer once, or give runFor a larger timeoutMs."))
		Expect(message).NotTo(ContainSubstring("RunFor"))
	})

	It("serializes empty attached Chrome arguments as an array", func() {
		for _, metadata := range []any{
			(&engineBackend{launch: protocol.WireLaunchMetadata{Attached: true}}).LaunchMetadata(),
			launchMetadataToWire(engine.LaunchMetadata{Attached: true}),
			launchMetadataForHost(engine.LaunchMetadata{}),
		} {
			encoded, err := json.Marshal(metadata)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(encoded)).To(ContainSubstring(`"chromeArgs":[]`))
		}
	})
	Describe("attached launch metadata", func() {
		connected := engine.LaunchMetadata{Product: "HeadlessChrome/159.0.8154.59", Executable: "/opt/real/chrome-headless-shell"}

		It("takes the product and executable the connection found when the host's metadata names neither", func() {
			host := protocol.WireLaunchMetadata{Mode: "headless-shell", ExecutablePath: "/opt/wrapper", Attached: true}

			completed := completeAttachedLaunch(host, connected)

			Expect(completed.ChromeProduct).To(Equal("HeadlessChrome/159.0.8154.59"))
			Expect(completed.ChromeExecutable).To(Equal("/opt/real/chrome-headless-shell"))
			Expect(completed.ExecutablePath).To(Equal("/opt/wrapper"), "the configured path stays what the host said")
		})

		It("keeps what the host's metadata names", func() {
			host := protocol.WireLaunchMetadata{Attached: true, ChromeProduct: "Chrome/158.0.1.2", ChromeExecutable: "/opt/host/chrome"}

			completed := completeAttachedLaunch(host, connected)

			Expect(completed.ChromeProduct).To(Equal("Chrome/158.0.1.2"))
			Expect(completed.ChromeExecutable).To(Equal("/opt/host/chrome"))
		})

		It("reports the running executable on the wire and to the host beside the configured path", func() {
			launch := engine.LaunchMetadata{ExecutablePath: "/opt/wrapper", Executable: "/opt/real/chrome", Product: "HeadlessChrome/159.0.8154.59"}

			Expect(launchMetadataToWire(launch)).To(MatchFields(IgnoreExtras, Fields{"ExecutablePath": Equal("/opt/wrapper"), "ChromeExecutable": Equal("/opt/real/chrome")}))
			Expect(launchMetadataForHost(launch)).To(MatchFields(IgnoreExtras, Fields{"ExecutablePath": Equal("/opt/wrapper"), "ChromeExecutable": Equal("/opt/real/chrome")}))
			encoded, err := json.Marshal(launchMetadataToWire(engine.LaunchMetadata{}))
			Expect(err).NotTo(HaveOccurred())
			Expect(string(encoded)).NotTo(ContainSubstring("chromeExecutable"), "an empty executable is left off the wire")
		})
	})

	It("keeps browser debug delivery bounded and reports slow-listener loss", func() {
		hub := newDebugHub()
		subscription, err := hub.subscribe()
		Expect(err).NotTo(HaveOccurred())
		for index := 0; index < 257; index++ {
			hub.publish(engine.DebugEntry{Message: fmt.Sprintf("event %d", index)})
		}
		for index := 0; index < 256; index++ {
			<-subscription.Events()
		}
		hub.publish(engine.DebugEntry{Message: "after overflow"})
		var dropped protocol.SessionEvent
		Eventually(subscription.Events()).Should(Receive(&dropped, WithTransform(func(event protocol.SessionEvent) string { return event.Type }, Equal("eventsDropped"))))
		Expect(dropped.Payload).To(Equal(map[string]any{"code": "EVENTS_DROPPED", "message": "1 debug events were dropped", "details": map[string]any{"count": uint64(1)}}))
		Expect(subscription.Close()).To(Succeed())
		Eventually(subscription.Events()).Should(BeClosed())
		hub.close()
		_, err = hub.subscribe()
		Expect(err).To(MatchError(ContainSubstring("debug stream is closed")))
	})
	Describe("bilobad's own version", func() {
		var originalVersion string
		BeforeEach(func() { originalVersion = version })
		AfterEach(func() { version = originalVersion })

		It("prefers the ldflags-stamped version over build info", func() {
			version = "9.9.9"
			Expect(resolveVersion()).To(Equal("9.9.9"))
		})

		It("falls back to dev without a stamped version or an installed module version", func() {
			// go test/ginkgo build this binary the same way `go build`/`go run` from a checkout
			// would - runtime/debug reports "(devel)", not a real module version - so this also
			// covers that branch of resolveVersion without needing a seam over debug.ReadBuildInfo.
			version = ""
			Expect(resolveVersion()).To(Equal("dev"))
		})

		It("prints its own version and exits cleanly", func() {
			version = "1.2.3"
			var stdout strings.Builder
			Expect(runVersion(&stdout)).To(Succeed())
			Expect(stdout.String()).To(Equal("1.2.3\n"))
		})
	})

	Describe("install-chrome", func() {
		var originalInstaller func(context.Context) (string, error)
		var originalLocator func(string) string
		var originalPlatformSupport func() bool
		BeforeEach(func() {
			originalInstaller, originalLocator, originalPlatformSupport = chromeInstaller, chromeLocator, platformSupportsAutoInstall
		})
		AfterEach(func() {
			chromeInstaller, chromeLocator, platformSupportsAutoInstall = originalInstaller, originalLocator, originalPlatformSupport
		})

		It("prints the installed path to stdout with no stderr note when nothing overrides it", func() {
			chromeInstaller = func(context.Context) (string, error) { return "/cache/chrome-headless-shell", nil }
			chromeLocator = func(string) string { return "/cache/chrome-headless-shell" }
			var stdout, stderr strings.Builder
			Expect(runInstallChrome(context.Background(), &stdout, &stderr)).To(Succeed())
			Expect(stdout.String()).To(Equal("/cache/chrome-headless-shell\n"))
			Expect(stderr.String()).To(BeEmpty())
		})

		It("notes on stderr, without touching stdout, when something else takes precedence over the binary it just installed", func() {
			chromeInstaller = func(context.Context) (string, error) { return "/cache/chrome-headless-shell", nil }
			chromeLocator = func(string) string { return "/opt/other/chrome-headless-shell" }
			var stdout, stderr strings.Builder
			Expect(runInstallChrome(context.Background(), &stdout, &stderr)).To(Succeed())
			Expect(stdout.String()).To(Equal("/cache/chrome-headless-shell\n"))
			Expect(stderr.String()).To(ContainSubstring("/opt/other/chrome-headless-shell"))
		})

		It("falls back to an existing binary and warns, rather than failing, when installation fails over the network", func() {
			chromeInstaller = func(context.Context) (string, error) { return "", errors.New("dial tcp: no route to host") }
			chromeLocator = func(string) string { return "/opt/fallback/chrome-headless-shell" }
			var stdout, stderr strings.Builder
			Expect(runInstallChrome(context.Background(), &stdout, &stderr)).To(Succeed())
			Expect(stdout.String()).To(Equal("/opt/fallback/chrome-headless-shell\n"))
			Expect(stderr.String()).To(And(ContainSubstring("warning"), ContainSubstring("no route to host")))
		})

		It("fails when installation fails and nothing is found locally either", func() {
			chromeInstaller = func(context.Context) (string, error) { return "", errors.New("dial tcp: no route to host") }
			chromeLocator = func(string) string { return "" }
			var stdout, stderr strings.Builder
			Expect(runInstallChrome(context.Background(), &stdout, &stderr)).To(MatchError(ContainSubstring("no route to host")))
			Expect(stdout.String()).To(BeEmpty())
		})

		It("respects context cancellation instead of silently falling back to a stale binary", func() {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			chromeInstaller = func(ctx context.Context) (string, error) { return "", ctx.Err() }
			chromeLocator = func(string) string { return "/opt/fallback/chrome-headless-shell" }
			var stdout, stderr strings.Builder
			Expect(runInstallChrome(ctx, &stdout, &stderr)).To(MatchError(context.Canceled))
			Expect(stdout.String()).To(BeEmpty())
		})

		It("attributes an override to the env var when it is set", func() {
			Expect(os.Setenv(engine.ChromeEnvVar, "/env/chrome-headless-shell")).To(Succeed())
			defer func() { Expect(os.Unsetenv(engine.ChromeEnvVar)).To(Succeed()) }()
			Expect(chromeOverrideReason("/env/chrome-headless-shell")).To(ContainSubstring(engine.ChromeEnvVar))
		})
	})

	Describe("augmenting a chrome-not-found error for npm users", func() {
		var originalPlatformSupport func() bool
		BeforeEach(func() { originalPlatformSupport = platformSupportsAutoInstall })
		AfterEach(func() { platformSupportsAutoInstall = originalPlatformSupport })

		It("passes through nil and errors unrelated to a missing Chrome", func() {
			Expect(augmentChromeNotFoundError(nil)).To(BeNil())
			unrelated := errors.New("boom")
			Expect(augmentChromeNotFoundError(unrelated)).To(Equal(unrelated))
		})

		It("adds the npx install-chrome hint, and keeps errors.Is working, when the platform can auto-install", func() {
			platformSupportsAutoInstall = func() bool { return true }
			notFound := fmt.Errorf("%w; install it, set %s, provide an explicit path, or opt in to auto-install", engine.ErrChromeNotFound, engine.ChromeEnvVar)
			augmented := augmentChromeNotFoundError(notFound)
			Expect(augmented).To(MatchError(ContainSubstring("npx biloba install-chrome")))
			Expect(errors.Is(augmented, engine.ErrChromeNotFound)).To(BeTrue())
		})

		It("recommends a full Chrome/Chromium instead, and does not mention install-chrome, when the platform cannot auto-install", func() {
			platformSupportsAutoInstall = func() bool { return false }
			notFound := fmt.Errorf("%w; install it, set %s, provide an explicit path, or opt in to auto-install", engine.ErrChromeNotFound, engine.ChromeEnvVar)
			augmented := augmentChromeNotFoundError(notFound)
			Expect(augmented).To(MatchError(ContainSubstring("Chrome or Chromium")))
			Expect(augmented).NotTo(MatchError(ContainSubstring("install-chrome")))
			Expect(errors.Is(augmented, engine.ErrChromeNotFound)).To(BeTrue())
		})
	})

	It("parses daemon flags", func() {
		// parseConfig makes directories absolute, which on Windows adds the drive
		absolute := func(path string) string {
			GinkgoHelper()
			path, err := filepath.Abs(path)
			Expect(err).NotTo(HaveOccurred())
			return path
		}
		parsed, err := parseConfig([]string{
			"-chrome-path", "/opt/chrome",
			"-chrome-mode", "headless-shell",
			"-chrome-arg=--site-per-process",
			"-chrome-arg=--lang=en-US",
			"-auto-install=true",
			"-window-width=640",
			"-window-height=480",
			"-artifact-dir", "/tmp/artifacts",
			"-screenshot-baselines-dir", "/tmp/baselines",
			"-update-screenshots=true",
			"-screenshot-pixel-tolerance", "0.02",
			"-screenshot-channel-tolerance", "8",
			"-max-screenshot-bytes", "1024",
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed).To(Equal(config{
			chromePath: "/opt/chrome", chromeMode: engine.ChromeModeHeadlessShell,
			chromeArgs: []string{"--site-per-process", "--lang=en-US"}, autoInstall: true, windowWidth: 640, windowHeight: 480, artifactDir: absolute("/tmp/artifacts"),
			screenshotBaselinesDir: absolute("/tmp/baselines"), updateScreenshots: true, screenshotPixelTolerance: 0.02, screenshotChannelTolerance: 8, maxScreenshotBytes: 1024,
			workers: 1,
		}))
	})

	It("parses serve-browser's workers and chrome-instances, leaving chrome-instances unset by default", func() {
		parsed, err := parseConfig([]string{"-workers=12", "-chrome-instances=3"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.workers).To(Equal(12))
		Expect(parsed.chromeInstances).To(HaveValue(Equal(3)))

		parsed, err = parseConfig(nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.workers).To(Equal(1))
		Expect(parsed.chromeInstances).To(BeNil())
	})

	It("refuses workers and chrome-instances on a worker daemon", func() {
		Expect(run(context.Background(), []string{"-chrome-instances=2"}, io.Discard, strings.NewReader(""))).To(MatchError(ContainSubstring("only valid for serve-browser")))
		Expect(run(context.Background(), []string{"-workers=4"}, io.Discard, strings.NewReader(""))).To(MatchError(ContainSubstring("only valid for serve-browser")))
	})

	DescribeTable("how many Chromes serve-browser launches",
		func(args []string, cores int, env string, expected int) {
			parsed, err := parseConfig(args)
			Expect(err).NotTo(HaveOccurred())
			Expect(browserHostInstances(parsed, cores, env)).To(Equal(expected))
		},
		Entry("automatic, a large run", []string{"-workers=16"}, 36, "", 4),
		Entry("automatic, headless", []string{"-workers=16", "-chrome-mode=headless"}, 36, "", 4),
		Entry("automatic, headful: one", []string{"-workers=16", "-chrome-mode=headful"}, 36, "", 1),
		Entry("headful, chrome-instances still asks for more", []string{"-workers=16", "-chrome-mode=headful", "-chrome-instances=3"}, 36, "", 3),
		Entry("headful, the environment variable still asks for more", []string{"-workers=16", "-chrome-mode=headful"}, 36, "2", 2),
	)

	It("fails serve-browser on an invalid BILOBA_CHROME_INSTANCES before launching anything", func() {
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "lots")
		err := runBrowserHost(context.Background(), []string{"-workers=4", "-chrome-path=/nonexistent/chrome"}, io.Discard, strings.NewReader(""))
		Expect(err).To(MatchError(`BILOBA_CHROME_INSTANCES must be a positive integer, got "lots"`))
	})

	It("launches the Chromes serve-browser is asked for and lists them all in its ready line", func(ctx SpecContext) {
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "")
		stdoutReader, stdoutWriter := io.Pipe()
		stdinReader, stdinWriter := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- runBrowserHost(context.Background(), []string{"-workers=5", "-chrome-instances=2"}, stdoutWriter, stdinReader)
			stdoutWriter.Close()
		}()
		var ready browserReady
		Expect(json.NewDecoder(stdoutReader).Decode(&ready)).To(Succeed())
		go io.Copy(io.Discard, stdoutReader)

		Expect(ready.WSURLs).To(HaveLen(2))
		Expect(ready.WSURLs[0]).To(Equal(ready.WSURL))
		Expect(ready.WSURLs[1]).NotTo(Equal(ready.WSURL))
		Expect(ready.InstancesNotice).To(Equal("Biloba: launched 2 Chrome instances for 5 parallel processes"))
		Expect(ready.Notice).To(HavePrefix("Biloba: using chrome-headless-shell"))
		for _, wsURL := range ready.WSURLs {
			attached, err := engine.StartBrowser(ctx, engine.BrowserConfig{WebSocketURL: wsURL})
			Expect(err).NotTo(HaveOccurred())
			Expect(attached.Close()).To(Succeed())
		}

		stdinWriter.Close()
		Eventually(done).WithTimeout(30 * time.Second).Should(Receive(BeNil()))
	})

	It("launches one Chrome, with no instances notice, by default", func(ctx SpecContext) {
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "")
		stdoutReader, stdoutWriter := io.Pipe()
		stdinReader, stdinWriter := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- runBrowserHost(context.Background(), nil, stdoutWriter, stdinReader)
			stdoutWriter.Close()
		}()
		var ready browserReady
		Expect(json.NewDecoder(stdoutReader).Decode(&ready)).To(Succeed())
		go io.Copy(io.Discard, stdoutReader)

		Expect(ready.WSURLs).To(Equal([]string{ready.WSURL}))
		Expect(ready.InstancesNotice).To(BeEmpty())

		stdinWriter.Close()
		Eventually(done).WithTimeout(30 * time.Second).Should(Receive(BeNil()))
	})

	It("ends a launch that is still waiting for Chrome when stdin closes, where that is the only stop signal", func() {
		previous := stdinIsOnlyStopSignal
		stdinIsOnlyStopSignal = true
		DeferCleanup(func() { stdinIsOnlyStopSignal = previous })
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "")
		chrome, err := chrometest.Silent(GinkgoT().TempDir(), GinkgoT().Setenv, "")
		Expect(err).NotTo(HaveOccurred())
		stdinReader, stdinWriter := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- runBrowserHost(context.Background(), []string{"-chrome-path=" + chrome.Path}, io.Discard, stdinReader)
		}()
		Eventually(chrome.Profiles).WithTimeout(10 * time.Second).Should(HaveLen(1))
		profile := chrome.Profiles()[0]
		DeferCleanup(func() { chrometest.KillNaming(profile) })
		Eventually(chrometest.ProcessesNaming).WithArguments(profile).WithTimeout(10 * time.Second).Should(ContainElement(ContainSubstring(chrometest.SilentChild)))

		stdinWriter.Close()

		Eventually(done).WithTimeout(10 * time.Second).Should(Receive(HaveOccurred()))
		Expect(chrometest.ProcessesNaming(profile)).To(BeEmpty())
		Expect(profile).NotTo(BeADirectory())
	})

	It("reads everything a client sent before it closed stdin", func() {
		ended := make(chan struct{})
		reader := readAhead(iotest.OneByteReader(strings.NewReader("everything")), func() { close(ended) })
		Eventually(ended).Should(BeClosed())
		Expect(io.ReadAll(reader)).To(BeEquivalentTo("everything"))
	})

	DescribeTable("rejects invalid launch configuration",
		func(arguments ...string) {
			_, err := parseConfig(arguments)
			Expect(err).To(HaveOccurred())
		},
		Entry("invalid mode", "-chrome-mode=incognito"),
		Entry("one-sided width", "-window-width=640"),
		Entry("one-sided height", "-window-height=480"),
		Entry("nonpositive width", "-window-width=0", "-window-height=480"),
		Entry("nonpositive height", "-window-width=640", "-window-height=-1"),
		Entry("attach and launch mode", "-chrome-ws-url=ws://example.test", "-chrome-mode=headful"),
		Entry("attach and raw argument", "-chrome-ws-url=ws://example.test", "-chrome-arg=--site-per-process"),
		Entry("attach and auto install", "-chrome-ws-url=ws://example.test", "-auto-install"),
		Entry("attach and chrome-sandbox", "-chrome-ws-url=ws://example.test", "-chrome-sandbox=true"),
		Entry("invalid chrome-sandbox value", "-chrome-sandbox=maybe"),
		Entry("attach and chrome-swiftshader", "-chrome-ws-url=ws://example.test", "-chrome-swiftshader=true"),
		Entry("invalid chrome-swiftshader value", "-chrome-swiftshader=maybe"),
		Entry("attach and chrome-gpu", "-chrome-ws-url=ws://example.test", "-chrome-gpu=true"),
		Entry("invalid chrome-gpu value", "-chrome-gpu=maybe"),
		Entry("zero chrome-instances", "-chrome-instances=0"),
		Entry("negative chrome-instances", "-chrome-instances=-1"),
		Entry("zero workers", "-workers=0"),
	)

	It("parses the chrome-gpu tri-state flag", func() {
		parsed, err := parseConfig([]string{"-chrome-gpu=true"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeGPU).To(HaveValue(BeTrue()))

		parsed, err = parseConfig([]string{"-chrome-gpu=false"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeGPU).To(HaveValue(BeFalse()))

		parsed, err = parseConfig(nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeGPU).To(BeNil())
	})

	It("parses the chrome-swiftshader tri-state flag", func() {
		parsed, err := parseConfig([]string{"-chrome-swiftshader=true"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeSwiftShader).To(HaveValue(BeTrue()))

		parsed, err = parseConfig([]string{"-chrome-swiftshader=false"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeSwiftShader).To(HaveValue(BeFalse()))

		parsed, err = parseConfig(nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeSwiftShader).To(BeNil())
	})

	It("parses the chrome-sandbox tri-state flag", func() {
		parsed, err := parseConfig([]string{"-chrome-sandbox=true"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeSandbox).To(HaveValue(BeTrue()))

		parsed, err = parseConfig([]string{"-chrome-sandbox=false"})
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeSandbox).To(HaveValue(BeFalse()))

		parsed, err = parseConfig(nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(parsed.chromeSandbox).To(BeNil())
	})

	DescribeTable("rejects unsafe screenshot daemon bounds",
		func(arguments ...string) {
			_, err := parseConfig(arguments)
			Expect(err).To(HaveOccurred())
		},
		Entry("NaN pixel tolerance", "-screenshot-pixel-tolerance", "NaN"),
		Entry("positive infinite pixel tolerance", "-screenshot-pixel-tolerance", "+Inf"),
		Entry("negative infinite pixel tolerance", "-screenshot-pixel-tolerance", "-Inf"),
		Entry("negative pixel tolerance", "-screenshot-pixel-tolerance", "-0.01"),
		Entry("pixel tolerance above one", "-screenshot-pixel-tolerance", "1.01"),
		Entry("negative channel tolerance", "-screenshot-channel-tolerance", "-1"),
		Entry("channel tolerance above 255", "-screenshot-channel-tolerance", "256"),
		Entry("zero screenshot bound", "-max-screenshot-bytes", "0"),
		Entry("screenshot bound above the hard limit", "-max-screenshot-bytes", "16777217"),
	)

	Describe("evaluation arguments", func() {
		It("preserves an expression for an empty argument array", func() {
			plain, err := evaluationScript("document.title", `[]`, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(plain).To(Equal("document.title"))
		})

		It("applies a JSON argument array", func() {
			script, err := evaluationScript("(left, right) => left + right", `[2,3]`, nil)
			Expect(err).NotTo(HaveOccurred())
			Expect(script).To(Equal(`((left, right) => left + right)(...[2,3])`))
		})

		It("rejects a non-array argument value", func() {
			_, err := evaluationScript("value => value", `{}`, nil)
			Expect(err).To(HaveOccurred())
		})

		// Without an explicit signal the same expression means two different things depending on a
		// separate field: a function sent with no arguments evaluates to its own source instead of
		// being called.  `invoke` is what settles it.
		It("calls a function expression with an empty argument array when invoke is set", func() {
			script, err := evaluationScript("(a) => a + 1", `[]`, boolPointer(true))
			Expect(err).NotTo(HaveOccurred())
			Expect(script).To(Equal(`((a) => a + 1)(...[])`))
		})

		It("evaluates an expression verbatim when invoke is explicitly false", func() {
			script, err := evaluationScript("document.title", `[]`, boolPointer(false))
			Expect(err).NotTo(HaveOccurred())
			Expect(script).To(Equal("document.title"))
		})

		It("refuses arguments the client also said not to invoke with", func() {
			_, err := evaluationScript("(a) => a + 1", `[1]`, boolPointer(false))
			Expect(err).To(MatchError(ContainSubstring("invoke")))
		})
	})

	It("adapts the complete protocol locator tree to the engine", func() {
		selector, err := selectorFromProtocol(protocol.Locator{
			Kind: protocol.LocatorCSS, Value: ".row", Nth: 1, NthSet: true,
			Within:  &protocol.Locator{Kind: protocol.LocatorTestID, Value: "results"},
			Filters: []protocol.LocatorFilter{{Kind: protocol.LocatorFilterContainsText, Value: "Ada", Match: protocol.MatchContains}},
		})

		Expect(err).NotTo(HaveOccurred())
		Expect(selector.Encoded()).To(And(
			ContainSubstring(`"kind":"containsText"`),
			ContainSubstring(`"within":"a{\"attr\":\"data-testid\"`),
			ContainSubstring(`"nth":1`),
		))

		semantic, err := selectorFromProtocol(protocol.Locator{
			Kind: protocol.LocatorLabel, Value: "Email", Match: protocol.MatchExact,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(semantic.Encoded()).To(Equal(`a{"by":"label","value":"Email","valueMode":"exact"}`))
	})

	It("adapts attribute filters to the engine encoding", func() {
		selector, err := selectorFromProtocol(protocol.Locator{
			Kind: protocol.LocatorRole, Role: "link",
			Filters: []protocol.LocatorFilter{
				{Kind: protocol.LocatorFilterHasAttribute, Name: "target", Value: "_blank", ValueSet: true},
				{Kind: protocol.LocatorFilterHasAttribute, Name: "rel", Negate: true},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(selector.Encoded()).To(And(
			ContainSubstring(`"kind":"hasAttribute"`),
			ContainSubstring(`"name":"target"`),
			ContainSubstring(`"valueSet":true`),
			ContainSubstring(`"value":"_blank"`),
			ContainSubstring(`"name":"rel"`),
		))
		Expect(selector.Description()).To(Equal(`getByRole("link").havingAttribute("target", "_blank").notHavingAttribute("rel")`))
	})

	It("adapts visibility filters to the engine encoding", func() {
		selector, err := selectorFromProtocol(protocol.Locator{
			Kind: protocol.LocatorCSS, Value: "button",
			Filters: []protocol.LocatorFilter{
				{Kind: protocol.LocatorFilterVisible},
				{Kind: protocol.LocatorFilterVisible, Negate: true},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(selector.Encoded()).To(And(ContainSubstring(`{"kind":"visible","negate":false}`), ContainSubstring(`{"kind":"visible","negate":true}`)))
		Expect(selector.Description()).To(Equal(`locator("button").visible().notVisible()`))
	})

	It("adapts XPath locators to the engine encoding", func() {
		selector, err := selectorFromProtocol(protocol.Locator{
			Kind: protocol.LocatorXPath, Value: `//button[text()="Save"]`,
		})

		Expect(err).NotTo(HaveOccurred())
		Expect(selector.Encoded()).To(Equal(`x//button[text()="Save"]`))
	})

	It("adapts typed matcher trees and polling modes to the engine", func() {
		expectation, err := expectationFromProtocol(protocol.Expectation{
			Kind: protocol.ExpectAll,
			Children: []protocol.Expectation{
				{Kind: protocol.ExpectContains, ExpectedJSON: `"ready"`},
				{Kind: protocol.ExpectNot, Children: []protocol.Expectation{{Kind: protocol.ExpectEmpty}}},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(expectation.Kind).To(Equal(engine.ExpectAll))
		Expect(expectation.Children).To(HaveLen(2))
		Expect(expectation.Children[0].Expected).To(Equal("ready"))

		policy := pollPolicyFromProtocol(protocol.PollPolicy{
			Mode: protocol.PollConsistently, Timeout: time.Second, Interval: time.Millisecond,
		})
		Expect(policy.Mode).To(Equal(engine.PollConsistently))
		Expect(policy.Timeout).To(Equal(time.Second))
	})

	It("uses the Go runner's ten-second default for polling actions", func() {
		policy := withDefaultPollTimeout(pollPolicyFromProtocol(protocol.PollPolicy{}))

		Expect(policy.Timeout).To(Equal(10 * time.Second))
	})

	It("describes typed expectations in failure diagnostics", func() {
		operation := protocol.Operation{Kind: protocol.OperationAssert, Assertion: protocol.Assertion{
			Kind: protocol.AssertionText,
			Expectation: protocol.Expectation{Kind: protocol.ExpectAll, Children: []protocol.Expectation{
				{Kind: protocol.ExpectContains, ExpectedJSON: `"ready"`},
				{Kind: protocol.ExpectNot, Children: []protocol.Expectation{{Kind: protocol.ExpectEmpty}}},
			}},
		}}

		Expect(expectedDescription(operation)).To(Equal(`contain "ready" and not empty`))
	})

	It("describes boolean DOM assertions in user-facing terms", func() {
		visible := protocol.Operation{Kind: protocol.OperationAssert, Assertion: protocol.Assertion{
			Kind:        protocol.AssertionVisible,
			Expectation: protocol.Expectation{Kind: protocol.ExpectEqual, ExpectedJSON: "true"},
		}}
		notExists := protocol.Operation{Kind: protocol.OperationAssert, Assertion: protocol.Assertion{
			Kind:        protocol.AssertionExists,
			Expectation: protocol.Expectation{Kind: protocol.ExpectEqual, ExpectedJSON: "false"},
		}}

		Expect(expectedDescription(visible)).To(Equal("visible"))
		Expect(expectedDescription(notExists)).To(Equal("not exist"))
	})

	// The client arms its timer at the same deadline it puts on the request, so a fixed diagnostics
	// budget can outlive it - and a late response is dropped, taking the outline, the screenshot,
	// and the trajectory with it.
	Describe("the diagnostics budget", func() {
		It("fits inside what is left of the request deadline", func() {
			now := time.Now()
			ctx, cancel := context.WithDeadline(context.Background(), now.Add(900*time.Millisecond))
			defer cancel()

			budget := diagnosticsBudget(ctx, now)
			Expect(budget).To(BeNumerically("<", 900*time.Millisecond))
			Expect(budget).To(BeNumerically(">", 500*time.Millisecond))
		})

		It("caps a generous deadline", func() {
			now := time.Now()
			ctx, cancel := context.WithDeadline(context.Background(), now.Add(time.Minute))
			defer cancel()

			Expect(diagnosticsBudget(ctx, now)).To(Equal(diagnosticsCap))
		})

		It("still makes a best effort when the deadline is all but gone", func() {
			now := time.Now()
			ctx, cancel := context.WithDeadline(context.Background(), now.Add(time.Millisecond))
			defer cancel()

			Expect(diagnosticsBudget(ctx, now)).To(Equal(diagnosticsFloor))
		})

		It("falls back to the fixed budget for a request with no deadline", func() {
			Expect(diagnosticsBudget(context.Background(), time.Now())).To(Equal(diagnosticsCap))
		})
	})

	Describe("matching an observation against a wire expectation", func() {
		// The engine hands back Go types (engine.DocumentOrder, engine.Box, ...) while the expectation
		// arrives as decoded JSON.  reflect.DeepEqual is type-sensitive, so without rendering the
		// observation the way the client sees it, EQUAL against the exact value the matching read just
		// returned is false forever - the assertion can never pass, only time out.
		It("renders a named string type as the string the client sees", func() {
			matched, err := engine.MatchExpectation(jsonShape(engine.DocumentOrder("before")), engine.Expectation{Kind: engine.ExpectEqual, Expected: "before"})
			Expect(err).NotTo(HaveOccurred())
			Expect(matched).To(BeTrue())
		})

		It("renders a geometry struct as the object the client sees", func() {
			box := engine.Box{Top: 1, Left: 2, Width: 3, Height: 4}
			encoded, err := json.Marshal(box)
			Expect(err).NotTo(HaveOccurred())
			var expected any
			Expect(json.Unmarshal(encoded, &expected)).To(Succeed())

			matched, err := engine.MatchExpectation(jsonShape(box), engine.Expectation{Kind: engine.ExpectEqual, Expected: expected})
			Expect(err).NotTo(HaveOccurred())
			Expect(matched).To(BeTrue(), "expectBoundingBox fed the value its own read returned must pass")
		})

		It("leaves values that are already in their JSON shape alone", func() {
			Expect(jsonShape(nil)).To(BeNil())
			for _, value := range []any{true, "text", 3.5, 7, []any{"a"}, map[string]any{"k": "v"}} {
				Expect(jsonShape(value)).To(Equal(value))
			}
		})
	})

	Describe("an assertion whose selector matched nothing", func() {
		// biloba.js's one() reports a missing element as an error precisely so a negated matcher cannot
		// pass against a selector that never matched.  Clearing that error whenever the expectation
		// happens to match the zero value throws the distinction away: ShouldNot(BeVisible()) against
		// #missing would pass instantly, and a poll for a not-yet-rendered value would return null.
		notFound := &engine.Error{Code: engine.CodeNotFound, Operation: "isVisible", Message: "could not find DOM element matching selector"}
		answeredNo := &engine.Error{Code: engine.CodeConditionNotMet, Operation: "isVisible", Message: "operation did not succeed"}

		It("keeps the error when the selector matched nothing", func() {
			Expect(clearedReadError(true, notFound)).To(MatchError(notFound))
		})

		It("clears the error when the handler ran and answered no", func() {
			// expectNotVisible against an element that exists but is hidden: "no" is the answer.
			Expect(clearedReadError(true, answeredNo)).NotTo(HaveOccurred())
		})

		It("keeps an error the element itself could not answer", func() {
			// isChecked on a <label> raises rather than answering false, so that expectNotChecked
			// cannot pass forever against an element that could never be checked.
			cannotAnswer := &engine.Error{Code: engine.CodeNotFound, Operation: "isChecked", Message: "DOM element does not have a checked property"}
			Expect(clearedReadError(true, cannotAnswer)).To(MatchError(cannotAnswer))
		})

		It("keeps a fatal error regardless", func() {
			fatal := engine.Fatal(answeredNo)
			Expect(clearedReadError(true, fatal)).To(MatchError(fatal))
		})

		It("keeps the error when the expectation did not match either", func() {
			Expect(clearedReadError(false, answeredNo)).To(MatchError(answeredNo))
		})
	})

	Describe("a read that observed nothing", func() {
		// A bounding box of an element with no layout yet fails with condition-not-met and no value.
		// Judging JSON null would let anything(), or the negation of any matcher, pass against it.
		answeredNo := &engine.Error{Code: engine.CodeConditionNotMet, Operation: "boundingBoxesP", Message: "operation did not succeed"}

		It("leaves the expectation nothing to judge", func() {
			Expect(readObserved(engine.Observation{}, answeredNo)).To(BeFalse())
		})

		It("judges a read that succeeded, even when it saw null", func() {
			Expect(readObserved(engine.Observation{}, nil)).To(BeTrue())
		})

		It("judges a read that answered no and still observed a value", func() {
			Expect(readObserved(engine.Observation{Value: false}, answeredNo)).To(BeTrue())
		})
	})

	Describe("comparing a value assertion against its expected JSON", func() {
		It("matches an equal value and rejects a different one", func() {
			Expect(jsonEqual("selected", `"selected"`)).To(BeTrue())
			Expect(jsonEqual("selected", `"other"`)).To(BeFalse())
		})

		It("treats an unparseable expectation as fatal rather than as a mismatch", func() {
			// A mismatch is retried to the deadline and reported as an assertion timeout quoting the
			// observed value - which says nothing about the expectation being the broken part.
			matched, err := jsonEqual("selected", `{not json`)

			Expect(matched).To(BeFalse())
			Expect(engine.IsFatal(err)).To(BeTrue(), "polling cannot turn invalid JSON into a value")
			var protocolErr *protocol.ProtocolError
			Expect(errors.As(err, &protocolErr)).To(BeTrue())
			Expect(protocolErr.Code).To(Equal(protocol.CodeInvalidArgument))
			Expect(protocolErr.Message).To(ContainSubstring("expectedJson is not valid JSON"))
		})

		It("keeps the fatal failure's own code on the way out to the client", func() {
			_, err := jsonEqual("selected", `{not json`)

			converted := engineRPCError(err)
			var protocolErr *protocol.ProtocolError
			Expect(errors.As(converted, &protocolErr)).To(BeTrue())
			Expect(protocolErr.Code).To(Equal(protocol.CodeInvalidArgument), "flattening this to DRIVER_ERROR would lose why it failed")
		})
	})

	// SpecTimeout, and every pipe operation raced against the daemon exiting.  run() brings Chrome up
	// before ServeStdio reads a byte of stdin, and these are io.Pipes: if the daemon never starts -
	// no chrome-headless-shell on the box, say - nothing ever reads, and an unguarded write to
	// stdinWriter blocks forever.  That burns the whole suite budget and reports as a timeout on this
	// spec, which says nothing about the cause.  Racing `done` surfaces the daemon's own error
	// instead, in milliseconds.
	It("serves a framed handshake and shuts down when its parent closes stdin", func(ctx SpecContext) {
		stdinReader, stdinWriter := io.Pipe()
		stdoutReader, stdoutWriter := io.Pipe()
		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			// no --chrome-path: the daemon resolves Chrome itself, which is the path a
			// TypeScript worker actually takes.
			done <- run(context.Background(), nil, stdoutWriter, stdinReader)
		}()
		// A daemon that died during startup makes every pipe operation below block forever.  Report
		// what it said rather than waiting on a reader that is never coming.
		daemonAlive := func(operation string, run func() error) {
			GinkgoHelper()
			finished := make(chan error, 1)
			go func() { finished <- run() }()
			select {
			case err := <-finished:
				Expect(err).NotTo(HaveOccurred())
			case err := <-done:
				Expect(err).NotTo(HaveOccurred(), "the daemon exited during %s instead of serving it", operation)
				Fail(fmt.Sprintf("the daemon returned before it could serve %s", operation))
			case <-ctx.Done():
				Fail(fmt.Sprintf("timed out waiting for the daemon to serve %s", operation))
			}
		}
		params, err := json.Marshal(protocol.HandshakeRequest{ProtocolVersion: protocol.Version})
		Expect(err).NotTo(HaveOccurred())
		daemonAlive("the handshake request", func() error {
			return protocol.NewFramedWriter(stdinWriter).Write(protocol.Request{ID: 1, Method: "handshake", Params: params})
		})
		var response protocol.Response
		daemonAlive("the handshake response", func() error {
			return protocol.NewFramedReader(stdoutReader).Read(&response)
		})
		Expect(response.ID).To(Equal(uint64(1)))
		Expect(response.Error).To(BeNil())
		Expect(stdinWriter.Close()).To(Succeed())
		Eventually(done, 5*time.Second).Should(Receive(Succeed()))
		Expect(stdoutWriter.Close()).To(Succeed())
		Expect(stdoutReader.Close()).To(Succeed())
		Expect(stdinReader.Close()).To(Succeed())
	}, SpecTimeout(90*time.Second))

	Describe("mapping engine error codes onto the protocol", func() {
		It("gives every engine code an explicit mapping", func() {
			// Falling through to DRIVER_ERROR is silent: the client is told the daemon broke for a
			// failure the page caused.  A code added to the engine has to be classified here.
			for code := range engineErrorCodesInSource() {
				Expect(engineProtocolCodes).To(HaveKey(code), "engine.ErrorCode %q has no protocol counterpart in engineProtocolCodes", code)
			}
		})

		It("maps nothing the engine no longer defines", func() {
			declared := engineErrorCodesInSource()
			for code := range engineProtocolCodes {
				Expect(declared).To(HaveKey(code), "engineProtocolCodes maps %q, which the engine does not define", code)
			}
		})

		DescribeTable("converting an engine failure", func(code engine.ErrorCode, expected protocol.ErrorCode) {
			converted := engineRPCError(&engine.Error{Code: code, Operation: "evaluate", Message: "boom"})
			var protocolErr *protocol.ProtocolError
			Expect(errors.As(converted, &protocolErr)).To(BeTrue())
			Expect(protocolErr.Code).To(Equal(expected))
			Expect(protocolErr.Message).To(Equal("evaluate: boom"))
		},
			Entry("a page-level JavaScript error", engine.CodeJavaScript, protocol.CodeJavaScript),
			Entry("a script that will never parse", engine.CodeInvalidScript, protocol.CodeJavaScript),
			Entry("a navigation that landed on the wrong status", engine.CodeNavigation, protocol.CodeNavigation),
			Entry("an action the target refused", engine.CodeActionFailed, protocol.CodeTargetNotReady),
			Entry("an argument the caller got wrong", engine.CodeInvalidArgument, protocol.CodeInvalidArgument),
			Entry("a browser that never started", engine.CodeBrowserStart, protocol.CodeDriver),
			Entry("an unrecognized code", engine.ErrorCode("brand_new"), protocol.CodeDriver),
		)
	})
})

// engineErrorCodesInSource reads the engine's own declarations rather than a list kept here, which
// would go stale in exactly the way the mapping did.
func engineErrorCodesInSource() map[engine.ErrorCode]string {
	GinkgoHelper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "engine", "*.go"))
	Expect(err).NotTo(HaveOccurred())
	pattern := regexp.MustCompile(`(?m)^\s*(Code\w+)\s+ErrorCode\s+=\s+"([a-z_]+)"`)
	codes := map[engine.ErrorCode]string{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		source, err := os.ReadFile(path)
		Expect(err).NotTo(HaveOccurred())
		for _, match := range pattern.FindAllStringSubmatch(string(source), -1) {
			codes[engine.ErrorCode(match[2])] = match[1]
		}
	}
	Expect(codes).NotTo(BeEmpty(), "could not find the engine's ErrorCode declarations")
	return codes
}

func boolPointer(value bool) *bool { return &value }
