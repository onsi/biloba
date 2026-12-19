package biloba

import (
	"errors"
	"fmt"
	"strings"

	"github.com/onsi/gomega"
	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

/*
Box is the viewport-relative layout rectangle of an element, returned by [Biloba.GetBoundingBox].  Top,
Left, Width, Height, Bottom, Right, CenterX, and CenterY are all CSS pixels measured from the top-left of
the viewport (so Top/Left already account for page scroll, exactly like getBoundingClientRect).  CenterX/
CenterY are the box's center point.

Width/Height (and Bottom/Right) are the *border-box* - they include border and any scrollbar gutter,
exactly like getBoundingClientRect.  ClientWidth/ClientHeight are the *client box* (clientWidth/clientHeight):
the content area plus padding, with the scrollbar gutter excluded - the dimension a "how wide is the content
area of this scroll container" assertion wants.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type Box struct {
	Top          float64
	Left         float64
	Width        float64
	Height       float64
	Bottom       float64
	Right        float64
	CenterX      float64
	CenterY      float64
	ClientWidth  float64
	ClientHeight float64
}

/*
ScrollOffset is the scroll position of a scroll container, returned by [Biloba.GetScrollOffset].  Top/Left
are the container's current scrollTop/scrollLeft; MaxTop/MaxLeft are the largest values those can reach
(scrollHeight-clientHeight / scrollWidth-clientWidth), so Top == MaxTop means "scrolled to the bottom".

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type ScrollOffset struct {
	Top     float64
	Left    float64
	MaxTop  float64
	MaxLeft float64
}

func (box Box) String() string {
	return fmt.Sprintf("Box{Top:%g Left:%g Width:%g Height:%g Bottom:%g Right:%g CenterX:%g CenterY:%g ClientWidth:%g ClientHeight:%g}",
		box.Top, box.Left, box.Width, box.Height, box.Bottom, box.Right, box.CenterX, box.CenterY, box.ClientWidth, box.ClientHeight)
}

func newBox(input any) Box {
	m := input.(map[string]any)
	return Box{
		Top:          toFloat64(m["top"]),
		Left:         toFloat64(m["left"]),
		Width:        toFloat64(m["width"]),
		Height:       toFloat64(m["height"]),
		Bottom:       toFloat64(m["bottom"]),
		Right:        toFloat64(m["right"]),
		CenterX:      toFloat64(m["centerX"]),
		CenterY:      toFloat64(m["centerY"]),
		ClientWidth:  toFloat64(m["clientWidth"]),
		ClientHeight: toFloat64(m["clientHeight"]),
	}
}

func newScrollOffset(input any) ScrollOffset {
	m := input.(map[string]any)
	return ScrollOffset{
		Top:     toFloat64(m["top"]),
		Left:    toFloat64(m["left"]),
		MaxTop:  toFloat64(m["maxTop"]),
		MaxLeft: toFloat64(m["maxLeft"]),
	}
}

/*
GetBoundingBox(selector) returns the viewport-relative layout [Box] of the first element matching selector.

GetBoundingBox polls by default: it waits until an element matching selector is present AND has a
non-degenerate layout box (width and height > 0 - i.e. actually laid out, not merely in the DOM), then
returns its rectangle.  This is the idiomatic replacement for hand-rolling getBoundingClientRect()
through [Biloba.Run]: readiness is folded in, so you never read a zero box mid-layout.

To assert on geometry that settles asynchronously, prefer the matcher form [Biloba.HaveBoundingBox] so
Gomega does the polling:

	Eventually(".hero .sec").Should(b.HaveBoundingBox(HaveField("Top", BeNumerically("<", 120))))

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetBoundingBox(selector any) Box {
	b.gt.Helper()
	var result Box
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("boundingBoxP", sel)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = newBox(r.Result)
		b.recordProbe(probeKey("GetBoundingBox", sel), result)
		return true, nil
	}).WithMessage("be present and laid out (have a non-degenerate bounding box)")
	b.pollOrImmediate(selector, b.probing("GetBoundingBox", matcher))
	return result
}

/*
HaveBoundingBox(matcher) is the Gomega matcher counterpart of [Biloba.GetBoundingBox]: it passes once the
first element matching selector is present and laid out AND its [Box] satisfies the provided matcher.
The matcher receives the [Box] value, so compose it with Gomega's HaveField:

	Eventually(".hero .sec").Should(b.HaveBoundingBox(HaveField("Top", BeNumerically("<", 120))))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it - knobs on the
Biloba view (WithTimeout/Immediate/...) are not honored here.

It returns a [ValueMatcher], so you can keep the [Box] that satisfied the assertion:

	var box biloba.Box
	Eventually(".hero .sec").Should(b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 100))).Capture(&box))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveBoundingBox(matcher types.GomegaMatcher) *ValueMatcher {
	b.guardBareMatcher("HaveBoundingBox")
	data := map[string]any{"Matcher": matcher}
	return capturableResult(b.probing("HaveBoundingBox", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("boundingBoxP", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, unmeasuredError(r, describeSelector(selector), "nothing to hand the matcher")
		}
		box := newBox(r.Result)
		data["Result"] = box
		b.recordProbe(probeKey("HaveBoundingBox", selector), box)
		return matcher.Match(box)
	}).WithTemplate(subMatcherTemplate("HaveBoundingBox for {{.Actual}}"), data)), data)
}

// selectorList is the actual an N-element matcher (HaveBoundingBoxes) accepts: a []any of selectors
// (strings, XPaths, Locators) or a []string.  Anything else, or an empty list, is a spec bug that no
// amount of waiting fixes.
func selectorList(method string, actual any) ([]any, error) {
	var selectors []any
	switch x := actual.(type) {
	case []any:
		selectors = x
	case []string:
		for _, s := range x {
			selectors = append(selectors, s)
		}
	default:
		return nil, gomega.StopTrying(fmt.Sprintf("%s expects a []any or []string of selectors, got %T", method, actual))
	}
	if len(selectors) == 0 {
		return nil, gomega.StopTrying(method + " needs at least one selector")
	}
	return selectors, nil
}

// describeNth renders the i-th of selectors the way an N-element failure names it.
func describeNth(selectors []any, i int) string {
	selector := selectors[i]
	if a, ok := selector.(AllMatchesSelector); ok {
		selector = a.selector
	}
	return fmt.Sprintf("%s (selector %d of %d)", describeSelector(selector), i+1, len(selectors))
}

/*
AllMatchesSelector is the slot [Biloba.AllMatches] returns.  It is only meaningful as a slot in
[Biloba.GetBoundingBoxes]/[Biloba.HaveBoundingBoxes]; anywhere else it is an error.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type AllMatchesSelector struct {
	selector     any
	allowNone    bool
	skipZeroSize bool
}

func (a AllMatchesSelector) String() string {
	s := "AllMatches(" + describeSelector(a.selector)
	if a.allowNone {
		s += ", AllowNoMatches"
	}
	if a.skipZeroSize {
		s += ", SkipZeroSize"
	}
	return s + ")"
}

/*
AllMatchesOption configures an [Biloba.AllMatches] slot.  The options are [Biloba.AllowNoMatches] and
[Biloba.SkipZeroSize]; they are independent and can be combined.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type AllMatchesOption func(*AllMatchesSelector)

/*
AllowNoMatches() is an [AllMatchesOption]: a slot whose selector matches nothing contributes no boxes instead
of being a "could not find" error, so a count of zero is a result the read can settle on:

	Eventually([]any{".scroller", b.AllMatches(".card", b.AllowNoMatches())}).Should(b.HaveBoundingBoxes(HaveLen(1)))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) AllowNoMatches() AllMatchesOption {
	return func(a *AllMatchesSelector) { a.allowNone = true }
}

/*
SkipZeroSize() is an [AllMatchesOption]: matches whose box has zero width or zero height (display:none members,
folded sections) are dropped from the slot instead of holding the read up until they lay out.  If every match
is dropped the slot has nothing to read and the read keeps polling, unless [Biloba.AllowNoMatches] is given
too.  It cannot be combined with a [Locator.AllowZeroSize] locator, which asks for those boxes to be kept: the
read fails at once.

	boxes := b.GetBoundingBoxes(b.AllMatches(".frame", b.SkipZeroSize()))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) SkipZeroSize() AllMatchesOption {
	return func(a *AllMatchesSelector) { a.skipZeroSize = true }
}

/*
AllMatches(selector, options...) marks a slot in [Biloba.GetBoundingBoxes]/[Biloba.HaveBoundingBoxes] that
expands into the box of EVERY element selector matches, in document order, inline in the returned []Box -
still read in the same atomic probe as the other slots:

	boxes := b.GetBoundingBoxes("#rail", b.AllMatches("#tabs button"))   // [rail, tab1, tab2, ...]

A slot whose selector matches nothing is the same "could not find" error a single slot gives, and a match
with a zero-size box keeps the read polling like any other slot.  [Biloba.AllowNoMatches] lets the slot match
nothing, and [Biloba.SkipZeroSize] drops its zero-size matches.  A [Locator.AllowZeroSize] locator reports
every match's box, zero-size ones included.  AllMatches is only meaningful in those slots: passing it to any
other method (Click, say) is an error that says so.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) AllMatches(selector any, options ...AllMatchesOption) AllMatchesSelector {
	a := AllMatchesSelector{selector: selector}
	for _, o := range options {
		o(&a)
	}
	return a
}

// unmeasuredError is the error a geometry matcher returns when biloba.js found the element but it had no
// layout box to measure (zero width or height).  It is an error rather than a plain non-match so that
// neither direction passes without a measurement: a polling assertion keeps retrying through late layout
// and Immediate() fails on it, and NotTo(...) cannot pass against an element that was never measured.
// what names the element; consequence says what went unread.
func unmeasuredError(r *bilobaJSResponse, what, consequence string) error {
	u := unmeasuredOf(r)
	if u == nil {
		return fmt.Errorf("%s could not be measured, so there was %s", what, consequence)
	}
	if side, ok := u["side"].(string); ok {
		if side == "other" {
			what = "the other element " + what
		} else {
			what = "the subject " + what
		}
	}
	return errors.New(noLayoutBox(what, u, consequence))
}

// unmeasuredOf is the description biloba.js attaches to a box it could not measure, or nil.
func unmeasuredOf(r *bilobaJSResponse) map[string]any {
	if m, ok := r.Result.(map[string]any); ok {
		if u, ok := m["unmeasured"].(map[string]any); ok {
			return u
		}
	}
	return nil
}

// noLayoutBox says that what had no layout box to measure, with the box biloba.js read.  An element with no
// box at all (display: none or contents, or inside one) is told apart from one laid out at zero size: only
// the latter is advised to read through AllowZeroSize, which would give the former a 0x0 box at the origin.
func noLayoutBox(what string, u map[string]any, consequence string) string {
	if noBox, _ := u["noBox"].(bool); noBox {
		display, _ := u["display"].(string)
		switch display {
		case "contents":
			return fmt.Sprintf("%s was present but has no box of its own (display: contents), so there was %s.  Its box belongs to its children: assert on a child, or on the structure (Within/Exist), instead.", what, consequence)
		case "none":
			return fmt.Sprintf("%s was present but has no box of its own (display: none), so there was %s.", what, consequence)
		}
		return fmt.Sprintf("%s was present but has no box of its own (display: %s; an ancestor is probably not displayed), so there was %s.", what, display, consequence)
	}
	return fmt.Sprintf("%s was present but had no layout box (width %g, height %g), so there was %s.  If a zero-size box is the answer, read it through a Locator with AllowZeroSize().", what, toFloat64(u["width"]), toFloat64(u["height"]), consequence)
}

// runManyHandler runs one of biloba.js's many()-backed handlers over selectors (the first is the
// subject, the rest go along encoded) so every element is read in a single eval.  An AllMatches slot
// expands into every element its selector matches.  A selector that matches nothing comes back as the
// not-found error, reworded by name(i) so it names the selector in Go's terms (a Locator's String(), not
// its wire encoding).
func (b *Biloba) runManyHandler(handler string, selectors []any, name func(i int) string, args ...any) *bilobaJSResponse {
	unwrapped := make([]any, len(selectors))
	all := []int{}
	for i, s := range selectors {
		unwrapped[i] = s
		if a, ok := s.(AllMatchesSelector); ok {
			unwrapped[i] = a.selector
			all = append(all, i)
		}
	}
	others := make([]string, len(unwrapped)-1)
	for i, s := range unwrapped[1:] {
		encoded, err := encodeSelectorArg(s)
		if err != nil {
			return fatalResponse(err)
		}
		others[i] = encoded
	}
	r := b.runBilobaHandler(handler, unwrapped[0], append([]any{others, all}, args...)...)
	if m, ok := r.Result.(map[string]any); ok && r.Err != "" {
		if missing, ok := m["missing"]; ok {
			r.Err = "could not find DOM element matching " + name(toInt(missing))
		}
	}
	return r
}

// degenerateBoxes is the reason a box read had nothing to read when every selector matched but one had
// no layout box to measure.
func degenerateBoxes(selectors []any, r *bilobaJSResponse, consequence string) string {
	u := unmeasuredOf(r)
	if u == nil {
		return "On the last attempt some element had no layout box to measure, so there was " + consequence + "."
	}
	slot := toInt(u["slot"])
	described := describeNth(selectors, slot)
	if skipped, _ := u["skipped"].(bool); skipped {
		return fmt.Sprintf("On the last attempt every match of %s had zero size and SkipZeroSize dropped them all, so there was %s.  Add AllowNoMatches() if no boxes is an answer.", described, consequence)
	}
	if _, all := selectors[slot].(AllMatchesSelector); all {
		described = fmt.Sprintf("match %d of %s", toInt(u["match"])+1, described)
	}
	return "On the last attempt every selector matched, but " + noLayoutBox(described, u, consequence)
}

// readBoundingBoxes is the substrate behind GetBoundingBoxes/HaveBoundingBoxes.  ok is false (no error)
// while some element is present but not laid out - degenerate then says which - and a missing selector
// is an error naming it.
func (b *Biloba) readBoundingBoxes(selectors []any, consequence string) (boxes []Box, degenerate string, ok bool, err error) {
	options := map[string][]int{"allowNone": {}, "skipZeroSize": {}}
	for i, s := range selectors {
		if a, isAll := s.(AllMatchesSelector); isAll {
			if a.allowNone {
				options["allowNone"] = append(options["allowNone"], i)
			}
			if a.skipZeroSize {
				options["skipZeroSize"] = append(options["skipZeroSize"], i)
			}
		}
	}
	r := b.runManyHandler("boundingBoxesP", selectors, func(i int) string { return "selector: " + describeNth(selectors, i) }, options)
	if r.Error() != nil {
		return nil, "", false, r.Error()
	}
	if !r.Success {
		return nil, degenerateBoxes(selectors, r, consequence), false, nil
	}
	boxes = []Box{}
	for _, box := range toAnySlice(r.Result) {
		boxes = append(boxes, newBox(box))
	}
	return boxes, "", true, nil
}

/*
GetBoundingBoxes(selectors...) returns the viewport-relative layout [Box] of the first element matching each
selector, in order, all read in ONE atomic probe - so arithmetic across three or more boxes ("the three
columns are evenly spaced") is judged at a single layout instant:

	boxes := b.GetBoundingBoxes("#col-1", "#col-2", b.ByTestID("col-3"))
	Ω(boxes[1].Left - boxes[0].Right).Should(BeNumerically("~", boxes[2].Left - boxes[1].Right, 1))

GetBoundingBoxes polls by default until every selector matches an element that is laid out (a
non-degenerate box).  A selector that matches nothing is an error naming it.  Wrap a selector in
[Biloba.AllMatches] to expand its slot into the boxes of every element it matches, in document order:

	boxes := b.GetBoundingBoxes("#rail", b.AllMatches("#tabs button"))   // [rail, tab1, tab2, ...]

To assert on boxes that settle asynchronously, prefer the matcher form [Biloba.HaveBoundingBoxes].

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetBoundingBoxes(selectors ...any) []Box {
	b.gt.Helper()
	var result []Box
	data := map[string]any{}
	matcher := gcustom.MakeMatcher(func(actual any) (bool, error) {
		sels, err := selectorList("GetBoundingBoxes", actual)
		if err != nil {
			return false, err
		}
		boxes, degenerate, ok, err := b.readBoundingBoxes(sels, "nothing to read")
		if !ok {
			if err == nil {
				data["Unread"] = degenerate
			}
			return false, err
		}
		delete(data, "Unread")
		result = boxes
		b.recordProbe(probeKey("GetBoundingBoxes", actual), boxes)
		return true, nil
	}).WithTemplate("Expected:\n{{.FormattedActual}}\n{{.To}} all be present and laid out (have non-degenerate bounding boxes){{if .Data.Unread}}\n\n{{.Data.Unread}}{{end}}", data)
	b.pollOrImmediate(selectors, b.probing("GetBoundingBoxes", matcher))
	return result
}

/*
HaveBoundingBoxes(expected) is the Gomega matcher counterpart of [Biloba.GetBoundingBoxes].  Its actual is
the list of selectors - a []any (strings, XPaths, Locators) or a []string - and it passes once every
selector matches an element that is laid out AND the []Box, in selector order (an [Biloba.AllMatches]
slot contributing one box per match), satisfies expected (a Gomega matcher or a plain value compared with
Equal).  All the boxes come from one atomic probe:

	Eventually([]any{"#col-1", "#col-2", "#col-3"}).Should(b.HaveBoundingBoxes(Satisfy(evenlySpaced)))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

It returns a [ValueMatcher], so you can keep the boxes that satisfied the assertion:

	var boxes []biloba.Box
	Eventually([]string{"#col-1", "#col-2", "#col-3"}).Should(b.HaveBoundingBoxes(HaveLen(3)).Capture(&boxes))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveBoundingBoxes(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveBoundingBoxes")
	matcher := matcherOrEqual(expected)
	data := map[string]any{"Matcher": matcher}
	return capturableResult(b.probing("HaveBoundingBoxes", gcustom.MakeMatcher(func(actual any) (bool, error) {
		sels, err := selectorList("HaveBoundingBoxes", actual)
		if err != nil {
			return false, err
		}
		boxes, degenerate, ok, err := b.readBoundingBoxes(sels, "nothing to hand the matcher")
		if !ok {
			if err == nil {
				// an error, not a plain non-match: NotTo(...) must not pass on boxes that were never read
				err = errors.New(degenerate)
			}
			return false, err
		}
		data["Result"] = boxes
		b.recordProbe(probeKey("HaveBoundingBoxes", actual), boxes)
		return matcher.Match(boxes)
	}).WithTemplate(subMatcherTemplate("HaveBoundingBoxes for {{.Actual}}"), data)), data)
}

/*
GetScrollOffset(selector) returns the [ScrollOffset] of the first element matching selector (treated as a
scroll container).

GetScrollOffset polls by default: it waits until an element matching selector is present, then reports its
scrollTop/scrollLeft and the maximum scrollable offsets.  Use it instead of reading scrollTop through
[Biloba.Run].  For assertions that settle asynchronously, prefer the matcher form [Biloba.HaveScrollOffset].

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetScrollOffset(selector any) ScrollOffset {
	b.gt.Helper()
	var result ScrollOffset
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("scrollOffsetP", sel)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = newScrollOffset(r.Result)
		b.recordProbe(probeKey("GetScrollOffset", sel), result)
		return true, nil
	}).WithMessage("be present (so its scroll offset can be read)")
	b.pollOrImmediate(selector, b.probing("GetScrollOffset", matcher))
	return result
}

/*
HaveScrollOffset(matcher) is the Gomega matcher counterpart of [Biloba.GetScrollOffset]: it passes once
the first element matching selector is present AND its [ScrollOffset] satisfies the provided matcher,
which receives the [ScrollOffset] value:

	Eventually(".scroller").Should(b.HaveScrollOffset(HaveField("Top", BeNumerically("==", 0))))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

It returns a [ValueMatcher], so you can keep the [ScrollOffset] that satisfied the assertion:

	var offset biloba.ScrollOffset
	Eventually(".scroller").Should(b.HaveScrollOffset(HaveField("Top", BeNumerically(">", 0))).Capture(&offset))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveScrollOffset(matcher types.GomegaMatcher) *ValueMatcher {
	b.guardBareMatcher("HaveScrollOffset")
	data := map[string]any{"Matcher": matcher}
	return capturableResult(b.probing("HaveScrollOffset", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("scrollOffsetP", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		offset := newScrollOffset(r.Result)
		data["Result"] = offset
		b.recordProbe(probeKey("HaveScrollOffset", selector), offset)
		return matcher.Match(offset)
	}).WithTemplate("HaveScrollOffset for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

// offsetWithin is the shared substrate behind GetOffsetTopWithin/GetOffsetLeftWithin: it polls until both
// selector and container are present and selector has a non-degenerate box, then returns the named axis
// of selector's viewport offset relative to container's top-left corner.
func (b *Biloba) offsetWithin(selector, container any, axis string) float64 {
	b.gt.Helper()
	encodedContainer, encErr := encodeSelectorArg(container)
	var result float64
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		if encErr != nil {
			return false, encErr
		}
		r := b.runBilobaHandler("offsetWithinP", sel, encodedContainer)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = toFloat64(r.Result.(map[string]any)[axis])
		b.recordProbe(probeKey("GetOffsetWithin:"+axis, sel), result)
		return true, nil
	}).WithMessage("be present and laid out within its container")
	b.pollOrImmediate(selector, b.probing("GetOffsetWithin:"+axis, matcher))
	return result
}

/*
GetOffsetTopWithin(selector, container) returns how far the top of the first element matching selector sits
below the top of container - i.e. (element.top - container.top) in viewport coordinates.

This is the measurement a "scrolled near the top of the pane" spec actually wants.  It polls by default
until both elements are present and the element has a non-degenerate box.  To assert on a threshold that
settles asynchronously, prefer the matcher form [Biloba.HaveOffsetTopWithin]:

	Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("<", 120)))

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetOffsetTopWithin(selector, container any) float64 {
	b.gt.Helper()
	return b.offsetWithin(selector, container, "top")
}

/*
GetOffsetLeftWithin(selector, container) is the horizontal sibling of [Biloba.GetOffsetTopWithin]: it returns
(element.left - container.left) in viewport coordinates.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetOffsetLeftWithin(selector, container any) float64 {
	b.gt.Helper()
	return b.offsetWithin(selector, container, "left")
}

// haveOffsetWithin is the shared substrate behind HaveOffsetTopWithin/HaveOffsetLeftWithin.
func (b *Biloba) haveOffsetWithin(name, axis string, container any, expected ...any) *ValueMatcher {
	encodedContainer, encErr := encodeSelectorArg(container)
	data := map[string]any{"Name": name, "Container": fmt.Sprintf("%v", container)}
	if len(expected) == 0 {
		// the existence-only form: pass once both selector and container have resolved and selector
		// is laid out, without asking anything of the offset itself - the mirror of HaveProperty's
		// zero-arg presence form.
		return capturableResult(b.probing(name, gcustom.MakeMatcher(func(selector any) (bool, error) {
			if encErr != nil {
				return false, encErr
			}
			r := b.runBilobaHandler("offsetWithinP", selector, encodedContainer)
			if r.Error() != nil {
				return false, r.Error()
			}
			if !r.Success {
				delete(data, "Result")
				return false, unmeasuredError(r, describeSelector(selector), "no offset to read")
			}
			value := toFloat64(r.Result.(map[string]any)[axis])
			data["Result"] = value
			b.recordProbe(probeKey(name, selector), value)
			return true, nil
		}).WithTemplate("Expected {{.Actual}} {{.To}} be present and laid out within {{.Data.Container}}", data)), data)
	}
	matcher := matcherOrEqual(expected[0])
	data["Matcher"] = matcher
	return capturableResult(b.probing(name, gcustom.MakeMatcher(func(selector any) (bool, error) {
		if encErr != nil {
			return false, encErr
		}
		r := b.runBilobaHandler("offsetWithinP", selector, encodedContainer)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, unmeasuredError(r, describeSelector(selector), "nothing to hand the matcher")
		}
		value := toFloat64(r.Result.(map[string]any)[axis])
		data["Result"] = value
		b.recordProbe(probeKey(name, selector), value)
		return matcher.Match(value)
	}).WithTemplate(subMatcherTemplate("{{.Data.Name}} for {{.Actual}}"), data)), data)
}

/*
HaveOffsetTopWithin(container, expected) is a Gomega matcher with two modes of operation.

Called with only container, it passes once the first element matching selector AND container have both
resolved and selector is laid out within container - a presence check on the offset being computable at
all, without asserting anything about its value:

	Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller"))

Called with container and expected, it additionally requires the top offset (element.top - container.top)
to satisfy expected, which may be a Gomega matcher or a plain value (compared with Equal):

	Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("<", 120)))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

Both forms return a [ValueMatcher], so you can keep the offset that satisfied the assertion - including
the presence-only form:

	var top float64
	Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller").Capture(&top))
	Eventually(".hero .sec").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("<", 120)).Capture(&top))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveOffsetTopWithin(container any, expected ...any) *ValueMatcher {
	b.guardBareMatcher("HaveOffsetTopWithin")
	return b.haveOffsetWithin("HaveOffsetTopWithin", "top", container, expected...)
}

/*
HaveOffsetLeftWithin(container, expected) is the horizontal sibling of [Biloba.HaveOffsetTopWithin],
asserting on (element.left - container.left).  It has the same two modes of operation - called with
only container it is a presence check; called with container and expected it also asserts on the value.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveOffsetLeftWithin(container any, expected ...any) *ValueMatcher {
	b.guardBareMatcher("HaveOffsetLeftWithin")
	return b.haveOffsetWithin("HaveOffsetLeftWithin", "left", container, expected...)
}

/*
BoxDelta is the per-field difference between two element boxes - the subject's field minus the other's -
returned by [Biloba.GetGapBetween].  Positive Top means the subject sits lower than the other; CenterX
near 0 means the two boxes share a vertical center line; Width/Height near 0 means they're the same size.
These are the comparisons a "does A line up with / center within B" spec actually wants.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type BoxDelta struct {
	Top     float64
	Left    float64
	Bottom  float64
	Right   float64
	Width   float64
	Height  float64
	CenterX float64
	CenterY float64
}

func newBoxDelta(a, other Box) BoxDelta {
	return BoxDelta{
		Top:     a.Top - other.Top,
		Left:    a.Left - other.Left,
		Bottom:  a.Bottom - other.Bottom,
		Right:   a.Right - other.Right,
		Width:   a.Width - other.Width,
		Height:  a.Height - other.Height,
		CenterX: a.CenterX - other.CenterX,
		CenterY: a.CenterY - other.CenterY,
	}
}

func (d BoxDelta) String() string {
	return fmt.Sprintf("BoxDelta{Top:%g Left:%g Bottom:%g Right:%g Width:%g Height:%g CenterX:%g CenterY:%g}",
		d.Top, d.Left, d.Bottom, d.Right, d.Width, d.Height, d.CenterX, d.CenterY)
}

// relativeBoxes is the shared substrate behind all the pairwise-geometry methods: it runs the atomic
// two-box probe and invokes do(a, other) with both boxes read at a single layout instant.  ok is false
// while either element is absent or not yet laid out, so a polling caller keeps waiting.  Absent is an
// error naming the side; not laid out is unmeasured, an error naming the side the matchers return, which
// the getters treat as a plain retry.
func (b *Biloba) relativeBoxes(selector, other any, do func(a, other Box)) (ok bool, unmeasured, err error) {
	encodedOther, encErr := encodeSelectorArg(other)
	if encErr != nil {
		return false, nil, encErr
	}
	r := b.runBilobaHandler("relativeBoxesP", selector, encodedOther)
	if r.Error() != nil {
		return false, nil, r.Error()
	}
	if !r.Success {
		what := describeSelector(selector)
		if u := unmeasuredOf(r); u != nil && u["side"] == "other" {
			what = describeSelector(other)
		}
		return false, unmeasuredError(r, what, "nothing to compare"), nil
	}
	m := r.Result.(map[string]any)
	do(newBox(m["a"]), newBox(m["b"]))
	return true, nil, nil
}

// relationalMatcher builds a boolean pairwise-geometry matcher (BeAbove/Encloses/...): it reads both
// boxes atomically and passes when rel(subject, other) holds.  name keys the poll trajectory (recorded
// as the BoxDelta so the converging gap is visible on failure); verb is the phrase used in the message.
func (b *Biloba) relationalMatcher(name, verb string, other any, rel func(a, other Box) bool) types.GomegaMatcher {
	data := map[string]any{"Other": fmt.Sprintf("%v", other)}
	return b.probing(name, gcustom.MakeMatcher(func(selector any) (bool, error) {
		pass := false
		ok, unmeasured, err := b.relativeBoxes(selector, other, func(a, o Box) {
			data["A"], data["B"] = a, o
			b.recordProbe(probeKey(name, selector), newBoxDelta(a, o))
			pass = rel(a, o)
		})
		if !ok {
			if err == nil {
				// an error, not a plain non-match: NotTo(b.Overlaps(zeroWidth)) must not pass unmeasured
				err = unmeasured
			}
			return false, err
		}
		return pass, nil
	}).WithTemplate("Expected {{.Actual}} to {{if .Failure}}{{else}}NOT {{end}}"+verb+" {{.Data.Other}}\n  subject box: {{.Data.A}}\n  other box:   {{.Data.B}}", data))
}

/*
BeAbove(otherSelector) is a Gomega matcher that passes once the subject's box sits entirely above the
other element's box (subject.Bottom <= other.Top).  Both boxes are read in one atomic probe, so the
relation is judged at a single layout instant:

	Eventually(tabSel).Should(b.BeAbove(tileSel))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BeAbove(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("BeAbove")
	return b.relationalMatcher("BeAbove", "be above", otherSelector, func(a, o Box) bool { return a.Bottom <= o.Top })
}

/*
BeBelow(otherSelector) is the vertical mirror of [Biloba.BeAbove]: it passes once the subject's box sits
entirely below the other element's box (subject.Top >= other.Bottom).

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BeBelow(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("BeBelow")
	return b.relationalMatcher("BeBelow", "be below", otherSelector, func(a, o Box) bool { return a.Top >= o.Bottom })
}

/*
BeLeftOf(otherSelector) passes once the subject's box sits entirely to the left of the other element's
box (subject.Right <= other.Left).

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BeLeftOf(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("BeLeftOf")
	return b.relationalMatcher("BeLeftOf", "be left of", otherSelector, func(a, o Box) bool { return a.Right <= o.Left })
}

/*
BeRightOf(otherSelector) passes once the subject's box sits entirely to the right of the other element's
box (subject.Left >= other.Right).

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BeRightOf(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("BeRightOf")
	return b.relationalMatcher("BeRightOf", "be right of", otherSelector, func(a, o Box) bool { return a.Left >= o.Right })
}

/*
Encloses(otherSelector) passes once the subject's box fully contains the other element's box on all four
edges (subject.Top <= other.Top, subject.Left <= other.Left, subject.Bottom >= other.Bottom,
subject.Right >= other.Right):

	Eventually(frameSel).Should(b.Encloses(tabSel))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) Encloses(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("Encloses")
	return b.relationalMatcher("Encloses", "enclose", otherSelector, func(a, o Box) bool {
		return a.Top <= o.Top && a.Left <= o.Left && a.Bottom >= o.Bottom && a.Right >= o.Right
	})
}

/*
Overlaps(otherSelector) passes once the subject's box intersects the other element's box (the two
rectangles share any area):

	Eventually(iconSel).Should(b.Overlaps(buttonSel))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) Overlaps(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("Overlaps")
	return b.relationalMatcher("Overlaps", "overlap", otherSelector, func(a, o Box) bool {
		return a.Left < o.Right && a.Right > o.Left && a.Top < o.Bottom && a.Bottom > o.Top
	})
}

/*
GetGapBetween(selector, otherSelector) returns the [BoxDelta] between the first element matching selector
and the first element matching otherSelector - the subject's box fields minus the other's - read in one
atomic probe.  Reach for it when a relation is numeric rather than boolean: "these two share a center
line" (CenterX ~ 0), "this column is the same width as that one" (Width ~ 0), "the footer sits 12px below
the tools" (Top ~ 12).

GetGapBetween polls by default until both elements are present and laid out.  To assert on a delta that
settles asynchronously, prefer the matcher form [Biloba.HaveGapBetween].

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetGapBetween(selector, otherSelector any) BoxDelta {
	b.gt.Helper()
	var result BoxDelta
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		ok, _, err := b.relativeBoxes(sel, otherSelector, func(a, o Box) {
			result = newBoxDelta(a, o)
			b.recordProbe(probeKey("GetGapBetween", sel), result)
		})
		return ok, err
	}).WithMessage("be present and laid out alongside the other element")
	b.pollOrImmediate(selector, b.probing("GetGapBetween", matcher))
	return result
}

/*
HaveGapBetween(otherSelector, expected) is a Gomega matcher with two modes of operation.

Called with only otherSelector, it passes once both elements are present and laid out - a presence check
on the [BoxDelta] being computable at all, without asserting anything about its value:

	Eventually(spanSel).Should(b.HaveGapBetween(cardSel))

Called with otherSelector and expected, it additionally requires the [BoxDelta] between them to satisfy
expected, which may be a Gomega matcher or a plain value (compared with Equal):

	Eventually(spanSel).Should(b.HaveGapBetween(cardSel, HaveField("CenterX", BeNumerically("~", 0, 1))))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

Both forms return a [ValueMatcher], so you can keep the [BoxDelta] that satisfied the assertion -
including the presence-only form:

	var delta biloba.BoxDelta
	Eventually(spanSel).Should(b.HaveGapBetween(cardSel).Capture(&delta))
	Eventually(spanSel).Should(b.HaveGapBetween(cardSel, HaveField("CenterX", BeNumerically("~", 0, 1))).Capture(&delta))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveGapBetween(otherSelector any, expected ...any) *ValueMatcher {
	b.guardBareMatcher("HaveGapBetween")
	data := map[string]any{"Other": fmt.Sprintf("%v", otherSelector)}
	if len(expected) == 0 {
		// the existence-only form: pass once both elements have resolved and laid out, without asking
		// anything of the delta itself - the mirror of HaveProperty's zero-arg presence form.
		return capturableResult(b.probing("HaveGapBetween", gcustom.MakeMatcher(func(selector any) (bool, error) {
			ok, unmeasured, err := b.relativeBoxes(selector, otherSelector, func(a, o Box) {
				delta := newBoxDelta(a, o)
				data["Result"] = delta
				b.recordProbe(probeKey("HaveGapBetween", selector), delta)
			})
			if !ok {
				delete(data, "Result")
				if err == nil {
					err = unmeasured
				}
				return false, err
			}
			return true, nil
		}).WithTemplate("Expected {{.Actual}} {{.To}} be present and laid out alongside {{.Data.Other}}", data)), data)
	}
	matcher := matcherOrEqual(expected[0])
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveGapBetween", gcustom.MakeMatcher(func(selector any) (bool, error) {
		pass := false
		var matchErr error
		ok, unmeasured, err := b.relativeBoxes(selector, otherSelector, func(a, o Box) {
			delta := newBoxDelta(a, o)
			data["Result"] = delta
			b.recordProbe(probeKey("HaveGapBetween", selector), delta)
			pass, matchErr = matcher.Match(delta)
		})
		if !ok {
			if err == nil {
				err = unmeasured
			}
			return false, err
		}
		return pass, matchErr
	}).WithTemplate(subMatcherTemplate("HaveGapBetween {{.Data.Other}} for {{.Actual}}"), data)), data)
}

// viewportConfig is the resolved configuration behind BeInViewport.
type viewportConfig struct{ fully bool }

/*
ViewportOption configures [Biloba.BeInViewport].  The only option is [Biloba.Fully]; pass it to require
the element be entirely on screen rather than merely intersecting the viewport:

	Eventually(noteSel).Should(b.BeInViewport(b.Fully()))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type ViewportOption func(*viewportConfig)

/*
Fully() is a [ViewportOption] for [Biloba.BeInViewport]: it tightens the match from "the box intersects
the viewport" (the default - any overlap) to "the box sits entirely within the viewport" (all four edges
on screen):

	Eventually(noteSel).Should(b.BeInViewport(b.Fully()))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) Fully() ViewportOption {
	return func(c *viewportConfig) { c.fully = true }
}

/*
BeInViewport(options...) is a Gomega matcher that passes once the subject is laid out AND its box
intersects the visible layout viewport - i.e. the element is actually on screen, not merely rendered
somewhere off in a scrolled-away region.  This is the assertion a "after the scroll the target is visible"
spec wants, and is distinct from [Biloba.BeVisible], which only checks the element is rendered at all:

	Eventually(noteSel).Should(b.BeInViewport())

By default any overlap with the viewport passes (partial visibility counts).  Pass [Biloba.Fully] to
require the element be entirely on screen (all four edges within the viewport):

	Eventually(noteSel).Should(b.BeInViewport(b.Fully()))

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BeInViewport(options ...ViewportOption) types.GomegaMatcher {
	b.guardBareMatcher("BeInViewport")
	cfg := viewportConfig{}
	for _, o := range options {
		o(&cfg)
	}
	verb := "be within the viewport"
	if cfg.fully {
		verb = "be fully within the viewport"
	}
	data := map[string]any{}
	return b.probing("BeInViewport", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("inViewportP", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			// an error, not a plain non-match: "not in the viewport" is a claim about a box that was measured
			return false, unmeasuredError(r, describeSelector(selector), "nothing to place in the viewport")
		}
		m := r.Result.(map[string]any)
		top, left := toFloat64(m["top"]), toFloat64(m["left"])
		bottom, right := toFloat64(m["bottom"]), toFloat64(m["right"])
		vw, vh := toFloat64(m["vw"]), toFloat64(m["vh"])
		data["Top"], data["Left"], data["Bottom"], data["Right"], data["VW"], data["VH"] = top, left, bottom, right, vw, vh
		b.recordProbe(probeKey("BeInViewport", selector), Box{Top: top, Left: left, Bottom: bottom, Right: right})
		var onScreen bool
		if cfg.fully {
			onScreen = left >= 0 && top >= 0 && right <= vw && bottom <= vh
		} else {
			onScreen = left < vw && right > 0 && top < vh && bottom > 0
		}
		return onScreen, nil
	}).WithTemplate("Expected {{.Actual}} to {{if .Failure}}{{else}}NOT {{end}}"+verb+".\n  element: top={{.Data.Top}} left={{.Data.Left}} bottom={{.Data.Bottom}} right={{.Data.Right}}\n  viewport: {{.Data.VW}}x{{.Data.VH}}", data))
}

// documentOrder reads the compareDocumentPosition bitmask of otherSelector relative to selector.  ok is
// false (no error) until both elements are present, so a polling caller keeps waiting.
func (b *Biloba) documentOrder(selector, other any, do func(mask int)) (ok bool, err error) {
	encodedOther, encErr := encodeSelectorArg(other)
	if encErr != nil {
		return false, encErr
	}
	r := b.runBilobaHandler("documentOrderP", selector, encodedOther)
	if r.Error() != nil {
		return false, r.Error()
	}
	if !r.Success {
		return false, nil
	}
	do(int(toFloat64(r.Result)))
	return true, nil
}

// DOM Node.compareDocumentPosition bitmask constants (the two we test, plus the two containment bits
// we only use to describe what we actually observed).
const (
	documentPositionPreceding   = 0x02
	documentPositionFollowing   = 0x04
	documentPositionContains    = 0x08
	documentPositionContainedBy = 0x10
)

// describeDocumentOrder renders the relationship we actually observed, in the same subject-first voice
// the matchers are documented in.  A direction mix-up (BePrecededBy vs BeFollowedBy) is the single most
// common misuse of these matchers - it reads backwards to most people - so when one fails we spell the
// truth out rather than only restating the expectation, which is what makes a reversed assertion
// self-correcting instead of merely confusing.
func describeDocumentOrder(mask int, subject, other string) string {
	switch {
	case mask&documentPositionPreceding != 0 && mask&documentPositionContains != 0:
		return fmt.Sprintf("%s is CONTAINED BY %s (and so comes after it)", subject, other)
	case mask&documentPositionFollowing != 0 && mask&documentPositionContainedBy != 0:
		return fmt.Sprintf("%s CONTAINS %s (and so comes before it)", subject, other)
	case mask&documentPositionPreceding != 0:
		return fmt.Sprintf("%s comes AFTER %s", subject, other)
	case mask&documentPositionFollowing != 0:
		return fmt.Sprintf("%s comes BEFORE %s", subject, other)
	case mask == 0:
		return fmt.Sprintf("%s and %s are the same element", subject, other)
	}
	return fmt.Sprintf("%s and %s are in disconnected trees", subject, other)
}

// documentOrderMatcher builds BePrecededBy/BeFollowedBy: it reads compareDocumentPosition once both
// elements are present and passes when the named bit is set.
func (b *Biloba) documentOrderMatcher(name, verb string, other any, bit int) types.GomegaMatcher {
	data := map[string]any{"Other": fmt.Sprintf("%v", other), "Observed": ""}
	return b.probing(name, gcustom.MakeMatcher(func(selector any) (bool, error) {
		pass := false
		ok, err := b.documentOrder(selector, other, func(mask int) {
			b.recordProbe(probeKey(name, selector), mask)
			pass = mask&bit != 0
			data["Observed"] = describeDocumentOrder(mask, fmt.Sprintf("%v", selector), fmt.Sprintf("%v", other))
		})
		if !ok {
			return false, err
		}
		return pass, nil
	}).WithTemplate("Expected {{.Actual}} to {{if .Failure}}{{else}}NOT {{end}}"+verb+" {{.Data.Other}} in document order.{{if .Data.Observed}}\nActually: {{.Data.Observed}}.{{end}}", data))
}

/*
BePrecededBy(otherSelector) is a Gomega matcher that passes once the other element precedes the subject
in document order (compareDocumentPosition reports PRECEDING).  Use it to assert structural ordering of
dynamically-inserted nodes:

	Eventually(noteSel).Should(b.BePrecededBy(sectionSel))

Read the subject first to keep the direction straight: Eventually(X).Should(b.BePrecededBy(Y)) means
"X comes AFTER Y" (Y precedes X).  It is the exact inverse of [Biloba.BeFollowedBy]:

	Eventually(X).Should(b.BePrecededBy(Y))   // X comes AFTER  Y
	Eventually(X).Should(b.BeFollowedBy(Y))   // X comes BEFORE Y

Getting the direction backwards is the common mistake here, and a backwards order assertion does not
announce itself: on a fixture that happens to satisfy the inverted relation it passes, so the spec goes
green without testing what you meant.  Guard against that by writing the assertion so it would fail on
the wrong fixture - assert the inverse does NOT hold too:

	Eventually(noteSel).Should(b.BePrecededBy(sectionSel))
	Ω(noteSel).ShouldNot(b.BeFollowedBy(sectionSel))

When one of these does fail, the failure message reports the order it actually observed ("Actually:
#note comes BEFORE #section"), which is usually enough to spot an inverted assertion at a glance.

Document order alone means "anywhere after", including *inside* - an element nested within Y is also
preceded by Y.  Scope the subject with [Locator.NotWithin] when you mean "after Y but not contained by Y".

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BePrecededBy(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("BePrecededBy")
	return b.documentOrderMatcher("BePrecededBy", "be preceded by", otherSelector, documentPositionPreceding)
}

/*
BeFollowedBy(otherSelector) is the mirror of [Biloba.BePrecededBy]: it passes once the other element
follows the subject in document order (compareDocumentPosition reports FOLLOWING):

	Eventually(quizSel).Should(b.BeFollowedBy(noteSel))

Read the subject first to keep the direction straight: Eventually(X).Should(b.BeFollowedBy(Y)) means
"X comes BEFORE Y" (X precedes Y).  So "the quiz renders after the note" is
Eventually(noteSel).Should(b.BeFollowedBy(quizSel)) - the note is followed by the quiz.

See [Biloba.BePrecededBy] for the direction table, the reason a backwards order assertion can pass
silently, and how to write one that can't.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) BeFollowedBy(otherSelector any) types.GomegaMatcher {
	b.guardBareMatcher("BeFollowedBy")
	return b.documentOrderMatcher("BeFollowedBy", "be followed by", otherSelector, documentPositionFollowing)
}

/*
GetComputedStyle(selector, property) returns the resolved computed CSS value of property on the first
element matching selector.  Unlike the matcher [Biloba.HaveComputedStyle], it hands you the value as a
string so you can do Go-side math on it (relative luminance, hex->RGB, custom-property resolution).  It
resolves CSS custom properties too, so a design-token read works:

	hex := b.GetComputedStyle(".rail", "--stage")   // -> "rgb(220, 228, 225)" or "#DCE4E1"
	z := b.GetComputedStyle(sel, "z-index")

Property names follow getPropertyValue semantics (kebab-case, e.g. "z-index"; custom properties as
"--name").  GetComputedStyle polls by default until the element is present.  A selector built with
[Locator.PseudoElement] reads that pseudo-element ("::before", "::marker", ...) of the element it resolves.

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetComputedStyle(selector any, property string) string {
	b.gt.Helper()
	var result string
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getComputedStyleP", sel, property)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result, _ = r.Result.(string)
		b.recordProbe(probeKey("GetComputedStyle:"+property, sel), result)
		return true, nil
	}).WithMessage("be present (so its computed style can be read)")
	b.pollOrImmediate(selector, b.probing("GetComputedStyle:"+property, matcher))
	return result
}

// normalizeColorErr normalizes any CSS <color> (including a var(--token) chain, resolved against the
// document's custom properties via a throwaway probe) to the browser's canonical "rgb(...)"/"rgba(...)"
// form, or returns an error if the input is not a valid color.  It is the shared substrate behind
// NormalizeColor and the MatchColor matcher.
func (b *Biloba) normalizeColorErr(color string) (string, error) {
	r := &bilobaJSResponse{}
	if _, err := b.RunErr(b.JSFunc("_biloba.normalizeColor").Invoke(color), r); err != nil {
		return "", err
	}
	if r.Error() != nil {
		return "", r.Error()
	}
	return r.ResultString(), nil
}

/*
NormalizeColor(color) normalizes any CSS <color> string to the browser's canonical resolved form ("rgb(...)" or "rgba(...)").  It takes no selector and reads no element of the DOM under test - it is a pure transform of a color string.  It resolves a design-token var() chain too, by briefly appending a throwaway <span> to <body> and reading its computed color, so the token resolves against the document's :root-scoped custom properties (a property scoped only to some other subtree would not resolve this way):

	b.NormalizeColor("var(--tok-teal)")   // -> "rgb(20, 184, 166)"
	b.NormalizeColor("teal")              // -> "rgb(0, 128, 128)"

NormalizeColor is a one-shot snapshot: it does not poll.  Configuring it (WithTimeout/WithPolling/WithContext/Immediate) is a hard error.  An invalid color fails the spec.  To assert that a computed style equals a color regardless of syntax, prefer the [Biloba.MatchColor] matcher, which normalizes both sides.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) NormalizeColor(color string) string {
	b.gt.Helper()
	b.guardConfig("NormalizeColor")
	resolved, err := b.normalizeColorErr(color)
	if err != nil {
		b.gt.Fatalf("Failed to normalize color %q:\n%s", color, err.Error())
		return ""
	}
	return resolved
}

/*
MatchColor(expected) is a Gomega matcher that normalizes BOTH the actual value it receives and expected to the browser's canonical "rgb(...)"/"rgba(...)" form before comparing - so a design-token var() chain matches a computed rgb() color regardless of how each side is written.  It is meant to be passed as the expected argument to [Biloba.HaveComputedStyle]:

	Eventually(".leader path").Should(b.HaveComputedStyle("stroke", b.MatchColor("var(--tok-teal)")))
	Expect(".badge").To(b.HaveComputedStyle("background-color", b.MatchColor("#14b8a6")))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) MatchColor(expected string) types.GomegaMatcher {
	b.guardBareMatcher("MatchColor")
	data := map[string]any{"Expected": expected}
	return gcustom.MakeMatcher(func(actual any) (bool, error) {
		actualStr, ok := actual.(string)
		if !ok {
			return false, fmt.Errorf("MatchColor expects a string, got %T", actual)
		}
		normActual, err := b.normalizeColorErr(actualStr)
		if err != nil {
			return false, err
		}
		normExpected, err := b.normalizeColorErr(expected)
		if err != nil {
			return false, err
		}
		data["NormActual"], data["NormExpected"] = normActual, normExpected
		return normActual == normExpected, nil
	}).WithTemplate("Expected color {{.Actual}} ({{.Data.NormActual}}) {{.To}} equal {{.Data.Expected}} ({{.Data.NormExpected}})", data)
}

/*
GetComputedStyleNumeric(selector, property) returns the leading numeric part of the resolved computed CSS value of property on the first element matching selector, as a float64 - the parseFloat of the value, so "16px" comes back as 16 and "1.5" as 1.5.  It erases the strip-"px"-and-parse dance you'd otherwise hand-roll around [Biloba.GetComputedStyle]:

	pad := b.GetComputedStyleNumeric("#card", "padding-top")   // 24 (from "24px")

GetComputedStyleNumeric polls by default until the element is present.  A non-numeric value ("none", "auto") fails the spec rather than waiting.  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().  To assert on the number, prefer the matcher form [Biloba.HaveComputedStyleNumeric].

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) GetComputedStyleNumeric(selector any, property string) float64 {
	b.gt.Helper()
	var result float64
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getComputedStyleNumericP", sel, property)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = toFloat64(r.Result)
		b.recordProbe(probeKey("GetComputedStyleNumeric:"+property, sel), result)
		return true, nil
	}).WithMessage("be present with a numeric computed style")
	b.pollOrImmediate(selector, b.probing("GetComputedStyleNumeric:"+property, matcher))
	return result
}

/*
HaveComputedStyleNumeric(property, expected) is the numeric counterpart of [Biloba.HaveComputedStyle]: it parses the computed value of property with parseFloat (so "16px" -> 16) and passes if the resulting number satisfies expected, which may be a number or a Gomega matcher:

	Eventually("#panel").Should(b.HaveComputedStyleNumeric("width", BeNumerically(">", 320)))
	Expect("#card").To(b.HaveComputedStyleNumeric("padding-top", 24))

A non-numeric computed value is a hard failure.  Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

It returns a [ValueMatcher], so you can keep the number that satisfied the assertion:

	var width float64
	Eventually("#panel").Should(b.HaveComputedStyleNumeric("width", BeNumerically(">", 320)).Capture(&width))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveComputedStyleNumeric(property string, expected any) *ValueMatcher {
	b.guardBareMatcher("HaveComputedStyleNumeric")
	// numeric values compare with BeNumerically (not Equal) so a plain int expected matches the float64
	// the getter produces (Equal(7) would reject float64(7)).
	matcher, ok := expected.(types.GomegaMatcher)
	if !ok {
		matcher = gomega.BeNumerically("==", expected)
	}
	data := map[string]any{"Property": property, "Matcher": matcher}
	return capturableResult(b.probing("HaveComputedStyleNumeric:"+property, gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getComputedStyleNumericP", selector, property)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		value := toFloat64(r.Result)
		data["Result"] = value
		b.recordProbe(probeKey("HaveComputedStyleNumeric:"+property, selector), value)
		return matcher.Match(value)
	}).WithTemplate("HaveComputedStyleNumeric \"{{.Data.Property}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
StylePair is a property pair for [Biloba.HaveSameComputedStyleAs]: Here is read on the subject and There on
the other element.  Build one with [Biloba.StylePair].

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
type StylePair struct {
	Here  string
	There string
}

func (p StylePair) String() string {
	if p.Here == p.There {
		return p.Here
	}
	return p.Here + " / " + p.There
}

/*
StylePair(here, there) names a different computed property on each side of [Biloba.HaveSameComputedStyleAs]:
here is read on the subject, there on the other element:

	Eventually("span.mark").Should(b.HaveSameComputedStyleAs(".card", b.StylePair("--sc", "--c")))

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) StylePair(here, there string) StylePair {
	return StylePair{Here: here, There: there}
}

/*
HaveSameComputedStyleAs(otherSelector, properties...) is a Gomega matcher that passes once the subject and
the other element agree on every listed computed CSS property.  Both elements' values are read in one
atomic probe, so the comparison never spans two reads of a page that may change in between:

	Eventually("#a").Should(b.HaveSameComputedStyleAs("#b", "font-size"))
	Eventually(".card .title").Should(b.HaveSameComputedStyleAs(".card .subtitle", "font-family", "padding-left", "--accent"))

Each entry is a property name (read on both elements) or a [Biloba.StylePair] (a different property on each
side), and a list can mix them:

	Eventually("svg.ring").Should(b.HaveSameComputedStyleAs(".card", b.StylePair("stroke", "--c"), "opacity"))

Values are compared as strings after trimming surrounding whitespace (custom properties can come back
with a leading space).  At least one property is required.  When the elements differ the failure lists
each differing property (both names, for a pair) with both values.  A missing element on either side is
an error naming which selector went missing (subject or other), so ShouldNot cannot pass against an
element that is not there.

Either side may be a [Locator.PseudoElement] locator, so a pseudo-element can be compared with its host or
with another pseudo-element.

Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

Read https://onsi.github.io/biloba/#geometry to learn more about geometry getters
*/
func (b *Biloba) HaveSameComputedStyleAs(otherSelector any, properties ...any) types.GomegaMatcher {
	b.gt.Helper()
	b.guardBareMatcher("HaveSameComputedStyleAs")
	pairs, problem := stylePairs(properties)
	if problem != "" {
		b.gt.Fatalf("%s", problem)
	}
	here, there, labels := make([]string, len(pairs)), make([]string, len(pairs)), make([]string, len(pairs))
	for i, pair := range pairs {
		here[i], there[i], labels[i] = pair.Here, pair.There, pair.String()
	}
	data := map[string]any{"Other": describeSelector(otherSelector), "Properties": strings.Join(labels, ", ")}
	return b.probing("HaveSameComputedStyleAs", gcustom.MakeMatcher(func(selector any) (bool, error) {
		if problem != "" {
			return false, gomega.StopTrying(problem)
		}
		selectors := []any{selector, otherSelector}
		for _, s := range selectors {
			if a, ok := s.(AllMatchesSelector); ok {
				return false, gomega.StopTrying(fmt.Sprintf("%s is only meaningful as a slot in GetBoundingBoxes/HaveBoundingBoxes", a))
			}
		}
		r := b.runManyHandler("computedStylesP", selectors, func(i int) string {
			if i == 0 {
				return "selector: " + describeSelector(selector)
			}
			return "other selector: " + describeSelector(otherSelector)
		}, [][]string{here, there})
		if r.Error() != nil {
			return false, r.Error()
		}
		values := toAnySlice(r.Result)
		if len(values) != 2 {
			return false, fmt.Errorf("unexpected computed styles: %v", r.Result)
		}
		subject, other := toStringSlice(values[0]), toStringSlice(values[1])
		var differing, all []string
		for i, label := range labels {
			line := fmt.Sprintf("  %s: %q vs %q", label, subject[i], other[i])
			all = append(all, line)
			if subject[i] != other[i] {
				differing = append(differing, line)
			}
		}
		data["Differing"], data["All"] = strings.Join(differing, "\n"), strings.Join(all, "\n")
		b.recordProbe(probeKey("HaveSameComputedStyleAs", selector), strings.TrimSpace(strings.Join(differing, "; ")))
		return len(differing) == 0, nil
	}).WithTemplate("Expected {{.Actual}} {{.To}} have the same computed {{.Data.Properties}} as {{.Data.Other}}\n{{if .Failure}}{{.Data.Differing}}{{else}}{{.Data.All}}{{end}}", data))
}

// stylePairs turns HaveSameComputedStyleAs's properties - names and StylePairs - into pairs, or explains
// why it can't: there must be at least one, and each must be a non-empty name or a StylePair of them.
func stylePairs(properties []any) ([]StylePair, string) {
	if len(properties) == 0 {
		return nil, "HaveSameComputedStyleAs needs at least one property to compare"
	}
	pairs := make([]StylePair, len(properties))
	for i, property := range properties {
		switch p := property.(type) {
		case string:
			pairs[i] = StylePair{Here: p, There: p}
		case StylePair:
			pairs[i] = p
		default:
			return nil, fmt.Sprintf("HaveSameComputedStyleAs takes property names and b.StylePair(...)s, got %T", property)
		}
		if pairs[i].Here == "" || pairs[i].There == "" {
			return nil, "HaveSameComputedStyleAs property names must not be empty"
		}
	}
	return pairs, ""
}
