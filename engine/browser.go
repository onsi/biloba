package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	cdpbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/inspector"
	cdplog "github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

type BrowserConfig struct {
	ExecutablePath string
	WebSocketURL   string
	Mode           ChromeMode
	Arguments      []string
	WindowWidth    int
	WindowHeight   int
	ArtifactDir    string
	AutoInstall    bool
	// Sandbox is the tri-state override for whether Chrome launches with its OS sandbox: nil
	// auto-detects (see ChromeSandboxDisabled), a pointer to true forces the sandbox ON, and a
	// pointer to false forces it OFF. Only consulted when StartBrowser launches a process itself -
	// attaching via WebSocketURL launches nothing, so it has no effect there.
	Sandbox *bool
	// SwiftShader is the tri-state override for --enable-unsafe-swiftshader (see
	// UnsafeSwiftShaderEnabled): nil is on in the headless modes and off when headful, a pointer to
	// true forces it on and a pointer to false forces it off. Like Sandbox, it only applies when
	// StartBrowser launches a process itself.
	SwiftShader *bool
	// GPU opts in to --enable-gpu (see GPUEnabled): nil and a pointer to false leave it off.  Like
	// Sandbox, it only applies when StartBrowser launches a process itself.
	GPU *bool
	// DebugSink receives bounded structured CDP traffic asynchronously. Nil disables debug work.
	DebugSink func(DebugEntry)
}

// LaunchMetadata is the resolved process configuration used by a Browser. Attached browsers set
// Attached but leave launch-only fields empty because they did not observe the shared process start.
type LaunchMetadata struct {
	Mode           ChromeMode
	ExecutablePath string
	Arguments      []string
	WindowWidth    int
	WindowHeight   int
	Attached       bool
	AutoInstalled  bool
	// Product is the browser's own product string, such as "HeadlessChrome/159.0.8154.59". It is
	// empty when Chrome did not answer the version query.
	Product string
	// Executable is argv[0] of the running Chrome, which differs from ExecutablePath when that is a
	// wrapper script. It is empty when Chrome did not report its command line.
	Executable string
}

// ReportedExecutable is the executable to name for this launch: the one Chrome reports running,
// else the one it was asked to launch.
func (m LaunchMetadata) ReportedExecutable() string {
	if m.Executable != "" {
		return m.Executable
	}
	return m.ExecutablePath
}

// ChromeMode selects the Chrome process variant without coupling callers to chromedp flags.
type ChromeMode string

const (
	// ChromeModeHeadlessShell uses the lightweight chrome-headless-shell defaults.
	ChromeModeHeadlessShell ChromeMode = "headless-shell"
	// ChromeModeHeadless launches a full Chrome executable in modern headless mode.
	ChromeModeHeadless ChromeMode = "headless"
	// ChromeModeHeadful launches a visible full Chrome executable.
	ChromeModeHeadful ChromeMode = "headful"
)

// Browser owns one supplied Chrome process and opens isolated runner-neutral sessions within it.
type Browser struct {
	ctx          context.Context
	cancel       context.CancelFunc
	artifactDir  string
	mode         ChromeMode
	windowWidth  int
	windowHeight int
	launch       LaunchMetadata
	mu           sync.Mutex
	sessions     map[*Session]struct{}
	frameTargets map[target.ID]*frameTargetContext
	closedIDs    map[target.ID]struct{}
	closedOrder  []target.ID
	closed       bool
	webSocketURL string
	debug        *debugDispatcher
}

type frameTargetContext struct {
	ctx    context.Context
	cancel context.CancelFunc
}

type chromeArgument struct {
	name  string
	value any
}

func hasChromeArgument(arguments []chromeArgument, name string) bool {
	for _, argument := range arguments {
		if argument.name == name {
			return true
		}
	}
	return false
}

