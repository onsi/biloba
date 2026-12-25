/*
Biloba builds on top of [chromedp] to bring stable, performant, automated browser testing to Ginkgo.  It embraces three principles:
  - Performance via parallelization
  - Stability via pragmatism
  - Conciseness via Ginkgo and Gomega

The godoc documentation you are reading now is meant to be a sparse reference.  To build a mental model for how to use Biloba please peruse the [documentation].

[chromedp]: https://github.com/chromedp/chromedp/
[documentation]: https://onsi.github.io/biloba
*/
package biloba

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/onsi/biloba/engine"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "embed"

	"github.com/jehiah/agentdetection"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/inspector"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
)

const BILOBA_VERSION = "0.29.0"

// minimumSupportedChromeMajor is the oldest Chrome major version Biloba's behavior is known to
// assume.  Biloba tracks (and CI continuously validates against) the latest stable Chrome, so this
// is a conservative *floor*, not a ceiling: we warn when the connected browser is older than this,
// but never when it is newer.  A newer Chrome breaking Biloba is our bug to fix, not the user's to
// work around - and warning on "newer than tested" would fire constantly given Chrome's ~4-week
// cadence.  Bump this only if a future change relies on a browser feature older Chromes lack.
const minimumSupportedChromeMajor = 120

// chromeMajorVersion parses the major version out of a Browser.getVersion product string such as
// "HeadlessChrome/150.0.7871.24" or "Chrome/150.0.7871.24".  Returns 0 when it can't (so callers
// treat an unparseable version as "don't warn" rather than guessing).
func chromeMajorVersion(product string) int {
	slash := strings.LastIndex(product, "/")
	if slash < 0 || slash == len(product)-1 {
		return 0
	}
	version := product[slash+1:]
	if dot := strings.Index(version, "."); dot >= 0 {
		version = version[:dot]
	}
	major, err := strconv.Atoi(version)
	if err != nil {
		return 0
	}
	return major
}

// warnIfChromeUnsupported reads the connected browser's version and, if it is older than
// minimumSupportedChromeMajor, prints a one-time warning with upgrade instructions.  It is
// best-effort: any probe/parse failure is silently ignored so a version check never breaks startup.
func warnIfChromeUnsupported(ginkgoT GinkgoTInterface, product string, highFidelity bool) {
	major := chromeMajorVersion(product)
	if major == 0 || major >= minimumSupportedChromeMajor {
		return
	}
	upgrade := "npx @puppeteer/browsers install chrome-headless-shell@stable"
	if highFidelity {
		upgrade = "update the Chrome Biloba launched (BILOBA_CHROME, or the Chrome found on your PATH) to the latest stable release"
	}
	ginkgoT.Printf("Biloba: detected Chrome %d, which is older than the minimum supported version (%d).\n"+
		"  Biloba tracks the latest stable Chrome; older versions may behave unexpectedly.\n"+
		"  Upgrade with: %s\n"+
		"  (or unset BILOBA_CHROME_HEADLESS_SHELL / clear a stale cached version, then retry).\n",
		major, minimumSupportedChromeMajor, upgrade)
}

// chromeRunReport is the value of the report entry SpinUpChrome adds: how many Chromes the run
// launched and how many parallel processes share them.  Ginkgo's console shows String(), and a report
// reader gets the JSON.
type chromeRunReport struct {
	Instances         int `json:"instances"`
	ParallelProcesses int `json:"parallelProcesses"`
}

func (r chromeRunReport) String() string {
	return fmt.Sprintf("%d Chrome %s for %d parallel %s", r.Instances, plural(r.Instances, "instance", "instances"), r.ParallelProcesses, plural(r.ParallelProcesses, "process", "processes"))
}

func plural(n int, singular, many string) string {
	if n == 1 {
		return singular
	}
	return many
}

// announceChrome says which Chrome SpinUpChrome launched, and nothing when the notice is empty.
// Ginkgo hides a passing suite-setup node's GinkgoWriter output, so the line goes in as a report
// entry that is always shown when the GinkgoT can add one.  The entry is named by the notice and
// carries how many Chromes the run launched as its value.
func announceChrome(ginkgoT GinkgoTInterface, notice string, instances, parallelProcesses int) {
	if notice == "" {
		return
	}
	if reporter, ok := ginkgoT.(interface {
		AddReportEntryVisibilityAlways(name string, args ...any)
	}); ok {
		reporter.AddReportEntryVisibilityAlways(notice, types.NewCustomCodeLocation("SpinUpChrome"), chromeRunReport{Instances: instances, ParallelProcesses: parallelProcesses})
		return
	}
	ginkgoT.Printf("%s\n", notice)
}

/*
GinkgoTInterface is the interface by which Biloba receives GinkgoT()
*/
type GinkgoTInterface interface {
	Name() string
	Helper()
	Fatal(args ...any)
	Fatalf(format string, args ...any)
	TempDir() string
	Logf(format string, args ...any)
	Failed() bool

	GinkgoRecover()
	DeferCleanup(args ...any)
	DeferOnFailure(args ...any)
	Print(args ...any)
	Printf(format string, args ...any)
	Println(a ...any)
	F(format string, args ...any) string
	Fi(indentation uint, format string, args ...any) string
	Fiw(indentation uint, maxWidth uint, format string, args ...any) string
	AddReportEntryVisibilityFailureOrVerbose(name string, args ...any)
	ParallelProcess() int
	ParallelTotal() int
	AttachProgressReporter(func() string) func()
	RenderTimeline() string
}

/*
ChromeConnection captures the details necessary for [ConnectToChrome] to connect to Chrome
*/
type ChromeConnection struct {
	WebSocketURL string
	WindowWidth  int
	WindowHeight int
	// HighFidelity is true when Chrome was spun up in full ("new") headless mode.  SpinUpChrome
	// sets it and ConnectToChrome reads it to decide whether the new-headless viewport workaround
	// is needed.
	HighFidelity bool
	// ChromeProduct is Chrome's product string (for example "HeadlessChrome/159.0.8154.59") and
	// ChromePath the executable Chrome reports running.  SpinUpChrome sets them for the failure
	// output; a connection assembled by hand may leave them empty.
	ChromeProduct string
	ChromePath    string
}

func (gc ChromeConnection) encode() []byte {
	data, _ := json.Marshal(gc)
	return data
}

/*
SpinUpOption configures how [SpinUpChrome] launches Chrome.  See [HighFidelityHeadless], [AutoInstallHeadlessShell], [HeadlessShellPath], [StartingWindowSize], [ChromeFlags], [ChromeSandbox], [ChromeSwiftShader], [ChromeGPU], and [ChromeInstances].
*/
type SpinUpOption func(*spinUpConfig)

type spinUpConfig struct {
	execAllocatorOptions []chromedp.ExecAllocatorOption
	highFidelity         bool
	autoInstall          bool
	headlessShellPath    string
	sandbox              *bool
	swiftShader          *bool
	gpu                  *bool
	instances            *int
}

/*
HighFidelityHeadless opts out of Biloba's default lightweight chrome-headless-shell and runs the full ("new") headless Chrome - the real browser - instead.

By default Biloba favors pragmatism over realism: it drives chrome-headless-shell, the lightweight //content-based headless build, which is dramatically faster and parallelizes across processes.  Pass HighFidelityHeadless to [SpinUpChrome] when you need the realism of the full browser (precise compositing/rendering, extensions, etc.) and are willing to pay for it in speed.

Biloba finds the full Chrome through the BILOBA_CHROME environment variable (a path to a Chrome or Chromium binary), then the usual install locations and PATH names for your OS.  A chromedp.ExecPath passed to [ChromeFlags] takes precedence over both.  If neither turns one up, chromedp's own search runs.

Read https://onsi.github.io/biloba/#headless-fidelity-chrome-headless-shell-by-default to learn more
*/
func HighFidelityHeadless() SpinUpOption {
	return func(c *spinUpConfig) { c.highFidelity = true }
}

/*
AutoInstallHeadlessShell tells [SpinUpChrome] to download chrome-headless-shell (via Chrome for Testing) into Biloba's cache if it cannot be found locally, instead of failing with installation instructions.  Biloba never downloads anything by default; opt in to auto-install for zero-config setups such as ephemeral CI.  Has no effect under [HighFidelityHeadless].

Read https://onsi.github.io/biloba/#headless-fidelity-chrome-headless-shell-by-default to learn more
*/
func AutoInstallHeadlessShell() SpinUpOption {
	return func(c *spinUpConfig) { c.autoInstall = true }
}

/*
HeadlessShellPath explicitly points Biloba at a chrome-headless-shell binary, bypassing the search.  You can also set the BILOBA_CHROME_HEADLESS_SHELL environment variable.

Read https://onsi.github.io/biloba/#headless-fidelity-chrome-headless-shell-by-default to learn more
*/
func HeadlessShellPath(path string) SpinUpOption {
	return func(c *spinUpConfig) { c.headlessShellPath = path }
}

/*
StartingWindowSize sets the default window size for all tabs.  Pass it to [SpinUpChrome].
*/
func StartingWindowSize(width int, height int) SpinUpOption {
	return func(c *spinUpConfig) {
		c.execAllocatorOptions = append(c.execAllocatorOptions, chromedp.WindowSize(width, height))
	}
}

/*
ChromeFlags passes raw [chromedp.ExecAllocatorOption] flags through to the Chrome process launched by [SpinUpChrome]:

	biloba.SpinUpChrome(GinkgoT(), biloba.ChromeFlags(chromedp.Flag("lang", "es")))

These come after most of Biloba's own flags and override them: chromedp.Flag("enable-unsafe-swiftshader", false) turns off the SwiftShader default that keeps WebGL working in headless Chrome.  Three of Biloba's choices come after them and win: the chrome-headless-shell path (use [HeadlessShellPath]), the --no-sandbox Biloba adds on its own (use [ChromeSandbox]), and --headless=false under BILOBA_INTERACTIVE.

Read https://onsi.github.io/biloba/#configuration to learn more, and https://onsi.github.io/biloba/#webgl-in-headless-chrome for the flag
*/
func ChromeFlags(options ...chromedp.ExecAllocatorOption) SpinUpOption {
	return func(c *spinUpConfig) {
		c.execAllocatorOptions = append(c.execAllocatorOptions, options...)
	}
}

/*
ChromeSandbox overrides SpinUpChrome's automatic decision about Chrome's OS sandbox on Linux.

On Linux, in a headless mode (the default chrome-headless-shell, or HighFidelityHeadless), SpinUpChrome automatically launches Chrome with --no-sandbox when the process is running as root, or when the kernel reports AppArmor is restricting unprivileged user namespaces (the state Ubuntu 23.10+, including GitHub's ubuntu-latest runner, ships by default) - both starve Chrome's sandbox of what it needs to start.  Headful Chrome, and every other OS, are left alone.

ChromeSandbox(true) forces the sandbox on - SpinUpChrome never adds --no-sandbox, even as root or under AppArmor restriction.  ChromeSandbox(false) forces it off - SpinUpChrome always adds --no-sandbox, on any OS or mode.  Chrome running with its sandbox off is less isolated from the host; only pass ChromeSandbox(false) when you understand that trade-off.  You can also force the sandbox off with ChromeFlags(chromedp.NoSandbox); ChromeSandbox exists mainly to force it on.

Read https://onsi.github.io/biloba/#running-chrome-without-its-sandbox-on-linux-ci to learn more
*/
func ChromeSandbox(enabled bool) SpinUpOption {
	return func(c *spinUpConfig) { c.sandbox = &enabled }
}

/*
ChromeSwiftShader overrides SpinUpChrome's default for --enable-unsafe-swiftshader, the switch that gives a GPU-less headless Chrome WebGL.

By default SpinUpChrome passes the switch in both headless modes (the default chrome-headless-shell, and HighFidelityHeadless) and leaves it off for headful Chrome.  ChromeSwiftShader(false) never passes it, so a headless Chrome with no GPU has no WebGL (except on Windows, where it falls back to the software renderer that is part of Direct3D 11); ChromeSwiftShader(true) passes it in any mode.  A raw [ChromeFlags] option still wins over both: ChromeFlags(chromedp.Flag("enable-unsafe-swiftshader", false)) removes the flag even after ChromeSwiftShader(true).

Read https://onsi.github.io/biloba/#webgl-in-headless-chrome to learn more
*/
func ChromeSwiftShader(enabled bool) SpinUpOption {
	return func(c *spinUpConfig) { c.swiftShader = &enabled }
}

