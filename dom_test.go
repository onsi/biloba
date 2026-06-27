package biloba_test

import (
	"strconv"
	"time"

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

	Describe("HaveCount", func() {
		It("matches the number of elements returned by the selector", func() {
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

		It("matches vacuously when no elements match the selector", func() {
			Ω(".non-existing").Should(b.EachBeVisible())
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

		It("matches vacuously when no elements match the selector", func() {
			Ω(".non-existing").Should(b.EachBeEnabled())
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

		It("matches vacuously when no elements match the selector", func() {
			Ω(".non-existing").Should(b.EachHaveClass("tagged"))
		})
	})

	Describe("GetInnerText", func() {
		It("captures the innerText of the element", func() {
			var text string
			Eventually("#hello").Should(b.GetInnerText(&text))
			Ω(text).Should(Equal("Hello Biloba!"))

			Eventually("#hidden-child").Should(b.GetInnerText(&text))
			Ω(text).Should(Equal("Can't see me!"))

			Eventually("#list").Should(b.GetInnerText(&text))
			Ω(text).Should(Equal("First Things\nSecond Things\nThird Things"))
		})

		It("fails its attempt if the element does not exist", func() {
			var text string
			match, err := b.GetInnerText(&text).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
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
			Ω("#non-existing").Should(b.EachHaveInnerText())
		})
	})

	Describe("GetTextContent", func() {
		It("captures the textContent of the element - including hidden content", func() {
			var text string
			Eventually("#hello").Should(b.GetTextContent(&text))
			Ω(text).Should(Equal("Hello Biloba!"))

			// textContent reads straight from the DOM tree, so it sees hidden elements just the same
			Eventually("#hidden-child").Should(b.GetTextContent(&text))
			Ω(text).Should(Equal("Can't see me!"))

			// unlike innerText, textContent does not collapse block layout into newlines - it returns
			// the raw template whitespace, so #list comes back with each <li> on its own indented line
			Eventually("#list").Should(b.GetTextContent(&text))
			Ω(text).Should(ContainSubstring("First Things"))
			Ω(text).Should(ContainSubstring("Second Things"))
			Ω(text).Should(ContainSubstring("Third Things"))
		})

		It("fails its attempt if the element does not exist", func() {
			var text string
			match, err := b.GetTextContent(&text).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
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
			Ω("#non-existing").Should(b.EachHaveTextContent())
		})
	})

	Describe("Working with inputs that honor value", func() {
		Describe("GetValue", func() {
			It("captures the value associated with the input", func() {
				var value string
				Eventually("#hidden-text-input").Should(b.GetValue(&value))
				Ω(value).Should(Equal("my-hidden-value"))

				Eventually("#counter-input").Should(b.GetValue(&value))
				Ω(value).Should(Equal("0"))

				Eventually("#disabled-text-input").Should(b.GetValue(&value))
				Ω(value).Should(Equal("i'm off"))

				Eventually("#text-area").Should(b.GetValue(&value))
				Ω(value).Should(Equal("Something long"))

				Eventually("#droid").Should(b.GetValue(&value))
				Ω(value).Should(Equal("r2d2"))
			})

			It("captures multi-select values into a slice", func() {
				var party []string
				Eventually("#party").Should(b.GetValue(&party))
				Ω(party).Should(ConsistOf("luke", "han", "vader"))
			})

			It("fails its attempt if the element does not exist", func() {
				var value string
				match, err := b.GetValue(&value).Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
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

			It("errors if the DOM element does not exist", func() {
				match, err := b.HaveValue("foo").Match("#non-existing")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
			})
		})

		Describe("SetValue", func() {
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
				Ω("#hidden-text-input").Should(b.HaveValue("my-hidden-value"))
			})

			It("returns an error when the element is not enabled", func() {
				match, err := b.SetValue("foo").Match("#disabled-text-input")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("DOM element is not enabled: #disabled-text-input"))
				Ω("#disabled-text-input").Should(b.HaveValue("i'm off"))
			})

			It("fails if attempting to set the value of a select input to an option that does not exist", func() {
				match, err := b.SetValue("grogu").Match("#droid")
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError("Select input does not have option with value \"grogu\": #droid"))
			})

			Context("when passed a ValueLabel", func() {
				It("selects a single-select option by its visible label", func() {
					Ω("#droid").Should(b.SetValue(b.ValueLabel("BB-8")))
					Ω("#droid").Should(b.HaveValue("bb8"))

					Ω("#droid").Should(b.SetValue(b.ValueLabel("C-3PO")))
					Ω("#droid").Should(b.HaveValue("c3po"))
				})

				It("selects multi-select options by label, mixing labels and raw values", func() {
					Ω("#party").Should(b.SetValue([]any{b.ValueLabel("Obi-Wan"), "han", b.ValueLabel("The Emperor")}))
					Ω("#party").Should(b.HaveValue(ConsistOf("obi-wan", "han", "emperor")))
				})

				It("fails when no option has the given label", func() {
					match, err := b.SetValue(b.ValueLabel("Grogu")).Match("#droid")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("Select input does not have option with label \"Grogu\": #droid"))
				})

				It("fails when used on a non-select element", func() {
					match, err := b.SetValue(b.ValueLabel("nope")).Match("#text-input")
					Ω(match).Should(BeFalse())
					Ω(err).Should(MatchError("ValueLabel is only supported for <select> elements: #text-input"))
				})
			})

			Context("when the input is a controlled (React/Vue-style) input", func() {
				It("drives the value past the framework's value tracker", func() {
					// #react-controlled installs a value tracker that shadows the element's own value setter
					// and only commits when the change is seen via the native prototype setter. A raw
					// `n.value = v` would leave window._reactCommitted at "".
					Ω(b.Run("window._reactCommitted")).Should(Equal(""))
					Ω("#react-controlled").Should(b.SetValue("chloroplast"))
					Ω("#react-controlled").Should(b.HaveValue("chloroplast"))
					Eventually("window._reactCommitted").Should(b.EvaluateTo("chloroplast"))
				})
			})

			Context("when setting a text input", func() {
				It("does not blur the input (so onBlur handlers do not fire)", func() {
					Ω(b.Run("window._blurFired")).Should(BeFalse())
					Ω("#blur-tracker").Should(b.SetValue("hi"))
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

		It("captures booleans", func() {
			var checked bool
			Eventually("#red").Should(b.GetValue(&checked))
			Ω(checked).Should(BeTrue())
			Eventually("#blue").Should(b.GetValue(&checked))
			Ω(checked).Should(BeFalse())

			Ω("#red").Should(b.HaveValue(true))
			Ω("#blue").Should(b.HaveValue(false))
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
			Ω("input[name='appliances']").Should(b.HaveValue("toaster"))
			Ω("input[name='appliances'][value='stove']").Should(b.HaveValue("toaster"))
			Ω("input[name='transportation']").Should(b.HaveValue("hovercraft"))
			Ω("input[name='transportation'][value='bike']").Should(b.HaveValue("hovercraft"))
		})

		It("returns nil if no option is selected", func() {
			Ω("input[name='turtle']").Should(b.HaveValue(BeNil()))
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

	Describe("working with multi-select inputs", func() {
		It("returns the selected options as a slice of strings", func() {
			Ω("#party").Should(b.HaveValue(ConsistOf("luke", "han", "vader")))
		})

		It("returns an empty slice if no options are selected", func() {
			Ω("#empty-party").Should(b.HaveValue(BeEmpty()))
		})

		Context("when setting values as a matcher", func() {
			It("sets the appropriate options on the group correctly", func() {
				Ω("#party").Should(b.SetValue([]string{"obi-wan", "han", "emperor"}))
				Ω("#party").Should(b.HaveValue(ConsistOf("obi-wan", "han", "emperor")))

				Ω("#party").Should(b.SetValue([]string{}))
				Ω("#party").Should(b.HaveValue(BeEmpty()))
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

	Describe("GetAttribute", func() {
		It("captures the raw attribute defined on the element", func() {
			var href string
			Eventually("#link").Should(b.GetAttribute("href", &href))
			Ω(href).Should(Equal("/about"))

			var role string
			Eventually("#link").Should(b.GetAttribute("data-role", &role))
			Ω(role).Should(Equal("nav"))
		})

		It("fails its attempt when the attribute is not present", func() {
			var value string
			match, err := b.GetAttribute("data-missing", &value).Match("#link")
			Ω(match).Should(BeFalse())
			Ω(err).Should(BeNil())
		})

		It("reads the raw attribute, not the resolved property", func() {
			//the href property is resolved to an absolute URL; the attribute is the raw value
			var href string
			Eventually("#link").Should(b.GetAttribute("href", &href))
			Ω(href).Should(Equal("/about"))
			Ω("#link").Should(b.HaveProperty("href", HaveSuffix("/about")))
		})

		It("fails its attempt when the element does not exist", func() {
			var value string
			match, err := b.GetAttribute("href", &value).Match("#non-existing")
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

	Describe("EachHaveAttribute", func() {
		It("simply asserts that the attribute is defined if it is only passed a name", func() {
			Ω(".notice").Should(b.EachHaveAttribute("magic"))
			Ω(".notice").ShouldNot(b.EachHaveAttribute("data-name"))
			Ω(".non-existing").ShouldNot(b.EachHaveAttribute("magic"))
		})

		It("verifies that the returned values all match the expected attributes if provided", func() {
			Ω(".notice").Should(b.EachHaveAttribute("magic", "on", "on", "off"))
			Ω(".notice").Should(b.EachHaveAttribute("data-name", "henry", "bob", nil))
		})

		It("uses the passed-in matcher if there is only one argument", func() {
			Ω(".notice").Should(b.EachHaveAttribute("magic", ContainElement("off")))
			Ω(".notice").ShouldNot(b.EachHaveAttribute("magic", ContainElement("nope")))
		})

		It("returns empty if no elements are found", func() {
			Ω(".non-existing").ShouldNot(b.EachHaveAttribute("href"))
			Ω(".non-existing").Should(b.EachHaveAttribute("href", BeEmpty()))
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
			Eventually("#blue").Should(b.SetValue(true))
			Eventually("#blue").Should(b.BeChecked())
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.BeChecked().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("BeFocused", func() {
		It("matches the document's activeElement", func() {
			Ω("#focus-input").ShouldNot(b.BeFocused())
			Eventually("#focus-input").Should(b.Focus())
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
		It("fires the element's onBlur handler", func() {
			// blur only emits a blur event if the element is actually focused, so focus it first
			Eventually("#blur-tracker").Should(b.Focus())
			Eventually("#blur-tracker").Should(b.BeFocused())
			Ω(b.Run("window._blurFired")).Should(BeFalse())
			Eventually("#blur-tracker").Should(b.Blur())
			Eventually("window._blurFired").Should(b.EvaluateTo(true))
			Ω("#blur-tracker").ShouldNot(b.BeFocused())
		})

		It("returns an error when the element does not exist", func() {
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
		It("captures properties defined on the element", func() {
			var count float64
			Eventually(".notice").Should(b.GetProperty("count", &count))
			Ω(count).Should(Equal(3.0))

			var tagName string
			Eventually(".notice").Should(b.GetProperty("tagName", &tagName))
			Ω(tagName).Should(Equal("DIV"))

			var flavor string
			Eventually(".notice").Should(b.GetProperty("flavor", &flavor))
			Ω(flavor).Should(Equal("strawberry"))

			var offsetWidth float64
			Eventually(".notice").Should(b.GetProperty("offsetWidth", &offsetWidth))
			Ω(offsetWidth).Should(Equal(200.0))

			var innerText string
			Eventually(".notice").Should(b.GetProperty("innerText", &innerText))
			Ω(innerText).Should(Equal("Some Text"))

			var hidden bool
			Eventually(".notice").Should(b.GetProperty("hidden", &hidden))
			Ω(hidden).Should(BeFalse())

			var name string
			Eventually(".notice").Should(b.GetProperty("dataset.name", &name))
			Ω(name).Should(Equal("henry"))

			var value string
			Eventually("#hidden-text-input").Should(b.GetProperty("value", &value))
			Ω(value).Should(Equal("my-hidden-value"))
		})

		It("converts iterables into arrays", func() {
			var classList []string
			Eventually(".notice").Should(b.GetProperty("classList", &classList))
			Ω(classList).Should(ConsistOf("notice"))
		})

		It("converts DOMStringMaps into objects", func() {
			var dataset map[string]any
			Eventually(".notice").Should(b.GetProperty("dataset", &dataset))
			Ω(dataset).Should(HaveKeyWithValue("name", "henry"))
		})

		It("fails its attempt when the value cannot be coerced into the destination", func() {
			var n int
			match, err := b.GetProperty("tagName", &n).Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("cannot capture string into *int")))
		})

		It("fails its attempt when the element does not exist", func() {
			var tagName string
			match, err := b.GetProperty("tagName", &tagName).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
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
			Eventually(".notice").Should(b.SetProperty("count", 7.0))
			Ω(".notice").Should(b.HaveProperty("count", 7.0))

			Ω(".notice").Should(b.BeVisible())
			Ω(".notice").Should(b.SetProperty("hidden", true))
			Eventually(".notice").ShouldNot(b.BeVisible())

			Ω(".notice").Should(b.HaveProperty("dataset.name", "henry"))
			Eventually(".notice").Should(b.SetProperty("dataset.name", "bob"))
			Ω(".notice").Should(b.HaveProperty("dataset.name", "bob"))

			Ω(".notice").ShouldNot(b.HaveProperty("dataset.age"))
			Eventually(".notice").Should(b.SetProperty("dataset.age", 17.0))
			Ω(".notice").Should(b.HaveProperty("dataset.age", "17"))

			Ω("#hidden-text-input").Should(b.HaveProperty("value", "my-hidden-value"))
			Eventually("#hidden-text-input").Should(b.SetProperty("value", "new-hidden-value"))
			Ω("#hidden-text-input").Should(b.HaveProperty("value", "new-hidden-value"))
		})

		It("returns an error when the property chain can't be traversed", func() {
			match, err := b.SetProperty("foo.bar", "baz").Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not resolve property component \".foo\": .notice"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.SetProperty("foo", "bar").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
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

		It("returns empty if no elements are found", func() {
			Expect(".non-existing").NotTo(b.EachHaveProperty("href"))
			Expect(".non-existing").To(b.EachHaveProperty("href", BeEmpty()))
		})
	})

	Describe("Click", func() {
		It("clicks things", func() {
			Eventually("#increment").Should(b.Click())
			Ω("#counter-input").Should(b.HaveValue("1"))
			Eventually("#increment").Should(b.Click())
			Ω("#counter-input").Should(b.HaveValue("2"))
			Eventually("#decrement").Should(b.Click())
			Ω("#counter-input").Should(b.HaveValue("1"))

			Eventually("#blue").Should(b.Click())
			Ω("#checked-color").Should(b.HaveInnerText("purple"))
		})

		It("clicks just once", func() {
			Eventually("#increment").Should(b.Click())
			Ω("#counter-input").Should(b.HaveValue("1"))
		})

		It("retries when called in an eventually", func() {
			go func() {
				defer GinkgoRecover()
				<-time.After(time.Millisecond * 200)
				b.Click().Match("#increment")
				b.Click().Match("#increment")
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

	Describe("DblClick", func() {
		It("fires two clicks plus a dblclick", func() {
			Eventually("#dbl-btn").Should(b.DblClick())
			Ω("#dbl-clicks").Should(b.HaveInnerText("2"))
			Ω("#dbl-dblclicks").Should(b.HaveInnerText("1"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.DblClick().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("returns an error when the element is not enabled", func() {
			match, err := b.DblClick().Match("#disabled-dbl-btn")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("DOM element is not enabled: #disabled-dbl-btn"))
		})
	})

	Describe("RightClick", func() {
		It("fires a contextmenu event", func() {
			Eventually("#ctx-btn").Should(b.RightClick())
			Ω("#ctx-result").Should(b.HaveInnerText("menu"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.RightClick().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("DragTo", func() {
		It("drags the source onto the target (the subject is the source)", func() {
			Eventually("#drag-src").Should(b.DragTo("#drop-zone"))
			Ω("#drop-result").Should(b.HaveInnerText("dropped"))
		})

		It("returns an error if the source element does not exist", func() {
			match, err := b.DragTo("#drop-zone").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("returns an error if the target element does not exist", func() {
			match, err := b.DragTo("#non-existing").Match("#drag-src")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching target selector: #drag-src"))
		})
	})

	Describe("Click with b.At(offset)", func() {
		It("clicks the element at the requested offset from its top-left corner", func() {
			Eventually("#click-pad").Should(b.Click(b.At(30, 40)))
			Ω("#click-pad-result").Should(b.HaveInnerText("30,40"))
		})
	})

	Describe("ScrollWheel", func() {
		It("fires the wheel handler and scrolls the element", func() {
			Ω("#scroll-box").Should(b.HaveProperty("scrollTop", BeEquivalentTo(0)))
			Eventually("#scroll-box").Should(b.ScrollWheel(0, 200))
			Ω("#wheel-result").Should(b.HaveInnerText("wheeled"))
			Ω("#scroll-box").Should(b.HaveProperty("scrollTop", BeEquivalentTo(200)))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.ScrollWheel(0, 200).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("MiddleClick", func() {
		It("fires an auxclick event", func() {
			Eventually("#aux-btn").Should(b.MiddleClick())
			Ω("#aux-result").Should(b.HaveInnerText("middle"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.MiddleClick().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("Click with modifier options", func() {
		It("clicks with a single modifier", func() {
			Eventually("#mod-btn").Should(b.Click(b.Shift()))
			Ω("#mod-result").Should(b.HaveInnerText("shift"))
		})

		It("clicks with multiple modifiers", func() {
			Eventually("#mod-btn").Should(b.Click(b.Shift(), b.Meta()))
			Ω("#mod-result").Should(b.HaveInnerText("shift+meta"))
		})

		It("clicks with no modifiers (the native fast path)", func() {
			Eventually("#mod-btn").Should(b.Click())
			Ω("#mod-result").Should(b.HaveInnerText("none"))
		})

		It("carries modifiers through the matcher form", func() {
			Eventually("#mod-btn").Should(b.Click(b.Ctrl(), b.Alt()))
			Ω("#mod-result").Should(b.HaveInnerText("control+alt"))
		})

		It("combines an offset and modifiers on the same click", func() {
			Eventually("#mod-btn").Should(b.Click(b.At(2, 2), b.Shift()))
			Ω("#mod-result").Should(b.HaveInnerText("shift"))
		})

		It("fails the matcher when handed a non-option in the option position", func() {
			match, err := b.Click("oops").Match("#mod-btn")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("expected a biloba pointer option")))
		})
	})

	Describe("Tap", func() {
		It("fires a touchend event", func() {
			Eventually("#tap-btn").Should(b.Tap())
			Ω("#tap-result").Should(b.HaveInnerText("tapped"))
		})

		It("returns an error when the element does not exist", func() {
			match, err := b.Tap().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("InvokeOn", func() {
		It("invokes the requested function on the selected dom element", func() {
			Eventually("#increment").Should(b.InvokeOn("click", nil))
			Ω("#counter-input").Should(b.HaveValue("1"))

			Eventually(".notice").Should(b.InvokeOn("append", " I Can Add To", nil))
			Ω(".notice").Should(b.HaveInnerText("Some Text I Can Add To"))

			var names []string
			Eventually(".notice").Should(b.InvokeOn("getAttributeNames", &names))
			Ω(names).Should(ConsistOf("class", "magic", "data-name"))

			var magic string
			Eventually(".notice").Should(b.InvokeOn("getAttribute", "magic", &magic))
			Ω(magic).Should(Equal("on"))
		})

		It("fails its attempt when the trailing capture argument is neither a pointer nor nil", func() {
			match, err := b.InvokeOn("click", 42).Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("the last argument must be a capture pointer or nil")))
		})

		It("fails if the dom element does not exist", func() {
			match, err := b.InvokeOn("click", nil).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("fails if the function does not exist", func() {
			match, err := b.InvokeOn("encabulate", nil).Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("element does not implement \"encabulate\": .notice"))
		})

		It("requires a trailing capture pointer or nil", func() {
			match, err := b.InvokeOn("click").Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("InvokeOn requires a trailing capture pointer or nil")))
		})
	})

	Describe("InvokeWith", func() {
		It("invokes the passed in script passing it the node and any additional arguments", func() {
			var count int
			Eventually("ol").Should(b.InvokeWith("(n) => n.children.length", &count))

			Eventually("ol").Should(b.InvokeWith("(n) => { let li = document.createElement('li'); li.innerText = 'new'; n.appendChild(li); return 'done' }", nil))
			var newCount int
			Eventually("ol").Should(b.InvokeWith("(n) => n.children.length", &newCount))
			Ω(newCount).Should(Equal(count + 1))

			Eventually("ol").Should(b.InvokeWith("(n, text) => { let li = document.createElement('li'); li.innerText = text; n.appendChild(li) }", "yet another", nil))
			Ω(b.XPath("ol").Descendant("li").Last()).Should(b.HaveInnerText("yet another"))

			var result string
			Eventually(".notice").Should(b.InvokeWith("(n) => n.dataset.name ? n.dataset.name + '!' : 'who?'", &result))
			Ω(result).Should(Equal("henry!"))
		})

		It("captures an object return value into a map", func() {
			var info map[string]any
			Eventually(".notice").Should(b.InvokeWith("(n) => ({tag: n.tagName, name: n.dataset.name})", &info))
			Ω(info).Should(HaveKeyWithValue("tag", "DIV"))
			Ω(info).Should(HaveKeyWithValue("name", "henry"))
		})

		It("fails if the dom element does not exist", func() {
			match, err := b.InvokeWith("(n) => 1", nil).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("requires a trailing capture pointer or nil", func() {
			match, err := b.InvokeWith("(n) => 1").Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("InvokeWith requires a trailing capture pointer or nil")))
		})

		It("fails its attempt when the trailing capture argument is neither a pointer nor nil", func() {
			match, err := b.InvokeWith("(n) => 1", 42).Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("the last argument must be a capture pointer or nil")))
		})
	})

	Describe("using xpath selectors", func() {
		It("uses the first element returned by the xpath selector", func() {
			Eventually(b.XPath("button").WithText("Increment")).Should(b.Click())
			Ω("#counter-input").Should(b.HaveValue("1"))
			Ω(b.XPath("button").WithID("decrement")).Should(b.Click())
			Ω(b.XPath().WithID("counter").FollowingSibling("input")).Should(b.HaveValue("0"))
			Eventually(b.XPath("button").WithText("Increment")).Should(b.Click())
			Ω(b.XPath().WithID("counter-input")).Should(b.HaveValue("1"))
		})

		It("errors when the element does not exist", func() {
			match, err := b.Click().Match(b.XPath("button").WithText("nope"))
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: //button[text()=\"nope\"]"))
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
})