// StartBrowser starts exactly one Chrome process using the supplied executable.
func StartBrowser(ctx context.Context, config BrowserConfig) (*Browser, error) {
	if config.WebSocketURL != "" {
		return connectBrowser(ctx, config)
	}
	mode := config.Mode
	if mode == "" {
		mode = ChromeModeHeadlessShell
	}
	if mode != ChromeModeHeadlessShell && mode != ChromeModeHeadless && mode != ChromeModeHeadful {
		return nil, &Error{Code: CodeInvalidArgument, Operation: "start browser", Message: "mode must be headless-shell, headless, or headful", Observed: config.Mode}
	}
	arguments := make([]chromeArgument, 0, len(config.Arguments))
	for _, argument := range config.Arguments {
		name, value, parseErr := parseChromeArgument(argument)
		if parseErr != nil {
			return nil, parseErr
		}
		arguments = append(arguments, chromeArgument{name: name, value: value})
	}
	executablePath := config.ExecutablePath
	autoInstalled := false
	if mode == ChromeModeHeadlessShell {
		var resolveErr error
		executablePath, autoInstalled, resolveErr = ResolveHeadlessShell(ctx, executablePath, config.AutoInstall)
		if resolveErr != nil {
			return nil, &Error{Code: CodeBrowserStart, Operation: "start browser", Message: resolveErr.Error(), Cause: resolveErr}
		}
	} else {
		executablePath = LocateFullChrome(executablePath)
	}
	if executablePath == "" {
		return nil, &Error{Code: CodeBrowserStart, Operation: "start browser", Message: fmt.Sprintf("could not find a full Chrome executable; install Chrome or Chromium, set %s, or provide ExecutablePath", FullChromeEnvVar)}
	}
	width, height := config.WindowWidth, config.WindowHeight
	if width <= 0 {
		width = 1024
	}
	if height <= 0 {
		height = 768
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(executablePath),
		chromedp.WindowSize(width, height),
	)
	switch mode {
	case ChromeModeHeadlessShell:
	case ChromeModeHeadless:
		opts = append(opts, chromedp.Flag("headless", "new"))
	case ChromeModeHeadful:
		opts = append(opts, chromedp.Flag("headless", false))
	}
	reportedArguments := append([]string(nil), config.Arguments...)
	// A switch the caller passed stands alone: it is not repeated, and a "=false" of theirs is not
	// outvoted by ours.
	if UnsafeSwiftShaderEnabled(mode, config.SwiftShader) && !hasChromeArgument(arguments, UnsafeSwiftShaderFlag) {
		opts = append(opts, chromedp.Flag(UnsafeSwiftShaderFlag, true))
		reportedArguments = append(reportedArguments, "--"+UnsafeSwiftShaderFlag)
	}
	if GPUEnabled(config.GPU) && !hasChromeArgument(arguments, GPUFlag) {
		opts = append(opts, chromedp.Flag(GPUFlag, true))
		reportedArguments = append(reportedArguments, "--"+GPUFlag)
	}
	for _, argument := range arguments {
		opts = append(opts, chromedp.Flag(argument.name, argument.value))
	}
	debug := newDebugDispatcher(config.DebugSink)
	sandboxDisabled, sandboxReason := ChromeSandboxDisabled(mode, config.Sandbox)
	if sandboxDisabled {
		if !hasChromeArgument(arguments, "no-sandbox") {
			opts = append(opts, chromedp.NoSandbox)
			reportedArguments = append(reportedArguments, "--no-sandbox")
		}
		debug.logf("chrome sandbox disabled: %s", sandboxReason)
	}
	launched, err := LaunchChrome(ctx, LaunchOptions{
		ProfilePrefix: "biloba-engine-profile-",
		Allocator:     opts,
		Browser:       debug.browserOptions(),
		Slowf:         debug.slowListenerf(),
		Logf:          debug.logf,
		Start:         allocateBrowserWithoutTab,
	})
	if err != nil {
		debug.stop()
		return nil, typedError(CodeBrowserStart, "start browser", err)
	}
	browserCtx := launched.Context
	cancel := func() {
		debug.stop()
		launched.Cancel()
	}
	wsURL, err := readWebSocketURL(launched.Profile)
	if err != nil {
		cancel()
		return nil, typedError(CodeBrowserStart, "read browser websocket URL", err)
	}
	product, executable := BrowserIdentity(browserCtx)
	browser := &Browser{
		ctx: browserCtx, cancel: cancel, artifactDir: config.ArtifactDir,
		sessions: map[*Session]struct{}{}, webSocketURL: wsURL,
		mode: mode, windowWidth: width, windowHeight: height,
		debug:  debug,
		launch: LaunchMetadata{Mode: mode, ExecutablePath: executablePath, Arguments: reportedArguments, WindowWidth: width, WindowHeight: height, AutoInstalled: autoInstalled, Product: product, Executable: executable},
	}
	if err := browser.listenForDestroyedTargets(); err != nil {
		_ = browser.Close()
		return nil, typedError(CodeBrowserStart, "watch browser targets", err)
	}
	return browser, nil
}

