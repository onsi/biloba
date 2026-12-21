package biloba

import (
	"context"
	"encoding/json"
	"time"

	"github.com/onsi/biloba/engine"
)

// CapOutlineForTest exposes capOutlineWithCap so that outline_test.go can
// exercise the truncation path with a small byte cap.
func CapOutlineForTest(s string, maxBytes int) string {
	return capOutlineWithCap(s, maxBytes)
}

// InlineImagesSupportedForTest exposes inlineImagesSupported for screenshots_test.go.
func InlineImagesSupportedForTest() bool {
	return inlineImagesSupported()
}

// InlineScreenshotsEnabledForTest exposes inlineScreenshotsEnabled for screenshots_test.go.
func (b *Biloba) InlineScreenshotsEnabledForTest() bool {
	return b.inlineScreenshotsEnabled()
}

// SanitizeForFilenameForTest exposes sanitizeForFilename for use in screenshots_test.go.
func SanitizeForFilenameForTest(s string) string {
	return sanitizeForFilename(s)
}

// LocateHeadlessShellForTest exposes locateHeadlessShell for headless_shell_test.go.
func LocateHeadlessShellForTest(explicit string) string {
	return locateHeadlessShell(explicit)
}

// HeadlessShellBinaryNameForTest exposes the shared platform-specific shell name.
func HeadlessShellBinaryNameForTest() string {
	return headlessShellBinaryName()
}

// HeadlessShellInstructionsForTest exposes headlessShellInstructions for headless_shell_test.go.
func HeadlessShellInstructionsForTest() string {
	return headlessShellInstructions()
}

// ChromeMajorVersionForTest exposes chromeMajorVersion for headless_shell_test.go.
func ChromeMajorVersionForTest(product string) int {
	return chromeMajorVersion(product)
}

// MinimumSupportedChromeMajorForTest exposes minimumSupportedChromeMajor for headless_shell_test.go.
func MinimumSupportedChromeMajorForTest() int {
	return minimumSupportedChromeMajor
}

// InstallHeadlessShellForTest exposes installHeadlessShell for headless_shell_test.go.
func InstallHeadlessShellForTest() (string, error) {
	return installHeadlessShell()
}

// SetHeadlessShellResolverForTest replaces the engine resolver for deterministic adapter specs.
func SetHeadlessShellResolverForTest(resolver func(context.Context, string, bool) (string, bool, error)) func() {
	previous := resolveHeadlessShell
	resolveHeadlessShell = resolver
	return func() { resolveHeadlessShell = previous }
}

// ResolveHeadlessShellForTest exercises the public Go adapter's error and progress behavior.
func ResolveHeadlessShellForTest(ginkgoT GinkgoTInterface, explicit string, autoInstall bool) (string, error) {
	return resolveHeadlessShellPath(ginkgoT, &spinUpConfig{headlessShellPath: explicit, autoInstall: autoInstall})
}

// SandboxDecisionForTest applies the given SpinUpOptions (ChromeSandbox among them) to a fresh
// spinUpConfig exactly as SpinUpChrome does, then feeds the result to engine.ChromeSandboxDisabled
// for the given mode - proving ChromeSandbox reaches the same decision SpinUpChrome consults,
// without actually launching a browser.
func SandboxDecisionForTest(mode engine.ChromeMode, options ...SpinUpOption) (disabled bool, reason string) {
	cfg := &spinUpConfig{}
	for _, option := range options {
		option(cfg)
	}
	return engine.ChromeSandboxDisabled(mode, cfg.sandbox)
}

// SafeAllTabScreenshotsForTest exposes safeAllTabScreenshots for integration tests.
func (b *Biloba) SafeAllTabScreenshotsForTest(width, height int) []TabScreenshotForTest {
	shots := b.safeAllTabScreenshots(context.Background(), b.AllTabs(), b.gt.Name(), width, height, engine.CaptureFullScreenshotContext)
	out := make([]TabScreenshotForTest, len(shots))
	for i, s := range shots {
		out[i] = TabScreenshotForTest{Title: s.title, FilePath: s.filePath, Failure: s.failure, ImgcatScreenshot: s.imgcatScreenshot}
	}
	return out
}

