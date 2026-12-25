package engine

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

type TabQuery struct {
	SpawnedOnly bool
	Title       *Expectation
	URL         *Expectation
	HasElement  *Selector
}

// Tabs discovers and returns every page target in this session's isolated browser context.
func (s *Session) Tabs(ctx context.Context) ([]*Session, error) {
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return nil, &Error{Code: CodeSessionClosed, Operation: "list tabs", Message: "session is closed"}
	}
	if s.browser == nil {
		return nil, &Error{Code: CodeSessionClosed, Operation: "list tabs", Message: "browser is closed"}
	}
	return s.tabs(ctx)
}

// tabs is used by root Prepare while the root's serial lock is held.
func (s *Session) tabs(ctx context.Context) ([]*Session, error) {
	opCtx, cancel := executorContext(s.browser.ctx, ctx)
	defer cancel()
	listed, err := cdp.Call(opCtx, chromedp.FromContext(opCtx).Browser, target.GetTargets, target.GetTargetsParams{})
	if err != nil {
		return nil, contextError("list tabs", err)
	}
	infos := listed.TargetInfos
	out := []*Session{}
	for _, info := range infos {
		if info.Type != "page" || info.BrowserContextID != s.browserContextID {
			continue
		}
		tab, attachErr := s.browser.sessionForTarget(ctx, info.TargetID, info.OpenerID, s.contextRoot())
		if attachErr != nil {
			return nil, attachErr
		}
		if tab == nil {
			continue
		}
		out = append(out, tab)
	}
	return out, nil
}

// A brand-new or app-spawned target can transiently fail - not wedge - its first attach under heavy
// parallel load, and Chrome keeps a closing target visible in Target.getTargets for a few tens of
// milliseconds while it tears down.  Both are mirrored from registerTabFor in biloba.go: retry the
// probe on the same context, and give it a watchdog of its own rather than spending the caller's
// deadline.  A target that still will not attach is skipped, not raised - otherwise one dying popup
// fails the whole listTabs, and with it the Prepare that calls it.
const (
	tabProbeAttempts     = 3
	tabProbeRetryBackoff = 50 * time.Millisecond
	tabAttachTimeout     = 20 * time.Second
)

// attachAttemptReturned, when set, runs as an attach attempt returns, before the probe records whether
// it attached.  It is the seam a spec uses to hold an attempt there while the caller gives up.
var attachAttemptReturned func()