// BrowserIdentity asks Chrome for its product string and for the executable it is running, argv[0]
// of its own command line, which can differ from the path it was asked to launch.  Either is ""
// when Chrome does not answer: the command line is only served to a browser started with
// --enable-automation.  Both go straight to the Browser executor, like OpenSession: chromedp.Run and
// chromedp.Call would give the browser context a tab of its own, and this browser is meant to stay
// tab-less.
func BrowserIdentity(browserCtx context.Context) (product, executable string) {
	ctx, cancel := context.WithTimeout(browserCtx, 5*time.Second)
	defer cancel()
	chrome := chromedp.FromContext(ctx)
	if chrome == nil || chrome.Browser == nil {
		return "", ""
	}
	if version, err := cdp.Call(ctx, chrome.Browser, cdpbrowser.GetVersion, cdp.Empty{}); err == nil {
		product = version.Product
	}
	if commandLine, err := cdp.Call(ctx, chrome.Browser, cdpbrowser.GetBrowserCommandLine, cdp.Empty{}); err == nil && len(commandLine.Arguments) > 0 {
		executable = commandLine.Arguments[0]
	}
	return product, executable
}

func parseChromeArgument(argument string) (string, any, error) {
	if !strings.HasPrefix(argument, "--") || len(argument) <= 2 {
		return "", nil, &Error{Code: CodeInvalidArgument, Operation: "start browser", Message: "Chrome arguments must use --name or --name=value", Observed: argument}
	}
	parts := strings.SplitN(strings.TrimPrefix(argument, "--"), "=", 2)
	if parts[0] == "" {
		return "", nil, &Error{Code: CodeInvalidArgument, Operation: "start browser", Message: "Chrome argument name cannot be empty", Observed: argument}
	}
	if !validChromeArgumentName.MatchString(parts[0]) {
		return "", nil, &Error{Code: CodeInvalidArgument, Operation: "start browser", Message: "Chrome argument name must contain only letters, digits, and hyphens", Observed: argument}
	}
	if len(parts) == 1 {
		return parts[0], true, nil
	}
	return parts[0], parts[1], nil
}

var validChromeArgumentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

func connectBrowser(ctx context.Context, config BrowserConfig) (*Browser, error) {
	debug := newDebugDispatcher(config.DebugSink)
	allocCtx, cancelAllocator := NewRemoteAllocator(ctx, config.WebSocketURL, false, debug.slowListenerf())
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx, debug.browserOptions()...)
	cancel := func() { debug.stop(); cancelBrowser(); cancelAllocator() }
	if err := allocateBrowserWithoutTab(browserCtx); err != nil {
		cancel()
		return nil, typedError(CodeBrowserStart, "connect browser", err)
	}
	product, executable := BrowserIdentity(browserCtx)
	browser := &Browser{
		ctx: browserCtx, cancel: cancel, artifactDir: config.ArtifactDir,
		sessions: map[*Session]struct{}{}, webSocketURL: config.WebSocketURL,
		mode: config.Mode, windowWidth: config.WindowWidth, windowHeight: config.WindowHeight,
		debug:  debug,
		launch: LaunchMetadata{Attached: true, Product: product, Executable: executable},
	}
	if err := browser.listenForDestroyedTargets(); err != nil {
		_ = browser.Close()
		return nil, typedError(CodeBrowserStart, "watch browser targets", err)
	}
	return browser, nil
}

// listenForDestroyedTargets reconciles the targets Chrome destroys.  allocateBrowserWithoutTab has
// already turned target discovery on; it reports targets being created, and a target this browser
// drives is only destroyed after it has a session, which is later than this.
func (b *Browser) listenForDestroyedTargets() error {
	return ListenBrowser(b.ctx, func(event any) {
		destroyed, ok := event.(*target.EventTargetDestroyed)
		if !ok {
			return
		}
		// A browser listener runs on chromedp's reader. Target attachment holds b.mu, so reconciliation
		// must not wait for that lock here or it can block the attach response itself.
		go b.removeDestroyedTarget(destroyed.TargetID)
	})
}

