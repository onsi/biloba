package biloba

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/onsi/gomega"
	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

type bilobaJSResponse struct {
	Success bool   `json:"success"`
	Err     string `json:"error"`
	Result  any    `json:"result"`
}

func (r *bilobaJSResponse) Error() error {
	if r.Err == "" {
		return nil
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
	case string:
		if x[0] == '/' {
			return "x" + x, nil
		}
		return "s" + x, nil
	default:
		return "", fmt.Errorf("invalid selector type %T", x)
	}
}

func (b *Biloba) runBilobaHandler(name string, selector any, args ...any) *bilobaJSResponse {
	b.ensureBiloba()
	result := &bilobaJSResponse{}
	encoded, err := encodeSelector(selector)
	if err != nil {
		result.Err = err.Error()
		return result
	}
	parameters := []any{encoded}
	parameters = append(parameters, args...)
	_, err = b.RunErr(b.JSFunc("_biloba."+name).Invoke(parameters...), result)
	if err != nil {
		result.Err = err.Error()
	}
	return result
}

// runBilobaHandlerAsync is runBilobaHandler for primitives that return a Promise (e.g. the
// stability-aware scrollToStablePoint): it awaits the promise before decoding the response.
func (b *Biloba) runBilobaHandlerAsync(name string, selector any, args ...any) *bilobaJSResponse {
	b.ensureBiloba()
	result := &bilobaJSResponse{}
	encoded, err := encodeSelector(selector)
	if err != nil {
		result.Err = err.Error()
		return result
	}
	parameters := []any{encoded}
	parameters = append(parameters, args...)
	_, err = b.runErr(b.JSFunc("_biloba."+name).Invoke(parameters...), true, result)
	if err != nil {
		result.Err = err.Error()
	}
	return result
}

// hasElement reports whether an element matching selector exists.  It is the internal read behind
// the Exist() matcher and tab queries; a query error reads as "absent" (false) rather than failing.
func (b *Biloba) hasElement(selector any) bool {
	return b.runBilobaHandler("exists", selector).Success
}

/*
Exist() is a Gomega matcher that passes if the selector exists.  Use it like this:

	Eventually("div.comment").Should(tab.Exist())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) Exist() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("exists", selector).MatcherResult()
	}).WithMessage("exist")
}

/*
HaveCount(expected) is a Gomega matcher that passes if the number of elements returned by selector matches expected.  expected can be an integer or Gomega matcher.

Use it like this:

	Expect("div.comment").To(tab.HaveCount(3))
	Eventually("div.comment").Should(tab.HaveCount(BeNumerically(">", 5)))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveCount(expected any) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("count", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.ResultInt()
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveCount for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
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
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isVisible", selector).MatcherResult()
	}).WithMessage("be visible")
}

/*
BeEnabled() is a Gomega matcher that passes if the first element returned by selector is not disabled.

Use it like this:

	Expect("input").To(tab.BeEnabled())
	Eventually("button").Should(tab.BeEnabled())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeEnabled() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isEnabled", selector).MatcherResult()
	}).WithMessage("be enabled")
}

/*
EachBeVisible() is a Gomega matcher that passes if every element returned by selector is visible.  It fails when no elements match.

Use it like this:

	Expect("div.comment").To(tab.EachBeVisible())
	Eventually("div.comment").Should(tab.EachBeVisible())

visibility is determined by non-zero offsetWidth and offsetHeight

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachBeVisible() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("eachIsVisible", selector).MatcherResult()
	}).WithMessage("each be visible")
}

/*
EachBeEnabled() is a Gomega matcher that passes if every element returned by selector is not disabled.  It fails when no elements match.

Use it like this:

	Expect("input").To(tab.EachBeEnabled())
	Eventually("button").Should(tab.EachBeEnabled())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachBeEnabled() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("eachIsEnabled", selector).MatcherResult()
	}).WithMessage("each be enabled")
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
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isClickable", selector).MatcherResult()
	}).WithMessage("be clickable (visible, enabled, and not obscured)")
}

/*
HaveInnerText(expected) is a Gomega matcher that passes if the first element returned by selector has innerText matching expected.  expected can be a string, or a Gomega matcher

Use it like this:

	Expect("div.comment").To(tab.HaveInnerText("hello world"))
	Expect("div.comment").To(tab.HaveInnerText(HaveSuffix("world")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DO
M
*/
func (b *Biloba) HaveInnerText(expected any) types.GomegaMatcher {
	return b.HaveProperty("innerText", expected)
}

