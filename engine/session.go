package engine

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

//go:generate cp ../biloba.js biloba.js
//go:embed biloba.js
var bilobaJS string

type Cookie struct {
	Name     string
	Value    string
	Domain   string
	Path     string
	Expires  time.Time
	Secure   bool
	HTTPOnly bool
	SameSite string

	// Session is populated by reads only, and is true for a cookie with no expiration.  Setting it
	// has no effect: a set cookie is a session cookie exactly when Expires is the zero time.
	Session bool
}

type Diagnostics struct {
	DOMOutline     string
	ScreenshotPath string
}

// Session is a browser target scoped to one isolated context. Operations on one session are serialized.
type Session struct {
	browser               *Browser
	ctx                   context.Context
	cancel                context.CancelFunc
	browserContextID      cdp.BrowserContextID
	targetID              target.ID
	openerID              target.ID
	ownsContext           bool
	frameTarget           bool
	frameID               cdp.FrameID
	frameLoaderID         cdp.LoaderID
	frameWorld            frameWorld
	frameOOPIF            bool
	artifactDir           string
	mu                    sync.Mutex
	requestMu             sync.Mutex
	requests              []Request
	requestIndex          map[network.RequestID]int
	consoleMu             sync.Mutex
	consoleMessages       []ConsoleMessage
	consoleDropped        uint64
	consoleSubs           map[uint64]*consoleSubscriber
	consoleSubSeq         uint64
	pageErrors            []PageError
	pageErrorsDropped     uint64
	pageErrorSubs         map[uint64]*pageErrorSubscriber
	dialogMu              sync.Mutex
	dialogHandlers        []dialogHandlerEntry
	dialogHistory         []Dialog
	dialogSequence        uint64
	warnings              []Warning
	warningsDropped       uint64
	warningSubs           map[uint64]*warningSubscriber
	warningSubSeq         uint64
	downloadMu            sync.Mutex
	downloads             map[string]*Download
	downloadOrder         []string
	downloadDir           string
	downloadBegan         time.Time // the last one in this session's browser context, kept on its root
	networkMu             sync.Mutex
	networkHandlers       map[string]*networkHandlerEntry
	networkOrder          []string
	networkSequence       uint64
	interceptionMu        sync.Mutex
	interceptionSeq       uint64
	responses             []Response
	inflight              InflightTracker
	cacheEnabled          bool
	networkState          NetworkState
	networkShadows        []NetworkShadowDiagnostic
	networkShadowsDropped uint64
	// rewrittenRequests maps a paused request whose URL a request override rewrote to the URL the
	// page asked for, so its response stage can match response owners against either URL.
	rewrittenRequests map[fetch.RequestID]string
	eventsEnabled     atomic.Bool
	eventGeneration   atomic.Uint64
	holdMu            sync.Mutex
	holds             map[string]*responseHold
	holdOrder         []string
	holdSequence      uint64
	fetchEnabled      bool
	interceptions     int
	closed            bool
	installed         bool
	root              *Session
	initialWidth      int
	initialHeight     int
	restoreViewport   *ViewportSize
	visual            visualLifecycle
	media             Media
	emulated          emulationOverrides
	boundary          documentBoundary
	// permissionsSet is raised on the context owner when any session in its context sets a
	// permission, so the owner's Prepare knows to reset them.  Atomic because a spawned tab raises it
	// under its own lock, not the owner's.
	permissionsSet atomic.Bool
	highFidelity   bool
	initScriptIDs  []page.ScriptIdentifier
	// pointers holds the state of the pointers driven through Pointer, keyed by the caller's id.
	// Guarded by mu: every pointer operation runs under serial.
	pointers map[uint64]*pointerState
	// screencastMu guards the session's screencast recordings, which a frame listener appends to
	// outside serial.
	screencastMu       sync.Mutex
	screencasts        map[string]*sessionScreencast
	recording          *sessionScreencast
	screencastSequence uint64
	// bilobaRegistered records that Chrome accepted the standing "run biloba.js at the start of every
	// document" registration (registerBiloba).  It is what lets a navigation or Prepare leave
	// installed alone: the next document has _biloba before its own scripts run.  False means the
	// registration did not take, and the tab re-sends the script after each navigation as before.
	// Set once, when the tab session is set up, and never cleared: Prepare removes the init scripts
	// and the page clock it was asked for, not this registration.
	bilobaRegistered bool
	// clock is the tab's page clock (InstallClock), nil until one is installed.
	clock *PageClock
	// frameTab is, on a frame handle, the tab session it was found from: the one whose page clock
	// covers it.
	frameTab *Session
	// crash is marked by Chrome's Inspector.targetCrashed listener, which runs on chromedp's event
	// goroutine rather than under mu; CrashSignal has its own lock.  A recovering navigation clears it.
	crash CrashSignal
	// destroyed is marked once Chrome destroys the target, and never cleared: it is the same kind of
	// announcement as crash, and serial interrupts an operation waiting on the target with it.
	destroyed CrashSignal
}

// ContextID identifies the isolated browser context shared by this session and its descendants.
func (s *Session) ContextID() cdp.BrowserContextID { return s.browserContextID }

// TargetID identifies this session's page target.
func (s *Session) TargetID() target.ID { return s.targetID }

// FrameID identifies the child frame represented by this session, or is empty for tab sessions.
func (s *Session) FrameID() cdp.FrameID { return s.frameID }

// FrameDocumentID identifies the document generation represented by a frame session.
func (s *Session) FrameDocumentID() cdp.LoaderID { return s.frameLoaderID }

