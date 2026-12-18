package biloba_test

import (
	"fmt"
	"strconv"
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("DOM manipulators and matchers", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
	})

	Describe("exist", func() {
		It("does not match when the dom element does not exist", func() {
			Ω("#non-existing").ShouldNot(b.Exist())
		})

		It("does not match when the dom element exists", func() {
			Ω("#hello").Should(b.Exist())
			Ω("#hidden-parent").Should(b.Exist())
		})

		It("matches eventually if a dom element pops into existence", func() {
			Consistently("#say-when").ShouldNot(b.Exist())
			b.Run("bilobaSaysWhen()")
			Eventually("#say-when").Should(b.Exist())
		})

		It("errors if the selector is malformed", func() {
			match, err := b.Exist().Match(b.XPath("//[blarg]"))
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("'//[blarg]' is not a valid XPath expression")))
		})
	})

	Describe("an empty selector", func() {
		It("is refused by any method rather than panicking", func() {
			b.WithTimeout(time.Millisecond * 60).Click("")
			ExpectFailures(ContainSubstring("invalid selector: an empty string selects nothing"))
		})
	})

	Describe("a selector that can never work", func() {
		// Each bad selector is refused at once wherever it appears - the selector a method runs against, a
		// secondary one, or one nested in a locator - whether or not the selectors resolved before it match.
		// Most uses below pair it with a subject that matches nothing, which is the case that used to report
		// the missing subject and retry until the deadline.
		bad := []struct {
			name     string
			selector func() any
			message  string
		}{
			{"a malformed pseudo-element name", func() any { return b.ByCSS("#hello").PseudoElement("before") }, `PseudoElement requires a name starting with "::", got "before"`},
			{"an empty attribute name", func() any { return b.ByCSS("#hello").HavingAttribute("") }, "HavingAttribute requires an attribute name"},
			{"an empty CSS string", func() any { return "" }, "an empty string selects nothing"},
			{"a malformed CSS selector", func() any { return "#hello[" }, "is not a valid selector"},
			{"a malformed XPath", func() any { return b.XPath("//[blarg]") }, "is not a valid XPath expression"},
			{"a pseudo-element", func() any { return b.ByCSS("#hello").PseudoElement("::before") }, "::before is a pseudo-element"},
			{"a pseudo-element behind a Within scope that matches nothing", func() any {
				return b.ByCSS("p").Within("#nope").Containing(b.ByCSS("#hello").PseudoElement("::after"))
			}, "::after is a pseudo-element"},
		}
		uses := []struct {
			name string
			use  func(slow *biloba.Biloba, selector any)
		}{
			{"Click", func(slow *biloba.Biloba, s any) { slow.Click(s) }},
			{"a realistic Click", func(slow *biloba.Biloba, s any) { slow.Realistic().Click(s) }},
			{"BeAbove's target", func(_ *biloba.Biloba, s any) { NewWithT(gt).Eventually("#nope", 10*time.Second).Should(b.BeAbove(s)) }},
			{"BeAbove's target, negated", func(_ *biloba.Biloba, s any) {
				NewWithT(gt).Eventually("#nope", 10*time.Second).ShouldNot(b.BeAbove(s))
			}},
			{"BePrecededBy's target", func(_ *biloba.Biloba, s any) {
				NewWithT(gt).Eventually("#nope", 10*time.Second).Should(b.BePrecededBy(s))
			}},
			{"a drag target", func(slow *biloba.Biloba, s any) { slow.DragTo("#nope", s) }},
			{"a realistic drag target", func(slow *biloba.Biloba, s any) { slow.Realistic().DragTo("#nope", s) }},
			{"a scroll container", func(slow *biloba.Biloba, s any) { slow.ScrollIntoView("#nope", b.WithinScroller(s)) }},
			{"an offset container", func(slow *biloba.Biloba, s any) { slow.GetOffsetTopWithin("#nope", s) }},
			{"a later GetBoundingBoxes slot", func(slow *biloba.Biloba, s any) { slow.GetBoundingBoxes("#nope", s) }},
			{"an upload", func(slow *biloba.Biloba, s any) { slow.SetUpload(s, "./fixtures/upload-sample.txt") }},
		}
		for _, bad := range bad {
			for _, use := range uses {
				It(fmt.Sprintf("refuses %s as %s without waiting", bad.name, use.name), func() {
					start := time.Now()
					use.use(b.WithTimeout(10*time.Second), bad.selector())
					ExpectFailures(SatisfyAll(ContainSubstring("Told to stop trying"), ContainSubstring(bad.message)))
					Ω(time.Since(start)).Should(BeNumerically("<", 3*time.Second))
				})
			}
		}
	})

	Describe("counting elements", func() {
		It("count returns the number of elements", func() {
			Ω(b.Count("#non-existing")).Should(Equal(0))
			Ω(b.Count("#hello")).Should(Equal(1))
			Ω(b.Count(b.XPath("div").WithID("hidden-parent").Descendant())).Should(Equal(4))
			Ω(b.Count("input[type='radio']")).Should(Equal(10))
		})

		It("HaveCount does the same, as a matcher", func() {
			Ω("#non-existing").Should(b.HaveCount(0))
			Ω("#hello").Should(b.HaveCount(1))
			Ω(b.XPath("div").WithID("hidden-parent").Descendant()).Should(b.HaveCount(4))
			Ω("input[type='radio']").Should(b.HaveCount(10))

			matcher := b.HaveCount(BeNumerically("<", 8))
			match, err := matcher.Match("input[type='radio']")
			Ω(match).Should(BeFalse())
			Ω(err).Should(BeNil())
			Ω(matcher.FailureMessage("input[type='radio']")).Should(Equal("HaveCount for input[type='radio']:\nExpected\n    <int>: 10\nto be <\n    <int>: 8"))
		})
	})

	Describe("HasElement()", func() {
		It("return true when the element exists", func() {
			Ω(b.HasElement("#hello")).Should(BeTrue())
			Ω(b.HasElement(b.XPath().WithID("hello"))).Should(BeTrue())
		})

		It("returns true when the element is hidden", func() {
			Ω(b.HasElement("#hidden-parent")).Should(BeTrue())
		})

		It("returns false when the element does not exist", func() {
			Ω(b.HasElement("#non-existing")).Should(BeFalse())
		})

		It("errors when the selector is malformed", func() {
			b.HasElement(b.XPath("//[blarg]"))
			ExpectFailures(ContainSubstring("'//[blarg]' is not a valid XPath expression"))
		})
	})

	Describe("BeVisible", func() {
		It("matches when the element is visible", func() {
			Ω("#hello").Should(b.BeVisible())
		})

		It("does not match when the element is hidden", func() {
			Ω("#hidden-parent").ShouldNot(b.BeVisible())
		})

		It("does not match when a child element is hidden", func() {
			Ω("#hidden-child").ShouldNot(b.BeVisible())
			Ω("#fixed-hidden-child").ShouldNot(b.BeVisible())
			Ω("#hidden-button").ShouldNot(b.BeVisible())
		})

		It("errors when the element does not exist", func() {
			match, err := b.BeVisible().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("BeEnabled", func() {
		It("matches when the element is enabled", func() {
			Ω("#increment").Should(b.BeEnabled())
		})

		It("matches when the element is enabled even if it is hidden", func() {
			Ω("#hidden-button").ShouldNot(b.BeVisible())
			Ω("#hidden-button").Should(b.BeEnabled())
		})

		It("does not match when the element is disabled", func() {
			Ω("#decrement").ShouldNot(b.BeEnabled())
		})

		It("errors when the element does not exist", func() {
			match, err := b.BeEnabled().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("EachBeVisible", func() {
		It("matches when every element is visible", func() {
			Ω(".each-vis:not(.hidden)").Should(b.EachBeVisible())
		})

		It("does not match when any element is hidden", func() {
			Ω(".each-vis").ShouldNot(b.EachBeVisible())
		})

		It("fails (does not pass vacuously) when no elements match the selector", func() {
			m := b.EachBeVisible()
			Ω(".non-existing").ShouldNot(m)
			Ω(m.FailureMessage(".non-existing")).Should(ContainSubstring("Expected at least one element to match .non-existing, but none did"))
		})

		It("fails the spec via the immediate-failure path of a captured failure", func() {
			match, err := b.EachBeVisible().Match(".each-vis")
			Ω(match).Should(BeFalse())
			Ω(err).Should(BeNil())
			Ω(b.EachBeVisible().FailureMessage(".each-vis")).Should(ContainSubstring("each be visible"))
		})
	})

	Describe("EachBeEnabled", func() {
		It("matches when every element is enabled", func() {
			Ω(".each-en:not([disabled])").Should(b.EachBeEnabled())
		})

		It("does not match when any element is disabled", func() {
			Ω(".each-en").ShouldNot(b.EachBeEnabled())
		})

		It("matches enabled elements even when some are hidden", func() {
			Ω(".each-vis").Should(b.EachBeEnabled())
		})

		It("fails (does not pass vacuously) when no elements match the selector", func() {
			m := b.EachBeEnabled()
			Ω(".non-existing").ShouldNot(m)
			Ω(m.FailureMessage(".non-existing")).Should(ContainSubstring("Expected at least one element to match .non-existing, but none did"))
		})
	})

	Describe("EachHaveClass", func() {
		It("matches when every element has the class", func() {
			Ω(".each-vis").Should(b.EachHaveClass("tagged"))
			Ω(".each-vis").Should(b.EachHaveClass("each-vis"))
		})

		It("does not match when any element lacks the class", func() {
			Ω("#each-group > *").ShouldNot(b.EachHaveClass("tagged"))
		})

		It("fails (does not pass vacuously) when no elements match the selector", func() {
			m := b.EachHaveClass("tagged")
			Ω(".non-existing").ShouldNot(m)
			Ω(m.FailureMessage(".non-existing")).Should(ContainSubstring("Expected at least one element to match .non-existing, but none did"))
		})
	})

	Describe("GetInnerText", func() {
		It("returns the InnerText of the element", func() {
			Ω(b.GetInnerText("#hello")).Should(Equal("Hello Biloba!"))
			Ω(b.GetInnerText("#hidden-child")).Should(Equal("Can't see me!"))
			Ω(b.GetInnerText("#list")).Should(Equal("First Things\nSecond Things\nThird Things"))
		})

		It("times out (poll-by-default) if the element never exists", func() {
			b.WithTimeout(time.Millisecond * 60).GetInnerText("#non-existing")
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("fails fast under Immediate() if the element does not exist", func() {
			Ω(b.Immediate().GetInnerText("#non-existing")).Should(Equal(""))
			ExpectFailures(ContainSubstring("have property \"innerText\""))
		})
	})

	Describe("CurrentInnerTextForEach", func() {
		It("returns the InnerText of the element", func() {
			Ω(b.CurrentInnerTextForEach(b.XPath().WithID("party").Descendant("optgroup").WithAttr("label", "Heros").Descendant("option"))).Should(HaveExactElements("Luke", "Leia", "Han", "Obi-Wan"))

			Ω(b.CurrentInnerTextForEach("#list li")).Should(HaveExactElements("First Things", "Second Things", "Third Things"))
		})

		It("returns an empty slice if no elements exist", func() {
			Ω(b.CurrentInnerTextForEach(".non-existing")).Should(BeEmpty())
		})
	})

	Describe("HaveInnerText", func() {
		It("matches if the element in question has the specified inner text", func() {
			Ω("#hello").Should(b.HaveInnerText("Hello Biloba!"))
			Ω("#hidden-child").Should(b.HaveInnerText("Can't see me!"))
			Ω("#hello").ShouldNot(b.HaveInnerText("nope"))
		})

		It("works with matchers", func() {
			Ω("#list").Should(b.HaveInnerText(ContainSubstring("Second Things")))
		})

		It("has a reasonable failure message", func() {
			matcher := b.HaveInnerText("Hello")
			match, err := matcher.Match("#hello")
			Ω(match).Should(BeFalse())
			Ω(err).ShouldNot(HaveOccurred())
			Ω(matcher.FailureMessage("#hello")).Should(Equal("HaveProperty \"innerText\" for #hello:\nExpected\n    <string>: Hello Biloba!\nto equal\n    <string>: Hello"))
			Ω(matcher.NegatedFailureMessage("#hello")).Should(Equal("HaveProperty \"innerText\" for #hello:\nExpected\n    <string>: Hello Biloba!\nnot to equal\n    <string>: Hello"))

			nestedMatcher := b.HaveInnerText(ContainSubstring("Fourth Things"))
			match, err = nestedMatcher.Match("#list")
			Ω(match).Should(BeFalse())
			Ω(err).ShouldNot(HaveOccurred())
			Ω(nestedMatcher.FailureMessage("#list")).Should(Equal("HaveProperty \"innerText\" for #list:\nExpected\n    <string>: First Things\n    Second Things\n    Third Things\nto contain substring\n    <string>: Fourth Things"))
		})

		It("errors if the element does not exist", func() {
			match, err := b.HaveInnerText("").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("EachHaveInnerText", func() {
		It("matches if the elements in question have the specified inner text", func() {
			Ω(b.XPath().WithID("party").Descendant("optgroup").WithAttr("label", "Heros").Descendant("option")).Should(b.EachHaveInnerText("Luke", "Leia", "Han", "Obi-Wan"))

			Ω("#list li").Should(b.EachHaveInnerText(ConsistOf("Second Things", "First Things", "Third Things")))
			Ω("#list li").Should(b.EachHaveInnerText(ContainElement("Second Things")))
		})

		It("hands the sub-matcher a []string, so Equal([]string{...}) and HaveExactElements pin order and length the way they look like they do", func() {
			// this used to be impossible: the sub-matcher saw the raw []any Chrome returns, so
			// Equal([]string{...}) could never match despite looking exactly right
			Ω("#list li").Should(b.EachHaveInnerText(Equal([]string{"First Things", "Second Things", "Third Things"})))
			Ω("#list li").Should(b.EachHaveInnerText(HaveExactElements("First Things", "Second Things", "Third Things")))
		})

		It("captures into a []string target, and into a *[]any target via the JSON decode path", func() {
			var texts []string
			Ω("#list li").Should(b.EachHaveInnerText(Equal([]string{"First Things", "Second Things", "Third Things"})).Capture(&texts))
			Ω(texts).Should(Equal([]string{"First Things", "Second Things", "Third Things"}))

			var anyTexts []any
			Ω("#list li").Should(b.EachHaveInnerText(HaveLen(3)).Capture(&anyTexts))
			Ω(anyTexts).Should(HaveExactElements("First Things", "Second Things", "Third Things"))
		})

		It("names itself in failure output, not the generic EachHaveProperty", func() {
			m := b.EachHaveInnerText(Equal([]string{"nope"}))
			Ω("#list li").ShouldNot(m)
			Ω(m.FailureMessage("#list li")).Should(ContainSubstring("EachHaveInnerText for #list li:"))
			Ω(m.FailureMessage("#list li")).ShouldNot(ContainSubstring("EachHaveProperty"))
		})

		It("fails (does not pass vacuously) when no elements match the selector", func() {
			m := b.EachHaveInnerText("anything")
			Ω("#non-existing").ShouldNot(m)
			Ω(m.FailureMessage("#non-existing")).Should(ContainSubstring("Expected at least one element to match #non-existing, but none did"))
			// to assert that nothing matches, use HaveCount(0) instead
			Ω("#non-existing").Should(b.HaveCount(0))
		})
	})

	Describe("GetTextContent", func() {
		It("returns the textContent of the element - including hidden content", func() {
			Ω(b.GetTextContent("#hello")).Should(Equal("Hello Biloba!"))
			// textContent reads straight from the DOM tree, so it sees hidden elements just the same
			Ω(b.GetTextContent("#hidden-child")).Should(Equal("Can't see me!"))
			// unlike innerText, textContent does not collapse block layout into newlines - it returns
			// the raw template whitespace, so #list comes back with each <li> on its own indented line
			Ω(b.GetTextContent("#list")).Should(ContainSubstring("First Things"))
			Ω(b.GetTextContent("#list")).Should(ContainSubstring("Second Things"))
			Ω(b.GetTextContent("#list")).Should(ContainSubstring("Third Things"))
		})

		It("times out (poll-by-default) if the element never exists", func() {
			b.WithTimeout(time.Millisecond * 60).GetTextContent("#non-existing")
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("fails fast under Immediate() if the element does not exist", func() {
			Ω(b.Immediate().GetTextContent("#non-existing")).Should(Equal(""))
			ExpectFailures(ContainSubstring("have property \"textContent\""))
		})
	})

	Describe("CurrentTextContentForEach", func() {
		It("returns the textContent of each element", func() {
			Ω(b.CurrentTextContentForEach(b.XPath().WithID("party").Descendant("optgroup").WithAttr("label", "Heros").Descendant("option"))).Should(HaveExactElements("Luke", "Leia", "Han", "Obi-Wan"))

			Ω(b.CurrentTextContentForEach("#list li")).Should(HaveExactElements("First Things", "Second Things", "Third Things"))
		})

		It("returns an empty slice if no elements exist", func() {
			Ω(b.CurrentTextContentForEach(".non-existing")).Should(BeEmpty())
		})
	})

	Describe("HaveTextContent", func() {
		It("matches if the element in question has the specified text content", func() {
			Ω("#hello").Should(b.HaveTextContent("Hello Biloba!"))
			Ω("#hidden-child").Should(b.HaveTextContent("Can't see me!"))
			Ω("#hello").ShouldNot(b.HaveTextContent("nope"))
		})

		It("works with matchers", func() {
			Ω("#list").Should(b.HaveTextContent(ContainSubstring("Second Things")))
		})

		It("errors if the element does not exist", func() {
			match, err := b.HaveTextContent("").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("EachHaveTextContent", func() {
		It("matches if the elements in question have the specified text content", func() {
			Ω(b.XPath().WithID("party").Descendant("optgroup").WithAttr("label", "Heros").Descendant("option")).Should(b.EachHaveTextContent("Luke", "Leia", "Han", "Obi-Wan"))

			Ω("#list li").Should(b.EachHaveTextContent(ConsistOf("Second Things", "First Things", "Third Things")))
			Ω("#list li").Should(b.EachHaveTextContent(ContainElement("Second Things")))
		})

		It("hands the sub-matcher a []string, so Equal([]string{...}) and HaveExactElements pin order and length the way they look like they do", func() {
			// this used to be impossible: the sub-matcher saw the raw []any Chrome returns, so
			// Equal([]string{...}) could never match despite looking exactly right
			Ω("#list li").Should(b.EachHaveTextContent(Equal([]string{"First Things", "Second Things", "Third Things"})))
			Ω("#list li").Should(b.EachHaveTextContent(HaveExactElements("First Things", "Second Things", "Third Things")))
		})

		It("captures into a []string target, and into a *[]any target via the JSON decode path", func() {
			var texts []string
			Ω("#list li").Should(b.EachHaveTextContent(Equal([]string{"First Things", "Second Things", "Third Things"})).Capture(&texts))
			Ω(texts).Should(Equal([]string{"First Things", "Second Things", "Third Things"}))

			var anyTexts []any
			Ω("#list li").Should(b.EachHaveTextContent(HaveLen(3)).Capture(&anyTexts))
			Ω(anyTexts).Should(HaveExactElements("First Things", "Second Things", "Third Things"))
		})

		It("names itself in failure output, not the generic EachHaveProperty", func() {
			m := b.EachHaveTextContent(Equal([]string{"nope"}))
			Ω("#list li").ShouldNot(m)
			Ω(m.FailureMessage("#list li")).Should(ContainSubstring("EachHaveTextContent for #list li:"))
			Ω(m.FailureMessage("#list li")).ShouldNot(ContainSubstring("EachHaveProperty"))
		})

		It("fails (does not pass vacuously) when no elements match the selector", func() {
			m := b.EachHaveTextContent("anything")
			Ω("#non-existing").ShouldNot(m)
			Ω(m.FailureMessage("#non-existing")).Should(ContainSubstring("Expected at least one element to match #non-existing, but none did"))
			// to assert that nothing matches, use HaveCount(0) instead
			Ω("#non-existing").Should(b.HaveCount(0))
		})
	})

	Describe("Working with inputs that honor value", func() {
		Describe("GetValue", func() {
			It("returns the value associated with the input", func() {
				Ω(b.GetValue("#hidden-text-input")).Should(Equal("my-hidden-value"))
				Ω(b.GetValue("#counter-input")).Should(Equal("0"))
				Ω(b.GetValue("#disabled-text-input")).Should(Equal("i'm off"))
				Ω(b.GetValue("#text-area")).Should(Equal("Something long"))
				Ω(b.GetValue("#droid")).Should(Equal("r2d2"))
			})

			It("polls until the element appears, then returns its value", func() {
				go func() {
					defer GinkgoRecover()
					<-time.After(time.Millisecond * 100)
					b.Run(`document.querySelector("#text-area").id = "delayed-text-area"`)
				}()
				Ω(b.GetValue("#delayed-text-area")).Should(Equal("Something long"))
			})

			It("treats an empty value as valid (does not wait for it to be non-empty)", func() {
				b.SetValue("#text-input", "")
				Ω(b.GetValue("#text-input")).Should(Equal(""))
			})

			It("times out (poll-by-default) if the element never exists", func() {
				b.WithTimeout(time.Millisecond * 60).GetValue("#non-existing")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("have a value"),
				))
			})

			It("fails fast under Immediate() if the element does not exist", func() {
				Ω(b.Immediate().GetValue("#non-existing")).Should(BeNil())
				ExpectFailures(ContainSubstring("have a value"))
			})

			It("returns a []string for a multiple select, and keeps a checkbox's bool and an unselected radio group's nil", func() {
				Ω(b.GetValue("#party")).Should(Equal([]string{"luke", "han", "vader"}))
				Ω(b.GetValue("#empty-party")).Should(Equal([]string{}))
				Ω(b.GetValue("#check-boxes input[type='checkbox']")).Should(Equal(true))
				Ω(b.GetValue("#unselectedradio-buttons input")).Should(BeNil())
				Ω(b.GetValue("#radio-buttons input")).Should(Equal("toaster"))
			})

			It("decodes a multiple select into the trailing pointer", func() {
				var values []string
				Ω(b.GetValue("#party", &values)).Should(Equal([]string{"luke", "han", "vader"}))
				Ω(values).Should(Equal([]string{"luke", "han", "vader"}))
			})
		})

		Describe("CurrentValueForEach", func() {
			It("returns a snapshot of the rationalized value for all matching elements", func() {
				Ω(b.CurrentValueForEach("#check-boxes input[type='checkbox']")).Should(HaveExactElements(true, false, false, false))

				b.SetPropertyForEachImmediately("#check-boxes input[type='checkbox']", "checked", true)
				Ω(b.CurrentValueForEach("#check-boxes input[type='checkbox']")).Should(HaveExactElements(true, true, true, true))
			})

			It("returns an empty slice when no elements are found (it does not poll)", func() {
				Ω(b.CurrentValueForEach("#non-existing")).Should(BeEmpty())
			})

			It("returns a []string for each multiple select", func() {
				Ω(b.CurrentValueForEach("#party, #empty-party")).Should(Equal([]any{[]string{"luke", "han", "vader"}, []string{}}))
			})
		})

		Describe("HaveValue", func() {
			It("matches if returned value matches", func() {
				Ω("#hidden-text-input").Should(b.HaveValue("my-hidden-value"))
				Ω("#counter-input").Should(b.HaveValue("0"))
				Ω("#disabled-text-input").Should(b.HaveValue("i'm off"))
				Ω("#text-area").Should(b.HaveValue("Something long"))
				Ω("#droid").Should(b.HaveValue("r2d2"))
			})
			It("works with nested matchers", func() {
				Ω("#counter-input").Should(b.HaveValue(WithTransform(strconv.Atoi, BeNumerically("==", 0))))
				Ω("#counter-input").ShouldNot(b.HaveValue(WithTransform(strconv.Atoi, BeNumerically("==", 10))))

				matcher := b.HaveValue(WithTransform(strconv.Atoi, BeNumerically("==", 1)))
				match, err := matcher.Match("#counter-input")
				Ω(err).ShouldNot(HaveOccurred())
				Ω(match).Should(BeFalse())
				Ω(matcher.FailureMessage("#counter-input")).Should(Equal("HaveValue for #counter-input:\nExpected\n    <int>: 0\nto be ==\n    <int>: 1"))
			})

			It("hands a multiple select's sub-matcher a []string", func() {
				Ω("#party").Should(b.HaveValue(Equal([]string{"luke", "han", "vader"})))
				Ω("#party").Should(b.HaveValue(ConsistOf("vader", "luke", "han")))
				Ω("#empty-party").Should(b.HaveValue(Equal([]string{})))
				Ω("#unselectedradio-buttons input").Should(b.HaveValue(BeNil()))
			})

			It("captures a multiple select's value as a []string", func() {
				var values []string
				Ω("#party").Should(b.HaveValue(HaveLen(3)).Capture(&values))
				Ω(values).Should(Equal([]string{"luke", "han", "vader"}))
			})

			It("errors if the DOM element does not exist", func() {
				match, err := b.HaveValue("foo").Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
			})
		})

		Describe("reading a select's chosen option by label", func() {
			BeforeEach(func() {
				b.Navigate(fixtureServer + "/select_labels.html")
				Eventually("#model").Should(b.Exist())
			})

			Describe("selecting by value", func() {
				It("selects an option whose value has a quote in it", func() {
					b.SetValue("#quoted", `say "hi"`)
					Ω(b.GetValue("#quoted")).Should(Equal(`say "hi"`))
					b.SetValue("#quoted", "it's")
					Ω(b.GetValue("#quoted")).Should(Equal("it's"))
					b.SetValue("#quoted", "plain")
					Ω(b.GetProperty("#quoted", "selectedIndex")).Should(BeNumerically("==", 0))
				})

				It("round-trips the value of an option with no value attribute", func() {
					Ω(b.GetValue("#bare")).Should(Equal("Haiku"))
					b.SetValue("#bare", "Sonnet")
					Ω(b.GetValue("#bare")).Should(Equal("Sonnet"))
					Ω(b.GetProperty("#bare", "selectedIndex")).Should(BeNumerically("==", 1))
				})

				It("still refuses a value no option has", func() {
					b.Immediate().SetValue("#quoted", `say "bye"`)
					ExpectFailures(ContainSubstring(`Select input does not have option with value "say "bye""`))
				})
			})

			Describe("a value that is an array but not a multiple select's", func() {
				It("comes back as the page produced it, not as a []string", func() {
					Ω(b.GetValue("#custom-value")).Should(Equal([]any{1.0, 2.0}))
					Ω("#custom-value").Should(b.HaveValue(Equal([]any{1.0, 2.0})))
					Ω(b.CurrentValueForEach("#custom-value, #team, #model")).Should(Equal([]any{ // in document order
						"claude-sonnet-4-6", []string{"riker", "geordi"}, []any{1.0, 2.0}}))
				})
			})

			Describe("selecting by label among options that share a value", func() {
				It("selects the option the label names, not the first with its value", func() {
					b.SetValue("#dup-values", b.ValueLabel("Second X"))
					Ω(b.GetValueLabel("#dup-values")).Should(Equal("Second X"))
					Ω(b.GetProperty("#dup-values", "selectedIndex")).Should(BeNumerically("==", 1))
					b.SetValue("#dup-values", b.ValueLabel("First X"))
					Ω(b.GetProperty("#dup-values", "selectedIndex")).Should(BeNumerically("==", 0))
				})

				It("tells apart options whose value is empty", func() {
					b.SetValue("#dup-empty", b.ValueLabel("Nothing at all"))
					Ω(b.GetValueLabel("#dup-empty")).Should(Equal("Nothing at all"))
					Ω(b.GetValue("#dup-empty")).Should(Equal(""))
					Ω(b.GetProperty("#dup-empty", "selectedIndex")).Should(BeNumerically("==", 1))
					b.SetValue("#dup-empty", b.ValueLabel("Pick one"))
					Ω(b.GetProperty("#dup-empty", "selectedIndex")).Should(BeNumerically("==", 0))
				})

				It("selects the options the labels name in a multiple select", func() {
					b.SetValue("#dup-team", []any{b.ValueLabel("Second X"), b.ValueLabel("Why")})
					Ω(b.GetValueLabel("#dup-team")).Should(Equal([]string{"Second X", "Why"}))
				})
			})

			Describe("GetValueLabel", func() {
				It("returns the selected option's normalized label for a single select", func() {
					Ω(b.GetValueLabel("#model")).Should(Equal("Sonnet 4.6"))
					Ω(b.GetValue("#model")).Should(Equal("claude-sonnet-4-6"))
				})

				It("follows the selection, and reads the same label ValueLabel sets by", func() {
					b.SetValue("#model", b.ValueLabel("Opus"))
					Ω(b.GetValueLabel("#model")).Should(Equal("Opus"))
				})

				It("reads an option's label attribute, and its text only when it has none", func() {
					Ω(b.GetValueLabel("#labelled")).Should(Equal("Sonnet 4.6"))
					Ω(b.GetValue("#labelled")).Should(Equal("smart"))
					b.SetValue("#labelled", "plain")
					Ω(b.GetValueLabel("#labelled")).Should(Equal("Plain text"))
					Ω(b.GetValueLabel("#labelled-team")).Should(Equal([]string{"Alpha", "Gamma"}))
				})

				It("selects by the label attribute, and no longer by the text it replaces", func() {
					b.SetValue("#labelled", b.ValueLabel("Haiku 4.5"))
					Ω(b.GetValue("#labelled")).Should(Equal("fast"))
					b.SetValue("#labelled", b.ValueLabel("Plain text"))
					Ω(b.GetValue("#labelled")).Should(Equal("plain"))

					b.Immediate().SetValue("#labelled", b.ValueLabel("Internal fast text"))
					ExpectFailures(ContainSubstring(`Select input does not have option with label "Internal fast text": #labelled`))

					b.SetValue("#labelled-team", []any{b.ValueLabel("Alpha"), b.ValueLabel("Beta")})
					Ω(b.GetValue("#labelled-team")).Should(Equal([]string{"a", "b"}))
				})

				It("returns the labels of the selected options, in document order, for a multiple select", func() {
					Ω(b.GetValueLabel("#team")).Should(Equal([]string{"Commander Riker", "Lt. Cmdr. La Forge"}))
					b.SetValue("#team", []any{"data", b.ValueLabel("Captain Picard")})
					Ω(b.GetValueLabel("#team")).Should(Equal([]string{"Captain Picard", "Data"}))
				})

				It("returns \"\" for a single select with nothing selected, and an empty slice for a multiple select", func() {
					Ω(b.GetValueLabel("#none-selected")).Should(Equal(""))
					Ω(b.GetValueLabel("#empty-team")).Should(Equal([]string{}))
				})

				It("decodes into the optional trailing pointer", func() {
					var label string
					Ω(b.GetValueLabel("#model", &label)).Should(Equal("Sonnet 4.6"))
					Ω(label).Should(Equal("Sonnet 4.6"))

					var labels []string
					b.GetValueLabel("#team", &labels)
					Ω(labels).Should(Equal([]string{"Commander Riker", "Lt. Cmdr. La Forge"}))
				})

				It("polls until the select appears", func() {
					go func() {
						defer GinkgoRecover()
						<-time.After(time.Millisecond * 100)
						b.Run(`document.querySelector("#team").id = "delayed-team"`)
					}()
					Ω(b.GetValueLabel("#delayed-team")).Should(Equal([]string{"Commander Riker", "Lt. Cmdr. La Forge"}))
				})

				It("times out if the element never exists, and fails fast under Immediate()", func() {
					b.WithTimeout(time.Millisecond * 60).GetValueLabel("#non-existing")
					ExpectFailures(SatisfyAll(ContainSubstring("Timed out after"), ContainSubstring("have a value label")))

					Ω(b.Immediate().GetValueLabel("#non-existing")).Should(BeNil())
					ExpectFailures(ContainSubstring("have a value label"))
				})

				It("fails, naming the element, when the target is not a select", func() {
					Ω(b.Immediate().GetValueLabel("#text-input")).Should(BeNil())
					ExpectFailures(ContainSubstring(`a value label is only defined for <select> elements, but this is an <input type="text">: #text-input`))

					b.Immediate().GetValueLabel("#not-a-select")
					ExpectFailures(ContainSubstring("a value label is only defined for <select> elements, but this is a <div>: #not-a-select"))
				})

				It("keeps retrying a non-select while polling, then reports it at the deadline", func() {
					b.WithTimeout(time.Millisecond * 60).GetValueLabel("#not-a-select")
					ExpectFailures(SatisfyAll(
						ContainSubstring("Timed out after"),
						ContainSubstring("but this is a <div>: #not-a-select"),
					))
				})

				It("rejects more than one trailing argument", func() {
					var a, c string
					Ω(b.GetValueLabel("#model", &a, &c)).Should(BeNil())
					ExpectFailures("GetValueLabel accepts at most one trailing pointer to decode into, but got 2 extra arguments")
				})
			})

			Describe("CurrentValueLabelForEach", func() {
				It("returns a snapshot of each match's label(s): a string per single select, a []string per multiple", func() {
					Ω(b.CurrentValueLabelForEach(".pick")).Should(Equal([]any{"One", []string{"Three", "Four"}}))
				})

				It("decodes into the optional trailing pointer", func() {
					var labels []any
					b.CurrentValueLabelForEach(".pick", &labels)
					Ω(labels).Should(HaveLen(2))
				})

				It("returns an empty slice when no elements match", func() {
					Ω(b.CurrentValueLabelForEach("#non-existing")).Should(BeEmpty())
				})

				It("fails when a match is not a select", func() {
					b.CurrentValueLabelForEach("#model, #text-input")
					ExpectFailures(ContainSubstring("but this is an <input type=\"text\">"))
				})

				It("rejects every poll-config knob, being a snapshot", func() {
					b.WithTimeout(time.Second).CurrentValueLabelForEach(".pick")
					ExpectFailures(ContainSubstring("CurrentValueLabelForEach does not support WithTimeout"))
					b.WithPolling(time.Second).CurrentValueLabelForEach(".pick")
					ExpectFailures(ContainSubstring("CurrentValueLabelForEach does not support WithPolling"))
					b.Immediate().CurrentValueLabelForEach(".pick")
					ExpectFailures(ContainSubstring("CurrentValueLabelForEach does not support Immediate"))
				})
			})

			Describe("HaveValueLabel", func() {
				It("matches the selected option's label", func() {
					Ω("#model").Should(b.HaveValueLabel("Sonnet 4.6"))
					Ω("#model").ShouldNot(b.HaveValueLabel("claude-sonnet-4-6"))
					Ω("#none-selected").Should(b.HaveValueLabel(""))
				})

				It("polls under Eventually until the label matches", func() {
					go func() {
						defer GinkgoRecover()
						<-time.After(time.Millisecond * 100)
						b.SetValue("#model", b.ValueLabel("Haiku"))
					}()
					Eventually("#model").Should(b.HaveValueLabel("Haiku"))
				})

				It("works with nested matchers", func() {
					Ω("#model").Should(b.HaveValueLabel(ContainSubstring("Son")))
					Ω("#team").Should(b.HaveValueLabel(ConsistOf("Lt. Cmdr. La Forge", "Commander Riker")))
					Ω("#team").Should(b.HaveValueLabel(HaveExactElements("Commander Riker", "Lt. Cmdr. La Forge")))
					Ω("#empty-team").Should(b.HaveValueLabel(BeEmpty()))
				})

				It("hands a multiple select's sub-matcher a []string", func() {
					Ω("#team").Should(b.HaveValueLabel(Equal([]string{"Commander Riker", "Lt. Cmdr. La Forge"})))
				})

				It("captures the label(s) that satisfied the assertion", func() {
					var label string
					Ω("#model").Should(b.HaveValueLabel(ContainSubstring("Son")).Capture(&label))
					Ω(label).Should(Equal("Sonnet 4.6"))

					var labels []string
					Ω("#team").Should(b.HaveValueLabel(HaveLen(2)).Capture(&labels))
					Ω(labels).Should(Equal([]string{"Commander Riker", "Lt. Cmdr. La Forge"}))
				})

				It("renders a failure message through the sub-matcher", func() {
					matcher := b.HaveValueLabel("Haiku")
					match, err := matcher.Match("#model")
					Ω(err).ShouldNot(HaveOccurred())
					Ω(match).Should(BeFalse())
					Ω(matcher.FailureMessage("#model")).Should(Equal("HaveValueLabel for #model:\nExpected\n    <string>: Sonnet 4.6\nto equal\n    <string>: Haiku"))
				})

				It("errors if the DOM element does not exist", func() {
					match, err := b.HaveValueLabel("foo").Match("#non-existing")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
				})

				It("errors, naming the element, if the target is not a select", func() {
					match, err := b.HaveValueLabel("hello").Match("#text-input")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError(`a value label is only defined for <select> elements, but this is an <input type="text">: #text-input`))
				})

				It("polls under Eventually until the select appears", func() {
					go func() {
						defer GinkgoRecover()
						<-time.After(time.Millisecond * 100)
						b.Run(`document.querySelector("#team").id = "delayed-team"`)
					}()
					Eventually("#delayed-team").Should(b.HaveValueLabel(ConsistOf("Commander Riker", "Lt. Cmdr. La Forge")))
				})

				It("does not pass vacuously when negated against a missing element", func() {
					failure := ""
					g := NewGomega(func(message string, callerSkip ...int) { failure = message })
					g.Expect("#non-existing").ShouldNot(b.HaveValueLabel("Haiku"))
					Ω(failure).Should(ContainSubstring("could not find DOM element matching selector: #non-existing"))

					failure = ""
					g.Eventually("#non-existing").WithTimeout(time.Millisecond * 60).ShouldNot(b.HaveValueLabel("Haiku"))
					Ω(failure).Should(SatisfyAll(ContainSubstring("Timed out after"), ContainSubstring("could not find DOM element matching selector: #non-existing")))
				})

				It("rejects the poll-config knobs, which belong on the Eventually/Expect that polls it", func() {
					b.WithTimeout(time.Second).HaveValueLabel("Haiku")
					ExpectFailures(SatisfyAll(ContainSubstring("HaveValueLabel(...) returns a matcher"), ContainSubstring("WithTimeout")))
					b.Immediate().HaveValueLabel("Haiku")
					ExpectFailures(SatisfyAll(ContainSubstring("HaveValueLabel(...) returns a matcher"), ContainSubstring("Immediate")))
				})
			})
		})

		Describe("SetValue", func() {
			Context("when called directly", func() {
				It("sets the value correctly", func() {
					Eventually("#text-input-mirror").Should(b.HaveInnerText("initial value"))
					Ω("#text-input").Should(b.HaveValue("initial value"))
					b.SetValue("#text-input", "new value")
					Ω("#text-input").Should(b.HaveValue("new value"))
					Ω("#text-input-mirror").Should(b.HaveInnerText("new value"))

					Ω("#counter-input").Should(b.HaveValue("0"))
					b.SetValue("#counter-input", 3)
					Ω("#counter-input").Should(b.HaveValue("3"))

					b.SetValue("#text-area", "Something even longer")
					Ω("#text-area").Should(b.HaveValue("Something even longer"))

					b.SetValue("#droid", "bb8")
					Ω("#droid").Should(b.HaveValue("bb8"))
					Ω(b.XPath("option").WithAttr("value", "bb8")).Should(b.HaveProperty("selected", BeTrue()))
				})

				It("times out (poll-by-default) if the element never exists", func() {
					b.WithTimeout(time.Millisecond*60).SetValue("#non-existing", "foo")
					ExpectFailures(SatisfyAll(
						ContainSubstring("Timed out after"),
						ContainSubstring("could not find DOM element matching selector: #non-existing"),
					))
				})

				It("fails fast under Immediate() if the element does not exist", func() {
					b.Immediate().SetValue("#non-existing", "foo")
					ExpectFailures(ContainSubstring("could not find DOM element matching selector: #non-existing"))
				})

				It("fails fast under Immediate() if the element is not visible", func() {
					b.Immediate().SetValue("#hidden-text-input", "foo")
					ExpectFailures(ContainSubstring("DOM element is not visible: #hidden-text-input"))
					Ω("#hidden-text-input").Should(b.HaveValue("my-hidden-value"))
				})

				It("fails fast under Immediate() if the element is not enabled", func() {
					b.Immediate().SetValue("#disabled-text-input", "foo")
					ExpectFailures(ContainSubstring("DOM element is not enabled: #disabled-text-input"))
					Ω("#disabled-text-input").Should(b.HaveValue("i'm off"))
				})

				It("fails if attempting to set the value of a select input to an option that does not exist", func() {
					b.Immediate().SetValue("#droid", "grogu")
					ExpectFailures(ContainSubstring("Select input does not have option with value \"grogu\": #droid"))
				})

				It("is a hard error to configure the bare-matcher form", func() {
					b.WithTimeout(time.Second).SetValue("foo")
					ExpectFailures(ContainSubstring("SetValue(...) returns a matcher"))
				})
			})

			Context("when used as a matcher", func() {
				It("sets the values correctly", func() {
					Eventually("#text-input-mirror").Should(b.HaveInnerText("initial value"))
					Ω("#text-input").Should(b.HaveValue("initial value"))
					Ω("#text-input").Should(b.SetValue("new value"))
					Ω("#text-input").Should(b.HaveValue("new value"))
					Ω("#text-input-mirror").Should(b.HaveInnerText("new value"))

					Ω("#counter-input").Should(b.HaveValue("0"))
					Ω("#counter-input").Should(b.SetValue(3))
					Ω("#counter-input").Should(b.HaveValue("3"))

					Ω("#text-area").Should(b.SetValue("Something even longer"))
					Ω("#text-area").Should(b.HaveValue("Something even longer"))

					Ω("#droid").Should(b.SetValue("bb8"))
					Ω("#droid").Should(b.HaveValue("bb8"))
					Ω(b.XPath("option").WithAttr("value", "bb8")).Should(b.HaveProperty("selected", BeTrue()))
				})

				It("retries when called in an eventually", func() {
					Eventually("#disabled-text-input-mirror").Should(b.HaveInnerText("i'm off"))
					Ω("#disabled-text-input").ShouldNot(b.BeEnabled())
					b.Run("enableTextInput()")
					Eventually("#disabled-text-input").Should(b.SetValue("i'm on"))
					Ω("#disabled-text-input").Should(b.HaveValue("i'm on"))
					Ω("#disabled-text-input-mirror").Should(b.HaveInnerText("i'm on"))
				})

				It("returns an error when the element does not exist", func() {
					match, err := b.SetValue("foo").Match("#non-existing")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
				})

				It("returns an error when the element is not visible", func() {
					match, err := b.SetValue("foo").Match("#hidden-text-input")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("DOM element is not visible: #hidden-text-input"))
				})

				It("returns an error when the element is not enabled", func() {
					match, err := b.SetValue("foo").Match("#disabled-text-input")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("DOM element is not enabled: #disabled-text-input"))
				})

				It("fails if attempting to set the value of a select input to an option that does not exist", func() {
					match, err := b.SetValue("grogu").Match("#droid")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("Select input does not have option with value \"grogu\": #droid"))
				})
			})

			Context("when passed a ValueLabel", func() {
				It("selects a single-select option by its visible label", func() {
					b.SetValue("#droid", b.ValueLabel("BB-8"))
					Ω("#droid").Should(b.HaveValue("bb8"))

					Ω("#droid").Should(b.SetValue(b.ValueLabel("C-3PO")))
					Ω("#droid").Should(b.HaveValue("c3po"))
				})

				It("selects multi-select options by label, mixing labels and raw values", func() {
					b.SetValue("#party", []any{b.ValueLabel("Obi-Wan"), "han", b.ValueLabel("The Emperor")})
					Ω(b.GetValue("#party")).Should(ConsistOf("obi-wan", "han", "emperor"))
				})

				It("fails when no option has the given label", func() {
					b.Immediate().SetValue("#droid", b.ValueLabel("Grogu"))
					ExpectFailures(ContainSubstring("Select input does not have option with label \"Grogu\": #droid"))
				})

				It("fails when used on a non-select element", func() {
					b.Immediate().SetValue("#text-input", b.ValueLabel("nope"))
					ExpectFailures(ContainSubstring("ValueLabel is only supported for <select> elements: #text-input"))
				})

				It("refuses it at once rather than polling until the timeout", func() {
					start := time.Now()
					b.WithTimeout(10*time.Second).SetValue("#text-input", b.ValueLabel("nope"))
					ExpectFailures(SatisfyAll(
						ContainSubstring("ValueLabel is only supported for <select> elements: #text-input"),
						Not(ContainSubstring("Timed out after")),
					))
					Ω(time.Since(start)).Should(BeNumerically("<", 5*time.Second))
				})
			})

			Context("when the input is a controlled (React/Vue-style) input", func() {
				It("drives the value past the framework's value tracker", func() {
					// #react-controlled installs a value tracker that shadows the element's own value setter
					// and only commits when the change is seen via the native prototype setter. A raw
					// `n.value = v` would leave window._reactCommitted at "".
					Ω(b.Run("window._reactCommitted")).Should(Equal(""))
					b.SetValue("#react-controlled", "chloroplast")
					Ω("#react-controlled").Should(b.HaveValue("chloroplast"))
					Eventually("window._reactCommitted").Should(b.EvaluateTo("chloroplast"))
				})
			})

			Context("when setting a text input", func() {
				It("does not blur the input (so onBlur handlers do not fire)", func() {
					Ω(b.Run("window._blurFired")).Should(BeFalse())
					b.SetValue("#blur-tracker", "hi")
					Ω("#blur-tracker").Should(b.HaveValue("hi"))
					Consistently("window._blurFired").Should(b.EvaluateTo(false))
				})
			})
		})
	})

	Describe("Working with Checkboxes", func() {
		BeforeEach(func() {
			Eventually("#checked-color").Should(b.HaveInnerText("red"))
		})

		It("returns booleans", func() {
			Ω(b.GetValue("#red")).Should(BeTrue())
			Ω(b.GetValue("#blue")).Should(BeFalse())
		})

		Context("when setting values directly", func() {
			It("sets the checkboxes correctly", func() {
				b.SetValue("#red", true)
				Ω("#red").Should(b.HaveValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("red"))

				b.SetValue("#red", false)
				Ω("#red").Should(b.HaveValue(false))
				Ω("#checked-color").Should(b.HaveInnerText("black"))

				b.SetValue("#blue", true)
				Ω("#blue").Should(b.HaveValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("blue"))

				b.SetValue("#red", true)
				Ω("#red").Should(b.HaveValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("purple"))
			})

			It("fails fast under Immediate() if the element is not visible", func() {
				b.Immediate().SetValue("#green", true)
				ExpectFailures(ContainSubstring("DOM element is not visible: #green"))
				Ω("#checked-color").Should(b.HaveInnerText("red"))
			})

			It("fails fast under Immediate() if the element is not enabled", func() {
				b.Immediate().SetValue("#yellow", true)
				ExpectFailures(ContainSubstring("DOM element is not enabled: #yellow"))
				Ω("#checked-color").Should(b.HaveInnerText("red"))
			})

			It("fails if not provided a boolean value", func() {
				b.Immediate().SetValue("#red", "true")
				ExpectFailures(ContainSubstring("Checkboxes only accept boolean values: #red"))
			})

			It("refuses a non-boolean at once, before waiting for the checkbox to be visible", func() {
				start := time.Now()
				b.WithTimeout(10*time.Second).SetValue("#green", "true")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Checkboxes only accept boolean values: #green"),
					Not(ContainSubstring("Timed out after")),
				))
				Ω(time.Since(start)).Should(BeNumerically("<", 5*time.Second))
			})
		})

		Context("when setting values as a matcher", func() {
			It("sets the checkboxes correctly", func() {
				Ω("#red").Should(b.SetValue(true))
				Ω("#red").Should(b.HaveValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("red"))

				Ω("#red").Should(b.SetValue(false))
				Ω("#red").Should(b.HaveValue(false))
				Ω("#checked-color").Should(b.HaveInnerText("black"))

				Ω("#blue").Should(b.SetValue(true))
				Ω("#blue").Should(b.HaveValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("blue"))

				Ω("#red").Should(b.SetValue(true))
				Ω("#red").Should(b.HaveValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("purple"))
			})

			It("retries when called in an eventually", func() {
				Ω("#yellow").ShouldNot(Or(b.HaveValue(true), b.BeEnabled()))
				Ω("#checked-color").Should(b.HaveInnerText("red"))
				b.Run("enableYellow()")
				Eventually("#yellow").Should(b.SetValue(true))
				Ω("#checked-color").Should(b.HaveInnerText("yellow"))
			})

			It("returns an error when the element is not visible", func() {
				match, err := b.SetValue(true).Match("#green")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("DOM element is not visible: #green"))
			})

			It("returns an error when the element is not enabled", func() {
				match, err := b.SetValue(true).Match("#yellow")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("DOM element is not enabled: #yellow"))
			})

			It("returns an error when not provided a boolean value", func() {
				match, err := b.SetValue("true").Match("#red")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("Checkboxes only accept boolean values: #red"))
			})
		})
	})

	Describe("working with radio buttons", func() {
		It("returns the value of the group, regardless of which radio button is selected", func() {
			Ω(b.GetValue("input[name='appliances']")).Should(Equal("toaster"))
			Ω(b.GetValue("input[name='appliances'][value='stove']")).Should(Equal("toaster"))
			Ω(b.GetValue("input[name='transportation']")).Should(Equal("hovercraft"))

			Ω("input[name='appliances']").Should(b.HaveValue("toaster"))
			Ω("input[name='transportation'][value='bike']").Should(b.HaveValue("hovercraft"))
		})

		It("returns nil if no options is selected", func() {
			Ω(b.GetValue("input[name='turtle']")).Should(BeNil())
			Ω("input[name='turtle']").Should(b.HaveValue(BeNil()))
		})

		Context("when setting values directly", func() {
			It("sets the appropriate radio button in the group correctly", func() {
				b.SetValue("input[name='appliances']", "stove")
				Ω("input[name='appliances']").Should(b.HaveValue("stove"))
				Ω("input[name='appliances'][value='toaster']").Should(b.HaveProperty("checked", false))
				Ω("input[name='appliances'][value='stove']").Should(b.HaveProperty("checked", true))

				Ω("input[name='transportation']").Should(b.HaveValue("hovercraft"))
				Ω("input[name='transportation'][value='hovercraft']").Should(b.HaveProperty("checked", true))

				b.SetValue("input[name='transportation'][value='hovercraft']", "car")
				Ω("input[name='transportation']").Should(b.HaveValue("car"))
				Ω("input[name='transportation'][value='hovercraft']").Should(b.HaveProperty("checked", false))
				Ω("input[name='transportation'][value='car']").Should(b.HaveProperty("checked", true))
			})

			It("fails fast under Immediate() if the element is not visible", func() {
				b.Immediate().SetValue("input[name='appliances']", "microwave")
				ExpectFailures(ContainSubstring("The \"microwave\" option is not visible: input[name='appliances']"))
				Ω("input[name='appliances']").Should(b.HaveValue("toaster"))
			})

			It("fails fast under Immediate() if the element is not enabled", func() {
				b.Immediate().SetValue("input[name='transportation']", "bike")
				ExpectFailures(ContainSubstring("The \"bike\" option is not enabled: input[name='transportation']"))
				Ω("input[name='transportation']").Should(b.HaveValue("hovercraft"))
			})

			It("fails if provided an invalid value", func() {
				b.Immediate().SetValue("input[name='turtle']", "splinter")
				ExpectFailures(ContainSubstring("Radio input does not have option with value \"splinter\": input[name='turtle']"))
			})

			It("fails if provided a boolean value", func() {
				b.Immediate().SetValue("input[name='appliances'][value='stove']", true)
				ExpectFailures(ContainSubstring("Radio inputs only accept string values: input[name='appliances'][value='stove']"))
			})
		})

		Context("when setting values as a matcher", func() {
			It("sets the appropriate radio button in the group correctly", func() {
				Ω("input[name='appliances']").Should(b.SetValue("stove"))
				Ω("input[name='appliances']").Should(b.HaveValue("stove"))
				Ω("input[name='appliances'][value='toaster']").Should(b.HaveProperty("checked", false))
				Ω("input[name='appliances'][value='stove']").Should(b.HaveProperty("checked", true))

				Ω("input[name='transportation']").Should(b.HaveValue("hovercraft"))
				Ω("input[name='transportation'][value='hovercraft']").Should(b.HaveProperty("checked", true))

				Ω("input[name='transportation'][value='hovercraft']").Should(b.SetValue("car"))
				Ω("input[name='transportation']").Should(b.HaveValue("car"))
				Ω("input[name='transportation'][value='hovercraft']").Should(b.HaveProperty("checked", false))
				Ω("input[name='transportation'][value='car']").Should(b.HaveProperty("checked", true))
			})

			It("auto-fails if the element is not visible", func() {
				match, err := b.SetValue("microwave").Match("input[name='appliances']")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("The \"microwave\" option is not visible: input[name='appliances']"))
				Ω("input[name='appliances']").Should(b.HaveValue("toaster"))
			})

			It("auto-fails if the element is not enabled", func() {
				match, err := b.SetValue("bike").Match("input[name='transportation']")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("The \"bike\" option is not enabled: input[name='transportation']"))
				Ω("input[name='transportation']").Should(b.HaveValue("hovercraft"))
			})

			It("fails if provided an invalid value", func() {
				match, err := b.SetValue("splinter").Match("input[name='turtle']")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("Radio input does not have option with value \"splinter\": input[name='turtle']"))
			})

			It("fails if provided a boolean value", func() {
				match, err := b.SetValue(true).Match("input[name='appliances'][value='stove']")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("Radio inputs only accept string values: input[name='appliances'][value='stove']"))
			})
		})
	})

	Describe("radio groups", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/radio_groups.html")
			Eventually("#form-a").Should(b.Exist())
		})

		It("reads each form's group on its own, and the group outside any form on its own", func() {
			Ω(b.GetValue("#a-red")).Should(BeNil())
			Ω(b.GetValue("#b-red")).Should(Equal("blue"))
			Ω(b.GetValue("#loose-red")).Should(BeNil())
			Ω("#b-red").Should(b.HaveValue("blue"))
			Ω("#a-red").Should(b.HaveValue(BeNil()))
		})

		It("sets the radio in the group of the radio it is given, not the first of that name in the document", func() {
			b.SetValue("#b-red", "red")
			Ω(b.GetValue("#b-blue")).Should(Equal("red"))
			Ω("#b-red").Should(b.BeChecked())
			Ω("#b-blue").ShouldNot(b.BeChecked())
			Ω("#a-red").ShouldNot(b.BeChecked()) // the first radio named "shade" in the document
			Ω(b.GetValue("#a-red")).Should(BeNil())
			Ω(b.GetValue("#loose-red")).Should(BeNil())

			b.SetValue("#loose-blue", "red")
			Ω("#loose-red").Should(b.BeChecked())
			Ω("#a-red").ShouldNot(b.BeChecked())
		})

		It("counts a radio that the form attribute hands to a form as part of that form's group", func() {
			b.SetValue("#a-blue", "green")
			Ω("#owned-green").Should(b.BeChecked())
			Ω(b.GetValue("#a-red")).Should(Equal("green"))
			Ω(b.GetValue("#owned-green")).Should(Equal("green"))
			Ω(b.GetValue("#loose-red")).Should(BeNil())
		})

		It("reads and sets values with double quotes and backslashes in them", func() {
			b.SetValue("#quote-slash", `say "hi"`)
			Ω("#quote-double").Should(b.BeChecked())
			Ω(b.GetValue("#quote-slash")).Should(Equal(`say "hi"`))

			b.SetValue("#quote-double", `back\slash`)
			Ω("#quote-slash").Should(b.BeChecked())
			Ω(b.GetValue("#quote-double")).Should(Equal(`back\slash`))
		})

		It("gives a radio with no value attribute the value \"on\"", func() {
			b.SetValue("#agree-no", "on")
			Ω("#agree-on").Should(b.BeChecked())
			Ω(b.GetValue("#agree-no")).Should(Equal("on"))
			b.SetValue("#agree-on", "no")
			Ω(b.GetValue("#agree-on")).Should(Equal("no"))
		})

		It("treats an unnamed radio as a group of its own", func() {
			Ω(b.GetValue("#solo-1")).Should(Equal("on"))
			Ω(b.GetValue("#solo-2")).Should(BeNil())
			b.SetValue("#solo-2", "on")
			Ω("#solo-1").Should(b.BeChecked())
			Ω("#solo-2").Should(b.BeChecked())
		})

		It("looks for the group in the shadow root or the frame the radio lives in", func() {
			Ω(b.GetValue("#widget >>> input")).Should(Equal("blue"))
			b.SetValue("#widget >>> input", "red")
			Ω(b.GetValue("#widget >>> input")).Should(Equal("red"))

			Eventually("#frame >>> #f-red").Should(b.Exist())
			Ω(b.GetValue("#frame >>> input")).Should(Equal("blue"))
			b.SetValue("#frame >>> input", "red")
			Ω(b.GetValue("#frame >>> input")).Should(Equal("red"))

			Ω(b.GetValue("#a-red")).Should(BeNil()) // the page's own groups never saw any of it
			Ω(b.GetValue("#b-red")).Should(Equal("blue"))
			Ω(b.GetValue("#loose-red")).Should(BeNil())
		})
	})

	Describe("a control its fieldset disables", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/disabled_fieldset.html")
			Eventually("#locked").Should(b.Exist())
		})

		It("is not enabled, though the control has no disabled attribute of its own", func() {
			Ω("#locked-btn").Should(b.HaveProperty("disabled", false))
			Ω("#locked-btn").ShouldNot(b.BeEnabled())
			Ω("#locked-text").ShouldNot(b.BeEnabled())
			Ω("#locked-a").ShouldNot(b.BeEnabled())
			Ω("#open-btn").Should(b.BeEnabled())
			Ω("#legend-btn").Should(b.BeEnabled()) // the first legend's controls stay enabled
		})

		It("is refused by Click, and an enabled neighbour is not", func() {
			b.WithTimeout(time.Millisecond * 60).Click("#locked-btn")
			ExpectFailures(SatisfyAll(ContainSubstring("Timed out after"), ContainSubstring("DOM element is not enabled: #locked-btn")))
			Ω("#result").Should(b.HaveInnerText("none"))

			b.Realistic().WithTimeout(time.Millisecond * 60).Click("#locked-btn")
			ExpectFailures(ContainSubstring("Timed out after"))
			Ω("#result").Should(b.HaveInnerText("none"))
			Ω(b.Run("window.trustedClicks.length")).Should(BeNumerically("==", 0))

			b.Click("#open-btn")
			Ω("#result").Should(b.HaveInnerText("open-btn"))
			b.Click("#legend-btn")
			Ω("#result").Should(b.HaveInnerText("legend-btn"))
		})

		It("is refused by SetValue", func() {
			b.Immediate().SetValue("#locked-text", "after")
			ExpectFailures(ContainSubstring("DOM element is not enabled: #locked-text"))
			Ω(b.GetValue("#locked-text")).Should(Equal("before"))

			b.Immediate().SetValue("#locked-a", "b")
			ExpectFailures(ContainSubstring("DOM element is not enabled: #locked-a"))
			Ω(b.GetValue("#locked-a")).Should(BeNil())

			b.SetValue("#open-text", "after")
			Ω(b.GetValue("#open-text")).Should(Equal("after"))
		})
	})

	Describe("working with multi-select inputs", func() {
		It("returns the selected options as a slice of strings", func() {
			Ω(b.GetValue("#party")).Should(ConsistOf("luke", "han", "vader"))
		})

		It("returns an empty slice if no options are selected", func() {
			Ω(b.GetValue("#empty-party")).Should(BeEmpty())
		})

		Context("when setting values directly", func() {
			It("sets the appropriate options on the group correctly", func() {
				b.SetValue("#party", []string{"obi-wan", "han", "emperor"})
				Ω(b.GetValue("#party")).Should(ConsistOf("obi-wan", "han", "emperor"))

				b.SetValue("#party", []string{})
				Ω(b.GetValue("#party")).Should(BeEmpty())
			})

			It("fails fast under Immediate() if one of the options is not enabled", func() {
				b.Immediate().SetValue("#party", []string{"obi-wan", "han", "leia", "tarkin"})
				ExpectFailures(ContainSubstring("The \"leia\" option is not enabled: #party"))
			})

			It("fails if provided an invalid value", func() {
				b.Immediate().SetValue("#party", []string{"obi-wan", "han", "chewie", "tarkin"})
				ExpectFailures(ContainSubstring("The \"chewie\" option does not exist: #party"))
			})

			It("fails if provided a non-slice value", func() {
				b.Immediate().SetValue("#party", "han")
				ExpectFailures(ContainSubstring("Multi-select inputs only accept []string values: #party"))
			})
		})

		Context("when setting values as a matcher", func() {
			It("sets the appropriate options on the group correctly", func() {
				Ω("#party").Should(b.SetValue([]string{"obi-wan", "han", "emperor"}))
				Ω(b.GetValue("#party")).Should(ConsistOf("obi-wan", "han", "emperor"))

				Ω("#party").Should(b.SetValue([]string{}))
				Ω(b.GetValue("#party")).Should(BeEmpty())
			})

			It("auto-fails if one of the options is not enabled", func() {
				match, err := b.SetValue([]string{"obi-wan", "han", "leia", "tarkin"}).Match("#party")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("The \"leia\" option is not enabled: #party"))
			})

			It("fails if provided an invalid value", func() {
				match, err := b.SetValue([]string{"obi-wan", "han", "chewie", "tarkin"}).Match("#party")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("The \"chewie\" option does not exist: #party"))
			})

			It("fails if provided a non-slice value", func() {
				match, err := b.SetValue("han").Match("#party")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("Multi-select inputs only accept []string values: #party"))
			})

		})
	})

	Describe("HaveClass", func() {
		It("matches if the elements has the class", func() {
			Ω("#hidden-parent").Should(b.HaveClass("hidden"))
			Ω("#classy").Should(b.HaveClass("dog"))
			Ω("#classy").Should(b.HaveClass("cat"))
			Ω("#classy").ShouldNot(b.HaveClass("fish"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.HaveClass("foo").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("HaveText", func() {
		It("matches against the whitespace-normalized innerText", func() {
			Ω("#hello").Should(b.HaveText("Hello Biloba!"))
			Ω("#spacey-text").Should(b.HaveText("Hello there Biloba!"))
			Ω("#spacey-text").ShouldNot(b.HaveText("Hello   there\n\n        Biloba!"))
		})

		It("supports matchers", func() {
			Ω("#spacey-text").Should(b.HaveText(ContainSubstring("there Biloba")))
			Eventually("#spacey-text").Should(b.HaveText(HavePrefix("Hello there")))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.HaveText("foo").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("HaveAttribute", func() {
		It("checks attribute existence when given only a name", func() {
			Ω("#link").Should(b.HaveAttribute("href"))
			Ω("#link").Should(b.HaveAttribute("data-role"))
			Ω("#link").ShouldNot(b.HaveAttribute("data-missing"))
		})

		It("checks the attribute value when given a second argument", func() {
			Ω("#link").Should(b.HaveAttribute("href", "/about"))
			Ω("#link").Should(b.HaveAttribute("data-role", "nav"))
			Ω("#link").Should(b.HaveAttribute("href", HaveSuffix("about")))
			Ω("#link").ShouldNot(b.HaveAttribute("href", "/contact"))
		})

		It("is distinct from HaveProperty (attribute vs property)", func() {
			//the href property is resolved to an absolute URL; the attribute is the raw value
			Ω("#link").Should(b.HaveAttribute("href", "/about"))
			Ω("#link").Should(b.HaveProperty("href", HaveSuffix("/about")))
			Ω("#link").ShouldNot(b.HaveProperty("href", "/about"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.HaveAttribute("href").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))

			match, err = b.HaveAttribute("href", "/about").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("BeChecked", func() {
		It("matches checked checkboxes and radio buttons", func() {
			Ω("#red").Should(b.BeChecked())
			Ω("#blue").ShouldNot(b.BeChecked())
			Ω("input[name='appliances'][value='toaster']").Should(b.BeChecked())
			Ω("input[name='appliances'][value='stove']").ShouldNot(b.BeChecked())
		})

		It("updates as the checkbox state changes", func() {
			b.SetValue("#blue", true)
			Eventually("#blue").Should(b.BeChecked())
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.BeChecked().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("errors - in both directions - when the element has no checked property at all", func() {
			// #check-boxes is the <div> that WRAPS the checkboxes (the same mistake as selecting the
			// enclosing <label>).  It can never be checked, so reading its undefined `checked` and
			// flattening it to false would make ShouldNot(b.BeChecked()) pass forever.
			match, err := b.BeChecked().Match("#check-boxes")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(SatisfyAll(
				ContainSubstring(`<div#check-boxes> has no "checked" property`),
				ContainSubstring("did you select the label or wrapper rather than the input?"),
				ContainSubstring("selector: #check-boxes"),
			)))

			failure := ""
			g := NewGomega(func(message string, callerSkip ...int) { failure = message })
			g.Expect("#check-boxes").ShouldNot(b.BeChecked())
			Ω(failure).Should(ContainSubstring(`has no "checked" property`))
		})

		It("keeps an unchecked input a plain non-match, not an error", func() {
			// the distinction that matters: #blue IS a checkbox, it just isn't checked.  That must stay
			// an honest, error-free ShouldNot.
			match, err := b.BeChecked().Match("#blue")
			Ω(match).Should(BeFalse())
			Ω(err).ShouldNot(HaveOccurred())
			Ω("#blue").ShouldNot(b.BeChecked())

			// ...and a checked one still matches
			match, err = b.BeChecked().Match("#red")
			Ω(match).Should(BeTrue())
			Ω(err).ShouldNot(HaveOccurred())
		})
	})

	Describe("BeFocused", func() {
		It("matches the document's activeElement", func() {
			Ω("#focus-input").ShouldNot(b.BeFocused())
			b.InvokeOn("#focus-input", "focus")
			Eventually("#focus-input").Should(b.BeFocused())
			Ω("#hello").ShouldNot(b.BeFocused())
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.BeFocused().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("Blur", func() {
		It("fires the element's onBlur handler when called directly", func() {
			// blur only emits a blur event if the element is actually focused, so focus it first
			b.Focus("#blur-tracker")
			Eventually("#blur-tracker").Should(b.BeFocused())
			Ω(b.Run("window._blurFired")).Should(BeFalse())
			b.Blur("#blur-tracker")
			Eventually("window._blurFired").Should(b.EvaluateTo(true))
			Ω("#blur-tracker").ShouldNot(b.BeFocused())
		})

		It("works in the matcher form", func() {
			b.Run("window._blurFired = false")
			b.Focus("#blur-tracker")
			Eventually("#blur-tracker").Should(b.BeFocused())
			Ω(b.Run("window._blurFired")).Should(BeFalse())
			Eventually("#blur-tracker").Should(b.Blur())
			Eventually("window._blurFired").Should(b.EvaluateTo(true))
		})

		It("times out (poll-by-default) if the element never exists", func() {
			b.WithTimeout(time.Millisecond * 60).Blur("#non-existing")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching selector: #non-existing"),
			))
		})

		It("fails fast under Immediate() if the element does not exist", func() {
			b.Immediate().Blur("#non-existing")
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #non-existing"))
		})

		It("is a hard error to configure the bare-matcher form", func() {
			b.WithTimeout(time.Second).Blur()
			ExpectFailures(ContainSubstring("Blur(...) returns a matcher"))
		})

		It("returns an error when the element does not exist in the matcher form", func() {
			match, err := b.Blur().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("HaveComputedStyle", func() {
		It("matches the computed style of the element", func() {
			Ω("#styled").Should(b.HaveComputedStyle("display", "none"))
			Ω("#styled").Should(b.HaveComputedStyle("color", "rgb(255, 0, 0)"))
			Ω("#styled").Should(b.HaveComputedStyle("color", ContainSubstring("255")))
			Ω("#hello").Should(b.HaveComputedStyle("display", "block"))
			Ω("#hello").ShouldNot(b.HaveComputedStyle("display", "none"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.HaveComputedStyle("display", "none").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("GetProperty", func() {
		It("returns properties defined on the element", func() {
			Ω(b.GetProperty(".notice", "count")).Should(Equal(3.0))
			Ω(b.GetProperty(".notice", "tagName")).Should(Equal("DIV"))
			Ω(b.GetProperty(".notice", "flavor")).Should(Equal("strawberry"))
			Ω(b.GetProperty(".notice", "offsetWidth")).Should(Equal(200.0))
			Ω(b.GetProperty(".notice", "innerText")).Should(Equal("Some Text"))
			Ω(b.GetProperty(".notice", "innerText")).Should(Equal("Some Text"))
			Ω(b.GetProperty(".notice", "hidden")).Should(Equal(false))
			Ω(b.GetProperty(".notice", "dataset.name")).Should(Equal("henry"))
			Ω(b.GetProperty("#hidden-text-input", "value")).Should(Equal("my-hidden-value"))
		})

		It("converts iterables into arrays", func() {
			Ω(b.GetProperty(".notice", "classList")).Should(ConsistOf("notice"))
		})

		It("converts DOMStringMaps into objects", func() {
			Ω(b.GetProperty(".notice", "dataset")).Should(HaveKeyWithValue("name", "henry"))
		})

		It("polls until the property is defined, then returns it", func() {
			go func() {
				defer GinkgoRecover()
				<-time.After(time.Millisecond * 100)
				b.Run(`document.querySelector(".notice").late = "here"`)
			}()
			Ω(b.GetProperty(".notice", "late")).Should(Equal("here"))
		})

		It("returns nil for an undefined property wrapped in AllowMissing (no waiting)", func() {
			Ω(b.GetProperty(".notice", b.AllowMissing("floop"))).Should(BeNil())
			Ω(b.GetProperty(".notice", b.AllowMissing("dataset.name"))).Should(Equal("henry"))
		})

		It("times out for a required-but-undefined property", func() {
			b.WithTimeout(time.Millisecond*60).GetProperty(".notice", "floop")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have property \"floop\""),
			))
		})

		It("times out (poll-by-default) when the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).GetProperty("#non-existing", "tagName")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have property \"tagName\""),
			))
		})

		It("fails fast under Immediate() when the element does not exist", func() {
			Ω(b.Immediate().GetProperty("#non-existing", "tagName")).Should(BeNil())
			ExpectFailures(ContainSubstring("have property \"tagName\""))
		})
	})

	Describe("GetAttribute", func() {
		It("returns the raw attribute defined on the element", func() {
			Ω(b.GetAttribute("#link", "href")).Should(Equal("/about"))
			Ω(b.GetAttribute("#link", "data-role")).Should(Equal("nav"))
		})

		It("returns nil for an absent attribute wrapped in AllowMissing (no waiting)", func() {
			Ω(b.GetAttribute("#link", b.AllowMissing("data-missing"))).Should(BeNil())
			Ω(b.GetAttribute("#link", b.AllowMissing("href"))).Should(Equal("/about"))
		})

		It("reads the raw attribute, not the resolved property", func() {
			//the href property is resolved to an absolute URL; the attribute is the raw value
			Ω(b.GetAttribute("#link", "href")).Should(Equal("/about"))
			Ω(b.GetProperty("#link", "href")).Should(HaveSuffix("/about"))
		})

		It("times out for a required-but-absent attribute", func() {
			b.WithTimeout(time.Millisecond*60).GetAttribute("#link", "data-missing")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have attribute \"data-missing\""),
			))
		})

		It("times out (poll-by-default) when the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).GetAttribute("#non-existing", "href")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have attribute \"href\""),
			))
		})

		It("fails fast under Immediate() when the element does not exist", func() {
			Ω(b.Immediate().GetAttribute("#non-existing", "href")).Should(BeNil())
			ExpectFailures(ContainSubstring("have attribute \"href\""))
		})
	})

	Describe("GetJSONAttribute and HaveJSONAttribute", func() {
		It("decodes a JSON attribute into a struct", func() {
			var state struct {
				Open   bool     `json:"open"`
				Count  int      `json:"count"`
				Labels []string `json:"labels"`
			}
			b.GetJSONAttribute("#widget", "data-widget-state", &state)
			Ω(state.Open).Should(BeTrue())
			Ω(state.Count).Should(Equal(3))
			Ω(state.Labels).Should(ConsistOf("a", "b"))
		})

		It("decodes into a map too", func() {
			var m map[string]any
			b.GetJSONAttribute("#widget", "data-widget-state", &m)
			Ω(m).Should(HaveKeyWithValue("count", 3.0))
		})

		It("polls until the attribute is present and valid, tolerating a re-render", func() {
			b.Run("setTimeout(() => document.getElementById('widget-mutate').click(), 40)")
			var m map[string]any
			// poll until the mutation has landed (count flips 3 -> 7)
			Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("count", 7.0)))
			b.GetJSONAttribute("#widget", "data-widget-state", &m)
			Ω(m).Should(HaveKeyWithValue("open", false))
		})

		It("matches with a composed matcher", func() {
			Eventually("#widget").Should(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("open", true)))
			Expect("#widget").NotTo(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("open", false)))
		})

		It("says the attribute was never set when every attempt found it absent", func() {
			// The sub-matcher never runs, and Gomega's composites crash rendering a FailureMessage for a
			// Match they never saw.
			failure := ""
			g := NewGomega(func(message string, callerSkip ...int) { failure = message })
			g.Eventually("#widget").WithTimeout(150 * time.Millisecond).Should(b.HaveJSONAttribute("data-not-there", SatisfyAll(HaveKey("open"))))
			Ω(failure).ShouldNot(ContainSubstring("Failed to render failure message"))
			Ω(failure).Should(ContainSubstring(`#widget had no "data-not-there" attribute`))
		})

		It("times out (poll-by-default) when the element never exists", func() {
			var m map[string]any
			b.WithTimeout(time.Millisecond*60).GetJSONAttribute("#non-existing", "data-widget-state", &m)
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have JSON-parseable attribute"),
			))
		})
	})

	Describe("HaveDistinctCount", func() {
		It("counts distinct attribute values across matches", func() {
			Expect(".mark").To(b.HaveCount(4))
			Expect(".mark").To(b.HaveDistinctCount("data-key", 3))
			Eventually(".mark").Should(b.HaveDistinctCount("data-key", BeNumerically("<", 4)))
		})

		It("does not match the wrong count", func() {
			Expect(".mark").NotTo(b.HaveDistinctCount("data-key", 4))
		})
	})

	Describe("GetAttributes", func() {
		It("returns the requested raw attributes defined on the element", func() {
			a := b.GetAttributes("#link", "href", "data-role")
			Ω(a.GetString("href")).Should(Equal("/about"))
			Ω(a.GetString("data-role")).Should(Equal("nav"))
		})

		It("returns nil for absent attributes wrapped in AllowMissing", func() {
			a := b.GetAttributes("#link", "href", b.AllowMissing("data-missing"))
			Ω(a.GetString("href")).Should(Equal("/about"))
			Ω(a.Get("data-missing")).Should(BeNil())
		})

		It("fails if no attributes are requested", func() {
			b.GetAttributes("#link")
			ExpectFailures("GetAttributes requires at least one attribute to fetch")
		})

		It("times out for a required-but-absent attribute", func() {
			b.WithTimeout(time.Millisecond*60).GetAttributes("#link", "href", "data-missing")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have attributes href, data-missing"),
			))
		})

		It("times out (poll-by-default) when the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).GetAttributes("#non-existing", "href")
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("fails fast under Immediate() when the element does not exist", func() {
			Ω(b.Immediate().GetAttributes("#non-existing", "href")).Should(BeNil())
			ExpectFailures(ContainSubstring("have attributes href"))
		})
	})

	Describe("HaveProperty", func() {
		It("checks property existence when not passed a second argument", func() {
			Ω(".notice").Should(b.HaveProperty("count"))
			Ω(".notice").Should(b.HaveProperty("classList"))
			Ω(".notice").ShouldNot(b.HaveProperty("non-existing"))
		})

		It("returns properties defined on the element", func() {
			Ω(".notice").Should(b.HaveProperty("count", 3.0))
			Ω(".notice").Should(b.HaveProperty("tagName", "DIV"))
			Ω(".notice").Should(b.HaveProperty("flavor", "strawberry"))
			Ω(".notice").Should(b.HaveProperty("offsetWidth", 200.0))
			Ω(".notice").Should(b.HaveProperty("innerText", "Some Text"))
			Ω(".notice").Should(b.HaveProperty("innerText", "Some Text"))
			Ω(".notice").Should(b.HaveProperty("hidden", false))
			Ω(".notice").ShouldNot(b.HaveProperty("floop", "any"))
			Ω(".notice").Should(b.HaveProperty("classList", ConsistOf("notice")))
			Ω(".notice").Should(b.HaveProperty("dataset", HaveKeyWithValue("name", "henry")))
			Ω(".notice").Should(b.HaveProperty("dataset.name", "henry"))
			Ω("#hidden-text-input").Should(b.HaveProperty("value", "my-hidden-value"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.HaveProperty("tagName", "any").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

	})

	Describe("SetProperty", func() {
		It("modifies properties set on dom elements", func() {
			Ω(".notice").Should(b.HaveProperty("count", 3.0))
			b.SetProperty(".notice", "count", 7.0)
			Ω(".notice").Should(b.HaveProperty("count", 7.0))

			Ω(".notice").Should(b.BeVisible())
			Ω(".notice").Should(b.SetProperty("hidden", true))
			Eventually(".notice").ShouldNot(b.BeVisible())

			Ω(".notice").Should(b.HaveProperty("dataset.name", "henry"))
			b.SetProperty(".notice", "dataset.name", "bob")
			Ω(".notice").Should(b.HaveProperty("dataset.name", "bob"))

			Ω(".notice").ShouldNot(b.HaveProperty("dataset.age"))
			b.SetProperty(".notice", "dataset.age", 17.0)
			Ω(".notice").Should(b.HaveProperty("dataset.age", "17"))

			Ω("#hidden-text-input").Should(b.HaveProperty("value", "my-hidden-value"))
			b.SetProperty("#hidden-text-input", "value", "new-hidden-value")
			Ω("#hidden-text-input").Should(b.HaveProperty("value", "new-hidden-value"))
		})

		It("returns an error when the property chain can't be traversed", func() {
			b.Immediate().SetProperty(".notice", "foo.bar", "baz")
			ExpectFailures(ContainSubstring("could not resolve property component \".foo\": .notice"))
		})

		It("times out (poll-by-default) when the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).SetProperty("#non-existing", "foo", "bar")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching selector: #non-existing"),
			))
		})

		It("fails fast under Immediate() when the element does not exist", func() {
			b.Immediate().SetProperty("#non-existing", "foo", "bar")
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #non-existing"))
		})

		It("is a hard error to configure the bare-matcher form", func() {
			b.WithTimeout(time.Second).SetProperty("foo", "bar")
			ExpectFailures(ContainSubstring("SetProperty(...) returns a matcher"))
		})

		It("returns an error when the element does not exist in the matcher form", func() {
			match, err := b.SetProperty("tagName", "any").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("CurrentPropertyForEach", func() {
		It("fetches the requested property from all elements matching the selector", func() {
			values := b.CurrentPropertyForEach("input[type='radio'][name='appliances']", "value")
			Expect(values).To(HaveExactElements("toaster", "stove", "microwave"))

			values = b.CurrentPropertyForEach(b.XPath("div").WithID("check-boxes").Descendant("input").WithAttr("type", "checkbox"), "id")
			Expect(values).To(HaveExactElements("red", "blue", "yellow", "green"))

			values = b.CurrentPropertyForEach(".notice", "dataset.name")
			Expect(values).To(HaveExactElements("henry", "bob", BeNil()))
		})

		It("returns an empty array when no elements are found", func() {
			values := b.CurrentPropertyForEach("#non-existing", "href")
			Expect(values).To(BeEmpty())
		})

		It("returns nil values for elements that are found but don't have the property", func() {
			values := b.CurrentPropertyForEach("input[type='radio'][name='appliances']", "href")
			Expect(values).To(HaveExactElements(BeNil(), BeNil(), BeNil()))
		})
	})

	Describe("CurrentAttributeForEach", func() {
		It("fetches the requested attribute from all elements matching the selector", func() {
			values := b.CurrentAttributeForEach(".notice", "magic")
			Expect(values).To(HaveExactElements("on", "on", "off"))

			values = b.CurrentAttributeForEach(".notice", "data-name")
			Expect(values).To(HaveExactElements("henry", "bob", BeNil()))
		})

		It("returns an empty array when no elements are found", func() {
			values := b.CurrentAttributeForEach("#non-existing", "href")
			Expect(values).To(BeEmpty())
		})

		It("returns nil values for elements that are found but don't have the attribute", func() {
			values := b.CurrentAttributeForEach("input[type='radio'][name='appliances']", "data-missing")
			Expect(values).To(HaveExactElements(BeNil(), BeNil(), BeNil()))
		})
	})

	Describe("SetPropertyForEachImmediately", func() {
		It("sets the specified property to the same value on any matching elements", func() {
			Expect("#check-boxes input[type='checkbox']").To(b.EachHaveProperty("checked", true, false, false, false))
			b.SetPropertyForEachImmediately("#check-boxes input[type='checkbox']", "checked", true)
			Expect("#check-boxes input[type='checkbox']").To(b.EachHaveProperty("checked", true, true, true, true))

			Expect(".notice").To(b.EachHaveProperty("dataset.name", "henry", "bob", nil))
			b.SetPropertyForEachImmediately(".notice", "dataset.name", "John")
			Expect(".notice").To(b.EachHaveProperty("dataset.name", HaveEach("John")))
		})

		It("does nothing if no elements match", func() {
			b.SetPropertyForEachImmediately(".non-existing", "href", "http://example.com")
		})

		It("fails if a property can't be set because of delimiter issues", func() {
			b.SetPropertyForEachImmediately("li", "foo.bar", 3)
			ExpectFailures("Failed to set property \"foo.bar\" for each:\ncould not resolve property component \".foo\": li")
		})
	})

	Describe("EachHaveProperty", func() {
		It("simply asserts that the property is defined if it is only passed in a property", func() {
			Expect("#party optgroup[label='Heros'] option").To(b.EachHaveProperty("value"))
			Expect(".notice").NotTo(b.EachHaveProperty("data-name"))

			Expect(".non-existing").NotTo(b.EachHaveProperty("href"))
		})

		It("verifies that the returned values all match the expected properties if provided", func() {
			Expect(".notice").To(b.EachHaveProperty("dataset.name", "henry", "bob", nil))
		})

		It("uses the passed-in matcher if there is only one argument", func() {
			Expect(".notice").To(b.EachHaveProperty("dataset.name", ContainElement("bob")))
			Expect(".notice").NotTo(b.EachHaveProperty("dataset.name", ContainElement("john")))
			Expect("input").To(b.EachHaveProperty("tagName", HaveEach("INPUT")))
		})

		It("captures the values off the existence-only form too", func() {
			// the existence-only form used to leave a Capture target at its zero value - a vacuity in
			// the very feature built to fix vacuities.  It now hands back the same slice the
			// value-matching form does.
			var texts []string
			Ω("#list li").Should(b.EachHaveProperty("innerText").Capture(&texts))
			Ω(texts).Should(Equal([]string{"First Things", "Second Things", "Third Things"}))

			var viaValues []string
			Ω("#list li").Should(b.EachHaveProperty("innerText", ContainElement("First Things")).Capture(&viaValues))
			Ω(viaValues).Should(Equal(texts))

			// nothing is captured when the matcher does not match
			var untouched []string
			Ω(".notice").ShouldNot(b.EachHaveProperty("dataset.name").Capture(&untouched))
			Ω(untouched).Should(BeEmpty())
		})

		It("still tells 'undefined' apart from 'defined but null'", func() {
			// the third .notice has no data-name AT ALL: the value form reports it as nil, but the
			// existence-only form must still fail - undefined is not "defined but null"...
			Ω(".notice").Should(b.EachHaveProperty("dataset.name", "henry", "bob", nil))
			Ω(".notice").ShouldNot(b.EachHaveProperty("dataset.name"))

			// ...while onclick IS defined on every element and is null until a handler is assigned, so
			// the existence-only form passes and captures the nulls
			var handlers []any
			Ω("#list li").Should(b.EachHaveProperty("onclick").Capture(&handlers))
			Ω(handlers).Should(HaveExactElements(BeNil(), BeNil(), BeNil()))
		})

		It("fails (does not pass vacuously) when no elements match the selector", func() {
			// the defined-form fails on empty...
			mDefined := b.EachHaveProperty("href")
			Expect(".non-existing").NotTo(mDefined)
			Expect(mDefined.FailureMessage(".non-existing")).To(ContainSubstring("Expected at least one element to match .non-existing, but none did"))
			// ...and so does the value-matcher form, even when the value matcher would itself accept an empty slice
			mValue := b.EachHaveProperty("href", BeEmpty())
			Expect(".non-existing").NotTo(mValue)
			Expect(mValue.FailureMessage(".non-existing")).To(ContainSubstring("Expected at least one element to match .non-existing, but none did"))
		})

		It("does NOT convert to []string the way EachHaveInnerText/EachHaveTextContent do - this is deliberate, not a bug to fix", func() {
			// the generic form hands the sub-matcher the raw []any Chrome returns, so Equal([]string{...})
			// always fails here even though the values render identically...
			Expect("#list li").NotTo(b.EachHaveProperty("innerText", Equal([]string{"First Things", "Second Things", "Third Things"})))
			// ...while the element-wise HaveExactElements still passes, because it does not care about the
			// slice's dynamic type
			Expect("#list li").To(b.EachHaveProperty("innerText", HaveExactElements("First Things", "Second Things", "Third Things")))
		})
	})

	Describe("GetProperties", func() {
		It("returns the requested properties defined on the element", func() {
			// disabled is not a property of a <div>, so it must be AllowMissing (it comes back nil) - a
			// plain required "disabled" would block the two-axis poll forever
			p := b.GetProperties(".notice", "count", b.AllowMissing("disabled"), "tagName", "flavor", "dataset.name", "classList", "innerText", "dataset", b.AllowMissing("nonExisting"), b.AllowMissing("foo.bar.baz"))
			Expect(p["count"]).To(Equal(3.0))
			Expect(p.GetInt("count")).To(Equal(3))
			Expect(p.GetBool("disabled")).To(Equal(false))
			Expect(p["tagName"]).To(Equal("DIV"))
			Expect(p["flavor"]).To(Equal("strawberry"))
			Expect(p["dataset.name"]).To(Equal("henry"))
			Expect(p["dataset"]).To(HaveKeyWithValue("name", "henry"))
			Expect(p.GetStringSlice("classList")).To(Equal([]string{"notice"}))
			Expect(p["innerText"]).To(Equal("Some Text"))
			Expect(p["nonExisting"]).To(BeNil())
			Expect(p["foo.bar.baz"]).To(BeNil())
			Expect(p.Get("blah")).To(BeNil())
		})

		It("polls until every required property is defined, then returns them all", func() {
			go func() {
				defer GinkgoRecover()
				<-time.After(time.Millisecond * 100)
				b.Run(`document.querySelector(".notice").late = "here"`)
			}()
			p := b.GetProperties(".notice", "count", "late")
			Expect(p["count"]).To(Equal(3.0))
			Expect(p["late"]).To(Equal("here"))
		})

		It("times out for a required-but-undefined property", func() {
			b.WithTimeout(time.Millisecond*60).GetProperties(".notice", "count", "floop")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have properties count, floop"),
			))
		})

		It("fails if no properties are requested", func() {
			b.GetProperties(".notice")
			ExpectFailures("GetProperties requires at least one property to fetch")
		})

		It("times out (poll-by-default) when the element does not exist", func() {
			b.WithTimeout(time.Millisecond*60).GetProperties("#non-existing", "tagName", "classList")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("have properties tagName, classList"),
			))
		})

		It("fails fast under Immediate() when the element does not exist", func() {
			Ω(b.Immediate().GetProperties("#non-existing", "tagName", "classList")).Should(BeNil())
			ExpectFailures(ContainSubstring("have properties tagName, classList"))
		})
	})

	Describe("CurrentPropertiesForEach", func() {
		It("returns all the requested properties defined on all matched elements", func() {
			p := b.CurrentPropertiesForEach(".notice", "count", "disabled", "tagName", "flavor", "dataset.name", "classList", "innerText", "dataset", "nonExisting", "foo.bar.baz")
			Expect(p).To(HaveLen(3))
			Expect(p[0]["count"]).To(Equal(3.0))
			Expect(p[0].GetInt("count")).To(Equal(3))
			Expect(p[0].GetBool("disabled")).To(Equal(false))
			Ω(p.GetInt("count")).Should(Equal([]int{3, 0, 0}))
			Ω(p.GetBool("disabled")).Should(Equal([]bool{false, false, false}))
			Ω(p.GetString("tagName")).Should(Equal([]string{"DIV", "DIV", "DIV"}))
			Ω(p.GetString("flavor")).Should(Equal([]string{"strawberry", "", ""}))
			Ω(p.GetString("dataset.name")).Should(Equal([]string{"henry", "bob", ""}))
			Ω(p.GetStringSlice("classList")).Should(Equal([][]string{{"notice"}, {"notice"}, {"notice", "anon"}}))
			Ω(p.GetString("innerText")).Should(Equal([]string{"Some Text", "Some Other Text", "Nameless"}))
			Ω(p.Get("dataset")).Should(HaveExactElements(
				HaveKeyWithValue("name", "henry"),
				HaveKeyWithValue("name", "bob"),
				BeEmpty(),
			))
			Ω(p.GetString("nonExisting")).Should(HaveEach(""))
			Ω(p.GetString("foo.bar.baz")).Should(HaveEach(""))
			Ω(p.GetInt("floop")).Should(HaveEach(0))
			Ω(p.GetString("floop")).Should(HaveEach(""))
			Ω(p.GetStringSlice("floop")).Should(HaveEach([]string{}))
			Ω(p.Get("floop")).Should(HaveLen(3))
		})

		It("fails if no properties are requested when the element does not exist", func() {
			b.CurrentPropertiesForEach(".notice")
			ExpectFailures("CurrentPropertiesForEach requires at least one property to fetch")
		})

		It("returns an empty slice if no element is found", func() {
			Ω(b.CurrentPropertiesForEach("#non-existing", "tagName", "classList")).Should(HaveLen(0))
		})
	})

	Describe("CurrentAttributesForEach", func() {
		It("returns a snapshot of all the requested raw attributes for all matched elements", func() {
			p := b.CurrentAttributesForEach(".notice", "magic", "data-name", "data-missing")
			Expect(p).To(HaveLen(3))
			Ω(p.GetString("magic")).Should(Equal([]string{"on", "on", "off"}))
			// absent attributes come back as nil for that element (no AllowMissing axis, no poll)
			Ω(p.Get("data-name")).Should(HaveExactElements("henry", "bob", BeNil()))
			Ω(p.GetString("data-name")).Should(Equal([]string{"henry", "bob", ""}))
			Ω(p.Get("data-missing")).Should(HaveExactElements(BeNil(), BeNil(), BeNil()))
		})

		It("fails if no attributes are requested", func() {
			b.CurrentAttributesForEach(".notice")
			ExpectFailures("CurrentAttributesForEach requires at least one attribute to fetch")
		})

		It("returns an empty slice if no element is found (it does not poll)", func() {
			Ω(b.CurrentAttributesForEach("#non-existing", "href", "data-role")).Should(HaveLen(0))
		})
	})

	Describe("Click", func() {
		Context("when called directly (poll-by-default)", func() {
			It("...clicks things", func() {
				b.Click("#increment")
				Ω("#counter-input").Should(b.HaveValue("1"))
				b.Click("#increment")
				Ω("#counter-input").Should(b.HaveValue("2"))
				b.Click("#decrement")
				Ω("#counter-input").Should(b.HaveValue("1"))

				b.Click("#blue")
				Ω("#checked-color").Should(b.HaveInnerText("purple"))
			})

			It("polls until the element appears, then clicks it", func() {
				go func() {
					defer GinkgoRecover()
					<-time.After(time.Millisecond * 200)
					b.Run(`document.querySelector("#increment").id = "delayed-increment"`)
				}()
				b.Click("#delayed-increment")
				Ω("#counter-input").Should(b.HaveValue("1"))
			})

			It("times out (rather than failing immediately) if the element never exists", func() {
				b.WithTimeout(time.Millisecond * 60).Click("#non-existing")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("could not find DOM element matching selector: #non-existing"),
				))
			})

			It("times out if the element stays invisible", func() {
				b.WithTimeout(time.Millisecond * 60).Click("#hidden-button")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("DOM element is not visible: #hidden-button"),
				))
			})

			It("times out if the element stays disabled", func() {
				b.WithTimeout(time.Millisecond * 60).Click("#decrement")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("DOM element is not enabled: #decrement"),
				))
			})
		})

		Context("when made Immediate() (the fail-fast escape hatch)", func() {
			It("clicks an actionable element once", func() {
				b.Immediate().Click("#increment")
				Ω("#counter-input").Should(b.HaveValue("1"))
			})

			It("fails fast if the element does not exist", func() {
				b.Immediate().Click("#non-existing")
				ExpectFailures(ContainSubstring("could not find DOM element matching selector: #non-existing"))
			})

			It("fails fast if the element is not visible", func() {
				b.Immediate().Click("#hidden-button")
				ExpectFailures(ContainSubstring("DOM element is not visible: #hidden-button"))
			})

			It("fails fast if the element is not enabled", func() {
				b.Immediate().Click("#decrement")
				ExpectFailures(ContainSubstring("DOM element is not enabled: #decrement"))
			})
		})

		Context("when configured but resolving to the bare-matcher form", func() {
			It("is a hard error to configure the matcher", func() {
				b.WithTimeout(time.Second).Click()
				ExpectFailures(ContainSubstring("click(...) returns a matcher"))
			})

			It("rejects Immediate() on the matcher form too", func() {
				b.Immediate().Click()
				ExpectFailures(ContainSubstring("click(...) returns a matcher"))
			})
		})

		Context("when used as a matcher", func() {
			It("clicks just once", func() {
				Eventually("#increment").Should(b.Click())
				Ω("#counter-input").Should(b.HaveValue("1"))
			})

			It("retries when called in an eventually", func() {
				go func() {
					<-time.After(time.Millisecond * 200)
					b.Click("#increment")
					b.Click("#increment")
				}()
				Eventually("#decrement").Should(b.Click())
				Eventually("#counter-input").Should(b.HaveValue("1"))
			})

			It("returns an error when the element does not exist", func() {
				match, err := b.Click().Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
			})

			It("returns an error when the element is not visible", func() {
				match, err := b.Click().Match("#hidden-button")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("DOM element is not visible: #hidden-button"))
			})

			It("returns an error when the element is not enabled", func() {
				match, err := b.Click().Match("#decrement")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("DOM element is not enabled: #decrement"))
			})
		})
	})

	Describe("ClickEachImmediately", func() {
		It("clicks on all matching elements - but only if they turn out to be clickable", func() {
			Ω("#red").Should(b.HaveValue(true))
			Ω("#blue").Should(b.HaveValue(false))
			Ω("#yellow").Should(b.HaveValue(false))
			Ω("#green").Should(b.HaveValue(false))
			b.ClickEachImmediately("[type='checkbox']")
			Ω("#red").Should(b.HaveValue(false))
			Ω("#blue").Should(b.HaveValue(true))
			Ω("#yellow").Should(b.HaveValue(false)) //disabled
			Ω("#green").Should(b.HaveValue(false))  //hidden
		})
	})

	Describe("DblClick", func() {
		Context("when called directly", func() {
			It("fires two clicks plus a dblclick", func() {
				b.DblClick("#dbl-btn")
				Ω("#dbl-clicks").Should(b.HaveInnerText("2"))
				Ω("#dbl-dblclicks").Should(b.HaveInnerText("1"))
			})

			It("times out if the element never exists", func() {
				b.WithTimeout(time.Millisecond * 60).DblClick("#non-existing")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("could not find DOM element matching selector: #non-existing"),
				))
			})

			It("fails fast when Immediate() if the element is not enabled", func() {
				b.Immediate().DblClick("#disabled-dbl-btn")
				ExpectFailures(ContainSubstring("DOM element is not enabled: #disabled-dbl-btn"))
			})
		})

		Context("when used as a matcher", func() {
			It("double-clicks when polled", func() {
				Eventually("#dbl-btn").Should(b.DblClick())
				Ω("#dbl-dblclicks").Should(b.HaveInnerText("1"))
			})

			It("returns an error when the element does not exist", func() {
				match, err := b.DblClick().Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
			})
		})
	})

	Describe("RightClick", func() {
		Context("when called directly", func() {
			It("fires a contextmenu event", func() {
				b.RightClick("#ctx-btn")
				Ω("#ctx-result").Should(b.HaveInnerText("menu"))
			})

			It("times out if the element never exists", func() {
				b.WithTimeout(time.Millisecond * 60).RightClick("#non-existing")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("could not find DOM element matching selector: #non-existing"),
				))
			})
		})

		Context("when used as a matcher", func() {
			It("right-clicks when polled", func() {
				Eventually("#ctx-btn").Should(b.RightClick())
				Ω("#ctx-result").Should(b.HaveInnerText("menu"))
			})
		})
	})

	Describe("DragTo", func() {
		It("drags the source onto the target", func() {
			b.DragTo("#drag-src", "#drop-zone")
			Ω("#drop-result").Should(b.HaveInnerText("dropped"))
		})

		It("drags when polled as a matcher (the subject is the source)", func() {
			Eventually("#drag-src").Should(b.DragTo("#drop-zone"))
			Ω("#drop-result").Should(b.HaveInnerText("dropped"))
		})

		It("polls both sides: waits for a late-arriving target", func() {
			go func() {
				defer GinkgoRecover()
				<-time.After(time.Millisecond * 200)
				b.Run(`document.querySelector("#drop-zone").id = "late-drop-zone"`)
			}()
			b.DragTo("#drag-src", "#late-drop-zone")
			Ω("#drop-result").Should(b.HaveInnerText("dropped"))
		})

		It("times out (poll-by-default) if the source never exists", func() {
			b.WithTimeout(time.Millisecond*60).DragTo("#non-existing", "#drop-zone")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching selector: #non-existing"),
			))
		})

		It("times out (poll-by-default) if the target never exists", func() {
			b.WithTimeout(time.Millisecond*60).DragTo("#drag-src", "#non-existing")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching target selector: #non-existing; source: #drag-src"),
			))
		})

		It("fails fast under Immediate() if the source element does not exist", func() {
			b.Immediate().DragTo("#non-existing", "#drop-zone")
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #non-existing"))
		})

		It("fails fast under Immediate() if the target element does not exist", func() {
			b.Immediate().DragTo("#drag-src", "#non-existing")
			ExpectFailures(ContainSubstring("could not find DOM element matching target selector: #non-existing; source: #drag-src"))
		})

		It("is a hard error to configure the bare-matcher form", func() {
			b.WithTimeout(time.Second).DragTo("#drop-zone")
			ExpectFailures(ContainSubstring("DragTo(...) returns a matcher"))
		})
	})

	Describe("Click with b.At(offset)", func() {
		It("clicks the element at the requested offset from its top-left corner", func() {
			b.Click("#click-pad", b.At(30, 40))
			Ω("#click-pad-result").Should(b.HaveInnerText("30,40"))
		})

		It("honors the offset in the matcher form too", func() {
			Eventually("#click-pad").Should(b.Click(b.At(30, 40)))
			Ω("#click-pad-result").Should(b.HaveInnerText("30,40"))
		})

		It("times out if the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).Click("#non-existing", b.At(30, 40))
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching selector: #non-existing"),
			))
		})
	})

	Describe("ScrollWheel", func() {
		It("fires the wheel handler and scrolls the element", func() {
			Ω(b.GetProperty("#scroll-box", "scrollTop")).Should(BeEquivalentTo(0))
			b.ScrollWheel("#scroll-box", 0, 200)
			Ω("#wheel-result").Should(b.HaveInnerText("wheeled"))
			Ω(b.GetProperty("#scroll-box", "scrollTop")).Should(BeEquivalentTo(200))
		})

		It("times out (poll-by-default) if the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).ScrollWheel("#non-existing", 0, 200)
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching selector: #non-existing"),
			))
		})

		It("fails fast under Immediate() if the element does not exist", func() {
			b.Immediate().ScrollWheel("#non-existing", 0, 200)
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #non-existing"))
		})

		It("is a hard error to configure the bare-matcher form", func() {
			b.WithTimeout(time.Second).ScrollWheel(0, 200)
			ExpectFailures(ContainSubstring("ScrollWheel(...) returns a matcher"))
		})

		It("returns a matcher when under-applied, polling until the element is present", func() {
			Ω(b.GetProperty("#scroll-box", "scrollTop")).Should(BeEquivalentTo(0))
			Eventually("#scroll-box").Should(b.ScrollWheel(0, 200))
			Ω("#wheel-result").Should(b.HaveInnerText("wheeled"))
			Ω(b.GetProperty("#scroll-box", "scrollTop")).Should(BeEquivalentTo(200))
		})

		It("fails the matcher when the deltas are not numeric", func() {
			b.ScrollWheel("not-a-delta", "nope")
			ExpectFailures("ScrollWheel requires numeric deltaX and deltaY")
		})
	})

	Describe("MiddleClick", func() {
		Context("when called directly", func() {
			It("fires an auxclick event", func() {
				b.MiddleClick("#aux-btn")
				Ω("#aux-result").Should(b.HaveInnerText("middle"))
			})

			It("times out if the element never exists", func() {
				b.WithTimeout(time.Millisecond * 60).MiddleClick("#non-existing")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("could not find DOM element matching selector: #non-existing"),
				))
			})
		})

		Context("when used as a matcher", func() {
			It("middle-clicks when polled", func() {
				Eventually("#aux-btn").Should(b.MiddleClick())
				Ω("#aux-result").Should(b.HaveInnerText("middle"))
			})

			It("returns an error when the element does not exist", func() {
				match, err := b.MiddleClick().Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
			})
		})
	})

	Describe("Click with modifier options", func() {
		It("clicks with a single modifier", func() {
			b.Click("#mod-btn", b.Shift())
			Ω("#mod-result").Should(b.HaveInnerText("shift"))
		})

		It("clicks with multiple modifiers", func() {
			b.Click("#mod-btn", b.Shift(), b.Meta())
			Ω("#mod-result").Should(b.HaveInnerText("shift+meta"))
		})

		It("clicks with no modifiers (the native fast path)", func() {
			b.Click("#mod-btn")
			Ω("#mod-result").Should(b.HaveInnerText("none"))
		})

		It("carries modifiers through the matcher form", func() {
			Eventually("#mod-btn").Should(b.Click(b.Ctrl(), b.Alt()))
			Ω("#mod-result").Should(b.HaveInnerText("control+alt"))
		})

		It("combines an offset and modifiers on the same click", func() {
			b.Click("#mod-btn", b.At(2, 2), b.Shift())
			Ω("#mod-result").Should(b.HaveInnerText("shift"))
		})

		It("times out if the element never exists", func() {
			b.WithTimeout(time.Millisecond*60).Click("#non-existing", b.Shift())
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("could not find DOM element matching selector: #non-existing"),
			))
		})

		It("auto-fails when handed a non-option in the option position", func() {
			b.Click("#mod-btn", "oops")
			ExpectFailures(ContainSubstring("expected a selector or a biloba pointer option"))
		})
	})

	Describe("Tap", func() {
		Context("when called directly", func() {
			It("fires a touchend event", func() {
				b.Tap("#tap-btn")
				Ω("#tap-result").Should(b.HaveInnerText("tapped"))
			})

			It("times out if the element never exists", func() {
				b.WithTimeout(time.Millisecond * 60).Tap("#non-existing")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("could not find DOM element matching selector: #non-existing"),
				))
			})
		})

		Context("when used as a matcher", func() {
			It("taps when polled", func() {
				Eventually("#tap-btn").Should(b.Tap())
				Ω("#tap-result").Should(b.HaveInnerText("tapped"))
			})

			It("returns an error when the element does not exist", func() {
				match, err := b.Tap().Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
			})
		})
	})

	Describe("invokeOn and invokeOnEach", func() {
		It("invokes the requested function on the selected dom element", func() {
			b.InvokeOn("#increment", "click")
			Ω("#counter-input").Should(b.HaveValue("1"))

			checked := b.CurrentPropertiesForEach(".clickable[type='checkbox']", "checked").GetBool("checked")
			b.InvokeOnEachImmediately(".clickable[type='checkbox']", "click")
			newChecked := b.CurrentPropertiesForEach(".clickable[type='checkbox']", "checked").GetBool("checked")
			for i := range checked {
				Ω(newChecked[i]).Should(Equal(!checked[i]))
			}

			b.InvokeOn(".notice", "append", " I Can Add To")
			Ω(".notice").Should(b.HaveInnerText("Some Text I Can Add To"))

			texts := b.CurrentInnerTextForEach("li")
			b.InvokeOnEachImmediately("li", "append", "!")
			newTexts := b.CurrentInnerTextForEach("li")
			for i := range texts {
				Ω(newTexts[i]).Should(Equal(texts[i] + "!"))
			}

			result := b.InvokeOn(".notice", "getAttributeNames")
			Ω(result).Should(ConsistOf("class", "magic", "data-name"))

			initial := b.InvokeOnEachImmediately(".notice", "getAttribute", "magic")
			Ω(initial).Should(HaveExactElements("on", "on", "off"))
			b.InvokeOnEachImmediately(".notice", "setAttribute", "magic", "on")
			subsequent := b.InvokeOnEachImmediately(".notice", "getAttribute", "magic")
			Ω(subsequent).Should(HaveExactElements("on", "on", "on"))
		})

		It("polls until the element appears, then invokes on it", func() {
			go func() {
				defer GinkgoRecover()
				<-time.After(time.Millisecond * 100)
				b.Run(`document.querySelector("#increment").id = "delayed-increment"`)
			}()
			b.InvokeOn("#delayed-increment", "click")
			Ω("#counter-input").Should(b.HaveValue("1"))
		})

		It("times out (poll-by-default) if the dom element does not exist", func() {
			b.WithTimeout(time.Millisecond*60).InvokeOn("#non-existing", "click")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("respond to \"click\""),
			))

			b.InvokeOnEachImmediately("#non-existing", "click") // does nothing
		})

		It("fails fast (does not poll) if the function does not exist", func() {
			b.Immediate().InvokeOn(".notice", "encabulate")
			ExpectFailures(ContainSubstring("element does not implement \"encabulate\": .notice"))

			b.InvokeOnEachImmediately(".notice", "encabulate") // does nothing
		})
	})

	Describe("invokeWith and invokeWithEach", func() {
		It("invokes the passed in script passing it the node and any additional arguments", func() {
			count := b.Count("ol li")
			r := b.InvokeWith("ol", "(n) => { li = document.createElement('li'); li.innerText = 'new' ; n.appendChild(li); return 'done' }")
			Ω(r).Should(Equal("done"))
			Ω(b.Count("ol li")).Should(Equal(count + 1))

			b.InvokeWith("ol", "(n, text) => { li = document.createElement('li'); li.innerText = text ; n.appendChild(li)}", "yet another")
			Ω(b.Count("ol li")).Should(Equal(count + 2))
			Ω(b.XPath("ol").Descendant("li").Last()).Should(b.HaveInnerText("yet another"))

			r = b.InvokeWithEachImmediately(".notice", "(n) => n.dataset.name ? n.dataset.name + '!' : 'who?'")
			Ω(r).Should(ConsistOf("henry!", "bob!", "who?"))

			Ω(b.CurrentPropertiesForEach(".notice", "count").GetInt("count")).Should(HaveExactElements(3, 0, 0))
			b.InvokeWithEachImmediately(".notice", "(n, count) => n.count = n.count || count", 17)
			Ω(b.CurrentPropertiesForEach(".notice", "count").GetInt("count")).Should(HaveExactElements(3, 17, 17))
		})

		It("times out (poll-by-default) if the dom element does not exist", func() {
			b.WithTimeout(time.Millisecond*60).InvokeWith("#non-existing", "(n) => 1")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("be invokable"),
			))

			r := b.InvokeOnEachImmediately("#non-existing", "(n) => 1") // does nothing
			Ω(r).Should(BeEmpty())
		})
	})

	Describe("using xpath selectors", func() {
		It("uses the first element returned by the xpath selector", func() {
			b.Click(b.XPath("button").WithText("Increment"))
			Ω("#counter-input").Should(b.HaveValue("1"))
			Ω(b.XPath("button").WithID("decrement")).Should(b.Click())
			Ω(b.XPath().WithID("counter").FollowingSibling("input")).Should(b.HaveValue("0"))
			b.Click(b.XPath("button").WithText("Increment"))
			Ω(b.XPath().WithID("counter-input"))
		})

		It("errors when the element does not exist", func() {
			b.Immediate().Click(b.XPath("button").WithText("nope"))
			ExpectFailures("\ncould not find DOM element matching selector: //button[text()=\"nope\"]")
		})
	})

	Describe("escaping strings correctly", func() {
		It("honors the user's escaping of strings when using css selectors", func() {
			Ω(`[data-name="McDonald's"]`).Should(b.HaveInnerText("Big Mac"))
			Ω(`[data-name='McDonald"s']`).Should(b.HaveInnerText("Bigger Mac"))
			Ω(`[data-name='Burger King']`).Should(b.HaveInnerText("Filet'o'fish"))
			Ω(`#weird\:strings\#oh\"oh`).Should(b.Exist())
			Ω(`.weirder\:strings\#oh\'oh`).Should(b.Exist())
		})
		It("correctly escapes weird strings when using XPath", func() {
			Ω(b.XPath().WithID(`weird:strings#oh"oh`)).Should(b.Exist())
			Ω(b.XPath().WithClass(`weirder:strings#oh"oh`)).Should(b.Exist())
			Ω(b.XPath().WithID("weird:strings#oh\"oh")).Should(b.Exist())
			Ω(b.XPath().WithClass("weirder:strings#oh\"oh")).Should(b.Exist())
			Ω(b.XPath().WithText("Filet'o'fish")).Should(b.HaveProperty("dataset.name", "Burger King"))
			Ω(b.XPath().WithText("Filet'o'fish")).Should(b.HaveProperty("dataset.name", "Burger King"))
			Ω(b.XPath().WithAttr("data-name", "McDonald's")).Should(b.HaveInnerText("Big Mac"))
			Ω(b.XPath().WithClass("weirder:strings#oh'oh")).Should(b.HaveInnerText("Big Mac"))
			Ω(b.XPath().WithAttr("data-name", "McDonald\"s")).Should(b.HaveInnerText("Bigger Mac"))
			Ω(b.XPath().WithText(`"Something magic"al""!!'`)).Should(b.HaveProperty("dataset.name", "White-Castle"))
			Ω(b.XPath().WithTextContains(`"Something magic"al""!!'`)).Should(b.HaveProperty("dataset.name", "White-Castle"))
			Ω(b.XPath().WithTextStartsWith(`"Something magic"al""!!'`)).Should(b.HaveProperty("dataset.name", "White-Castle"))
		})
	})

	Describe("capturing values off the DOM matchers", func() {
		It("captures the count HaveCount observed", func() {
			var n int
			Ω(".notice").Should(b.HaveCount(BeNumerically(">", 1)).Capture(&n))
			Ω(n).Should(Equal(3))
		})

		It("captures the distinct count HaveDistinctCount observed", func() {
			var n int
			Ω(".mark").Should(b.HaveDistinctCount("data-key", BeNumerically("<", 4)).Capture(&n))
			Ω(n).Should(Equal(3))
		})

		It("captures the text the text matchers observed", func() {
			var innerText, textContent, text string
			Ω("#hello").Should(b.HaveInnerText(ContainSubstring("Biloba")).Capture(&innerText))
			Ω(innerText).Should(Equal("Hello Biloba!"))

			Ω("#hello").Should(b.HaveTextContent(ContainSubstring("Biloba")).Capture(&textContent))
			Ω(textContent).Should(Equal("Hello Biloba!"))

			// HaveText captures the whitespace-normalized form it actually matched on
			Ω("#spacey-text").Should(b.HaveText(HavePrefix("Hello")).Capture(&text))
			Ω(text).Should(Equal("Hello there Biloba!"))
		})

		It("captures the classList HaveClass observed", func() {
			var classes []string
			Ω("#classy").Should(b.HaveClass("dog").Capture(&classes))
			Ω(classes).Should(ConsistOf("dog", "cat"))
		})

		It("captures the value HaveValue and HaveComputedStyle observed", func() {
			var value string
			Ω("#text-input").Should(b.HaveValue("initial value").Capture(&value))
			Ω(value).Should(Equal("initial value"))

			var color string
			Ω("#styled").Should(b.HaveComputedStyle("color", "rgb(255, 0, 0)").Capture(&color))
			Ω(color).Should(Equal("rgb(255, 0, 0)"))
		})

		It("captures the decoded value HaveJSONAttribute observed - straight into a struct", func() {
			var state struct {
				Open   bool     `json:"open"`
				Count  int      `json:"count"`
				Labels []string `json:"labels"`
			}
			Ω("#widget").Should(b.HaveJSONAttribute("data-widget-state", HaveKeyWithValue("open", true)).Capture(&state))
			Ω(state.Open).Should(BeTrue())
			Ω(state.Count).Should(Equal(3))
			Ω(state.Labels).Should(Equal([]string{"a", "b"}))
		})

		It("captures the value the value-matching HaveAttribute/HaveProperty forms observed", func() {
			var role string
			Ω("#link").Should(b.HaveAttribute("data-role", "nav").Capture(&role))
			Ω(role).Should(Equal("nav"))

			var name string
			Ω(".notice").Should(b.HaveProperty("dataset.name", "henry").Capture(&name))
			Ω(name).Should(Equal("henry"))
		})

		It("captures from the bare-existence HaveAttribute form", func() {
			var role string
			Ω("#link").Should(b.HaveAttribute("data-role").Capture(&role))
			Ω(role).Should(Equal("nav"))

			var href string
			Ω("#link").Should(b.HaveAttribute("href").Capture(&href))
			Ω(href).Should(Equal("/about"))
		})

		It("keeps the bare-existence HaveAttribute form on presence, not truthiness", func() {
			// #yellow is `disabled` - the attribute is present with an empty value, which still matches
			var disabled string
			Ω("#yellow").Should(b.HaveAttribute("disabled").Capture(&disabled))
			Ω(disabled).Should(Equal(""))

			Ω("#link").ShouldNot(b.HaveAttribute("data-missing"))
		})

		It("captures from the bare-existence HaveProperty form", func() {
			var flavor string
			Ω(".notice").Should(b.HaveProperty("flavor").Capture(&flavor))
			Ω(flavor).Should(Equal("strawberry"))

			// a javascript number captured into an *int is an int, not a float64
			var count int
			Ω(".notice").Should(b.HaveProperty("count").Capture(&count))
			Ω(count).Should(Equal(3))
		})

		It("keeps the bare-existence HaveProperty form on presence, not truthiness", func() {
			// "hidden" is defined on every HTMLElement and is false here - defined-but-falsy still matches
			var hidden bool
			Ω(".notice").Should(b.HaveProperty("hidden").Capture(&hidden))
			Ω(hidden).Should(BeFalse())

			Ω(".notice").ShouldNot(b.HaveProperty("non-existing"))
		})

		It("still errors, rather than silently retrying, when the element does not exist", func() {
			match, err := b.HaveAttribute("href").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))

			match, err = b.HaveProperty("tagName").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("captures a matcher's legitimate nil observation into a pointer-to-pointer target", func() {
			// onclick is defined on every element and is null until a handler is assigned - a real nil
			// observation, not an absent one. A **string target stays nil rather than crashing or
			// silently allocating a pointer to "".
			var onclick *string
			Ω("#list li").Should(b.HaveProperty("onclick", BeNil()).Capture(&onclick))
			Ω(onclick).Should(BeNil())
		})

		It("captures the slice over all matches from the Each* matchers", func() {
			var texts []string
			Ω("#list li").Should(b.EachHaveInnerText(ContainElement("First Things")).Capture(&texts))
			Ω(texts).Should(Equal([]string{"First Things", "Second Things", "Third Things"}))

			var contents []string
			Ω("#list li").Should(b.EachHaveTextContent(HaveLen(3)).Capture(&contents))
			Ω(contents).Should(HaveLen(3))

			var names []string
			Ω(".notice").Should(b.EachHaveProperty("dataset.name", ContainElement("bob")).Capture(&names))
			Ω(names).Should(HaveExactElements("henry", "bob", ""))

			var classLists [][]string
			Ω(".each-vis").Should(b.EachHaveClass("tagged").Capture(&classLists))
			Ω(classLists).Should(HaveLen(3))
			Ω(classLists[2]).Should(ConsistOf("each-vis", "tagged", "hidden"))
		})

		It("captures nothing under ShouldNot", func() {
			var text string
			Ω("#hello").ShouldNot(b.HaveInnerText("nope").Capture(&text))
			Ω(text).Should(BeEmpty())

			var n int
			Ω(".notice").ShouldNot(b.HaveCount(17).Capture(&n))
			Ω(n).Should(BeZero())

			var classes []string
			Ω("#classy").ShouldNot(b.HaveClass("hippo").Capture(&classes))
			Ω(classes).Should(BeNil())
		})

		It("captures the value from the attempt that finally passed", func() {
			// the class changes stage-a -> stage-b -> stage-c while we poll; only the last attempt
			// matches, and that is the classList Capture must hand back.
			//
			// Pin stage-a BEFORE scheduling the timers.  Asserting it afterwards raced them: the
			// synchronous read had to beat the 150ms timer, and a single CDP round-trip can miss that
			// window on a loaded machine, leaving the spec looking at stage-b.
			b.Run(`document.getElementById("counter").className = "stage-a"`)
			Ω("#counter").Should(b.HaveClass("stage-a"))

			b.Run(`setTimeout(() => { document.getElementById("counter").className = "stage-b" }, 150)
				setTimeout(() => { document.getElementById("counter").className = "stage-c" }, 300)`)

			var classes []string
			Eventually("#counter").WithTimeout(time.Second * 5).WithPolling(time.Millisecond * 10).Should(b.HaveClass("stage-c").Capture(&classes))
			Ω(classes).Should(Equal([]string{"stage-c"}))
		})

		It("fails fast - it does not wait out the timeout - when the capture target cannot hold the value", func() {
			// "nav" can never decode into an *int, so Capture stops the poll immediately rather than
			// burning the (long) timeout
			var wrongType int
			failure := ""
			g := NewGomega(func(message string, callerSkip ...int) { failure = message })

			start := time.Now()
			g.Eventually("#link").WithTimeout(time.Second * 10).WithPolling(time.Millisecond * 10).Should(b.HaveAttribute("data-role", "nav").Capture(&wrongType))
			Ω(time.Since(start)).Should(BeNumerically("<", time.Second*2))

			Ω(failure).Should(ContainSubstring("Told to stop trying"))
			Ω(failure).Should(ContainSubstring("Capture cannot decode the observed value into *int"))
			Ω(wrongType).Should(BeZero())
		})

		It("explains itself on the synchronous Expect path too, without the polling preamble", func() {
			// StopTrying is only special to Eventually; under Ω(...).Should(...) Gomega renders the bare
			// message.  That is the form users hit first, so pin that it still says what went wrong.
			var wrongType int
			failure := ""
			g := NewGomega(func(message string, callerSkip ...int) { failure = message })

			g.Expect("#link").Should(b.HaveAttribute("data-role", "nav").Capture(&wrongType))

			Ω(failure).Should(ContainSubstring("Capture cannot decode the observed value into *int"))
			Ω(failure).ShouldNot(ContainSubstring("Told to stop trying"))
			Ω(wrongType).Should(BeZero())
		})

	})

	Describe("decoding a getter's result into an optional trailing pointer", func() {
		It("decodes GetProperty into the type you ask for", func() {
			// a javascript number arrives as a float64; the *int gets 3, not float64(3)
			var count int
			Ω(b.GetProperty(".notice", "count", &count)).Should(Equal(3.0))
			Ω(count).Should(Equal(3))

			var width int
			b.GetProperty(".notice", "offsetWidth", &width)
			Ω(width).Should(Equal(200))

			var tagName string
			b.GetProperty(".notice", "tagName", &tagName)
			Ω(tagName).Should(Equal("DIV"))

			var classes []string
			b.GetProperty(".notice", "classList", &classes)
			Ω(classes).Should(Equal([]string{"notice"}))
		})

		It("decodes GetAttribute into the type you ask for", func() {
			var role, href string
			Ω(b.GetAttribute("#link", "data-role", &role)).Should(Equal("nav"))
			Ω(role).Should(Equal("nav"))

			b.GetAttribute("#link", "href", &href)
			Ω(href).Should(Equal("/about"))
		})

		It("decodes GetValue into the type you ask for", func() {
			var checked bool
			Ω(b.GetValue("#red", &checked)).Should(BeTrue())
			Ω(checked).Should(BeTrue())

			var text string
			b.GetValue("#text-input", &text)
			Ω(text).Should(Equal("initial value"))
		})

		It("decodes the Current*ForEach snapshots into the slice type you ask for", func() {
			var keys []string
			Ω(b.CurrentAttributeForEach(".mark", "data-key", &keys)).Should(HaveLen(4))
			Ω(keys).Should(Equal([]string{"alpha", "alpha", "beta", "gamma"}))

			var tags []string
			b.CurrentPropertyForEach(".mark", "tagName", &tags)
			Ω(tags).Should(Equal([]string{"SPAN", "SPAN", "SPAN", "SPAN"}))

			var checks []bool
			b.CurrentValueForEach("#check-boxes input[type='checkbox']", &checks)
			Ω(checks).Should(Equal([]bool{true, false, false, false}))
		})

		It("fails - exactly once, and only after the poll has succeeded - on a genuine type mismatch", func() {
			var n int
			Ω(b.GetProperty(".notice", "tagName", &n)).Should(Equal("DIV"))
			Ω(n).Should(BeZero())
			ExpectFailures(SatisfyAll(
				ContainSubstring("GetProperty could not decode into the pointer you provided"),
				ContainSubstring("Capture cannot decode the observed value into *int"),
			))
		})

		It("fails on a type mismatch in the snapshot getters too", func() {
			var ns []int
			b.CurrentAttributeForEach(".mark", "data-key", &ns)
			ExpectFailures(SatisfyAll(
				ContainSubstring("CurrentAttributeForEach could not decode into the pointer you provided"),
				ContainSubstring("Capture cannot decode the observed value into *[]int"),
			))
		})

		It("rejects a non-pointer decode target", func() {
			Ω(b.GetProperty(".notice", "count", 17)).Should(BeNil())
			ExpectFailures("GetProperty requires a non-nil pointer to decode into, got int")

			var nilPointer *string
			Ω(b.GetAttribute("#link", "href", nilPointer)).Should(BeNil())
			ExpectFailures("GetAttribute requires a non-nil pointer to decode into, got *string")
		})

		It("rejects more than one trailing argument", func() {
			var a, c string
			Ω(b.GetValue("#text-input", &a, &c)).Should(BeNil())
			ExpectFailures("GetValue accepts at most one trailing pointer to decode into, but got 2 extra arguments")

			Ω(b.CurrentValueForEach("#text-input", &a, &c)).Should(BeNil())
			ExpectFailures("CurrentValueForEach accepts at most one trailing pointer to decode into, but got 2 extra arguments")
		})
	})

	Describe("decoding an AllowMissing result into a pointer-to-pointer, to keep absent apart from zero", func() {
		It("leaves a **string target nil for an absent attribute, and non-nil pointing at \"\" for one that is present but empty", func() {
			// #yellow's `disabled` attribute is present with an empty value (a boolean HTML attribute) -
			// a plain *string target would flatten this and "absent" into the same "" observation
			var key *string
			b.GetAttribute("#link", b.AllowMissing("data-missing"), &key)
			Ω(key).Should(BeNil())

			b.GetAttribute("#yellow", b.AllowMissing("disabled"), &key)
			Ω(key).ShouldNot(BeNil())
			Ω(*key).Should(Equal(""))
		})

		It("does the same for a property via GetProperty", func() {
			b.Run(`document.querySelector(".notice").emptyProp = ""`)

			var value *string
			b.GetProperty(".notice", b.AllowMissing("neverSetProp"), &value)
			Ω(value).Should(BeNil())

			b.GetProperty(".notice", b.AllowMissing("emptyProp"), &value)
			Ω(value).ShouldNot(BeNil())
			Ω(*value).Should(Equal(""))
		})

		It("keeps absent apart from present-and-zero for a numeric pointer-to-pointer target - the NaN-sentinel case a *float64 target would have hidden", func() {
			b.Run(`document.querySelector(".notice").zeroCount = 0`)

			var count *float64
			b.GetProperty(".notice", b.AllowMissing("neverSetCount"), &count)
			Ω(count).Should(BeNil())

			b.GetProperty(".notice", b.AllowMissing("zeroCount"), &count)
			Ω(count).ShouldNot(BeNil())
			Ω(*count).Should(Equal(0.0))
		})

		It("re-decodes honestly across repeated observations - a later absent observation clears a previously-set pointer rather than leaving it stale", func() {
			var key *string
			b.GetAttribute("#yellow", b.AllowMissing("disabled"), &key)
			Ω(key).ShouldNot(BeNil())
			Ω(*key).Should(Equal(""))

			b.Run(`document.getElementById("yellow").removeAttribute("disabled")`)
			b.GetAttribute("#yellow", b.AllowMissing("disabled"), &key)
			Ω(key).Should(BeNil())
		})
	})
})