/*
EachHaveInnerText(expected) is a Gomega matcher that passes if the []string slice of innerTexts for all matching elements returned by selector matches expected.  expected can be a []string, but you'll probably want to use a Gomega matcher

Use it like this:

	Eventually("div.comment").Should(tab.EachHaveInnerText(ContainElement("new comment")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachHaveInnerText(args ...any) types.GomegaMatcher {
	if len(args) == 0 {
		args = []any{gomega.BeEmpty()}
	}
	return b.EachHaveProperty("innerText", args...)
}

/*
HaveTextContent(expected) is a Gomega matcher that passes if the first element returned by selector has textContent matching expected.  expected can be a string, or a Gomega matcher.

Prefer HaveTextContent over [Biloba.HaveInnerText] when asserting on dynamic content: textContent is layout-independent and so does not flake in headless Chrome the way innerText can.  textContent is computed straight from the DOM tree and does not depend on layout; note that it includes the text of hidden elements and of <script>/<style> children, and does not reflect CSS text-transform - reach for HaveInnerText/[Biloba.GetInnerText] when you specifically need the rendered, visible text.

Use it like this:

	Eventually("div.comment").Should(tab.HaveTextContent("hello world"))
	Eventually("div.comment").Should(tab.HaveTextContent(ContainSubstring("world")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveTextContent(expected any) types.GomegaMatcher {
	return b.HaveProperty("textContent", expected)
}

/*
EachHaveTextContent(expected) is a Gomega matcher that passes if the []string slice of textContents for all matching elements returned by selector matches expected.  expected can be a []string, but you'll probably want to use a Gomega matcher.

Use it like this:

	Eventually("div.comment").Should(tab.EachHaveTextContent(ContainElement("new comment")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachHaveTextContent(args ...any) types.GomegaMatcher {
	if len(args) == 0 {
		args = []any{gomega.BeEmpty()}
	}
	return b.EachHaveProperty("textContent", args...)
}

/*
GetProperty(property, dest) is a Gomega capture matcher.  The selector is the matcher's actual (so it is supplied by Eventually/Expect) and the named javascript property of the first matching element is read and coerced into the pointer dest each poll:

	var side string
	Eventually("div.comment").Should(tab.GetProperty("dataset.side", &side))

The matcher fails its attempt (so Eventually keeps polling) until an element matches and the property is present.  If the read value cannot be coerced into dest the attempt also fails, so a wrong-typed destination makes Eventually time out with a clear message rather than aborting.  Dot-delimited properties are supported (e.g. "dataset.poster").

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) GetProperty(property string, dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, false, fmt.Sprintf("property %q", property), func(selector any) (any, error) {
		r := b.runBilobaHandler("getProperty", selector, property)
		return r.Result, r.Error()
	})
}

/*
GetAttribute(name, dest) is a Gomega capture matcher.  The selector is the matcher's actual and the named HTML attribute of the first matching element is read and coerced into the pointer dest each poll:

	var href string
	Eventually("a").Should(tab.GetAttribute("href", &href))

Unlike [Biloba.GetProperty], it reads the raw markup attribute (e.g. the literal href="/about") rather than the resolved DOM property (the absolute URL).  Like every capture matcher it retries until an element matches and the attribute is present, and fails (then times out) if the value cannot be coerced into dest.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties and attributes
*/
func (b *Biloba) GetAttribute(name string, dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, false, fmt.Sprintf("attribute %q", name), func(selector any) (any, error) {
		r := b.runBilobaHandler("getAttribute", selector, name)
		return r.Result, r.Error()
	})
}