// OpenerID identifies the target that opened this tab, or is empty for explicitly-created tabs.
func (s *Session) OpenerID() target.ID { return s.openerID }

// OwnsContext reports whether closing this session disposes its isolated browser context.
func (s *Session) OwnsContext() bool { return s.ownsContext }

func (s *Session) markCrashed() {
	s.crash.Mark()
	// eventsEnabled already stops recording and delivery, so the subscriptions can simply go quiet
	// and resume when the recovery navigation turns it back on.  Closing them here would end them
	// permanently - closeConsoleSubscriptions deletes the map entry - so a listener registered before
	// the crash would silently receive nothing for the rest of the session, including after the
	// documented "navigate again to recover it".  Go's console stream is a chromedp.ListenTarget on
	// the tab context, which a renderer crash does not tear down.
	s.eventsEnabled.Store(false)
	s.releaseAllResponseHolds()
	s.cancelActiveDownloads()
}

func (s *Session) clearCrashed() { s.crash.Clear() }

func (s *Session) hasCrashed() bool { return s.crash.Crashed() }

func (s *Session) Close() error {
	// Refusing because a sibling tab is mid-download is a retryable answer, not a close - callers are
	// told to loop until it succeeds.  So it has to be decided before anything is torn down: running
	// the teardown first and then rolling eventsEnabled back left the caller with a session that
	// looks healthy but has lost every console/warning subscriber and every armed response hold.
	// The guard takes only the browser lock, so it is safe to run before the holds are released.
	if s.browser != nil && !s.frameTarget {
		s.browser.mu.Lock()
		browserClosing := s.browser.closed
		s.browser.mu.Unlock()
		if !browserClosing && s.browser.contextHasActiveDownloads(s.browserContextID) {
			return &Error{Code: CodeActionFailed, Operation: "close session", Message: "browser context has active downloads"}
		}
	}
	// A response hold may be blocking an operation that owns mu. Release it before touching mu,
	// otherwise Close and the paused renderer would wait on each other forever.
	s.eventsEnabled.Store(false)
	s.closeEventSubscriptions()
	s.releaseAllResponseHolds()
	s.mu.Lock()
	alreadyClosed := s.closed
	s.mu.Unlock()
	if alreadyClosed {
		return nil
	}
	if s.ownsContext && s.browser != nil {
		ctx, cancel := context.WithTimeout(s.browser.ctx, 5*time.Second)
		_ = s.browser.closeContextDescendants(ctx, s)
		cancel()
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.releasePointersOnClose()
	s.closed = true
	s.clearDialogs()
	s.clearResponseHoldBookkeeping()
	s.clearNetworkBookkeeping()
	s.discardScreencasts()
	var disposeErr error
	if s.browser != nil && s.ownsContext {
		ctx, cancel := context.WithTimeout(s.browser.ctx, 5*time.Second)
		disposeErr = s.withBrowserExecutor(ctx, func(browserCtx context.Context, browser cdp.Session) error {
			_, err := cdp.Call(browserCtx, browser, target.DisposeBrowserContext, target.DisposeBrowserContextParams{BrowserContextID: s.browserContextID})
			return err
		})
		cancel()
	} else if s.browser != nil && !s.frameTarget && !s.browser.targetWasDestroyed(s.targetID) {
		ctx, cancel := context.WithTimeout(s.browser.ctx, 5*time.Second)
		disposeErr = s.withBrowserExecutor(ctx, func(browserCtx context.Context, browser cdp.Session) error {
			_, err := cdp.Call(browserCtx, browser, target.CloseTarget, target.CloseTargetParams{TargetID: s.targetID})
			return err
		})
		cancel()
	}
	s.cancel()
	if s.ownsContext && s.downloadDir != "" {
		s.removeDownloadDir()
	} else if s.downloadDir != "" {
		s.removeOwnDownloadArtifacts()
		if root := s.contextRoot(); root != s {
			ctx, cancel := context.WithTimeout(root.ctx, 5*time.Second)
			_ = ConfigureDownloadsContext(ctx, root.browserContextID, root.downloadDir)
			cancel()
		}
	}
	s.mu.Unlock()
	if s.browser != nil {
		s.browser.removeSession(s)
	}
	if disposeErr != nil && !errors.Is(disposeErr, context.Canceled) {
		return contextError("close session", disposeErr)
	}
	return nil
}

func (s *Session) markTargetDestroyed() {
	// before the lock: an operation waiting on the target holds it, and only this ends that wait
	s.destroyed.Mark()
	s.eventsEnabled.Store(false)
	s.closeEventSubscriptions()
	s.releaseAllResponseHolds()
	s.cancelActiveDownloads()
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		s.clearDialogs()
		s.clearResponseHoldBookkeeping()
		s.clearNetworkBookkeeping()
		s.cancel()
	}
	s.mu.Unlock()
}

// NewTab opens another target in this session's browser context, sharing cookies and storage.
func (s *Session) NewTab(ctx context.Context) (*Session, error) {
	if err := s.tabOnly("new tab"); err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, &Error{Code: CodeSessionClosed, Operation: "new tab", Message: "session is closed"}
	}
	browser := s.browser
	browserContextID := s.browserContextID
	s.mu.Unlock()
	if browser == nil {
		return nil, &Error{Code: CodeSessionClosed, Operation: "new tab", Message: "browser is closed"}
	}
	return browser.openTab(ctx, browserContextID, false, s.contextRoot())
}