/*
ChromeGPU opts in to hardware (GPU) WebGL rendering in headless Chrome by passing --enable-gpu.

It is off by default: on macOS and Windows, chrome-headless-shell renders WebGL in software (SwiftShader) even on a machine with a GPU.  ChromeGPU(true) lets it use the GPU, which is far faster for heavy scenes.  SwiftShader stays on as the fallback, so a machine with no GPU still gets WebGL.  GPU output differs from SwiftShader's, and between GPUs and drivers, so b.HaveScreenshot baselines recorded with it on will not match a machine without it.  On macOS and Windows full headless Chrome already uses the GPU; on Linux it may not, and ChromeGPU(true) turns it on.  A raw [ChromeFlags] option wins: ChromeFlags(chromedp.Flag("enable-gpu", false)) removes the flag even after ChromeGPU(true).

Read https://onsi.github.io/biloba/#webgl-in-headless-chrome to learn more
*/
func ChromeGPU(enabled bool) SpinUpOption {
	return func(c *spinUpConfig) { c.gpu = &enabled }
}

/*
ChromeInstances sets how many Chromes SpinUpChrome launches.  The Ginkgo parallel processes are spread across them round-robin: process p drives Chrome (p-1) mod n.

Without it the count is automatic: one Chrome per four parallel processes, at most one per eight CPU cores, and at least one - so a run of four or fewer processes, or a run on a machine with eight or fewer cores, keeps a single shared Chrome.  A headful run (BILOBA_INTERACTIVE) is automatically a single Chrome too.  ChromeInstances(n) asks for exactly n, clamped to the number of parallel processes (and at least 1) but not to the core cap.

Only a SpinUpChrome in a SynchronizedBeforeSuite, which serves every process, launches several; called anywhere else (a BeforeSuite on every process, or a spec) it launches one Chrome for its own process.

The BILOBA_CHROME_INSTANCES environment variable (a positive integer) overrides this option, unlike Biloba's other environment variables, because the right count is a property of the machine a run is on.  A value that is not a positive integer fails SpinUpChrome.

Read https://onsi.github.io/biloba/#running-several-chrome-instances to learn more
*/
func ChromeInstances(n int) SpinUpOption {
	return func(c *spinUpConfig) { c.instances = &n }
}

// emulateViewportMatchingScreen is a chromedp.EmulateViewportOption that, in addition to the layout
// viewport EmulateViewport already sets, overrides the emulated *screen* dimensions to match.  Full
// ("new") headless Chrome composites into a small virtual screen (default 800x600) regardless of the
// requested window size, and the compositor's trusted-input surface is clamped to that screen - so a
// plain SetDeviceMetricsOverride grows the layout viewport while leaving real wheel/scroll input to
// be silently dropped below the screen's bottom edge.  Growing the emulated screen to the viewport
// size lifts that clamp, keeping the layout viewport and the real input surface in agreement.
func emulateViewportMatchingScreen(p1 *emulation.SetDeviceMetricsOverrideParams, _ *emulation.SetTouchEmulationEnabledParams) {
	p1.ScreenWidth = p1.Width
	p1.ScreenHeight = p1.Height
}

// applyHighFidelityViewport (re)asserts the high-fidelity viewport emulation for this tab.  Full
// ("new") headless renders into a small virtual screen (default 800x600) regardless of the requested
// --window-size, so an un-emulated tab reports window.innerHeight well below the window height.  We
// EmulateViewport to the requested window dimensions (captured by SpinUpChrome) to give the tab the
// correct layout viewport, growing the emulated *screen* to match (emulateViewportMatchingScreen) so
// the compositor's real trusted-input surface extends to the full viewport - otherwise CDP
// wheel/scroll input is silently dropped below the small screen's bottom edge, making measurePoint's
// inViewport check lie to realistic-mode interactions.  The compositor surface is (re)sized from the
// device metrics in effect at page commit, so this must be re-applied after each navigation, not just
// once at connect time.  It is a no-op in the default chrome-headless-shell lane, which has no such
// clamp (and leaves WindowWidth/Height at 0).
func (b *Biloba) applyHighFidelityViewport() error {
	if !b.ChromeConnection.HighFidelity || b.ChromeConnection.WindowWidth <= 0 || b.ChromeConnection.WindowHeight <= 0 {
		return nil
	}
	return b.retryTransientCDP(func() error {
		return b.runEngine("apply the high-fidelity viewport emulation", func(ctx context.Context) error {
			return engine.EmulateViewportContext(ctx,
				b.ChromeConnection.WindowWidth,
				b.ChromeConnection.WindowHeight,
				emulateViewportMatchingScreen,
			)
		})
	})
}

// reassertViewportForCompositor re-applies the viewport emulation at this tab's *current* size after a
// navigation.  In high-fidelity mode the override itself survives a navigation (window.innerHeight
// stays put), but the compositor's trusted-input surface is only (re)sized from the device metrics in
// effect at page commit - so without re-asserting, real wheel/scroll input is silently dropped below
// the small virtual screen even though the layout viewport says the point is in view.  We re-apply at
// the current inner size (not the connect-time default) so a SetWindowSize done earlier in the spec is
// preserved.  A no-op in the default chrome-headless-shell lane.
func (b *Biloba) reassertViewportForCompositor() {
	if !b.ChromeConnection.HighFidelity || b.ChromeConnection.WindowWidth <= 0 || b.ChromeConnection.WindowHeight <= 0 {
		return
	}
	var width, height int64
	err := b.runEngine("measure the viewport", func(ctx context.Context) error {
		var err error
		width, height, err = engine.ViewportDimensionsContext(ctx)
		return err
	})
	if err != nil || width <= 0 || height <= 0 {
		return
	}
	_ = b.runEngine("re-apply the viewport emulation", func(ctx context.Context) error {
		return engine.EmulateViewportContext(ctx, int(width), int(height), emulateViewportMatchingScreen)
	})
}

// applyFocusEmulation makes this tab behave as though its page always holds the system focus.  An
// automated, headless Chrome window never actually has OS focus, and full ("new") headless Chrome - the
// high-fidelity lane, and what Chrome is steadily moving the default toward - gates focus/blur *event*
// dispatch on the page being focused: element.focus() still sets document.activeElement, but the focus
// and blur events never fire, so onBlur commit/validate handlers (the entire reason Blur exists) silently
// never run.  setFocusEmulationEnabled removes that gate.  It is a per-target setting, so every tab (root
// and spawned) must opt in; it is harmless in the chrome-headless-shell lane, which already treats its
// page as focused.
func (b *Biloba) applyFocusEmulation() error {
	return b.retryTransientCDP(func() error {
		return b.runEngine("enable focus emulation", func(ctx context.Context) error {
			return engine.SetFocusEmulationContext(ctx)
		})
	})
}

// locateFullChrome is a var so specs can drive the not-found path on a host that has Chrome installed.
var locateFullChrome = engine.LocateFullChrome

// launchAttemptTimeout is how long each of SpinUpChrome's launch attempts waits for Chrome's DevTools
// line.  Zero is engine.DefaultLaunchAttemptTimeout; specs shorten it (see export_test.go).
var launchAttemptTimeout time.Duration

func gooseConfigPath(process int) string {
	return fmt.Sprintf("./.biloba-config-%d", process)
}

/*
Call SpinUpChrome(GinkgoT()) to spin up a Chrome browser.  A large parallel run gets several Chromes (see [ChromeInstances]), and SpinUpChrome then returns the connection to process 1's Chrome.

Read https://onsi.github.io/biloba/#bootstrapping-biloba for details on how to set up your Ginkgo suite and use SpinUpChrome correctly
*/
func SpinUpChrome(ginkgoT GinkgoTInterface, options ...SpinUpOption) ChromeConnection {
	ginkgoT.Helper()
	cfg := &spinUpConfig{}
	for _, option := range options {
		option(cfg)
	}
	// Resolved first, so a bad BILOBA_CHROME_INSTANCES fails before anything is looked up or launched.
	instances, err := chromeInstanceCount(cfg, ginkgoT.ParallelTotal())
	if err != nil {
		ginkgoT.Fatalf("%s", err.Error())
		return ChromeConnection{}
	}

	// BILOBA_INTERACTIVE runs a real, visible browser, which is inherently high fidelity
	// (chrome-headless-shell cannot run headful).
	interactive := os.Getenv("BILOBA_INTERACTIVE") != ""
	if interactive {
		cfg.highFidelity = true
	}

	mode := engine.ChromeModeHeadlessShell
	switch {
	case interactive:
		mode = engine.ChromeModeHeadful
	case cfg.highFidelity:
		mode = engine.ChromeModeHeadless
	}

	// engine.LaunchChrome adds the profile directory and the time Chrome gets to print its DevTools
	// websocket URL.
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.WindowSize(1024, 768),
	)
	chromePath := ""
	if cfg.highFidelity {
		// Resolved here, not left to chromedp's own search, so this and the bilobad daemon pick the
		// same binary: chromedp's search knows nothing of BILOBA_CHROME.  It precedes the caller's
		// options so a chromedp.ExecPath passed through ChromeFlags still wins.
		if fullChromePath := locateFullChrome(""); fullChromePath != "" {
			chromePath = fullChromePath
			opts = append(opts, chromedp.ExecPath(fullChromePath))
		} else {
			ginkgoT.Printf("Biloba: found no full Chrome (set %s=/path/to/chrome to choose one); chromedp will use its own search unless ChromeFlags names a binary.\n", engine.FullChromeEnvVar)
		}
	}
	// Ahead of the caller's options, so ChromeFlags(chromedp.Flag("enable-unsafe-swiftshader", false))
	// turns it off.
	if engine.UnsafeSwiftShaderEnabled(mode, cfg.swiftShader) {
		opts = append(opts, chromedp.Flag(engine.UnsafeSwiftShaderFlag, true))
	}
	if engine.GPUEnabled(cfg.gpu) {
		opts = append(opts, chromedp.Flag(engine.GPUFlag, true))
	}
	opts = append(opts, cfg.execAllocatorOptions...)
	if interactive {
		opts = append(opts, chromedp.Flag("headless", false))
	}
	if sandboxDisabled, sandboxReason := engine.ChromeSandboxDisabled(mode, cfg.sandbox); sandboxDisabled {
		opts = append(opts, chromedp.NoSandbox)
		ginkgoT.Printf("Biloba: launching Chrome with --no-sandbox (%s)\n", sandboxReason)
	}

	if !cfg.highFidelity {
		// Default (pragmatic) mode: drive the lightweight chrome-headless-shell.
		shellPath, err := resolveHeadlessShellPath(ginkgoT, cfg)
		if err != nil {
			ginkgoT.Fatalf("%s", err.Error())
			return ChromeConnection{}
		}
		opts = append(opts, chromedp.ExecPath(shellPath))
		chromePath = shellPath
	}

	// Every Chrome's kill is registered before it starts, not once the launch returns: an interrupt
	// that arrives while we wait for the DevTools line abandons this node and runs its cleanup, and a
	// Chrome with no cleanup yet would outlive the suite.  A launch attempt that starts after the
	// cleanup ran is killed straight away.
	var killsLock sync.Mutex
	var kills []func()
	cleanedUp := false
	track := func(kill func()) {
		killsLock.Lock()
		done := cleanedUp
		if !done {
			kills = append(kills, kill)
		}
		killsLock.Unlock()
		if done {
			kill()
		}
	}
	ginkgoT.DeferCleanup(func() {
		killsLock.Lock()
		cleanedUp = true
		toKill := kills
		killsLock.Unlock()
		for _, kill := range toKill {
			kill()
		}
	})

	// Each Chrome gets the same allocator options and its own profile directory.  Launching several
	// at once is a start-up saving; launchChrome makes no Ginkgo calls beyond Logf, so failures still
	// reach ginkgoT.Fatalf below, on this goroutine.
	launches := make([]launchedChrome, instances)
	if instances == 1 {
		launches[0] = launchChrome(ginkgoT, cfg, mode, opts, chromePath, track)
	} else {
		var wg sync.WaitGroup
		for i := range launches {
			wg.Add(1)
			go func() {
				defer wg.Done()
				launches[i] = launchChrome(ginkgoT, cfg, mode, opts, chromePath, track)
			}()
		}
		wg.Wait()
	}

	// The cleanup ran while we waited: Ginkgo abandoned this node, and there is nothing left to report.
	killsLock.Lock()
	abandoned := cleanedUp
	killsLock.Unlock()
	if abandoned {
		return ChromeConnection{}
	}

	// We're connected; warn (once, here on the spin-up process) if this Chrome is too old.  Every
	// instance runs the same binary, so the first one speaks for all of them.
	if first := launches[0]; first.launched != nil {
		warnIfChromeUnsupported(ginkgoT, first.cc.ChromeProduct, cfg.highFidelity)
		announceChrome(ginkgoT, engine.ChromeNotice(mode, first.cc.ChromeProduct, first.cc.ChromePath), instances, ginkgoT.ParallelTotal())
	}
	for _, launch := range launches {
		if launch.err != nil {
			ginkgoT.Fatalf("failed to spin up chrome: %s", launch.err)
			return ChromeConnection{}
		}
	}

	// Process p drives Chrome (p-1) mod instances.  With one Chrome only this process's own file is
	// written, as ConnectToChrome falls back to process 1's file for any process without one.
	configs := map[string]ChromeConnection{}
	if instances == 1 {
		configs[gooseConfigPath(ginkgoT.ParallelProcess())] = launches[0].cc
	} else {
		for process := 1; process <= max(ginkgoT.ParallelTotal(), 1); process++ {
			configs[gooseConfigPath(process)] = launches[(process-1)%instances].cc
		}
	}
	ginkgoT.DeferCleanup(func() error {
		for _, launch := range launches {
			chromedp.Cancel(launch.launched.Context)
		}
		// The config files are throwaways; if something already removed one, that's success, not a
		// teardown failure (a missing file here has shown up intermittently under `ginkgo --repeat`).
		var removeErr error
		for path := range configs {
			if err := os.Remove(path); err != nil && !os.IsNotExist(err) && removeErr == nil {
				removeErr = err
			}
		}
		return removeErr
	})
	for path, cc := range configs {
		if err := os.WriteFile(path, cc.encode(), 0744); err != nil && instances > 1 {
			ginkgoT.Fatalf("failed to write %s: %s", path, err)
			return ChromeConnection{}
		}
	}
	if instances > 1 {
		ginkgoT.Printf("%s\n", engine.ChromeInstancesNotice(instances, ginkgoT.ParallelTotal()))
	}

	return launches[0].cc
}