/*
GetInnerText(dest) is a Gomega capture matcher that reads the innerText of the first element matching the matcher's actual selector and coerces it into the pointer dest:

	var text string
	Eventually("div.comment").Should(tab.GetInnerText(&text))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) GetInnerText(dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, false, "innerText", func(selector any) (any, error) {
		r := b.runBilobaHandler("getProperty", selector, "innerText")
		return r.Result, r.Error()
	})
}

/*
GetTextContent(dest) is a Gomega capture matcher that reads the textContent of the first element matching the matcher's actual selector and coerces it into the pointer dest:

	var text string
	Eventually("div.comment").Should(tab.GetTextContent(&text))

textContent is layout-independent (see [Biloba.HaveTextContent]); prefer it over GetInnerText for dynamic content in headless Chrome.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) GetTextContent(dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, false, "textContent", func(selector any) (any, error) {
		r := b.runBilobaHandler("getProperty", selector, "textContent")
		return r.Result, r.Error()
	})
}

/*
HaveProperty() is a Gomega matcher with two modes of operation:

When invoked with only one argument, it passes only if the first element matching selector has the requested javascript property defined on it:

	Eventually("div.comment").Should(tab.HaveProperty("dataset.poster"))

When invoked with two arguments, it only passes if the value of the specified property matches the second argument.  This expect argument can be a Gomega matcher.  Otherwise gomega.Equal is used

	Eventually("div.comment").Should(tab.HaveProperty("dataset.poster", "Jane"))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) HaveProperty(property string, expected ...any) types.GomegaMatcher {
	var data = map[string]any{}
	data["Property"] = property
	if len(expected) == 0 {
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("hasProperty", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			return r.Success, nil
		}).WithTemplate("Expected {{.Actual}} {{.To}} have property \"{{.Data.Property}}\"", data)
	} else {
		var matcher = matcherOrEqual(expected[0])
		data["Matcher"] = matcher
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("getProperty", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			data["Result"] = r.Result
			return matcher.Match(data["Result"])
		}).WithTemplate("HaveProperty \"{{.Data.Property}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
	}
}

/*
EachHaveProperty() is a Gomega matcher with two modes of operation:

When invoked with only one argument, it passes only if all elements matching selector have the requested javascript property defined on them:

	Eventually("div.comment").Should(tab.EachHaveProperty("dataset.poster"))

When invoked with more than one argument, it only passes if the slice of values representing the property collected from the elements exactly matches the subsequent expected arguments:

	Eventually("div.comment").Should(tab.EachHaveProperty("dataset.poster", "Jane", "George", "Sally"))

Alternatively, you can pass a Gomega matcher as a single expected argument after property.  Biloba will present the slice of properties to that matcher.  For example:

	Eventually("div.comment").Should(tabEach.HaveProperty("dataset.poster", ContainElement("George")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) EachHaveProperty(property string, expected ...any) types.GomegaMatcher {
	var data = map[string]any{}
	data["Property"] = property
	if len(expected) == 0 {
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("eachHasProperty", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			return r.Success, nil
		}).WithTemplate("Expected each {{.Actual}} {{.To}} each have property \"{{.Data.Property}}\"", data)
	} else {
		var matcher types.GomegaMatcher
		if x, ok := expected[0].(types.GomegaMatcher); ok && len(expected) == 1 {
			matcher = x
		} else {
			matcher = gomega.HaveExactElements(nilSafeSlice(expected)...)
		}

		data["Matcher"] = matcher
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("getPropertyForEach", selector, property)
			if r.Error() != nil {
				return false, r.Error()
			}
			data["Result"] = r.Result
			return matcher.Match(data["Result"])
		}).WithTemplate("EachHaveProperty \"{{.Data.Property}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
	}
}

/*
SetProperty(property, value) is a Gomega matcher that sets the named javascript property on the first element matching the matcher's actual selector.  The selector is supplied by Eventually/Expect, so the matcher polls until an element matches and the property is set:

	Eventually("div.comment").Should(tab.SetProperty("dataset.poster", "George"))

property must be a string (dot-delimited paths are supported); value can be any JSON-serializable type.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#properties to learn more about working with properties
*/
func (b *Biloba) SetProperty(property string, value any) types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("setProperty", selector, property, value).MatcherResult()
	}).WithMessage("be property-settable")
}