func (b *Browser) removeDestroyedTarget(targetID target.ID) {
	b.mu.Lock()
	managed := b.frameTargets[targetID]
	delete(b.frameTargets, targetID)
	var destroyed []*Session
	for session := range b.sessions {
		if session.targetID == targetID {
			delete(b.sessions, session)
			destroyed = append(destroyed, session)
		}
	}
	// Only remember targets this browser was actually driving.  Target discovery is enabled on the
	// *browser* connection of a shared Chrome, so every worker sees every other worker's targets
	// destroyed; recording all of them grew a map forever with entries this browser can never be
	// asked about - tabs() only ever lists targets in its own context.
	if len(destroyed) > 0 {
		b.rememberClosedTargetLocked(targetID)
	}
	b.mu.Unlock()
	if managed != nil {
		managed.cancel()
	}
	for _, session := range destroyed {
		go session.markTargetDestroyed()
	}
}

// WebSocketURL is the browser-level DevTools endpoint. It can be passed to
// other Browser instances so independent workers share one Chrome process.
func (b *Browser) WebSocketURL() string { return b.webSocketURL }

// LaunchMetadata returns a defensive snapshot of this browser's resolved launch configuration.
func (b *Browser) LaunchMetadata() LaunchMetadata {
	metadata := b.launch
	metadata.Arguments = append([]string(nil), metadata.Arguments...)
	return metadata
}

func readWebSocketURL(profile string) (string, error) {
	contents, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
	if err != nil {
		return "", err
	}
	lines := strings.Split(strings.TrimSpace(string(contents)), "\n")
	if len(lines) != 2 || lines[0] == "" || lines[1] == "" {
		return "", fmt.Errorf("invalid DevToolsActivePort contents")
	}
	return "ws://127.0.0.1:" + lines[0] + lines[1], nil
}

// allocateBrowserWithoutTab brings the browser connection up on browserCtx without giving it a
// target.  chromedp allocates lazily on the first chromedp.Run, and Run always pairs allocation
// with a target: for an attaching allocator (a worker daemon attaching to an already-running Chrome)
// that means Target.createTarget, i.e. a real idle about:blank tab in the *default* browser
// context that would then sit there for the daemon's whole life - N workers sharing one Chrome,
// N stray tabs.  Every browser-scoped command we issue on this context (creating a session's
// isolated browser context and target, disposing it again) is dispatched on the Browser session
// and needs no target at all, so the browser stays tab-less.
//
// chromedp.CallBrowser allocates the browser and stops there.  Its first command is the one this
// browser needs anyway: target discovery, so destroyed targets are reported.  Allocating through
// chromedp rather than calling the allocator directly matters: it is chromedp that releases an
// attaching allocator's hold on the context (without which cancelling it waits for ever) and that
// cancels the context when the connection to Chrome is lost.  Browser options go on the context
// (WithBrowserOption).  The allocators are engine's, so the browser comes with the ordered event
// stream ListenTarget reads; see events.go.
func allocateBrowserWithoutTab(browserCtx context.Context) error {
	if chromedp.FromContext(browserCtx) == nil {
		return errors.New("not a chromedp context")
	}
	_, err := chromedp.CallBrowser(browserCtx, target.SetDiscoverTargets, target.SetDiscoverTargetsParams{Discover: true})
	return err
}

func (b *Browser) OpenSession(ctx context.Context) (*Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, &Error{Code: CodeSessionClosed, Operation: "open session", Message: "browser is closed"}
	}
	opCtx, cancel := executorContext(b.ctx, ctx)
	defer cancel()
	// These are browser-scoped commands, so they go straight to the Browser executor rather than
	// through chromedp.Run - Run would give this browser context a target of its own (see
	// allocateBrowserWithoutTab); the only tab we want is the session's.
	browserSession := chromedp.FromContext(opCtx).Browser
	created, err := cdp.Call(opCtx, browserSession, target.CreateBrowserContext, target.CreateBrowserContextParams{DisposeOnDetach: ptr(true)})
	if err != nil {
		return nil, contextError("open session", err)
	}
	browserContextID := created.BrowserContextID
	keepBrowserContext := false
	defer func() {
		if keepBrowserContext {
			return
		}
		// The request context may be the reason opening failed, so cleanup must use the browser's
		// lifetime context. Without this, a failed target creation or attachment leaves an isolated
		// browser context behind until the daemon disconnects from Chrome.
		cleanupCtx, cleanupCancel := context.WithTimeout(b.ctx, 5*time.Second)
		defer cleanupCancel()
		_, _ = cdp.Call(cleanupCtx, chromedp.FromContext(b.ctx).Browser, target.DisposeBrowserContext, target.DisposeBrowserContextParams{BrowserContextID: browserContextID})
	}()
	session, err := b.openTabLocked(ctx, opCtx, browserContextID, true, nil)
	if err != nil {
		return nil, err
	}
	keepBrowserContext = true
	return session, nil
}