// ProgressReporterForTest renders what Ginkgo gets from Biloba's progress reporter.
func (b *Biloba) ProgressReporterForTest() string { return b.progressReporter(b.gt.Name()) }

// FailureArtifactConfigForTest exposes the resolved on-failure artifact configuration
// (after options and environment-driven policy are applied) for screenshots_test.go.
func (b *Biloba) FailureArtifactConfigForTest() (failureOutlines, failureScreenshots, inlineScreenshots bool, screenshotsDir string) {
	return b.failureOutlines, b.failureScreenshots, b.inlineScreenshots, b.screenshotsDir
}

// DefaultAutomationScreenshotsDirForTest exposes the automation default directory constant.
func DefaultAutomationScreenshotsDirForTest() string {
	return defaultAutomationScreenshotsDir
}

// SetAutomationDetectedForTest overrides the CI/agent detector so tests can pin a deterministic
// mode regardless of the environment they happen to run in.  It returns a restore func.
func SetAutomationDetectedForTest(fn func() bool) func() {
	prev := automationDetected
	automationDetected = fn
	return func() { automationDetected = prev }
}

// SetNavigationTimeoutForTest overrides navigationTimeout so navigation_test.go can exercise the
// wedged-navigation path without waiting the full production bound.  Returns a restore func.
func SetNavigationTimeoutForTest(d time.Duration) func() {
	prev := navigationTimeout
	navigationTimeout = d
	return func() { navigationTimeout = prev }
}

// SetLaunchAttemptTimeoutForTest shortens how long each SpinUpChrome launch attempt waits for
// Chrome's DevTools line, so a spec can drive the retry with a Chrome that never prints one.
// Returns a restore func.
func SetLaunchAttemptTimeoutForTest(d time.Duration) func() {
	prev := launchAttemptTimeout
	launchAttemptTimeout = d
	return func() { launchAttemptTimeout = prev }
}

// SetCDPTimeoutsForTest shrinks the CDP backstop deadlines (see cdp.go) so cdp_test.go can exercise
// the wedged-Chrome path in milliseconds instead of waiting out the production bounds.  Returns a
// restore func.
func SetCDPTimeoutsForTest(command time.Duration, await time.Duration) func() {
	prevCommand, prevAwait := cdpTimeout, cdpAwaitTimeout
	cdpTimeout, cdpAwaitTimeout = command, await
	return func() { cdpTimeout, cdpAwaitTimeout = prevCommand, prevAwait }
}

// SetWedgedCDPForTest overrides the wedge-injection seam so cdp_test.go can simulate a Chrome that
// accepts a command and never answers - without actually wedging a renderer, which would peg a CPU
// for the rest of the run.  Returns a restore func.
func SetWedgedCDPForTest(fn func() bool) func() {
	return SetWedgedCDPWhenForTest(func(string) bool { return fn() })
}

// SetWedgedCDPWhenForTest is SetWedgedCDPForTest for the commands fn picks by what they do (the
// description runEngine is given: "look up the tab's browser context").  Returns a restore func.
func SetWedgedCDPWhenForTest(fn func(what string) bool) func() {
	prev := simulateWedgedCDP
	simulateWedgedCDP = fn
	return func() { simulateWedgedCDP = prev }
}

// PageCrashedForTest exposes this tab's Inspector.targetCrashed flag for cdp_test.go.
func (b *Biloba) PageCrashedForTest() bool { return b.pageCrashed() }

// TabClosedForTest reports whether Biloba has seen Chrome detach this tab, for tabs_test.go.
func (b *Biloba) TabClosedForTest() bool { return b.destroyedSignal().Crashed() }

// SetTransientReadErrorForTest overrides the location()/title() read-error injection seam so
// navigation_test.go can simulate the transient CDP error a live navigation can legitimately throw
// (e.g. a target swapped mid-navigation) without reproducing the underlying race.  Returns a restore
// func.
func SetTransientReadErrorForTest(fn func() error) func() {
	prev := simulateTransientReadError
	simulateTransientReadError = fn
	return func() { simulateTransientReadError = prev }
}