/*
GetValue(dest) is a Gomega capture matcher that reads the form/input related value of the first element matching the matcher's actual selector and coerces it into the pointer dest:

	var name string
	Eventually("input[type='text']").Should(tab.GetValue(&name))
	var checked bool
	Eventually("input[type='checkbox']").Should(tab.GetValue(&checked))

Biloba rationalizes the behavior of all input, select, and textarea elements so you don't have to fiddle with the differences: a text input/textarea yields a string, a checkbox a bool, a radio group the selected value's string, a select the selected option's value, and a multi-select a []string of selected values.  Unlike the other capture matchers GetValue succeeds as soon as the element is present (false/""/an empty slice are all valid form values); it only fails the attempt when no element matches or the value cannot be coerced into dest.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) GetValue(dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, true, "value", func(selector any) (any, error) {
		r := b.runBilobaHandler("getValue", selector)
		return r.Result, r.Error()
	})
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

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) HaveValue(expected any) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getValue", selector)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveValue for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
SetValue(value) is a Gomega matcher that sets the value on the first element matching the matcher's actual selector.  The selector is supplied by Eventually/Expect, so the matcher polls until an element is found, is visible and enabled, and its value gets set:

	Eventually("input[type='checkbox']").Should(tab.SetValue(true))

the type you provide depends on the type of input you are addressing.  See [Biloba.GetValue] for examples.  In realistic mode the set is performed with real CDP input (see [Biloba.Realistic]).

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#form-elements to learn more about working with form elements
*/
func (b *Biloba) SetValue(value any) types.GomegaMatcher {
	if b.realistic {
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.realisticSetValue(selector, value)
		}).WithMessage("be value-settable (realistically)")
	}
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("setValue", selector, value).MatcherResult()
	}).WithMessage("be value-settable")
}

