package biloba_test

import (
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/onsi/biloba"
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
			b.Realistic().Click("#plain-btn")
			Eventually("#plain-result").Should(b.HaveInnerText("clicked"))
		})

		It("supports the matcher form", func() {
			Eventually("#plain-btn").Should(b.Realistic().Click())
			Eventually("#plain-result").Should(b.HaveInnerText("clicked"))
		})

		It("scrolls an off-screen element into view before clicking it", func() {
			b.Realistic().Click("#below-btn")
			Eventually("#scroll-result").Should(b.HaveInnerText("clicked"))
		})

		It("leaves the page where it is when the element is already on screen and clickable", func() {
			b.Run(`window.scrollTo(0, 5)`)
			Eventually(`window.scrollY`).Should(b.EvaluateTo(5.))
			b.Realistic().Click("#plain-btn")
			Eventually("#plain-result").Should(b.HaveInnerText("clicked"))
			b.Realistic().Hover("#plain-btn")
			b.Realistic().Click("#click-pad", b.At(10, 10))
			Ω(`window.scrollY`).Should(b.EvaluateTo(5.), "nothing needed scrolling, so nothing scrolled")

			b.Realistic().Click("#below-btn")
			Eventually("#scroll-result").Should(b.HaveInnerText("clicked"))
			Ω(`window.scrollY`).ShouldNot(b.EvaluateTo(5.), "an off-screen element is still scrolled in")
		})

		It("clicks an element larger than the viewport at a visible point", func() {
			// #big is taller than the viewport, so its geometric center is off-screen; the click
			// point is clamped to the visible intersection
			b.Realistic().Click("#big")
			Eventually("#big-result").Should(b.HaveInnerText("clicked"))
		})

		It("waits for a moving element to settle before clicking it", func() {
			// #moving-btn transitions into place on load; the stability wait clicks its settled spot
			b.Realistic().Click("#moving-btn")
			Eventually("#moving-result").Should(b.HaveInnerText("clicked"))
		})

		It("moves the pointer before pressing, so hover-gated clicks register", func() {
			// #gated-btn only counts a click if a mouseover preceded it
			b.Realistic().Click("#gated-btn")
			Eventually("#gated-result").Should(b.HaveInnerText("clicked"))
		})

		It("does not register the hover-gated click via plain (synthetic) Click", func() {
			// plain Click fires el.click() with no preceding pointer movement
			b.Click("#gated-btn")
			Expect("#gated-result").To(b.HaveInnerText("no"))
		})

		It("refuses to click through an occluding overlay - unlike plain Click", func() {
			// plain Click fires el.click() directly and so clicks straight through the overlay
			b.Click("#covered-btn")
			Eventually("#covered-result").Should(b.HaveInnerText("clicked"))

			// realistic Click dispatches a real mouse event, which would land on the overlay,
			// so it refuses and fails the spec rather than clicking the hidden button
			b.Run(`document.getElementById('covered-result').textContent = 'reset'`)
			b.Realistic().WithTimeout(time.Millisecond * 60).Click("#covered-btn")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("#covered-btn is not actionable: hit-test at its centre"),
			))
			Expect("#covered-result").To(b.HaveInnerText("reset"))
		})
	})

	Describe("saying why a realistic click was refused", func() {
		var rb *biloba.Biloba
		BeforeEach(func() { rb = b.Realistic().WithTimeout(time.Millisecond * 60) })

		It("names the element covering the centre of the target", func() {
			rb.Click("#covered-btn")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("hit-test at its centre → viewport ("),
				ContainSubstring("landed on div#cover, not the target; target rect "),
				Not(ContainSubstring("ancestor")),
			))
		})

		It("says it at once under Immediate, and for the matcher form", func() {
			b.Realistic().Immediate().Click("#covered-btn")
			ExpectFailures(SatisfyAll(ContainSubstring("#covered-btn is not actionable"), ContainSubstring("landed on div#cover, not the target")))

			NewWithT(gt).Eventually("#covered-btn").WithTimeout(60 * time.Millisecond).Should(b.Realistic().Click())
			ExpectFailures(ContainSubstring("landed on div#cover, not the target"))
		})

		It("names the element and the offset of a covered point, and the tap, double-click and right-click that share the check", func() {
			rb.Tap("#covered-btn", b.At(3, 4))
			rb.DblClick("#covered-btn", b.At(3, 4))
			rb.RightClick("#covered-btn", b.At(3, 4))
			ExpectFailures(
				ContainSubstring("hit-test at offset (3,4) → viewport ("),
				ContainSubstring("hit-test at offset (3,4) → viewport ("),
				ContainSubstring("hit-test at offset (3,4) → viewport ("),
			)
		})

		It("says an ancestor is what a rounded corner hit-tests to, rather than an overlay", func() {
			rb.Click("#round-btn", b.At(2, 2))
			ExpectFailures(SatisfyAll(
				ContainSubstring("hit-test at offset (2,2) → viewport ("),
				ContainSubstring(`landed on div#round-wrap.round-wrap[data-testid="round-wrap"], not the target; target rect `),
				ContainSubstring("(an ancestor of the target, likely a rounded corner, padding or a non-hit-testable part of the target at that point)"),
				Not(ContainSubstring("pixel-snapped")), // 2px from the edge is not on it
			))
		})

		It("says to move the offset inward when a point sits on the edge of an inline span", func() {
			width := b.GetBoundingBox("#inline-span").Width
			rb.Click("#inline-span", b.At(width+0.5, 4))
			ExpectFailures(SatisfyAll(
				ContainSubstring("landed on p#inline-p, not the target"),
				ContainSubstring("(an ancestor of the target"),
				ContainSubstring("text and inline boxes hit-test against pixel-snapped bounds; move the offset inward"),
			))
		})

		It("does not suggest the edge when the point is well inside the target", func() {
			rb.Click("#covered-btn", b.At(10, 10))
			ExpectFailures(SatisfyAll(ContainSubstring("landed on div#cover"), Not(ContainSubstring("pixel-snapped"))))
		})

		It("says the point is outside the viewport", func() {
			rb.Click("#plain-btn", b.At(5000, 5))
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("the point is outside the viewport (it is at ("),
			))
		})

		It("says the target is disabled", func() {
			rb.Click("#disabled-btn")
			ExpectFailures(SatisfyAll(ContainSubstring("#disabled-btn is not actionable: the target is disabled")))
		})
	})

	Describe("realistic ClickEachImmediately", func() {
		It("clicks every matching element with real input", func() {
			b.Realistic().ClickEachImmediately(".each-btn")
			Eventually(".each-btn").Should(b.EachHaveInnerText("clicked", "clicked", "clicked"))
		})
	})

	Describe("realistic ClickEachImmediately over matches that are not all reachable", func() {
		It("clicks only the match that is neither covered nor disabled", func() {
			b.Realistic().ClickEachImmediately(".reach-btn")
			Expect(b.Run("window.trustedClicks")).To(Equal([]any{"reach-open"}))
		})
	})

	Describe("realistic DblClick", func() {
		It("dispatches a real double-click (two clicks plus dblclick)", func() {
			b.Realistic().DblClick("#dbl-btn")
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
			b.Realistic().RightClick("#ctx-btn")
			Eventually("#ctx-result").Should(b.HaveInnerText("menu"))
		})
	})

	Describe("realistic DragTo", func() {
		It("drags the source onto the target with real pointer input", func() {
			b.Realistic().DragTo("#drag-src", "#drop-zone")
			Eventually("#drop-result").Should(b.HaveInnerText("dropped"))
		})
	})

	Describe("realistic ScrollWheel", func() {
		It("scrolls the element with real wheel input", func() {
			Expect(b.GetProperty("#scroll-box", "scrollTop")).To(BeEquivalentTo(0))
			b.Realistic().ScrollWheel("#scroll-box", 0, 200)
			Eventually("#wheel-result").Should(b.HaveInnerText("wheeled"))
			Eventually(func() float64 {
				return b.GetProperty("#scroll-box", "scrollTop").(float64)
			}).Should(BeNumerically(">", 0))
		})

		It("scrolls a target pinned near the bottom of the viewport with real wheel input", func() {
			// #bottom-scroll-box sits at the document's end, so scrollToStablePoint cannot center it -
			// its centroid stays near the viewport bottom, where full ("new") headless Chrome used to
			// silently drop trusted wheel input (the emulated layout viewport was taller than the real
			// compositor input surface).  This guards that the layout-vs-compositor mismatch is fixed.
			Expect(b.GetProperty("#bottom-scroll-box", "scrollTop")).To(BeEquivalentTo(0))
			b.Realistic().ScrollWheel("#bottom-scroll-box", 0, 200)
			Eventually("#bottom-wheel-result").Should(b.HaveInnerText("wheeled"))
			Eventually(func() float64 {
				return b.GetProperty("#bottom-scroll-box", "scrollTop").(float64)
			}).Should(BeNumerically(">", 0))
		})
	})

	Describe("realistic Click with b.At(offset)", func() {
		It("clicks at the requested offset from the element's top-left corner with real input", func() {
			b.Realistic().Click("#click-pad", b.At(30, 40))
			var x, y int
			Eventually(func() string {
				return b.GetProperty("#click-pad-result", "innerText").(string)
			}).Should(SatisfyAll(
				ContainSubstring(","),
				WithTransform(func(s string) bool {
					parts := strings.Split(s, ",")
					if len(parts) != 2 {
						return false
					}
					var err error
					if x, err = strconv.Atoi(parts[0]); err != nil {
						return false
					}
					y, err = strconv.Atoi(parts[1])
					return err == nil
				}, BeTrue()),
			))
			Expect(x).To(BeNumerically("~", 30, 2))
			Expect(y).To(BeNumerically("~", 40, 2))
		})
	})

	Describe("realistic MiddleClick", func() {
		It("dispatches a real middle-button click that fires auxclick, except on Windows, where it starts Chrome's autoscroll instead", func() {
			b.Realistic().MiddleClick("#aux-btn")
			if runtime.GOOS == "windows" {
				// the page scrolls, so this is what a user's middle click does there: the press starts
				// autoscroll, and Chrome sends the page no auxclick
				Eventually("#aux-events").Should(b.HaveInnerText("mousedown mouseup"))
				Consistently("#aux-result", 200*time.Millisecond).Should(b.HaveInnerText("no"))
				return
			}
			Eventually("#aux-result").Should(b.HaveInnerText("middle"))
			Expect("#aux-events").To(b.HaveInnerText("mousedown mouseup auxclick"))
		})

		It("fires auxclick on every platform when the page prevents the mousedown, which stops autoscroll", func() {
			b.Realistic().MiddleClick("#aux-guarded-btn")
			Eventually("#aux-events").Should(b.HaveInnerText("mousedown mouseup auxclick"))
		})
	})

	Describe("realistic Click with modifiers", func() {
		It("dispatches a real click carrying the modifier", func() {
			b.Realistic().Click("#mod-btn", b.Shift())
			Eventually("#mod-result").Should(b.HaveInnerText("shift"))
		})
	})

	Describe("realistic Tap", func() {
		It("dispatches a real touch that fires touchend", func() {
			b.Realistic().Tap("#tap-btn")
			Eventually("#tap-result").Should(b.HaveInnerText("tapped"))
		})
	})

	Describe("realistic Type", func() {
		It("scrolls an off-screen input into view before typing into it", func() {
			b.Realistic().Type("#below-input", "typed")
			Expect("#below-input").To(b.HaveValue("typed"))
		})
	})

	Describe("realistic SetValue", func() {
		It("types a real value into a text input (and fires change on blur)", func() {
			b.Realistic().SetValue("#text-input", "hello")
			Expect("#text-input").To(b.HaveValue("hello"))
			Eventually("#text-changed").Should(b.HaveInnerText("yes"))
		})

		It("toggles a checkbox with a real click when it isn't in the desired state", func() {
			Expect(b.GetValue("#check-input")).To(BeFalse())
			b.Realistic().SetValue("#check-input", true)
			Expect("#check-input").To(b.BeChecked())
			Eventually("#check-changed").Should(b.HaveInnerText("yes"))
		})

		It("takes a named bool type as a boolean, as the fast path does", func() {
			type Checked bool
			b.Realistic().SetValue("#check-input", Checked(true))
			Expect("#check-input").To(b.BeChecked())
			b.Realistic().SetValue("#check-input", Checked(false))
			Expect("#check-input").NotTo(b.BeChecked())
		})

		It("leaves a checkbox untouched when it is already in the desired state", func() {
			b.Realistic().SetValue("#check-input", false) // already unchecked
			Expect("#check-input").NotTo(b.BeChecked())
			Expect("#check-changed").To(b.HaveInnerText("no")) // no click => no change event
		})

		It("refuses a value that is not a boolean at once, and clicks nothing", func() {
			start := time.Now()
			b.Realistic().WithTimeout(10*time.Second).SetValue("#check-input", "yes")
			ExpectFailures(SatisfyAll(
				ContainSubstring("checkboxes only accept boolean values"),
				Not(ContainSubstring("Timed out after")),
			))
			Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
			Expect("#check-input").NotTo(b.BeChecked())
		})
	})

	Describe("realistic SetValue on radios", func() {
		// the ids of the elements Chrome itself clicked, in order (fixtures record isTrusted clicks)
		trustedClicks := func() string { return b.Run("window.trustedClicks.join(',')").(string) }

		It("selects a radio with one real click on the option holding the value", func() {
			Expect(b.GetValue("#size-radios input")).To(BeNil())
			b.Realistic().SetValue("#size-radios input", "large") // the selector targets any radio in the group
			Expect("#size-radios input[value=large]").To(b.BeChecked())
			Expect("#size-changed").To(b.HaveInnerText("large"))
			Expect(trustedClicks()).To(Equal("size-large"))

			b.Realistic().SetValue("#size-radios input", "small")
			Expect(b.GetValue("#size-radios input")).To(Equal("small"))
			Expect("#size-changed").To(b.HaveInnerText("small"))
			Expect(trustedClicks()).To(Equal("size-large,size-small"))
		})

		It("sends no click at all when the radio is already selected", func() {
			b.Realistic().SetValue("#size-radios input", "large")
			b.Run(`document.getElementById('size-changed').textContent = 'reset'`)
			b.Realistic().SetValue("#size-radios input", "large")
			b.Realistic().SetValue("#size-radios input[value=small]", "large") // from another radio of the group
			Expect("#size-changed").To(b.HaveInnerText("reset"))
			Expect(trustedClicks()).To(Equal("size-large")) // only the first call clicked
		})

		It("fails like the fast path for a value the group does not offer", func() {
			b.Realistic().WithTimeout(time.Millisecond*60).SetValue("#size-radios input", "medium")
			ExpectFailures(ContainSubstring(`Radio input does not have option with value "medium"`))
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("sets a custom-styled radio whose native input is transparent and laid over its label", func() {
			b.Realistic().SetValue("#styled-radios input", "blue")
			Expect("#styled-radios input[value=blue]").To(b.BeChecked())
			Expect(b.GetValue("#styled-radios input")).To(Equal("blue"))
			Expect(trustedClicks()).To(Equal("color-blue"))
		})

		It("refuses to click a radio an overlay covers - unlike plain SetValue", func() {
			b.SetValue("#covered-radios input", "loose") // sets the property directly, straight through the overlay
			Expect(b.GetValue("#covered-radios input")).To(Equal("loose"))

			b.SetValue("#covered-radios input", "snug")
			b.Realistic().WithTimeout(time.Millisecond*60).SetValue("#covered-radios input", "loose")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("#covered-radios input is not actionable: hit-test at its centre"),
			))
			Expect(b.GetValue("#covered-radios input")).To(Equal("snug"))
			Expect(trustedClicks()).To(BeEmpty()) // refused, so nothing was clicked
		})

		Describe("groups the browser keeps apart", func() {
			BeforeEach(func() {
				b.Navigate(fixtureServer + "/radio_groups.html")
				Eventually("#form-a").Should(b.Exist())
			})

			It("clicks the radio in the form it was asked about when two forms have a same-named group", func() {
				b.Realistic().SetValue("#b-red", "red")
				Expect(trustedClicks()).To(Equal("b-red"))
				Expect("#b-red").To(b.BeChecked())
				Expect("#b-blue").NotTo(b.BeChecked())
				Expect(b.GetValue("#a-red")).To(BeNil())     // the other form is untouched
				Expect(b.GetValue("#loose-red")).To(BeNil()) // and so is the group outside any form

				b.Realistic().SetValue("#a-blue", "red")
				Expect(trustedClicks()).To(Equal("b-red,a-red"))
				Expect(b.GetValue("#b-red")).To(Equal("red"))
				Expect(b.GetValue("#a-blue")).To(Equal("red"))
			})

			It("leaves the other form alone when its own group already holds the value", func() {
				b.Realistic().SetValue("#a-red", "red")
				b.Realistic().SetValue("#b-red", "blue") // form B already has blue, though form A's blue is not selected
				Expect(trustedClicks()).To(Equal("a-red"))
			})

			It("sets a group that is outside any form", func() {
				b.Realistic().SetValue("#loose-red", "blue")
				Expect(trustedClicks()).To(Equal("loose-blue"))
				Expect(b.GetValue("#loose-red")).To(Equal("blue"))
				Expect(b.GetValue("#b-red")).To(Equal("blue")) // form B was blue all along, and still is
				Expect(b.GetValue("#a-red")).To(BeNil())
			})

			It("includes a radio the form attribute hands to the form", func() {
				b.Realistic().SetValue("#a-red", "green")
				Expect(trustedClicks()).To(Equal("owned-green"))
				Expect(b.GetValue("#a-blue")).To(Equal("green"))
			})

			It("sets a value that contains a double quote or a backslash", func() {
				b.Realistic().SetValue("#quote-slash", `say "hi"`)
				Expect(trustedClicks()).To(Equal("quote-double"))
				Expect(b.GetValue("#quote-slash")).To(Equal(`say "hi"`))

				b.Realistic().SetValue("#quote-double", `back\slash`)
				Expect(trustedClicks()).To(Equal("quote-double,quote-slash"))
				Expect(b.GetValue("#quote-double")).To(Equal(`back\slash`))
			})

			It("sets a radio with no value attribute by the value \"on\"", func() {
				b.Realistic().SetValue("#agree-no", "on")
				Expect(trustedClicks()).To(Equal("agree-on"))
				Expect(b.GetValue("#agree-no")).To(Equal("on"))
				b.Realistic().SetValue("#agree-no", "on")
				Expect(trustedClicks()).To(Equal("agree-on"))
			})

			It("treats an unnamed radio as a group of its own", func() {
				b.Realistic().SetValue("#solo-1", "on") // already checked
				Expect(trustedClicks()).To(BeEmpty())
				b.Realistic().SetValue("#solo-2", "on")
				Expect(trustedClicks()).To(Equal("solo-2"))
				Expect("#solo-1").To(b.BeChecked()) // not unchecked: it never shared a group with #solo-2
				Expect("#solo-2").To(b.BeChecked())
			})

			It("looks in the shadow root and the frame the radio lives in", func() {
				b.Realistic().SetValue("#widget >>> input", "red")
				Expect(trustedClicks()).To(Equal("sh-red"))
				Expect(b.GetValue("#widget >>> input")).To(Equal("red"))
				Expect(b.GetValue("#a-red")).To(BeNil())

				Eventually("#frame >>> #f-red").Should(b.Exist())
				b.Realistic().SetValue("#frame >>> input", "red")
				Expect(b.GetValue("#frame >>> input")).To(Equal("red"))
				Expect(b.GetValue("#a-red")).To(BeNil())
				Expect(b.GetValue("#b-red")).To(Equal("blue"))
			})
		})

		Describe("a radio its fieldset disables", func() {
			BeforeEach(func() {
				b.Navigate(fixtureServer + "/disabled_fieldset.html")
				Eventually("#locked").Should(b.Exist())
			})

			It("is refused, and nothing is clicked", func() {
				b.Realistic().WithTimeout(time.Millisecond*60).SetValue("#locked-a", "b")
				ExpectFailures(SatisfyAll(
					ContainSubstring("Timed out after"),
					ContainSubstring("DOM element is not enabled: #locked-a"),
				))
				Expect(trustedClicks()).To(BeEmpty())
				Expect(b.GetValue("#locked-a")).To(BeNil())
			})
		})
	})

	Describe("realistic offset clicks on a control its fieldset disables", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/disabled_fieldset.html")
			Eventually("#locked").Should(b.Exist())
		})

		It("refuses a click and a tap at an offset, and acts on the enabled legend's button", func() {
			rb := b.Realistic().WithTimeout(time.Millisecond * 60)
			rb.Click("#locked-btn", b.At(5, 5))
			ExpectFailures(SatisfyAll(ContainSubstring("Timed out after"), ContainSubstring("the target is disabled")))
			rb.Tap("#locked-btn", b.At(5, 5))
			ExpectFailures(SatisfyAll(ContainSubstring("Timed out after"), ContainSubstring("the target is disabled")))
			rb.Click("#locked-btn")
			ExpectFailures(ContainSubstring("the target is disabled"))
			Expect(b.Run("window.trustedClicks.length")).To(BeNumerically("==", 0))
			Expect("#result").To(b.HaveInnerText("none"))

			b.Realistic().Click("#legend-btn", b.At(5, 5))
			Expect("#result").To(b.HaveInnerText("legend-btn"))
		})
	})

	Describe("realistic actions through a same-origin frame", func() {
		trustedClicks := func() string { return b.Run("window.trustedClicks.join(',')").(string) }

		BeforeEach(func() {
			b.Navigate(fixtureServer + "/realistic_frame_overlay.html")
			Eventually("#frame >>> #in-btn").Should(b.Exist())
		})

		It("refuses to click an element when the page covers the frame, and clicks it once the cover is gone", func() {
			b.Realistic().WithTimeout(time.Millisecond * 60).Click("#frame >>> #in-btn")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("the point is covered in the embedding document by div#overlay"),
			))
			Expect(trustedClicks()).To(BeEmpty()) // neither the overlay nor the framed button was clicked
			Expect("#frame >>> #in-result").To(b.HaveInnerText("no"))

			b.Run(`document.getElementById('overlay').remove()`)
			b.Realistic().Click("#frame >>> #in-btn")
			Expect("#frame >>> #in-result").To(b.HaveInnerText("clicked"))
			Expect(trustedClicks()).To(Equal("frame:in-btn"))
		})

		It("refuses to click or tap at an offset when the page covers the frame, and acts once the cover is gone", func() {
			rb := b.Realistic().WithTimeout(time.Millisecond * 60)
			rb.Click("#frame >>> #in-btn", b.At(20, 5))
			ExpectFailures(ContainSubstring("Timed out after"))
			rb.Tap("#frame >>> #in-btn", b.At(20, 5))
			ExpectFailures(ContainSubstring("Timed out after"))
			Expect(trustedClicks()).To(BeEmpty())
			Expect("#frame >>> #in-result").To(b.HaveInnerText("no"))

			b.Run(`document.getElementById('overlay').remove()`)
			b.Realistic().Click("#frame >>> #in-btn", b.At(20, 5))
			Expect("#frame >>> #in-result").To(b.HaveInnerText("clicked"))
			Expect(trustedClicks()).To(Equal("frame:in-btn"))

			b.Run(`document.querySelector('#frame').contentDocument.getElementById('in-result').textContent = 'no'`)
			b.Realistic().Tap("#frame >>> #in-btn", b.At(20, 5))
			Eventually("#frame >>> #in-result").Should(b.HaveInnerText("clicked"))
		})

		It("refuses an offset that something in the frame covers though the element's center is clear", func() {
			b.Run(`document.getElementById('overlay').remove()`)
			b.Realistic().WithTimeout(time.Millisecond*60).Click("#frame >>> #in-btn", b.At(2, 2))
			ExpectFailures(ContainSubstring("Timed out after"))
			Expect(trustedClicks()).To(BeEmpty())

			b.Realistic().Click("#frame >>> #in-btn") // the center is clear
			Expect(trustedClicks()).To(Equal("frame:in-btn"))
		})

		It("refuses to click a radio when the page covers the frame, and clicks it once the cover is gone", func() {
			b.Realistic().WithTimeout(time.Millisecond*60).SetValue("#frame >>> input", "two")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("the point is covered in the embedding document by div#overlay"),
			))
			Expect(trustedClicks()).To(BeEmpty())
			Expect(b.GetValue("#frame >>> input")).To(BeNil())

			b.Run(`document.getElementById('overlay').remove()`)
			b.Realistic().SetValue("#frame >>> input", "two")
			Expect(b.GetValue("#frame >>> input")).To(Equal("two"))
			Expect(trustedClicks()).To(Equal("frame:pick-two"))
		})
	})

	Describe("realistic actions through a transformed same-origin frame", func() {
		trustedClicks := func() string { return b.Run("window.trustedClicks.join(',')").(string) }

		BeforeEach(func() {
			b.Navigate(fixtureServer + "/realistic_frame_scaled.html")
			Eventually("#scaled >>> #near").Should(b.Exist())
			Eventually("#rotated >>> #near").Should(b.Exist())
			Eventually("#plain >>> #near").Should(b.Exist())
		})

		It("clicks the right control through a frame scaled to half size, as through one that is not", func() {
			b.Realistic().Click("#scaled >>> #near")
			b.Realistic().Click("#scaled >>> #far")
			b.Realistic().Click("#plain >>> #near")
			Expect(trustedClicks()).To(Equal("scaled:near,scaled:far,plain:near"))
		})

		It("clicks the right control at an offset, and taps it", func() {
			b.Realistic().Click("#scaled >>> #far", b.At(10, 10))
			b.Realistic().Tap("#scaled >>> #near", b.At(10, 10))
			Expect(trustedClicks()).To(Equal("scaled:far,scaled:near"))
		})

		It("refuses a rotated frame, and says why", func() {
			b.Realistic().WithTimeout(time.Millisecond * 60).Click("#rotated >>> #near")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("the frame is rotated or skewed; realistic clicks can't map points through it"),
			))
			Expect(trustedClicks()).To(BeEmpty())
		})
	})

	Describe("realistic clicks the page changes when the pointer arrives", func() {
		trustedClicks := func() string { return b.Run("window.trustedClicks.join(',')").(string) }

		BeforeEach(func() {
			b.Navigate(fixtureServer + "/realistic_pointer_races.html")
			Eventually("#enter-box").Should(b.Exist())
		})

		It("leaves a checkbox alone that the page checks when the pointer arrives", func() {
			b.Realistic().SetValue("#enter-box", true)
			Expect("#enter-box").To(b.BeChecked())
			Expect(trustedClicks()).To(BeEmpty()) // a click now would have unchecked it
		})

		It("leaves a radio alone that the page selects when the pointer arrives", func() {
			b.Realistic().SetValue("#enter-radios input", "b")
			Expect("#enter-b").To(b.BeChecked())
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("refuses a click on a button the page covers when the pointer arrives, and says so", func() {
			b.Realistic().WithTimeout(time.Millisecond * 200).Click("#cover-btn")
			ExpectFailures(SatisfyAll(
				ContainSubstring("Timed out after"),
				ContainSubstring("hit-test at its centre"),
				ContainSubstring("landed on div#move-cover, not the target"),
			))
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("says the page changed the target when the pointer moved onto it, under Immediate", func() {
			b.Realistic().Immediate().Click("#cover-btn")
			ExpectFailures(ContainSubstring("the page changed the target when the pointer moved onto it: #cover-btn is not actionable: hit-test at its centre"))
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("refuses a click on a button the page disables when the pointer arrives", func() {
			b.Realistic().Immediate().Click("#disable-btn")
			ExpectFailures(ContainSubstring("the page changed the target when the pointer moved onto it: #disable-btn is not actionable: the target is disabled"))
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("starts again when the page moves the button away, and clicks it where it went", func() {
			b.Realistic().Immediate().Click("#shift-btn")
			ExpectFailures(ContainSubstring("the page changed the target when the pointer moved onto it: the point moved from ("))
			Expect(trustedClicks()).To(BeEmpty())

			b.Realistic().Click("#shift-btn") // the page only moves it once
			Expect(trustedClicks()).To(Equal("shift-btn"))
		})

		It("skips the matches of a click-each that the page covers or moves when the pointer arrives", func() {
			b.Realistic().ClickEachImmediately("#shift-btn, #cover-btn")
			Expect(trustedClicks()).To(BeEmpty()) // the cover went up over one, and the other moved off the point
		})
	})

	Describe("realistic radios the page changes while they scroll into view", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/realistic_radio_races.html")
			Eventually("#race-q").Should(b.Exist())
		})

		trustedClicks := func() string { return b.Run("window.trustedClicks.join(',')").(string) }
		onScroll := func(js string) { b.Run("window.onScrollOnce = () => {" + js + "}") }

		It("sends no click when the page selects the radio during the stability wait", func() {
			onScroll(`document.getElementById('race-q').checked = true`)
			b.Realistic().SetValue("#race-p", "q")
			Expect(b.GetValue("#race-p")).To(Equal("q"))
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("never clicks where a radio the page replaced used to be, and clicks its replacement once", func() {
			// a decoy now sits at the old radio's point and the replacement is a long way off, so a click
			// sent to the point measured before the wait lands on the decoy and is recorded as one
			onScroll(`replaceElsewhere('race-q')`)
			b.Realistic().SetValue("#race-p", "q")
			Expect(b.GetValue("#race-p")).To(Equal("q"))
			Expect(trustedClicks()).To(Equal("race-q@2")) // exactly one click, none on decoy-race-q@
		})

		It("sends no click when the subject stopped being a radio during the stability wait", func() {
			// the retry finds a checkbox, which can never take "q", so it is refused at once
			onScroll(`document.getElementById('race-p').type = 'checkbox'`)
			b.Realistic().WithTimeout(10*time.Second).SetValue("#race-p", "q")
			ExpectFailures(SatisfyAll(ContainSubstring("checkboxes only accept boolean values"), Not(ContainSubstring("Timed out after"))))
			Expect(trustedClicks()).To(BeEmpty())
			Expect("#race-q").NotTo(b.BeChecked())
		})
	})

	Describe("a realistic checkbox the page changes while it scrolls into view", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/realistic_radio_races.html")
			Eventually("#race-box").Should(b.Exist())
		})

		trustedClicks := func() string { return b.Run("window.trustedClicks.join(',')").(string) }
		onScroll := func(js string) { b.Run("window.onScrollOnce = () => {" + js + "}") }

		It("clicks a checkbox that needs toggling exactly once", func() {
			b.Realistic().SetValue("#race-box", true)
			Expect("#race-box").To(b.BeChecked())
			Expect(trustedClicks()).To(Equal("race-box@1"))
		})

		It("sends no click when the page puts the checkbox in the desired state during the stability wait", func() {
			onScroll(`document.getElementById('race-box').checked = true`)
			b.Realistic().SetValue("#race-box", true)
			Expect("#race-box").To(b.BeChecked()) // a click now would have toggled it back off
			Expect(trustedClicks()).To(BeEmpty())
		})

		It("never clicks where a checkbox the page replaced used to be, and clicks its replacement once", func() {
			onScroll(`replaceElsewhere('race-box')`)
			b.Realistic().SetValue("#race-box", true)
			Expect("#race-box").To(b.BeChecked())
			Expect(trustedClicks()).To(Equal("race-box@2")) // exactly one click, none on decoy-race-box@
		})

		It("sends no click when the subject stopped being a checkbox during the stability wait", func() {
			onScroll(`document.getElementById('race-box').type = 'radio'`) // a radio takes a string, so the true is refused
			b.Realistic().WithTimeout(time.Millisecond*200).SetValue("#race-box", true)
			ExpectFailures(ContainSubstring("Timed out after"))
			Expect(trustedClicks()).To(BeEmpty())
		})
	})

	Describe("realistic SetValue's text", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/realistic.html")
			Eventually("#text-input").Should(b.Exist())
		})

		It("types a number as the digits it was written with, in either type", func() {
			b.Realistic().SetValue("#text-input", 12345678901)
			Expect("#text-input").To(b.HaveValue("12345678901"))
			b.Realistic().SetValue("#text-input", float64(98765432109))
			Expect("#text-input").To(b.HaveValue("98765432109"))
			b.Realistic().SetValue("#text-input", 1.5)
			Expect("#text-input").To(b.HaveValue("1.5"))
		})

		It("types a boolean as true or false, and nil as nothing", func() {
			b.Realistic().SetValue("#text-input", true)
			Expect("#text-input").To(b.HaveValue("true"))
			b.Realistic().SetValue("#text-input", nil)
			Expect("#text-input").To(b.HaveValue(""))
		})

		It("refuses a ValueLabel, which only a <select> takes, at once, and types nothing", func() {
			start := time.Now()
			b.Realistic().WithTimeout(10*time.Second).SetValue("#text-input", b.ValueLabel("Sonnet"))
			ExpectFailures(SatisfyAll(
				ContainSubstring("ValueLabel is only supported for <select> elements"),
				Not(ContainSubstring("Timed out after")),
			))
			Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
			Expect("#text-input").To(b.HaveValue("old")) // untouched
		})
	})

	Describe("realistic Hover", func() {
		It("activates real CSS :hover, revealing a submenu - unlike plain Hover", func() {
			// plain Hover fires synthetic events but does not activate CSS :hover
			b.Hover("#menu")
			Expect("#submenu").NotTo(b.BeVisible())

			// realistic Hover moves the real mouse, which activates CSS :hover
			b.Realistic().Hover("#menu")
			Eventually("#submenu").Should(b.BeVisible())
		})

		It("hovers then clicks a submenu item exposed only by :hover", func() {
			rb := b.Realistic()
			rb.Hover("#menu")
			Eventually("#submenu-item").Should(b.BeVisible())
			rb.Click("#submenu-item")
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
			b.Realistic().Click("#inner >>> #iframe-btn")
			Eventually("#inner >>> #iframe-btn").Should(b.HaveInnerText("Iframe Clicked"))
		})
	})
})

