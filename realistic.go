package biloba

import (
	"context"
	"fmt"
	"github.com/onsi/biloba/engine"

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
	}, true
}

// scrollToStablePoint scrolls the element matching selector to the viewport center, waits for its
// box to stop moving, and returns its centroid plus whether a real mouse event there would land on
// it.  A missing or hidden element surfaces as an error (so matcher callers keep polling).
func (b *Biloba) scrollToStablePoint(selector any) (clickPoint, error) {
	return b.scrollToStableHandlerPoint("scrollToStablePoint", selector)
}

// scrollToStableHandlerPoint is scrollToStablePoint for any handler that returns the same point:
// scrollToStableRadioPoint measures a radio the selector's group names rather than the selector itself.
func (b *Biloba) scrollToStableHandlerPoint(handler string, selector any, args ...any) (clickPoint, error) {
	r := b.runBilobaHandlerAsync(handler, selector, args...)
	if r.Error() != nil {
		return clickPoint{}, r.Error()
	}
	pt, ok := pointFromResult(r.Result)
	if !ok {
		return clickPoint{}, fmt.Errorf("unexpected %s result: %v", handler, r.Result)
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
		if err := b.runEngine("dispatch realistic click input", func(ctx context.Context) error {
			return engine.ClickXYContext(ctx, pt.x, pt.y)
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
// top-level viewport coordinates a realistic pointer interaction should target.  Without an At
// offset that is the actionable centroid (and we verify the element is enabled, in view, and the
// topmost thing there).  With an offset it is the top-left corner translated to the viewport plus
// the offset (matching the fast path's geometry), bounds-checked against the viewport.  ok=false
// with a nil err means the element is present but not actionable yet (matcher callers poll); a
// non-nil err is a hard failure (missing/hidden element).
func (b *Biloba) resolvePointerTarget(selector any, cfg pointerConfig) (float64, float64, bool, error) {
	pt, err := b.scrollToStablePoint(selector)
	if err != nil {
		return 0, 0, false, err
	}
	if !cfg.hasOffset {
		if !pt.enabled || !pt.inViewport || !pt.hittable {
			return 0, 0, false, nil
		}
		return pt.x, pt.y, true, nil
	}
	// An offset is measured from the element's top-left corner; re-measure it (scrollToStablePoint
	// above already did the scroll + stability wait we need).
	r := b.runBilobaHandlerAsync("scrollToStableCorner", selector)
	if r.Error() != nil {
		return 0, 0, false, r.Error()
	}
	m, ok := r.Result.(map[string]any)
	if !ok {
		return 0, 0, false, fmt.Errorf("unexpected scrollToStableCorner result: %v", r.Result)
	}
	if m["translatable"] != true {
		return 0, 0, false, nil
	}
	x, y := toFloat64(m["left"])+cfg.offsetX, toFloat64(m["top"])+cfg.offsetY
	if x < 0 || y < 0 || x > toFloat64(m["innerWidth"]) || y > toFloat64(m["innerHeight"]) {
		return 0, 0, false, nil
	}
	return b.toTabPoint(x, y)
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
	if err := b.runEngine("dispatch realistic mouse input", func(ctx context.Context) error {
		return engine.MouseClickContext(ctx, x, y, button, clickCount, modifierMask(cfg.modifiers))
	}); err != nil {
		return false, err
	}
	return true, nil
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
	encodedTarget, err := encodeSelector(target)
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
		return fmt.Errorf("element is not actionable (it is off-screen or obscured by another element)")
	}
	return b.runEngine("dispatch realistic scroll input", func(ctx context.Context) error {
		return engine.ScrollWheelContext(ctx, pt.x, pt.y, deltaX, deltaY)
	})
}

// realisticSetValue implements SetValue for realistic mode.  Text inputs are focused with a real
// click, cleared, typed with real CDP key events, then blurred to fire change (matching SetValue's
// value-set contract); checkboxes are toggled with a real click only when not already in the
// desired state; radios are real-clicked on the option holding the value, unless it is already
// checked.  <select> and multi-selects fall back to the fast JS path - native pickers can't be driven
// by a real pointer (Playwright's selectOption sets them programmatically too).
func (b *Biloba) realisticSetValue(selector any, value any) (bool, error) {
	kind := b.runBilobaHandler("inputKind", selector)
	if kind.Error() != nil {
		return false, kind.Error()
	}
	switch kind.ResultString() {
	case "checkbox":
		desired, ok := value.(bool)
		if !ok {
			return false, fmt.Errorf("checkboxes only accept boolean values")
		}
		cur := b.runBilobaHandler("getValue", selector)
		if cur.Error() != nil {
			return false, cur.Error()
		}
		if cur.ResultBool() == desired {
			return true, nil // already in the desired state - nothing to click
		}
		return b.realisticClick(selector, pointerConfig{})
	case "text":
		ok, err := b.realisticClick(selector, pointerConfig{}) // real click to focus
		if err != nil || !ok {
			return ok, err
		}
		if r := b.runBilobaHandler("setProperty", selector, "value", ""); r.Error() != nil {
			return false, r.Error()
		}
		if err := b.runEngine("dispatch realistic keyboard input", func(ctx context.Context) error {
			return engine.KeyEventContext(ctx, toString(value))
		}); err != nil {
			return false, err
		}
		if r := b.runBilobaHandler("blur", selector); r.Error() != nil {
			return false, r.Error()
		}
		return true, nil
	case "radio":
		checked := b.runBilobaHandler("radioState", selector, value)
		if checked.Error() != nil {
			return false, checked.Error()
		}
		if checked.ResultBool() {
			return true, nil // already selected - nothing to click
		}
		pt, err := b.scrollToStableHandlerPoint("scrollToStableRadioPoint", selector, value)
		if err != nil || !pt.enabled || !pt.inViewport || !pt.hittable {
			return false, err // not actionable yet (or a hard error): matcher callers poll
		}
		if err := b.runEngine("dispatch realistic mouse input", func(ctx context.Context) error {
			return engine.MouseClickContext(ctx, pt.x, pt.y, input.MouseButtonLeft, 1, chromedp.ModifierNone)
		}); err != nil {
			return false, err
		}
		return true, nil
	default: // select, multi-select
		return b.runBilobaHandler("setValue", selector, value).MatcherResult()
	}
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