// numCPU is the core count the automatic Chrome count is capped by; a seam for tests.
var numCPU = runtime.NumCPU

// spinUpServesEveryProcess reports whether SpinUpChrome is launching the run's shared Chromes: it is
// in a SynchronizedBeforeSuite, whose first function runs once, on process 1, for every process.
// Called anywhere else - a BeforeSuite, which runs on every process, or a spec - it launches a Chrome
// for its own process only, and must neither launch several nor write the other processes' files.
var spinUpServesEveryProcess = func() bool {
	return ginkgo.CurrentSpecReport().LeafNodeType == types.NodeTypeSynchronizedBeforeSuite
}

// chromeInstanceCount is how many Chromes SpinUpChrome launches, by the rule both clients share.
func chromeInstanceCount(cfg *spinUpConfig, parallelTotal int) (int, error) {
	if !spinUpServesEveryProcess() {
		parallelTotal = 1
	}
	// BILOBA_INTERACTIVE launches a visible browser, which the automatic count keeps to one Chrome.
	headful := os.Getenv("BILOBA_INTERACTIVE") != ""
	return engine.ChromeInstanceCount(parallelTotal, numCPU(), headful, cfg.instances, os.Getenv(engine.ChromeInstancesEnvVar))
}

// launchedChrome is one Chrome SpinUpChrome started.  launched is set whenever the process started,
// even when err says something after that went wrong; SpinUpChrome's cleanup kills it either way.
type launchedChrome struct {
	launched *engine.LaunchedChrome
	cc       ChromeConnection
	err      error
}

// launchChrome starts one Chrome with the given allocator options and connects to it once.  It makes
// no Ginkgo calls beyond Logf and so is safe to run concurrently; it hands each attempt's kill to
// track before that attempt starts Chrome, and the caller reports the error.
func launchChrome(ginkgoT GinkgoTInterface, cfg *spinUpConfig, mode engine.ChromeMode, opts []chromedp.ExecAllocatorOption, chromePath string, track func(kill func())) launchedChrome {
	result := launchedChrome{cc: ChromeConnection{HighFidelity: cfg.highFidelity, ChromePath: chromePath}}
	cc := &result.cc

	// NOTE: the first-contact probe below deliberately runs UNBOUNDED, unlike every command in cdp.go.
	// chromedp allocates the browser (and its target) lazily, inside the first chromedp.Run on a
	// context - so that Run's context OWNS the Chrome process, and cancelling it kills the browser.
	// Putting a deadline here does not bound a hang, it tears Chrome down mid-suite.  Browser start-up
	// has its own bound: LaunchChrome's per-attempt wait for the DevTools line.
	firstContact := engine.PingContext
	if cfg.highFidelity {
		// Full ("new") headless renders into a small virtual screen (default 800x600) regardless of
		// --window-size, so an un-emulated tab reports window.innerHeight well below the requested
		// height.  We capture the outer (requested) window dimensions here and have ConnectToChrome
		// EmulateViewport each tab back up to that size (see applyHighFidelityViewport).
		// chrome-headless-shell has no such virtual-screen clamp, so this probe and the EmulateViewport
		// workaround are skipped in the default mode.
		firstContact = func(ctx context.Context) error {
			outerWidth, outerHeight, err := engine.OuterWindowSizeContext(ctx)
			if err == nil && outerWidth > 0 && outerHeight > 0 {
				cc.WindowWidth = outerWidth
				cc.WindowHeight = outerHeight
			}
			return err
		}
	}

	// The other processes attach to this Chrome over its websocket, so it opens a debugging port (and
	// writes DevToolsActivePort, read below) rather than talking to us over a pipe.  A Chrome that
	// prints no DevTools line is killed, with anything still naming its profile, and launched once more.
	launched, err := engine.LaunchChrome(context.Background(), engine.LaunchOptions{
		ProfilePrefix:  "biloba-profile-",
		Allocator:      opts,
		AttemptTimeout: launchAttemptTimeout,
		Logf:           func(format string, args ...any) { ginkgoT.Printf("Biloba: "+format+"\n", args...) },
		Start:          firstContact,
		Track:          track,
	})
	if err != nil {
		result.err = err
		return result
	}
	result.launched = launched

	product, executable := engine.BrowserIdentity(launched.Context)
	if executable != "" {
		cc.ChromePath = executable
	}
	cc.ChromeProduct = product

	bs, err := os.ReadFile(filepath.Join(launched.Profile, "DevToolsActivePort"))
	if err != nil {
		result.err = err
		return result
	}
	components := strings.Split(string(bs), "\n")
	cc.WebSocketURL = fmt.Sprintf("ws://127.0.0.1:%s%s", components[0], components[1])
	return result
}

/*
BilobaConfigOptions are passed in to [ConnectToChrome] to configure a given connection to Chrome
*/
type BilobaConfigOption func(*Biloba)

// defaultAutomationScreenshotsDir is where failure screenshots are written, by default, when
// Biloba detects it's running under automation (CI or an AI agent) and neither the suite nor
// BILOBA_SCREENSHOTS_DIR specified a directory.  It is workspace-relative so CI can collect it
// (e.g. via actions/upload-artifact).
const defaultAutomationScreenshotsDir = "./biloba-screenshots"

// automationDetected reports whether Biloba is running in a non-interactive context - CI or under
// an AI coding agent - in which case the failure-artifact defaults flip to text-friendly output.
// It is a package var so the suite can pin it for deterministic tests (see export_test.go).
var automationDetected = func() bool {
	return os.Getenv("CI") != "" || agentdetection.IsAgent()
}

// boolArg resolves the variadic argument the boolean BilobaConfig options take: passing no
// argument means true (BilobaConfigFailureOutlines() enables outlines), while an explicit value
// is honored as-is (BilobaConfigFailureOutlines(false) disables them).
func boolArg(args []bool) bool {
	if len(args) > 0 {
		return args[0]
	}
	return true
}

/*
Pass BilobaConfigDebugLogging to [ConnectToChrome] to send all Chrome debug logging to the GinkgoWriter.

Like all the boolean BilobaConfig options it takes an optional bool: BilobaConfigDebugLogging() turns it on, BilobaConfigDebugLogging(false) turns it off.
*/
func BilobaConfigDebugLogging(enabled ...bool) func(*Biloba) {
	return func(b *Biloba) {
		b.debugLogging = boolArg(enabled)
	}
}

/*
Pass BilobaConfigWithChromeConnection to [ConnectToChrome] to provide your own [ChromeConnection] details
*/
func BilobaConfigWithChromeConnection(cc ChromeConnection) func(*Biloba) {
	return func(b *Biloba) {
		b.ChromeConnection = cc
	}
}

/*
Pass BilobaConfigFailureScreenshots to [ConnectToChrome] to control whether Biloba captures a screenshot of every tab on failure.

It is on by default; BilobaConfigFailureScreenshots(false) turns it off.
*/
func BilobaConfigFailureScreenshots(enabled ...bool) func(*Biloba) {
	return func(b *Biloba) {
		b.failureScreenshots = boolArg(enabled)
	}
}

/*
Pass BilobaConfigFailureOutlines to [ConnectToChrome] to control whether Biloba attaches a DOM outline of every tab on failure.

When a human is driving, outlines are off by default (the screenshot is the more useful artifact); under automation (CI or an AI agent) Biloba turns them on automatically.  Set this explicitly to override that default in either direction: BilobaConfigFailureOutlines() forces them on for an interactive run, BilobaConfigFailureOutlines(false) forces them off under automation.

See https://onsi.github.io/biloba/#failure-artifacts-humans-ci-and-agents for how the human/automation defaults are resolved.
*/
func BilobaConfigFailureOutlines(enabled ...bool) func(*Biloba) {
	return func(b *Biloba) {
		b.failureOutlines = boolArg(enabled)
		b.failureOutlinesSet = true
	}
}

/*
Pass BilobaConfigPollTrajectory to [ConnectToChrome] to control whether Biloba records the (elapsed, value) trajectory of polled reads and attaches the failing read's series to the failure block.

When an Eventually(...) over a polled read times out, the trajectory is the diagnosis: a flat line means the product computed a value once and never reconciled (a product bug, not a short timeout); a monotone approach means latency (it nearly made it); a dip-then-rebound means a late reflow shoved it back.  Biloba records the trajectory of every read that observes a value and compares it (a value matcher like [Biloba.HaveInnerText], a geometry matcher, [Biloba.EvaluateTo], [Biloba.GetJSValue]) and attaches the series belonging to the assertion that actually failed, run-length-collapsed so equal values fold into one row.  A read that passed - or a failure with no polled read behind it - gets no entry at all: an unrelated trajectory would be worse than none.

It is on by default; BilobaConfigPollTrajectory(false) turns it off.

See https://onsi.github.io/biloba/#failure-artifacts-humans-ci-and-agents for the rest of the failure block.
*/
func BilobaConfigPollTrajectory(enabled ...bool) func(*Biloba) {
	return func(b *Biloba) {
		b.pollTrajectory = boolArg(enabled)
	}
}

/*
Pass BilobaConfigFailureScreenshotsSize to [ConnectToChrome] to set the size for the screenshots generated on failure
*/
func BilobaConfigFailureScreenshotsSize(width, height int) func(*Biloba) {
	return func(b *Biloba) {
		b.failureScreenshotWidth = width
		b.failureScreenshotHeight = height
	}
}

/*
Pass BilobaConfigProgressReportScreenshots to [ConnectToChrome] to control whether Biloba emits screenshots when Progress Reports are requested.

A progress report can fire while its spec is still running, so the screenshot shows each tab's viewport as it stands and the page cannot tell it was taken.

It is on by default; BilobaConfigProgressReportScreenshots(false) turns it off.
*/
func BilobaConfigProgressReportScreenshots(enabled ...bool) func(*Biloba) {
	return func(b *Biloba) {
		b.progressReportScreenshots = boolArg(enabled)
	}
}

/*
Pass BilobaConfigProgressReportScreenshotSize to [ConnectToChrome] to set the size for the screenshots generated when a progress report is requested

This resizes each tab and then restores it, which a running spec's page can observe: a resize event fires and a responsive page may re-render.  The report says when it has done this.  Leave the size unset to keep progress reports from changing the page.
*/
func BilobaConfigProgressReportScreenshotSize(width, height int) func(*Biloba) {
	return func(b *Biloba) {
		b.progressReportScreenshotWidth = width
		b.progressReportScreenshotHeight = height
	}
}