func (s *Session) contextRoot() *Session {
	if s.root != nil {
		return s.root
	}
	return s
}

// AddInitScript installs JavaScript that runs before every future document in this tab.
func (s *Session) AddInitScript(ctx context.Context, script string) error {
	if err := s.tabOnly("add init script"); err != nil {
		return err
	}
	return s.serial(ctx, "add init script", func(opCtx context.Context) error {
		identifier, err := AddInitScriptContext(opCtx, script)
		if err == nil {
			s.initScriptIDs = append(s.initScriptIDs, identifier)
		}
		return err
	})
}

// Activate brings this tab to the foreground.
func (s *Session) Activate(ctx context.Context) error {
	if err := s.tabOnly("activate tab"); err != nil {
		return err
	}
	return s.serial(ctx, "activate tab", func(opCtx context.Context) error {
		return s.withBrowserExecutor(opCtx, func(browserCtx context.Context, browser cdp.Session) error {
			_, err := cdp.Call(browserCtx, browser, target.ActivateTarget, target.ActivateTargetParams{TargetID: s.targetID})
			return err
		})
	})
}

func (s *Session) Prepare(ctx context.Context) error {
	if err := s.tabOnly("prepare"); err != nil {
		return err
	}
	return s.serial(ctx, "prepare", func(opCtx context.Context) error {
		if s.ownsContext && s.browser != nil {
			if err := s.browser.closeContextDescendants(opCtx, s); err != nil {
				return err
			}
		}
		s.eventsEnabled.Store(false)
		s.eventGeneration.Add(1)
		s.boundary.reset()
		defer s.eventsEnabled.Store(true)
		wasCrashed := s.hasCrashed()
		if !wasCrashed {
			s.releasePointers(opCtx)
			s.stopScreencastForReset(opCtx)
		}
		s.pointers = nil
		s.discardScreencasts()
		if err := s.cleanupVisualState(opCtx, !wasCrashed); err != nil && !wasCrashed {
			return err
		}
		if err := s.resetResponseHolds(opCtx); err != nil {
			return err
		}
		if err := s.resetNetworkState(opCtx); err != nil {
			return err
		}
		s.clearRequests()
		s.clearConsoleMessages()
		s.clearPageErrors()
		s.clearDialogs()
		if err := s.resetDownloads(opCtx); err != nil {
			return err
		}
		for _, identifier := range s.initScriptIDs {
			if err := RemoveInitScriptContext(opCtx, identifier); err != nil {
				return err
			}
		}
		s.initScriptIDs = nil
		if err := s.removeClock(opCtx); err != nil && !wasCrashed {
			return err
		}
		// Clear storage while the tab still has its current origin. about:blank has an opaque
		// origin, so navigating first would leave localStorage behind for the next spec. A crashed
		// renderer has already lost that storage and no longer answers evaluation requests, so skip
		// straight to the browser-scoped cleanup and recovery navigation in that case.
		if !s.hasCrashed() {
			_ = EvaluateContext(opCtx, `try { window.localStorage.clear(); window.sessionStorage.clear(); } catch (e) {}`, false, nil)
		}
		if err := ClearCookiesContext(opCtx, s.browserContextID); err != nil {
			return err
		}
		emulationErr := s.resetEmulation(opCtx)
		if emulationErr != nil && !wasCrashed {
			return emulationErr
		}
		navigateBlank := func() error {
			_, err := chromedp.Call(opCtx, page.Navigate, page.NavigateParams{URL: "about:blank"})
			return err
		}
		err := navigateBlank()
		if err != nil && s.hasCrashed() {
			err = navigateBlank()
		}
		if err != nil {
			return err
		}
		// Navigating the root first stops its old document from opening another popup while descendant
		// handles are being closed. Re-discover afterward to catch anything spawned during cleanup.
		if s.ownsContext && s.browser != nil {
			if err := s.browser.closeContextDescendants(opCtx, s); err != nil {
				return err
			}
		}
		s.visual.frozen = false
		if err := s.clearVisualColor(opCtx); err != nil {
			return err
		}
		if emulationErr != nil {
			if err := s.resetEmulation(opCtx); err != nil {
				return err
			}
		}
		if err := s.removeClock(opCtx); err != nil {
			return err
		}
		viewportWidth, viewportHeight := s.initialWidth, s.initialHeight
		if s.restoreViewport != nil {
			viewportWidth, viewportHeight = s.restoreViewport.Width, s.restoreViewport.Height
		}
		if err := s.applyViewport(opCtx, viewportWidth, viewportHeight); err != nil {
			return err
		}
		s.restoreViewport = nil
		// the about:blank page Prepare left behind has _biloba when the registration runs it
		if !s.bilobaRegistered || wasCrashed {
			s.installed = false
		}
		s.clearCrashed()
		return nil
	})
}

// Navigate loads a URL and requires the main document response to have HTTP status 200.
func (s *Session) Navigate(ctx context.Context, destination string) error {
	return s.NavigateWithStatus(ctx, destination, http.StatusOK)
}