// SafeAllTabConsoleErrorsForTest exposes safeAllTabConsoleErrors for logging_test.go - the captured
// console.error/console.assert messages Biloba replays at the top of the failure block.
func (b *Biloba) SafeAllTabConsoleErrorsForTest() []string {
	return b.safeAllTabConsoleErrors(b.AllTabs())
}

// DetachedNodeNoteForTest exposes the poll-trajectory recorder's detached-node annotation (the
// "matched N× then stopped matching" signal) for dom_test.go.
func (b *Biloba) DetachedNodeNoteForTest() string {
	return b.probes.renderDetachedNode()
}

// PollTrajectoryForTest exposes the poll-trajectory recorder's rendered value series - exactly what
// attachFailureArtifactsIfFailed would put under "Poll trajectory" - for probe_trajectory_test.go.
func (b *Biloba) PollTrajectoryForTest() string {
	return b.probes.render()
}

// OccludedClicksNoteForTest exposes this tab's recorded occluded-click notes for interactions_test.go.
func (b *Biloba) OccludedClicksNoteForTest() string {
	return b.occlusions.render()
}

// ResetPollDiagnosticsForTest exposes resetPollDiagnostics so a spec can start from a clean slate.
func (b *Biloba) ResetPollDiagnosticsForTest() {
	b.resetPollDiagnostics()
}

// ShadowedHandlersNoteForTest exposes this tab's shadowed-network-handler note for network_test.go.
func (b *Biloba) ShadowedHandlersNoteForTest() string {
	return b.renderShadowedHandlers()
}

// UnreadableResponseBodyNoteForTest exposes this tab's unreadable-response-body note for
// network_test.go.
func (b *Biloba) UnreadableResponseBodyNoteForTest() string {
	return b.unreadableResponseBodies.render()
}

// SetVisualDirsForTest points the root's visual-regression directories - the committed baselines and
// the (gitignored) artifacts destination HaveScreenshot writes actual/diff PNGs to - at
// test-controlled locations, so visual_test.go can generate its baselines into a per-spec TempDir
// instead of committing pixels that vary by machine.  Returns a restore func: the suite's b is shared
// and created once, so a leaked value would corrupt every later spec.
func (b *Biloba) SetVisualDirsForTest(baselinesDir string, screenshotsDir string) func() {
	prevBaselines, prevScreenshots := b.root.baselinesDir, b.root.screenshotsDir
	b.root.baselinesDir, b.root.screenshotsDir = baselinesDir, screenshotsDir
	return func() { b.root.baselinesDir, b.root.screenshotsDir = prevBaselines, prevScreenshots }
}

// SetInlineScreenshotsForTest flips the shared root's inline-screenshots flag - the one
// BilobaConfigInlineScreenshots sets and automation detection clears - so visual_test.go can assert
// both sides of the human/agent gate on the diff image without standing up a second Biloba.  Returns
// a restore func.
func (b *Biloba) SetInlineScreenshotsForTest(enabled bool) func() {
	prev := b.root.inlineScreenshots
	b.root.inlineScreenshots = enabled
	return func() { b.root.inlineScreenshots = prev }
}

// SetUpdateScreenshotsForTest flips the BILOBA_UPDATE_SCREENSHOTS behavior for visual_test.go.
// Returns a restore func.
func (b *Biloba) SetUpdateScreenshotsForTest(update bool) func() {
	prev := b.root.updateScreenshots
	b.root.updateScreenshots = update
	return func() { b.root.updateScreenshots = prev }
}

// ScreenshotSettleScheduleForTest exposes the gaps update mode leaves between the captures it
// compares, in order, so visual_test.go can assert on the schedule itself rather than on wall-clock
// timings that a loaded machine makes noisy.
func ScreenshotSettleScheduleForTest() []time.Duration {
	schedule := []time.Duration{}
	for n := range screenshotSettleAttempts - 1 {
		schedule = append(schedule, screenshotSettleGap(n))
	}
	return schedule
}