/*
Pass BilobaConfigInlineScreenshots to [ConnectToChrome] to control whether Biloba emits inline-image escape sequences in failure and progress-report output.

It governs both the on-failure/progress-report screenshots and the diff image [Biloba.HaveScreenshot] draws under a failed visual comparison.

It is on by default (subject to terminal support) when a human is driving, and off under automation (CI or an AI agent).  BilobaConfigInlineScreenshots(false) suppresses the inline blob explicitly; BilobaConfigInlineScreenshots() forces it on even under automation.  When inline images are off, Biloba still captures screenshots and writes them to the configured directory (if any); the file path is printed to test output.  A visual comparison's written diagnosis - what changed, where, and by how much - is printed either way.

The BILOBA_INLINE_SCREENSHOTS=iterm|kitty|sixel|none environment variable selects (or disables, with "none") the inline-image protocol at runtime.

Read https://onsi.github.io/biloba/#capturing-screenshots for details.
*/
func BilobaConfigInlineScreenshots(enabled ...bool) func(*Biloba) {
	return func(b *Biloba) {
		b.inlineScreenshots = boolArg(enabled)
		b.inlineScreenshotsSet = true
	}
}

/*
Pass BilobaConfigScreenshotsToDir to [ConnectToChrome] to write failure screenshots to PNG files in the specified directory.
When set, each tab's screenshot is written to <dir>/screenshot-<spec>-<tab>.png on failure, and the absolute path is printed to the test output.
This is complementary to the inline imgcat path: both run when a dir is configured.
The directory is created if it does not already exist.

The BILOBA_SCREENSHOTS_DIR environment variable does the same thing at runtime (this option wins if both are set), and is also the way to point automation's default screenshots directory somewhere specific.

Read https://onsi.github.io/biloba/#capturing-screenshots for details.
*/
func BilobaConfigScreenshotsToDir(dir string) func(*Biloba) {
	return func(b *Biloba) {
		b.screenshotsDir = dir
	}
}

/*
Pass BilobaConfigScreenshotBaselinesDir to [ConnectToChrome] to tell [Biloba.HaveScreenshot] where the committed visual-regression baselines live.  It defaults to ./biloba-baselines.

Baselines are a different kind of file from failure screenshots: they are few, small, reviewed, and checked in, which is why they get their own directory instead of sharing the (gitignored) screenshots directory that the actual/diff artifacts are written to.

The BILOBA_SCREENSHOT_BASELINES_DIR environment variable does the same thing at runtime (this option wins if both are set).

Read https://onsi.github.io/biloba/#visual-assertions to learn more about visual assertions
*/
func BilobaConfigScreenshotBaselinesDir(dir string) func(*Biloba) {
	return func(b *Biloba) {
		b.baselinesDir = dir
	}
}

/*
Pass BilobaConfigScreenshotTolerance to [ConnectToChrome] to set the suite-wide default for how much of a [Biloba.HaveScreenshot] comparison may differ: at most fraction (0..1) of the compared pixels.  It defaults to 0 - exact.

This is the number worth tuning, once, for a whole suite; [Biloba.Tolerance] overrides it for a single assertion that genuinely needs different slack.

Read https://onsi.github.io/biloba/#visual-assertions to learn more about visual assertions
*/
func BilobaConfigScreenshotTolerance(fraction float64) func(*Biloba) {
	return func(b *Biloba) {
		b.screenshotTolerance.fraction = fraction
	}
}

/*
Pass BilobaConfigScreenshotChannelTolerance to [ConnectToChrome] to set the suite-wide default per-channel slack for [Biloba.HaveScreenshot]: a pixel only counts as differing when one of its R/G/B/A channels differs by more than delta.  It defaults to 0 - exact.

This is the antialiasing absorber; [Biloba.ChannelTolerance] overrides it for a single assertion.

Read https://onsi.github.io/biloba/#visual-assertions to learn more about visual assertions
*/
func BilobaConfigScreenshotChannelTolerance(delta int) func(*Biloba) {
	return func(b *Biloba) {
		b.screenshotTolerance.channel = delta
	}
}

/*
Call ConnectToChrome(GinkgoT()) to connect to a Chrome browser

Returns a *Biloba struct that you use to interact with the browser

Read https://onsi.github.io/biloba/#bootstrapping-biloba for details on how to set up your Ginkgo suite and use ConnectToChrome correctly
*/
func ConnectToChrome(ginkgoT GinkgoTInterface, options ...BilobaConfigOption) *Biloba {
	ginkgoT.Helper()
	b := newBiloba(ginkgoT)
	b.root = b

	for _, option := range options {
		option(b)
	}

	// Resolve the on-failure artifact policy from the environment, filling in only what the suite
	// left unconfigured (explicit options always win - each artifact knob is one-directional, so a
	// non-zero value means the user set it).  Interactive humans keep the defaults: inline
	// screenshots, no DOM outline.  Under automation (CI or an AI agent) the artifacts flip to
	// text-friendly output: outlines on, inline image blobs off (they're noise in a log), and
	// screenshots written to disk so they can be inspected/uploaded after the run.
	if automationDetected() {
		if !b.failureOutlinesSet {
			b.failureOutlines = true
		}
		if !b.inlineScreenshotsSet {
			b.inlineScreenshots = false
		}
	}
	if b.screenshotsDir == "" {
		if dir := os.Getenv("BILOBA_SCREENSHOTS_DIR"); dir != "" {
			b.screenshotsDir = dir
		} else if automationDetected() {
			b.screenshotsDir = defaultAutomationScreenshotsDir
		}
	}

	// Visual-regression baselines resolve the same explicit-option-wins way, but they always land
	// somewhere: unlike failure screenshots (which a human happily reads inline and never writes), a
	// baseline has to be a file, whether or not this is an automated run.
	if b.baselinesDir == "" {
		if dir := os.Getenv("BILOBA_SCREENSHOT_BASELINES_DIR"); dir != "" {
			b.baselinesDir = dir
		} else {
			b.baselinesDir = defaultScreenshotBaselinesDir
		}
	}
	b.updateScreenshots = b.truthyEnv("BILOBA_UPDATE_SCREENSHOTS")

	if b.ChromeConnection.WebSocketURL == "" {
		var cc ChromeConnection
		configFilePath := gooseConfigPath(ginkgoT.ParallelProcess())
		if _, err := os.Stat(configFilePath); err != nil {
			configFilePath = gooseConfigPath(1)
		}
		data, err := os.ReadFile(configFilePath)
		if err != nil {
			ginkgoT.Fatalf("failed to load ChromeConnection: %s", err)
			return nil
		}
		err = json.Unmarshal(data, &cc)
		if err != nil {
			ginkgoT.Fatalf("failed to decode ChromeConnection: %s", err)
			return nil
		}
		b.ChromeConnection = cc
	}
	var slowListenerf func(string, ...any)
	if b.debugLogging {
		slowListenerf = b.gt.Logf
	}
	allocatorContext, cancel := engine.NewRemoteAllocator(context.Background(), b.ChromeConnection.WebSocketURL, true, slowListenerf)
	b.gt.DeferCleanup(cancel)

	// Chrome 149+ rejects Target.createTarget with a browserContextId unless newWindow:true is used,
	// so we can't use chromedp.WithNewBrowserContext() directly. Instead we bootstrap a throwaway
	// default-context tab to initialize the Browser connection, then manually create the isolated
	// browser context and target, and attach via WithTargetID.
	var bootstrapOpts []chromedp.ContextOption
	if b.debugLogging {
		bootstrapOpts = append(bootstrapOpts,
			chromedp.WithDebugf(b.gt.Logf),
			chromedp.WithLogf(b.gt.Logf),
			chromedp.WithErrorf(b.gt.Logf),
		)
	}
	if err := b.bootstrapIsolatedTab(allocatorContext, bootstrapOpts); err != nil {
		ginkgoT.Fatalf("failed to connect to chrome: %s", err)
		return nil
	}
	// before the root's first setup command, as for every tab (see watchForTheTabClosing)
	if err := b.watchForTheTabClosing(); err != nil {
		ginkgoT.Fatalf("failed to watch the root tab: %s", err)
		return nil
	}

	// Give this root tab the high-fidelity viewport emulation (see applyHighFidelityViewport); a no-op
	// in the default chrome-headless-shell lane.
	if err := b.applyHighFidelityViewport(); err != nil {
		ginkgoT.Fatalf("failed to set initial window size: %s", err)
		return nil
	}

	// Make focus/blur events fire even though this headless tab never holds OS focus (see
	// applyFocusEmulation).
	if err := b.applyFocusEmulation(); err != nil {
		ginkgoT.Fatalf("failed to enable focus emulation: %s", err)
		return nil
	}

	// A connection assembled by hand, such as a hosted browser's, does not say which Chrome it reaches.
	if b.ChromeConnection.ChromeProduct == "" {
		product, executable := engine.BrowserIdentity(b.Context)
		b.ChromeConnection.ChromeProduct = product
		if b.ChromeConnection.ChromePath == "" {
			b.ChromeConnection.ChromePath = executable
		}
	}

	b.downloadDir = b.gt.TempDir()
	b.setUpListeners()

	b.lock.Lock()
	b.tabs[chromedp.FromContext(b.Context).Target.TargetID] = b
	b.lock.Unlock()

	b.gt.DeferCleanup(func() {
		if failure := b.runPendingCleanups(); failure != nil {
			panic(failure)
		}
	})

	return b
}

// connectAttempts is the total number of times bootstrapIsolatedTab tries to bring up the root tab
// before giving up (an initial attempt plus retries).  connectBackoffBase is the first retry's
// backoff ceiling; it doubles on each subsequent retry.
const (
	connectAttempts    = 4
	connectBackoffBase = 50 * time.Millisecond
)

// bootstrapIsolatedTab connects to Chrome and brings up this root tab's isolated browser context +
// target.  Each step is a CDP round-trip against the single shared Chrome and can fail transiently
// when many parallel processes connect at once, so we retry with exponential backoff + full jitter -
// the jitter de-correlates the retries of processes that collided together, so they stop colliding
// instead of retrying in lockstep.  On a failed attempt we cancel whatever we created (cancelling the
// bootstrap connection disposes the isolated browser context via WithDisposeOnDetach) so retries
// don't leak contexts or targets.  On success b is wired up and the surviving contexts are kept alive
// for the life of the spec; on exhaustion the last error is returned.
func (b *Biloba) bootstrapIsolatedTab(allocatorContext context.Context, bootstrapOpts []chromedp.ContextOption) error {
	var lastErr error
	for attempt := range connectAttempts {
		if attempt > 0 {
			// full jitter: a random wait in [0, base*2^(attempt-1))
			ceiling := connectBackoffBase << (attempt - 1)
			time.Sleep(time.Duration(rand.Int64N(int64(ceiling))))
		}

		// The throwaway tab is Biloba's to create, so it goes in the browser's window and takes no
		// focus, as cdproto's old constructor had it: chromedp now opens a window per tab, and leaves
		// focus to Chrome, which focuses a new target.  Creating it is also what brings the connection up.
		bootstrapCtx, cancelConnection := chromedp.NewContext(allocatorContext, bootstrapOpts...)
		created, err := chromedp.CallBrowser(bootstrapCtx, target.CreateTarget, target.CreateTargetParams{
			URL: "about:blank", NewWindow: new(false), Focus: new(false),
		})
		if err != nil {
			cancelConnection()
			lastErr = err
			continue
		}
		bootstrapTab, cancelBootstrapTab := chromedp.NewContext(bootstrapCtx, chromedp.WithTargetID(created.TargetID))
		// the tab closes (and chromedp waits for it) before the connection goes
		cancelBootstrap := func() { cancelBootstrapTab(); cancelConnection() }
		if err := engine.PingContext(bootstrapTab); err != nil {
			cancelBootstrap()
			lastErr = err
			continue
		}

		browserContextID, isolatedTargetID, err := newIsolatedBrowserContextAndTarget(bootstrapTab)
		if err != nil {
			cancelBootstrap()
			lastErr = err
			continue
		}

		tabCtx, cancelTab := tabContextFor(bootstrapCtx, isolatedTargetID, nil)
		b.Context = tabCtx
		if _, err := b.RunErr("1"); err != nil {
			cancelTab()
			cancelBootstrap()
			lastErr = err
			continue
		}
		// success - keep the bootstrap connection and isolated tab alive for the life of the spec
		// (LIFO cleanup: tab detaches first, then the bootstrap connection tears down)
		b.gt.DeferCleanup(cancelBootstrap)
		b.gt.DeferCleanup(cancelTab)
		b.targetID = chromedp.FromContext(b.Context).Target.TargetID
		b.browserContextID = browserContextID
		return nil
	}
	return lastErr
}