/*
ValueLabel wraps a string so that SetValue targets a <select> option by its visible label (its displayed text) instead of its underlying value:

	Eventually("#model").Should(tab.SetValue(tab.ValueLabel("Sonnet"))) // selects the <option> whose text is "Sonnet"

By default SetValue matches a <select> option by its value attribute; wrap the argument in ValueLabel to match by label instead.  For a multi-select, pass a slice whose entries are ValueLabels (you may mix labels and raw values).  ValueLabel is only meaningful for <select> elements.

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
HaveClass returns a Gomega matcher to assert that the first element matching selector has the expected class.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveClass(expected string) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = gomega.ContainElement(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getProperty", selector, "classList")
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.ResultStringSlice()
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveClass for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
EachHaveClass returns a Gomega matcher to assert that every element matching selector has the expected class.  It fails when no elements match.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachHaveClass(expected string) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = gomega.HaveEach(gomega.ContainElement(expected))
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getPropertyForEach", selector, "classList")
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		if classLists, ok := r.Result.([]any); ok && len(classLists) == 0 {
			return false, nil // fails when no elements match (consistent across the Each* family)
		}
		return matcher.Match(data["Result"])
	}).WithTemplate("EachHaveClass for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
HaveText(expected) is a Gomega matcher that passes if the first element returned by selector has innerText matching expected, after whitespace normalization.

Unlike [Biloba.HaveInnerText], HaveText trims leading/trailing whitespace and collapses internal runs of whitespace down to a single space before matching.  This prevents spurious failures caused by templating whitespace.  expected can be a string, or a Gomega matcher.

Use it like this:

	Expect("div.comment").To(tab.HaveText("hello world"))
	Expect("div.comment").To(tab.HaveText(HaveSuffix("world")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveText(expected any) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getProperty", selector, "innerText")
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = normalizeWhitespace(r.ResultString())
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveText for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
HaveAttribute() is a Gomega matcher with two modes of operation that matches against an element's HTML attribute (via getAttribute) - distinct from [Biloba.HaveProperty], which matches against a javascript property.

When invoked with only the attribute name, it passes if the first element matching selector has the requested attribute:

	Eventually("a").Should(tab.HaveAttribute("href"))

When invoked with a name and an expected value, it only passes if the value of the attribute matches expected.  expected can be a string or a Gomega matcher:

	Eventually("a").Should(tab.HaveAttribute("href", "/about"))
	Eventually("a").Should(tab.HaveAttribute("href", HaveSuffix("about")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveAttribute(name string, expected ...any) types.GomegaMatcher {
	var data = map[string]any{}
	data["Name"] = name
	if len(expected) == 0 {
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("hasAttribute", selector, name)
			if r.Error() != nil {
				return false, r.Error()
			}
			return r.Success, nil
		}).WithTemplate("Expected {{.Actual}} {{.To}} have attribute \"{{.Data.Name}}\"", data)
	}
	var matcher = matcherOrEqual(expected[0])
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getAttribute", selector, name)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveAttribute \"{{.Data.Name}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
EachHaveAttribute() is a Gomega matcher with two modes of operation, mirroring [Biloba.EachHaveProperty] for HTML attributes (via getAttribute).  Like the rest of the Each* family it fails when no elements match.

When invoked with only the attribute name, it passes if every element matching selector has the requested attribute:

	Eventually("a").Should(tab.EachHaveAttribute("href"))

When invoked with more than one argument, it only passes if the slice of attribute values collected from the elements exactly matches the subsequent expected arguments:

	Eventually("a").Should(tab.EachHaveAttribute("data-id", "1", "2", "3"))

Alternatively, you can pass a single Gomega matcher as the expected argument after name; Biloba will present the slice of attribute values to that matcher:

	Eventually("a").Should(tab.EachHaveAttribute("href", ContainElement("/about")))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) EachHaveAttribute(name string, expected ...any) types.GomegaMatcher {
	var data = map[string]any{}
	data["Name"] = name
	if len(expected) == 0 {
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			r := b.runBilobaHandler("eachHasAttribute", selector, name)
			if r.Error() != nil {
				return false, r.Error()
			}
			return r.Success, nil
		}).WithTemplate("Expected each {{.Actual}} {{.To}} each have attribute \"{{.Data.Name}}\"", data)
	}
	var matcher types.GomegaMatcher
	if x, ok := expected[0].(types.GomegaMatcher); ok && len(expected) == 1 {
		matcher = x
	} else {
		matcher = gomega.HaveExactElements(nilSafeSlice(expected)...)
	}
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getAttributeForEach", selector, name)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		return matcher.Match(data["Result"])
	}).WithTemplate("EachHaveAttribute \"{{.Data.Name}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
BeChecked() is a Gomega matcher that passes if the first element matching selector (a checkbox or radio button) is checked.  It is sugar for HaveProperty("checked", true).

Use it like this:

	Expect("input[type='checkbox']").To(tab.BeChecked())
	Eventually("input[type='radio']").Should(tab.BeChecked())

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) BeChecked() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getProperty", selector, "checked")
		if r.Error() != nil {
			return false, r.Error()
		}
		return r.ResultBool(), nil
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
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("isFocused", selector).MatcherResult()
	}).WithMessage("be focused")
}

/*
HaveComputedStyle(property, expected) is a Gomega matcher that passes if the computed CSS style (via getComputedStyle) of the named property on the first element matching selector matches expected.  expected can be a string or a Gomega matcher.

Use it like this:

	Expect("div.notice").To(tab.HaveComputedStyle("display", "none"))
	Eventually("div.notice").Should(tab.HaveComputedStyle("color", "rgb(255, 0, 0)"))

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) HaveComputedStyle(property string, expected any) types.GomegaMatcher {
	var data = map[string]any{}
	data["Property"] = property
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("getComputedStyle", selector, property)
		if r.Error() != nil {
			return false, r.Error()
		}
		data["Result"] = r.Result
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveComputedStyle \"{{.Data.Property}}\" for {{.Actual}}:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

/*
Click() returns a Gomega matcher that clicks the first element matching the matcher's actual selector.  The selector is supplied by Eventually/Expect, so the matcher polls until an element is clickable (exists, is visible, and is enabled):

	Eventually("#submit").Should(tab.Click())

It accepts [PointerOption]s to target an offset and/or hold keyboard modifiers:

	Eventually("#canvas").Should(tab.Click(b.At(30, 40), b.Shift()))

With no options the click dispatches the maximally-faithful native element.click().  Passing any option instead dispatches synthetic mousedown/mouseup/click MouseEvents carrying the coordinates and modifier flags (realistic mode always uses real CDP input) - a deliberate fidelity-for-control tradeoff.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
*/
func (b *Biloba) Click(args ...any) types.GomegaMatcher {
	return b.pointerInteraction("click", "be clickable", args, b.performClick)
}

