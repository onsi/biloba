package biloba_test

import (
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Keyboard input", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/keyboard.html")
		Eventually("#hello").Should(b.Exist())
	})

	Describe("Type", func() {
		It("sends real keystrokes that fire keydown events (unlike SetValue)", func() {
			b.Type("#typewriter", "abc")
			Ω("#typewriter").Should(b.HaveValue("abc"))
			// the keydown listener recorded each key - proving real key events fired
			Ω(".key-event").Should(b.EachHaveInnerText(HaveExactElements("a", "b", "c")))
		})

		It("does NOT fire key events when using SetValue (contrast)", func() {
			b.SetValue("#typewriter", "abc")
			Ω("#typewriter").Should(b.HaveValue("abc"))
			Ω(".key-event").Should(b.HaveCount(0))
		})

		It("appends to existing input rather than replacing it", func() {
			b.SetValue("#typewriter", "foo")
			b.Type("#typewriter", "bar")
			Ω("#typewriter").Should(b.HaveValue("foobar"))
		})

		It("mixes named keys in with text in the immediate selector form", func() {
			b.Type("#typewriter", "x", biloba.Keys.Backspace, "y")
			Ω("#typewriter").Should(b.HaveValue("y"))
		})

		It("submits a form when text and Enter are typed into an input", func() {
			b.Type("#search-input", "gophers", biloba.Keys.Enter)
			Eventually("#submitted").Should(b.HaveInnerText("submitted: gophers"))
		})

		It("sends a bare named key into a selected element (immediate selector form)", func() {
			b.Type("#search-input", "gophers")
			b.Type("#search-input", biloba.Keys.Enter) // selector + single Key => immediate
			Eventually("#submitted").Should(b.HaveInnerText("submitted: gophers"))
		})

		It("works as a matcher polled with Eventually", func() {
			Eventually("#typewriter").Should(b.Type("hi"))
			Ω("#typewriter").Should(b.HaveValue("hi"))
		})

		It("returns a matcher when the only payload is a named key", func() {
			b.Type("#search-input", "gophers")
			Eventually("#search-input").Should(b.Type(biloba.Keys.Enter)) // first arg is a Key => matcher
			Eventually("#submitted").Should(b.HaveInnerText("submitted: gophers"))
		})

		It("polls by default, timing out when the element never appears", func() {
			b.WithTimeout(100*time.Millisecond).Type("#non-existing", "abc")
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("polls by default, timing out when the element stays disabled", func() {
			b.WithTimeout(100*time.Millisecond).Type("#disabled-input", "abc")
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("fails fast when Immediate() is set", func() {
			b.Immediate().Type("#non-existing", "abc")
			ExpectFailures(ContainSubstring("could not find DOM element"))
		})

		It("does not match when the element is hidden", func() {
			match, err := b.Type("abc").Match("#hidden-input")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("not visible")))
		})

		It("fails the spec when no text or keys are provided", func() {
			b.Type()
			ExpectFailures(ContainSubstring("Type requires text or keys"))
		})

		It("fails the spec when a poll-config knob is set on the bare matcher form", func() {
			b.WithTimeout(time.Second).Type("hello")
			ExpectFailures(SatisfyAll(ContainSubstring("Type(...) returns a matcher"), ContainSubstring("WithTimeout")))
		})
	})

	Describe("SendKeysToWindowImmediately", func() {
		It("sends keys to the currently focused element", func() {
			// Type focuses #typewriter; the subsequent focus-free send must land there too
			b.Type("#typewriter", "hi")
			b.SendKeysToWindowImmediately(biloba.Keys.Backspace)
			Ω("#typewriter").Should(b.HaveValue("h"))
		})

		It("mixes text and named keys into the focused element", func() {
			b.Type("#typewriter", "hi")
			// "hi" + "x" => "hix", Backspace removes the "x" => "hi", + "y" => "hiy"
			b.SendKeysToWindowImmediately("x", biloba.Keys.Backspace, "y")
			Ω("#typewriter").Should(b.HaveValue("hiy"))
		})

		It("fires document-level hotkey handlers when nothing is focused", func() {
			b.Blur("#typewriter") // ensure nothing holds focus
			Ω("#global-hotkey").Should(b.HaveInnerText("none"))
			b.SendKeysToWindowImmediately(biloba.Keys.Escape)
			Ω("#global-hotkey").Should(b.HaveInnerText("Escape"))
		})

		It("fails the spec when no keys are provided", func() {
			b.SendKeysToWindowImmediately()
			ExpectFailures(ContainSubstring("SendKeysToWindowImmediately requires at least one key"))
		})

		It("fails the spec when only modifiers (no key) are provided", func() {
			b.SendKeysToWindowImmediately(b.Shift())
			ExpectFailures(ContainSubstring("SendKeysToWindowImmediately requires at least one key"))
		})

		It("supports the expanded set of named keys", func() {
			b.Focus("#editor")
			b.SendKeysToWindowImmediately(biloba.Keys.F2)
			Ω("#last-combo").Should(b.HaveInnerText("F2"))
			b.SendKeysToWindowImmediately(biloba.Keys.Insert)
			Ω("#last-combo").Should(b.HaveInnerText("Insert"))
			// Space is printable, so assert it types into the textarea (innerText collapses whitespace)
			b.SendKeysToWindowImmediately(biloba.Keys.Space)
			Ω("#editor").Should(b.HaveValue(" "))
		})
	})

	Describe("Modifiers", func() {
		It("holds a single modifier down while typing a key", func() {
			b.Type("#editor", biloba.Keys.Enter, b.Shift())
			Ω("#last-combo").Should(b.HaveInnerText("Shift+Enter"))
		})

		It("holds multiple modifiers down at once", func() {
			b.Type("#editor", biloba.Keys.Enter, b.Meta(), b.Shift())
			// the fixture renders flags in Shift,Ctrl,Alt,Meta order regardless of how they're passed
			Ω("#last-combo").Should(b.HaveInnerText("Shift+Meta+Enter"))
		})

		It("accepts a modifier in any position", func() {
			b.Type("#editor", b.Ctrl(), biloba.Keys.Enter)
			Ω("#last-combo").Should(b.HaveInnerText("Ctrl+Enter"))
		})

		It("holds modifiers down for the focused element via SendKeysToWindowImmediately", func() {
			b.Type("#editor", "x") // focuses the editor
			b.SendKeysToWindowImmediately(biloba.Keys.Enter, b.Meta())
			Ω("#last-combo").Should(b.HaveInnerText("Meta+Enter"))
		})

		It("holds modifiers down while Typing (e.g. select-all)", func() {
			b.Type("#editor", "a", b.Meta())
			Ω("#last-combo").Should(b.HaveInnerText("Meta+a"))
		})

		It("works through the Type matcher form", func() {
			Eventually("#editor").Should(b.Type("a", b.Meta()))
			Ω("#last-combo").Should(b.HaveInnerText("Meta+a"))
		})

		DescribeTable("a shortcut key types nothing and fires no keypress",
			func(modifier func() biloba.Modifier, flags string) {
				b.Type("#tracer", "a", modifier())
				Ω("#tracer").Should(b.HaveValue(""))
				Ω("#key-trace li").Should(b.EachHaveInnerText("keydown:a:"+flags, "keyup:a:"+flags))
			},
			Entry("Ctrl", func() biloba.Modifier { return b.Ctrl() }, "false,true,false,false"),
			Entry("Alt", func() biloba.Modifier { return b.Alt() }, "false,false,true,false"),
			Entry("Meta", func() biloba.Modifier { return b.Meta() }, "false,false,false,true"),
		)

		It("sends no character for a shortcut sent to the window either", func() {
			b.Type("#tracer", "x") // focuses the tracer
			b.SendKeysToWindowImmediately("a", b.Ctrl())
			Ω("#tracer").Should(b.HaveValue("x"))
			Ω("#key-trace li").Should(b.EachHaveInnerText(
				"keydown:x:false,false,false,false", "keypress:x:false,false,false,false", "keyup:x:false,false,false,false",
				"keydown:a:false,true,false,false", "keyup:a:false,true,false,false"))
		})

		It("still types the character for Shift alone", func() {
			b.Type("#tracer", "a", b.Shift())
			Ω("#tracer").Should(b.HaveValue("a"))
			Ω("#key-trace li").Should(b.EachHaveInnerText(
				"keydown:a:true,false,false,false", "keypress:a:true,false,false,false", "keyup:a:true,false,false,false"))
		})
	})
})