// retryTransientCDP retries an idempotent setup round-trip against the single shared Chrome using the
// same full-jitter backoff as bootstrapIsolatedTab.  These steps (viewport emulation, focus emulation,
// target-info lookup) are each a single CDP call that normally succeeds instantly, but under heavy
// parallel load any one can transiently fail - and because they sit *outside* the bootstrap retry, an
// un-retried failure surfaces as a spurious connect/tab-setup failure (and, in the failure-capturing
// test harness, a nil tab).  Returns nil on the first success, or the last error after exhausting
// attempts.  A tab that closed is not transient: the error is returned at once, since every attempt
// after it would be refused, or would wait on a target that will never answer.
func (b *Biloba) retryTransientCDP(fn func() error) error {
	var lastErr error
	for attempt := range connectAttempts {
		if attempt > 0 {
			ceiling := connectBackoffBase << (attempt - 1)
			time.Sleep(time.Duration(rand.Int64N(int64(ceiling))))
		}
		if lastErr = fn(); lastErr == nil {
			return nil
		}
		if b.targetGone() {
			return lastErr
		}
	}
	return lastErr
}

/*
Biloba is the main object provided by Biloba for interacting with Chrome.  You get an instance of Biloba when you [ConnectToChrome].  This instance is the reusable root tab and cannot be closed.

Any new tabs created or spawned while your tests run will be represented as different instances of Biloba.

To send commands to a particular tab you use the Biloba instance associated with that tab.

Read https://onsi.github.io/biloba/#parallelization-how-biloba-manages-browsers-and-tabs to build a mental model of how Biloba manages tabs
*/
/*
tabState is the mutable state a TAB owns, as distinct from the handle you hold onto that tab with.

It lives behind a pointer because every lightweight view - [Biloba.Realistic], [Biloba.WithTimeout],
[Biloba.Immediate], and the rest - is a shallow COPY of the Biloba struct (`nb := *b`).  A slice or a
bool declared on Biloba itself is copied by that clone, and both directions then break silently:

  - a handler registered through a view appends to the COPY's slice header, so it is registered
    nowhere and never fires (b.WithTimeout(d).HoldResponse(url) intercepting nothing);
  - a read through a view sees the list frozen at the instant the view was made, so a view held
    across a navigation returns a stale answer (rb.Dialogs(), or bilobaIsInstalled still reporting
    true after the page reloaded and took window._biloba with it).

Behind a pointer, a view and the tab it came from reach the same state - which is what every view's
documentation already promises ("it is the same tab").  `lock` is a *sync.Mutex for exactly this
reason; these fields simply hadn't followed it.  Note that go vet cannot catch a recurrence: its
copylocks check is what would otherwise flag `nb := *b`, and the pointer-valued mutex keeps it quiet.

Membership rule: this is what [Biloba.Prepare] resets - the per-spec state of one tab - plus
bilobaIsInstalled and bilobaAutoInstalled, which describe the tab and its page rather than the spec
and so survive Prepare.
*/
type tabState struct {
	// bilobaIsInstalled tracks whether window._biloba survives in the current page.  Not reset by
	// Prepare: it is invalidated by navigation, not by the spec boundary.
	bilobaIsInstalled bool

	// bilobaAutoInstalled records that Chrome accepted the standing "run biloba.js at the start of
	// every document" registration (see installBilobaOnEveryDocument), which is what lets a navigation
	// STOP invalidating bilobaIsInstalled: the next document already has _biloba before its own scripts
	// run.  False means the registration did not take, and the tab falls back to reinstalling after
	// each navigation.  Set once per tab, at setup, and carried through Prepare: the registration
	// belongs to the tab, not the spec.
	bilobaAutoInstalled bool

	downloads       map[string]*Download
	downloadHistory map[string]time.Time

	dialogHandlers []*DialogHandler
	dialogs        []*Dialog

	// resetting is true only while Prepare's closing about:blank navigation is unloading the page the
	// previous spec left behind.  A dialog raised by that navigation (a beforeunload) belongs to the
	// spec that just ended, so it is accepted silently rather than recorded against the next one.
	resetting bool

	// consoleErrors accumulates rendered console.error / console.assert messages seen on this tab so
	// attachFailureArtifactsIfFailed can replay them at the top of the failure block - the originating
	// error is usually the root cause and is otherwise buried in the streamed timeline.
	consoleErrors []string

	// consoleMessages and pageErrors are the bounded histories AllConsoleMessages and AllPageErrors
	// snapshot.
	consoleMessages []ConsoleMessage
	pageErrors      []PageError

	// userAgent is the user-agent override SetUserAgent last applied ("" for none), so the
	// DeferCleanup of a later call can restore it.
	userAgent string

	// userAgentAtSpecStart and windowAtSpecStart are the user agent and window size in effect when the
	// first call of this spec changed them: what a cleanup left to the next Prepare puts back.
	userAgentAtSpecStart *string
	windowAtSpecStart    *[2]int

	// emulation is the tab's environment emulation (SetGeolocation, SetLocale, SetTimezone,
	// SetNetworkState, SetCacheEnabled).  Prepare carries it over the reset so it can clear what a
	// spec leaked.
	emulation emulationState

	// permissions records SetPermissions by browser context.  Only the root tab's is used: a spawned
	// tab shares its opener's browser context, so the records live where every tab reaches them.
	// Prepare carries it over the reset too.
	permissions map[cdp.BrowserContextID]*permissionRecord

	// screencast is the recording StartScreencast has running on this tab, nil when none is.
	screencast *ScreencastRecording

	// clock is the page clock InstallClock installed on this tab, nil when none is.  Prepare reads it
	// before the reset to remove a clock whose spec-end cleanup did not land.
	clock *tabClock

	requests []*Request
	// requestsByID points at the latest record for each request ID (a redirect reuses the ID for its
	// next hop), so response and failure events can fill in that record's Status and Failure.
	requestsByID map[network.RequestID]*Request
	// inflight is the requests this tab has announced and not yet ended, shared with the engine so both
	// clients agree on what network idle means (including what a navigation cancels).
	inflight         engine.InflightTracker
	requestHandlers  []*requestHandler       // ordered, first-match-wins: stub / abort / modify-request
	responseHandlers []*ResponseModification // ordered, first-match-wins: modify-response (response stage)
	// rewrittenRequests maps a paused request whose URL a ModifyRequest rewrote to the URL the page
	// asked for, so its response stage can match response handlers against either URL.
	rewrittenRequests map[fetch.RequestID]string
	fetchEnabled      bool
}

// newTabState is the zero-state of a fresh tab, and is also exactly what Prepare resets a tab to.
// Keeping the two in one place means a field added here cannot be forgotten by Prepare.
func newTabState() *tabState {
	return &tabState{
		downloads:         map[string]*Download{},
		downloadHistory:   map[string]time.Time{},
		dialogHandlers:    []*DialogHandler{},
		dialogs:           Dialogs{},
		requestsByID:      map[network.RequestID]*Request{},
		rewrittenRequests: map[fetch.RequestID]string{},
	}
}

type Biloba struct {
	//Context is the underlying chromedp context.  Pass this in to chromedp to be take actions on this tab
	Context          context.Context
	gt               GinkgoTInterface
	ChromeConnection ChromeConnection

	targetID         target.ID
	browserContextID cdp.BrowserContextID

	lock  *sync.Mutex
	root  *Biloba
	tabs  map[target.ID]*Biloba
	close context.CancelFunc

	// frame is set on a frame handle (see frames.go) and nil on a tab.  frames and frameTargets are the
	// root's caches of the frame handles it has handed out and of its attachments to out-of-process
	// frame targets; Prepare discards both.
	frame        *frameScope
	frames       map[frameHandleKey]*Biloba
	frameTargets map[target.ID]*frameTarget

	// state is everything this TAB owns, as opposed to the handle you hold onto it with.  It lives
	// behind a pointer on purpose - see the note on tabState.
	state *tabState

	// crash records that Chrome told us this tab's renderer died (Inspector.targetCrashed or
	// Target.targetCrashed).  While it is set, commands fail at once with page_crashed instead of
	// waiting on a renderer that will never answer, and a command already waiting when the crash
	// arrives is interrupted (see runEngineIn).  Cleared by the next navigation, which gives the target
	// a fresh renderer.  It is set once per tab and never replaced, so reading it needs no lock, and it
	// survives Prepare: Prepare's own navigation is what clears it.  Frame handles use their tab's.
	crash *engine.CrashSignal
	// destroyed records that Chrome detached this tab's session: the tab closed, by itself, by its
	// opener, or by Close.  It is never cleared, since nothing brings a closed tab back.  While it is
	// set, every command, a navigation included, fails at once with tab_closed, and a command already
	// waiting when the tab closes is interrupted (see runEngineRecoveringIn).  Frame handles use their
	// tab's.
	destroyed *engine.CrashSignal
	// tabsWentAway, on the root, records that one of its tabs closed since the last Prepare, which then
	// sets the download behaviour again (see Prepare).
	tabsWentAway *atomic.Bool
	// pendingCleanups, on the root, holds the cleanups Ginkgo could not take when they were registered;
	// the next Prepare runs them (see deferCleanup).
	pendingCleanups []func()

	// realistic routes DOM interactions (Click/Hover) through real CDP input instead of the
	// fast atomic JS simulations.  Set on the lightweight view returned by Realistic().
	realistic bool

	// poll-config knobs set by Immediate()/WithTimeout()/WithPolling()/WithContext().  They ride the
	// shallow clone those return (like realistic) and are NOT reset by Prepare().  A nil pointer / false
	// means "unset" - polling methods then inherit Gomega's global Eventually defaults.
	immediate       bool
	timeout         *time.Duration
	pollingInterval *time.Duration
	pollingCtx      context.Context

	downloadDir string

	// The boolean failure-artifact knobs are stored positive-sense and default to their human
	// (interactive) values, set in newBiloba; ConnectToChrome adjusts them for automation.
	debugLogging                   bool // default false
	failureScreenshots             bool // default true
	failureOutlines                bool // default false
	failureOutlinesSet             bool // whether the suite set failureOutlines explicitly
	progressReportScreenshots      bool // default true
	inlineScreenshots              bool // default true (subject to terminal support)
	inlineScreenshotsSet           bool // whether the suite set inlineScreenshots explicitly
	failureScreenshotWidth         int
	failureScreenshotHeight        int
	progressReportScreenshotWidth  int
	progressReportScreenshotHeight int
	screenshotsDir                 string

	// Visual regression (see HaveScreenshot).  baselinesDir holds the committed baselines and is
	// resolved in ConnectToChrome; screenshotTolerance is the suite-wide default that a per-assertion
	// Tolerance/ChannelTolerance overrides; updateScreenshots is BILOBA_UPDATE_SCREENSHOTS.  All three
	// live on the root tab and are read through b.root.
	baselinesDir        string
	screenshotTolerance screenshotTolerance
	updateScreenshots   bool

	// media is this TARGET's emulated CSS media (see SetMedia and InColorSchemes).  Unlike the freeze
	// stylesheet, which lives in the page and dies with a navigation, emulation.SetEmulatedMedia is a
	// target-level override that outlives Navigate - so Prepare() clears it, but only when there is
	// something to clear (Prepare runs before every spec and an unconditional CDP round trip there is
	// not free).  It is a pointer so the shallow clone-with-a-flag views (Realistic() and friends) and
	// the tab's frame handles share the tab's one record instead of each getting a copy.
	media *mediaEmulation

	// boundary tells this tab's listener which events come from the page the last Prepare left behind
	// (see setUpListeners).  Only the root tab's is ever reset: Prepare closes every other tab.
	boundary *engine.DocumentBoundary

	// pollTrajectory opts a suite into recording the (elapsed, value) trajectory of polled reads and
	// attaching the failing read's series on failure (see BilobaConfigPollTrajectory).  On by default.
	pollTrajectory bool
	probes         *probeRecorder // the most-recent-polled-entity trajectory recorder for this tab

	// occlusions holds the most recent clicks this tab dispatched onto a covered element.  Always
	// recorded (one synchronous elementFromPoint inside the click's own snippet), rendered only when a
	// spec fails - plain Click stays occlusion-blind by design, this just leaves a trail.
	occlusions *occlusionRecorder

	// unreadableResponseBodies holds the most recent response-stage handler dispatches whose body
	// Chrome refused to hand over (or that otherwise failed to read) - see
	// engine.ReadInterceptedResponseBodyContext.  Rendered only when a spec fails.
	unreadableResponseBodies *unreadableResponseBodyRecorder
}