func (b *Browser) openTab(ctx context.Context, browserContextID cdp.BrowserContextID, ownsContext bool, root *Session) (*Session, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, &Error{Code: CodeSessionClosed, Operation: "new tab", Message: "browser is closed"}
	}
	opCtx, cancel := executorContext(b.ctx, ctx)
	defer cancel()
	return b.openTabLocked(ctx, opCtx, browserContextID, ownsContext, root)
}

// openTabLocked creates and attaches a tab.  opCtx bounds the browser-scoped commands.
func (b *Browser) openTabLocked(ctx, opCtx context.Context, browserContextID cdp.BrowserContextID, ownsContext bool, root *Session) (*Session, error) {
	opened, err := cdp.Call(opCtx, chromedp.FromContext(opCtx).Browser, target.CreateTarget, target.CreateTargetParams{
		URL:              "about:blank",
		BrowserContextID: browserContextID,
		NewWindow:        ptr(true),
		Focus:            ptr(false), // as cdproto's old constructor sent it: left out, Chrome focuses the new target
	})
	if err != nil {
		return nil, contextError("open tab", err)
	}
	targetID := opened.TargetID
	tabCtx, detachTab := newTabContext(b.ctx, targetID)
	// A tab that fails to come up is closed, as it was when chromedp closed the targets of the
	// contexts it cancelled.
	cancelTab := func() {
		detachTab()
		b.discardTarget(targetID)
	}
	attachDone := make(chan error, 1)
	go func() {
		// The first Run owns chromedp's target executor for the session lifetime. It must use the
		// persistent tab context; binding it to a request deadline tears the executor down afterward.
		attachDone <- chromedp.Do(tabCtx, chromedp.Evaluate[chromedp.Void]("1"))
	}()
	select {
	case err = <-attachDone:
	case <-ctx.Done():
		cancelTab()
		err = ctx.Err()
	}
	if err != nil {
		cancelTab()
		return nil, contextError("open tab", err)
	}
	session := &Session{
		browser: b, ctx: tabCtx, cancel: detachTab, browserContextID: browserContextID,
		targetID: targetID, ownsContext: ownsContext, artifactDir: b.artifactDir, root: root,
		initialWidth: b.windowWidth, initialHeight: b.windowHeight,
		highFidelity: b.mode == ChromeModeHeadless, cacheEnabled: true,
	}
	if session.initialWidth <= 0 || session.initialHeight <= 0 {
		width, height, sizeErr := ViewportDimensionsContext(tabCtx)
		if sizeErr != nil {
			cancelTab()
			return nil, contextError("read initial window size", sizeErr)
		}
		session.initialWidth, session.initialHeight = int(width), int(height)
	}
	if err := session.applyViewport(tabCtx, session.initialWidth, session.initialHeight); err != nil {
		cancelTab()
		return nil, contextError("apply initial viewport", err)
	}
	if err := SetFocusEmulationContext(tabCtx); err != nil {
		cancelTab()
		return nil, contextError("enable focus emulation", err)
	}
	if ownsContext {
		session.root = session
	}
	session.eventsEnabled.Store(true)
	if err := b.listenToSession(session); err != nil {
		cancelTab()
		return nil, contextError("listen to tab", err)
	}
	if err := session.setupDownloads(tabCtx); err != nil {
		cancelTab()
		if ownsContext {
			removeDir(session.downloadDir)
		}
		return nil, contextError("configure downloads", err)
	}
	session.registerBiloba(tabCtx)
	b.sessions[session] = struct{}{}
	return session, nil
}

