package biloba

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/onsi/biloba/engine"
	"github.com/onsi/gomega"
	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

type bilobaJSResponse struct {
	Success bool   `json:"success"`
	Err     string `json:"error"`
	Result  any    `json:"result"`
	// Found is the presence axis biloba.js's one()/poll() combinators report: did the selector resolve
	// on this attempt, regardless of whether the operation then succeeded?  nil means the handler
	// doesn't report it (the each()/snapshot family).  It feeds the poll-trajectory recorder's
	// detached-node signal, and HaveProperty's presence-only form (no expected args) branches on it
	// directly to reconstruct the missing-selector error poll() would otherwise swallow - see
	// notFoundSelectorError.
	Found *bool `json:"found"`
	// Fatal marks an error that waiting cannot fix - the selector names a pseudo-element and the method
	// is not a computed-style read.  Error() hands it to Gomega as StopTrying, so every matcher that
	// returns the response's error stops its poll on it instead of retrying until the deadline.
	Fatal bool `json:"fatal"`
	// Multiple marks the result of getValue as a <select multiple>'s selected values, the one array valueResult
	// turns into a []string; MultipleEach is the same mark for each match of getValueForEach.
	Multiple     bool   `json:"multiple"`
	MultipleEach []bool `json:"multipleEach"`
}

func (r *bilobaJSResponse) Error() error {
	if r.Err == "" {
		return nil
	}
	if r.Fatal {
		return gomega.StopTrying(r.Err)
	}
	return errors.New(r.Err)
}
func (r *bilobaJSResponse) MatcherResult() (bool, error) { return r.Success, r.Error() }
func (r *bilobaJSResponse) ResultString() string         { return toString(r.Result) }
func (r *bilobaJSResponse) ResultInt() int               { return toInt(r.Result) }
func (r *bilobaJSResponse) ResultBool() bool             { return toBool(r.Result) }
func (r *bilobaJSResponse) ResultStringSlice() []string  { return toStringSlice(r.Result) }
func (r *bilobaJSResponse) ResultAnySlice() []any        { return toAnySlice(r.Result) }

// encodeSelector turns a CSS string, an XPath, or a "/..."-prefixed string into the
// "s"/"x"-prefixed form that biloba.js's sel()/selEach() expect.
func encodeSelector(selector any) (string, error) {
	switch x := selector.(type) {
	case XPath:
		return "x" + string(x), nil
	case Locator:
		return x.encode()
	case AllMatchesSelector:
		return "", fmt.Errorf("%s is only meaningful as a slot in GetBoundingBoxes/HaveBoundingBoxes", x)
	case string:
		if x == "" {
			return "", fmt.Errorf("invalid selector: an empty string selects nothing; give a CSS selector or an XPath")
		}
		if x[0] == '/' {
			return "x" + x, nil
		}
		return "s" + x, nil
	default:
		return "", fmt.Errorf("invalid selector type %T", x)
	}
}

// encodeSelectorArg encodes a selector a handler will resolve: the one it runs against, or a secondary
// one (a drag target, a scroll container, the other side of a comparison, a box slot, a mask).  A selector
// that fails to encode will fail on every attempt, so the error is gomega.StopTrying: a poll stops on it
// and reports it instead of retrying until the deadline.  Every path that encodes a selector for a handler
// goes through here, so none of them can turn a programmer error into a timeout.
func encodeSelectorArg(selector any) (string, error) {
	encoded, err := encodeSelector(selector)
	if err != nil {
		return "", gomega.StopTrying(err.Error())
	}
	return encoded, nil
}

// fatalResponse is the handler response for a selector that failed to encode: Error() hands it back as
// gomega.StopTrying.
func fatalResponse(err error) *bilobaJSResponse {
	return &bilobaJSResponse{Err: err.Error(), Fatal: true}
}

func (b *Biloba) runBilobaHandler(name string, selector any, args ...any) *bilobaJSResponse {
	// The handler goes to the engine rather than through RunErr, so the two guarantees RunErr
	// provides every evaluation have to be restated here: throttle against Chrome's
	// 10-downloads-per-second limit (a Click is the usual way a download gets triggered), and
	// reinstall the bridge when the page turned over before the frameNavigated event that clears
	// bilobaIsInstalled reached us.  See runErr in javascript.go - these move together.
	b.blockIfNecessaryToEnsureSuccessfulDownloads()
	b.ensureBiloba()
	result := &bilobaJSResponse{}
	encoded, err := encodeSelectorArg(selector)
	if err != nil {
		return fatalResponse(err)
	}
	var engineResult engine.HandlerResponse
	err = b.runEngine("evaluate JavaScript in the page", func(ctx context.Context) error {
		var runErr error
		engineResult, runErr = engine.RunHandlerContext(ctx, name, encoded, args...)
		return runErr
	})
	if engine.BilobaMissing(err, name) {
		b.reloadBiloba()
		err = b.runEngine("evaluate JavaScript in the page", func(ctx context.Context) error {
			var runErr error
			engineResult, runErr = engine.RunHandlerContext(ctx, name, encoded, args...)
			return runErr
		})
	}
	if err != nil {
		result.Err = err.Error()
	} else {
		result.Success = engineResult.Success
		result.Err = engineResult.Err
		result.Result = engineResult.Result
		result.Found = engineResult.Found
		result.Fatal = engineResult.Fatal
		result.Multiple = engineResult.Multiple
		result.MultipleEach = engineResult.MultipleEach
	}
	if result.Found != nil {
		// one lock + a few comparisons per DOM op, and only when trajectory recording is on
		b.recordMatch(encoded, fmt.Sprintf("%v", selector), *result.Found)
	}
	return result
}

// refuseSelector fails the spec when selector can never work (a pseudo-element, a malformed or empty
// selector), reporting whether it did.  It is for the snapshot methods that take a selector but do not
// poll, so cannot hand the refusal to a poll as gomega.StopTrying.  Callers return when it refuses: under
// a failure-capturing GinkgoT the spec keeps running.
func (b *Biloba) refuseSelector(what string, selector any) bool {
	b.gt.Helper()
	r := b.runBilobaHandler("validate", selector)
	if !r.Fatal {
		return false
	}
	b.gt.Fatalf("%s was given a selector that can never work:\n%s", what, r.Err)
	return true
}

// runBilobaHandlerAsync is runBilobaHandler for primitives that return a Promise (e.g. the
// stability-aware scrollToStablePoint): it awaits the promise before decoding the response.
func (b *Biloba) runBilobaHandlerAsync(name string, selector any, args ...any) *bilobaJSResponse {
	b.ensureBiloba()
	result := &bilobaJSResponse{}
	encoded, err := encodeSelectorArg(selector)
	if err != nil {
		return fatalResponse(err)
	}
	parameters := []any{encoded}
	parameters = append(parameters, args...)
	_, err = b.runErr(b.JSFunc("_biloba."+name).Invoke(parameters...), true, result)
	if err != nil {
		result.Err = err.Error()
	}
	return result
}

/*
HasElement(selector) returns true if an element matching selector is found

HasElement is a snapshot primitive: it captures what is present right now and does not poll (to wait, use Eventually(selector).Should(b.Exist())).  Configuring it (WithTimeout/WithPolling/WithContext/Immediate) is a hard error.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HasElement(selector any) bool {
	b.gt.Helper()
	b.guardConfig("HasElement")
	r := b.runBilobaHandler("exists", selector)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to check if element exists:\n%s", r.Error())
	}
	return r.Success
}

/*
Exist() is a Gomega matcher that passes if the selector exists.  Use it like this:

	Eventually("div.comment").Should(tab.Exist())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) Exist() types.GomegaMatcher {
	b.guardBareMatcher("Exist")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("exists", selector).MatcherResult()
	}).WithMessage("exist")
}

/*
Count(selector) returns the number of elements matching selector

Count is a snapshot primitive: it captures the current count and does not poll (to gate on a stable count, use Eventually(selector).Should(b.HaveCount(n))).  Configuring it (WithTimeout/WithPolling/WithContext/Immediate) is a hard error.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) Count(selector any) int {
	b.gt.Helper()
	b.guardConfig("Count")
	r := b.runBilobaHandler("count", selector)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to count elements:\n%s", r.Error())
	}
	return r.ResultInt()
}

/*
HaveCount(expected) is a Gomega matcher that passes if the number of elements returned by selector matches expected.  expected can be an integer or Gomega matcher.

Use it like this:

	Expect("div.comment").To(tab.HaveCount(3))
	Eventually("div.comment").Should(tab.HaveCount(BeNumerically(">", 5)))

It returns a [ValueMatcher], so you can keep the count that satisfied the assertion:

	var n int
	Eventually("div.comment").Should(tab.HaveCount(BeNumerically(">", 5)).Capture(&n))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveCount(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveCount")
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveCount", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("count", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.ResultInt()
		b.recordProbe(probeKey("HaveCount", selector), data["Result"])
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveCount for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
HaveDistinctCount(attribute, expected) is a Gomega matcher that passes if the number of DISTINCT values the named HTML attribute takes across all elements matching selector matches expected.  expected can be an integer or a Gomega matcher.  Elements missing the attribute collapse into a single bucket.

This is the assertion for "N unique things are present" when the DOM may transiently double-paint nodes that share a stable key - counting distinct data-* keys sees through the duplicates where [Biloba.HaveCount] would not:

	Eventually(".mark").Should(tab.HaveDistinctCount("data-key", 3))
	Eventually(".mark").Should(tab.HaveDistinctCount("data-key", BeNumerically(">=", 3)))

It returns a [ValueMatcher], so you can keep the distinct count that satisfied the assertion with .Capture(&n).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveDistinctCount(attribute string, expected any) *ValueMatcher {
	b.guardBareMatcher("HaveDistinctCount")
	var data = map[string]any{"Attribute": attribute}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveDistinctCount:"+attribute, gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("distinctCountByAttr", selector, attribute)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.ResultInt()
		b.recordProbe(probeKey("HaveDistinctCount:"+attribute, selector), data["Result"])
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveDistinctCount \"{{.Data.Attribute}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
BeVisible() is a Gomega matcher that passes if the first element returned by selector is visible.

Use it like this:

	Expect("div.comment").To(tab.BeVisible())
	Eventually("div.comment").Should(tab.BeVisible())

visibility is determined by non-zero offsetWidth and offsetHeight

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeVisible() types.GomegaMatcher {
	b.guardBareMatcher("BeVisible")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isVisible", selector).MatcherResult()
	}).WithMessage("be visible")
}

/*
BeEnabled() is a Gomega matcher that passes if the first element returned by selector is not disabled, either by its own disabled attribute or by an enclosing <fieldset disabled>.

Use it like this:

	Expect("input").To(tab.BeEnabled())
	Eventually("button").Should(tab.BeEnabled())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeEnabled() types.GomegaMatcher {
	b.guardBareMatcher("BeEnabled")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isEnabled", selector).MatcherResult()
	}).WithMessage("be enabled")
}

// eachEmptyTemplate is the failure rendering shared by every Each* matcher when the selector matches
// no elements.  Each* asserts "there is at least one match AND all matches satisfy" - zero matches is
// a failure (a vacuous pass would be a silent false-positive), and under Eventually/Consistently it
// correctly makes the assertion wait for the elements to appear.
const eachEmptyTemplate = "Expected at least one element to match {{.Actual}}, but none did"

// subMatcherTemplate renders the failure of a matcher that reads a value off the page and hands it to
// the caller's sub-matcher, for the matchers whose attempt can end without reading anything (an element
// present but not laid out, an attribute not set yet) and keep polling.  When the last attempt ended
// that way the sub-matcher has nothing to describe, and asking it anyway is worse than unhelpful:
// Gomega's composites (SatisfyAll, Or, ...) render from state their own Match sets, so they crash.  Such
// an attempt records why in data["Unread"] and an attempt that reads a value deletes it.
func subMatcherTemplate(header string) string {
	return header + ":\n{{if .Data.Unread}}{{.Data.Unread}}{{else if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}"
}

/*
EachBeVisible() is a Gomega matcher that passes if there is at least one element matching selector and every such element is visible.  It fails when no elements match.

Use it like this:

	Expect("div.comment").To(tab.EachBeVisible())
	Eventually("div.comment").Should(tab.EachBeVisible())

visibility is determined by non-zero offsetWidth and offsetHeight

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachBeVisible() types.GomegaMatcher {
	b.guardBareMatcher("EachBeVisible")
	data := map[string]any{}
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("eachIsVisible", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Empty"] = r.ResultInt() == 0
		return r.Success, nil
	}).WithTemplate("{{if .Data.Empty}}"+eachEmptyTemplate+"{{else}}Expected {{.Actual}} {{.To}} each be visible{{end}}", data)
}

/*
EachBeEnabled() is a Gomega matcher that passes if there is at least one element matching selector and every such element is not disabled.  It fails when no elements match.

Use it like this:

	Expect("input").To(tab.EachBeEnabled())
	Eventually("button").Should(tab.EachBeEnabled())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachBeEnabled() types.GomegaMatcher {
	b.guardBareMatcher("EachBeEnabled")
	data := map[string]any{}
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("eachIsEnabled", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Empty"] = r.ResultInt() == 0
		return r.Success, nil
	}).WithTemplate("{{if .Data.Empty}}"+eachEmptyTemplate+"{{else}}Expected {{.Actual}} {{.To}} each be enabled{{end}}", data)
}

/*
BeClickable() is a Gomega matcher that passes if the first element returned by selector is visible, enabled, and is the topmost element at its own center point - i.e. a real click would land on it rather than on something covering it.

Unlike a plain BeVisible() check it performs a synchronous, atomic occlusion/hittability test (via document.elementFromPoint): it fails if the element is obscured by another element (e.g. an overlay) or if its center is scrolled out of the viewport.  Like all of Biloba's primitives the check is deterministic and fails fast - it does not wait for animations to settle.

Use it like this:

	Expect("#submit").To(tab.BeClickable())
	Eventually("#submit").Should(tab.BeClickable())

Note that Biloba's plain Click() does NOT run this check (it clicks the element directly, even when covered); BeClickable lets you guard against occlusion explicitly.  For interactions that actually route around occlusion use the realistic mode - see [Biloba.Realistic].

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeClickable() types.GomegaMatcher {
	b.guardBareMatcher("BeClickable")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isClickable", selector).MatcherResult()
	}).WithMessage("be clickable (visible, enabled, and not obscured)")
}

/*
GetInnerText(selector) returns the innerText of the first element matching selector.

Like all of Biloba's value-getters it polls by default: it waits until an element matching selector is present (an empty innerText is a valid result), then returns its innerText.  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) GetInnerText(selector any) string {
	b.gt.Helper()
	return toString(b.GetProperty(selector, "innerText"))
}

/*
HaveInnerText(expected) is a Gomega matcher that passes if the first element returned by selector has innerText matching expected.  expected can be a string, or a Gomega matcher

Use it like this:

	Expect("div.comment").To(tab.HaveInnerText("hello world"))
	Expect("div.comment").To(tab.HaveInnerText(HaveSuffix("world")))

It returns a [ValueMatcher], so you can keep the innerText that satisfied the assertion with .Capture(&text).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DO
M
*/
func (b *Biloba) HaveInnerText(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveInnerText")
	return b.haveProperty("innerText", expected)
}

