package biloba_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Selecting text", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/selection.html")
		Eventually("#passage").Should(b.Exist())
	})

	selectedText := func() string { return b.Run(`window.getSelection().toString()`).(string) }

	Describe("SelectText", func() {
		It("selects all of the element's text", func() {
			Eventually("#passage").Should(b.SelectText())
			Ω(selectedText()).Should(Equal("The quick brown fox"))
		})

		It("dispatches a mouseup so selection-driven UIs react", func() {
			Eventually("#passage").Should(b.SelectText())
			Ω(b.Run(`window._lastMouseUpTarget`)).Should(Equal("passage"))
			Ω("#menu").Should(b.HaveClass("open"))
		})

		It("does not match (and keeps polling) when no element matches", func() {
			match, err := b.SelectText().Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("SelectText with a substring occurrence", func() {
		// #repeated is "the cell divides and the cell grows and the cell thrives"
		startOffset := func() float64 {
			return b.Run(`window.getSelection().getRangeAt(0).startOffset`).(float64)
		}

		It("selects the 1st occurrence of the substring by default", func() {
			Eventually("#repeated").Should(b.SelectText("cell"))
			Eventually("window.getSelection().toString()").Should(b.EvaluateTo("cell"))
			Ω(b.Run(`window._lastMouseUpTarget`)).Should(Equal("repeated"))
			Ω("#menu").Should(b.HaveClass("open"))
			// "the cell divides..." -> 1st "cell" starts at offset 4
			Ω(startOffset()).Should(Equal(4.0))
		})

		It("selects the nth occurrence when given an Occurrence", func() {
			Eventually("#repeated").Should(b.SelectText("cell", b.Occurrence(2)))
			Eventually("window.getSelection().toString()").Should(b.EvaluateTo("cell"))
			// the 2nd "cell" sits further along the passage than the 1st, so the range's start offset differs
			Ω(startOffset()).Should(Equal(25.0))
		})

		It("proves Occurrence(2) selects a different span than Occurrence(1)", func() {
			Eventually("#repeated").Should(b.SelectText("cell", b.Occurrence(1)))
			first := startOffset()
			Eventually("#repeated").Should(b.SelectText("cell", b.Occurrence(2)))
			second := startOffset()
			Ω(second).Should(BeNumerically(">", first))
		})

		It("does not match when the substring is not found", func() {
			match, err := b.SelectText("zzz").Match("#repeated")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(`could not find occurrence 1 of "zzz" (found 0 occurrence(s)): #repeated`))
		})

		It("does not match when there are not enough occurrences", func() {
			match, err := b.SelectText("cell", b.Occurrence(4)).Match("#repeated")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(`could not find occurrence 4 of "cell" (found 3 occurrence(s)): #repeated`))
		})

		It("does not match (and keeps polling) when no element matches", func() {
			match, err := b.SelectText("cell").Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("SelectRange", func() {
		It("selects a sub-range by character offset", func() {
			Eventually("#passage").Should(b.SelectRange(4, 9))
			Ω(selectedText()).Should(Equal("quick"))
		})

		It("selects a range that spans multiple text nodes", func() {
			// #rich textContent is "Hello brave world"; chars 6..11 land inside the nested <strong>
			Eventually("#rich").Should(b.SelectRange(6, 11))
			Ω(selectedText()).Should(Equal("brave"))
		})

		It("dispatches a mouseup", func() {
			Eventually("#passage").Should(b.SelectRange(4, 9))
			Ω(b.Run(`window._lastMouseUpTarget`)).Should(Equal("passage"))
		})

		It("does not match when the range is out of bounds", func() {
			match, err := b.SelectRange(0, 999).Match("#passage")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError(ContainSubstring("out of bounds")))
		})

		It("does not match (and keeps polling) when no element matches", func() {
			match, err := b.SelectRange(0, 1).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("ClearSelection", func() {
		It("clears an active selection", func() {
			Eventually("#passage").Should(b.SelectText())
			Ω(selectedText()).Should(Equal("The quick brown fox"))
			b.ClearSelection()
			Ω(selectedText()).Should(Equal(""))
		})

		It("is a no-op when nothing is selected", func() {
			b.ClearSelection()
			Ω(selectedText()).Should(Equal(""))
		})
	})
})