// listenToSession records what a tab's page does.  It runs on the goroutine that reads the tab's
// messages (see ListenTarget), which also delivers the tab's replies: everything it calls records
// under a lock no CDP caller holds, and the handlers that answer Chrome (paused requests, dialogs)
// hand the answer to a goroutine.
func (b *Browser) listenToSession(session *Session) error {
	// Chrome announces a dead renderer once, on this target, and then goes quiet: subsequent CDP
	// calls neither succeed nor fail, they simply never answer.  Catching the announcement is the
	// only way to tell a crashed page from a slow one.
	return ListenTarget(session.ctx, func(event any) {
		session.boundary.observe(event)
		if _, ok := event.(*inspector.EventTargetCrashed); ok {
			session.markCrashed()
		}
		if request, ok := event.(*network.EventRequestWillBeSent); ok {
			if session.acceptsDocumentEvent(request.FrameID, request.LoaderID) && !session.boundary.staleRequest(request.LoaderID, request.RequestID) {
				session.recordRequest(request)
				if request.Type != network.ResourceTypeWebSocket {
					session.inflight.Track(request)
				}
			}
		}
		if response, ok := event.(*network.EventResponseReceived); ok {
			if session.acceptsDocumentEvent(response.FrameID, response.LoaderID) && !session.boundary.staleRequest(response.LoaderID, response.RequestID) {
				session.recordResponse(response)
			}
			session.recordResponseStatus(response)
		}
		// Chrome reports nothing for the requests a navigation cancels, so the in-flight set learns of
		// them from the frame events (see InflightTracker)
		if attached, ok := event.(*page.EventFrameAttached); ok {
			session.inflight.FrameAttached(attached.FrameID, attached.ParentFrameID)
		}
		if navigated, ok := event.(*page.EventFrameNavigated); ok {
			session.inflight.FrameNavigated(navigated.Frame)
		}
		if detached, ok := event.(*page.EventFrameDetached); ok {
			session.inflight.FrameDetached(detached.FrameID)
		}
		if finished, ok := event.(*network.EventLoadingFinished); ok {
			session.inflight.Finish(finished.RequestID)
		}
		if failed, ok := event.(*network.EventLoadingFailed); ok {
			session.inflight.Finish(failed.RequestID)
			session.recordRequestOutcome(failed.RequestID, 0, RequestFailureText(failed))
		}
		if paused, ok := event.(*fetch.EventRequestPaused); ok {
			session.handlePausedEvent(paused)
		}
		if console, ok := event.(*runtime.EventConsoleAPICalled); ok {
			if session.acceptsConsoleEvent(console.ExecutionContextID) {
				session.recordConsoleMessage(console)
			}
		}
		if thrown, ok := event.(*runtime.EventExceptionThrown); ok {
			if session.acceptsPageError(thrown) {
				session.recordPageError(thrown)
			}
		}
		// Chrome's own messages carry no execution context to scope them to a frame document, so, as in
		// the Go client, they belong to the tab.  An out-of-process frame's session listens to its own
		// target here, and that target's messages are not recorded.
		if entry, ok := event.(*cdplog.EventEntryAdded); ok && entry.Entry != nil && session.frameID == "" && session.eventsEnabled.Load() && !session.boundary.staleLogEntry(entry.Entry) {
			session.recordLogEntry(entry)
		}
		if dialog, ok := event.(*page.EventJavascriptDialogOpening); ok {
			session.handleDialog(dialog)
		}
		if download, ok := event.(*cdpbrowser.EventDownloadWillBegin); ok {
			session.handleDownloadBegin(download)
		}
		if progress, ok := event.(*cdpbrowser.EventDownloadProgress); ok {
			session.handleDownloadProgress(progress)
		}
	})
}

// listenToFrameDocument records a same-process frame's own console messages, page errors, and requests, so a frame
// handle observes its document whichever process the frame lives in (an out-of-process frame gets
// listenToSession on its own target). The tab shares the renderer attachment and records these events
// too; the handle keeps only its document's. Dialogs and downloads stay with the tab, as does
// interception, which tabOnly rejects on frame handles.
func (b *Browser) listenToFrameDocument(session *Session) error {
	return ListenTarget(session.ctx, func(event any) {
		switch event := event.(type) {
		case *runtime.EventConsoleAPICalled:
			if session.acceptsConsoleEvent(event.ExecutionContextID) {
				session.recordConsoleMessage(event)
			}
		case *runtime.EventExceptionThrown:
			if session.acceptsPageError(event) {
				session.recordPageError(event)
			}
		case *network.EventRequestWillBeSent:
			if session.acceptsDocumentEvent(event.FrameID, event.LoaderID) {
				session.recordRequest(event)
				if event.Type != network.ResourceTypeWebSocket {
					session.inflight.Track(event)
				}
			}
		case *network.EventResponseReceived:
			if session.acceptsDocumentEvent(event.FrameID, event.LoaderID) {
				session.recordResponse(event)
			}
			session.recordResponseStatus(event)
		case *page.EventFrameAttached:
			session.inflight.FrameAttached(event.FrameID, event.ParentFrameID)
		case *page.EventFrameNavigated:
			session.inflight.FrameNavigated(event.Frame)
		case *page.EventFrameDetached:
			session.inflight.FrameDetached(event.FrameID)
		case *network.EventLoadingFinished:
			session.inflight.Finish(event.RequestID)
		case *network.EventLoadingFailed:
			session.inflight.Finish(event.RequestID)
			session.recordRequestOutcome(event.RequestID, 0, RequestFailureText(event))
		}
	})
}