// inlineScreenshotsEnabled returns true when inline-image output should be
// emitted.  It respects the per-instance inlineScreenshots flag (cleared by
// BilobaConfigInlineScreenshots(false) or automation) and the package-level
// inlineImagesSupported helper (which checks BILOBA_INLINE_SCREENSHOTS / TERM_PROGRAM).
func (b *Biloba) inlineScreenshotsEnabled() bool {
	if !b.root.inlineScreenshots {
		return false
	}
	return inlineImagesSupported()
}

func (b *Biloba) GomegaString() string {
	if b.frame != nil {
		return fmt.Sprintf("Biloba Frame %p: %s (FrameID=%s, in TargetID=%s)", b, b.frameURL(), b.frame.id, b.targetID)
	}
	s := &strings.Builder{}
	if b.isRootTab() {
		s.WriteString("Root ")
	}
	title, _ := b.title()
	fmt.Fprintf(s, "Biloba Tab %p: %s (TargetID=%s, BrowserContextID=%s)", b, title, b.targetID, b.browserContextID)
	return s.String()
}

func newBiloba(ginkgoT GinkgoTInterface) *Biloba {
	b := &Biloba{
		gt:    ginkgoT,
		lock:  &sync.Mutex{},
		state: newTabState(),
		tabs:  map[target.ID]*Biloba{},

		frames:       map[frameHandleKey]*Biloba{},
		frameTargets: map[target.ID]*frameTarget{},

		failureScreenshots:        true,
		progressReportScreenshots: true,
		inlineScreenshots:         true,
		pollTrajectory:            true,
		probes:                    &probeRecorder{},
		occlusions:                &occlusionRecorder{},
		unreadableResponseBodies:  &unreadableResponseBodyRecorder{},
		media:                     &mediaEmulation{},
		boundary:                  &engine.DocumentBoundary{},
		crash:                     &engine.CrashSignal{},
		destroyed:                 &engine.CrashSignal{},
		tabsWentAway:              &atomic.Bool{},
	}
	return b
}

/*
The Chrome DevTools BrowserContextID() associated with this Biloba tab.

BrowserContextID is an isolation mechanism provided by Chrome DevTools - you may need to pass this in explicitly if you intend to make some low-level calls to chromedp.
*/
func (b *Biloba) BrowserContextID() cdp.BrowserContextID {
	b.guardConfig("BrowserContextID")
	return b.browserContextID
}

// nodesRefusingCleanup are the nodes Ginkgo refuses a DeferCleanup in.
const nodesRefusingCleanup = types.NodeTypeCleanupInvalid | types.NodeTypeCleanupAfterEach | types.NodeTypeCleanupAfterAll | types.NodeTypeCleanupAfterSuite |
	types.NodeTypeReportBeforeEach | types.NodeTypeReportAfterEach | types.NodeTypeReportBeforeSuite | types.NodeTypeReportAfterSuite

// ginkgoTakesCleanup reports whether Ginkgo would take a DeferCleanup now: it is running a node that
// accepts one.  Ginkgo exposes the running node only through the spec's events, so it is read there.
var ginkgoTakesCleanup = func() bool {
	events := ginkgo.CurrentSpecReport().SpecEvents
	for i := len(events) - 1; i >= 0; i-- {
		switch events[i].SpecEventType {
		case types.SpecEventNodeEnd:
			return false
		case types.SpecEventNodeStart:
			return !events[i].NodeType.Is(nodesRefusingCleanup | types.NodeTypesForOnFailure)
		}
	}
	return false
}

// deferCleanup registers cleanup with DeferCleanup when Ginkgo takes one, and otherwise leaves it for
// the next Prepare() to run.  Ginkgo exits the process on a DeferCleanup it refuses, and it refuses
// the one a method registers when the method runs in a cleanup, reporting or DeferOnFailure node.
func (b *Biloba) deferCleanup(cleanup func()) {
	b.deferRestore(cleanup, cleanup)
}

// deferRestore is deferCleanup for a cleanup that puts a value back.  What it puts back when it runs
// at the next Prepare, long after the spec's other cleanups, is queued: the value in effect when the
// spec began, not the one the call replaced.  A nil queued leaves the setting to Prepare, which resets it.
func (b *Biloba) deferRestore(cleanup, queued func()) {
	if ginkgoTakesCleanup() {
		b.gt.DeferCleanup(cleanup)
		return
	}
	if queued == nil {
		return
	}
	b.root.lock.Lock()
	b.root.pendingCleanups = append(b.root.pendingCleanups, queued)
	b.root.lock.Unlock()
}

// atSpecStart returns what slot holds, after filling it with current when this is the spec's first call.
func atSpecStart[T any](b *Biloba, slot **T, current T) T {
	b.lock.Lock()
	defer b.lock.Unlock()
	if *slot == nil {
		*slot = &current
	}
	return **slot
}

// runPendingCleanups runs, newest first, every cleanup deferCleanup could not hand to Ginkgo, and
// returns what the first one to fail panicked with, for the caller to raise once its own work is done.
func (b *Biloba) runPendingCleanups() (failure any) {
	b.root.lock.Lock()
	cleanups := b.root.pendingCleanups
	b.root.pendingCleanups = nil
	b.root.lock.Unlock()
	for i := len(cleanups) - 1; i >= 0; i-- {
		func() {
			defer func() {
				if r := recover(); r != nil && failure == nil {
					failure = r
				}
			}()
			cleanups[i]()
		}()
	}
	return failure
}

/*
Prepare() should be called before every spec.  It prepares the reusable Biloba tab for reuse.

Read https://onsi.github.io/biloba/#bootstrapping-biloba for details on how to set up your Ginkgo suite and use Prepare() correctly

Read https://onsi.github.io/biloba/#parallelization-how-biloba-manages-browsers-and-tabs to build a mental model of how Biloba manages tabs
*/
func (b *Biloba) Prepare() {
	if b.refusedOnFrame("Prepare") {
		return
	}
	b.guardConfig("Prepare")
	if !b.isRootTab() {
		return
	}
	// before the tabs they act on are closed
	if failure := b.runPendingCleanups(); failure != nil {
		defer panic(failure)
	}
	// From here on, whatever the previous spec's page does - a fetch the about:blank navigation below
	// aborts, the console output and request failures that follow - belongs to the previous spec, and
	// the listener drops it instead of attributing it to the next one.  See engine.DocumentBoundary.
	b.boundary.Reset()
	b.detachFrames()
	//close all tabs
	closedTargetIDs := []target.ID{}
	for _, tab := range b.AllTabs() {
		if !tab.isRootTab() {
			tid := chromedp.FromContext(tab.Context).Target.TargetID
			b.root.lock.Lock()
			delete(b.root.tabs, tid)
			b.root.lock.Unlock()
			tab.close()
			closedTargetIDs = append(closedTargetIDs, tid)
		}
	}
	if len(closedTargetIDs) > 0 {
		// Closing is async (see Close): wait until Chrome has truly destroyed these targets so a
		// fast-following spec's AllTabs() can't re-discover a dying tab and wedge attaching to it.
		b.waitUntilTargetsGone(closedTargetIDs)
	}
	// Closing a tab resets its browser context's download behaviour, so it is set again when this
	// Prepare closed tabs, or a tab closed by itself (a popup's window.close(), its opener closing it)
	// since the last one, which nothing else would set it again for.
	if wentAway := b.tabsWentAway.Swap(false); len(closedTargetIDs) > 0 || wentAway {
		b.configureDownloadBehavior()
	}

	// A tab whose renderer crashed fails every command but a navigation, so recover it before the
	// reset below sends any.  The crashed page's localStorage is not cleared: clearing it needs that
	// page's origin, and the crashed page is gone.
	if b.pageCrashed() {
		b.Navigate("about:blank")
	}

	b.lock.Lock()
	discardedResponseHandlers := b.state.responseHandlers
	wasFetchEnabled := b.state.fetchEnabled
	// Reset through the shared pointer, not by replacing it: every view of this tab holds the same
	// *tabState, and swapping in a new one would leave the views pointing at the old.  bilobaIsInstalled
	// and bilobaAutoInstalled are carried over deliberately: they describe the tab and its page, not the
	// spec.  Prepare navigates to about:blank, but the standing document-start registration survives it
	// (Prepare only removes the clock's script), so that page has _biloba too - and dropping
	// bilobaAutoInstalled would make every later navigation clear bilobaIsInstalled and re-send all of
	// biloba.js for nothing.
	installed, autoInstalled := b.state.bilobaIsInstalled, b.state.bilobaAutoInstalled
	emulation, permissions, clock := b.state.emulation, b.state.permissions, b.state.clock
	userAgent := b.state.userAgent
	*b.state = *newTabState()
	b.state.userAgent = userAgent // Chrome keeps it, so the next spec's cleanup restores it and not ""
	b.state.bilobaIsInstalled, b.state.bilobaAutoInstalled = installed, autoInstalled
	// carried over so resetBrowsingState can clear whatever emulation the previous spec leaked
	b.state.emulation, b.state.permissions = emulation, permissions
	b.lock.Unlock()

	// belt and braces with the DeferCleanup HoldResponse registers: a response held hostage by a
	// previous spec is a real Chrome Fetch pause, and disabling Fetch underneath one would wedge
	// the tab.  Force-release before we tear interception down.
	releaseHeldResponses(discardedResponseHandlers)

	// belt and braces with the DeferCleanup InstallClock registers
	b.removeLeakedClock(clock)

	// disable request interception if a previous spec stubbed requests, so the catch-all
	// pause doesn't carry into specs that don't stub - and restore the HTTP cache that
	// ensureFetchEnabled turned off (a cached response raises no Fetch event, so interception
	// would silently miss it)
	if wasFetchEnabled {
		_ = b.runEngine("disable network interception", func(ctx context.Context) error {
			return engine.DisableInterceptionContext(ctx)
		})
	}

	// The poll-time diagnostics are scoped to a spec: a detached-node signal or an occluded click
	// carried over from the previous spec would diagnose the wrong spec.  So they are cleared here, and
	// again on the way out of the spec, pass or fail.
	b.resetPollDiagnostics()
	b.gt.DeferCleanup(b.resetPollDiagnostics)

	// Failure callbacks run newest first, so the interactive pause is registered before the capture:
	// the artifacts are taken, then the suite waits for the user.
	if os.Getenv("BILOBA_INTERACTIVE") != "" {
		b.gt.DeferOnFailure(b.pauseForInteraction, ginkgo.NodeTimeout(interactivePauseTimeout))
	}
	if b.failureScreenshots || b.failureOutlines || b.describeChrome() != "" {
		// DeferOnFailure runs as soon as the failing node returns, before the spec's AfterEach and
		// cleanup nodes, so the artifacts show the page the spec failed on rather than whatever its
		// teardown left behind.
		b.gt.DeferOnFailure(b.captureFailureArtifacts, ginkgo.NodeTimeout(failureArtifactsTimeout))
	}
	if b.progressReportScreenshots {
		// read here because Ginkgo holds the lock Name takes while it queries reporters: a reporter that
		// calls Name waits out Ginkgo's deadline, and Ginkgo then discards what it returns
		specName := b.gt.Name()
		b.gt.DeferCleanup(b.gt.AttachProgressReporter(func() string { return b.progressReporter(specName) }))
	}

	// the root tab is reused between specs, so clear cookies and web storage (which otherwise
	// persist in the browser context / on the origin) to keep specs independent
	b.resetBrowsingState()

	// This navigation unloads whatever page the previous spec left behind - which raises that page's
	// beforeunload dialog, after the state reset above and inside the next spec's BeforeEach.  It would
	// otherwise show up as the new spec's first recorded dialog and print "you should add an explicit
	// dialog handler" against a spec that never opened a dialog.  Flag the reset so Prepare's own
	// dialog is accepted silently; see handleEventJavascriptDialogOpening.
	//
	// A side effect worth knowing when a spec misbehaves only on Linux: because of this navigation,
	// every spec's first page is a new site, and on Linux chrome-headless-shell a new site's first
	// rendered frame comes with a trusted mouse move to (0, 0) - so whatever sits in the top-left
	// corner gets :hover and its pointerover/mouseover handlers fire.  macOS and full Chrome don't do
	// it, and parking the mouse elsewhere beforehand doesn't stop it.  Left alone deliberately; the
	// pointer specs clear their event log after the first frames for this reason.
	b.lock.Lock()
	b.state.resetting = true
	b.lock.Unlock()
	defer func() {
		b.lock.Lock()
		b.state.resetting = false
		b.lock.Unlock()
	}()
	b.Navigate("about:blank")
}