/*
DblClick() returns a Gomega matcher that double-clicks the first element matching the matcher's actual selector once it is visible and enabled:

	Eventually("#row").Should(tab.DblClick())

Fast mode fires two click events plus a dblclick event; realistic mode dispatches a real double mouse click.  Like Click, it accepts [PointerOption]s (b.At/b.Shift/...).

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) DblClick(args ...any) types.GomegaMatcher {
	return b.pointerInteraction("double-click", "be double-clickable", args, b.performDblClick)
}

/*
RightClick() returns a Gomega matcher that right-clicks (context-clicks) the first element matching the matcher's actual selector once it is visible and enabled:

	Eventually("#row").Should(tab.RightClick())

Fast mode dispatches mousedown/mouseup/contextmenu events; realistic mode dispatches a real right-button mouse click.  Like Click, it accepts [PointerOption]s (b.At/b.Shift/...).

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) RightClick(args ...any) types.GomegaMatcher {
	return b.pointerInteraction("right-click", "be right-clickable", args, b.performRightClick)
}

/*
MiddleClick() returns a Gomega matcher that middle-clicks (auxiliary-clicks) the first element matching the matcher's actual selector once it is visible and enabled:

	Eventually("#row").Should(tab.MiddleClick())

Fast mode dispatches mousedown/mouseup/auxclick events; realistic mode dispatches a real middle-button mouse click.  Like Click, it accepts [PointerOption]s (b.At/b.Shift/...).

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) MiddleClick(args ...any) types.GomegaMatcher {
	return b.pointerInteraction("middle-click", "be middle-clickable", args, b.performMiddleClick)
}

/*
Tap() returns a Gomega matcher that taps (touches) the first element matching the matcher's actual selector once it is visible and enabled:

	Eventually("#row").Should(tab.Tap())

Fast mode dispatches synthetic touch and pointer events plus a click; realistic mode dispatches a real CDP touch.  It accepts a b.At(x, y) [PointerOption] to tap at an offset; keyboard modifiers don't apply to touch and are ignored.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Tap(args ...any) types.GomegaMatcher {
	return b.pointerInteraction("tap", "be tappable", args, b.performTap)
}

/*
DragTo(target) returns a Gomega matcher whose subject (the matcher's actual) is the drag source.  It drags the source's center onto the target selector's center with a pointer-based drag sequence (pointerdown/pointermove/pointerup plus the matching mouse events; realistic mode dispatches the drag with real CDP mouse input).  The matcher polls until both source and target are present and the drag can be performed, folding the wait into the action so you don't have to assert both endpoints exist first:

	Eventually("#card").Should(tab.DragTo("#column"))

It is meant for pointer-based drag-and-drop libraries (@dnd-kit and the like); it does NOT drive native HTML5 draggable - for that, drop to chromedp via tab.Context.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) DragTo(target any) types.GomegaMatcher {
	return gcustom.MakeMatcher(func(source any) (bool, error) {
		return b.performDrag(source, target)
	}).WithMessage("be draggable to the target")
}

// performDrag is the fast/realistic fork behind the DragTo matcher.
func (b *Biloba) performDrag(source, target any) (bool, error) {
	if b.realistic {
		return b.realisticDragTo(source, target)
	}
	encodedTarget, err := encodeSelector(target)
	if err != nil {
		return false, err
	}
	return b.runBilobaHandler("dragTo", source, encodedTarget).MatcherResult()
}

/*
ScrollWheel(deltaX, deltaY) returns a Gomega matcher that scrolls the mouse wheel over the first element matching the matcher's actual selector:

	Eventually("#scroll-box").Should(tab.ScrollWheel(0, 200)) // scrolls down 200px (positive deltaY is down, positive deltaX is right)

Fast mode dispatches a wheel event at the element's center and scrolls the nearest scrollable ancestor; realistic mode dispatches a real CDP wheel event that scrolls via genuine trusted input.  The matcher polls until an element is present to scroll.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) ScrollWheel(deltaX, deltaY float64) types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.performScrollWheel(selector, deltaX, deltaY)
	}).WithMessage("be scrollable with the mouse wheel")
}

// performScrollWheel is the fast/realistic fork behind the ScrollWheel matcher.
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
Focus() returns a Gomega matcher that focuses the first element matching the matcher's actual selector.  The matcher polls until an element is found, visible, and enabled:

	Eventually("input.search").Should(tab.Focus())

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Focus() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("focus", selector).MatcherResult()
	}).WithMessage("be focusable")
}

/*
Blur() returns a Gomega matcher that blurs (removes focus from) the first element matching the matcher's actual selector.

This is useful when you want to explicitly trigger a blur handler - for example an input that commits its value or validates onBlur.  Note that [Biloba.SetValue] does not blur text inputs, so reach for Blur() when you need that behavior:

	Eventually("input.name").Should(tab.SetValue("New Name"))
	Eventually("input.name").Should(tab.Blur()) // fires the onBlur commit handler

Note that a blur event only fires if the element is actually focused; [Biloba.SetValue] leaves the text input it sets focused, so the example above works.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Blur() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("blur", selector).MatcherResult()
	}).WithMessage("be blurrable")
}

/*
Hover() returns a Gomega matcher that dispatches the pointer/mouse events associated with hovering (pointerover, mouseover, pointerenter, mouseenter, mousemove) at the first element matching the matcher's actual selector:

	Eventually(".menu").Should(tab.Hover())

Like all of Biloba's interactions this is a pragmatic simulation, not a real pointer: it fires synthetic events synchronously and atomically in the browser.  That means it triggers JavaScript hover handlers (e.g. a menu that opens on mouseenter) but does not activate CSS :hover styling - for that, use realistic mode (see [Biloba.Realistic]) or drop down to chromedp's input domain.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Hover(args ...any) types.GomegaMatcher {
	return b.pointerInteraction("hover", "be hoverable", args, b.performHover)
}

/*
ScrollIntoView() returns a Gomega matcher that scrolls the first element matching the matcher's actual selector into view (via the element's scrollIntoView()).  The matcher polls until an element is present to scroll to:

	Eventually("#footer").Should(tab.ScrollIntoView())

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) ScrollIntoView() types.GomegaMatcher {
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.runBilobaHandler("scrollIntoView", selector).MatcherResult()
	}).WithMessage("be scrollable into view")
}

/*
SelectText() returns a Gomega matcher that selects text inside the first element matching the matcher's actual selector - the equivalent of dragging the cursor across it - producing a genuine window.getSelection() range, then dispatches a mouseup so selection-driven UIs (a "highlight → menu" toolbar, an annotation layer) react.

With no arguments it selects all of the element's text:

	Eventually("#passage").Should(tab.SelectText())

To select just a substring of the element's text - useful for text-anchoring UIs where a word repeats - pass the substring, and optionally a [Biloba.Occurrence] to pick which appearance (1-based, defaults to the first):

	Eventually("#passage").Should(tab.SelectText("chloroplast"))                   // selects the 1st "chloroplast"
	Eventually("#passage").Should(tab.SelectText("chloroplast", tab.Occurrence(2))) // selects the 2nd "chloroplast"

To assert on what's selected, read the selection back with tab.EvaluateTo: Eventually("window.getSelection().toString()").Should(tab.EvaluateTo("the highlighted words")).  Clear it with tab.ClearSelection.

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) SelectText(args ...any) types.GomegaMatcher {
	var positional []any
	cfg := selectTextConfig{occurrence: 1}
	for _, arg := range args {
		if opt, ok := arg.(SelectTextOption); ok {
			opt(&cfg)
		} else {
			positional = append(positional, arg)
		}
	}

	switch len(positional) {
	case 0:
		// select all of the element's text; selector supplied by Eventually/Expect
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectText", selector).MatcherResult()
		}).WithMessage("be selectable")
	case 1:
		// select an occurrence of substring; selector supplied by Eventually/Expect
		substring := positional[0]
		return gcustom.MakeMatcher(func(selector any) (bool, error) {
			return b.runBilobaHandler("selectOccurrence", selector, substring, cfg.occurrence).MatcherResult()
		}).WithMessage("be selectable")
	default:
		return failingMatcher("SelectText accepts at most one substring (optionally with tab.Occurrence(n))")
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

	Eventually("#passage").Should(tab.SelectText("chloroplast", tab.Occurrence(2))) // selects the 2nd "chloroplast"

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) Occurrence(n int) SelectTextOption {
	return func(c *selectTextConfig) { c.occurrence = n }
}

/*
SelectRange(start, end) returns a Gomega matcher that selects a sub-range of the text inside the first element matching the matcher's actual selector, by character offset, across the element's text nodes.  Like SelectText it produces a genuine window.getSelection() range and dispatches a mouseup.

The offsets count characters into the element's text content (start inclusive, end exclusive):

	Eventually("#passage").Should(tab.SelectRange(5, 12)) // selects characters 5..11

The matcher polls until an element is present; it fails the attempt if the element is hidden or [start, end] is out of bounds.

Read https://onsi.github.io/biloba/#selecting-text to learn more about selecting text
*/
func (b *Biloba) SelectRange(start, end int) types.GomegaMatcher {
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
	if _, err := b.RunErr("window.getSelection().removeAllRanges()"); err != nil {
		b.gt.Fatalf("Failed to clear selection:\n%s", err.Error())
	}
}