func (b *Browser) sessionForTarget(ctx context.Context, targetID, openerID target.ID, root *Session) (*Session, error) {
	if existing, settled, err := b.registeredSessionForTarget(targetID, openerID); settled {
		return existing, err
	}
	// The probe runs unlocked.  Holding b.mu across it puts every other session on this worker -
	// OpenSession, openTab, Close, Sessions, target reconciliation - behind a round trip to a target
	// that may be mid-teardown.  listenToSession's own comment says as much from the other side.
	tabCtx, detachTab := newTabContext(b.ctx, targetID)
	// Discarding a tab closes it if this attachment got as far as attaching, as chromedp did when it
	// cancelled the context of a target it had attached (see newTabContext).  A popup whose attach did
	// not get that far - the caller gave up first - is the page's, and stays open.
	probe := &AttachProbe{}
	cancelTab := func() {
		detachTab()
		probe.Settle(func(attachedThrough bool) {
			if attachedThrough {
				b.discardTarget(targetID)
			}
		})
	}
	if !attachProbeSucceeds(ctx, tabCtx, probe) {
		cancelTab()
		// A target that will not attach is skipped - it is almost always one Chrome is still
		// reporting while it tears down.  The caller giving up is a different thing and stays an
		// error, or a cancelled Prepare would quietly report an empty tab list.
		if ctx.Err() != nil {
			return nil, contextError("attach tab", ctx.Err())
		}
		return nil, nil
	}
	// The target can close while it is being set up (a popup closing itself), and nothing answers a
	// command sent to a session Chrome has detached.  removeDestroyedTarget only reaches a registered
	// session, and Chrome may have reported the target destroyed before this attach took b.mu, so the
	// session is watched from here for as long as it lives (WatchTargetGone also sees a detach that
	// came before the watch).  Its setup commands run on a context the watch ends; a target that goes
	// before it is registered is skipped, as one that will not attach is, and one that goes after is
	// marked destroyed.
	setupCtx, stopSetup := context.WithCancel(tabCtx)
	defer stopSetup()
	var gone CrashSignal
	var registered atomic.Pointer[Session]
	if err := WatchTargetGone(tabCtx, func() {
		gone.Mark()
		stopSetup()
		if session := registered.Load(); session != nil {
			go session.markTargetDestroyed()
		}
	}); err != nil {
		cancelTab()
		return nil, contextError("attach tab", err)
	}
	// (asking chromedp too: the watch calls onGone from a goroutine, which a setup command its target took
	// with it can fail ahead of)
	isGone := func() bool { return gone.Crashed() || TargetGone(tabCtx) }
	skipGone := func() (*Session, error) {
		cancelTab()
		return nil, nil
	}
	b.mu.Lock()
	// Re-check under the lock: the browser may have closed, the target may have been destroyed, or
	// another goroutine may have attached to it while we were probing.
	if b.closed {
		b.mu.Unlock()
		cancelTab()
		return nil, &Error{Code: CodeSessionClosed, Operation: "attach tab", Message: "browser is closed"}
	}
	if _, closed := b.closedIDs[targetID]; closed {
		b.mu.Unlock()
		cancelTab()
		return nil, nil
	}
	for session := range b.sessions {
		if session.targetID == targetID {
			if session.openerID == "" {
				session.openerID = openerID
			}
			b.mu.Unlock()
			// Another goroutine attached it first: drop this attachment, not the tab it now owns.
			detachTab()
			return session, nil
		}
	}
	defer b.mu.Unlock()
	session := &Session{
		browser: b, ctx: tabCtx, cancel: detachTab, browserContextID: root.browserContextID,
		targetID: targetID, openerID: openerID, root: root, artifactDir: b.artifactDir,
		initialWidth: b.windowWidth, initialHeight: b.windowHeight,
		highFidelity: b.mode == ChromeModeHeadless, cacheEnabled: true,
	}
	if session.initialWidth <= 0 || session.initialHeight <= 0 {
		width, height, sizeErr := ViewportDimensionsContext(setupCtx)
		if sizeErr != nil {
			if isGone() {
				return skipGone()
			}
			cancelTab()
			return nil, contextError("read initial window size", sizeErr)
		}
		session.initialWidth, session.initialHeight = int(width), int(height)
	}
	if err := session.applyViewport(setupCtx, session.initialWidth, session.initialHeight); err != nil {
		if isGone() {
			return skipGone()
		}
		cancelTab()
		return nil, contextError("apply initial viewport", err)
	}
	if err := SetFocusEmulationContext(setupCtx); err != nil {
		if isGone() {
			return skipGone()
		}
		cancelTab()
		return nil, contextError("enable focus emulation", err)
	}
	session.eventsEnabled.Store(true)
	if err := b.listenToSession(session); err != nil {
		cancelTab()
		return nil, contextError("listen to tab", err)
	}
	if err := session.setupDownloads(setupCtx); err != nil {
		if isGone() {
			return skipGone()
		}
		cancelTab()
		return nil, contextError("configure downloads", err)
	}
	session.registerBiloba(setupCtx)
	registered.Store(session)
	if isGone() { // the watch may have run before it could see the session
		registered.Store(nil)
		return skipGone()
	}
	b.sessions[session] = struct{}{}
	return session, nil
}