// EmulateColorSchemeForTest applies a prefers-color-scheme override on this tab (or, with the empty
// string, restores the tab's own media), so visual_test.go can simulate the capture whose deferred teardown never
// landed and assert that the next Prepare() cleans it up.
func (b *Biloba) EmulateColorSchemeForTest(scheme string) error {
	return b.emulateColorScheme(scheme)
}

// LeakEmulationForTest applies a geolocation, a time zone, an offline network, a disabled cache, and
// a notifications permission for origin without registering their DeferCleanups, so emulation_test.go
// can simulate teardowns that never landed and assert that the next Prepare() clears them.
func (b *Biloba) LeakEmulationForTest(timezone, origin string) error {
	for _, apply := range []func() error{
		func() error {
			return applyEmulation(b, "geolocation", geolocationSetting, &Geolocation{Latitude: 1, Longitude: 2, Accuracy: 3}, sendGeolocation)
		},
		func() error {
			return applyEmulation(b, "time zone", timezoneSetting, timezone, engine.SetTimezoneContext)
		},
		func() error {
			return applyEmulation(b, "network state", networkStateSetting, NetworkState{Offline: true}, sendNetworkState)
		},
		func() error { return applyEmulation(b, "HTTP cache setting", cacheSetting, true, b.sendCacheDisabled) },
		func() error {
			return b.restorePermissions(map[string]map[Permission]PermissionState{origin: {PermissionNotifications: PermissionGranted}})
		},
	} {
		if err := apply(); err != nil {
			return err
		}
	}
	return nil
}

// TruthyEnvForTest exposes truthyEnv (and its unrecognised-value warning) for visual_test.go,
// so the spelling table can be exercised without standing up a Biloba per spelling.
func (b *Biloba) TruthyEnvForTest(name string) bool { return b.truthyEnv(name) }

// ScreenshotToleranceForTest exposes the resolved suite-wide visual tolerance.
func (b *Biloba) ScreenshotToleranceForTest() (fraction float64, channel int) {
	return b.root.screenshotTolerance.fraction, b.root.screenshotTolerance.channel
}

// UpdateScreenshotsForTest exposes the resolved BILOBA_UPDATE_SCREENSHOTS setting.
func (b *Biloba) UpdateScreenshotsForTest() bool { return b.root.updateScreenshots }

// VisualBaselinesDirForTest exposes the resolved baselines directory.
func (b *Biloba) VisualBaselinesDirForTest() string { return b.visualBaselinesDir() }

// VisualArtifactsDirForTest exposes the resolved actual/diff artifacts directory.
func (b *Biloba) VisualArtifactsDirForTest() string { return b.visualArtifactsDir() }

// TabScreenshotForTest is a test-accessible view of tabScreenshot.
type TabScreenshotForTest struct {
	Title            string
	FilePath         string
	Failure          string
	ImgcatScreenshot string
}

// ChromeDownloadLimitForTest exposes the number of concurrent downloads Chrome accepts before it
// starts dropping them, so downloads_test.go can saturate the limit without hardcoding it.
func ChromeDownloadLimitForTest() int {
	return _CHROME_DOWNLOAD_LIMIT
}

// FrameOutOfProcessForTest reports whether a frame handle drives an out-of-process frame, so
// frames_test.go can prove its fixture exercises the process model it claims to.
func (b *Biloba) FrameOutOfProcessForTest() bool { return b.frame != nil && b.frame.outOfProcess }

// FramesSoFarForTest returns what a running screencast has recorded so far, in arrival order, so
// screencast_test.go can wait for frames instead of sleeping for them.
func (rec *ScreencastRecording) FramesSoFarForTest() []ScreencastFrame {
	rec.lock.Lock()
	defer rec.lock.Unlock()
	frames := make([]ScreencastFrame, len(rec.recorded))
	for i, frame := range rec.recorded {
		frames[i] = ScreencastFrame(frame)
	}
	return frames
}

// PausedClockReportForTest is the paused-clock entry a failure report would add for this tab now.
func (b *Biloba) PausedClockReportForTest() string { return b.pausedClockReport() }