/*
InvokeOn(methodName, args...) is a Gomega matcher that finds the first element matching the matcher's actual selector and invokes methodName on it.  The selector is supplied by Eventually/Expect.

By firm convention the LAST element of args is the capture pointer (the destination for the method's return value); pass nil to discard the return value.  Everything before it is passed to the method as invocation arguments:

	var rect map[string]any
	Eventually("input.login").Should(tab.InvokeOn("getBoundingClientRect", &rect))
	Eventually(".notice").Should(tab.InvokeOn("setAttribute", "data-age", "17", nil)) // 2 method args, discard the return value

These are equivalent to the javascript:

	document.querySelector("input.login")["getBoundingClientRect"]()
	document.querySelector(".notice")["setAttribute"]("data-age", "17")

The matcher polls until an element matches and the method is defined on it; the captured value is coerced into the capture pointer via the same rules as the Get* capture matchers.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#invoking-javascript-on-and-with-selected-elements to learn more about invoking javascript on/with DOM elements
*/
func (b *Biloba) InvokeOn(methodName string, args ...any) types.GomegaMatcher {
	if len(args) == 0 {
		return failingMatcher("InvokeOn requires a trailing capture pointer or nil")
	}
	dest := args[len(args)-1]
	if err := validateCaptureDest(dest); err != nil {
		return failingMatcher("InvokeOn: %s", err.Error())
	}
	finalArgs := append([]any{methodName}, args[:len(args)-1]...)
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("invokeOn", selector, finalArgs...)
		if r.Error() != nil {
			return false, r.Error()
		}
		if err := assignCaptured(dest, r.Result); err != nil {
			return false, err
		}
		return true, nil
	}).WithMessage(fmt.Sprintf("have %q invoked on it", methodName))
}