// NavigateWithStatus loads a URL and requires the main document response to have expectedStatus.
// A 4xx or 5xx page that renders perfectly good HTML is a legitimate thing to test - this is how you
// say so, and it mirrors the Go runner's Biloba.NavigateWithStatus.  Navigate's insistence on 200 is
// an assertion, not a transport rule: unexpected error pages are a broken fixture far more often
// than they are the subject of the test, and letting one through surfaces later as a confusing
// downstream failure instead of at the navigation that caused it.
func (s *Session) NavigateWithStatus(ctx context.Context, destination string, expectedStatus int) error {
	if err := s.tabOnly("navigate"); err != nil {
		return err
	}
	return s.serial(ctx, "navigate", func(opCtx context.Context) error {
		recoveringCrash := s.hasCrashed()
		if !recoveringCrash {
			if err := s.clearVisualFreeze(opCtx); err != nil {
				return err
			}
		}
		width, height := int64(s.initialWidth), int64(s.initialHeight)
		if s.highFidelity && !s.hasCrashed() {
			var sizeErr error
			width, height, sizeErr = ViewportDimensionsContext(opCtx)
			if sizeErr != nil {
				return sizeErr
			}
		}
		restoreDiagnosticsViewport := s.restoreViewport != nil
		if restoreDiagnosticsViewport {
			width = int64(s.restoreViewport.Width)
			height = int64(s.restoreViewport.Height)
		}
		result, err := NavigateRecoveringContext(opCtx, destination, &s.crash)
		// a registered tab's new document already has _biloba, unless it is not a page the registration
		// reaches (a failed navigation's error page) or the renderer is new
		if !s.bilobaRegistered || recoveringCrash || (err != nil && !result.HTTPFailure) {
			s.installed = false
		}
		if err == nil {
			s.clearCrashed()
			s.eventsEnabled.Store(true)
		}
		if recoveringCrash && (err == nil || result.HTTPFailure) {
			s.visual.frozen = false
		}
		if (err == nil || result.HTTPFailure) && (s.highFidelity || restoreDiagnosticsViewport) {
			if viewportErr := s.applyViewport(opCtx, int(width), int(height)); viewportErr != nil {
				return viewportErr
			}
			if restoreDiagnosticsViewport {
				s.restoreViewport = nil
			}
		}
		// Chrome reports a 4xx/5xx document as a loading failure, so that particular error is not
		// a navigation failure - the status we observed is what decides.  Any other error is.
		if err != nil && !result.HTTPFailure {
			return err
		}
		if result.Status != 0 {
			if result.Status != expectedStatus {
				return &Error{Code: CodeNavigation, Operation: "navigate", Message: fmt.Sprintf("expected HTTP status %d", expectedStatus), Observed: result.Status}
			}
			return nil
		}
		// No document response was observed; an HTTP loading failure we could not corroborate
		// with a status still has to surface rather than passing as a successful navigation.
		return err
	})
}

func (s *Session) SetCookies(ctx context.Context, cookies []Cookie) error {
	if err := s.tabOnly("set cookies"); err != nil {
		return err
	}
	return s.serial(ctx, "set cookies", func(opCtx context.Context) error {
		location, err := chromedp.Run(opCtx, chromedp.Location())
		if err != nil {
			return err
		}
		return SetCookiesContext(opCtx, s.browserContextID, location, cookies)
	})
}

// GetCookies reads every cookie in this session's isolated browser context.
func (s *Session) GetCookies(ctx context.Context) ([]Cookie, error) {
	var cookies []Cookie
	err := s.serial(ctx, "get cookies", func(opCtx context.Context) error {
		var readErr error
		cookies, readErr = GetCookiesContext(opCtx, s.browserContextID)
		return readErr
	})
	return cookies, err
}

// ClearCookies clears every cookie in this session's isolated browser context.
func (s *Session) ClearCookies(ctx context.Context) error {
	if err := s.tabOnly("clear cookies"); err != nil {
		return err
	}
	return s.serial(ctx, "clear cookies", func(opCtx context.Context) error {
		return ClearCookiesContext(opCtx, s.browserContextID)
	})
}

func (s *Session) Evaluate(ctx context.Context, script string) (any, error) {
	return s.evaluate(ctx, script, false)
}

// EvaluateAsync evaluates script and waits for a returned promise to settle.
func (s *Session) EvaluateAsync(ctx context.Context, script string) (any, error) {
	return s.evaluate(ctx, script, true)
}

func (s *Session) evaluate(ctx context.Context, script string, awaitPromise bool) (any, error) {
	var result any
	err := s.serial(ctx, "evaluate", func(opCtx context.Context) error {
		return EvaluateContext(opCtx, script, awaitPromise, &result)
	})
	return result, err
}

// SetWindowSize changes this session's emulated viewport.
func (s *Session) SetWindowSize(ctx context.Context, width, height int) error {
	if err := s.tabOnly("set window size"); err != nil {
		return err
	}
	if width <= 0 || height <= 0 {
		return &Error{Code: CodeInvalidArgument, Operation: "set window size", Message: "width and height must be positive"}
	}
	return s.serial(ctx, "set window size", func(opCtx context.Context) error {
		return s.applyViewport(opCtx, width, height)
	})
}

func (s *Session) applyViewport(ctx context.Context, width, height int) error {
	if s.highFidelity {
		return EmulateViewportMatchingScreenContext(ctx, width, height)
	}
	return EmulateViewportContext(ctx, width, height)
}