// A realistic drag has to press at one point and release at another, and both points have to be live
// at the same moment.  Measuring them one at a time cannot do that inside a scroll container:
// scrolling the target into view moves the source, so the source coordinate names whatever row slid
// into that spot - and when both endpoints get centered in turn, the two coordinates land on top of
// each other and the press and release arrive together.  The page receives that as a click on the
// target, which is a wrong action rather than a failed one, so every spec here asserts WHERE the drag
// landed rather than that DragTo returned.
var _ = Describe("realistic DragTo inside a scroll container", func() {
	BeforeEach(func() {
		// pinned so the pane's visible band, and therefore which pairs of rows can share it, is the
		// same on every machine (SetWindowSize registers its own reset)
		b.SetWindowSize(800, 600)
		b.Navigate(fixtureServer + "/realistic_dragging.html")
		Eventually("#row-1").Should(b.Exist())
	})

	It("drags between two rows that are both already in the pane's band", func() {
		// #list is scrolled to 80, so its band is 80..320: row-4 (120..160) and row-7 (240..280) are
		// both in it and nothing needs to scroll at all.  Centering them in turn - the old behaviour -
		// puts both coordinates at the pane's center, which degrades into a click on row-7.
		b.Realistic().DragTo("#row-4", "#row-7")
		Eventually("#drag-result").Should(b.HaveInnerText("row-4 -> row-7"))
	})

	It("drags to a row the pane has not scrolled to yet", func() {
		// row-9 (320..360) is below the band, so a scroll is unavoidable - and it has to be ONE scroll
		// that frames the pair, not one per endpoint
		b.Realistic().DragTo("#row-4", "#row-9")
		Eventually("#drag-result").Should(b.HaveInnerText("row-4 -> row-9"))
	})

	It("drags between two separate scroll containers", func() {
		// endpoints in different panes share no scroller, so framing them around their midpoint cannot
		// work: each pane has to be scrolled, and only then are both points measured
		b.Realistic().DragTo("#row-4", "#other-10")
		Eventually("#drag-result").Should(b.HaveInnerText("row-4 -> other-10"))
	})

	It("supports the matcher form", func() {
		Eventually("#row-4").Should(b.Realistic().DragTo("#row-7"))
		Eventually("#drag-result").Should(b.HaveInnerText("row-4 -> row-7"))
	})

	It("fails, naming both endpoints, when no scroll position can show them together", func() {
		// row-1 and row-20 are 760px apart in a 240px pane: no scroll position shows both, so there is
		// no correct drag to dispatch.  The point of the failure is that it is a failure - dispatching
		// the press and release at one point would silently enter row-20 instead.
		b.Realistic().WithTimeout(300*time.Millisecond).WithPolling(150*time.Millisecond).DragTo("#row-1", "#row-20")
		ExpectFailures(SatisfyAll(
			ContainSubstring("could not put both drag endpoints on screen at the same time"),
			ContainSubstring("#row-1"),
			ContainSubstring("#row-20"),
			ContainSubstring("scrolled out of view inside div#list"),
		))
		Expect(b.GetProperty("#drag-result", "innerText")).To(Equal("none"))
		Expect(b.GetProperty("#press-count", "innerText")).To(Equal("0"))
	})
})