/*
NewTab() creates a new browser tab and returns a Biloba instance pointing to it

Read https://onsi.github.io/biloba/#managing-tabs to learn more about managing tabs
*/
func (b *Biloba) NewTab() *Biloba {
	b.gt.Helper()
	if b.refusedOnFrame("NewTab") {
		return nil
	}
	b.guardConfig("NewTab")
	// registerTabFor returns nil if the freshly-created target can't be attached to.  A nil here is a
	// footgun - callers write b.NewTab().Navigate(...) - so retry with a brand-new target and, only if
	// every attempt fails, fail the spec with a clear message rather than return a nil tab that panics
	// on first use.
	for range newTabAttempts {
		_, tabTargetID, err := newIsolatedBrowserContextAndTarget(b.root.Context)
		if err != nil {
			b.gt.Fatalf("failed to create new tab: %s", err.Error())
			return nil
		}
		if tab := b.registerTabFor(tabTargetID, b.root.Context, true); tab != nil {
			return tab
		}
	}
	b.gt.Fatalf("failed to create new tab: the new target could not be attached to after %d attempts", newTabAttempts)
	return nil
}

/*
AllTabs() returns all Biloba tabs currently associated with the current spec

Read https://onsi.github.io/biloba/#managing-tabs to learn more about managing tabs
*/
func (b *Biloba) AllTabs() Tabs {
	b.guardConfig("AllTabs")
	targets, err := chromedp.Targets(b.root.Context)
	if err != nil {
		b.gt.Fatalf("Failed to list tabs:\n%s", err.Error())
	}
	return b.tabsFor(targets)
}

// tabsFor maps Chrome's targets to this spec's tabs, registering any tab the page spawned since the
// last look.
func (b *Biloba) tabsFor(targets []*target.Info) Tabs {
	tabs := Tabs{}
	for _, target := range targets {
		b.root.lock.Lock()
		tab, ok := b.root.tabs[target.TargetID]
		b.root.lock.Unlock()
		if !ok {
			// this may be a new tab we've never seen before - is it ours?
			opener := b.root.tabs[target.OpenerID]
			if opener != nil {
				tab = b.root.registerTabFor(target.TargetID, opener.Context, false)
				if tab == nil {
					continue
				}
			} else {
				continue
			}
		}
		tabs = append(tabs, tab)
	}
	return tabs
}

func (b *Biloba) isRootTab() bool {
	return b.root == b
}

/*
Close() closes a Biloba tab.  It is an error to call Close() on the reusable root tab.

There is one additional edge case in which Close() can return an error.  You can learn about it here: https://onsi.github.io/biloba/#going-the-extra-mile-for-stability

In short - if you have a test that involves both downloading files and tabs spawned by the browser (i.e. tabs that you didn't explicitly Create()) you should call:

	Eventually(tab.Close).Should(Succeed())
*/
func (b *Biloba) Close() error {
	if b.frame != nil {
		b.closeFrame()
		return nil
	}
	if b.isRootTab() {
		return fmt.Errorf("invalid attempt to close the root tab")
	}

	/*
		any tabs that share this tab's BrowserContextID will fail to download things when this tab is closed that is because we need to configure chrome's download behavior on each tab in order to be able to catch downloads however closing just one tab causes chrome to clear out that download behavior

		so...

		#1 we error if an active download is in place - users must Eventually(b.CloseTab).Should(Succeed())`
	*/
	if b.root.activeDownloadsShouldBlockTabFromClosing(b) {
		return fmt.Errorf("cannot close tab because another tab is actively downloading a file and closing this tab would cause that download to fail, please try again later")
	}
	targetID := chromedp.FromContext(b.Context).Target.TargetID
	b.root.lock.Lock()
	delete(b.root.tabs, targetID)
	b.root.lock.Unlock()
	b.close()
	/*
		Closing a tab is asynchronous: b.close() blocks only until Chrome acks Target.closeTarget
		(sub-millisecond), but Chrome keeps the target visible in Target.getTargets for a few tens of
		milliseconds while it tears down.  During that window AllTabs() would re-discover the dying
		target as a brand-new tab and try to attach to it - an attach that can wedge indefinitely.  So
		we block here until the target is truly gone, keeping Close() honest: once it returns, the tab
		will not resurface.
	*/
	b.root.waitUntilTargetGone(targetID)
	/*
		#2 we must reconfigure the download behavior for all tabs with this tab's browserContextID once this tab is closed
	*/
	b.root.configureDownloadBehaviorForAllTabsWithBrowserContextID(b.browserContextID)
	return nil
}

// targetOpTimeout bounds waiting for a closing tab to disappear, which can otherwise wedge on a
// target that is mid-teardown.  It is generous - the wait normally completes in tens of milliseconds
// - and only ever elapses for a target that is, in fact, going away.  Attaching during registration
// used to share this budget; it now has its own, see tabAttachTimeout.
const targetOpTimeout = 5 * time.Second

// A freshly created or app-spawned target can transiently fail (not wedge) its first attach under
// heavy parallel load.  registerTabFor retries the probe this many times - on the same context, so a
// healthy target is never cancelled/closed mid-recovery - before giving up.
const (
	tabProbeAttempts     = 3
	tabProbeRetryBackoff = 50 * time.Millisecond
)

// tabAttachTimeout bounds the attach probe in registerTabFor.  It is deliberately far more generous
// than targetOpTimeout: that one detects a target that is going away, an inherently local question,
// while this one waits on a brand-new target's first Runtime.evaluate - which contends with every
// other Ginkgo process driving the same shared Chrome.  Under -p in the full-headless lane a
// perfectly healthy attach can take seconds, and treating that as a wedge is not free: the target is
// discarded, and once all newTabAttempts are spent NewTab hands back the nil tab its own comment
// promises never to return, so b.NewTab().Navigate(...) panics on a nil receiver instead of failing
// with a message.  A true wedge still cannot be unblocked by a context timeout, so the watchdog has
// to stay - it just needs to be slow enough that only a real wedge trips it.  A var only so a spec can
// shrink it.
var tabAttachTimeout = 20 * time.Second

// attachAttemptReturned, when set, runs as an attach attempt in registerTabFor returns, before the
// probe records whether it attached.  It is the seam a spec uses to hold an attempt there while the
// watchdog gives up on it.
var attachAttemptReturned func()

// NewTab re-creates the target from scratch this many times if registration can't attach to it, so it
// never hands the caller a nil tab (which b.NewTab().Navigate(...) would panic on).
const newTabAttempts = 3

// waitUntilTargetGone polls Chrome until targetID is no longer reported by Target.getTargets,
// bounded by a generous deadline.  See Close() for why the post-close teardown window matters.
func (b *Biloba) waitUntilTargetGone(targetID target.ID) {
	b.waitUntilTargetsGone([]target.ID{targetID})
}