// SetUpload attaches paths to the first file input matching selector.
func (s *Session) SetUpload(ctx context.Context, selector Selector, paths []string) (Observation, error) {
	found := false
	err := s.serial(ctx, "set upload", func(opCtx context.Context) error {
		if len(paths) == 0 {
			return &Error{Code: CodeInvalidArgument, Operation: "set upload", Message: "at least one path is required"}
		}
		// The node reaches DOM.setFileInputFiles as a remote object rather than a handler response, so a
		// selector that can never work (a pseudo-element, a malformed selector) is refused first by the
		// validation every handler runs; the refusal is CodeInvalidSelector, which ends a poll.
		if _, err := s.runHandler(opCtx, "validate", selector); err != nil {
			return err
		}
		arguments, err := EncodeArgs(selector.Encoded())
		if err != nil {
			return err
		}
		found, err = SetFileInputFilesContext(opCtx, fmt.Sprintf("_biloba.node(...%s)", arguments), paths)
		return err
	})
	return Observation{Found: &found}, err
}

func (s *Session) Click(ctx context.Context, selector Selector) error {
	_, err := s.handler(ctx, "click", selector)
	return err
}

func (s *Session) SetValue(ctx context.Context, selector Selector, value any) error {
	_, err := s.handler(ctx, "setValue", selector, value)
	return err
}

func (s *Session) RealisticClick(ctx context.Context, selector Selector) error {
	return s.serial(ctx, "realistic click", func(opCtx context.Context) error {
		return s.realisticClick(opCtx, selector)
	})
}

// DragTo dispatches trusted pointer input from source to target, for pointer-driven drag libraries
// rather than native HTML5 draggable elements.  Both endpoints are measured at one scroll position
// (scrollToStableDragPoints in biloba.js): measured one at a time, scrolling the target into view can
// move the source, and the press lands on whatever slid into its place.  When no scroll position shows
// both, it fails naming both rather than pressing and releasing in one place, which the page would
// receive as a click on the target.
func (s *Session) DragTo(ctx context.Context, source, target Selector) error {
	return s.serial(ctx, "drag to", func(opCtx context.Context) error {
		encoded, err := encodedArguments("drag to", target)
		if err != nil {
			return err
		}
		response, err := s.runHandlerAsync(opCtx, "scrollToStableDragPoints", source, encoded[0])
		if err != nil {
			return err
		}
		result, _ := response.Result.(map[string]any)
		points := make([]stablePointerPoint, 2)
		for index, key := range []string{"source", "target"} {
			point, ok := result[key].(map[string]any)
			x, xOK := number(point["x"])
			y, yOK := number(point["y"])
			if !ok || !xOK || !yOK {
				return malformed("drag to", response.Result)
			}
			translated, reachable, err := s.translatePointerPoint(opCtx, actionPoint{x: x, y: y})
			if err != nil {
				return err
			}
			points[index] = stablePointerPoint{x: translated.x, y: translated.y, enabled: point["enabled"] == true, inViewport: point["inViewport"] == true, hittable: point["hittable"] == true && reachable}
		}
		src, tgt := points[0], points[1]
		if result["ok"] != true {
			sourceClipper, _ := result["sourceClipper"].(string)
			targetClipper, _ := result["targetClipper"].(string)
			return &Error{Code: CodeActionFailed, Operation: "drag to", Message: fmt.Sprintf("could not put both drag endpoints on screen at the same time: the source (%s) is %s and the target (%s) is %s.  "+
				"A realistic drag presses at the source and releases at the target, so both have to be live at one scroll position; none that Biloba tried showed both.  "+
				"Drag between endpoints that fit a viewport together, or give them more room with setWindowSize",
				source.Description(), DragEndpointStatus(src.enabled, src.inViewport, src.hittable, sourceClipper),
				target.Description(), DragEndpointStatus(tgt.enabled, tgt.inViewport, tgt.hittable, targetClipper))}
		}
		if !src.hittable || !tgt.hittable {
			return &Error{Code: CodeActionFailed, Operation: "drag to", Message: fmt.Sprintf("the embedding page covers this frame where the drag would land: the source (%s) is %s and the target (%s) is %s",
				source.Description(), DragEndpointStatus(src.enabled, src.inViewport, src.hittable, ""),
				target.Description(), DragEndpointStatus(tgt.enabled, tgt.inViewport, tgt.hittable, ""))}
		}
		return DragContext(opCtx, src.x, src.y, tgt.x, tgt.y, 15)
	})
}

// DragEndpointStatus describes one endpoint of a realistic drag the way the two-endpoint failure needs
// to read it: why a real pointer press would not land on it, or that it is fine and the other one is
// the problem.  clipper is the scrolling ancestor holding the endpoint outside its own visible band,
// when there is one; it takes precedence over the hit test, which reports that case as an occlusion and
// sends the reader looking for an overlay that does not exist.
func DragEndpointStatus(enabled, inViewport, hittable bool, clipper string) string {
	switch {
	case !enabled:
		return "disabled"
	case clipper != "":
		return "scrolled out of view inside " + clipper
	case !inViewport:
		return "off-screen"
	case !hittable:
		return "obscured by another element"
	}
	return "in view"
}

// RealisticSetValue sets a value with trusted input; see RealisticSetValue for what each kind of
// input gets.  An element that is not actionable yet is an error the caller's poll retries.
func (s *Session) RealisticSetValue(ctx context.Context, selector Selector, value any) error {
	return s.serial(ctx, "realistic set value", func(opCtx context.Context) error {
		done, err := RealisticSetValue(value, RealisticSetValueOps{
			Operation: "realistic set value",
			Handler: func(name string, args ...any) (HandlerResponse, error) {
				return s.runHandler(opCtx, name, selector, args...)
			},
			HandlerAsync: func(name string, args ...any) (HandlerResponse, error) {
				return s.runHandlerAsync(opCtx, name, selector, args...)
			},
			Point: func(_ string, response HandlerResponse) (Point, bool, error) {
				point, err := s.actionablePointIn(opCtx, response)
				return Point{X: point.x, Y: point.y}, err == nil, err
			},
			Move:  func(point Point) error { return MouseMoveContext(opCtx, point.X, point.Y) },
			Click: func(point Point) error { return PressXYContext(opCtx, point.X, point.Y) },
			Keys:  func(text string) error { return KeyEventContext(opCtx, text) },
		})
		if err == nil && !done {
			err = &Error{Code: CodeActionFailed, Operation: "realistic set value", Message: "element is not actionable"}
		}
		return err
	})
}

