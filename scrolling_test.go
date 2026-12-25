package biloba_test

import (
	"net/url"
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

// fixtures/scrolling.html makes every scroller (the page included) scroll-behavior: smooth, so a scroll
// that honored the CSS would still be at its starting offset when the next read arrives.
var _ = Describe("Scrolling", func() {
	// offsetNow reads the scroll offset once, with no polling, so a smooth scroll still in flight shows.
	offsetNow := func(sel any) biloba.ScrollOffset { return b.Immediate().GetScrollOffset(sel) }
	pageY := func() float64 { return b.Run("window.scrollY").(float64) }
	pageX := func() float64 { return b.Run("window.scrollX").(float64) }
	// centerDelta is how far el's center sits from the center of scroller's client area, on each axis.
	centerDelta := func(el, scroller string) (float64, float64) {
		d := b.Run(`((el, s) => {
			let e = document.querySelector(el).getBoundingClientRect(), sc = document.querySelector(s)
			let c = sc === document.documentElement ? {top: 0, left: 0} : sc.getBoundingClientRect()
			let top = c.top + sc.clientTop, left = c.left + sc.clientLeft
			return [(e.top + e.bottom) / 2 - (top + sc.clientHeight / 2), (e.left + e.right) / 2 - (left + sc.clientWidth / 2)]
		})(` + "`" + el + "`, `" + scroller + "`)").([]any)
		return d[0].(float64), d[1].(float64)
	}

	BeforeEach(func() {
		b.Navigate(fixtureServer + "/scrolling.html")
		Eventually("#target").Should(b.Exist())
	})

	It("uses a fixture whose scrollers are smooth", func() {
		if b.Run(`matchMedia("(prefers-reduced-motion: reduce)").matches`) == true {
			Skip("this machine has animations turned off, as Windows Server does out of the box, and Chrome then scrolls at once whatever the page asks for")
		}
		Ω(b.Run(`(() => { let s = document.querySelector(".scroller"); s.scrollTop = 400; return s.scrollTop })()`)).Should(BeNumerically("<", 400))
		Ω(b.Run(`(() => { window.scrollTo(0, 400); return window.scrollY })()`)).Should(BeNumerically("<", 400))
	})

	Describe("ScrollIntoView", func() {
		Describe("the existing paths are instant under scroll-behavior: smooth", func() {
			It("scrolls the page instantly with no options", func() {
				b.ScrollIntoView("#page-target")
				Ω(pageY()).Should(BeNumerically(">", 1000))
			})

			It("scrolls a container instantly with WithinScroller", func() {
				// these paths land the target at the container's border-box top, 5px of border above its client area
				b.ScrollIntoView("#target", b.WithinScroller(".scroller"))
				Ω(offsetNow(".scroller").Top).Should(BeNumerically("~", 605, 1))
			})

			It("scrolls instantly with AtTopOffset", func() {
				b.ScrollIntoView("#target", b.AtTopOffset(20))
				Ω(offsetNow(".scroller").Top).Should(BeNumerically("~", 585, 1))
			})

			It("scrolls instantly in the bridge itself, before the next read", func() {
				Ω(b.Run(`(() => { _biloba.scrollIntoViewP("s#target", {container: "s.scroller"}); return document.querySelector(".scroller").scrollTop })()`)).Should(BeNumerically("~", 605, 1))
			})
		})

		Describe("Centered", func() {
			It("centers the element vertically through the native scrollIntoView", func() {
				b.ScrollIntoView("#target", b.Centered())
				dy, _ := centerDelta("#target", ".scroller")
				Ω(dy).Should(BeNumerically("~", 0, 1))
				Ω(offsetNow(".scroller").Top).Should(BeNumerically(">", 0))
			})

			It("scrolls every scrollable ancestor: a bar inside a self-scrolling card body inside a scroller", func() {
				b.ScrollIntoView("#bar", b.Centered())
				Ω(offsetNow("#card-body").Top).Should(BeNumerically(">", 0))
				Ω(offsetNow(".scroller").Top).Should(BeNumerically(">", 0))
				dy, _ := centerDelta("#bar", "#card-body")
				Ω(dy).Should(BeNumerically("~", 0, 1))
				dy, _ = centerDelta("#bar", ".scroller")
				Ω(dy).Should(BeNumerically("~", 0, 1))
			})

			It("works in the matcher form", func() {
				Eventually("#target").Should(b.ScrollIntoView(b.Centered()))
				dy, _ := centerDelta("#target", ".scroller")
				Ω(dy).Should(BeNumerically("~", 0, 1))
			})
		})

		Describe("Aligned", func() {
			It("centers inline with block nearest, leaving the page where it is", func() {
				b.ScrollTo("html", b.ScrollTop(200))
				b.ScrollIntoView("#thumb-5", b.Aligned(biloba.ScrollNearest, biloba.ScrollCenter))
				_, dx := centerDelta("#thumb-5", ".gallery")
				Ω(dx).Should(BeNumerically("~", 0, 1))
				Ω(pageY()).Should(BeNumerically("~", 200, 0.5))
			})

			It("aligns start and end", func() {
				b.ScrollIntoView("#target", b.Aligned(biloba.ScrollStart, biloba.ScrollStart))
				Ω(offsetNow(".scroller").Top).Should(BeNumerically("~", 600, 1))
				Ω(offsetNow(".scroller").Left).Should(BeNumerically("~", 500, 1))
			})

			Context("WithinScroller", func() {
				It("aligns against the container on both axes, instantly, and leaves the page alone", func() {
					b.ScrollTo("html", b.ScrollTop(10), b.ScrollLeft(5))
					b.ScrollIntoView("#target", b.WithinScroller(".scroller"), b.Aligned(biloba.ScrollCenter, biloba.ScrollCenter))
					dy, dx := centerDelta("#target", ".scroller")
					Ω(dy).Should(BeNumerically("~", 0, 1))
					Ω(dx).Should(BeNumerically("~", 0, 1))
					Ω(pageY()).Should(BeNumerically("~", 10, 0.5))
					Ω(pageX()).Should(BeNumerically("~", 5, 0.5))
				})

				It("aligns the end edges", func() {
					b.ScrollIntoView("#target", b.WithinScroller(".scroller"), b.Aligned(biloba.ScrollEnd, biloba.ScrollEnd))
					offset := offsetNow(".scroller")
					clientHeight := b.GetProperty(".scroller", "clientHeight").(float64)
					clientWidth := b.GetProperty(".scroller", "clientWidth").(float64)
					Ω(offset.Top).Should(BeNumerically("~", 640-clientHeight, 1))
					Ω(offset.Left).Should(BeNumerically("~", 540-clientWidth, 1))
				})

				It("does not move for nearest when the element is already in view", func() {
					b.ScrollTo(".scroller", b.ScrollTop(550), b.ScrollLeft(450))
					b.ScrollIntoView("#target", b.WithinScroller(".scroller"), b.Aligned(biloba.ScrollNearest, biloba.ScrollNearest))
					Ω(offsetNow(".scroller").Top).Should(BeNumerically("~", 550, 0.5))
					Ω(offsetNow(".scroller").Left).Should(BeNumerically("~", 450, 0.5))
				})

				It("brings an element below the container in with nearest, aligning its bottom", func() {
					b.ScrollIntoView("#target", b.WithinScroller(".scroller"), b.Aligned(biloba.ScrollNearest, biloba.ScrollStart))
					clientHeight := b.GetProperty(".scroller", "clientHeight").(float64)
					Ω(offsetNow(".scroller").Top).Should(BeNumerically("~", 640-clientHeight, 1))
				})

				It("centers against the page when the container is the page", func() {
					b.ScrollIntoView("#page-target", b.WithinScroller("html"), b.Centered())
					dy, _ := centerDelta("#page-target", "html")
					Ω(dy).Should(BeNumerically("~", 0, 1))
				})
			})

			It("refuses an alignment combined with AtTopOffset at once, even when the element is missing", func() {
				start := time.Now()
				b.ScrollIntoView("#nope", b.Centered(), b.AtTopOffset(10))
				ExpectFailures(ContainSubstring("cannot be combined with b.AtTopOffset"))
				b.ScrollIntoView(b.AtTopOffset(10), b.Aligned(biloba.ScrollStart, biloba.ScrollEnd))
				ExpectFailures(ContainSubstring("cannot be combined with b.AtTopOffset"))
				Ω(time.Since(start)).Should(BeNumerically("<", 500*time.Millisecond))
			})

			It("refuses a value that is not a ScrollAlignment", func() {
				b.ScrollIntoView("#target", b.Aligned("middle", biloba.ScrollStart))
				ExpectFailures(ContainSubstring(`"middle" is not a ScrollAlignment`))
			})

			It("refuses it in the bridge too", func() {
				r := b.Run(`_biloba.scrollIntoViewP("s#target", {block: "center", hasOffset: true, offset: 3})`).(map[string]any)
				Ω(r["fatal"]).Should(BeTrue())
				Ω(r["error"]).Should(ContainSubstring("cannot be combined with a top offset"))
			})
		})
	})

	Describe("ScrollTo", func() {
		It("sets one axis and leaves the other where it is", func() {
			b.ScrollTo(".scroller", b.ScrollLeft(30))
			b.ScrollTo(".scroller", b.ScrollTop(400))
			Ω(offsetNow(".scroller")).Should(And(HaveField("Top", BeNumerically("~", 400, 0.5)), HaveField("Left", BeNumerically("~", 30, 0.5))))
			b.ScrollTo(".scroller", b.ScrollLeft(70))
			Ω(offsetNow(".scroller")).Should(And(HaveField("Top", BeNumerically("~", 400, 0.5)), HaveField("Left", BeNumerically("~", 70, 0.5))))
		})

		It("sets both axes", func() {
			b.ScrollTo(".scroller", b.ScrollLeft(12), b.ScrollTop(34))
			Ω(offsetNow(".scroller")).Should(And(HaveField("Top", BeNumerically("~", 34, 0.5)), HaveField("Left", BeNumerically("~", 12, 0.5))))
		})

		It("scrolls to the end of an axis with ScrollTopMax and ScrollLeftMax, as scrollTop = scrollHeight does", func() {
			b.ScrollTo(".scroller", b.ScrollLeft(30))
			b.ScrollTo(".scroller", b.ScrollTopMax())
			offset := offsetNow(".scroller")
			Ω(offset.Top).Should(BeNumerically("~", offset.MaxTop, 0.5))
			Ω(offset.Left).Should(BeNumerically("~", 30, 0.5))

			b.ScrollTo(".gallery", b.ScrollLeftMax())
			offset = offsetNow(".gallery")
			Ω(offset.MaxLeft).Should(BeNumerically(">", 0))
			Ω(offset.Left).Should(BeNumerically("~", offset.MaxLeft, 0.5))

			b.ScrollTo(".scroller", b.ScrollLeftMax(), b.ScrollTop(0))
			offset = offsetNow(".scroller")
			Ω(offset.Left).Should(BeNumerically("~", offset.MaxLeft, 0.5))
			Ω(offset.Top).Should(BeZero())
		})

		It("scrolls the page through html, as window.scrollTo does", func() {
			b.ScrollTo("html", b.ScrollTop(400))
			Ω(pageY()).Should(BeNumerically("~", 400, 0.5))
			Ω(offsetNow("html").Top).Should(BeNumerically("~", 400, 0.5))
			b.ScrollTo("html", b.ScrollTopMax())
			offset := offsetNow("html")
			Ω(offset.Top).Should(BeNumerically("~", offset.MaxTop, 0.5))
			Ω(pageY()).Should(BeNumerically("~", offset.MaxTop, 0.5))
		})

		It("fires the page's scroll event, which it does not wait for", func() {
			Ω(b.Run(`(() => { _biloba.scrollToP("s.scroller", null, 300); return [window.scrolled.scroller === true, document.querySelector(".scroller").scrollTop] })()`)).Should(Equal([]any{false, 300.0}))
			Eventually(`window.scrolled.scroller === true`).Should(b.EvaluateTo(BeTrue()))

			b.ScrollTo("html", b.ScrollTop(100))
			Eventually(`window.scrolled.document === true`).Should(b.EvaluateTo(BeTrue()))
		})

		Context("on an element that appears later", func() {
			BeforeEach(func() {
				b.Navigate(fixtureServer + "/scrolling.html?late")
				Eventually("#target").Should(b.Exist())
			})

			It("polls until the element is present, then writes", func() {
				b.ScrollTo("#late-scroller", b.ScrollTop(80))
				Ω(offsetNow("#late-scroller").Top).Should(BeNumerically("~", 80, 0.5))
			})

			It("works as a matcher", func() {
				Eventually("#late-scroller").Should(b.ScrollTo(b.ScrollTop(50)))
				Ω(offsetNow("#late-scroller").Top).Should(BeNumerically("~", 50, 0.5))
			})
		})

		It("fails fast under Immediate() when the element is missing", func() {
			start := time.Now()
			b.Immediate().ScrollTo("#nope", b.ScrollTop(10))
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #nope"))
			Ω(time.Since(start)).Should(BeNumerically("<", 500*time.Millisecond))
		})

		It("times out when the element never appears", func() {
			b.WithTimeout(60*time.Millisecond).ScrollTo("#nope", b.ScrollTop(10))
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("requires a scroll position", func() {
			b.ScrollTo(".scroller")
			ExpectFailures(ContainSubstring("ScrollTo requires at least one scroll position"))
			b.ScrollTo()
			ExpectFailures(ContainSubstring("ScrollTo requires at least one scroll position"))
			b.ScrollTo(".scroller", 400)
			ExpectFailures(ContainSubstring("expected a selector or a scroll position"))
		})
	})

	Describe("ScrollBy", func() {
		It("scrolls by the deltas, negative ones included", func() {
			b.ScrollBy(".scroller", 0, 100)
			b.ScrollBy(".scroller", 0, 100)
			Ω(offsetNow(".scroller").Top).Should(BeNumerically("~", 200, 0.5))
			b.ScrollBy(".scroller", 40, -150)
			Ω(offsetNow(".scroller")).Should(And(HaveField("Top", BeNumerically("~", 50, 0.5)), HaveField("Left", BeNumerically("~", 40, 0.5))))
		})

		It("scrolls the page through html", func() {
			b.ScrollBy("html", 0, 300)
			b.ScrollBy("html", 0, -100)
			Ω(pageY()).Should(BeNumerically("~", 200, 0.5))
		})

		Context("on an element that appears later", func() {
			BeforeEach(func() {
				b.Navigate(fixtureServer + "/scrolling.html?late")
				Eventually("#target").Should(b.Exist())
			})

			It("scrolls once, on the attempt that finds the element", func() {
				b.ScrollBy("#late-scroller", 0, 40)
				Ω(offsetNow("#late-scroller").Top).Should(BeNumerically("~", 40, 0.5))
			})

			It("works as a matcher", func() {
				Eventually("#late-scroller").Should(b.ScrollBy(0, 30))
				Ω(offsetNow("#late-scroller").Top).Should(BeNumerically("~", 30, 0.5))
			})
		})

		It("fails fast under Immediate() when the element is missing", func() {
			b.Immediate().ScrollBy("#nope", 0, 10)
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #nope"))
		})

		It("requires numeric deltas", func() {
			b.ScrollBy(".scroller", "a", "b")
			ExpectFailures("ScrollBy requires numeric dx and dy")
			b.ScrollBy(".scroller")
			ExpectFailures(ContainSubstring("ScrollBy requires a dx and dy"))
		})
	})

	Describe("in frames", func() {
		It("scrolls through a >>> selector into a same-origin iframe", func() {
			b.Navigate(fixtureServer + "/frames.html?child=" + url.QueryEscape("/scrolling.html"))
			Eventually("#form-frame >>> #target").Should(b.Exist())
			b.ScrollTo("#form-frame >>> .scroller", b.ScrollTop(120))
			b.ScrollBy("#form-frame >>> .scroller", 0, 10)
			Ω(offsetNow("#form-frame >>> .scroller").Top).Should(BeNumerically("~", 130, 0.5))
			b.ScrollIntoView("#form-frame >>> #target", b.WithinScroller("#form-frame >>> .scroller"), b.Centered())
			Ω(offsetNow("#form-frame >>> .scroller").Top).Should(BeNumerically(">", 400))
		})

		It("scrolls through a cross-origin frame handle", func() {
			frameURL := crossOriginFixtureServer + "/scrolling.html"
			b.Navigate(fixtureServer + "/frames.html?child=" + url.QueryEscape(frameURL))
			frame := b.Frame(b.FrameMatching().WithURL(frameURL).WithDOMElement(".scroller"))
			Ω(frame).ShouldNot(BeNil())
			frame.ScrollTo(".scroller", b.ScrollTop(120))
			frame.ScrollBy(".scroller", 5, 0)
			Ω(frame.Immediate().GetScrollOffset(".scroller")).Should(And(HaveField("Top", BeNumerically("~", 120, 0.5)), HaveField("Left", BeNumerically("~", 5, 0.5))))
			frame.ScrollTo("html", b.ScrollTop(300))
			Ω(frame.Run("window.scrollY")).Should(BeNumerically("~", 300, 0.5))
			Ω(pageY()).Should(BeZero())
		})
	})
})