var _ = Describe("Key events a typed key produces", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/key_events.html")
		Eventually("#hello").Should(b.Exist())
	})

	DescribeTable("a keydown the page cancels types nothing and fires no keypress or input",
		func(selector string, key any, events ...string) {
			b.Type(selector, key)
			Eventually("#events li").Should(b.EachHaveInnerText(events))
			Ω(selector).Should(b.HaveValue(""))
		},
		Entry("Enter", "#cancels-enter", biloba.Keys.Enter, "keydown:Enter", "keyup:Enter"),
		Entry("a printable key", "#cancels-every-key", "a", "keydown:a", "keyup:a"),
		Entry("a shifted printable key", "#cancels-every-key", "A", "keydown:A", "keyup:A"),
		Entry("a key outside the US layout", "#cancels-every-key", "é", "keydown:Unidentified", "keyup:Unidentified"),
	)

	It("types the keys that follow a cancelled one", func() {
		b.Type("#cancels-enter", biloba.Keys.Enter, "a")
		Eventually("#events li").Should(b.EachHaveInnerText(
			"keydown:Enter", "keyup:Enter",
			"keydown:a", "keypress:a", "beforeinput:insertText", "input:insertText", "keyup:a"))
		Ω("#cancels-enter").Should(b.HaveValue("a"))
	})

	It("adds no paragraph of the browser's own to an editor that handles Enter on keydown, as CodeMirror does", func() {
		b.Type("#handles-enter", biloba.Keys.Enter)
		Eventually("#events li").Should(b.EachHaveInnerText("keydown:Enter", "keyup:Enter"))
		Ω("#handles-enter p").Should(b.EachHaveInnerText("one two", "handled"))
	})

	Describe("a keydown the page leaves alone", func() {
		It("types a newline into a textarea on Enter", func() {
			b.Type("#plain-textarea", biloba.Keys.Enter)
			Eventually("#events li").Should(b.EachHaveInnerText(
				"keydown:Enter", "keypress:Enter", "beforeinput:insertLineBreak", "input:insertLineBreak", "keyup:Enter"))
			Ω("#plain-textarea").Should(b.HaveValue("\n"))
		})

		It("splits the paragraph in a contenteditable on Enter", func() {
			b.Type("#plain-editable", biloba.Keys.Enter)
			Eventually("#events li").Should(b.EachHaveInnerText(
				"keydown:Enter", "keypress:Enter", "beforeinput:insertParagraph", "input:insertParagraph", "keyup:Enter"))
			Ω("#plain-editable p").Should(b.HaveCount(2))
		})

		It("types a printable key", func() {
			b.Type("#plain-textarea", "a")
			Eventually("#events li").Should(b.EachHaveInnerText(
				"keydown:a", "keypress:a", "beforeinput:insertText", "input:insertText", "keyup:a"))
			Ω("#plain-textarea").Should(b.HaveValue("a"))
		})

		It("submits a single-input form on Enter, after a keypress the input sees", func() {
			b.Type("#solo-input", biloba.Keys.Enter)
			Eventually("#events li").Should(b.EachHaveInnerText(
				"keydown:Enter", "keypress:Enter", "beforeinput:insertLineBreak", "submit", "keyup:Enter"))
		})
	})
})