func (s *Session) Type(ctx context.Context, selector Selector, keys string, realistic bool) error {
	return s.serial(ctx, "type", func(opCtx context.Context) error {
		if realistic {
			if _, err := s.runHandler(opCtx, "scrollIntoView", selector); err != nil {
				return err
			}
		}
		if _, err := s.runHandler(opCtx, "focus", selector); err != nil {
			return err
		}
		return KeyEventContext(opCtx, keys)
	})
}

func (s *Session) SendKeys(ctx context.Context, keys string) error {
	return s.serial(ctx, "send keys", func(opCtx context.Context) error {
		return KeyEventContext(opCtx, keys)
	})
}

func (s *Session) Visible(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "isVisible", selector)
	return response.observation(response.Success), err
}

func (s *Session) Exists(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "exists", selector)
	return response.observation(response.Success), err
}

func (s *Session) Enabled(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "isEnabled", selector)
	return response.observation(response.Success), err
}

func (s *Session) Clickable(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "isClickable", selector)
	return response.observation(response.Success), err
}

func (s *Session) Text(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getProperty", selector, "innerText")
	return response.observation(response.Result), err
}

func (s *Session) Count(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "count", selector)
	return response.observation(intValue(response.Result)), err
}

func (s *Session) Attribute(ctx context.Context, selector Selector, name string) (Observation, error) {
	response, err := s.handler(ctx, "getAttribute", selector, name)
	return response.observation(response.Result), err
}

func (s *Session) Property(ctx context.Context, selector Selector, name string) (Observation, error) {
	response, err := s.handler(ctx, "getProperty", selector, name)
	return response.observation(response.Result), err
}

func (s *Session) TextForEach(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getPropertyForEach", selector, "textContent")
	return response.observation(response.Result), err
}

func (s *Session) Value(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getValue", selector)
	return response.observation(response.Result), err
}

func (s *Session) ValueLabel(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getValueLabel", selector)
	return response.observation(response.Result), err
}

func (s *Session) URL(ctx context.Context) (Observation, error) {
	var location string
	err := s.serial(ctx, "read URL", func(opCtx context.Context) error {
		var err error
		location, err = LocationContext(opCtx)
		return err
	})
	return Observation{Value: location}, err
}

func (s *Session) CaptureDiagnostics(ctx context.Context, prefix string) (Diagnostics, error) {
	var diagnostics Diagnostics
	err := s.serial(ctx, "capture diagnostics", func(opCtx context.Context) error {
		if err := s.ensureBiloba(opCtx); err != nil {
			return err
		}
		response, err := s.runHandler(opCtx, "outline", Selector{})
		if err == nil {
			outline, _ := response.Result.(string)
			diagnostics.DOMOutline = capOutline(outline)
		}
		path := artifactPath(s.artifactDir, prefix, "png")
		if path == "" {
			return err
		}
		if mkdirErr := os.MkdirAll(s.artifactDir, 0o755); mkdirErr != nil {
			return mkdirErr
		}
		shot, screenshotErr := chromedp.Call(opCtx, page.CaptureScreenshot, page.CaptureScreenshotParams{FromSurface: ptr(true), CaptureBeyondViewport: ptr(false)})
		if screenshotErr != nil {
			return screenshotErr
		}
		image := shot.Data
		if writeErr := os.WriteFile(path, image, 0o644); writeErr != nil {
			return writeErr
		}
		diagnostics.ScreenshotPath = path
		return err
	})
	return diagnostics, err
}

// outlineMaxBytes and outlineTruncationMarker mirror the root package's outline.go.  The engine
// cannot import the root package (the root imports the engine), so the cap is restated here rather
// than shared - it has to stay character-for-character identical to the runner's, since a truncated
// outline is a failure artifact a human compares across the two paths.
const outlineMaxBytes = 32768 // 32 KB hard cap (default; override with BILOBA_OUTLINE_MAX)
const outlineTruncationMarker = "\n... [truncated]"

// outlineCap resolves the byte cap for a captured DOM outline.  By default it is outlineMaxBytes,
// but BILOBA_OUTLINE_MAX lets you raise it (when a failing spec's DOM is truncated right where you
// need it) or disable truncation entirely: set it to a byte count (e.g. "131072") to raise the cap,
// or to "0"/"off"/"none"/"unlimited" to emit the whole outline.  An unparseable value falls back to
// the default.  Keep in sync with the root package's outlineCap.
func outlineCap() int {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("BILOBA_OUTLINE_MAX")))
	if v == "" {
		return outlineMaxBytes
	}
	switch v {
	case "0", "off", "none", "unlimited":
		return -1 // no cap
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return n
	}
	return outlineMaxBytes
}

func capOutline(s string) string {
	return capOutlineWithCap(s, outlineCap())
}

