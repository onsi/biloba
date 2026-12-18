package biloba

import (
	"context"
	"errors"
	"fmt"

	"github.com/onsi/biloba/engine"
	"github.com/onsi/gomega"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

/*
Realistic() returns a lightweight view of this tab whose DOM interactions are performed with *real* Chrome DevTools Protocol input instead of Biloba's fast atomic JavaScript simulations.  It is meant for the handful of specs that need to guard the realism Biloba otherwise trades away for speed (CLAUDE.md principle 2) - occlusion, scroll-into-view, and genuine CSS :hover.

Use it per-spec:

	rb := b.Realistic()
	rb.Click("#submit")                           // scrolls into view, refuses to click through an overlay, dispatches a real mouse click
	Eventually(".menu").Should(rb.Hover())        // moves the real mouse, activating CSS :hover

The returned *Biloba shares this tab's Chrome connection and state - it is the same tab, just with its interactions routed through CDP.  The default (non-realistic) tab is unchanged, so the bulk of your suite keeps Biloba's fast, atomic behavior.

What realistic mode does differently:
  - Click: scrolls the element to the viewport center, waits for its box to stop moving, verifies it is enabled and is the topmost element at its centroid (so an occluding overlay or an off-screen element does NOT click through - it polls/fails like a real interaction), moves the real pointer to it, then dispatches a real mousePressed/mouseReleased.  Coordinates inside same-origin >>> iframes are translated to the top-level viewport.
  - ClickEachImmediately: clicks every matching element with real input (scrolling+re-measuring each in turn), skipping any that are hidden/disabled/off-screen/obscured.
  - DragTo: measures both endpoints at ONE scroll position, then presses at the source, moves, and releases at the target with real CDP mouse input.  A drag between two rows of the same overflow:auto list works; endpoints that no scroll position can show together fail, naming both, instead of pressing and releasing in one place (which the page receives as a click on the target).
  - Hover: scrolls into view and moves the real mouse to the centroid, which activates genuine CSS :hover (Biloba's synthetic Hover does not).
  - SetValue: text inputs are focused with a real click, cleared, and typed with real key events (then blurred to fire change); checkboxes and radios are set with a real click (on the radio holding the value, so a covered one is refused like any realistic click).  <select> and multi-selects fall back to the fast JS path, since native pickers can't be driven by a real pointer (Playwright's selectOption sets them programmatically too).
  - Type/SendKeysToWindowImmediately: already use real CDP key events; realistic mode additionally scrolls the element into view before typing.

Realistic interactions cost real CDP round-trips and can reintroduce the timing sensitivity Biloba's atomic model avoids - that is the deliberate cost, which is why it is opt-in per spec.  (Focus stays a plain JS focus, matching how real engines focus elements without a side-effecting click.)

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Realistic() *Biloba {
	rb := *b
	rb.realistic = true
	return &rb
}

// clickPoint is the centroid + actionability snapshot returned by the measurePoint primitive.
type clickPoint struct {
	x, y       float64
	inViewport bool
	hittable   bool
	enabled    bool
	// reason says why a real click here would be refused ("" when it would not be), as biloba.js measured it
	reason string
}

// refusal is the error that carries why a real click at the point would be refused, or nil when it
// would not be.  Returned as (false, refusal) a polling matcher retries it and the timeout shows the
// last one; Immediate() fails with it at once.  It names the selector because Gomega's report of a
// matcher's error does not.
func (pt clickPoint) refusal(selector any) error {
	if pt.enabled && pt.inViewport && pt.hittable {
		return nil
	}
	reason := pt.reason
	if reason == "" {
		reason = "a real click there would be refused"
	}
	return fmt.Errorf("%v is not actionable: %s", selector, reason)
}

// pointFromResult decodes a measurePoint object returned by the browser into a clickPoint.
func pointFromResult(result any) (clickPoint, bool) {
	m, ok := result.(map[string]any)
	if !ok {
		return clickPoint{}, false
	}
	return clickPoint{
		x:          toFloat64(m["x"]),
		y:          toFloat64(m["y"]),
		inViewport: m["inViewport"] == true,
		hittable:   m["hittable"] == true,
		enabled:    m["enabled"] == true,
		reason:     reasonOf(m),
	}, true
}

func reasonOf(m map[string]any) string {
	reason, _ := m["reason"].(string)
	return reason
}

// scrollToStablePoint scrolls the element matching selector to the viewport center, waits for its
// box to stop moving, and returns its centroid plus whether a real mouse event there would land on
// it.  A missing or hidden element surfaces as an error (so matcher callers keep polling).
func (b *Biloba) scrollToStablePoint(selector any) (clickPoint, error) {
	r := b.runBilobaHandlerAsync("scrollToStablePoint", selector)
	if r.Error() != nil {
		return clickPoint{}, r.Error()
	}
	return b.clickPointFrom("scrollToStablePoint", r.Result)
}

// scrollToStableOffsetPoint is scrollToStablePoint for the point (offsetX, offsetY) from the element's
// top-left corner instead of its centroid.
func (b *Biloba) scrollToStableOffsetPoint(selector any, offsetX, offsetY float64) (clickPoint, error) {
	r := b.runBilobaHandlerAsync("scrollToStableOffsetPoint", selector, offsetX, offsetY)
	if r.Error() != nil {
		return clickPoint{}, r.Error()
	}
	return b.clickPointFrom("scrollToStableOffsetPoint", r.Result)
}

// clickPointFrom decodes the point a scroll handler returned and moves it into the tab's viewport.
func (b *Biloba) clickPointFrom(handler string, result any) (clickPoint, error) {
	pt, ok := pointFromResult(result)
	if !ok {
		return clickPoint{}, fmt.Errorf("unexpected %s result: %v", handler, result)
	}
	return b.tabClickPoint(pt)
}

// tabClickPoint moves a point biloba.js measured in a frame's viewport into its tab's viewport, where
// real input lands.  biloba.js can only check occlusion inside the frame's document, so a point that
// something in the embedding page covers is reported as not hittable here.  A tab's points pass through.
func (b *Biloba) tabClickPoint(pt clickPoint) (clickPoint, error) {
	if b.frame == nil {
		return pt, nil
	}
	x, y, reachable, err := b.toTabPoint(pt.x, pt.y)
	if err != nil {
		return clickPoint{}, err
	}
	if pt.hittable && !reachable {
		pt.reason = "the point is covered in the embedding document"
	}
	pt.x, pt.y, pt.hittable = x, y, pt.hittable && reachable
	return pt, nil
}

// realisticClickEach clicks every matching element with real CDP input, scrolling and re-measuring
// each one in turn (positions shift as earlier clicks mutate the page).  Elements that are missing,
// hidden, disabled, off-screen, or obscured are skipped - mirroring fast ClickEachImmediately, which clicks
// only the visible+enabled matches.
func (b *Biloba) realisticClickEach(selector any) error {
	count := b.runBilobaHandler("count", selector)
	if count.Error() != nil {
		return count.Error()
	}
	for i := 0; i < count.ResultInt(); i++ {
		r := b.runBilobaHandler("scrollToAndPointAt", selector, i)
		if r.Error() != nil {
			return r.Error()
		}
		pt, ok := pointFromResult(r.Result) // nil result (missing/hidden) => skip
		if !ok || !pt.enabled || !pt.inViewport || !pt.hittable {
			continue
		}
		pt, err := b.tabClickPoint(pt)
		if err != nil {
			return err
		}
		if !pt.hittable {
			continue
		}
		if err := b.runEngine("dispatch realistic mouse movement", func(ctx context.Context) error {
			return engine.MouseMoveContext(ctx, pt.x, pt.y)
		}); err != nil {
			return err
		}
		// the move ran the page's handlers: measure again, and click where the match is now (skipping it
		// when it has moved off, been covered or been disabled, as for any unreachable match)
		again := b.runBilobaHandler("scrollToAndPointAt", selector, i, true)
		if again.Error() != nil {
			return again.Error()
		}
		settled, ok := pointFromResult(again.Result)
		if !ok || !settled.enabled || !settled.inViewport || !settled.hittable {
			continue
		}
		if settled, err = b.tabClickPoint(settled); err != nil {
			return err
		}
		if !settled.hittable || engine.PointerMoveChange(engine.Point{X: pt.x, Y: pt.y}, engine.Point{X: settled.x, Y: settled.y}, nil) != "" {
			continue
		}
		if err := b.runEngine("dispatch realistic click input", func(ctx context.Context) error {
			return engine.PressXYContext(ctx, settled.x, settled.y)
		}); err != nil {
			return err
		}
	}
	return nil
}

// modifierMask folds the requested keyboard modifiers into the CDP modifier bitmask.
func modifierMask(modifiers []clickModifier) chromedp.Modifier {
	mask := chromedp.ModifierNone
	for _, m := range modifiers {
		switch m {
		case modShift:
			mask |= chromedp.ModifierShift
		case modControl:
			mask |= chromedp.ModifierCtrl
		case modAlt:
			mask |= chromedp.ModifierAlt
		case modMeta:
			mask |= chromedp.ModifierMeta
		}
	}
	return mask
}

// resolvePointerTarget scrolls the element matching selector to a stable point and returns the
// top-level viewport coordinates a realistic pointer interaction should target: the actionable
// centroid, or with an At offset the point that far from the element's top-left corner.  Either way
// the point itself is what is checked - the element is enabled, the point is in view, and the element
// is the topmost thing there, in its own document and through every parent frame.  ok=false with a
// nil err means the element is present but not actionable yet (matcher callers poll); a non-nil err
// is a hard failure (missing/hidden element).
func (b *Biloba) resolvePointerTarget(selector any, cfg pointerConfig) (float64, float64, bool, error) {
	var pt clickPoint
	var err error
	if cfg.hasOffset {
		pt, err = b.scrollToStableOffsetPoint(selector, cfg.offsetX, cfg.offsetY)
	} else {
		pt, err = b.scrollToStablePoint(selector)
	}
	if err != nil {
		return 0, 0, false, err
	}
	if err := pt.refusal(selector); err != nil {
		return 0, 0, false, err
	}
	return pt.x, pt.y, true, nil
}

// realisticMouseClick is the shared realistic implementation behind Click, DblClick, RightClick, and
// MiddleClick.  It resolves the actionable point (honoring any At offset), moves the real pointer
// there - so pointerover/pointermove/mousemove fire and hover state is set, matching how a real user
// arrives at an element - then dispatches real CDP mouse input with the requested button, click
// count (2 => two press/release pairs with an incrementing clickCount, which is what the renderer
// keys a genuine dblclick off of), and held modifiers.  It returns (true, nil) on a real click,
// (false, nil) when the element is present but not yet actionable (matcher callers poll), and
// (false, err) on a hard error.
func (b *Biloba) realisticMouseClick(selector any, cfg pointerConfig, button input.MouseButton, clickCount int) (bool, error) {
	x, y, ok, err := b.resolvePointerTarget(selector, cfg)
	if err != nil || !ok {
		return ok, err
	}
	x, y, err = b.moveOntoTarget(selector, cfg, x, y)
	if err != nil {
		return false, err
	}
	if err := b.runEngine("dispatch realistic mouse input", func(ctx context.Context) error {
		return engine.MousePressContext(ctx, x, y, button, clickCount, modifierMask(cfg.modifiers))
	}); err != nil {
		return false, err
	}
	return true, nil
}

// moveOntoTarget moves the real pointer to (x, y), where resolvePointerTarget put the target, and looks
// at the target again before anything is pressed.  Moving runs the page's own handlers (pointerenter,
// mousemove, :hover rules), and they can move the target, cover it, replace it or disable it, so the press
// goes where the target is after the move.  When it is somewhere else the error says so and the caller
// tries again from the start (a polling caller does; the pointer is already there by then).  The second
// look is measurePointNow: no scroll and no wait, one round trip.
func (b *Biloba) moveOntoTarget(selector any, cfg pointerConfig, x, y float64) (float64, float64, error) {
	if err := b.runEngine("dispatch realistic mouse movement", func(ctx context.Context) error {
		return engine.MouseMoveContext(ctx, x, y)
	}); err != nil {
		return 0, 0, err
	}
	args := []any{}
	if cfg.hasOffset {
		args = append(args, cfg.offsetX, cfg.offsetY)
	}
	r := b.runBilobaHandler("measurePointNow", selector, args...)
	var again clickPoint
	err := r.Error()
	if err == nil {
		if again, err = b.clickPointFrom("measurePointNow", r.Result); err == nil {
			err = again.refusal(selector)
		}
	}
	if message := engine.PointerMoveChange(engine.Point{X: x, Y: y}, engine.Point{X: again.x, Y: again.y}, err); message != "" {
		return 0, 0, errors.New(message)
	}
	return again.x, again.y, nil
}

func (b *Biloba) realisticClick(selector any, cfg pointerConfig) (bool, error) {
	return b.realisticMouseClick(selector, cfg, input.MouseButtonLeft, 1)
}

func (b *Biloba) realisticDblClick(selector any, cfg pointerConfig) (bool, error) {
	return b.realisticMouseClick(selector, cfg, input.MouseButtonLeft, 2)
}

func (b *Biloba) realisticRightClick(selector any, cfg pointerConfig) (bool, error) {
	return b.realisticMouseClick(selector, cfg, input.MouseButtonRight, 1)
}

func (b *Biloba) realisticMiddleClick(selector any, cfg pointerConfig) (bool, error) {
	return b.realisticMouseClick(selector, cfg, input.MouseButtonMiddle, 1)
}

// realisticTap implements Tap for realistic mode.  It resolves the actionable point (honoring any At
// offset; keyboard modifiers don't apply to touch), then dispatches a real CDP touch
// (touchStart/touchEnd) there.  Chrome rejects DispatchTouchEvent unless touch input is enabled for
// the target, so we enable touch emulation inline immediately before dispatching - keeping it local
// to this call rather than leaving global state that could leak into other specs sharing the root tab.
func (b *Biloba) realisticTap(selector any, cfg pointerConfig) (bool, error) {
	x, y, ok, err := b.resolvePointerTarget(selector, cfg)
	if err != nil || !ok {
		return ok, err
	}
	if err := b.runEngine("dispatch realistic touch input", func(ctx context.Context) error {
		return engine.TouchTapContext(ctx, x, y)
	}); err != nil {
		return false, err
	}
	return true, nil
}

// dragEndpointStatus describes an endpoint the way the two-endpoint failure needs to read it: why a
// real pointer press would not land on it, or that it is fine and the other one is the problem.
// clipper is the scrolling ancestor holding the endpoint outside its own visible band, when there is
// one - it takes precedence over the hit-test reading, which reports that case as an occlusion and
// sends the reader looking for an overlay that does not exist.
func dragEndpointStatus(pt clickPoint, clipper string) string {
	switch {
	case !pt.enabled:
		return "disabled"
	case clipper != "":
		return "scrolled out of view inside " + clipper
	case !pt.inViewport:
		return "off-screen"
	case !pt.hittable:
		return "obscured by another element"
	}
	return "in view"
}

// scrollToStableDragPoints measures both endpoints of a realistic drag at one scroll position - see
// scrollToStableDragPoints in biloba.js for why they cannot be measured one at a time.  When no scroll
// position shows both it returns an error rather than points: a drag whose endpoints are not both live
// is not a drag Biloba can dispatch, and dispatching it anyway presses and releases in the same place,
// which the page receives as a click on the target.  An error (rather than a soft "not yet") keeps the
// Eventually polling - a list still settling gets there - while putting the diagnosis in the timeout
// message instead of leaving the spec to fail on the state a stray click produced.
func (b *Biloba) scrollToStableDragPoints(source, target any) (clickPoint, clickPoint, error) {
	encodedTarget, err := encodeSelectorArg(target)
	if err != nil {
		return clickPoint{}, clickPoint{}, err
	}
	r := b.runBilobaHandlerAsync("scrollToStableDragPoints", source, encodedTarget)
	if r.Error() != nil {
		return clickPoint{}, clickPoint{}, r.Error()
	}
	m, ok := r.Result.(map[string]any)
	if !ok {
		return clickPoint{}, clickPoint{}, fmt.Errorf("unexpected scrollToStableDragPoints result: %v", r.Result)
	}
	src, srcOK := pointFromResult(m["source"])
	tgt, tgtOK := pointFromResult(m["target"])
	if !srcOK || !tgtOK {
		return clickPoint{}, clickPoint{}, fmt.Errorf("unexpected scrollToStableDragPoints result: %v", r.Result)
	}
	if src, err = b.tabClickPoint(src); err != nil {
		return clickPoint{}, clickPoint{}, err
	}
	if tgt, err = b.tabClickPoint(tgt); err != nil {
		return clickPoint{}, clickPoint{}, err
	}
	if m["ok"] == true && (!src.hittable || !tgt.hittable) {
		return src, tgt, fmt.Errorf("the embedding page covers this frame where the drag would land: the source (%v) is %s and the target (%v) is %s", source, dragEndpointStatus(src, ""), target, dragEndpointStatus(tgt, ""))
	}
	if m["ok"] != true {
		srcClipper, _ := m["sourceClipper"].(string)
		tgtClipper, _ := m["targetClipper"].(string)
		return src, tgt, fmt.Errorf("could not put both drag endpoints on screen at the same time: the source (%v) is %s and the target (%v) is %s.\nA realistic drag presses at the source and releases at the target, so both have to be live at one scroll position.  Biloba tried the current position, the pair framed around their midpoint, and each endpoint scrolled into view with the other scrolled second; none of them showed both.\nIt is failing here rather than dispatching a press and a release in the same place, which the page would receive as a click on the target.\nDrag between endpoints that fit a viewport together, give them more room with b.SetWindowSize, or drive the scroll yourself through b.Context",
			source, dragEndpointStatus(src, srcClipper), target, dragEndpointStatus(tgt, tgtClipper))
	}
	return src, tgt, nil
}

// realisticDragTo implements DragTo for realistic mode.  It measures stable, actionable points for
// both source and target at a single scroll position, then drives a real CDP pointer drag: press at
// the source, several interpolated moves toward the target, and a release at the target.  This drives
// pointer-based drag-and-drop libraries; it does not drive native HTML5 draggable (use chromedp via
// b.Context for that).  Returns an error if either element is missing/hidden, or if no scroll position
// puts both endpoints on screen at once.
func (b *Biloba) realisticDragTo(source any, target any) (bool, error) {
	src, tgt, err := b.scrollToStableDragPoints(source, target)
	if err != nil {
		return false, err
	}
	if err := b.runEngine("dispatch realistic drag input", func(ctx context.Context) error {
		return engine.DragContext(ctx, src.x, src.y, tgt.x, tgt.y, 5)
	}); err != nil {
		return false, err
	}
	return true, nil
}

// realisticScrollWheel implements ScrollWheel for realistic mode.  It measures a stable, actionable
// point for the element (scroll-into-view + stability + occlusion, same as realisticClick), then
// dispatches a real CDP wheel event at that point with the given deltas.  Because this is genuine
// trusted input, Chrome actually scrolls the page (no synthetic-scroll fallback needed).  Returns an
// error if the element is missing/hidden or is not actionable (off-screen or obscured).
func (b *Biloba) realisticScrollWheel(selector any, deltaX, deltaY float64) error {
	pt, err := b.scrollToStablePoint(selector)
	if err != nil {
		return err
	}
	if !pt.inViewport || !pt.hittable {
		return pt.refusal(selector)
	}
	return b.runEngine("dispatch realistic scroll input", func(ctx context.Context) error {
		return engine.ScrollWheelContext(ctx, pt.x, pt.y, deltaX, deltaY)
	})
}

// realisticSetValue implements SetValue for realistic mode: engine.RealisticSetValue decides what to do
// for each kind of input, and this supplies the Go client's steps.  (false, nil) means the element is
// not actionable yet, so matcher callers poll.
func (b *Biloba) realisticSetValue(selector any, value any) (bool, error) {
	handler := func(r *bilobaJSResponse) (engine.HandlerResponse, error) {
		return engine.HandlerResponse{Success: r.Success, Err: r.Err, Result: r.Result, Found: r.Found}, r.Error()
	}
	done, err := engine.RealisticSetValue(value, engine.RealisticSetValueOps{
		Handler: func(name string, args ...any) (engine.HandlerResponse, error) {
			return handler(b.runBilobaHandler(name, selector, args...))
		},
		HandlerAsync: func(name string, args ...any) (engine.HandlerResponse, error) {
			return handler(b.runBilobaHandlerAsync(name, selector, args...))
		},
		Point: func(name string, response engine.HandlerResponse) (engine.Point, bool, error) {
			pt, err := b.clickPointFrom(name, response.Result)
			if err == nil {
				err = pt.refusal(selector)
			}
			return engine.Point{X: pt.x, Y: pt.y}, err == nil, err
		},
		Move: func(pt engine.Point) error {
			return b.runEngine("dispatch realistic mouse movement", func(ctx context.Context) error {
				return engine.MouseMoveContext(ctx, pt.X, pt.Y)
			})
		},
		Click: func(pt engine.Point) error {
			return b.runEngine("dispatch realistic mouse input", func(ctx context.Context) error {
				return engine.MousePressContext(ctx, pt.X, pt.Y, input.MouseButtonLeft, 1, chromedp.ModifierNone)
			})
		},
		Keys: func(text string) error {
			return b.runEngine("dispatch realistic keyboard input", func(ctx context.Context) error {
				return engine.KeyEventContext(ctx, text)
			})
		},
	})
	if engineErr := (*engine.Error)(nil); errors.As(err, &engineErr) && engineErr.Code == engine.CodeInvalidArgument {
		// a value the element can never take (a ValueLabel on a text input): stop the poll on it
		return false, gomega.StopTrying(err.Error())
	}
	return done, err
}

// realisticHover implements Hover for realistic mode: it scrolls into view and moves the real
// mouse to the element's centroid, activating genuine CSS :hover.
func (b *Biloba) realisticHover(selector any) (bool, error) {
	pt, err := b.scrollToStablePoint(selector)
	if err != nil {
		return false, err
	}
	if !pt.inViewport {
		return false, nil
	}
	if err := b.runEngine("dispatch realistic mouse movement", func(ctx context.Context) error {
		return engine.MouseMoveContext(ctx, pt.x, pt.y)
	}); err != nil {
		return false, err
	}
	return true, nil
}