/*
CurrentInnerTextForEach(selector) returns a snapshot slice []string of innerText for each element matching selector.  It does not poll - gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) CurrentInnerTextForEach(selector any) []string {
	b.gt.Helper()
	b.guardConfig("CurrentInnerTextForEach")
	return toStringSlice(b.CurrentPropertyForEach(selector, "innerText"))
}

/*
EachHaveInnerText(expected) is a Gomega matcher that passes if there is at least one element matching selector and the []string slice of innerTexts for all matching elements satisfies expected.  It fails when no elements match - to assert that nothing matches use Eventually(selector).Should(b.HaveCount(0)) or ShouldNot(b.Exist()).

Use it like this:

	Eventually("div.comment").Should(tab.EachHaveInnerText(ContainElement("new comment")))
	//equivalent to, but tidier than
	Eventually(tab.CurrentInnerTextForEach).WithArgument("div.comment").Should(ContainElement("new comment"))

The value handed to your matcher is a []string - the same slice [Biloba.CurrentInnerTextForEach] returns - so Equal([]string{...}) and HaveExactElements("a", "b", "c") both mean what they look like they mean.  (Unlike the generic [Biloba.EachHaveProperty], which hands over the raw JSON-decoded []any.)  You can also pass the expected texts directly:

	Eventually("div.comment").Should(tab.EachHaveInnerText("first", "second"))

It returns a [ValueMatcher], so you can keep the slice of innerTexts that satisfied the assertion with .Capture(&texts).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DO
M
*/
func (b *Biloba) EachHaveInnerText(args ...any) *ValueMatcher {
	b.guardBareMatcher("EachHaveInnerText")
	return b.eachHaveProperty("EachHaveInnerText", "innerText", anyStringSlice, args...)
}