// waitUntilTargetsGone polls Chrome until none of targetIDs are reported by Target.getTargets.
// Callers close all the targets first and then wait once, so concurrent teardowns overlap and the
// wait costs ~one destruction window total rather than one per tab.
func (b *Biloba) waitUntilTargetsGone(targetIDs []target.ID) {
	remaining := map[target.ID]bool{}
	for _, id := range targetIDs {
		remaining[id] = true
	}
	deadline := time.Now().Add(targetOpTimeout)
	for len(remaining) > 0 {
		targets, err := chromedp.Targets(b.root.Context)
		if err != nil {
			return // root context is going away (e.g. suite teardown) - nothing left to wait for
		}
		present := map[target.ID]bool{}
		for _, t := range targets {
			present[t.TargetID] = true
		}
		for id := range remaining {
			if !present[id] {
				delete(remaining, id)
			}
		}
		if len(remaining) == 0 || time.Now().After(deadline) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// safeAllTabConsoleErrors gathers the console.error/console.assert messages captured across every tab
// so attachFailureArtifactsIfFailed can replay them at the top of the failure block.
func (b *Biloba) safeAllTabConsoleErrors(tabs Tabs) []string {
	out := []string{}
	for _, tab := range tabs {
		tab.lock.Lock()
		out = append(out, tab.state.consoleErrors...)
		tab.lock.Unlock()
	}
	return out
}

// failureArtifactsTimeout bounds captureFailureArtifacts.  A healthy capture takes well under a
// second per tab; the bound is for a wedged browser, whose calls would otherwise each wait out the
// 30s cdpTimeout backstop.
const failureArtifactsTimeout = 10 * time.Second

// interactivePauseTimeout bounds BILOBA_INTERACTIVE's pause, which lasts until the user hits ^C.  The
// suite's own --timeout still applies.
const interactivePauseTimeout = 24 * time.Hour

func (b *Biloba) pauseForInteraction(ctx context.Context) {
	fmt.Println(b.gt.F("{{red}}{{bold}}This spec failed and you are running in interactive mode.  Here's a timeline of the spec:{{/}}"))
	fmt.Println(b.gt.Fi(1, b.gt.Name()))
	fmt.Println(b.gt.Fi(1, b.gt.RenderTimeline()))

	fmt.Println(b.gt.F("{{red}}{{bold}}Biloba will now sleep so you can interact with the browser.  Hit ^C when you're done to shut down the suite{{/}}"))
	<-ctx.Done()
}

// allTabsIn is AllTabs bounded by ctx, for the failure capture: it returns the error rather than
// failing the spec, which has already failed.
func (b *Biloba) allTabsIn(ctx context.Context) (Tabs, error) {
	listCtx, cancel := context.WithCancel(b.root.Context)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	targets, err := chromedp.Targets(listCtx)
	if err != nil {
		return nil, err
	}
	return b.tabsFor(targets), nil
}

func (b *Biloba) describeChrome() string {
	return engine.DescribeChrome(b.ChromeConnection.ChromeProduct, b.ChromeConnection.ChromePath)
}

// captureFailureArtifacts is the on-failure callback Prepare registers with DeferOnFailure: Ginkgo
// calls it only when the spec fails, straight after the failing node and before any teardown.  It
// names the Chrome for every failure, and takes the artifacts when they are enabled.  ctx is the
// callback's; every call into Chrome is tied to it, so a capture that runs out of time stops instead
// of driving the browser while teardown runs.
func (b *Biloba) captureFailureArtifacts(ctx context.Context) {
	if chrome := b.describeChrome(); chrome != "" {
		b.gt.AddReportEntryVisibilityFailureOrVerbose("Chrome: " + chrome)
	}
	if !b.failureScreenshots && !b.failureOutlines {
		return
	}
	tabs, err := b.allTabsIn(ctx)
	if err != nil {
		b.gt.AddReportEntryVisibilityFailureOrVerbose(fmt.Sprintf("Failed to list tabs for the failure artifacts: %s", err.Error()))
		return
	}
	if consoleErrors := b.safeAllTabConsoleErrors(tabs); len(consoleErrors) > 0 {
		b.gt.AddReportEntryVisibilityFailureOrVerbose("Console errors logged before this failure", strings.Join(consoleErrors, "\n"))
	}
	if b.failureOutlines {
		for _, outline := range b.safeAllTabOutlines(ctx, tabs) {
			if outline.failure != "" {
				b.gt.AddReportEntryVisibilityFailureOrVerbose(outline.failure)
			} else {
				b.gt.AddReportEntryVisibilityFailureOrVerbose(fmt.Sprintf("DOM Outline for: '%s'", outline.title), outline.text)
			}
		}
	}
	for _, tab := range tabs {
		suffix := ""
		if !tab.isRootTab() {
			suffix = fmt.Sprintf(" for tab: %s", tab.targetID)
		}
		if b.pollTrajectory {
			// the detached-node diagnosis leads: it explains a failure that otherwise reads
			// identically to "that selector was never there"
			if detached := tab.probes.renderDetachedNode(); detached != "" {
				b.gt.AddReportEntryVisibilityFailureOrVerbose("Selector matched, then stopped matching"+suffix, detached)
			}
			if trajectory := tab.probes.render(); trajectory != "" {
				b.gt.AddReportEntryVisibilityFailureOrVerbose("Poll trajectory"+suffix, trajectory)
			}
		}
		if occluded := tab.occlusions.render(); occluded != "" {
			b.gt.AddReportEntryVisibilityFailureOrVerbose("Click dispatched onto a covered element"+suffix, occluded)
		}
		// a network handler that never ran is silently dead code - the spec fails downstream, at
		// whatever was waiting on it, and points nowhere near the registration that lost
		if shadowed := tab.renderShadowedHandlers(); shadowed != "" {
			b.gt.AddReportEntryVisibilityFailureOrVerbose("Network handler never ran (shadowed by an earlier handler)"+suffix, shadowed)
		}
		// a redirect's body (or one Biloba otherwise couldn't read) never reaches
		// Using/WithStatus/WithHeader/WithBody or a hold - this says why, and what Biloba did instead
		if unreadable := tab.unreadableResponseBodies.render(); unreadable != "" {
			b.gt.AddReportEntryVisibilityFailureOrVerbose("Network handler could not read a response body"+suffix, unreadable)
		}
	}
	if !b.failureScreenshots {
		return
	}
	for _, screenshot := range b.safeAllTabScreenshots(ctx, tabs, b.gt.Name(), b.failureScreenshotWidth, b.failureScreenshotHeight, engine.CaptureFullScreenshotContext) {
		if screenshot.failure != "" {
			b.gt.AddReportEntryVisibilityFailureOrVerbose(screenshot.failure)
		} else {
			inlineEnabled := b.inlineScreenshotsEnabled()
			if screenshot.filePath != "" {
				b.gt.Printf("Screenshot for '%s' written to: %s\n", screenshot.title, screenshot.filePath)
				if inlineEnabled {
					b.gt.AddReportEntryVisibilityFailureOrVerbose(fmt.Sprintf("Screenshot for: '%s'", screenshot.title), fmt.Sprintf("File: %s\n\n%s", screenshot.filePath, screenshot.imgcatScreenshot))
				} else {
					b.gt.AddReportEntryVisibilityFailureOrVerbose(fmt.Sprintf("Screenshot for: '%s'", screenshot.title), fmt.Sprintf("File: %s", screenshot.filePath))
				}
			} else if inlineEnabled {
				b.gt.AddReportEntryVisibilityFailureOrVerbose(fmt.Sprintf("Screenshot for: '%s'", screenshot.title), screenshot.imgcatScreenshot)
			} else {
				b.gt.AddReportEntryVisibilityFailureOrVerbose(fmt.Sprintf("Screenshot for: '%s'", screenshot.title), "(inline screenshots disabled; configure BilobaConfigScreenshotsToDir to save screenshot files)")
			}
		}
	}
}

// progressReporter fires while the spec is still running, so unlike a failure screenshot its capture
// must not change the page under the spec's assertions: it takes the viewport as it stands.  The one
// exception is a size the suite configured, which can only be honored by laying the page out at that
// size, so the report says it happened.
func (b *Biloba) progressReporter(specName string) string {
	out := &strings.Builder{}
	inlineEnabled := b.inlineScreenshotsEnabled()
	width, height := b.progressReportScreenshotWidth, b.progressReportScreenshotHeight
	if width > 0 && height > 0 {
		out.WriteString(b.gt.F("{{orange}}BilobaConfigProgressReportScreenshotSize: each tab was resized to %dx%d and back for these screenshots, and the page can observe that.{{/}}\n", width, height))
	}
	for _, screenshot := range b.safeAllTabScreenshots(context.Background(), b.AllTabs(), specName, width, height, engine.CaptureViewportScreenshotContext) {
		if screenshot.failure != "" {
			out.WriteString(b.gt.F("{{red}}" + screenshot.failure + "{{/}}\n"))
		} else {
			out.WriteString(b.gt.F("{{bold}}Screenshot for: '%s'{{/}}\n", screenshot.title))
			if inlineEnabled {
				out.WriteString(screenshot.imgcatScreenshot)
				out.WriteByte('\n')
			} else if screenshot.filePath != "" {
				out.WriteString(screenshot.filePath)
				out.WriteByte('\n')
			} else {
				out.WriteString("(inline screenshots disabled; configure BilobaConfigScreenshotsToDir to save screenshot files)\n")
			}
		}
	}
	return out.String()
}

// newIsolatedBrowserContextAndTarget creates a new isolated browser context and a target
// (tab) within it, returning both IDs. Chrome 149+ requires WithNewWindow(true) when
// creating a target in a non-default browser context.
func newIsolatedBrowserContextAndTarget(ctx context.Context) (cdp.BrowserContextID, target.ID, error) {
	browserContextID, targetID, err := engine.NewIsolatedTargetContext(ctx)
	return browserContextID, targetID, err
}

// tabContextFor attaches a chromedp context to targetID.  When the context ends - cancelled itself,
// or with its parent, as a spawned tab's does when the tab that opened it closes - it detaches and
// then closes the target, the pair chromedp's own cancellation sent before v0.21 (which now follows
// its close by polling Target.getTargets; Close and Prepare do their own waiting, see
// waitUntilTargetGone).  The context carries the tab's frame-world registry, which frame handles look
// their documents up in (see engine.NewTabContext).
//
// probe, when not nil, decides whether the target is this context's to close: a popup is closed only
// if one of the probe's attempts got as far as attaching it, as chromedp's own cancellation did.  A
// target Biloba created itself (nil) is always closed.
func tabContextFor(parent context.Context, targetID target.ID, probe *engine.AttachProbe) (context.Context, context.CancelFunc) {
	ctx, detach := engine.NewTabContext(parent, targetID)
	var once sync.Once
	closeTab := func() {
		once.Do(func() {
			detach() // waits for chromedp's detach, so the close follows it as it did
			if probe == nil {
				_ = engine.CloseTargetContext(parent, targetID)
				return
			}
			probe.Settle(func(attached bool) {
				if attached {
					_ = engine.CloseTargetContext(parent, targetID)
				}
			})
		})
	}
	context.AfterFunc(ctx, closeTab)
	return ctx, closeTab
}

// registerTabFor attaches a tab to targetID.  created says Biloba created the target (NewTab), so it
// is closed whatever happens; a tab the page spawned is closed only once it has been attached.
func (b *Biloba) registerTabFor(targetID target.ID, parent context.Context, created bool) *Biloba {
	b.gt.Helper()
	// runs the attempts below and records whether one attached the target
	probe := &engine.AttachProbe{}
	closeOnlyIfAttached := probe
	if created {
		closeOnlyIfAttached = nil
	}
	c, cancel := tabContextFor(parent, targetID, closeOnlyIfAttached)
	newG := newBiloba(b.gt)
	newG.Context = c
	newG.ChromeConnection = b.ChromeConnection
	newG.downloadDir = b.downloadDir
	newG.root = b.root
	newG.pollTrajectory = b.root.pollTrajectory
	newG.close = cancel

	// Probe the target to force chromedp to attach (Runtime.Enable et al.).  Two failure modes need
	// different handling:
	//   - The attach *wedges*: this only happens for a target that is mid-teardown, and a context
	//     timeout can't unblock it (chromedp binds the target listener to the first Run's context), so
	//     we watchdog it and, on timeout, cancel() to unblock the wedged Run and discard the target.
	//     cancel() abandons the dead attach; it closes the target only if it was ours or got attached.
	//   - The attach *errors* quickly: under heavy parallel load a healthy, live target can transiently
	//     fail the probe.  Retrying on the same context recovers it.  Crucially we do NOT cancel()
	//     between attempts: once attach has succeeded, cancel() *closes* the (healthy) target out from
	//     under the caller - which is exactly how a slow-but-live spawned tab would silently vanish from
	//     AllTabs().  We only cancel() after exhausting the retries (a target that truly won't attach).
	var probeErr error
	for attempt := range tabProbeAttempts {
		if attempt > 0 {
			time.Sleep(tabProbeRetryBackoff)
		}
		probeDone := probe.Try(c, func() error {
			_, err := newG.RunErr("1")
			if attachAttemptReturned != nil {
				attachAttemptReturned()
			}
			return err
		})
		select {
		case probeErr = <-probeDone:
			// got a result: nil => attached; non-nil => transient, retry on the same context
		case <-time.After(tabAttachTimeout):
			cancel()
			return nil
		}
		if probeErr == nil {
			break
		}
		if engine.TargetGone(c) {
			// it closed under the attach (a popup closing itself): another attempt would wait on nothing
			cancel()
			return nil
		}
	}
	if probeErr != nil {
		cancel()
		return nil
	}
	if ctx := chromedp.FromContext(newG.Context); ctx == nil || ctx.Target == nil {
		cancel()
		return nil
	}
	newG.targetID = chromedp.FromContext(newG.Context).Target.TargetID

	// The tab can close while it is set up (a popup closing itself), and nothing answers a command sent
	// to a session Chrome has detached.  So it is watched before its first setup command (the watch
	// also sees a detach from before it), every setup command goes through runEngine, which bounds it
	// and refuses or interrupts it once the tab has closed, and a tab that closes before it is
	// registered is skipped, as one that will not attach is.
	if err := newG.watchForTheTabClosing(); err != nil || newG.targetGone() {
		cancel()
		return nil
	}
	var browserContextID cdp.BrowserContextID
	err := newG.retryTransientCDP(func() error {
		return newG.runEngine("look up the tab's browser context", func(ctx context.Context) error {
			var infoErr error
			browserContextID, infoErr = engine.TargetBrowserContextContext(ctx)
			return infoErr
		})
	})
	if err != nil {
		cancel()
		return nil
	}

	newG.browserContextID = browserContextID
	// Match the root tab: make focus/blur events fire on this tab too (see applyFocusEmulation).  On a
	// persistent failure discard the tab rather than register a half-configured one - NewTab retries
	// with a fresh target and AllTabs re-polls, so the caller still converges (or fails cleanly).
	if err := newG.applyFocusEmulation(); err != nil {
		cancel()
		return nil
	}
	newG.setUpListeners()
	if newG.targetGone() {
		cancel()
		return nil
	}

	b.root.lock.Lock()
	b.root.tabs[newG.targetID] = newG
	b.root.lock.Unlock()

	return newG
}

//go:embed biloba.js
var bilobaJS string

// bilobaReloads counts full sends of biloba.js into a page (reloadBiloba), so a spec can pin that a
// navigation does not cost one.  See BilobaReloadsForTest.
var bilobaReloads atomic.Int64

func (b *Biloba) handleEventFrameNavigated(ev *page.EventFrameNavigated) {
	b.lock.Lock()
	defer b.lock.Unlock()
	// Chrome never reports the requests a navigation cancels, so they leave the in-flight set here
	b.state.inflight.FrameNavigated(ev.Frame)
	// The new document already has _biloba when Chrome is running it at document start for us, so the
	// install survives the navigation and re-sending the script would be pure waste.  Only a tab whose
	// registration did not take has to reinstall.
	if !b.state.bilobaAutoInstalled {
		b.state.bilobaIsInstalled = false
	}
	// A frame navigated, so this target has a live renderer again - whatever crash we recorded is over.
	b.crash.Clear()
}

// handleEventFrameAttached tells the in-flight set where a frame sits, so a navigation of its parent
// can drop the frame's requests too.
func (b *Biloba) handleEventFrameAttached(ev *page.EventFrameAttached) {
	b.lock.Lock()
	defer b.lock.Unlock()
	b.state.inflight.FrameAttached(ev.FrameID, ev.ParentFrameID)
}

// handleEventFrameDetached drops the requests of a frame that is gone.  Chrome reports the requests of
// a removed iframe as failed, so this is a backstop rather than the fix a navigation needs.
func (b *Biloba) handleEventFrameDetached(ev *page.EventFrameDetached) {
	b.lock.Lock()
	defer b.lock.Unlock()
	b.state.inflight.FrameDetached(ev.FrameID)
}

// handleEventTargetCrashed records that this tab's renderer died, which interrupts the commands
// waiting on it and fails later ones with page_crashed (see runEngineIn and diagnoseCDPError).
// window._biloba died with the page, so the install flag goes with it.
func (b *Biloba) handleEventTargetCrashed(_ *inspector.EventTargetCrashed) {
	b.lock.Lock()
	defer b.lock.Unlock()
	b.crash.Mark()
	b.state.bilobaIsInstalled = false
}

func (b *Biloba) ensureBiloba() {
	b.lock.Lock()
	installed := b.state.bilobaIsInstalled
	b.lock.Unlock()
	if installed {
		return
	}
	b.reloadBiloba()
}

func (b *Biloba) reloadBiloba() {
	bilobaReloads.Add(1)
	b.run(bilobaJS)
	b.lock.Lock()
	b.state.bilobaIsInstalled = true
	b.lock.Unlock()
}