/*
InvokeWith(callableScript, args...) is a Gomega matcher that finds the first element matching the matcher's actual selector then invokes the passed-in function, passing in the element and any additional invocation args.  The selector is supplied by Eventually/Expect.

callableScript must be a snippet of javascript that evaluates to a callable function.  As with [Biloba.InvokeOn], the LAST element of args is the capture pointer (pass nil to discard the return value); everything before it is passed to the function after the element:

	var n int
	Eventually("ul").Should(tab.InvokeWith("el => el.children.length", &n))
	Eventually("ul").Should(tab.InvokeWith("(el, t) => el.append(t)", "hi", nil)) // 1 function arg, discard the return value

The matcher polls until an element matches; the captured value is coerced into the capture pointer via the same rules as the Get* capture matchers.

Read https://onsi.github.io/biloba/#working-with-the-dom to learn more about selectors and handling the DOM
Read https://onsi.github.io/biloba/#invoking-javascript-on-and-with-selected-elements to learn more about invoking javascript on/with DOM elements
*/
func (b *Biloba) InvokeWith(callableScript string, args ...any) types.GomegaMatcher {
	if len(args) == 0 {
		return failingMatcher("InvokeWith requires a trailing capture pointer or nil")
	}
	dest := args[len(args)-1]
	if err := validateCaptureDest(dest); err != nil {
		return failingMatcher("InvokeWith: %s", err.Error())
	}
	finalArgs := append([]any{callableScript}, args[:len(args)-1]...)
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		r := b.runBilobaHandler("invokeWith", selector, finalArgs...)
		if r.Error() != nil {
			return false, r.Error()
		}
		if err := assignCaptured(dest, r.Result); err != nil {
			return false, err
		}
		return true, nil
	}).WithMessage("have the script invoked on it")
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