/*
GetTextContent(selector) returns the textContent of the first element matching selector.

Unlike [Biloba.GetInnerText], textContent is computed straight from the DOM tree and does not depend on layout - which makes it reliable in headless Chrome for content that has just been added or changed (innerText can return a stale or partial value before a paint pass).  Note that textContent includes the text of hidden elements and of <script>/<style> children, and does not reflect CSS text-transform; reach for GetInnerText when you specifically need the rendered, visible text.

Like all of Biloba's value-getters it polls by default until an element matching selector is present; configure with WithTimeout/WithPolling/WithContext or Immediate().

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) GetTextContent(selector any) string {
	b.gt.Helper()
	return toString(b.GetProperty(selector, "textContent"))
}

/*
HaveTextContent(expected) is a Gomega matcher that passes if the first element returned by selector has textContent matching expected.  expected can be a string, or a Gomega matcher.

Prefer HaveTextContent over [Biloba.HaveInnerText] when asserting on dynamic content: textContent is layout-independent and so does not flake in headless Chrome the way innerText can.  See [Biloba.GetTextContent] for the semantic differences between the two.

Use it like this:

	Eventually("div.comment").Should(tab.HaveTextContent("hello world"))
	Eventually("div.comment").Should(tab.HaveTextContent(ContainSubstring("world")))

It returns a [ValueMatcher], so you can keep the textContent that satisfied the assertion with .Capture(&text).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveTextContent(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveTextContent")
	return b.haveProperty("textContent", expected)
}

/*
CurrentTextContentForEach(selector) returns a snapshot slice []string of textContent for each element matching selector.  It does not poll - gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) CurrentTextContentForEach(selector any) []string {
	b.gt.Helper()
	b.guardConfig("CurrentTextContentForEach")
	return toStringSlice(b.CurrentPropertyForEach(selector, "textContent"))
}

/*
EachHaveTextContent(expected) is a Gomega matcher that passes if there is at least one element matching selector and the []string slice of textContents for all matching elements satisfies expected.  It fails when no elements match - to assert that nothing matches use Eventually(selector).Should(b.HaveCount(0)) or ShouldNot(b.Exist()).

Use it like this:

	Eventually("div.comment").Should(tab.EachHaveTextContent(ContainElement("new comment")))
	//equivalent to, but tidier than
	Eventually(tab.CurrentTextContentForEach).WithArgument("div.comment").Should(ContainElement("new comment"))

The value handed to your matcher is a []string - the same slice [Biloba.CurrentTextContentForEach] returns - so Equal([]string{...}) and HaveExactElements("a", "b", "c") both mean what they look like they mean.  (Unlike the generic [Biloba.EachHaveProperty], which hands over the raw JSON-decoded []any.)  You can also pass the expected texts directly:

	Eventually("div.comment").Should(tab.EachHaveTextContent("first", "second"))

It returns a [ValueMatcher], so you can keep the slice of textContents that satisfied the assertion with .Capture(&texts).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachHaveTextContent(args ...any) *ValueMatcher {
	b.guardBareMatcher("EachHaveTextContent")
	return b.eachHaveProperty("EachHaveTextContent", "textContent", anyStringSlice, args...)
}

/*
GetProperty(selector, property) returns the named javascript property from the first element matching selector.

GetProperty polls by default: it waits until an element matching selector is present AND the requested property is defined, then returns the property's value as type any (you'll need to do type assertions yourself, or use a Gomega matcher to handle the types for you).  If the element never appears, or the property never becomes defined, GetProperty times out and fails the spec.

Wrap the property name in [Biloba.AllowMissing] to make an undefined property a valid (nil) result rather than something to wait for:

	tab.GetProperty("div.comment", "dataset.poster")                  // waits until dataset.poster is defined
	tab.GetProperty("div.comment", tab.AllowMissing("dataset.poster")) // returns nil if it's absent

Dot-delimited properties are also supported.  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Pass an optional trailing pointer to have the value decoded into a Go type for you (same rules as [ValueMatcher.Capture], so a JavaScript number lands in an *int as an int rather than a float64).  The value is still returned as before:

	var width int
	tab.GetProperty("#row", "offsetWidth", &width)   // width == 3, not float64(3)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) GetProperty(selector any, property any, args ...any) any {
	b.gt.Helper()
	target, ok := b.decodeTarget("GetProperty", args)
	if !ok {
		return nil
	}
	name := nameOf(property)
	var result any
	data := map[string]any{}
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getPropertiesP", sel, []any{property})
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			noteUndefinedAxis(data, r.Result)
			return false, nil
		}
		result = newProperties(r.Result).Get(name)
		return true, nil
	}).WithTemplate(undefinedAxisTemplate("property", fmt.Sprintf("have property %q", name)), data)
	if b.pollOrImmediate(selector, matcher) {
		b.decodeResult("GetProperty", target, result)
	}
	return result
}

/*
CurrentPropertyForEach(selector, property) returns a snapshot of the requested property for all elements matching selector.  It returns []any (nil entries stand in for elements where the property is undefined) and follows the rules of [Biloba.GetProperty].  If no elements are found an empty slice is returned.

Unlike the singular [Biloba.GetProperty], CurrentPropertyForEach does not poll - it captures what is present right now.  Gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Pass an optional trailing pointer to have the slice decoded into a Go type for you (same rules as [ValueMatcher.Capture]):

	var names []string
	tab.CurrentPropertyForEach(".notice", "dataset.name", &names)

Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) CurrentPropertyForEach(selector any, property string, args ...any) []any {
	b.gt.Helper()
	b.guardConfig("CurrentPropertyForEach")
	target, ok := b.decodeTarget("CurrentPropertyForEach", args)
	if !ok {
		return nil
	}
	r := b.runBilobaHandler("getPropertyForEach", selector, property)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to get property \"%s\" for each:\n%s", property, r.Error())
		return r.ResultAnySlice()
	}
	values := r.ResultAnySlice()
	b.decodeResult("CurrentPropertyForEach", target, values)
	return values
}

/*
GetAttribute(selector, name) returns the named HTML attribute of the first element matching selector.  It returns the raw attribute string, or nil when the attribute is not present.

GetAttribute is the immediate sibling of the [Biloba.HaveAttribute] matcher - reach for it when you want an attribute value in a Go variable for control-flow rather than to assert on.  Unlike [Biloba.GetProperty], it reads the raw markup attribute (e.g. the literal href="/about") rather than the resolved DOM property (the absolute URL).

GetAttribute polls by default: it waits until an element matching selector is present AND the requested attribute is present, then returns the raw attribute string.  Wrap the name in [Biloba.AllowMissing] to make an absent attribute a valid (nil) result rather than something to wait for:

	tab.GetAttribute("#link", "href")                  // waits until href is present
	tab.GetAttribute("#link", tab.AllowMissing("href")) // returns nil if href is absent

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Pass an optional trailing pointer to have the value decoded into a Go type for you (same rules as [ValueMatcher.Capture]), so you don't have to type-assert.  The value is still returned as before:

	var id string
	tab.GetAttribute(".figure-frame", "data-block-id", &id)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) GetAttribute(selector any, name any, args ...any) any {
	b.gt.Helper()
	target, ok := b.decodeTarget("GetAttribute", args)
	if !ok {
		return nil
	}
	attr := nameOf(name)
	var result any
	data := map[string]any{}
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getAttributesP", sel, []any{name})
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			noteUndefinedAxis(data, r.Result)
			return false, nil
		}
		result = newProperties(r.Result).Get(attr)
		return true, nil
	}).WithTemplate(undefinedAxisTemplate("attribute", fmt.Sprintf("have attribute %q", attr)), data)
	if b.pollOrImmediate(selector, matcher) {
		b.decodeResult("GetAttribute", target, result)
	}
	return result
}

/*
GetJSONAttribute(selector, attribute, out) reads a JSON-valued HTML attribute from the first element matching selector, parses it, and decodes the result into out (which must be a pointer - a *struct, *map, *[]T, or *any, exactly like the pointer form of [Biloba.Run]):

	var state struct{ Open bool `json:"open"`; Count int `json:"count"` }
	b.GetJSONAttribute("#widget", "data-widget-state", &state)

GetJSONAttribute polls by default: it waits until an element matching selector is present, the attribute is set, AND its value parses as JSON, then decodes it - so you never read a half-rendered blob.  Malformed JSON that never becomes valid fails the spec at the timeout.  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().  To assert on the decoded value, prefer the matcher form [Biloba.HaveJSONAttribute].

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) GetJSONAttribute(selector any, attribute string, out any) {
	b.gt.Helper()
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getAttributesP", sel, []any{attribute})
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil // element absent or attribute not yet set -> retry
		}
		raw, ok := newProperties(r.Result).Get(attribute).(string)
		if !ok {
			return false, nil
		}
		if err := json.Unmarshal([]byte(raw), out); err != nil {
			return false, fmt.Errorf("attribute %q is not valid JSON: %w", attribute, err)
		}
		return true, nil
	}).WithMessage(fmt.Sprintf("have JSON-parseable attribute %q", attribute))
	b.pollOrImmediate(selector, matcher)
}

/*
HaveJSONAttribute(attribute, matcher) is a Gomega matcher that passes if the named HTML attribute of the first element matching selector parses as JSON AND the decoded value satisfies matcher.  The decoded value is what encoding/json produces for an interface{} target (objects become map[string]any, arrays []any, numbers float64), so compose it with Gomega/gstruct matchers:

	Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("open", true)))
	Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state", gstruct.MatchKeys(gstruct.IgnoreExtras, gstruct.Keys{"count": BeNumerically(">", 0)})))

An absent attribute or malformed JSON does not satisfy the matcher (it retries under Eventually).  Because it returns a matcher you poll, configure the Eventually/Expect that wraps it.

It returns a [ValueMatcher], so you can keep the decoded value that satisfied the assertion - decoded straight into your own type:

	var state struct{ Open bool `json:"open"`; Count int `json:"count"` }
	Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("open", true)).Capture(&state))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) HaveJSONAttribute(attribute string, matcher types.GomegaMatcher) *ValueMatcher {
	b.guardBareMatcher("HaveJSONAttribute")
	data := map[string]any{"Attribute": attribute, "Matcher": matcher}
	return capturableResult(b.probing("HaveJSONAttribute:"+attribute, gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getAttribute", selector, attribute)
		if r.Error() != nil {
			return false, r.Error()
		}
		raw, ok := r.Result.(string)
		if !ok {
			data["Unread"] = fmt.Sprintf("On the last attempt %v had no %q attribute, so there was nothing to hand the matcher.", selector, attribute)
			return false, nil // attribute absent -> retry / fail
		}
		delete(data, "Unread")
		var decoded any
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			return false, fmt.Errorf("attribute %q is not valid JSON: %w", attribute, err)
		}
		data["Result"] = decoded
		b.recordProbe(probeKey("HaveJSONAttribute:"+attribute, selector), decoded)
		return matcher.Match(decoded)
	}).WithTemplate(subMatcherTemplate("HaveJSONAttribute \"{{.Data.Attribute}}\" for {{.Actual}}"), data)), data)
}

/*
CurrentAttributeForEach(selector, name) returns a snapshot of the named HTML attribute for all elements matching selector.  It returns []any and follows the rules of [Biloba.GetAttribute] - nil entries stand in for elements that lack the attribute.  If no elements are found an empty slice is returned.

Unlike the singular [Biloba.GetAttribute], CurrentAttributeForEach does not poll - it captures what is present right now.  Gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Pass an optional trailing pointer to have the slice decoded into a Go type for you (same rules as [ValueMatcher.Capture]):

	var hrefs []string
	tab.CurrentAttributeForEach("a", "href", &hrefs)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) CurrentAttributeForEach(selector any, name string, args ...any) []any {
	b.gt.Helper()
	b.guardConfig("CurrentAttributeForEach")
	target, ok := b.decodeTarget("CurrentAttributeForEach", args)
	if !ok {
		return nil
	}
	r := b.runBilobaHandler("getAttributeForEach", selector, name)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to get attribute \"%s\" for each:\n%s", name, r.Error())
		return r.ResultAnySlice()
	}
	values := r.ResultAnySlice()
	b.decodeResult("CurrentAttributeForEach", target, values)
	return values
}

/*
HaveProperty() is a Gomega matcher with two modes of operation:

When invoked with only one argument, it passes only if the first element matching selector has the requested javascript property defined on it:

	Eventually("div.comment").Should(tab.HaveProperty("dataset.poster"))

When invoked with two arguments, it only passes if the value of the specified property matches the second argument.  This expect argument can be a Gomega matcher.  Otherwise gomega.Equal is used

	Eventually("div.comment").Should(tab.HaveProperty("dataset.poster", "Jane"))

Both forms return a [ValueMatcher], so you can keep the property value that satisfied the assertion - including the existence-only form:

	var poster string
	Eventually("div.comment").Should(tab.HaveProperty("dataset.poster").Capture(&poster))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) HaveProperty(property string, expected ...any) *ValueMatcher {
	b.guardBareMatcher("HaveProperty")
	return b.haveProperty(property, expected...)
}

// haveProperty builds HaveProperty's matcher without its guard, so HaveInnerText and HaveTextContent can
// build on it and each guard exactly once, under their own names.
func (b *Biloba) haveProperty(property string, expected ...any) *ValueMatcher {
	var data = map[string]any{}
	data["Property"] = property
	if len(expected) == 0 {
		return capturableResult(gcustom.MakeMatcher(func(selector any) (bool, error) {
			// getPropertiesP (rather than the boolean hasProperty) so the value is available to
			// Capture.  Its "ready" axis is the same `in`-chain check hasProperty performs, so this
			// remains presence - NOT truthiness: a property defined as false/0/""/null still matches.
			// poll() reports a missing element as a silent retry, so we restore one()'s error here to
			// keep the matcher's semantics identical to hasProperty's.
			r := b.runBilobaHandler("getPropertiesP", selector, []any{property})
			if r.Error() != nil {
				return false, r.Error()
			}
			if !r.Success {
				delete(data, "Result")
				if r.Found != nil && !*r.Found {
					// See notFoundSelectorError: poll() reports a missing element as a silent
					// retry, so this reconstructs the error one()'s boolean handlers used to raise.
					return false, notFoundSelectorError(selector)
				}
				return false, nil
			}
			data["Result"] = newProperties(r.Result).Get(property)
			return true, nil
		}).WithTemplate("Expected {{.Actual}} {{.To}} have property \"{{.Data.Property}}\"", data), data)
	} else {
		var matcher = matcherOrEqual(expected[0])
		data["Matcher"] = matcher
		return capturableResult(b.probing("HaveProperty:"+property, gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("getProperty", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			data["Result"] = r.Result
			b.recordProbe(probeKey("HaveProperty:"+property, selector), r.Result)
			return matcher.Match(data["Result"])
		}).WithTemplate("HaveProperty \"{{.Data.Property}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
	}
}

/*
EachHaveProperty() is a Gomega matcher with two modes of operation.  Like the rest of the Each* family it requires at least one match: zero matches fails (to assert that nothing matches use Eventually(selector).Should(b.HaveCount(0)) or ShouldNot(b.Exist())).

When invoked with only one argument, it passes only if there is at least one element matching selector and all such elements have the requested javascript property defined on them:

	Eventually("div.comment").Should(tab.EachHaveProperty("dataset.poster"))

When invoked with more than one argument, it only passes if the slice of values representing the property collected from the elements exactly matches the subsequent expected arguments:

	Eventually("div.comment").Should(tab.EachHaveProperty("dataset.poster", "Jane", "George", "Sally"))

Alternatively, you can pass a Gomega matcher as a single expected argument after property.  Biloba will present the slice of properties to that matcher.  For example:

	Eventually("div.comment").Should(tabEach.HaveProperty("dataset.poster", ContainElement("George")))

The slice your matcher sees is the raw JSON-decoded []any Chrome handed back, not a typed slice - properties are heterogeneous, so there is nothing honest to convert them to.  That makes Equal([]string{"Jane", "George"}) always fail (Equal compares dynamic types, and []any is not []string, even when the contents render identically).  Reach for the element-wise HaveExactElements("Jane", "George") when you want to pin order and length, or ContainElement/HaveEach/ConsistOf otherwise.  The text specializations [Biloba.EachHaveInnerText] and [Biloba.EachHaveTextContent] do convert, and hand your matcher a []string.

Both forms return a [ValueMatcher], so you can keep the slice of property values that satisfied the assertion - the existence-only form hands back the same []any the value-matching form does, and Capture decodes it the way encoding/json would, so a *[]string target works even though the matcher saw []any:

	var posters []string
	Eventually("div.comment").Should(tab.EachHaveProperty("dataset.poster", ContainElement("George")).Capture(&posters))
	Eventually("div.comment").Should(tab.EachHaveProperty("dataset.poster").Capture(&posters))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) EachHaveProperty(property string, expected ...any) *ValueMatcher {
	b.guardBareMatcher("EachHaveProperty")
	return b.eachHaveProperty(fmt.Sprintf("EachHaveProperty %q", property), property, nil, expected...)
}

// eachHaveProperty is the shared implementation behind EachHaveProperty and the innerText/textContent
// specializations.  convert, when set, is applied to the slice the browser returns BEFORE it reaches
// the sub-matcher and before Capture sees it: that is how EachHaveInnerText/EachHaveTextContent
// present the []string their getter twins (CurrentInnerTextForEach/CurrentTextContentForEach) return
// rather than the raw []any Chrome hands back - so Equal([]string{...}) means what it looks like it
// means.  It is nil for the generic property form, where the values are heterogeneous JSON and there
// is nothing honest to convert them to.  label names the matcher the user actually called, so an
// EachHaveInnerText failure does not report itself as EachHaveProperty.
func (b *Biloba) eachHaveProperty(label string, property string, convert func(any) any, expected ...any) *ValueMatcher {
	var data = map[string]any{}
	data["Property"] = property
	data["Label"] = label
	decode := func(values any) any {
		if convert == nil {
			return values
		}
		return convert(values)
	}
	if len(expected) == 0 {
		return capturableResult(gcustom.MakeMatcher(func(selector any) (bool, error) {
			// the handler returns {count, values}: count drives the fail-on-empty message, values is the
			// per-element slice Capture hands back (the same slice the value-matching form produces).
			// It resolves the values itself rather than reading getPropertyForEach so it can still tell
			// "undefined" from "defined but null" - the only question this form asks.
			r := b.runBilobaHandler("eachHasProperty", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			m, _ := r.Result.(map[string]any)
			data["Empty"] = toInt(m["count"]) == 0
			data["Result"] = decode(m["values"])
			return r.Success, nil
		}).WithTemplate("{{if .Data.Empty}}"+eachEmptyTemplate+"{{else}}Expected each {{.Actual}} {{.To}} each have property \"{{.Data.Property}}\"{{end}}", data), data)
	} else {
		var matcher types.GomegaMatcher
		if x, ok := expected[0].(types.GomegaMatcher); ok && len(expected) == 1 {
			matcher = x
		} else {
			matcher = gomega.HaveExactElements(nilSafeSlice(expected)...)
		}

		data["Matcher"] = matcher
		return capturableResult(b.probing(label, gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("getPropertyForEach", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			data["Result"] = decode(r.Result)
			b.recordProbe(probeKey(label, selector), data["Result"])
			// Fail (with a clear message) on zero matches before handing the empty slice to the
			// value matcher - otherwise a matcher like BeEmpty() would vacuously pass, and the rest
			// would report a confusing slice-length mismatch instead of "no elements matched".
			if s, ok := r.Result.([]any); ok && len(s) == 0 {
				data["Empty"] = true
				return false, nil
			}
			data["Empty"] = false
			return matcher.Match(data["Result"])
		}).WithTemplate("{{if .Data.Empty}}"+eachEmptyTemplate+"{{else}}{{.Data.Label}} for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}{{end}}", data)), data)
	}
}

// anyStringSlice adapts toStringSlice to the eachHaveProperty convert signature.
func anyStringSlice(values any) any { return toStringSlice(values) }

/*
SetProperty() has two modes of operation:

When invoked with a selector and two arguments:

	tab.SetProperty(selector, property, value)

it polls by default until the first element matching selector is present, then sets the specified property to value - failing the spec if the element never appears before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].  property must have type string but value can be any type

When invoked with just two arguments, tab.SetProperty returns a Gomega matcher that will only succeed once an element is found and its property set:

	Eventually("div.comment").Should(tab.SetProperty("dataset.poster", "George"))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) SetProperty(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	if len(args) == 3 {
		property, value := args[1], args[2]
		matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("setProperty", selector, property, value).MatcherResult()
		}).WithMessage("be property-settable")
		b.pollOrImmediate(args[0], matcher)
		return nil
	} else {
		b.guardBareMatcher("SetProperty")
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("setProperty", selector, args[0], args[1]).MatcherResult()
		}).WithMessage("be property-settable")
	}
}

/*
SetPropertyForEachImmediately() sets the specified property to the specified value on all DOM elements matching selector. It does nothing if no elements match.

Like the rest of the *Each family it acts immediately and has no matcher form - it does not poll.  Gate it on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) SetPropertyForEachImmediately(selector any, property string, value any) {
	b.gt.Helper()
	b.guardConfig("SetPropertyForEachImmediately")
	r := b.runBilobaHandler("setPropertyForEach", selector, property, value)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to set property \"%s\" for each:\n%s", property, r.Error())
	}
}

/*
GetProperties() returns a [Properties] struct containing multiple properties from the first DOM element selected by selector.

	p := GetProperties(".notice", "tagName", "classList", "dataset", "disabled")
	p.GetString("tagName") //"DIV"
	p.GetStringSlice("classList") //[]string{"notice", "highlight"}
	p.GetBool("disabled") //false

GetProperties polls by default: it waits until an element matching selector is present AND every requested property is defined, then returns them all.  Wrap individual names in [Biloba.AllowMissing] to let an undefined property come back as nil instead of blocking the poll:

	GetProperties(".notice", "tagName", tab.AllowMissing("dataset.poster"))

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) GetProperties(selector any, properties ...any) Properties {
	b.gt.Helper()
	if len(properties) == 0 {
		b.gt.Fatalf("GetProperties requires at least one property to fetch")
		return nil
	}
	var result Properties
	data := map[string]any{}
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getPropertiesP", sel, properties)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			noteUndefinedAxis(data, r.Result)
			return false, nil
		}
		result = newProperties(r.Result)
		return true, nil
	}).WithTemplate(undefinedAxisTemplate("property", fmt.Sprintf("have properties %s", strings.Join(namesOf(properties), ", "))), data)
	b.pollOrImmediate(selector, matcher)
	return result
}

/*
GetAttributes() returns a [Properties] struct containing multiple raw HTML attributes (via getAttribute) from the first DOM element selected by selector.  It is the batch sibling of [Biloba.GetAttribute] and the attribute-flavored counterpart of [Biloba.GetProperties].

	a := GetAttributes("#link", "href", "data-role")
	a.GetString("href")      //"/about"
	a.GetString("data-role") //"nav"

GetAttributes polls by default: it waits until an element matching selector is present AND every requested attribute is present, then returns them all.  Wrap individual names in [Biloba.AllowMissing] to let an absent attribute come back as nil instead of blocking the poll:

	GetAttributes("#link", "href", tab.AllowMissing("data-missing"))

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) GetAttributes(selector any, names ...any) Properties {
	b.gt.Helper()
	if len(names) == 0 {
		b.gt.Fatalf("GetAttributes requires at least one attribute to fetch")
		return nil
	}
	var result Properties
	data := map[string]any{}
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getAttributesP", sel, names)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			noteUndefinedAxis(data, r.Result)
			return false, nil
		}
		result = newProperties(r.Result)
		return true, nil
	}).WithTemplate(undefinedAxisTemplate("attribute", fmt.Sprintf("have attributes %s", strings.Join(namesOf(names), ", "))), data)
	b.pollOrImmediate(selector, matcher)
	return result
}

/*
CurrentPropertiesForEach() returns a [SliceOfProperties] - i.e. a slice of [Properties] - from each DOM element selected by selector.  If no DOM element matches, CurrentPropertiesForEach() returns an empty SliceOfProperties.  If any of the requested properties don't exist - those individual properties will be set to nil.

	p := CurrentPropertiesForEach(".notice", "tagName", "classList", "dataset", "disabled")
	p.GetString("tagName") //[]string{"DIV", "DIV", "DIV"}
	p.GetStringSlice("classList") //[][]string{{"notice", "highlight"}, {"notice", "gray"}, {"notice"}}
	p.GetBool("disabled") //[]bool{false, true, false}

Unlike the singular [Biloba.GetProperties], CurrentPropertiesForEach does not poll - it captures what is present right now.  Gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) CurrentPropertiesForEach(selector any, properties ...string) SliceOfProperties {
	b.gt.Helper()
	b.guardConfig("CurrentPropertiesForEach")
	if len(properties) == 0 {
		b.gt.Fatalf("CurrentPropertiesForEach requires at least one property to fetch")
		return nil
	}
	r := b.runBilobaHandler("getPropertiesForEach", selector, properties)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to get properties %s for each:\n%s", strings.Join(properties, ", "), r.Error())
	}
	return newSliceOfProperties(r.ResultAnySlice())
}

/*
CurrentAttributesForEach() returns a [SliceOfProperties] - i.e. a slice of [Properties] - of the named raw HTML attributes (via getAttribute) from each DOM element selected by selector.  It is the snapshot, for-each sibling of [Biloba.GetAttributes] and the attribute-flavored counterpart of [Biloba.CurrentPropertiesForEach].  If no DOM element matches, CurrentAttributesForEach() returns an empty SliceOfProperties.  An attribute that is absent on a given element comes back as nil for that element.

	a := CurrentAttributesForEach(".link", "href", "data-role")
	a.GetString("href")      //[]string{"/about", "/home"}
	a.GetString("data-role") //[]string{"nav", ""}

Unlike [Biloba.GetAttributes], CurrentAttributesForEach does not poll - it captures whatever is present right now and never blocks on a missing attribute (there is no AllowMissing axis).  Gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) CurrentAttributesForEach(selector any, names ...any) SliceOfProperties {
	b.gt.Helper()
	b.guardConfig("CurrentAttributesForEach")
	if len(names) == 0 {
		b.gt.Fatalf("CurrentAttributesForEach requires at least one attribute to fetch")
		return nil
	}
	r := b.runBilobaHandler("getAttributesForEach", selector, namesOf(names))
	if r.Error() != nil {
		b.gt.Fatalf("Failed to get attributes %s for each:\n%s", strings.Join(namesOf(names), ", "), r.Error())
	}
	return newSliceOfProperties(r.ResultAnySlice())
}

/*
GetValue returns the form/input related value for the first element matched by selector

Biloba rationalizes the behavior of all input, select, and textarea elements so you don't have to fiddle with the differences:

	tab.GetValue("textarea") //will be a string representing the text in the textarea
	tab.GetValue("input[type='text']") // will be a string representing the text value of the input
	tab.GetValue("input[type='checkbox']") // will be true or false depending on whether the checkbox is checked
	tab.GetValue("input[type='radio']") // will be the value attribute of the selected radio button in the name group associated with the selected element
	tab.GetValue("select") // will be the value of the selected option of the select element
	tab.GetValue("select.multi-select") // will be a []string of values for all the selected options of the multiple select element

GetValue polls by default: it waits until an element matching selector is present, then returns its value.  An empty string is a valid value - GetValue does not wait for the value to become non-empty - and so is nil, which is what a radio group with nothing checked reads as.  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Pass an optional trailing pointer to have the value decoded into a Go type for you (same rules as [ValueMatcher.Capture]), so you don't have to type-assert.  The value is still returned as before:

	var checked bool
	tab.GetValue("#box", &checked)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) GetValue(selector any, args ...any) any {
	b.gt.Helper()
	target, ok := b.decodeTarget("GetValue", args)
	if !ok {
		return nil
	}
	var result any
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getValueP", sel)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = valueResult(r.Result, r.Multiple)
		return true, nil
	}).WithMessage("have a value")
	if b.pollOrImmediate(selector, matcher) {
		b.decodeResult("GetValue", target, result)
	}
	return result
}

/*
CurrentValueForEach(selector) returns a snapshot []any of the rationalized form/input value for every element matching selector, following the rules of [Biloba.GetValue] (a multiple select's entry is a []string).  If no elements match it returns an empty slice.

Unlike [Biloba.GetValue], CurrentValueForEach does not poll - it captures whatever is present right now.  Gate on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Pass an optional trailing pointer to have the slice decoded into a Go type for you (same rules as [ValueMatcher.Capture]):

	var values []string
	tab.CurrentValueForEach("input[type='text']", &values)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) CurrentValueForEach(selector any, args ...any) []any {
	b.gt.Helper()
	b.guardConfig("CurrentValueForEach")
	target, ok := b.decodeTarget("CurrentValueForEach", args)
	if !ok {
		return nil
	}
	r := b.runBilobaHandler("getValueForEach", selector)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to get value for each:\n%s", r.Error())
		return r.ResultAnySlice()
	}
	values := r.ResultAnySlice()
	for i, value := range values {
		values[i] = valueResult(value, i < len(r.MultipleEach) && r.MultipleEach[i])
	}
	b.decodeResult("CurrentValueForEach", target, values)
	return values
}

/*
HaveValue returns a Gomega matcher to assert that the first element matching selector has the expected value.  If you pass in a Gomega matcher it will be used

For example:

	Expect("textarea").To(tab.HaveValue(ContainSubstring("hello")))
	Expect("input[type='text']").To(tab.HaveValue("Sally"))
	Expect("input[type='checkbox']").To(tab.HaveValue(BeTrue()))
	Expect("input[type='radio']").To(tab.HaveValue("red")) //here red is the value of the selected radio button
	Expect("select").To(tab.HaveValue("obi-wan")) //here obi-wan is the value of the selected option
	Expect("select.multi-select").To(tab.HaveValue(ConsistOf("obi-wan", "leia", "han"))) //here we assert that these three options are selected

It returns a [ValueMatcher], so you can keep the value that satisfied the assertion with .Capture(&value).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) HaveValue(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveValue")
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveValue", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getValue", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = valueResult(r.Result, r.Multiple)
		b.recordProbe(probeKey("HaveValue", selector), data["Result"])
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveValue for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
GetValueLabel returns the label (the label attribute, otherwise the text) of the selected option of the first <select> matched by selector - the label [Biloba.ValueLabel] matches on when setting - where [Biloba.GetValue] returns the option's value attribute:

	tab.GetValueLabel("#model") // "Sonnet" - a string for a single select
	tab.GetValueLabel("#away-team") // []string{"Riker", "Geordi"} for a <select multiple>, in document order

A select with no selected option yields "" (single) or an empty []string (multiple).  The element must be a <select>; anything else is an error naming what it found, which fails the spec (a polling call retries until the timeout, an [Biloba.Immediate] call fails at once).

GetValueLabel polls by default: it waits until an element matching selector is present, then returns the label.  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Pass an optional trailing pointer to have the label decoded into a Go type for you (same rules as [ValueMatcher.Capture]).  The value is still returned as before:

	var labels []string
	tab.GetValueLabel("#away-team", &labels)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) GetValueLabel(selector any, args ...any) any {
	b.gt.Helper()
	target, ok := b.decodeTarget("GetValueLabel", args)
	if !ok {
		return nil
	}
	var result any
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("getValueLabelP", sel)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = valueLabelResult(r.Result)
		return true, nil
	}).WithMessage("have a value label")
	if b.pollOrImmediate(selector, matcher) {
		b.decodeResult("GetValueLabel", target, result)
	}
	return result
}

/*
CurrentValueLabelForEach(selector) returns a snapshot []any of the selected option label(s) for every element matching selector, following the rules of [Biloba.GetValueLabel] (a string per single select, a []string per multiple select).  If no elements match it returns an empty slice; a match that is not a <select> fails the spec.

Unlike [Biloba.GetValueLabel], CurrentValueLabelForEach does not poll - it captures whatever is present right now.

Pass an optional trailing pointer to have the slice decoded into a Go type for you (same rules as [ValueMatcher.Capture]):

	var labels []string
	tab.CurrentValueLabelForEach("select.model", &labels)

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) CurrentValueLabelForEach(selector any, args ...any) []any {
	b.gt.Helper()
	b.guardConfig("CurrentValueLabelForEach")
	target, ok := b.decodeTarget("CurrentValueLabelForEach", args)
	if !ok {
		return nil
	}
	r := b.runBilobaHandler("getValueLabelForEach", selector)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to get value label for each:\n%s", r.Error())
		return r.ResultAnySlice()
	}
	values := r.ResultAnySlice()
	for i, value := range values {
		values[i] = valueLabelResult(value)
	}
	b.decodeResult("CurrentValueLabelForEach", target, values)
	return values
}

/*
HaveValueLabel returns a Gomega matcher to assert that the selected option of the first <select> matching selector has the expected visible label - the one [Biloba.ValueLabel] picks by - where [Biloba.HaveValue] matches the option's value attribute.  If you pass in a Gomega matcher it will be used.

For example:

	Eventually("#model").Should(tab.HaveValueLabel("Sonnet"))
	Expect("#model").To(tab.HaveValueLabel(ContainSubstring("Son")))
	Expect("select.multi-select").To(tab.HaveValueLabel(ConsistOf("Riker", "Geordi"))) // a []string of the selected options' labels

A single select hands the matcher a string, a <select multiple> a []string in document order; nothing selected is "" or an empty []string.  The element must be a <select>; anything else is an error naming what it found.

It returns a [ValueMatcher], so you can keep the label that satisfied the assertion with .Capture(&label).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) HaveValueLabel(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveValueLabel")
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveValueLabel", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getValueLabel", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = valueLabelResult(r.Result)
		b.recordProbe(probeKey("HaveValueLabel", selector), data["Result"])
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveValueLabel for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

// valueResult gives a form value the Go type its docs promise: the JSON-decoded []any of a <select multiple>
// (which biloba.js marks, so multiple is true) becomes a []string (so Equal([]string{...}) and
// ConsistOf("a", "b") work).  Everything else stays as the page produced it: a string, a checkbox's bool, a
// radio group's nil, and the array a custom element's value property may hold.
func valueResult(result any, multiple bool) any {
	if multiple {
		return toStringSlice(result)
	}
	return result
}

// valueLabelResult gives the label the Go type it documents: the JSON-decoded []any of a <select multiple>
// becomes a []string (so Equal([]string{...}) and ConsistOf("A", "B") work), a single select stays a string.
func valueLabelResult(result any) any {
	if _, multiple := result.([]any); multiple {
		return toStringSlice(result)
	}
	return toString(result)
}

/*
SetValue() has two modes of operation:

When invoked with a selector and a value:

	tab.SetValue(selector, value)

it polls by default until the first element matching selector is present, visible, and enabled, then sets its value - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with just one argument, tab.SetValue returns a Gomega matcher that will only succeed once an element is found, is visible, and is enabled and its value gets set:

	Eventually("input[type='checkbox']").Should(tab.SetValue(true))

the types you provide `SetValue` will depend on the type of input you are addressing.  See [Biloba.GetValue] for examples.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) SetValue(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	if len(args) == 2 {
		value := args[1]
		var matcher types.GomegaMatcher
		if b.realistic {
			matcher = gcustom.MakeMatcher(func(selector any) (bool, error) {
				return b.realisticSetValue(selector, value)
			}).WithMessage("be value-settable (realistically)")
		} else {
			matcher = gcustom.MakeMatcher(func(selector any) (bool, error) {
				return b.runBilobaHandler("setValue", selector, value).MatcherResult()
			}).WithMessage("be value-settable")
		}
		b.pollOrImmediate(args[0], matcher)
		return nil
	}
	b.guardBareMatcher("SetValue")
	if b.realistic {
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.realisticSetValue(selector, args[0])
		}).WithMessage("be value-settable (realistically)")
	}
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("setValue", selector, args[0]).MatcherResult()
	}).WithMessage("be value-settable")
}

/*
ValueLabel wraps a string so that SetValue targets a <select> option by its label (the label attribute when it has one, otherwise its text, as the browser displays it) instead of its underlying value:

	tab.SetValue("#model", tab.ValueLabel("Sonnet"))            // selects the <option> labelled "Sonnet"
	Eventually("#model").Should(tab.SetValue(tab.ValueLabel("Sonnet")))

By default SetValue matches a <select> option by its value attribute; wrap the argument in ValueLabel to match by label instead.  For a multi-select, pass a slice whose entries are ValueLabels (you may mix labels and raw values).  ValueLabel is only meaningful for <select> elements: SetValue fails at once, without polling, when given one for anything else.

Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) ValueLabel(label string) ValueLabel {
	return ValueLabel(label)
}

type ValueLabel string

func (v ValueLabel) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"__biloba_value_label": string(v)})
}

/*
AllowMissing wraps a property or attribute name passed to one of the two-axis getters ([Biloba.GetProperty], [Biloba.GetProperties], [Biloba.GetAttribute], [Biloba.GetAttributes]) so that an undefined property / absent attribute is a valid (nil) result instead of something the poll waits for.

By default those getters poll until the element is present AND every named property/attribute is defined.  A name wrapped in AllowMissing is exempt from the "defined" requirement - it comes back as nil if absent and never blocks the poll:

	tab.GetProperty("#user", tab.AllowMissing("dataset.middleName"))             // nil if not set
	tab.GetProperties("#user", "dataset.firstName", tab.AllowMissing("dataset.middleName"))

Sharp edge: a property that simply does not exist on the element type (e.g. "disabled" on a <div>, where "disabled" in div is false) would otherwise block the poll until it times out.  Wrap such names in AllowMissing to get the old nil/zero-value back.  The getters do not fail fast on this (an app may legitimately define a property later), but when such a poll DOES time out the failure names the element, says the element was present the whole time and it was the property/attribute that never appeared, and quotes the AllowMissing call to paste in.

AllowMissing exists to make absence a *value* rather than a timeout, so keep it a value when you decode: a plain *string target flattens "absent" and "present but empty" into "".  Decode into a pointer to a pointer to keep them apart - absent leaves it nil, present allocates:

	var key *string
	tab.GetAttribute(".mark", tab.AllowMissing("data-key"), &key)   // key == nil while the attribute is absent

That works for every type (**float64, **bool, ...) and for [ValueMatcher.Capture] too - it is the same decode.  It also makes polling for the absent -> present transition honest, since the pointer only goes non-nil on the attempt that actually saw the value.

AllowMissing is only meaningful for the property/attribute getters; it has no effect elsewhere.

Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) AllowMissing(name string) AllowMissing {
	return AllowMissing(name)
}

type AllowMissing string

func (a AllowMissing) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"__biloba_allow_missing": string(a)})
}

// undefinedAxisTemplate builds the failure template shared by the two-axis getters (GetProperty,
// GetProperties, GetAttribute, GetAttributes).  It renders the ordinary message until the poll has
// actually SEEN the element - at which point the timeout stops being ambiguous and can say the thing
// that matters: the element was present the whole time; it was the property/attribute that never
// appeared.  That is [Biloba.AllowMissing]'s "sharp edge", and the message names the fix by quoting
// the actual name so it can be pasted straight into the spec.  kind is "property" or "attribute";
// message is the method's own "have property \"x\"" fragment, kept verbatim.
func undefinedAxisTemplate(kind, message string) string {
	return "Expected:\n{{.FormattedActual}}\n{{.To}} " + message +
		"{{if .Data.Element}}\n\nThe element {{.Data.Element}} was present {{if .Data.EverAbsent}}for part of this poll{{else}}the whole time{{end}} - it was the " + kind +
		" that never appeared.\n{{.Data.Undefined}} not defined on it, so the poll had nothing to wait for.  " +
		"This is AllowMissing's sharp edge: if this " + kind + " can never be defined on this element, wrap the " +
		"name - {{.Data.Suggestion}} - to get nil back instead of waiting for it.{{end}}"
}

// noteUndefinedAxis folds the diagnostic biloba.js attaches to a not-yet-ready two-axis read (the
// element's description plus the names that are still undefined) into the matcher's template data.  It
// always reflects the MOST RECENT attempt: a response with no diagnostic means the element itself
// wasn't found on that attempt, so the enrichment is dropped and the message stays the plain one (the
// detached-node signal is what covers a node that went away).  EverAbsent remembers that the element
// was missing at some point, so a late-arriving element isn't described as "present the whole time".
func noteUndefinedAxis(data map[string]any, result any) {
	element, names := "", []string{}
	if m, ok := result.(map[string]any); ok {
		element, _ = m["element"].(string)
		if raw, ok := m["undefined"].([]any); ok {
			names = toStringSlice(raw)
		}
	}
	if element == "" || len(names) == 0 {
		delete(data, "Element")
		data["EverAbsent"] = true
		return
	}
	quoted, suggestions := make([]string, len(names)), make([]string, len(names))
	for i, name := range names {
		quoted[i], suggestions[i] = fmt.Sprintf("%q", name), fmt.Sprintf("b.AllowMissing(%q)", name)
	}
	verb := " is"
	if len(names) > 1 {
		verb = " are"
	}
	data["Element"] = element
	data["Undefined"] = strings.Join(quoted, ", ") + verb
	data["Suggestion"] = strings.Join(suggestions, ", ")
}

// nameOf returns the plain property/attribute name carried by a getter name argument - either an
// AllowMissing wrapper or a bare string.  It mirrors biloba.js's parseNameSpec so the Go side can key
// into the result map the handler returns.
func nameOf(spec any) string {
	if a, ok := spec.(AllowMissing); ok {
		return string(a)
	}
	if s, ok := spec.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", spec)
}

// namesOf maps nameOf over a slice (for building human-readable failure messages).
func namesOf(specs []any) []string {
	out := make([]string, len(specs))
	for i, spec := range specs {
		out[i] = nameOf(spec)
	}
	return out
}

/*
HaveClass returns a Gomega matcher to assert that the first element matching selector has the expected class.

It returns a [ValueMatcher], so you can keep the element's full classList ([]string) with .Capture(&classes).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveClass(expected string) *ValueMatcher {
	b.guardBareMatcher("HaveClass")
	var data = map[string]any{}
	var matcher = gomega.ContainElement(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveClass", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getProperty", selector, "classList")
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.ResultStringSlice()
		b.recordProbe(probeKey("HaveClass", selector), data["Result"])
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveClass for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
EachHaveClass returns a Gomega matcher that passes if there is at least one element matching selector and every such element has the expected class.  It fails when no elements match.

It returns a [ValueMatcher], so you can keep every match's classList with .Capture(&classLists) (e.g. into a *[][]string).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachHaveClass(expected string) *ValueMatcher {
	b.guardBareMatcher("EachHaveClass")
	var data = map[string]any{}
	var matcher = gomega.HaveEach(gomega.ContainElement(expected))
	data["Matcher"] = matcher
	return capturableResult(b.probing("EachHaveClass", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getPropertyForEach", selector, "classList")
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		b.recordProbe(probeKey("EachHaveClass", selector), r.Result)
		if classLists, ok := r.Result.([]any); ok && len(classLists) == 0 {
			data["Empty"] = true
			return false, nil // fail (not vacuously pass) when no elements match
		}
		data["Empty"] = false
		return matcher.Match(data["Result"])
	}).WithTemplate("{{if .Data.Empty}}"+eachEmptyTemplate+"{{else}}EachHaveClass for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}{{end}}", data)), data)
}

/*
HaveText(expected) is a Gomega matcher that passes if the first element returned by selector has innerText matching expected, after whitespace normalization.

Unlike [Biloba.HaveInnerText], HaveText trims leading/trailing whitespace and collapses internal runs of whitespace down to a single space before matching.  This prevents spurious failures caused by templating whitespace.  expected can be a string, or a Gomega matcher.

Use it like this:

	Expect("div.comment").To(tab.HaveText("hello world"))
	Expect("div.comment").To(tab.HaveText(HaveSuffix("world")))

It returns a [ValueMatcher], so you can keep the text that satisfied the assertion with .Capture(&text) - that's the whitespace-normalized form it actually matched on.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveText(expected any) *ValueMatcher {
	b.guardBareMatcher("HaveText")
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveText", gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getProperty", selector, "innerText")
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = normalizeWhitespace(r.ResultString())
		b.recordProbe(probeKey("HaveText", selector), data["Result"])
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveText for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
HaveAttribute() is a Gomega matcher with two modes of operation that matches against an element's HTML attribute (via getAttribute) - distinct from [Biloba.HaveProperty], which matches against a javascript property.

When invoked with only the attribute name, it passes if the first element matching selector has the requested attribute:

	Eventually("a").Should(tab.HaveAttribute("href"))

When invoked with a name and an expected value, it only passes if the value of the attribute matches expected.  expected can be a string or a Gomega matcher:

	Eventually("a").Should(tab.HaveAttribute("href", "/about"))
	Eventually("a").Should(tab.HaveAttribute("href", HaveSuffix("about")))

Both forms return a [ValueMatcher], so you can keep the attribute value that satisfied the assertion - including the existence-only form:

	var blockID string
	Eventually(".figure-frame").Should(tab.HaveAttribute("data-block-id").Capture(&blockID))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveAttribute(name string, expected ...any) *ValueMatcher {
	b.guardBareMatcher("HaveAttribute")
	var data = map[string]any{}
	data["Name"] = name
	if len(expected) == 0 {
		return capturableResult(gcustom.MakeMatcher(func(selector any) (bool, error) {
			// getAttribute (rather than the boolean hasAttribute) so the value is available to
			// Capture.  getAttribute returns null exactly when hasAttribute is false, so this stays
			// presence - NOT truthiness: an attribute present with an empty value still matches.
			// Both handlers are one()-based, so a missing element errors identically.
			r := b.runBilobaHandler("getAttribute", selector, name)
			if r.Error() != nil {
				return false, r.Error()
			}
			if r.Result == nil {
				delete(data, "Result")
				return false, nil
			}
			data["Result"] = r.Result
			return true, nil
		}).WithTemplate("Expected {{.Actual}} {{.To}} have attribute \"{{.Data.Name}}\"", data), data)
	}
	var matcher = matcherOrEqual(expected[0])
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveAttribute:"+name, gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getAttribute", selector, name)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		b.recordProbe(probeKey("HaveAttribute:"+name, selector), r.Result)
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveAttribute \"{{.Data.Name}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
BeChecked() is a Gomega matcher that passes if the first element matching selector (a checkbox or radio button) is checked.  It is sugar for HaveProperty("checked", true).

Use it like this:

	Expect("input[type='checkbox']").To(tab.BeChecked())
	Eventually("input[type='radio']").Should(tab.BeChecked())

The selector must resolve to the input itself.  An element that has no "checked" property at all - the wrapping <label> or <div> is the usual culprit - is an error, in both directions: ShouldNot(tab.BeChecked()) will not quietly pass against an element that could never be checked.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeChecked() types.GomegaMatcher {
	b.guardBareMatcher("BeChecked")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		// isChecked (not getProperty) so an element with no "checked" property is an ERROR rather than
		// an undefined that toBool() flattens to false - otherwise ShouldNot(b.BeChecked()) passes
		// forever when the selector picked up the label instead of the input.
		return b.runBilobaHandler("isChecked", selector).MatcherResult()
	}).WithMessage("be checked")
}

/*
BeFocused() is a Gomega matcher that passes if the first element matching selector is the document's activeElement (i.e. it has focus).

Use it like this:

	Expect("input").To(tab.BeFocused())
	Eventually("input").Should(tab.BeFocused())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeFocused() types.GomegaMatcher {
	b.guardBareMatcher("BeFocused")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isFocused", selector).MatcherResult()
	}).WithMessage("be focused")
}

/*
HaveComputedStyle(property, expected) is a Gomega matcher that passes if the computed CSS style (via getComputedStyle) of the named property on the first element matching selector matches expected.  expected can be a string or a Gomega matcher.  A selector built with [Locator.PseudoElement] reads that pseudo-element ("::before", "::marker", ...) of the element it resolves.

Use it like this:

	Expect("div.notice").To(tab.HaveComputedStyle("display", "none"))
	Eventually("div.notice").Should(tab.HaveComputedStyle("color", "rgb(255, 0, 0)"))

It returns a [ValueMatcher], so you can keep the resolved value that satisfied the assertion with .Capture(&color).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveComputedStyle(property string, expected any) *ValueMatcher {
	b.guardBareMatcher("HaveComputedStyle")
	var data = map[string]any{}
	data["Property"] = property
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return capturableResult(b.probing("HaveComputedStyle:"+property, gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getComputedStyle", selector, property)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		b.recordProbe(probeKey("HaveComputedStyle:"+property, selector), r.Result)
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveComputedStyle \"{{.Data.Property}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)), data)
}

/*
Click() has two modes of operation:

When invoked with a selector:

	tab.Click("#submit")

it polls by default until the first element matching selector exists, is visible, and is enabled, then clicks it - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate] to act once and fail fast, or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector, tab.Click() returns a Gomega matcher you poll yourself:

	Eventually("#submit").Should(tab.Click())

Both forms accept [PointerOption]s after the selector (or in place of it, for the matcher) to target an offset and/or hold keyboard modifiers:

	tab.Click("#canvas", b.At(30, 40), b.Shift())
	Eventually("#canvas").Should(tab.Click(b.At(30, 40), b.Shift()))

A plain tab.Click(selector) dispatches the maximally-faithful native element.click().  Passing any option instead dispatches synthetic mousedown/mouseup/click MouseEvents carrying the coordinates and modifier flags (realistic mode always uses real CDP input) - a deliberate fidelity-for-control tradeoff.

Click is occlusion-blind by design: it clicks the element even when something covers it.  It does, however, record a hit-test as it dispatches, and if the spec later fails Biloba names the covering element in the failure artifacts along with the two remedies ([Biloba.BeClickable] and [Biloba.Realistic]).  Nothing is reported when the spec passes.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) Click(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	return b.pointerInteraction("click", "be clickable", args, b.performClick)
}

/*
ClickEachImmediately() clicks on every DOM element matching selector that is visible and enabled.

If no elements match, nothing happens.

Like the rest of the *Each family it acts immediately and has no matcher form - it does not poll.  Gate it on the matches being present first (e.g. Eventually(selector).Should(b.HaveCount(n))) when they appear asynchronously.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) ClickEachImmediately(selector any) {
	b.gt.Helper()
	b.guardConfig("ClickEachImmediately")
	if b.realistic {
		if err := b.realisticClickEach(selector); err != nil {
			b.gt.Fatalf("Failed to click each:\n%s", err.Error())
		}
		return
	}
	r := b.runBilobaHandler("clickEach", selector)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to click each:\n%s", r.Error())
	}
}

/*
DblClick() double-clicks the first element matching selector.

	tab.DblClick("#row")

it polls by default until the element exists, is visible, and is enabled, then double-clicks it (fast mode fires two click events plus a dblclick event; realistic mode dispatches a real double mouse click) - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector, tab.DblClick() returns a Gomega matcher:

	Eventually("#row").Should(tab.DblClick())

Like Click, it accepts [PointerOption]s (b.At/b.Shift/...) after the selector or in place of it.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) DblClick(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	return b.pointerInteraction("double-click", "be double-clickable", args, b.performDblClick)
}

/*
RightClick() right-clicks (context-clicks) the first element matching selector.

	tab.RightClick("#row")

it polls by default until the element exists, is visible, and is enabled, then right-clicks it (fast mode dispatches mousedown/mouseup/contextmenu events; realistic mode dispatches a real right-button mouse click) - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector, tab.RightClick() returns a Gomega matcher:

	Eventually("#row").Should(tab.RightClick())

Like Click, it accepts [PointerOption]s (b.At/b.Shift/...) after the selector or in place of it.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) RightClick(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	return b.pointerInteraction("right-click", "be right-clickable", args, b.performRightClick)
}

/*
MiddleClick() middle-clicks (auxiliary-clicks) the first element matching selector.

	tab.MiddleClick("#row")

it polls by default until the element exists, is visible, and is enabled, then middle-clicks it (fast mode dispatches mousedown/mouseup/auxclick events; realistic mode dispatches a real middle-button mouse click, which on Windows starts autoscroll and fires no auxclick when what is under the pointer scrolls and the page does not prevent the mousedown) - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector, tab.MiddleClick() returns a Gomega matcher:

	Eventually("#row").Should(tab.MiddleClick())

Like Click, it accepts [PointerOption]s (b.At/b.Shift/...) after the selector or in place of it.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) MiddleClick(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	return b.pointerInteraction("middle-click", "be middle-clickable", args, b.performMiddleClick)
}

/*
Tap() taps (touches) the first element matching selector.

	tab.Tap("#row")

it polls by default until the element exists, is visible, and is enabled, then taps it (fast mode dispatches synthetic touch and pointer events plus a click; realistic mode dispatches a real CDP touch) - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector, tab.Tap() returns a Gomega matcher:

	Eventually("#row").Should(tab.Tap())

It accepts a b.At(x, y) [PointerOption] to tap at an offset; keyboard modifiers don't apply to touch and are ignored.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Tap(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	return b.pointerInteraction("tap", "be tappable", args, b.performTap)
}

/*
DragTo() has two modes of operation:

When invoked with a source and a target selector:

	tab.DragTo("#card", "#column")

it drags source's center onto target's center with a pointer-based drag sequence (pointerdown/pointermove/pointerup plus the matching mouse events; realistic mode dispatches the drag with real CDP mouse input, measuring both endpoints at a single scroll position and failing - rather than pressing and releasing in one place - when no scroll position shows both).  It is meant for pointer-based drag-and-drop libraries (@dnd-kit and the like); it does NOT drive native HTML5 draggable - for that, drop to chromedp via tab.Context.  It polls by default, retrying the whole find-source/find-target/drag operation until both endpoints are present and source is visible - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with just a target, tab.DragTo() returns a Gomega matcher whose subject is the source.  This lets you poll until both source and target are present and the drag can be performed - folding the wait into the action so you don't have to assert both endpoints exist first:

	Eventually("#card").Should(tab.DragTo("#column"))

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) DragTo(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	if len(args) >= 2 {
		// Immediate form: poll the WHOLE find-source/find-target/drag operation.  The matcher's
		// subject is the source and it re-resolves the target on every attempt (performDrag
		// re-encodes and re-finds target in JS each call), so a late-arriving target is waited on too.
		target := args[1]
		matcher := gcustom.MakeMatcher(func(source any) (bool, error) {
			return b.performDrag(source, target)
		}).WithMessage("be draggable to the target")
		b.pollOrImmediate(args[0], matcher)
		return nil
	}
	target := args[0]
	b.guardBareMatcher("DragTo")
	return gcustom.MakeMatcher(func(source any) (bool, error) {
		return b.performDrag(source, target)
	}).WithMessage("be draggable to the target")
}

// performDrag is the fast/realistic fork shared by DragTo's immediate and matcher forms.
func (b *Biloba) performDrag(source, target any) (bool, error) {
	if b.realistic {
		return b.realisticDragTo(source, target)
	}
	encodedTarget, err := encodeSelectorArg(target)
	if err != nil {
		return false, err
	}
	return b.runBilobaHandler("dragTo", source, encodedTarget).MatcherResult()
}

/*
ScrollWheel() scrolls the mouse wheel over the first element matching selector.

	tab.ScrollWheel("#scroll-box", 0, 200)   // scrolls down 200px (positive deltaY is down, positive deltaX is right)

it polls by default until the element is present and visible, then dispatches a wheel event at the element's center and scrolls the nearest scrollable ancestor (realistic mode dispatches a real CDP wheel event that scrolls via genuine trusted input) - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with just the deltas (no selector), tab.ScrollWheel() returns a Gomega matcher so you can poll until an element is present to scroll:

	Eventually("#scroll-box").Should(tab.ScrollWheel(0, 200))

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) ScrollWheel(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	switch len(args) {
	case 3:
		dx, okX := asFloat64(args[1])
		dy, okY := asFloat64(args[2])
		if !okX || !okY {
			b.gt.Fatalf("ScrollWheel requires numeric deltaX and deltaY")
			return nil
		}
		matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.performScrollWheel(selector, dx, dy)
		}).WithMessage("be scrollable with the mouse wheel")
		b.pollOrImmediate(args[0], matcher)
		return nil
	case 2:
		dx, okX := asFloat64(args[0])
		dy, okY := asFloat64(args[1])
		if !okX || !okY {
			b.gt.Fatalf("ScrollWheel requires numeric deltaX and deltaY")
			return nil
		}
		b.guardBareMatcher("ScrollWheel")
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.performScrollWheel(selector, dx, dy)
		}).WithMessage("be scrollable with the mouse wheel")
	default:
		b.gt.Fatalf("ScrollWheel requires a deltaX and deltaY (preceded by a selector when used immediately)")
		return nil
	}
}

// performScrollWheel is the fast/realistic fork shared by ScrollWheel's immediate and matcher forms.
func (b *Biloba) performScrollWheel(selector any, deltaX, deltaY float64) (bool, error) {
	if b.realistic {
		if err := b.realisticScrollWheel(selector, deltaX, deltaY); err != nil {
			return false, err
		}
		return true, nil
	}
	return b.runBilobaHandler("scrollWheel", selector, deltaX, deltaY).MatcherResult()
}

/*
Focus() focuses the first element matching selector.

When invoked with a selector, tab.Focus("input.search") polls by default until the element exists, is visible, and is enabled, then focuses it - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no arguments, tab.Focus() returns a Gomega matcher so you can poll until an element is focusable:

	Eventually("input.search").Should(tab.Focus())

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Focus(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("focus", selector).MatcherResult()
	}).WithMessage("be focusable")
	if len(args) > 0 {
		b.pollOrImmediate(args[0], matcher)
		return nil
	}
	b.guardBareMatcher("Focus")
	return matcher
}

/*
Blur() blurs (removes focus from) the first element matching selector.

This is useful when you want to explicitly trigger a blur handler - for example an input that commits its value or validates onBlur.  Note that [Biloba.SetValue] does not blur text inputs, so reach for Blur() when you need that behavior:

	tab.SetValue("input.name", "New Name")
	tab.Blur("input.name") // fires the onBlur commit handler

Note that a blur event only fires if the element is actually focused; [Biloba.SetValue] leaves the text input it sets focused, so the example above works.

When invoked with a selector, tab.Blur("input.search") polls by default until the element is present, then blurs it - failing the spec if it never appears before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no arguments, tab.Blur() returns a Gomega matcher so you can poll until an element is present to blur:

	Eventually("input.search").Should(tab.Blur())

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Blur(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("blur", selector).MatcherResult()
	}).WithMessage("be blurrable")
	if len(args) > 0 {
		b.pollOrImmediate(args[0], matcher)
		return nil
	}
	b.guardBareMatcher("Blur")
	return matcher
}

/*
BlurFocused() blurs whatever holds focus in the document - the document's activeElement - and does nothing, successfully, when nothing does (no focused element, or just the <body>).  It is the page-level counterpart of [Biloba.Blur], for specs that need the page to start from "nothing focused" without knowing what held focus:

	tab.BlurFocused() // fires the blur handler of whatever was focused
	Eventually(tab).Should(tab.HaveNothingFocused())

If the focused element is an <iframe>, the <iframe> element is blurred; BlurFocused does not reach into the frame.  On a frame handle it acts on the frame's own document.

BlurFocused blurs once and does not wait for anything: it is a one-shot mutation, and configuring it (WithTimeout/WithPolling/WithContext/Immediate) is a hard error.  To wait for the page's reaction to the blur, assert on it; to wait for focus to be gone, use [Biloba.HaveNothingFocused].

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) BlurFocused() {
	b.gt.Helper()
	b.guardConfig("BlurFocused")
	b.ensureBiloba()
	resp := &bilobaJSResponse{}
	if _, err := b.RunErr("_biloba.blurFocused()", resp); err != nil {
		b.gt.Fatalf("Failed to blur the focused element:\n%s", err.Error())
		return
	}
	if resp.Error() != nil {
		b.gt.Fatalf("Failed to blur the focused element:\n%s", resp.Error())
	}
}

/*
HaveNothingFocused() is a Gomega matcher that passes when nothing in the tab's document holds focus: the document's activeElement is null or the <body>.  The actual is the tab, like [Biloba.HaveTitle]:

	Eventually(tab).Should(tab.HaveNothingFocused())
	Expect(tab).NotTo(tab.HaveNothingFocused())

An <iframe> that holds focus counts as something.  When the matcher fails it names the element that holds focus, for example <input#name.search>.  On a frame handle it looks at the frame's own document.

HaveNothingFocused reads no value worth keeping, so it returns a plain matcher and has no Capture.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) HaveNothingFocused() types.GomegaMatcher {
	b.guardBareMatcher("HaveNothingFocused")
	data := map[string]any{}
	return gcustom.MakeMatcher(func(tab *Biloba) (bool, error) {
		tab.ensureBiloba()
		resp := &bilobaJSResponse{}
		if _, err := tab.RunErr("_biloba.describeFocused()", resp); err != nil {
			return false, err
		}
		if resp.Error() != nil {
			return false, resp.Error()
		}
		data["Focused"] = resp.ResultString()
		return data["Focused"] == "", nil
	}).WithTemplate("{{if .Failure}}Expected nothing to be focused, but {{.Data.Focused}} has focus{{else}}Expected something to be focused, but nothing has focus{{end}}", data)
}

/*
Hover() dispatches the pointer/mouse events associated with hovering (pointerover, mouseover, pointerenter, mouseenter, mousemove) at the first element matching selector.

Like all of Biloba's interactions this is a pragmatic simulation, not a real pointer: it fires synthetic events synchronously and atomically in the browser.  That means it triggers JavaScript hover handlers (e.g. a menu that opens on mouseenter) but does not activate CSS :hover styling - for that you'll need to drop down to chromedp's input domain.

When invoked with a selector, tab.Hover(".menu") polls by default until the element is present and visible, then hovers it - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no arguments, tab.Hover() returns a Gomega matcher so you can poll until an element is hoverable:

	Eventually(".menu").Should(tab.Hover())

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Hover(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	return b.pointerInteraction("hover", "be hoverable", args, b.performHover)
}

// scrollConfig accumulates the optional knobs for ScrollIntoView: an explicit scroll container and a
// top offset.  An empty config takes the native element.scrollIntoView() path.
type scrollConfig struct {
	container    any
	hasContainer bool
	offset       float64
	hasOffset    bool
	block        ScrollAlignment
	inline       ScrollAlignment
	hasAlignment bool
}

/*
ScrollAlignment says where [Biloba.ScrollIntoView] puts the element on one axis, as the DOM's scrollIntoView() block/inline options do: [ScrollStart], [ScrollCenter], [ScrollEnd], or [ScrollNearest].  Build one into a [ScrollOption] with [Biloba.Aligned] or [Biloba.Centered].

Read https://onsi.github.io/biloba/#hovering-focusing-and-scrolling to learn more about scrolling
*/
type ScrollAlignment string