// SetBilobaRegistrationForTest replaces the call that registers biloba.js to run at the start of
// every new document, so a spec can make the registration fail.  Returns a restore func.
func SetBilobaRegistrationForTest(register func(context.Context, string) error) func() {
	previous := registerBilobaOnNewDocument
	registerBilobaOnNewDocument = register
	return func() { registerBilobaOnNewDocument = previous }
}

// BilobaReloadsForTest is how many times biloba.js has been sent whole into a page by this process
// (reloadBiloba).  A spec reads it before and after a navigation and query to pin that the
// document-start registration, not a re-send, put _biloba there.
func BilobaReloadsForTest() int64 { return bilobaReloads.Load() }

// SetTabAttachProbeForTest shrinks registerTabFor's attach watchdog to timeout and runs returned as
// each attach attempt returns, before the probe records whether it attached.  Returns a restore func.
func SetTabAttachProbeForTest(timeout time.Duration, returned func()) func() {
	previousTimeout, previousReturned := tabAttachTimeout, attachAttemptReturned
	tabAttachTimeout, attachAttemptReturned = timeout, returned
	return func() { tabAttachTimeout, attachAttemptReturned = previousTimeout, previousReturned }
}

// SetLocateFullChromeForTest replaces the full-Chrome search HighFidelityHeadless uses, so a spec can
// drive the not-found path on a host that has Chrome installed.  Returns a restore func.
func SetLocateFullChromeForTest(locate func(explicit string) string) func() {
	previous := locateFullChrome
	locateFullChrome = locate
	return func() { locateFullChrome = previous }
}

// AnnounceChromeForTest says a Chrome notice the way SpinUpChrome does.
func AnnounceChromeForTest(ginkgoT GinkgoTInterface, notice string, instances, parallelProcesses int) {
	announceChrome(ginkgoT, notice, instances, parallelProcesses)
}

// ChromeInstanceCountForTest applies the given SpinUpOptions to a fresh spinUpConfig and reports how
// many Chromes SpinUpChrome would launch for that many parallel processes, without launching any.  It
// reads BILOBA_CHROME_INSTANCES and the core count (see SetNumCPUForTest) as SpinUpChrome does.
func ChromeInstanceCountForTest(parallelTotal int, options ...SpinUpOption) (int, error) {
	cfg := &spinUpConfig{}
	for _, option := range options {
		option(cfg)
	}
	return chromeInstanceCount(cfg, parallelTotal)
}

// UnmarshalForTest decodes a connection file as ConnectToChrome does.
func (gc *ChromeConnection) UnmarshalForTest(data []byte) error { return json.Unmarshal(data, gc) }

// SetNumCPUForTest makes the automatic Chrome count see n cores.  It returns a restore func.
func SetNumCPUForTest(n int) func() {
	original := numCPU
	numCPU = func() int { return n }
	return func() { numCPU = original }
}

// SetSpinUpServesEveryProcessForTest makes SpinUpChrome act as if it were (or were not) called in a
// SynchronizedBeforeSuite, where it launches the Chromes every process shares.  It returns a restore func.
func SetSpinUpServesEveryProcessForTest(serves bool) func() {
	original := spinUpServesEveryProcess
	spinUpServesEveryProcess = func() bool { return serves }
	return func() { spinUpServesEveryProcess = original }
}

// SetGinkgoTakesCleanupForTest replaces the check for whether Ginkgo takes a DeferCleanup now, so a
// spec can drive the path a refused cleanup takes from a node that does take one.  Returns a restore
// func.
func SetGinkgoTakesCleanupForTest(takes func() bool) func() {
	previous := ginkgoTakesCleanup
	ginkgoTakesCleanup = takes
	return func() { ginkgoTakesCleanup = previous }
}

// QueueCleanupForTest leaves cleanup to the next Prepare, as a cleanup Ginkgo refused is left.
func QueueCleanupForTest(b *Biloba, cleanup func()) {
	b.root.lock.Lock()
	b.root.pendingCleanups = append(b.root.pendingCleanups, cleanup)
	b.root.lock.Unlock()
}