func (s *Session) WaitForTab(ctx context.Context, query TabQuery, policy PollPolicy) (*Session, error) {
	var matched *Session
	validated := query.HasElement == nil
	_, err := Poll(ctx, policy, func(attemptCtx context.Context) (Observation, bool, error) {
		if !validated {
			// Checked in this session before any tab is found, so a selector that can never work (a
			// pseudo-element, a malformed selector) fails at once even when there is no tab to ask.
			if _, validateErr := s.handler(attemptCtx, "validate", *query.HasElement); validateErr != nil {
				if IsFatal(validateErr) {
					return Observation{}, false, validateErr
				}
			} else {
				validated = true
			}
		}
		tabs, listErr := s.Tabs(attemptCtx)
		if listErr != nil {
			return Observation{}, false, listErr
		}
		for _, tab := range tabs {
			if query.SpawnedOnly && tab.openerID != s.targetID {
				continue
			}
			ok, matchErr := tab.matchesTabQuery(attemptCtx, query)
			if matchErr != nil {
				return Observation{}, false, matchErr
			}
			if ok {
				matched = tab
				return Observation{Value: tab.targetID}, true, nil
			}
		}
		return Observation{Value: len(tabs)}, false, nil
	})
	return matched, err
}

func (s *Session) matchesTabQuery(ctx context.Context, query TabQuery) (bool, error) {
	if query.Title != nil {
		value, err := s.Title(ctx)
		if err != nil {
			return false, err
		}
		matched, err := MatchExpectation(value, *query.Title)
		if err != nil || !matched {
			return false, err
		}
	}
	if query.URL != nil {
		value, err := s.URL(ctx)
		if err != nil {
			return false, err
		}
		matched, err := MatchExpectation(value.Value, *query.URL)
		if err != nil || !matched {
			return false, err
		}
	}
	if query.HasElement != nil {
		value, err := s.Exists(ctx, *query.HasElement)
		if err != nil {
			return false, err
		}
		if found, ok := value.Value.(bool); !ok || !found {
			return false, nil
		}
	}
	return true, nil
}

// registeredSessionForTarget answers from the registry alone, without attaching.  settled reports
// whether the answer is final; when it is false the caller has to attach.
func (b *Browser) registeredSessionForTarget(targetID, openerID target.ID) (session *Session, settled bool, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, true, &Error{Code: CodeSessionClosed, Operation: "attach tab", Message: "browser is closed"}
	}
	if _, closed := b.closedIDs[targetID]; closed {
		return nil, true, nil // destroyed: the caller skips it rather than failing
	}
	for existing := range b.sessions {
		if existing.targetID == targetID {
			if existing.openerID == "" {
				existing.openerID = openerID
			}
			return existing, true, nil
		}
	}
	return nil, false, nil
}

// attachProbeSucceeds runs Runtime.evaluate against a freshly attached target, retrying a transient
// failure on the same context.  It never cancels between attempts: once the attach has landed,
// cancelling closes a healthy target out from under its owner.
//
// The attempts run through probe, which records whether one attached the target.  An attempt can
// still be running when this gives up; the caller's cleanup waits for it through probe.Settle.
func attachProbeSucceeds(ctx context.Context, tabCtx context.Context, probe *AttachProbe) bool {
	for attempt := range tabProbeAttempts {
		if attempt > 0 {
			select {
			case <-time.After(tabProbeRetryBackoff):
			case <-ctx.Done():
				return false
			}
		}
		done := probe.Try(tabCtx, func() error {
			err := chromedp.Do(tabCtx, chromedp.Evaluate[chromedp.Void]("1"))
			if attachAttemptReturned != nil {
				attachAttemptReturned()
			}
			return err
		})
		select {
		case err := <-done:
			if err == nil {
				return true
			}
			if TargetGone(tabCtx) {
				return false // it closed under the attach: another attempt would wait on nothing
			}
		case <-time.After(tabAttachTimeout):
			return false // a genuine wedge; a context timeout cannot unblock it
		case <-ctx.Done():
			return false
		}
	}
	return false
}