const (
	// ScrollStart aligns the element's start edge (its top, or its left) with the scroller's.
	ScrollStart ScrollAlignment = "start"
	// ScrollCenter centers the element in the scroller.
	ScrollCenter ScrollAlignment = "center"
	// ScrollEnd aligns the element's end edge (its bottom, or its right) with the scroller's.
	ScrollEnd ScrollAlignment = "end"
	// ScrollNearest scrolls as little as it takes to bring the element into view, and not at all when it is already in view.
	ScrollNearest ScrollAlignment = "nearest"
)

/*
ScrollOption configures [Biloba.ScrollIntoView].  Build a container override with [Biloba.WithinScroller] and a top offset with [Biloba.AtTopOffset], then pass them after the selector (or, in the matcher form, in place of it):

	b.ScrollIntoView("#row", b.WithinScroller(".pane"), b.AtTopOffset(96))

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
type ScrollOption func(*scrollConfig)

/*
WithinScroller(container) is a [ScrollOption] for [Biloba.ScrollIntoView]: it scrolls the given container (any CSS/XPath/Locator) rather than letting the browser pick the nearest scrollable ancestor:

	b.ScrollIntoView("#row", b.WithinScroller(".virtual-list"))

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) WithinScroller(container any) ScrollOption {
	return func(c *scrollConfig) { c.container, c.hasContainer = container, true }
}

/*
AtTopOffset(px) is a [ScrollOption] for [Biloba.ScrollIntoView]: it lands the target px CSS pixels below the scroll container's top edge instead of flush against it - the "clear the sticky header" case:

	b.ScrollIntoView("#section", b.AtTopOffset(96))   // 96px of breathing room above the section

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) AtTopOffset(px float64) ScrollOption {
	return func(c *scrollConfig) { c.offset, c.hasOffset = px, true }
}

/*
Aligned(block, inline) is a [ScrollOption] for [Biloba.ScrollIntoView]: it puts the element at block on the vertical axis and at inline on the horizontal one, as the DOM's scrollIntoView({block, inline}) does:

	b.ScrollIntoView("#thumb", b.Aligned(biloba.ScrollNearest, biloba.ScrollCenter))   // center a gallery thumbnail without moving the page vertically

Without [Biloba.WithinScroller] it is the browser's own scrollIntoView, which scrolls every scrollable ancestor.  With one, Biloba aligns the element against that container on both axes.  It cannot be combined with [Biloba.AtTopOffset].

Read https://onsi.github.io/biloba/#hovering-focusing-and-scrolling to learn more about scrolling
*/
func (b *Biloba) Aligned(block, inline ScrollAlignment) ScrollOption {
	return func(c *scrollConfig) { c.block, c.inline, c.hasAlignment = block, inline, true }
}