func capOutlineWithCap(s string, maxBytes int) string {
	if maxBytes < 0 || len(s) <= maxBytes {
		return s
	}
	// Find a newline boundary near the cap so we don't cut mid-line.
	cut := strings.LastIndex(s[:maxBytes], "\n")
	if cut < 0 {
		cut = maxBytes
	}
	return s[:cut] + outlineTruncationMarker
}

func (r HandlerResponse) observation(value any) Observation {
	return Observation{Value: value, Found: r.Found}
}

func (s *Session) handler(ctx context.Context, name string, selector Selector, args ...any) (HandlerResponse, error) {
	var response HandlerResponse
	if err := s.waitForDownloadSlot(ctx); err != nil {
		return response, contextError(name, err)
	}
	err := s.serial(ctx, name, func(opCtx context.Context) error {
		var err error
		response, err = s.runHandler(opCtx, name, selector, args...)
		return err
	})
	return response, err
}

func (s *Session) waitForDownloadSlot(ctx context.Context) error {
	if s.browser == nil {
		return nil
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for s.browser.contextDownloadCount(s.browserContextID, time.Now()) >= 10 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return nil
}

func (s *Session) runHandler(ctx context.Context, name string, selector Selector, args ...any) (HandlerResponse, error) {
	return s.runHandlerWithAwait(ctx, name, selector, false, args...)
}

func (s *Session) runHandlerAsync(ctx context.Context, name string, selector Selector, args ...any) (HandlerResponse, error) {
	return s.runHandlerWithAwait(ctx, name, selector, true, args...)
}

func (s *Session) runHandlerWithAwait(ctx context.Context, name string, selector Selector, awaitPromise bool, args ...any) (HandlerResponse, error) {
	if err := s.ensureBiloba(ctx); err != nil {
		return HandlerResponse{}, err
	}
	if err := selector.Err(); err != nil {
		return HandlerResponse{}, &Error{Code: CodeInvalidArgument, Operation: name, Message: err.Error()}
	}
	encodedSelector := selector.Encoded()
	if name == "outline" || name == "blurFocused" || name == "describeFocused" {
		encodedSelector = ""
	}
	run := RunHandlerContext
	if awaitPromise {
		run = RunHandlerAsyncContext
	}
	response, err := run(ctx, name, encodedSelector, args...)
	// the document turned over before biloba.js was in it: install it and run the handler again.  Any
	// other error is the answer - a retry on a target that has gone away would wait for ever.
	if BilobaMissing(err, name) {
		s.installed = false
		if installErr := s.ensureBiloba(ctx); installErr != nil {
			return response, installErr
		}
		response, err = run(ctx, name, encodedSelector, args...)
	}
	if err != nil {
		return response, err
	}
	if response.Err != "" && response.Fatal {
		code := CodeInvalidSelector
		if response.Argument {
			code = CodeInvalidArgument
		}
		return response, &Error{Code: code, Operation: name, Message: response.Err}
	}
	if response.Err != "" {
		code := CodeActionFailed
		if name != "click" && name != "setValue" {
			code = CodeNotFound
		}
		return response, &Error{Code: code, Operation: name, Message: response.Err, Observed: response.Result}
	}
	if !response.Success {
		return response, &Error{Code: CodeConditionNotMet, Operation: name, Message: "operation did not succeed", Observed: response.Result}
	}
	return response, nil
}

func (s *Session) realisticClick(ctx context.Context, selector Selector) error {
	point, err := s.actionablePoint(ctx, selector)
	if err != nil {
		return err
	}
	// moving the pointer runs the page's handlers, so look at the target again before pressing
	if err := MouseMoveContext(ctx, point.x, point.y); err != nil {
		return err
	}
	point, err = s.settledPointerTarget(ctx, selector, nil, point)
	if err != nil {
		return err
	}
	return PressXYContext(ctx, point.x, point.y)
}

type actionPoint struct{ x, y float64 }

func (s *Session) actionablePoint(ctx context.Context, selector Selector) (actionPoint, error) {
	response, err := s.runHandlerAsync(ctx, "scrollToStablePoint", selector)
	if err != nil {
		return actionPoint{}, err
	}
	return s.actionablePointIn(ctx, response)
}

// actionablePointIn checks the point a scroll handler returned is one a real click can use and moves
// it into the tab's viewport.
func (s *Session) actionablePointIn(ctx context.Context, response HandlerResponse) (actionPoint, error) {
	point, ok := response.Result.(map[string]any)
	if !ok {
		return actionPoint{}, &Error{Code: CodeActionFailed, Operation: "resolve pointer target", Message: fmt.Sprintf("unexpected scroll point: %v", response.Result)}
	}
	x, xOK := number(point["x"])
	y, yOK := number(point["y"])
	if !xOK || !yOK || point["enabled"] != true || point["inViewport"] != true || point["hittable"] != true {
		return actionPoint{}, notActionable(point)
	}
	translated, reachable, err := s.translatePointerPoint(ctx, actionPoint{x: x, y: y})
	if err != nil {
		return actionPoint{}, err
	}
	if !reachable {
		return actionPoint{}, frameObscuredError()
	}
	return translated, nil
}

// notActionable is the refusal for a point a real click would not reach, carrying the reason biloba.js
// measured with it.
func notActionable(point map[string]any) error {
	message := "element is not actionable"
	if reason, _ := point["reason"].(string); reason != "" {
		message = reason
	}
	return &Error{Code: CodeActionFailed, Operation: "resolve pointer target", Message: message}
}

// registerBilobaOnNewDocument hands Chrome the script to run at the start of every document of a tab.
// A variable so a spec can make the registration fail.
var registerBilobaOnNewDocument = InstallScriptOnNewDocumentContext

// bilobaSends counts the times ensureBiloba sent the whole of biloba.js into a page.
var bilobaSends atomic.Int64

// registerBiloba asks Chrome to run biloba.js at the start of every document this tab creates from
// here on, which is what makes "window._biloba exists on every page load" something Chrome keeps
// true rather than something Biloba repairs after each navigation.  The document already open when
// the session is set up has no copy, so ensureBiloba still installs there on first use.  A failed
// registration is not an error: the tab keeps the per-navigation reinstall, and runHandlerWithAwait
// still reinstalls and retries when a handler call finds _biloba missing.  Not for frame handles,
// which are scoped to one document.
func (s *Session) registerBiloba(ctx context.Context) {
	s.bilobaRegistered = registerBilobaOnNewDocument(ctx, bilobaJS) == nil
}

func (s *Session) ensureBiloba(ctx context.Context) error {
	if s.installed {
		return nil
	}
	bilobaSends.Add(1)
	if err := EvaluateContext(ctx, bilobaJS, false, nil); err != nil {
		return err
	}
	s.installed = true
	return nil
}

func (s *Session) serial(requestCtx context.Context, operation string, run func(context.Context) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return &Error{Code: CodeSessionClosed, Operation: operation, Message: "session is closed"}
	}
	// Navigate and prepare are how a crashed page comes back, so they always get through; anything
	// else would otherwise sit on a renderer that will never answer until its deadline expires.
	recovers := operation == "navigate" || operation == "prepare"
	pageCrashed := func() *Error {
		return &Error{
			Code:      CodePageCrashed,
			Operation: operation,
			Message:   "the page crashed; navigate the session again to recover it",
		}
	}
	if !recovers && s.hasCrashed() {
		return pageCrashed()
	}
	targetDestroyed := func() *Error {
		return &Error{Code: CodeSessionClosed, Operation: operation, Message: "the session's target was closed"}
	}
	if s.destroyed.Crashed() {
		return targetDestroyed()
	}
	opCtx, cancel := executorContext(s.ctx, requestCtx)
	defer cancel()
	// Interrupt an operation waiting on the target when Chrome destroys it.
	opCtx, cancelOnDestroyed := s.destroyed.Interrupt(opCtx)
	defer cancelOnDestroyed()
	if s.frameID != "" {
		if err := s.validateFrameDocument(opCtx); err != nil {
			return err
		}
		if s.frameWorld.id != 0 {
			opCtx = withExecutionContext(opCtx, s.frameWorld)
		}
	}
	if !recovers {
		// Interrupt an operation that is already waiting on the renderer when it dies.  Without this
		// the crash is only noticed by the *next* call, and this one still burns its whole deadline.
		var cancelOnCrash context.CancelFunc
		opCtx, cancelOnCrash = s.crash.Interrupt(opCtx)
		defer cancelOnCrash()
	}
	err := run(opCtx)
	if err == nil {
		return nil
	}
	if !recovers && s.hasCrashed() {
		return pageCrashed()
	}
	// chromedp ends a command Chrome never answered when the target detaches, which can be before
	// markTargetDestroyed runs.  A frame's own target going away is its frame's, reported below.
	if s.destroyed.Crashed() || (s.frameID == "" && errors.Is(err, chromedp.ErrTargetDetached)) {
		return targetDestroyed()
	}
	if requestCtx.Err() != nil {
		return requestContextError(operation, requestCtx, err)
	}
	// If the document disappeared after validation, report the stale handle rather
	// than turning Chrome's missing-context response into a generic action failure.
	if s.frameID != "" {
		if frameContextGone(err) {
			return staleFrameError(operation, s.frameID)
		}
		if s.ctx.Err() == nil {
			if world, worldErr := mainFrameWorld(s.ctx, s.frameID); worldErr != nil || world.uniqueID != s.frameWorld.uniqueID {
				return staleFrameError(operation, s.frameID)
			}
		}
	}
	var engineErr *Error
	if errors.As(err, &engineErr) {
		return engineErr
	}
	// Both a caller cancelling and the browser exiting arrive here as context.Canceled, because
	// opCtx descends from both the session and the request.  Telling them apart is the whole
	// difference between "you asked me to stop" and "Chrome is gone": only the second is fatal, and
	// only the second should stop a poll rather than be retried until the deadline.
	if (s.ctx.Err() != nil || BrowserLost(s.ctx)) && requestCtx.Err() == nil {
		return &Error{
			Code:      CodeBrowserGone,
			Operation: operation,
			Message:   "the browser is no longer available (it exited, crashed, or was closed)",
			Cause:     err,
		}
	}
	return requestContextError(operation, requestCtx, err)
}

func requestContextError(operation string, requestCtx context.Context, err error) *Error {
	if requestErr := requestCtx.Err(); requestErr != nil {
		result := contextError(operation, requestErr)
		var engineErr *Error
		if errors.As(err, &engineErr) {
			result.Operation = engineErr.Operation
		}
		return result
	}
	return contextError(operation, err)
}

func (s *Session) withBrowserExecutor(ctx context.Context, run func(context.Context, cdp.Session) error) error {
	return run(ctx, chromedp.FromContext(s.ctx).Browser)
}

func intValue(value any) int {
	switch typed := value.(type) {
	case float64:
		return int(typed)
	case int:
		return typed
	default:
		return 0
	}
}
