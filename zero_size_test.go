package biloba_test

import (
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
)

// fixtures/zero_size.html: #column (200x120 at left 10, top 20), then #grip, a width:0 separator stretched to
// the row's 120px, then #rail with two 30px .tab rows.  #brush is an empty svg path (0x0).  #frames holds
// four .frame rows: #frame-1, #hidden-frame (display:none), #folded-frame (height 0), #frame-4.
var _ = Describe("Zero-size boxes", func() {
	var grip biloba.Locator

	BeforeEach(func() {
		b.Navigate(fixtureServer + "/zero_size.html")
		Eventually("#column").Should(b.Exist())
		grip = b.ByCSS("#grip").AllowZeroSize()
	})

	Describe("Locator.AllowZeroSize", func() {
		It("reads a 0-width box at once", func() {
			box := b.Immediate().GetBoundingBox(grip)
			Ω(box.Width).Should(BeNumerically("==", 0))
			Ω(box.Height).Should(BeNumerically("~", 120, 1))
			Ω(box.Left).Should(BeNumerically("~", 210, 1))
			Expect(grip).To(b.HaveBoundingBox(HaveField("Height", BeNumerically("~", 120, 1))))
		})

		It("reads a 0x0 box", func() {
			box := b.Immediate().GetBoundingBox(b.ByCSS("#brush").AllowZeroSize())
			Ω(box.Width).Should(BeNumerically("==", 0))
			Ω(box.Height).Should(BeNumerically("==", 0))
		})

		It("keeps waiting for layout without it", func() {
			b.Immediate().GetBoundingBox("#grip")
			ExpectFailures(ContainSubstring("be present and laid out"))
		})

		It("still fails on a missing element", func() {
			b.Immediate().GetBoundingBox(b.ByCSS("#nope").AllowZeroSize())
			ExpectFailures(ContainSubstring("could not find DOM element matching selector"))
		})

		It("applies per slot of a read of several boxes, so the other slots still wait for layout", func() {
			boxes := b.Immediate().GetBoundingBoxes("#column", grip, b.AllMatches(".tab"))
			Ω(boxes).Should(HaveLen(4))
			Ω(boxes[1].Width).Should(BeNumerically("==", 0))
			Ω(boxes[1].Left).Should(BeNumerically("~", boxes[0].Right, 1))
			Ω(boxes[2].Left).Should(BeNumerically("~", boxes[1].Right, 1))

			b.Immediate().GetBoundingBoxes(grip, "#folded-frame")
			ExpectFailures(ContainSubstring("#folded-frame (selector 2 of 2) was present but had no layout box"))

			b.Run("setTimeout(unfold, 100)")
			Eventually([]any{grip, "#folded-frame"}).Should(b.HaveBoundingBoxes(HaveLen(2)))
		})

		It("reports every match's box, zero-size ones included, in an AllMatches slot", func() {
			boxes := b.Immediate().GetBoundingBoxes(b.AllMatches(b.ByCSS(".frame").AllowZeroSize()))
			Ω(boxes).Should(HaveLen(4))
			Ω(boxes[1].Width).Should(BeNumerically("==", 0))
			Ω(boxes[1].Height).Should(BeNumerically("==", 0))
			Ω(boxes[2].Width).Should(BeNumerically("~", 300, 1))
			Ω(boxes[2].Height).Should(BeNumerically("==", 0))
		})

		It("is honoured on either side of the pairwise matchers", func() {
			Expect("#column").To(b.BeLeftOf(grip))
			Expect("#rail").To(b.BeRightOf(grip))
			Expect(grip).To(b.BeRightOf("#column"))
			Expect("#row").To(b.Encloses(grip))
			Expect(".tab").NotTo(b.Overlaps(grip))
			Expect(grip).NotTo(b.Overlaps("#column"))
			Expect(grip).NotTo(b.BeAbove("#column"))
			Ω(b.Immediate().GetGapBetween(grip, "#column").Left).Should(BeNumerically("~", 200, 1))
			Expect(grip).To(b.HaveGapBetween("#column", HaveField("Width", BeNumerically("~", -200, 1))))
		})

		It("is honoured by the offset and in-viewport reads", func() {
			Ω(b.Immediate().GetOffsetLeftWithin(grip, "#row")).Should(BeNumerically("~", 200, 1))
			Expect(grip).To(b.HaveOffsetTopWithin("#row", BeNumerically("==", 0)))
			Expect(grip).To(b.BeInViewport())
		})

		It("shows in the description", func() {
			Ω(grip.String()).Should(Equal("css=#grip allowZeroSize"))
		})

		Describe("every other method refuses it", func() {
			refusal := SatisfyAll(ContainSubstring("Told to stop trying"), ContainSubstring(`css="#grip" is an AllowZeroSize locator, which only the box reads`))

			DescribeTable("without waiting out the timeout",
				func(use func(slow *biloba.Biloba, grip biloba.Locator)) {
					start := time.Now()
					use(b.WithTimeout(10*time.Second), grip)
					ExpectFailures(refusal)
					Expect(time.Since(start)).To(BeNumerically("<", 3*time.Second))
				},
				Entry("Click", func(slow *biloba.Biloba, g biloba.Locator) { slow.Click(g) }),
				Entry("the Click matcher", func(_ *biloba.Biloba, g biloba.Locator) { NewWithT(gt).Eventually(g, 10*time.Second).Should(b.Click()) }),
				Entry("Exist", func(_ *biloba.Biloba, g biloba.Locator) { NewWithT(gt).Eventually(g, 10*time.Second).Should(b.Exist()) }),
				Entry("GetProperty", func(slow *biloba.Biloba, g biloba.Locator) { slow.GetProperty(g, "id") }),
				Entry("GetComputedStyle", func(slow *biloba.Biloba, g biloba.Locator) { slow.GetComputedStyle(g, "width") }),
				Entry("GetScrollOffset", func(slow *biloba.Biloba, g biloba.Locator) { slow.GetScrollOffset(g) }),
				Entry("BePrecededBy's target", func(_ *biloba.Biloba, g biloba.Locator) {
					NewWithT(gt).Eventually("#rail", 10*time.Second).Should(b.BePrecededBy(g))
				}),
				Entry("a Within scope inside a box read", func(slow *biloba.Biloba, g biloba.Locator) { slow.GetBoundingBox(b.ByCSS("div").Within(g)) }),
			)

			It("refuses it from a snapshot too", func() {
				Expect(b.HasElement(grip)).To(BeFalse())
				ExpectFailures(ContainSubstring("is an AllowZeroSize locator"))
			})
		})
	})

	Describe("an element with no layout box is an error, not a vacuous NotTo", func() {
		// #grip has zero width, so without AllowZeroSize there is no box to judge.  Each matcher returns an
		// error naming the element, so Match fails and the NEGATION fails too instead of passing unmeasured.
		var failure string
		var g Gomega

		BeforeEach(func() {
			failure = ""
			g = NewGomega(func(message string, callerSkip ...int) { failure = message })
		})

		expectMeasured := func(selector any, m types.GomegaMatcher, says string) {
			GinkgoHelper()
			match, err := m.Match(selector)
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring(says)))

			failure = ""
			g.Expect(selector).NotTo(m)
			Ω(failure).Should(ContainSubstring(says), "NotTo(...) passed vacuously against %v", selector)
		}
		const other = "the other element #grip was present but had no layout box (width 0, height 120)"
		const subject = "the subject #grip was present but had no layout box (width 0, height 120)"
		const alone = "#grip was present but had no layout box (width 0, height 120)"

		It("the pairwise relational matchers, on either side", func() {
			expectMeasured(".tab", b.Overlaps("#grip"), other)
			expectMeasured("#column", b.BeAbove("#grip"), other)
			expectMeasured("#column", b.BeBelow("#grip"), other)
			expectMeasured("#column", b.BeLeftOf("#grip"), other)
			expectMeasured("#column", b.BeRightOf("#grip"), other)
			expectMeasured("#row", b.Encloses("#grip"), other)
			expectMeasured("#grip", b.Overlaps("#column"), subject)
			expectMeasured("#grip", b.BeAbove("#column"), subject)
		})

		It("HaveGapBetween, both forms", func() {
			expectMeasured("#column", b.HaveGapBetween("#grip"), other)
			expectMeasured("#column", b.HaveGapBetween("#grip", HaveField("Left", BeNumerically(">", 0))), other)
			expectMeasured("#grip", b.HaveGapBetween("#column"), subject)
		})

		It("HaveBoundingBox", func() {
			expectMeasured("#grip", b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 0))), alone)
		})

		It("HaveBoundingBoxes", func() {
			expectMeasured([]any{"#column", "#grip"}, b.HaveBoundingBoxes(HaveLen(2)), "#grip (selector 2 of 2) was present but had no layout box")
			expectMeasured([]any{b.AllMatches(".frame")}, b.HaveBoundingBoxes(HaveLen(4)), "match 2 of .frame (selector 1 of 1) was present but has no box of its own (display: none)")
		})

		It("HaveOffsetTopWithin / HaveOffsetLeftWithin, both forms", func() {
			expectMeasured("#grip", b.HaveOffsetTopWithin("#row"), alone)
			expectMeasured("#grip", b.HaveOffsetTopWithin("#row", BeNumerically("==", 0)), alone)
			expectMeasured("#grip", b.HaveOffsetLeftWithin("#row"), alone)
			expectMeasured("#grip", b.HaveOffsetLeftWithin("#row", BeNumerically("==", 200)), alone)
		})

		It("BeInViewport", func() {
			expectMeasured("#grip", b.BeInViewport(), alone)
			expectMeasured("#hidden-frame", b.BeInViewport(b.Fully()), "#hidden-frame was present but has no box of its own (display: none)")
		})

		Describe("an element with no box at all", func() {
			// display:none and display:contents have no box of their own, so AllowZeroSize would only read a
			// 0x0 box at the origin: the message says so instead of suggesting it.
			expectNoBox := func(selector any, m types.GomegaMatcher, display string) {
				GinkgoHelper()
				match, err := m.Match(selector)
				Ω(match).Should(BeFalse())
				Ω(err).Should(MatchError(ContainSubstring("was present but has no box of its own (display: " + display + ")")))
				Ω(err).ShouldNot(MatchError(ContainSubstring("AllowZeroSize")))
				Ω(err).ShouldNot(MatchError(ContainSubstring("layout box")))
				if display == "contents" {
					Ω(err).Should(MatchError(ContainSubstring("assert on a child")))
				}
			}

			It("names display: contents, on either side and alone", func() {
				expectNoBox("#column", b.Overlaps("#contents-row"), "contents")
				expectNoBox("#contents-row", b.Overlaps("#column"), "contents")
				expectNoBox("#contents-row", b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 0))), "contents")
				expectNoBox("#contents-row", b.BeInViewport(), "contents")
				expectNoBox([]any{"#column", "#contents-row"}, b.HaveBoundingBoxes(HaveLen(2)), "contents")
				expectNoBox("#contents-row", b.HaveOffsetTopWithin("#row"), "contents")
			})

			It("names display: none", func() {
				expectNoBox("#column", b.BeAbove("#hidden-frame"), "none")
				expectNoBox("#hidden-frame", b.BeBelow("#column"), "none")
				expectNoBox("#hidden-frame", b.HaveBoundingBox(HaveField("Width", BeNumerically(">", 0))), "none")
				expectNoBox([]any{"#column", "#hidden-frame"}, b.HaveBoundingBoxes(HaveLen(2)), "none")
			})

			It("does not let a negation pass on it", func() {
				g := NewGomega(func(message string, callerSkip ...int) {
					Ω(message).Should(ContainSubstring("has no box of its own (display: contents)"))
				})
				g.Expect("#column").NotTo(b.Overlaps("#contents-row"))
				Ω(b.Immediate().GetBoundingBox(b.ByCSS("#contents-row").AllowZeroSize()).Width).Should(BeNumerically("==", 0))
			})

			It("still suggests AllowZeroSize for an element that is laid out with zero size", func() {
				_, err := b.Overlaps("#grip").Match("#column")
				Ω(err).Should(MatchError(ContainSubstring("If a zero-size box is the answer, read it through a Locator with AllowZeroSize()")))
				Ω(err).ShouldNot(MatchError(ContainSubstring("has no box of its own")))
			})
		})

		It("still retries under Eventually, and passes once the element lays out", func() {
			b.Run("setTimeout(unfold, 100)")
			Eventually("#folded-frame").Should(b.BeInViewport())
			Eventually("#folded-frame").Should(b.BeBelow("#frame-1"))
		})

		It("still answers NotTo for an element that is measured", func() {
			Expect("#column").NotTo(b.Overlaps("#rail"))
			Expect("#column").NotTo(b.Overlaps(grip))
		})
	})

	Describe("AllMatches options", func() {
		It("AllowNoMatches lets a slot match nothing", func() {
			boxes := b.Immediate().GetBoundingBoxes("#column", b.AllMatches(".card", b.AllowNoMatches()))
			Ω(boxes).Should(HaveLen(1))
			Expect([]any{b.AllMatches(".card", b.AllowNoMatches())}).To(b.HaveBoundingBoxes(BeEmpty()))

			b.Run("addCard()")
			Eventually([]any{"#column", b.AllMatches(".card", b.AllowNoMatches())}).Should(b.HaveBoundingBoxes(HaveLen(2)))
		})

		It("leaves a slot that matches nothing an error without it", func() {
			b.Immediate().GetBoundingBoxes("#column", b.AllMatches(".card"))
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: .card (selector 2 of 2)"))
		})

		It("AllowNoMatches does not let a zero-size match through", func() {
			b.Immediate().GetBoundingBoxes(b.AllMatches(".frame", b.AllowNoMatches()))
			ExpectFailures(ContainSubstring("match 2 of .frame (selector 1 of 1) was present but has no box of its own (display: none)"))
		})

		It("SkipZeroSize drops zero-size matches", func() {
			boxes := b.Immediate().GetBoundingBoxes("#column", b.AllMatches(".frame", b.SkipZeroSize()))
			Ω(boxes).Should(HaveLen(3))
			Ω(boxes[1].Top).Should(BeNumerically("~", 300, 1))
			Ω(boxes[2].Top).Should(BeNumerically("~", 320, 1))

			b.Run("showHidden()")
			Eventually([]any{b.AllMatches(".frame", b.SkipZeroSize())}).Should(b.HaveBoundingBoxes(HaveLen(3)))
		})

		It("SkipZeroSize alone keeps waiting when it drops every match, or nothing matches", func() {
			b.Immediate().GetBoundingBoxes(b.AllMatches("#hidden-frame", b.SkipZeroSize()))
			ExpectFailures(ContainSubstring("every match of #hidden-frame (selector 1 of 1) had zero size and SkipZeroSize dropped them all"))

			b.Immediate().GetBoundingBoxes(b.AllMatches(".card", b.SkipZeroSize()))
			ExpectFailures(ContainSubstring("could not find DOM element matching selector: .card (selector 1 of 1)"))

			b.Run("setTimeout(showHidden, 100)")
			Eventually([]any{b.AllMatches("#hidden-frame", b.SkipZeroSize())}).Should(b.HaveBoundingBoxes(HaveLen(1)))
		})

		It("combines both", func() {
			Ω(b.Immediate().GetBoundingBoxes(b.AllMatches("#hidden-frame", b.AllowNoMatches(), b.SkipZeroSize()))).Should(BeEmpty())
			Ω(b.Immediate().GetBoundingBoxes(b.AllMatches(".card", b.AllowNoMatches(), b.SkipZeroSize()))).Should(BeEmpty())
			Ω(b.Immediate().GetBoundingBoxes(b.AllMatches(".frame", b.SkipZeroSize(), b.AllowNoMatches()))).Should(HaveLen(2))
		})

		It("is honest under NotTo when SkipZeroSize leaves nothing to read", func() {
			m := b.HaveBoundingBoxes(HaveLen(1))
			match, err := m.Match([]any{b.AllMatches("#hidden-frame", b.SkipZeroSize())})
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("SkipZeroSize dropped them all")))
		})

		It("refuses SkipZeroSize on an AllowZeroSize locator at once", func() {
			start := time.Now()
			b.WithTimeout(10*time.Second).GetBoundingBoxes("#column", b.AllMatches(b.ByCSS(".frame").AllowZeroSize(), b.SkipZeroSize()))
			ExpectFailures(SatisfyAll(ContainSubstring("Told to stop trying"), ContainSubstring("SkipZeroSize cannot be combined with an AllowZeroSize locator (selector 2 of 2)")))
			Expect(time.Since(start)).To(BeNumerically("<", 3*time.Second))
		})

		It("describes the options", func() {
			Ω(b.AllMatches(".frame", b.AllowNoMatches(), b.SkipZeroSize()).String()).Should(Equal("AllMatches(.frame, AllowNoMatches, SkipZeroSize)"))
		})
	})
})
