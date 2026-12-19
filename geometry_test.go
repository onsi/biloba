package biloba_test

import (
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
)

var _ = Describe("Geometry getters and matchers", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/geometry.html")
		Eventually("#hero").Should(b.Exist())
	})

	Describe("GetBoundingBox", func() {
		It("returns the viewport-relative box of the first match", func() {
			box := b.GetBoundingBox("#hero")
			Ω(box.Top).Should(BeNumerically("~", 400, 1))
			Ω(box.Left).Should(BeNumerically("~", 30, 1))
			Ω(box.Width).Should(BeNumerically("~", 100, 1))
			Ω(box.Height).Should(BeNumerically("~", 80, 1))
			Ω(box.Bottom).Should(BeNumerically("~", 480, 1))
			Ω(box.Right).Should(BeNumerically("~", 130, 1))
			Ω(box.CenterX).Should(BeNumerically("~", 80, 1))
			Ω(box.CenterY).Should(BeNumerically("~", 440, 1))
		})

		It("polls until the element is actually laid out (non-degenerate box)", func() {
			// #late has height:0 until layoutLate() runs - the getter must wait for a real box.
			b.Run("setTimeout(layoutLate, 100)")
			box := b.GetBoundingBox("#late")
			Ω(box.Height).Should(BeNumerically("~", 40, 1))
		})

		It("reports the border-excluded client box alongside the border-box", func() {
			// #clientbox is border-box 100x60 with a 10px border, so its bounding Width/Height are
			// 100x60 while clientWidth/clientHeight (border excluded) are 80x40.
			box := b.GetBoundingBox("#clientbox")
			Ω(box.Width).Should(BeNumerically("~", 100, 1))
			Ω(box.Height).Should(BeNumerically("~", 60, 1))
			Ω(box.ClientWidth).Should(BeNumerically("~", 80, 1))
			Ω(box.ClientHeight).Should(BeNumerically("~", 40, 1))
		})

		It("fails fast under Immediate() when the element has a zero-area box", func() {
			b.Immediate().GetBoundingBox("#late")
			ExpectFailures(ContainSubstring("be present and laid out"))
		})
	})

	Describe("HaveBoundingBox", func() {
		It("matches once the element is laid out and the box satisfies the matcher", func() {
			Eventually("#hero").Should(b.HaveBoundingBox(HaveField("Width", BeNumerically("==", 100))))
		})

		It("keeps polling through layout", func() {
			b.Run("setTimeout(layoutLate, 100)")
			Eventually("#late").Should(b.HaveBoundingBox(HaveField("Height", BeNumerically(">", 0))))
		})

		It("reports the box in its failure message", func() {
			match, err := b.HaveBoundingBox(HaveField("Width", BeNumerically("==", 999))).Match("#hero")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(match).Should(BeFalse())
			Ω(b.HaveBoundingBox(HaveField("Width", BeNumerically("==", 999))).FailureMessage("#hero")).Should(ContainSubstring("HaveBoundingBox"))
		})
	})

	Describe("GetScrollOffset", func() {
		It("reports the container's scroll position and scrollable range", func() {
			offset := b.GetScrollOffset(".scroller")
			Ω(offset.Top).Should(BeNumerically("==", 0))
			// three 150px sections = 450px of content in a 200px viewport
			Ω(offset.MaxTop).Should(BeNumerically("~", 250, 1))
		})

		It("tracks the scroll position as it changes", func() {
			b.Run("scrollContainerTo(120)")
			Eventually(".scroller").Should(b.HaveScrollOffset(HaveField("Top", BeNumerically("==", 120))))
		})
	})

	Describe("GetOffsetTopWithin", func() {
		It("returns how far the element's top sits below the container's top", func() {
			// section 2 is the third 150px section, so 300px down inside the unscrolled container
			Ω(b.GetOffsetTopWithin("#s2", ".scroller")).Should(BeNumerically("~", 300, 1))
		})

		It("settles toward the top of the pane as the container scrolls", func() {
			// scrolling to the container's max offset (250: 450px of content in a 200px pane) brings
			// section 2 from 300px down to 50px below the top
			b.Run("scrollContainerTo(250)")
			Eventually("#s2").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("~", 50, 2)))
		})

		It("with no expected value, passes once both selector and container are laid out (presence only)", func() {
			Eventually("#s2").Should(b.HaveOffsetTopWithin(".scroller"))
		})

		It("fails fast under Immediate() when the container is missing, naming the container selector", func() {
			b.Immediate().GetOffsetTopWithin("#s2", ".nope")
			ExpectFailures(ContainSubstring("could not find DOM element matching container selector: .nope"))
		})

		It("fails fast under Immediate() when the element itself is missing", func() {
			b.Immediate().GetOffsetTopWithin("#nope", ".scroller")
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #nope"))
		})
	})

	Describe("GetOffsetLeftWithin", func() {
		It("returns the horizontal offset within the container", func() {
			Ω(b.GetOffsetLeftWithin("#s0", ".scroller")).Should(BeNumerically("~", 0, 1))
		})

		It("with no expected value, passes once both selector and container are laid out (presence only)", func() {
			Eventually("#s0").Should(b.HaveOffsetLeftWithin(".scroller"))
		})
	})

	Describe("pairwise geometry matchers", func() {
		It("asserts vertical relationships", func() {
			Eventually("#above").Should(b.BeAbove("#below"))
			Eventually("#below").Should(b.BeBelow("#above"))
			Ω("#below").ShouldNot(b.BeAbove("#above"))
		})

		It("asserts horizontal relationships", func() {
			Eventually("#leftbox").Should(b.BeLeftOf("#rightbox"))
			Eventually("#rightbox").Should(b.BeRightOf("#leftbox"))
			Ω("#rightbox").ShouldNot(b.BeLeftOf("#leftbox"))
		})

		It("asserts enclosure", func() {
			Eventually("#frame").Should(b.Encloses("#enclosed"))
			Ω("#enclosed").ShouldNot(b.Encloses("#frame"))
		})

		It("asserts overlap", func() {
			Eventually("#ovA").Should(b.Overlaps("#ovB"))
			Ω("#above").ShouldNot(b.Overlaps("#below"))
		})

		It("polls until both elements are laid out", func() {
			// #late lays out late; once it does, #hero sits above it (hero bottom 480 <= late top 600)
			b.Run("setTimeout(layoutLate, 100)")
			Eventually("#hero").Should(b.BeAbove("#late"))
		})

		It("reports both boxes in its failure message", func() {
			msg := b.BeAbove("#above").FailureMessage("#below")
			Ω(msg).Should(ContainSubstring("be above"))
			Ω(msg).Should(ContainSubstring("subject box"))
			Ω(msg).Should(ContainSubstring("other box"))
		})
	})

	Describe("GetGapBetween / HaveGapBetween", func() {
		It("returns the per-field delta between two elements", func() {
			// #span is centered within #card (same centerX), 20px lower, and 100px narrower
			delta := b.GetGapBetween("#span", "#card")
			Ω(delta.CenterX).Should(BeNumerically("~", 0, 1))
			Ω(delta.Top).Should(BeNumerically("~", 20, 1))
			Ω(delta.Width).Should(BeNumerically("~", -100, 1))
		})

		It("matches once the delta satisfies the sub-matcher", func() {
			Eventually("#span").Should(b.HaveGapBetween("#card", HaveField("CenterX", BeNumerically("~", 0, 1))))
		})

		It("with no expected value, passes once both elements are laid out (presence only)", func() {
			Eventually("#span").Should(b.HaveGapBetween("#card"))
		})

		It("reports the delta in its failure message", func() {
			m := b.HaveGapBetween("#card", HaveField("CenterX", BeNumerically("==", 999)))
			match, err := m.Match("#span")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(match).Should(BeFalse())
			Ω(m.FailureMessage("#span")).Should(ContainSubstring("HaveGapBetween"))
		})

		It("fails fast under Immediate() when the other element is missing, naming the other selector", func() {
			b.Immediate().GetGapBetween("#span", ".nope")
			ExpectFailures(ContainSubstring("could not find DOM element matching other selector: .nope"))
		})
	})

	Describe("GetBoundingBoxes / HaveBoundingBoxes", func() {
		// evenlySpaced checks that each gutter between consecutive boxes matches the first one
		evenlySpaced := func(boxes []biloba.Box) bool {
			if len(boxes) < 3 {
				return false
			}
			gutter := boxes[1].Left - boxes[0].Right
			for i := 2; i < len(boxes); i++ {
				if g := boxes[i].Left - boxes[i-1].Right; g < gutter-0.5 || g > gutter+0.5 {
					return false
				}
			}
			return true
		}

		It("reads every box, in order, from one probe", func() {
			boxes := b.GetBoundingBoxes("#col-1", "#col-2", b.ByTestID("col-3"))
			Ω(boxes).Should(HaveLen(3))
			Ω(boxes[0].Left).Should(BeNumerically("~", 0, 1))
			Ω(boxes[1].Left).Should(BeNumerically("~", 120, 1))
			Ω(boxes[2].Left).Should(BeNumerically("~", 240, 1))
			Ω(boxes[2].Top).Should(BeNumerically("~", 1900, 1))
			Ω(evenlySpaced(boxes)).Should(BeTrue())
		})

		It("takes Locators in any slot", func() {
			boxes := b.GetBoundingBoxes(b.ByCSS(".col").Nth(1), b.ByTestID("col-3"), b.ByCSS(".col").First())
			Ω(boxes[0].Left).Should(BeNumerically("~", 120, 1))
			Ω(boxes[1].Left).Should(BeNumerically("~", 240, 1))
			Ω(boxes[2].Left).Should(BeNumerically("~", 0, 1))
			Eventually([]any{b.ByCSS(".col").First(), b.ByCSS(".col").Nth(1), b.ByTestID("col-3")}).Should(b.HaveBoundingBoxes(Satisfy(evenlySpaced)))
		})

		Describe("an AllMatches slot", func() {
			It("expands into every match's box, in document order, inline with the other slots", func() {
				boxes := b.GetBoundingBoxes("#hero", b.AllMatches(".col:not(#col-late)"), b.ByTestID("col-3"))
				Ω(boxes).Should(HaveLen(5))
				Ω(boxes[0].Left).Should(BeNumerically("~", 30, 1))
				Ω(boxes[1:4]).Should(Satisfy(evenlySpaced))
				Ω(boxes[3].Left).Should(BeNumerically("~", 240, 1))
				Ω(boxes[4]).Should(Equal(boxes[3]))
			})

			It("works in the matcher form and as the first slot", func() {
				var boxes []biloba.Box
				Eventually([]any{b.AllMatches(b.ByCSS(".col:not(#col-late)"))}).Should(b.HaveBoundingBoxes(Satisfy(evenlySpaced)).Capture(&boxes))
				Ω(boxes).Should(HaveLen(3))
			})

			It("polls until every match is laid out, naming the one that is not", func() {
				m := b.HaveBoundingBoxes(HaveLen(4))
				match, err := m.Match([]any{"#hero", b.AllMatches(".col")})
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError(ContainSubstring("match 4 of .col (selector 2 of 2) was present but had no layout box")))

				b.Run("setTimeout(layoutColumns, 100)")
				Ω(b.GetBoundingBoxes(b.AllMatches(".col"))).Should(HaveLen(4))
			})

			It("fails naming the slot when its selector matches nothing", func() {
				b.Immediate().GetBoundingBoxes("#hero", b.AllMatches(".nope"))
				ExpectFailures(ContainSubstring("could not find DOM element matching selector: .nope (selector 2 of 2)"))
			})

			It("is an error anywhere else", func() {
				b.Immediate().Click(b.AllMatches(".col"))
				ExpectFailures(ContainSubstring("AllMatches(.col) is only meaningful as a slot in GetBoundingBoxes/HaveBoundingBoxes"))
			})
		})

		It("polls until every element is laid out", func() {
			b.Run("setTimeout(layoutColumns, 100)")
			boxes := b.GetBoundingBoxes("#col-1", "#col-2", "#col-3", "#col-late")
			Ω(boxes[3].Height).Should(BeNumerically("~", 50, 1))
			Ω(evenlySpaced(boxes)).Should(BeTrue())
		})

		It("matches []any and []string actuals, and captures the boxes from the winning read", func() {
			Eventually([]any{"#col-1", "#col-2", b.ByTestID("col-3")}).Should(b.HaveBoundingBoxes(Satisfy(evenlySpaced)))

			var boxes []biloba.Box
			Eventually([]string{"#col-1", "#col-2", "#col-3"}).Should(b.HaveBoundingBoxes(Satisfy(evenlySpaced)).Capture(&boxes))
			Ω(boxes).Should(HaveLen(3))
			Ω(boxes[1].Left).Should(BeNumerically("~", 120, 1))
		})

		It("reports the boxes in its failure message", func() {
			m := b.HaveBoundingBoxes(HaveLen(4))
			match, err := m.Match([]string{"#col-1", "#col-2", "#col-3"})
			Ω(err).ShouldNot(HaveOccurred())
			Ω(match).Should(BeFalse())
			Ω(m.FailureMessage([]string{"#col-1", "#col-2", "#col-3"})).Should(ContainSubstring("HaveBoundingBoxes"))
		})

		It("names the element that was present but not laid out", func() {
			m := b.HaveBoundingBoxes(HaveLen(2))
			match, err := m.Match([]string{"#col-1", "#col-late"})
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("#col-late (selector 2 of 2) was present but had no layout box")))
		})

		It("names the element that was present but not laid out in the getter's failure too", func() {
			b.Immediate().GetBoundingBoxes("#col-1", "#col-late")
			ExpectFailures(ContainSubstring("#col-late (selector 2 of 2) was present but had no layout box"))

			b.Immediate().GetBoundingBoxes("#hero", b.AllMatches(".col"))
			ExpectFailures(ContainSubstring("match 4 of .col (selector 2 of 2) was present but had no layout box"))
		})

		It("fails naming the selector that matched nothing", func() {
			b.Immediate().GetBoundingBoxes("#col-1", "#nope", "#col-3")
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: #nope (selector 2 of 3)"))
		})

		It("names a missing Locator by its description, not its wire encoding", func() {
			match, err := b.HaveBoundingBoxes(HaveLen(2)).Match([]any{"#col-1", b.ByTestID("nope")})
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(`could not find DOM element matching selector: testid="nope" (selector 2 of 2)`))
		})

		It("keeps polling past a missing selector, then times out naming it", func() {
			b.WithTimeout(200*time.Millisecond).GetBoundingBoxes("#col-1", "#nope")
			ExpectFailures(And(ContainSubstring("Timed out after"), ContainSubstring("#nope (selector 2 of 2)")))
		})

		It("refuses an actual that is not a list of selectors, without waiting", func() {
			match, err := b.HaveBoundingBoxes(HaveLen(1)).Match("#col-1")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("expects a []any or []string of selectors, got string")))
		})

		It("rejects poll configuration on the matcher form", func() {
			b.WithTimeout(time.Second).HaveBoundingBoxes(HaveLen(3))
			ExpectFailures(ContainSubstring("HaveBoundingBoxes(...) returns a matcher"))
		})
	})

	Describe("elements that move together", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/geometry_moving.html")
			Eventually("#mv-1").Should(b.Exist())
		})

		equalGaps := func(boxes []biloba.Box) bool {
			if len(boxes) != 3 {
				return false
			}
			gap := boxes[1].Left - boxes[0].Right
			return boxes[2].Left-boxes[1].Right > gap-0.5 && boxes[2].Left-boxes[1].Right < gap+0.5
		}

		It("reads every box from one layout instant, however fast the page moves them", func() {
			first := b.GetBoundingBoxes("#mv-1", "#mv-2", "#mv-3")
			Eventually(func() float64 { return b.GetBoundingBoxes("#mv-1", "#mv-2", "#mv-3")[2].Left }, "5s").ShouldNot(BeNumerically("~", first[2].Left, 0.5))
			Consistently([]any{"#mv-1", "#mv-2", b.ByCSS("#mv-3")}, 300*time.Millisecond, time.Millisecond).Should(b.HaveBoundingBoxes(Satisfy(equalGaps)))
			Consistently([]any{"#mv-1", b.AllMatches(".mv")}, 300*time.Millisecond, time.Millisecond).Should(b.HaveBoundingBoxes(HaveLen(4)))
		})

		It("compares the style of two elements from one instant, however fast the page changes them", func() {
			first := b.GetComputedStyle("#twin-a", "font-size")
			Eventually(func() string { return b.GetComputedStyle("#twin-a", "font-size") }, "5s").ShouldNot(Equal(first))
			Consistently("#twin-a", 300*time.Millisecond, time.Millisecond).Should(b.HaveSameComputedStyleAs("#twin-b", "font-size"))
		})
	})

	Describe("an empty selector", func() {
		const refused = "invalid selector: an empty string selects nothing"

		It("is refused in the first slot of GetBoundingBoxes", func() {
			b.Immediate().GetBoundingBoxes("", "#col-1")
			ExpectFailures(ContainSubstring(refused))
		})

		It("is refused in a later slot, without waiting", func() {
			b.GetBoundingBoxes("#col-1", "")
			ExpectFailures(ContainSubstring(refused))
		})

		It("is refused inside AllMatches", func() {
			b.Immediate().GetBoundingBoxes("#col-1", b.AllMatches(""))
			ExpectFailures(ContainSubstring(refused))
		})

		It("is an error from HaveBoundingBoxes rather than a panic", func() {
			match, err := b.HaveBoundingBoxes(HaveLen(2)).Match([]any{"#col-1", ""})
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring(refused)))
		})

		It("is refused as the other element of a style comparison", func() {
			match, err := b.HaveSameComputedStyleAs("", "font-size").Match("#style-a")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring(refused)))
		})
	})

	Describe("HaveSameComputedStyleAs", func() {
		It("passes when the two elements agree on every property, trimming whitespace", func() {
			Eventually("#style-a").Should(b.HaveSameComputedStyleAs("#style-b", "font-size"))
			Eventually("#style-a").Should(b.HaveSameComputedStyleAs(b.ByCSS("#style-b"), "font-size", "padding-top", "--tone"))
			Ω("#style-a").ShouldNot(b.HaveSameComputedStyleAs("#style-c", "font-size"))
		})

		It("passes only once every property agrees", func() {
			Ω("#style-a").ShouldNot(b.HaveSameComputedStyleAs("#style-c", "padding-top", "font-size"))
			b.Run(`setTimeout(() => document.querySelector("#style-c").style.fontSize = "18px", 100)`)
			Eventually("#style-a").Should(b.HaveSameComputedStyleAs("#style-c", "padding-top", "font-size"))
		})

		It("fails listing each differing property with both values", func() {
			NewWithT(gt).Expect("#style-a").To(b.HaveSameComputedStyleAs("#style-c", "padding-top", "font-size", "--tone"))
			ExpectFailures(SatisfyAll(
				ContainSubstring("Expected"),
				ContainSubstring("#style-c"),
				ContainSubstring(`font-size: "18px" vs "14px"`),
				ContainSubstring(`--tone: "teal" vs "navy"`),
				Not(ContainSubstring("padding-top:")),
			))
		})

		It("compares a different property on each side with b.StylePair, mixed with plain names", func() {
			Eventually("#style-a").Should(b.HaveSameComputedStyleAs("#style-c", b.StylePair("--tone", "--accent"), "padding-top"))
			Ω("#style-a").ShouldNot(b.HaveSameComputedStyleAs("#style-c", b.StylePair("--tone", "--tone")))
		})

		It("names both properties of a differing pair, with both values", func() {
			NewWithT(gt).Expect("#style-a").To(b.HaveSameComputedStyleAs("#style-c", "padding-top", b.StylePair("--tone", "font-size")))
			ExpectFailures(SatisfyAll(
				ContainSubstring(`--tone / font-size: "teal" vs "14px"`),
				Not(ContainSubstring("padding-top:")),
			))
		})

		It("refuses anything but names and StylePairs", func() {
			b.HaveSameComputedStyleAs("#style-b", "font-size", 12)
			ExpectFailures("HaveSameComputedStyleAs takes property names and b.StylePair(...)s, got int")
		})

		It("names the missing side", func() {
			match, err := b.HaveSameComputedStyleAs("#nope", "font-size").Match("#style-a")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching other selector: #nope"))
			match, err = b.HaveSameComputedStyleAs("#style-a", "font-size").Match("#nope")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #nope"))
		})

		It("requires at least one property", func() {
			b.HaveSameComputedStyleAs("#style-b")
			ExpectFailures("HaveSameComputedStyleAs needs at least one property to compare")
		})

		It("rejects poll configuration", func() {
			b.WithTimeout(time.Second).HaveSameComputedStyleAs("#style-b", "font-size")
			ExpectFailures(ContainSubstring("HaveSameComputedStyleAs(...) returns a matcher"))
		})
	})

	Describe("BeInViewport", func() {
		It("passes for an on-screen element", func() {
			Eventually("#vp-on").Should(b.BeInViewport())
		})

		It("fails for an element scrolled far below the window", func() {
			Ω("#vp-below").ShouldNot(b.BeInViewport())
		})

		It("fails for an element above the top of the window", func() {
			Ω("#vp-above").ShouldNot(b.BeInViewport())
		})

		It("reports the element and viewport in its failure message", func() {
			Ω(b.BeInViewport().FailureMessage("#vp-below")).Should(ContainSubstring("be within the viewport"))
		})

		Context("with b.Fully()", func() {
			It("passes for an element wholly on screen", func() {
				Eventually("#vp-on").Should(b.BeInViewport(b.Fully()))
			})

			It("fails for an element that only partly overlaps the viewport", func() {
				// #vp-partial straddles the top edge: BeInViewport() passes, BeInViewport(b.Fully()) does not.
				Eventually("#vp-partial").Should(b.BeInViewport())
				Ω("#vp-partial").ShouldNot(b.BeInViewport(b.Fully()))
			})

			It("reports the fully-within phrasing in its failure message", func() {
				Ω(b.BeInViewport(b.Fully()).FailureMessage("#vp-partial")).Should(ContainSubstring("be fully within the viewport"))
			})
		})
	})

	Describe("document-order matchers", func() {
		It("asserts precedes / follows once the nodes are inserted", func() {
			b.Run("appendOrdered()")
			Eventually("#o-second").Should(b.BePrecededBy("#o-first"))
			Eventually("#o-first").Should(b.BeFollowedBy("#o-second"))
			Ω("#o-first").ShouldNot(b.BePrecededBy("#o-second"))
		})

		It("polls until both nodes exist", func() {
			b.Run("setTimeout(appendOrdered, 100)")
			Eventually("#o-third").Should(b.BePrecededBy("#o-first"))
		})

		It("reports the relationship in its failure message", func() {
			b.Run("appendOrdered()")
			Eventually("#o-first").Should(b.Exist())
			Ω(b.BePrecededBy("#o-second").FailureMessage("#o-first")).Should(ContainSubstring("be preceded by"))
		})

		It("reports the order it actually observed, so a backwards assertion is self-correcting", func() {
			b.Run("appendOrdered()")
			Eventually("#o-second").Should(b.BePrecededBy("#o-first"))

			// #o-first comes before #o-second, so this (backwards) expectation fails - and the message
			// must say which way round they actually are, not merely restate the expectation.
			matcher := b.BePrecededBy("#o-second")
			match, err := matcher.Match("#o-first")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(match).Should(BeFalse())
			Ω(matcher.FailureMessage("#o-first")).Should(ContainSubstring("Actually: #o-first comes BEFORE #o-second"))
		})

		It("describes containment rather than claiming a plain before/after", func() {
			b.Run("appendOrdered()")
			Eventually("#o-first").Should(b.Exist())

			matcher := b.BePrecededBy("#o-first")
			_, err := matcher.Match("#order")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(matcher.FailureMessage("#order")).Should(ContainSubstring("CONTAINS"))
		})
	})

	Describe("GetComputedStyle", func() {
		It("returns resolved standard properties", func() {
			Ω(b.GetComputedStyle("#rail", "color")).Should(Equal("rgb(10, 20, 30)"))
			Ω(b.GetComputedStyle("#rail", "z-index")).Should(Equal("7"))
		})

		It("resolves CSS custom properties", func() {
			Ω(b.GetComputedStyle("#rail", "--stage")).Should(ContainSubstring("DCE4E1"))
		})

		It("backs HaveComputedStyle's custom-property resolution too", func() {
			Ω("#rail").Should(b.HaveComputedStyle("--stage", ContainSubstring("DCE4E1")))
		})

		It("fails fast under Immediate() when the element is missing", func() {
			b.Immediate().GetComputedStyle("#nope", "color")
			ExpectFailures(ContainSubstring("be present"))
		})
	})

	Describe("ScrollIntoView with options", func() {
		It("scrolls a specific container so the target lands at its top", func() {
			// #s1 sits 150px down inside .scroller; scrolling the container brings it to the top
			b.ScrollIntoView("#s1", b.WithinScroller(".scroller"))
			Eventually("#s1").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("~", 0, 1)))
		})

		It("honors a top offset (landing the target below the container top)", func() {
			b.ScrollIntoView("#s1", b.WithinScroller(".scroller"), b.AtTopOffset(20))
			Eventually("#s1").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("~", 20, 1)))
		})

		It("finds the nearest scrollable ancestor when no container is given", func() {
			b.ScrollIntoView("#s1", b.AtTopOffset(10))
			Eventually("#s1").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("~", 10, 1)))
		})

		It("can be used as a matcher with options", func() {
			Eventually("#s1").Should(b.ScrollIntoView(b.AtTopOffset(20)))
			Eventually("#s1").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically("~", 20, 1)))
		})

		It("times out (poll-by-default) if a requested container never appears", func() {
			b.WithTimeout(time.Millisecond*60).ScrollIntoView("#s1", b.WithinScroller("#no-such-scroller"))
			ExpectFailures(ContainSubstring("Timed out after"))
		})
	})

	Describe("NormalizeColor and the MatchColor matcher", func() {
		It("normalizes a named color to rgb()", func() {
			Ω(b.NormalizeColor("teal")).Should(Equal("rgb(0, 128, 128)"))
		})

		It("resolves a design-token var() chain", func() {
			Ω(b.NormalizeColor("var(--tok-teal)")).Should(Equal("rgb(20, 184, 166)"))
		})

		It("fails the spec on an invalid color", func() {
			b.NormalizeColor("not-a-color")
			ExpectFailures(ContainSubstring("not a valid CSS color"))
		})

		It("is a hard error to configure it (it is a one-shot snapshot)", func() {
			b.WithTimeout(time.Second).NormalizeColor("teal")
			ExpectFailures(ContainSubstring("NormalizeColor does not support WithTimeout"))
		})

		It("matches a computed color against a token, normalizing both sides", func() {
			Eventually("#swatch").Should(b.HaveComputedStyle("color", b.MatchColor("var(--tok-teal)")))
			Expect("#swatch").To(b.HaveComputedStyle("background-color", b.MatchColor("#14b8a6")))
		})

		It("does not match a different color", func() {
			Eventually("#swatch").ShouldNot(b.HaveComputedStyle("color", b.MatchColor("red")))
		})
	})

	Describe("GetComputedStyleNumeric and HaveComputedStyleNumeric", func() {
		It("parses the leading numeric part of a px value", func() {
			Ω(b.GetComputedStyleNumeric("#hero", "width")).Should(BeNumerically("~", 100, 1))
		})

		It("reads a unitless numeric value", func() {
			Ω(b.GetComputedStyleNumeric("#rail", "z-index")).Should(BeNumerically("==", 7))
		})

		It("fails the spec when the value is not numeric", func() {
			b.Immediate().GetComputedStyleNumeric("#rail", "color")
			ExpectFailures(ContainSubstring("not numeric"))
		})

		It("backs the matcher form", func() {
			Eventually("#hero").Should(b.HaveComputedStyleNumeric("width", BeNumerically(">", 50)))
			Expect("#rail").To(b.HaveComputedStyleNumeric("z-index", 7))
		})
	})

	Describe("a missing element is an error, not a vacuous ShouldNot", func() {
		// The geometry probes split "element absent" from "element present but not yet laid out": absent
		// is an ERROR, present-but-degenerate stays a silent retry.  Gomega counts an assertion satisfied
		// only when the match result is the desired one AND there is no error - so without that error
		// ShouldNot(<geometry matcher>) passes INSTANTLY against a selector that never matches, and a
		// regression guard like Ω("#toast").ShouldNot(b.BeInViewport()) goes green on a page that never
		// rendered #toast at all.  Every spec below pins BOTH directions: Match errors, and the negation
		// therefore fails rather than passing vacuously.
		const missing = "could not find DOM element matching selector: #nope"
		const missingOther = "could not find DOM element matching other selector: #nope"
		const missingContainer = "could not find DOM element matching container selector: #nope"

		var failure string
		var g Gomega

		BeforeEach(func() {
			failure = ""
			g = NewGomega(func(message string, callerSkip ...int) { failure = message })
		})

		// expectHonest asserts that m errors on selector, and that the NEGATION fails because of it.
		// The ShouldNot leg runs through a capturing Gomega - that is the leg that used to pass
		// vacuously, so it is the leg worth pinning.
		expectHonest := func(selector any, m types.GomegaMatcher, expected string) {
			GinkgoHelper()
			match, err := m.Match(selector)
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(expected))

			failure = ""
			g.Expect(selector).ShouldNot(m)
			Ω(failure).Should(ContainSubstring(expected), "ShouldNot(...) passed vacuously against %v", selector)
		}

		It("BeInViewport", func() {
			expectHonest("#nope", b.BeInViewport(), missing)
			expectHonest("#nope", b.BeInViewport(b.Fully()), missing)
		})

		It("HaveBoundingBox", func() {
			expectHonest("#nope", b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 0))), missing)
		})

		It("HaveScrollOffset", func() {
			expectHonest("#nope", b.HaveScrollOffset(HaveField("Top", BeNumerically(">=", 0))), missing)
		})

		It("HaveComputedStyleNumeric", func() {
			expectHonest("#nope", b.HaveComputedStyleNumeric("width", BeNumerically(">", 0)), missing)
		})

		It("HaveOffsetTopWithin / HaveOffsetLeftWithin", func() {
			expectHonest("#nope", b.HaveOffsetTopWithin(".scroller", BeNumerically(">", 0)), missing)
			expectHonest("#nope", b.HaveOffsetLeftWithin(".scroller", BeNumerically(">=", 0)), missing)
			// ...and a missing CONTAINER says so, rather than blaming the element that is right there
			expectHonest("#s2", b.HaveOffsetTopWithin("#nope", BeNumerically(">", 0)), missingContainer)
			expectHonest("#s2", b.HaveOffsetLeftWithin("#nope", BeNumerically(">=", 0)), missingContainer)

			// the presence-only (zero-arg) form is honest the same way - it never degrades to BeNil()
			expectHonest("#nope", b.HaveOffsetTopWithin(".scroller"), missing)
			expectHonest("#nope", b.HaveOffsetLeftWithin(".scroller"), missing)
			expectHonest("#s2", b.HaveOffsetTopWithin("#nope"), missingContainer)
			expectHonest("#s2", b.HaveOffsetLeftWithin("#nope"), missingContainer)
		})

		It("the pairwise relational matchers", func() {
			expectHonest("#nope", b.BeAbove("#below"), missing)
			expectHonest("#nope", b.BeBelow("#above"), missing)
			expectHonest("#nope", b.BeLeftOf("#rightbox"), missing)
			expectHonest("#nope", b.BeRightOf("#leftbox"), missing)
			expectHonest("#nope", b.Encloses("#enclosed"), missing)
			expectHonest("#nope", b.Overlaps("#ovB"), missing)
		})

		It("the pairwise relational matchers name the OTHER selector when it is the missing one", func() {
			expectHonest("#above", b.BeAbove("#nope"), missingOther)
			expectHonest("#below", b.BeBelow("#nope"), missingOther)
			expectHonest("#leftbox", b.BeLeftOf("#nope"), missingOther)
			expectHonest("#rightbox", b.BeRightOf("#nope"), missingOther)
			expectHonest("#frame", b.Encloses("#nope"), missingOther)
			expectHonest("#ovA", b.Overlaps("#nope"), missingOther)
		})

		It("HaveGapBetween", func() {
			expectHonest("#nope", b.HaveGapBetween("#card", HaveField("Top", BeNumerically(">", 0))), missing)
			expectHonest("#span", b.HaveGapBetween("#nope", HaveField("Top", BeNumerically(">", 0))), missingOther)

			// the presence-only (zero-arg) form is honest the same way - it never degrades to BeNil()
			expectHonest("#nope", b.HaveGapBetween("#card"), missing)
			expectHonest("#span", b.HaveGapBetween("#nope"), missingOther)
		})

		It("BePrecededBy / BeFollowedBy", func() {
			b.Run("appendOrdered()")
			Eventually("#o-first").Should(b.Exist())
			expectHonest("#nope", b.BePrecededBy("#o-first"), missing)
			expectHonest("#nope", b.BeFollowedBy("#o-first"), missing)
			expectHonest("#o-first", b.BePrecededBy("#nope"), missingOther)
			expectHonest("#o-first", b.BeFollowedBy("#nope"), missingOther)
		})

		It("makes 'present but not yet laid out' an error that still retries, so the positive direction polls", func() {
			// #late IS in the DOM, with height:0 until layoutLate() runs.  There is no box to judge, so
			// the matchers return an error: Eventually retries it through late layout, and a negated
			// assertion cannot pass on it (see "an element with no layout box" below).
			m := b.HaveBoundingBox(HaveField("Height", BeNumerically(">", 0)))
			match, err := m.Match("#late")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("#late was present but had no layout box")))

			relational := b.BeAbove("#late")
			match, err = relational.Match("#hero")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("the other element #late was present but had no layout box")))

			b.Run("setTimeout(layoutLate, 50)")
			Eventually("#late").Should(b.HaveBoundingBox(HaveField("Height", BeNumerically(">", 0))))
			Eventually("#hero").Should(b.BeAbove("#late"))
		})

		It("keeps a laid-out element that is merely off screen a plain non-match for BeInViewport", func() {
			// the distinction that matters: #vp-below exists and is laid out, it is just scrolled away.
			// THAT is an honest ShouldNot - no error, and it passes without waiting.
			match, err := b.BeInViewport().Match("#vp-below")
			Ω(match).Should(BeFalse())
			Ω(err).ShouldNot(HaveOccurred())
			Ω("#vp-below").ShouldNot(b.BeInViewport())
		})

		It("no longer lets a REMOVED element satisfy ShouldNot - assert disappearance with Exist instead", func() {
			// This is the migration hazard of the change, and it is deliberate.  A spec that waited for
			// teardown with Eventually(sel).ShouldNot(b.BeInViewport()) used to pass the moment the node
			// left the DOM; it now fails, because a missing element is an error and an errored matcher is
			// never counted as satisfied in EITHER direction.  "Not in the viewport" is a claim about an
			// element that is THERE - so disappearance belongs to the matchers that are about existence.
			Ω("#hero").Should(b.BeInViewport())
			b.Run(`document.querySelector("#hero").remove()`)

			match, err := b.BeInViewport().Match("#hero")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #hero"))

			failure = ""
			g.Expect("#hero").ShouldNot(b.BeInViewport())
			Ω(failure).ShouldNot(BeEmpty(), "ShouldNot(BeInViewport) passed vacuously against a removed element")

			// ...and the replacement idiom, which answers the question that was actually being asked
			Eventually("#hero").ShouldNot(b.Exist())
			Eventually("#hero").Should(b.HaveCount(0))
		})
	})

	Describe("a failure after every attempt found the element present but not laid out", func() {
		// #late is in the DOM with zero height, so every attempt is a silent retry and the sub-matcher
		// never runs.  Gomega's composites read state their own Match sets, so a message that hands the
		// unread value to SatisfyAll's FailureMessage used to crash rendering instead of saying why.
		var failure string
		var g Gomega

		BeforeEach(func() {
			failure = ""
			g = NewGomega(func(message string, callerSkip ...int) { failure = message })
		})

		expectNotLaidOut := func(selector any, m types.GomegaMatcher, says string) {
			GinkgoHelper()
			failure = ""
			g.Eventually(selector).WithTimeout(150 * time.Millisecond).Should(m)
			Ω(failure).ShouldNot(ContainSubstring("Failed to render failure message"))
			Ω(failure).Should(ContainSubstring(says))
		}
		composite := SatisfyAll(HaveField("Top", BeNumerically(">=", 0)), HaveField("Left", BeNumerically(">=", 0)))

		It("HaveBoundingBox says the element has no layout box", func() {
			expectNotLaidOut("#late", b.HaveBoundingBox(SatisfyAll(HaveField("Height", BeNumerically(">", 0)))), "#late was present but had no layout box")
		})

		It("HaveOffsetTopWithin / HaveOffsetLeftWithin say the element has no layout box", func() {
			expectNotLaidOut("#late", b.HaveOffsetTopWithin(".scroller", SatisfyAll(BeNumerically(">=", 0))), "#late was present but had no layout box")
			expectNotLaidOut("#late", b.HaveOffsetLeftWithin(".scroller", SatisfyAll(BeNumerically(">=", 0))), "#late was present but had no layout box")
		})

		It("HaveGapBetween says which of the two elements has no layout box", func() {
			expectNotLaidOut("#late", b.HaveGapBetween("#card", composite), "the subject #late was present but had no layout box")
			expectNotLaidOut("#span", b.HaveGapBetween("#late", composite), "the other element #late was present but had no layout box")
		})

		It("describes the last attempt, not an earlier one that measured something", func() {
			b.Run("layoutLate()")
			m := b.HaveGapBetween("#card", composite)
			_, err := m.Match("#late") // measures a gap: whether the composite passes on it does not matter
			Ω(err).ShouldNot(HaveOccurred())
			Ω(m.FailureMessage("#late")).Should(ContainSubstring("Value for field"))
			b.Run(`document.querySelector("#late").style.height = "0px"`)
			expectNotLaidOut("#late", m, "the subject #late was present but had no layout box")
		})
	})

	Describe("capturing values off the geometry matchers", func() {
		It("captures the Box that satisfied HaveBoundingBox", func() {
			var box biloba.Box
			Eventually("#hero").Should(b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 50))).Capture(&box))
			Ω(box.Width).Should(BeNumerically("~", 100, 1))
			Ω(box.Height).Should(BeNumerically("~", 80, 1))
			Ω(box.Top).Should(BeNumerically("~", 400, 1))
		})

		It("captures the box from the attempt that finally passed", func() {
			// #late has no box until layoutLate() runs - the captured Box must be the laid-out one,
			// not the degenerate box from an earlier polling attempt.
			b.Run("setTimeout(layoutLate, 100)")
			var box biloba.Box
			Eventually("#late").Should(b.HaveBoundingBox(HaveField("Height", BeNumerically(">", 0))).Capture(&box))
			Ω(box.Height).Should(BeNumerically("~", 40, 1))
		})

		It("captures the ScrollOffset that satisfied HaveScrollOffset", func() {
			b.Run("scrollContainerTo(120)")
			var offset biloba.ScrollOffset
			Eventually(".scroller").Should(b.HaveScrollOffset(HaveField("Top", BeNumerically(">", 0))).Capture(&offset))
			Ω(offset.Top).Should(BeNumerically("==", 120))
			Ω(offset.MaxTop).Should(BeNumerically("~", 250, 1))
		})

		It("captures the float64 offset that satisfied HaveOffsetTopWithin", func() {
			var top float64
			Eventually("#s2").Should(b.HaveOffsetTopWithin(".scroller", BeNumerically(">", 0)).Capture(&top))
			Ω(top).Should(BeNumerically("~", 300, 1))
		})

		It("captures the float64 offset that satisfied HaveOffsetLeftWithin", func() {
			// seeded with a sentinel: the offset here is legitimately ~0, and 0 is also float64's zero
			// value - so without the sentinel this spec would pass just as happily if Capture never wrote.
			left := -999.0
			Eventually("#s0").Should(b.HaveOffsetLeftWithin(".scroller", BeNumerically("~", 0, 1)).Capture(&left))
			Ω(left).Should(BeNumerically("~", 0, 1))
		})

		It("captures the float64 offset from the presence-only (zero-arg) form of HaveOffsetTopWithin", func() {
			var top float64
			Eventually("#s2").Should(b.HaveOffsetTopWithin(".scroller").Capture(&top))
			Ω(top).Should(BeNumerically("~", 300, 1))
		})

		It("captures the float64 offset from the presence-only (zero-arg) form of HaveOffsetLeftWithin", func() {
			left := -999.0
			Eventually("#s0").Should(b.HaveOffsetLeftWithin(".scroller").Capture(&left))
			Ω(left).Should(BeNumerically("~", 0, 1))
		})

		It("refuses to bridge one Biloba struct into a different one rather than silently half-filling", func() {
			// BoxDelta's fields are a strict SUBSET of Box's, so DisallowUnknownFields cannot catch this
			// and a JSON bridge would "succeed", leaving ClientWidth/ClientHeight at zero.  Capture names
			// both types instead of half-filling.
			var box biloba.Box
			failure := ""
			g := NewGomega(func(message string, callerSkip ...int) { failure = message })

			g.Expect("#span").Should(b.HaveGapBetween("#card", HaveField("Top", BeNumerically(">", -10000))).Capture(&box))

			Ω(failure).Should(ContainSubstring("biloba.BoxDelta"))
			Ω(failure).Should(ContainSubstring("biloba.Box"))
			Ω(box).Should(BeZero())
		})

		It("captures the BoxDelta that satisfied HaveGapBetween", func() {
			var delta biloba.BoxDelta
			Eventually("#span").Should(b.HaveGapBetween("#card", HaveField("CenterX", BeNumerically("~", 0, 1))).Capture(&delta))
			Ω(delta.Top).Should(BeNumerically("~", 20, 1))
			Ω(delta.Width).Should(BeNumerically("~", -100, 1))
		})

		It("captures the BoxDelta from the presence-only (zero-arg) form of HaveGapBetween", func() {
			var delta biloba.BoxDelta
			Eventually("#span").Should(b.HaveGapBetween("#card").Capture(&delta))
			Ω(delta.Top).Should(BeNumerically("~", 20, 1))
			Ω(delta.Width).Should(BeNumerically("~", -100, 1))
		})

		It("captures the number that satisfied HaveComputedStyleNumeric", func() {
			var width float64
			Eventually("#hero").Should(b.HaveComputedStyleNumeric("width", BeNumerically(">", 50)).Capture(&width))
			Ω(width).Should(BeNumerically("~", 100, 1))
		})

		It("decodes the captured number into the Go type you asked for", func() {
			// z-index is observed as float64(7); capturing into an *int must land 7, not float64(7)
			var z int
			Expect("#rail").To(b.HaveComputedStyleNumeric("z-index", 7).Capture(&z))
			Ω(z).Should(Equal(7))
		})

		It("does not capture when the matcher does not match", func() {
			var box biloba.Box
			m := b.HaveBoundingBox(HaveField("Width", BeNumerically("==", 999))).Capture(&box)
			match, err := m.Match("#hero")
			Ω(err).ShouldNot(HaveOccurred())
			Ω(match).Should(BeFalse())
			Ω(box).Should(Equal(biloba.Box{}))

			// and the failure message is unchanged by the presence of a capture target
			Ω(m.FailureMessage("#hero")).Should(ContainSubstring("HaveBoundingBox for #hero:"))
		})

		It("does not capture under ShouldNot", func() {
			var box biloba.Box
			var width float64
			Ω("#hero").ShouldNot(b.HaveBoundingBox(HaveField("Width", BeNumerically("==", 999))).Capture(&box))
			Ω("#hero").ShouldNot(b.HaveComputedStyleNumeric("width", BeNumerically("==", 999)).Capture(&width))
			Ω(box).Should(Equal(biloba.Box{}))
			Ω(width).Should(BeNumerically("==", 0))
		})

		It("fails fast - it does not wait out the timeout - when the capture target cannot hold the value", func() {
			// the observed value is a number; capturing it into a *string can never come true, so
			// Capture stops the poll immediately rather than burning the (long) timeout.
			var wrongType string
			failure := ""
			g := NewGomega(func(message string, callerSkip ...int) { failure = message })

			start := time.Now()
			g.Eventually("#rail").WithTimeout(time.Second * 10).WithPolling(time.Millisecond * 10).Should(b.HaveComputedStyleNumeric("z-index", 7).Capture(&wrongType))
			Ω(time.Since(start)).Should(BeNumerically("<", time.Second*2))

			Ω(failure).Should(ContainSubstring("Told to stop trying"))
			Ω(failure).Should(ContainSubstring("Capture cannot decode the observed value into *string"))
			Ω(wrongType).Should(BeEmpty())
		})
	})
})