// The DOM handlers reach the browser through the engine rather than through RunErr, so they have
// to restate RunErr's guarantees themselves (see runBilobaHandler in dom.go).  These specs pin the
// two that are invisible until they are gone: the bridge reinstall, and - over in downloads_test.go
// - the download throttle.
var _ = Describe("the biloba.js bridge", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
	})

	It("reinstalls itself when the page drops it out from under a DOM handler", func() {
		// A real page turns the JavaScript world over on navigation; bilobaIsInstalled is cleared
		// by the frameNavigated event, which can land after the next handler has already run.
		// Dropping the global directly reproduces that window without racing a navigation.
		b.Run(`delete window._biloba`)

		Ω(b.HasElement("#hello")).Should(BeTrue(), "a DOM handler should reinstall biloba.js and retry rather than surface the ReferenceError")
		Ω(b.GetInnerText("#hello")).Should(Equal("Hello Biloba!"))
	})

	It("reinstalls itself for the matcher form too", func() {
		b.Run(`delete window._biloba`)

		Eventually("#hello").Should(b.Exist())
	})
})

var _ = Describe("Failure diagnostics", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/diagnostics.html")
		Eventually("#hello").Should(b.Exist())
		b.ResetPollDiagnosticsForTest()
	})

	Describe("the detached-node signal", func() {
		It("reports a selector that matched during the poll and then stopped matching", func() {
			b.Run("detachRowAfterLookups(2)")
			// Same reason as the swap spec below: the deadline has to leave room for the two
			// lookups the fixture counts. The node is gone after the 2nd, so the reported count
			// stays 2 however long the poll runs.
			b.WithTimeout(time.Second*3).WithPolling(time.Millisecond*10).GetProperty("#row-4", "neverDefined")
			ExpectFailures(ContainSubstring("Timed out after"))
			Ω(b.DetachedNodeNoteForTest()).Should(SatisfyAll(
				ContainSubstring(`⚠ Selector "#row-4" matched 2× during this poll`),
				ContainSubstring("then stopped matching"),
				ContainSubstring("the node was likely replaced, or its identifying attribute changed in place"),
			))
		})

		It("reports a selector whose identifying attribute was swapped in place", func() {
			b.Run("swapRowIdAfterLookups(2)")
			// The fixture counts LOOKUPS rather than milliseconds so the swap is deterministic
			// whatever the poll rate - but the deadline still has to be long enough for those two
			// lookups to happen. At 500ms two CDP round-trips can miss the window on a loaded
			// machine in the full-headless lane, the swap never fires, and no note is recorded.
			b.WithTimeout(time.Second*3).WithPolling(time.Millisecond*10).GetProperty("#row-swap", "neverDefined")
			ExpectFailures(ContainSubstring("Timed out after"))
			Ω(b.DetachedNodeNoteForTest()).Should(ContainSubstring(`⚠ Selector "#row-swap" matched`))
			Ω("#row-swapped").Should(b.Exist()) // the node itself is still there - only the selector stopped resolving
		})

		It("stays quiet for a selector that never matched at all", func() {
			b.WithTimeout(time.Millisecond*100).GetProperty("#never-existed", "id")
			ExpectFailures(ContainSubstring("Timed out after"))
			Ω(b.DetachedNodeNoteForTest()).Should(BeEmpty())
		})

		It("stays quiet when the selector is still matching at the deadline", func() {
			b.WithTimeout(time.Millisecond*100).GetProperty("#widget", "neverDefined")
			ExpectFailures(ContainSubstring("Timed out after"))
			Ω(b.DetachedNodeNoteForTest()).Should(BeEmpty())
		})
	})

	Describe("the AllowMissing sharp edge", func() {
		It("explains that the element was present and it was the property that never appeared", func() {
			b.WithTimeout(time.Millisecond*80).GetProperty("#widget", "disabled")
			ExpectFailures(SatisfyAll(
				ContainSubstring(`have property "disabled"`),
				ContainSubstring("The element <div#widget.panel> was present the whole time - it was the property that never appeared."),
				ContainSubstring(`"disabled" is not defined on it, so the poll had nothing to wait for.`),
				ContainSubstring(`wrap the name - b.AllowMissing("disabled") - to get nil back instead of waiting for it.`),
			))
		})

		It("names only the properties that are actually undefined when several were requested", func() {
			b.WithTimeout(time.Millisecond*80).GetProperties("#widget", "tagName", "disabled")
			ExpectFailures(SatisfyAll(
				ContainSubstring("have properties tagName, disabled"),
				ContainSubstring("<div#widget.panel> was present the whole time"),
				ContainSubstring(`"disabled" is not defined on it`),
				ContainSubstring(`b.AllowMissing("disabled")`),
			))
		})

		It("does the same for an attribute that never appears", func() {
			b.WithTimeout(time.Millisecond*80).GetAttribute("#widget", "data-role")
			ExpectFailures(SatisfyAll(
				ContainSubstring(`have attribute "data-role"`),
				ContainSubstring("The element <div#widget.panel> was present the whole time - it was the attribute that never appeared."),
				ContainSubstring(`b.AllowMissing("data-role")`),
			))
		})

		It("pluralizes when several names are undefined", func() {
			b.WithTimeout(time.Millisecond*80).GetAttributes("#widget", "data-role", "data-size")
			ExpectFailures(SatisfyAll(
				ContainSubstring("have attributes data-role, data-size"),
				ContainSubstring(`"data-role", "data-size" are not defined on it`),
				ContainSubstring(`b.AllowMissing("data-role"), b.AllowMissing("data-size")`),
			))
		})

		It("keeps the plain message when it was the ELEMENT that never appeared", func() {
			b.WithTimeout(time.Millisecond*80).GetProperty("#never-existed", "disabled")
			ExpectFailures(SatisfyAll(
				ContainSubstring(`have property "disabled"`),
				Not(ContainSubstring("was present the whole time")),
				Not(ContainSubstring("AllowMissing's sharp edge")),
			))
		})

		It("does not enrich anything when the name is wrapped in AllowMissing", func() {
			Ω(b.GetProperty("#widget", b.AllowMissing("disabled"))).Should(BeNil())
			Ω(b.GetAttribute("#widget", b.AllowMissing("data-role"))).Should(BeNil())
		})
	})
})