/*
Centered() is a [ScrollOption] for [Biloba.ScrollIntoView] that centers the element vertically: it is [Biloba.Aligned](biloba.ScrollCenter, biloba.ScrollNearest).

	b.ScrollIntoView("#row", b.Centered())

Read https://onsi.github.io/biloba/#hovering-focusing-and-scrolling to learn more about scrolling
*/
func (b *Biloba) Centered() ScrollOption {
	return b.Aligned(ScrollCenter, ScrollNearest)
}

/*
ScrollIntoView() scrolls the first element matching selector into view.  With no options it delegates to the element's native scrollIntoView(); pass [ScrollOption]s to take control of the scroll:

	b.ScrollIntoView("#footer")                                       // native scroll-into-view
	b.ScrollIntoView("#row", b.WithinScroller(".pane"))               // scroll a specific container
	b.ScrollIntoView("#section", b.AtTopOffset(96))                   // land 96px below the container top
	b.ScrollIntoView("#row", b.Centered())                            // center it vertically

The scroll is instant and deterministic - no smooth animation (whatever the page's CSS scroll-behavior), no stability wait - which is the same fast-track tradeoff as Biloba's other interactions; drop to [Biloba.Realistic] (or the realistic click/scroll paths) when you need the animated, occlusion-aware version.

When invoked with a selector, ScrollIntoView polls by default until the element (and any [Biloba.WithinScroller] container) is present, then scrolls it - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector (options are still allowed), ScrollIntoView returns a Gomega matcher so you can poll until an element is present to scroll to:

	Eventually("#footer").Should(b.ScrollIntoView())
	Eventually("#section").Should(b.ScrollIntoView(b.AtTopOffset(96)))

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) ScrollIntoView(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	var cfg scrollConfig
	var selector any
	immediate, start := false, 0
	if len(args) > 0 {
		if _, ok := args[0].(ScrollOption); !ok {
			selector, immediate, start = args[0], true, 1
		}
	}
	for _, a := range args[start:] {
		o, ok := a.(ScrollOption)
		if !ok {
			b.gt.Fatalf("ScrollIntoView: expected a selector or a scroll option (b.WithinScroller/b.AtTopOffset/b.Aligned/b.Centered), got %T", a)
			return nil
		}
		o(&cfg)
	}
	if cfg.hasAlignment && cfg.hasOffset {
		b.gt.Fatalf("ScrollIntoView: an alignment (b.Aligned/b.Centered) cannot be combined with b.AtTopOffset")
		return nil
	}
	for _, a := range []ScrollAlignment{cfg.block, cfg.inline} {
		if cfg.hasAlignment && a != ScrollStart && a != ScrollCenter && a != ScrollEnd && a != ScrollNearest {
			b.gt.Fatalf("ScrollIntoView: %q is not a ScrollAlignment; use biloba.ScrollStart, ScrollCenter, ScrollEnd, or ScrollNearest", a)
			return nil
		}
	}
	matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
		opts := map[string]any{}
		if cfg.hasContainer {
			enc, err := encodeSelectorArg(cfg.container)
			if err != nil {
				return false, err
			}
			opts["container"] = enc
		}
		if cfg.hasOffset {
			opts["hasOffset"], opts["offset"] = true, cfg.offset
		}
		if cfg.hasAlignment {
			opts["block"], opts["inline"] = string(cfg.block), string(cfg.inline)
		}
		return b.runBilobaHandler("scrollIntoViewP", selector, opts).MatcherResult()
	}).WithMessage("be scrollable into view")
	if immediate {
		b.pollOrImmediate(selector, matcher)
		return nil
	}
	b.guardBareMatcher("ScrollIntoView")
	return matcher
}

// scrollMax is the target ScrollTopMax and ScrollLeftMax write: a number the browser clamps to the furthest offset it can reach, as it clamps any target past the end.
const scrollMax float64 = 1<<53 - 1

// scrollPosition accumulates the axes a ScrollTo writes; an axis left nil is not touched.
type scrollPosition struct {
	left, top *float64
}

/*
ScrollPosition is an axis for [Biloba.ScrollTo] to write, built with [Biloba.ScrollTop], [Biloba.ScrollLeft], [Biloba.ScrollTopMax] or [Biloba.ScrollLeftMax].  An axis you don't pass is left where it is.

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
type ScrollPosition func(*scrollPosition)

/*
ScrollTop(y) is a [ScrollPosition] for [Biloba.ScrollTo]: it sets the element's vertical scroll offset to y CSS pixels.  [Biloba.ScrollTopMax] scrolls to the bottom.

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
func (b *Biloba) ScrollTop(y float64) ScrollPosition {
	return func(p *scrollPosition) { p.top = &y }
}

/*
ScrollLeft(x) is a [ScrollPosition] for [Biloba.ScrollTo]: it sets the element's horizontal scroll offset to x CSS pixels.  [Biloba.ScrollLeftMax] scrolls to the right edge.

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
func (b *Biloba) ScrollLeft(x float64) ScrollPosition {
	return func(p *scrollPosition) { p.left = &x }
}

/*
ScrollTopMax() is a [ScrollPosition] for [Biloba.ScrollTo]: it scrolls the element to the bottom, as scrollTop = scrollHeight does.

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
func (b *Biloba) ScrollTopMax() ScrollPosition {
	return b.ScrollTop(scrollMax)
}

/*
ScrollLeftMax() is a [ScrollPosition] for [Biloba.ScrollTo]: it scrolls the element to its right edge, as scrollLeft = scrollWidth does.

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
func (b *Biloba) ScrollLeftMax() ScrollPosition {
	return b.ScrollLeft(scrollMax)
}

/*
ScrollTo() sets the scroll position of the first element matching selector, on the axes you name:

	b.ScrollTo(".scroller", b.ScrollTop(400))
	b.ScrollTo(".gallery", b.ScrollLeftMax())                    // all the way to the right
	b.ScrollTo(".pane", b.ScrollLeft(0), b.ScrollTop(0))
	b.ScrollTo("html", b.ScrollTop(400))                         // the page: window.scrollTo(0, 400)

An axis you leave out is not touched.  The write is instant whatever the page's CSS scroll-behavior says, and ScrollTo returns as soon as it is done: the page's scroll event fires on its own, a frame later, and ScrollTo does not wait for it.  The "html" element is the page, as it is for [Biloba.GetScrollOffset].

ScrollTo polls by default until the element is present, then writes - failing the spec if that never happens before the timeout.  Only the attempt that finds the element writes, so a poll writes once.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no selector, ScrollTo returns a Gomega matcher so you can poll until an element is present to scroll:

	Eventually(".scroller").Should(b.ScrollTo(b.ScrollTop(0)))

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
func (b *Biloba) ScrollTo(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	var selector any
	immediate, start := false, 0
	if len(args) > 0 {
		if _, ok := args[0].(ScrollPosition); !ok {
			selector, immediate, start = args[0], true, 1
		}
	}
	var pos scrollPosition
	for _, a := range args[start:] {
		o, ok := a.(ScrollPosition)
		if !ok {
			b.gt.Fatalf("ScrollTo: expected a selector or a scroll position (b.ScrollTop/b.ScrollLeft), got %T", a)
			return nil
		}
		o(&pos)
	}
	if len(args) == start {
		b.gt.Fatalf("ScrollTo requires at least one scroll position (b.ScrollTop/b.ScrollLeft)")
		return nil
	}
	matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("scrollToP", selector, pos.left, pos.top).MatcherResult()
	}).WithMessage("be scrollable")
	if immediate {
		b.pollOrImmediate(selector, matcher)
		return nil
	}
	b.guardBareMatcher("ScrollTo")
	return matcher
}

/*
ScrollBy() scrolls the first element matching selector by dx CSS pixels to the right and dy down (negative values scroll left and up):

	b.ScrollBy(".scroller", 0, 40)      // scrollTop += 40
	b.ScrollBy(".scroller", 0, -150)
	b.ScrollBy("html", 0, 200)          // the page: window.scrollBy(0, 200)

Like [Biloba.ScrollTo], the write is instant whatever the page's CSS scroll-behavior says, ScrollBy does not wait for the page's scroll event, and the "html" element is the page.

ScrollBy polls by default until the element is present, then scrolls - failing the spec if that never happens before the timeout.  Only the attempt that finds the element scrolls, so a poll scrolls once.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with just the deltas (no selector), ScrollBy returns a Gomega matcher so you can poll until an element is present to scroll:

	Eventually(".scroller").Should(b.ScrollBy(0, 40))

Read https://onsi.github.io/biloba/#scrolling-an-element to learn more about scrolling
*/
func (b *Biloba) ScrollBy(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	var selector any
	immediate := false
	switch len(args) {
	case 3:
		selector, immediate, args = args[0], true, args[1:]
	case 2:
	default:
		b.gt.Fatalf("ScrollBy requires a dx and dy (preceded by a selector when used immediately)")
		return nil
	}
	dx, okX := asFloat64(args[0])
	dy, okY := asFloat64(args[1])
	if !okX || !okY {
		b.gt.Fatalf("ScrollBy requires numeric dx and dy")
		return nil
	}
	matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("scrollByP", selector, dx, dy).MatcherResult()
	}).WithMessage("be scrollable")
	if immediate {
		b.pollOrImmediate(selector, matcher)
		return nil
	}
	b.guardBareMatcher("ScrollBy")
	return matcher
}