// newTabContext is a chromedp context for targetID that detaches from the target when it is
// cancelled but leaves the target open.  Biloba closes the targets it owns itself: since v0.21
// chromedp follows its own Target.closeTarget by polling Target.getTargets until the target is gone.
//
// The context carries the session's frame-world registry, which follows the target's JavaScript
// contexts from the target's first message (see frameWorlds), so frames can be scoped in any context
// that descends from it once its first Run has attached the target.
func newTabContext(parent context.Context, targetID target.ID) (context.Context, context.CancelFunc) {
	worlds := newFrameWorlds()
	ctx, cancel := chromedp.NewContext(parent, chromedp.WithTargetID(targetID), chromedp.WithDetachOnCancel(), chromedp.WithListener(worlds.apply))
	return context.WithValue(ctx, frameWorldsKey{}, worlds), cancel
}

// BrowserLost reports whether the connection to the browser behind ctx is gone.  It is the dependable
// signal for "Chrome is gone": chromedp cancels the contexts under a lost browser from a goroutine of
// its own, so a command can fail on the lost connection before ctx reports an error.
func BrowserLost(ctx context.Context) bool {
	c := chromedp.FromContext(ctx)
	if c == nil || c.Browser == nil {
		return false
	}
	select {
	case <-c.Browser.LostConnection:
		return true
	default:
		return false
	}
}

// NewTabContext is newTabContext for the Go client's tabs: a chromedp context attached to targetID
// whose cancellation detaches from the target and leaves it open (close it with CloseTargetContext).
// It carries the frame-world registry ScopeToFrameContext looks frames up in.
func NewTabContext(parent context.Context, targetID target.ID) (context.Context, context.CancelFunc) {
	return newTabContext(parent, targetID)
}

// closeTargetTimeout is the budget chromedp gave the close of a target whose context was cancelled
// before v0.21, which Biloba keeps for the closes it now sends itself.
const closeTargetTimeout = time.Second

// CloseTargetContext closes targetID through the browser of ctx (Target.closeTarget), as chromedp's
// cancellation of the target's context did before v0.21.  It does not wait for the target to
// disappear from Target.getTargets; callers that need that wait for it themselves.
func CloseTargetContext(ctx context.Context, targetID target.ID) error {
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeTargetTimeout)
	defer cancel()
	_, err := chromedp.CallBrowser(closeCtx, target.CloseTarget, target.CloseTargetParams{TargetID: targetID})
	return err
}

// discardTarget closes a target this browser created or attached and no longer wants.
func (b *Browser) discardTarget(targetID target.ID) {
	_ = CloseTargetContext(b.ctx, targetID)
}

// Sessions returns a stable snapshot of the targets this Browser currently owns or has discovered.
func (b *Browser) Sessions() []*Session {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]*Session, 0, len(b.sessions))
	for session := range b.sessions {
		out = append(out, session)
	}
	return out
}

func (b *Browser) closeContextDescendants(ctx context.Context, root *Session) error {
	for {
		b.mu.Lock()
		browserClosed := b.closed
		b.mu.Unlock()
		if !browserClosed {
			if _, err := root.tabs(ctx); err != nil {
				return err
			}
		}
		descendants := make([]*Session, 0)
		for _, session := range b.Sessions() {
			if session != root && session.browserContextID == root.browserContextID {
				descendants = append(descendants, session)
			}
		}
		if len(descendants) == 0 {
			return nil
		}
		for _, session := range descendants {
			if err := session.Close(); err != nil {
				return err
			}
		}
	}
}

func (b *Browser) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.debug.stop()
	sessions := make([]*Session, 0, len(b.sessions))
	for session := range b.sessions {
		sessions = append(sessions, session)
	}
	b.mu.Unlock()
	for _, session := range sessions {
		_ = session.Close()
	}
	b.cancel()
	return nil
}

