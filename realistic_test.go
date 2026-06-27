package biloba_test

import (
	"strconv"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("BeClickable and realistic interactions", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/realistic.html")
		Eventually("#heading").Should(b.Exist())
	})

	Describe("BeClickable", func() {
		It("passes for a visible, enabled, unobscured element", func() {
			Eventually("#plain-btn").Should(b.BeClickable())
		})

		It("fails for a disabled element", func() {
			// a disabled element fails the enabled guard; like Biloba's other multi-guard
			// matchers that surfaces as a non-match (with the guard message as the error)
			success, err := b.BeClickable().Match("#disabled-btn")
			Expect(success).To(BeFalse())
			Expect(err).To(MatchError(ContainSubstring("not enabled")))
		})

		It("fails for an element that is visible but obscured by an overlay", func() {
			Expect("#covered-btn").To(b.BeVisible()) // it IS visible (non-zero offset)...
			matcher := b.BeClickable()
			success, err := matcher.Match("#covered-btn")
			Expect(err).NotTo(HaveOccurred())
			Expect(success).To(BeFalse()) // ...but not clickable
			Expect(matcher.FailureMessage("#covered-btn")).To(ContainSubstring("obscured"))
		})

		It("fails for an element whose center is scrolled out of the viewport", func() {
			Expect("#below-btn").NotTo(b.BeClickable())
		})

		It("becomes clickable once the obscuring overlay is removed", func() {
			Expect("#covered-btn").NotTo(b.BeClickable())
			b.Run(`document.getElementById('cover').remove()`)
			Eventually("#covered-btn").Should(b.BeClickable())
		})
	})

	Describe("realistic Click", func() {
		It("clicks a plain element with real CDP input", func() {
			Eventually("#plain-btn").Should(b.Realistic().Click())
			Eventually("#plain-result").Should(b.HaveInnerText("clicked"))
		})

		It("scrolls an off-screen element into view before clicking it", func() {
			Eventually("#below-btn").Should(b.Realistic().Click())
			Eventually("#scroll-result").Should(b.HaveInnerText("clicked"))
		})

		It("clicks an element larger than the viewport at a visible point", func() {
			// #big is taller than the viewport, so its geometric center is off-screen; the click
			// point is clamped to the visible intersection
			Eventually("#big").Should(b.Realistic().Click())
			Eventually("#big-result").Should(b.HaveInnerText("clicked"))
		})

		It("waits for a moving element to settle before clicking it", func() {
			// #moving-btn transitions into place on load; the stability wait clicks its settled spot
			Eventually("#moving-btn").Should(b.Realistic().Click())
			Eventually("#moving-result").Should(b.HaveInnerText("clicked"))
		})

		It("moves the pointer before pressing, so hover-gated clicks register", func() {
			// #gated-btn only counts a click if a mouseover preceded it
			Eventually("#gated-btn").Should(b.Realistic().Click())
			Eventually("#gated-result").Should(b.HaveInnerText("clicked"))
		})

		It("does not register the hover-gated click via plain (synthetic) Click", func() {
			// plain Click fires el.click() with no preceding pointer movement
			Eventually("#gated-btn").Should(b.Click())
			Expect("#gated-result").To(b.HaveInnerText("no"))
		})

		It("refuses to click through an occluding overlay - unlike plain Click", func() {
			// plain Click fires el.click() directly and so clicks straight through the overlay
			Eventually("#covered-btn").Should(b.Click())
			Eventually("#covered-result").Should(b.HaveInnerText("clicked"))

			// realistic Click dispatches a real mouse event, which would land on the overlay, so
			// it refuses to click the hidden button: the matcher never matches (it stays "present
			// but not actionable") rather than clicking through, leaving the result untouched
			b.Run(`document.getElementById('covered-result').textContent = 'reset'`)
			Expect("#covered-btn").NotTo(b.Realistic().Click())
			Expect("#covered-result").To(b.HaveInnerText("reset"))
		})
	})

	Describe("realistic DblClick", func() {
		It("dispatches a real double-click (two clicks plus dblclick)", func() {
			Eventually("#dbl-btn").Should(b.Realistic().DblClick())
			Eventually("#dbl-result").Should(b.HaveInnerText("double"))
			Expect("#dbl-clicks").To(b.HaveInnerText("2"))
		})

		It("scrolls an off-screen element into view before double-clicking", func() {
			Eventually("#dbl-btn").Should(b.Realistic().DblClick())
			Eventually("#dbl-result").Should(b.HaveInnerText("double"))
		})
	})

	Describe("realistic RightClick", func() {
		It("dispatches a real right-button click that fires contextmenu", func() {
			Eventually("#ctx-btn").Should(b.Realistic().RightClick())
			Eventually("#ctx-result").Should(b.HaveInnerText("menu"))
		})
	})

	Describe("realistic DragTo", func() {
		It("drags the source onto the target with real pointer input", func() {
			Eventually("#drag-src").Should(b.Realistic().DragTo("#drop-zone"))
			Eventually("#drop-result").Should(b.HaveInnerText("dropped"))
		})
	})

	Describe("realistic ScrollWheel", func() {
		It("scrolls the element with real wheel input", func() {
			Eventually("#scroll-box").Should(b.HaveProperty("scrollTop", BeEquivalentTo(0)))
			Eventually("#scroll-box").Should(b.Realistic().ScrollWheel(0, 200))
			Eventually("#wheel-result").Should(b.HaveInnerText("wheeled"))
			Eventually("#scroll-box").Should(b.HaveProperty("scrollTop", BeNumerically(">", 0)))
		})

		It("scrolls a target pinned near the bottom of the viewport with real wheel input", func() {
			// #bottom-scroll-box sits at the document's end, so scrollToStablePoint cannot center it -
			// its centroid stays near the viewport bottom, where full ("new") headless Chrome used to
			// silently drop trusted wheel input (the emulated layout viewport was taller than the real
			// compositor input surface).  This guards that the layout-vs-compositor mismatch is fixed.
			Eventually("#bottom-scroll-box").Should(b.HaveProperty("scrollTop", BeEquivalentTo(0)))
			Eventually("#bottom-scroll-box").Should(b.Realistic().ScrollWheel(0, 200))
			Eventually("#bottom-wheel-result").Should(b.HaveInnerText("wheeled"))
			Eventually("#bottom-scroll-box").Should(b.HaveProperty("scrollTop", BeNumerically(">", 0)))
		})
	})

	Describe("realistic Click with b.At(offset)", func() {
		It("clicks at the requested offset from the element's top-left corner with real input", func() {
			Eventually("#click-pad").Should(b.Realistic().Click(b.At(30, 40)))
			var x, y int
			Eventually(func(g Gomega) {
				var s string
				g.Expect("#click-pad-result").To(b.GetProperty("innerText", &s))
				parts := strings.Split(s, ",")
				g.Expect(parts).To(HaveLen(2))
				var err error
				x, err = strconv.Atoi(parts[0])
				g.Expect(err).NotTo(HaveOccurred())
				y, err = strconv.Atoi(parts[1])
				g.Expect(err).NotTo(HaveOccurred())
			}).Should(Succeed())
			Expect(x).To(BeNumerically("~", 30, 2))
			Expect(y).To(BeNumerically("~", 40, 2))
		})
	})

	Describe("realistic MiddleClick", func() {
		It("dispatches a real middle-button click that fires auxclick", func() {
			Eventually("#aux-btn").Should(b.Realistic().MiddleClick())
			Eventually("#aux-result").Should(b.HaveInnerText("middle"))
		})
	})

	Describe("realistic Click with modifiers", func() {
		It("dispatches a real click carrying the modifier", func() {
			Eventually("#mod-btn").Should(b.Realistic().Click(b.Shift()))
			Eventually("#mod-result").Should(b.HaveInnerText("shift"))
		})
	})

	Describe("realistic Tap", func() {
		It("dispatches a real touch that fires touchend", func() {
			Eventually("#tap-btn").Should(b.Realistic().Tap())
			Eventually("#tap-result").Should(b.HaveInnerText("tapped"))
		})
	})

	Describe("realistic Type", func() {
		It("scrolls an off-screen input into view before typing into it", func() {
			Eventually("#below-input").Should(b.Realistic().Type("typed"))
			Expect("#below-input").To(b.HaveValue("typed"))
		})
	})

	Describe("realistic SetValue", func() {
		It("types a real value into a text input (and fires change on blur)", func() {
			Eventually("#text-input").Should(b.Realistic().SetValue("hello"))
			Expect("#text-input").To(b.HaveValue("hello"))
			Eventually("#text-changed").Should(b.HaveInnerText("yes"))
		})

		It("toggles a checkbox with a real click when it isn't in the desired state", func() {
			Eventually("#check-input").Should(b.HaveValue(false))
			Eventually("#check-input").Should(b.Realistic().SetValue(true))
			Expect("#check-input").To(b.BeChecked())
			Eventually("#check-changed").Should(b.HaveInnerText("yes"))
		})

		It("leaves a checkbox untouched when it is already in the desired state", func() {
			Eventually("#check-input").Should(b.Realistic().SetValue(false)) // already unchecked
			Expect("#check-input").NotTo(b.BeChecked())
			Expect("#check-changed").To(b.HaveInnerText("no")) // no click => no change event
		})
	})

	Describe("realistic Hover", func() {
		It("activates real CSS :hover, revealing a submenu - unlike plain Hover", func() {
			// plain Hover fires synthetic events but does not activate CSS :hover
			Eventually("#menu").Should(b.Hover())
			Expect("#submenu").NotTo(b.BeVisible())

			// realistic Hover moves the real mouse, which activates CSS :hover
			Eventually("#menu").Should(b.Realistic().Hover())
			Eventually("#submenu").Should(b.BeVisible())
		})

		It("hovers then clicks a submenu item exposed only by :hover", func() {
			rb := b.Realistic()
			Eventually("#menu").Should(rb.Hover())
			Eventually("#submenu-item").Should(b.BeVisible())
			Eventually("#submenu-item").Should(rb.Click())
			Eventually("#hover-result").Should(b.HaveInnerText("selected"))
		})
	})

	Describe("realistic Click across a same-origin iframe boundary", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/shadow.html")
			Eventually("#hello").Should(b.Exist())
		})

		It("translates iframe-local coordinates to top-level viewport coordinates", func() {
			// the button lives inside #inner (an iframe positioned well below the top-left),
			// so its in-iframe coordinates must be translated by the iframe's offset or the
			// real mouse click lands on the wrong spot
			Eventually("#inner >>> #iframe-btn").Should(b.Exist())
			Eventually("#inner >>> #iframe-btn").Should(b.Realistic().Click())
			Eventually("#inner >>> #iframe-btn").Should(b.HaveInnerText("Iframe Clicked"))
		})
	})
})
