package biloba_test

import (
	"context"
	"net/url"
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("BlurFocused and HaveNothingFocused", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/focus.html")
		Eventually("#name").Should(b.Exist())
	})

	Describe("HaveNothingFocused", func() {
		It("passes on a fresh page, where the <body> is the activeElement", func() {
			Ω(b.Run("document.activeElement === document.body")).Should(BeTrue())
			Ω(b).Should(b.HaveNothingFocused())
		})

		It("passes when activeElement is null", func() {
			// a document with no <body> reports a null activeElement in some engines; stand in for it
			b.Run(`Object.defineProperty(document, "activeElement", {configurable: true, get: () => null})`)
			Ω(b).Should(b.HaveNothingFocused())
		})

		It("fails once an element has focus, and the failure names it", func() {
			b.Focus("#name")
			Eventually("#name").Should(b.BeFocused())
			matcher := b.HaveNothingFocused()
			Ω(matcher.Match(b)).Should(BeFalse())
			Ω(matcher.FailureMessage(b)).Should(Equal("Expected nothing to be focused, but <input#name.search> has focus"))
		})

		It("supports the negated form", func() {
			b.Focus("#name")
			Eventually("#name").Should(b.BeFocused())
			Ω(b).ShouldNot(b.HaveNothingFocused())
			Eventually(b).ShouldNot(b.HaveNothingFocused())

			matcher := b.HaveNothingFocused()
			b.BlurFocused()
			Ω(matcher.Match(b)).Should(BeTrue())
			Ω(matcher.NegatedFailureMessage(b)).Should(Equal("Expected something to be focused, but nothing has focus"))
		})

		It("polls: it passes once the page drops focus", func() {
			b.Focus("#name")
			Eventually("#name").Should(b.BeFocused())
			b.Run(`setTimeout(() => document.activeElement.blur(), 100)`)
			Eventually(b).Should(b.HaveNothingFocused())
		})

		It("counts a focused <iframe> as something, and names it", func() {
			b.Run(`document.getElementById("widget").focus()`)
			matcher := b.HaveNothingFocused()
			Ω(matcher.Match(b)).Should(BeFalse())
			Ω(matcher.FailureMessage(b)).Should(Equal("Expected nothing to be focused, but <iframe#widget> has focus"))
		})

		It("is a hard error to configure", func() {
			b.WithTimeout(time.Second).HaveNothingFocused()
			ExpectFailures(ContainSubstring("HaveNothingFocused(...) returns a matcher"))
		})
	})

	Describe("BlurFocused", func() {
		It("blurs the focused element, firing its blur handler", func() {
			b.Focus("#name")
			Eventually("#name").Should(b.BeFocused())
			Ω(b).ShouldNot(b.HaveNothingFocused())
			b.BlurFocused()
			Ω(b.Run("window.blurred")).Should(ConsistOf("name"))
			Ω(b).Should(b.HaveNothingFocused())
		})

		It("is a no-op, and succeeds, when nothing is focused", func() {
			b.BlurFocused()
			Ω(b.Run("window.blurred")).Should(BeEmpty())
			Ω(b).Should(b.HaveNothingFocused())
			b.BlurFocused()
		})

		It("is a no-op when activeElement is null", func() {
			b.Run(`Object.defineProperty(document, "activeElement", {configurable: true, get: () => null})`)
			b.BlurFocused()
			Ω(b).Should(b.HaveNothingFocused())
		})

		It("blurs a focused <iframe> element from the parent without reaching into it", func() {
			frame := `document.getElementById("widget").contentDocument`
			b.Run(`document.getElementById("widget").focus()`)
			Ω(b.Run(`document.activeElement.id`)).Should(Equal("widget"))
			Ω(b).ShouldNot(b.HaveNothingFocused())
			b.BlurFocused()
			Ω(b).Should(b.HaveNothingFocused())
			Ω(b.Run(`document.activeElement === document.body`)).Should(BeTrue())
			Ω(b.Run(frame + ` !== null`)).Should(BeTrue())
		})

		It("blurs the focused <iframe> when focus is inside it", func() {
			b.Run(`document.getElementById("widget").contentDocument.getElementById("iframe-btn").focus()`)
			Ω(b.Run(`document.activeElement.id`)).Should(Equal("widget"))
			b.BlurFocused()
			Eventually(b).Should(b.HaveNothingFocused())
		})

		It("rejects every config knob", func() {
			b.WithTimeout(time.Second).BlurFocused()
			ExpectFailures(ContainSubstring("BlurFocused does not support WithTimeout"))
			b.WithPolling(time.Second).BlurFocused()
			ExpectFailures(ContainSubstring("BlurFocused does not support WithPolling"))
			b.WithContext(context.Background()).BlurFocused()
			ExpectFailures(ContainSubstring("BlurFocused does not support WithContext"))
			b.Immediate().BlurFocused()
			ExpectFailures(ContainSubstring("BlurFocused does not support Immediate"))
		})
	})

	Describe("on a frame handle", func() {
		var frame *biloba.Biloba

		BeforeEach(func() {
			frameURL := crossOriginFixtureServer + "/frame-form.html"
			b.Navigate(fixtureServer + "/frames.html?child=" + url.QueryEscape(frameURL))
			Eventually("#form-frame").Should(b.Exist())
			frame = b.Frame(b.FrameMatching().WithURL(frameURL).WithDOMElement("#email"))
			Ω(frame).ShouldNot(BeNil())
		})

		It("looks at, and blurs, the frame's own document", func() {
			Ω(frame).Should(frame.HaveNothingFocused())
			frame.Focus("#email")
			Eventually("#email").Should(frame.BeFocused())

			matcher := frame.HaveNothingFocused()
			Ω(matcher.Match(frame)).Should(BeFalse())
			Ω(matcher.FailureMessage(frame)).Should(Equal("Expected nothing to be focused, but <input#email> has focus"))
			// the embedding page sees the frame as the thing that holds focus
			matcher = b.HaveNothingFocused()
			Ω(matcher.Match(b)).Should(BeFalse())
			Ω(matcher.FailureMessage(b)).Should(Equal("Expected nothing to be focused, but <iframe#form-frame> has focus"))

			frame.BlurFocused()
			Eventually(frame).Should(frame.HaveNothingFocused())
		})

		It("is a no-op on a frame with nothing focused", func() {
			frame.BlurFocused()
			Ω(frame).Should(frame.HaveNothingFocused())
		})
	})
})