/*
SelectText() selects all of the text inside the first element matching selector - the equivalent of dragging the cursor across it - and produces a genuine window.getSelection() range, then dispatches a mouseup so selection-driven UIs (a "highlight → menu" toolbar, an annotation layer) react.

When invoked with a selector, tab.SelectText("#passage") polls by default until the element is present and visible, then selects its text - failing the spec if that never happens before the timeout.  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with no arguments, tab.SelectText() returns a Gomega matcher so you can poll until an element is present to select:

	Eventually("#passage").Should(tab.SelectText())

To select just a substring of the element's text - useful for text-anchoring UIs where a word repeats - pass the substring, and optionally a [Biloba.Occurrence] to pick which appearance (1-based, defaults to the first):

	tab.SelectText("#passage", "chloroplast")                   // selects the 1st "chloroplast"
	tab.SelectText("#passage", "chloroplast", tab.Occurrence(2)) // selects the 2nd "chloroplast"

The substring form also has a matcher variant - note it requires an explicit tab.Occurrence so it is unambiguous with the select-all immediate form above:

	Eventually("#passage").Should(tab.SelectText("chloroplast", tab.Occurrence(2)))

To assert on what's selected, read the selection back with tab.EvaluateTo: Eventually("window.getSelection().toString()").Should(tab.EvaluateTo("the highlighted words")).  Clear it with tab.ClearSelection.

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) SelectText(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	var positional []any
	cfg := selectTextConfig{occurrence: 1}
	for _, arg := range args {
		if opt, ok := arg.(SelectTextOption); ok {
			opt(&cfg)
		} else {
			positional = append(positional, arg)
		}
	}
	hasOpts := len(positional) != len(args)

	switch {
	case len(positional) == 0 && !hasOpts:
		// matcher form, select all of the element's text; selector supplied by Eventually
		b.guardBareMatcher("SelectText")
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectText", selector).MatcherResult()
		}).WithMessage("be selectable")
	case len(positional) == 1 && !hasOpts:
		// immediate form, select all of the element's text
		matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectText", selector).MatcherResult()
		}).WithMessage("be selectable")
		b.pollOrImmediate(positional[0], matcher)
		return nil
	case len(positional) == 1 && hasOpts:
		// matcher form, select an occurrence of substring; selector supplied by Eventually
		substring := positional[0]
		b.guardBareMatcher("SelectText")
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectOccurrence", selector, substring, cfg.occurrence).MatcherResult()
		}).WithMessage("be selectable")
	case len(positional) == 2:
		// immediate form, select an occurrence of substring
		substring := positional[1]
		matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectOccurrence", selector, substring, cfg.occurrence).MatcherResult()
		}).WithMessage("be selectable")
		b.pollOrImmediate(positional[0], matcher)
		return nil
	default:
		b.gt.Fatalf("SelectText: unsupported arguments.  Use SelectText(selector), SelectText(selector, substring), or SelectText(selector, substring, tab.Occurrence(n)) to act immediately; or SelectText() and SelectText(substring, tab.Occurrence(n)) to return a matcher.")
		return nil
	}
}

type selectTextConfig struct {
	occurrence int
}

/*
SelectTextOption configures a [Biloba.SelectText] call.  Build one with [Biloba.Occurrence].
*/
type SelectTextOption func(*selectTextConfig)