// DebugDropped reports entries discarded because the opt-in debug sink did not keep up.
func (b *Browser) DebugDropped() uint64 { return b.debug.droppedCount() }

func (b *Browser) removeSession(session *Session) {
	b.mu.Lock()
	delete(b.sessions, session)
	if session.targetID != "" && !session.frameTarget {
		b.rememberClosedTargetLocked(session.targetID)
	}
	b.mu.Unlock()
}

func (b *Browser) targetWasDestroyed(targetID target.ID) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, destroyed := b.closedIDs[targetID]
	return destroyed
}

func (b *Browser) contextHasActiveDownloads(browserContextID cdp.BrowserContextID) bool {
	for _, session := range b.Sessions() {
		if session.browserContextID == browserContextID && session.hasActiveDownloads() {
			return true
		}
	}
	return false
}

func (b *Browser) contextDownloadCount(browserContextID cdp.BrowserContextID, now time.Time) int {
	count := 0
	for _, session := range b.Sessions() {
		if session.browserContextID == browserContextID {
			count += session.activeOrRecentDownloadCount(now)
		}
	}
	return count
}

func executorContext(executorCtx, requestCtx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(executorCtx)
	if deadline, ok := requestCtx.Deadline(); ok {
		var deadlineCancel context.CancelFunc
		ctx, deadlineCancel = context.WithDeadline(ctx, deadline)
		baseCancel := cancel
		cancel = func() { deadlineCancel(); baseCancel() }
	}
	end := func() {
		// Past its deadline, ctx's own timer ends it: cancelling first would report a timeout as a cancellation.
		if _, ok := requestCtx.Deadline(); ok && errors.Is(requestCtx.Err(), context.DeadlineExceeded) {
			<-ctx.Done()
		}
		cancel()
	}
	if requestCtx.Err() != nil {
		// The goroutine below notices cancellation on its own schedule; a request that is already
		// cancelled must not reach Chrome in the meantime.
		end()
		return ctx, cancel
	}
	go func() {
		select {
		case <-requestCtx.Done():
			end()
		case <-ctx.Done():
		}
	}()
	return ctx, cancel
}

func typedError(code ErrorCode, operation string, err error) *Error {
	return &Error{Code: code, Operation: operation, Message: err.Error(), Cause: err}
}

func contextError(operation string, err error) *Error {
	code := CodeJavaScript
	if errors.Is(err, context.Canceled) {
		code = CodeCanceled
	} else if errors.Is(err, context.DeadlineExceeded) {
		code = CodeDeadline
	} else if isScriptSyntaxError(err) {
		code = CodeInvalidScript
	}
	return typedError(code, operation, err)
}

// isScriptSyntaxError separates the one JavaScript failure that polling can never resolve from the
// ones it routinely does.  A script that does not parse will not start parsing; a ReferenceError or
// a TypeError, though, is the ordinary shape of "the page has not got there yet" - Biloba retries
// exactly those (a missing element read through querySelector, or biloba.js not yet installed), so
// only the syntax case is fatal.  V8 reports it in the exception message, which is the only place
// CDP surfaces the distinction.
func isScriptSyntaxError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "SyntaxError")
}

func artifactPath(dir, prefix, suffix string) string {
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, fmt.Sprintf("%s-%d.%s", prefix, time.Now().UnixNano(), suffix))
}

// maxRememberedClosedTargets bounds the closed-target set.  It exists to stop a target that was just
// closed being re-attached while Chrome still reports it, which is a question about the last handful
// of closures; a worker that opens and closes tabs all run should not accumulate their IDs forever.
const maxRememberedClosedTargets = 1024

// rememberClosedTargetLocked records a target this browser closed.  Callers hold b.mu.
func (b *Browser) rememberClosedTargetLocked(targetID target.ID) {
	if b.closedIDs == nil {
		b.closedIDs = map[target.ID]struct{}{}
	}
	if _, known := b.closedIDs[targetID]; known {
		return
	}
	b.closedIDs[targetID] = struct{}{}
	b.closedOrder = append(b.closedOrder, targetID)
	if len(b.closedOrder) > maxRememberedClosedTargets {
		delete(b.closedIDs, b.closedOrder[0])
		b.closedOrder = b.closedOrder[1:]
	}
}