/*
Occurrence(n) tells [Biloba.SelectText] which appearance of the substring to select (1-based) when a word repeats within the element:

	tab.SelectText("#passage", "chloroplast", tab.Occurrence(2)) // selects the 2nd "chloroplast"

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) Occurrence(n int) SelectTextOption {
	return func(c *selectTextConfig) { c.occurrence = n }
}

/*
SelectRange() selects a sub-range of the text inside the first element matching selector, by character offset, across the element's text nodes.  Like SelectText it produces a genuine window.getSelection() range and dispatches a mouseup.

The offsets count characters into the element's text content (start inclusive, end exclusive):

	tab.SelectRange("#passage", 5, 12) // selects characters 5..11

When invoked with a selector, start, and end it polls by default until the element is present and visible, then selects the range - failing the spec if that never happens before the timeout (or if [start, end] is out of bounds).  Opt out with [Biloba.Immediate], or tune the wait with [Biloba.WithTimeout]/[Biloba.WithPolling]/[Biloba.WithContext].

When invoked with just start and end, tab.SelectRange(start, end) returns a Gomega matcher whose subject is the selector:

	Eventually("#passage").Should(tab.SelectRange(5, 12))

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) SelectRange(args ...any) types.GomegaMatcher {
	b.gt.Helper()
	if len(args) == 3 {
		start, end := args[1], args[2]
		matcher := gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectRange", selector, start, end).MatcherResult()
		}).WithMessage("be selectable")
		b.pollOrImmediate(args[0], matcher)
		return nil
	}
	if len(args) != 2 {
		b.gt.Fatalf("SelectRange requires either (selector, start, end) to act immediately or (start, end) to return a matcher")
		return nil
	}
	start, end := args[0], args[1]
	b.guardBareMatcher("SelectRange")
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("selectRange", selector, start, end).MatcherResult()
	}).WithMessage("be selectable")
}

/*
ClearSelection() clears any active text selection on the tab (window.getSelection().removeAllRanges()):

	tab.ClearSelection()

It is the counterpart to SelectText/SelectRange and never fails for "nothing selected".

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) ClearSelection() {
	b.gt.Helper()
	b.guardConfig("ClearSelection")
	if _, err := b.RunErr("window.getSelection().removeAllRanges()"); err != nil {
		b.gt.Fatalf("Failed to clear selection:\n%s", err.Error())
	}
}

/*
InvokeOn() takes a selector, a method name, and optional arguments.  It will find the first element matching selector and invoke method on that option, passing in any arguments provided.  That is:

	tab.InvokeOn("input.login", "scrollIntoView")
	tab.InvokeOn(".notice", "setAttribute", "data-age", "17")

are equivalent to the javascript:

	document.querySelector("input.login")["scrollIntoView"]()
	document.querySelector(".notice")["setAttribute"]("data-age", "17")

InvokeOn polls by default: it waits until an element matching selector is present, then invokes method on it.  If the method is undefined on the element, or it throws, the error is surfaced when the poll times out (under [Biloba.Immediate] it fails fast on the first attempt instead).  Anything returned by method is returned by InvokeOn with type any:

	Expect(tab.InvokeOn(".notice", "getAttribute", "data-age")).To(Equal("17"))

Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#invoking-javascript-on-and-with-selected-elements to learn more about invoking javascript on/with DOM elements
*/
func (b *Biloba) InvokeOn(selector any, methodName string, args ...any) any {
	b.gt.Helper()
	finalArgs := []any{methodName}
	finalArgs = append(finalArgs, args...)
	var result any
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("invokeOnP", sel, finalArgs...)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = r.Result
		return true, nil
	}).WithMessage(fmt.Sprintf("respond to %q", methodName))
	b.pollOrImmediate(selector, matcher)
	return result
}

/*
InvokeOnEachImmediately() invokes the passed-in method, passing in the args if any, on all elements matching selector.  It returns a []any slice containing any return values from each invocation.

All invocations receive the same arguments.

See [Biloba.InvokeOn] for more details

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#invoking-javascript-on-and-with-selected-elements to learn more about invoking javascript on/with DOM elements
*/
func (b *Biloba) InvokeOnEachImmediately(selector string, methodName string, args ...any) []any {
	b.gt.Helper()
	b.guardConfig("InvokeOnEachImmediately")
	finalArgs := []any{methodName}
	finalArgs = append(finalArgs, args...)
	r := b.runBilobaHandler("invokeOnEach", selector, finalArgs...)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to invoke \"%s\" on each:\n%s", methodName, r.Error())
		return nil
	}
	return r.ResultAnySlice()
}

/*
InvokeWith() finds the first element matching selector then invokes the passed-in function, passing in the element and any additional args provided.  It returns anything returned by the function as type any.

callableScript must be a snippet of javascript that evaluates to a callable function.  For example:

	appendLi := `(el, text) => {
		let li = document.createElement('li')
		li.innerText = text
		el.appendChild(li);
	}`
	b.InvokeWith("ul", appendLi, "Another Item") //runs on the first <ul>
	b.InvokeWithEachImmediately("ul", appendLi, "Another Item For All") //runs on all <ul>s

InvokeWith polls by default: it waits until an element matching selector is present, then invokes the function.  If the script throws, the error is surfaced when the poll times out (under [Biloba.Immediate] it fails fast on the first attempt instead).  Configure the wait with WithTimeout/WithPolling/WithContext, or opt into act-once/fail-fast with Immediate().

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#invoking-javascript-on-and-with-selected-elements to learn more about invoking javascript on/with DOM elements
*/
func (b *Biloba) InvokeWith(selector any, callableScript string, args ...any) any {
	b.gt.Helper()
	finalArgs := []any{callableScript}
	finalArgs = append(finalArgs, args...)
	var result any
	matcher := gcustom.MakeMatcher(func(sel any) (bool, error) {
		r := b.runBilobaHandler("invokeWithP", sel, finalArgs...)
		if r.Error() != nil {
			return false, r.Error()
		}
		if !r.Success {
			return false, nil
		}
		result = r.Result
		return true, nil
	}).WithMessage("be invokable")
	b.pollOrImmediate(selector, matcher)
	return result
}

/*
InvokeWithEachImmediately() finds all elements matching selector then invokes the passed-in function on each element, passing in the element and any additional args provided.  It collects the return values for each invocation and returns them as an []any slice.

See [Biloba.InvokeWith] for more details

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#invoking-javascript-on-and-with-selected-elements to learn more about invoking javascript on/with DOM elements
*/
func (b *Biloba) InvokeWithEachImmediately(selector string, callableScript string, args ...any) []any {
	b.gt.Helper()
	b.guardConfig("InvokeWithEachImmediately")
	finalArgs := []any{callableScript}
	finalArgs = append(finalArgs, args...)
	r := b.runBilobaHandler("invokeWithEach", selector, finalArgs...)
	if r.Error() != nil {
		b.gt.Fatalf("Failed to InvokeWithEachImmediately:\n%s\n\n%s", callableScript, r.Error())
		return nil
	}
	return r.ResultAnySlice()
}

// notFoundSelectorError reproduces, in Go, the "could not find DOM element matching selector: <sel>"
// error biloba.js's one() combinator raises for a missing element.  The existence-only matchers read
// through poll()-based handlers now (so the value they observed is available to Capture), and poll()
// reports a missing element as a silent retry - this keeps their fail-on-missing-element semantics
// byte-identical to the boolean handlers they replaced.
func notFoundSelectorError(selector any) error {
	encoded, err := encodeSelector(selector)
	if err != nil {
		return err
	}
	return fmt.Errorf("could not find DOM element matching selector: %s", encoded[1:])
}

// decodeTarget validates the optional trailing decode pointer the value getters accept
// (GetProperty/GetAttribute/GetValue and the Current*ForEach snapshots).  It returns the pointer - nil
// when the caller didn't ask for a decode - and false when the arguments are malformed, which is a
// hard error: more than one trailing argument, or something that isn't a non-nil pointer, can never
// become right.
func (b *Biloba) decodeTarget(method string, args []any) (any, bool) {
	b.gt.Helper()
	if len(args) == 0 {
		return nil, true
	}
	if len(args) > 1 {
		b.gt.Fatalf("%s accepts at most one trailing pointer to decode into, but got %d extra arguments", method, len(args))
		return nil, false
	}
	value := reflect.ValueOf(args[0])
	if args[0] == nil || value.Kind() != reflect.Pointer || value.IsNil() {
		b.gt.Fatalf("%s requires a non-nil pointer to decode into, got %T", method, args[0])
		return nil, false
	}
	return args[0], true
}

// decodeResult writes the value a getter just read into the caller's optional trailing pointer using
// decodeCapture - the same coercion rules as [ValueMatcher.Capture], so a JavaScript number lands in
// an *int as an int.  It runs only after the read has succeeded, and a genuine type mismatch is a hard
// error rather than something to retry (it will never come true).
func (b *Biloba) decodeResult(method string, target any, value any) {
	b.gt.Helper()
	if target == nil {
		return
	}
	if err := decodeCapture(value, target); err != nil {
		b.gt.Fatalf("%s could not decode into the pointer you provided:\n%s", method, err.Error())
	}
}

func normalizeWhitespace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func matcherOrEqual(expected any) types.GomegaMatcher {
	var matcher types.GomegaMatcher
	switch v := expected.(type) {
	case types.GomegaMatcher:
		matcher = v
	default:
		if v == nil {
			matcher = gomega.BeNil()
		} else {
			matcher = gomega.Equal(v)
		}
	}
	return matcher
}
func nilSafeSlice(expected []any) []any {
	safeExpected := make([]any, len(expected))
	for i, v := range expected {
		if v == nil {
			safeExpected[i] = gomega.BeNil()
		} else {
			safeExpected[i] = v
		}
	}
	return safeExpected
}
