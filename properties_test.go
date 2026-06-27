package biloba_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("Property and attribute capture matchers", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
	})

	Describe("GetProperty", func() {
		It("captures the property into the destination pointer, coercing types", func() {
			var s string
			Eventually(".notice").Should(b.GetProperty("flavor", &s))
			Ω(s).Should(Equal("strawberry"))

			var tag string
			Eventually(".notice").Should(b.GetProperty("tagName", &tag))
			Ω(tag).Should(Equal("DIV"))

			var n int
			Eventually(".notice").Should(b.GetProperty("count", &n))
			Ω(n).Should(Equal(3))

			var w float64
			Eventually(".notice").Should(b.GetProperty("offsetWidth", &w))
			Ω(w).Should(Equal(200.0))

			var hidden bool
			Eventually(".notice").Should(b.GetProperty("hidden", &hidden))
			Ω(hidden).Should(BeFalse())

			var name string
			Eventually(".notice").Should(b.GetProperty("dataset.name", &name))
			Ω(name).Should(Equal("henry"))
		})

		It("captures iterables into string slices", func() {
			var classes []string
			Eventually(".notice").Should(b.GetProperty("classList", &classes))
			Ω(classes).Should(ConsistOf("notice"))
		})

		It("captures into *any as-is", func() {
			var v any
			Eventually(".notice").Should(b.GetProperty("dataset", &v))
			Ω(v).Should(HaveKeyWithValue("name", "henry"))
		})

		It("retries (and times out) when the element does not exist", func() {
			var s string
			match, err := b.GetProperty("tagName", &s).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})

		It("retries when the property is not present (no error)", func() {
			var s string
			match, err := b.GetProperty("floop", &s).Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).ShouldNot(HaveOccurred())
		})

		It("fails the attempt when the value cannot be coerced into the destination", func() {
			var n int
			match, err := b.GetProperty("flavor", &n).Match(".notice")
			Ω(match).Should(BeFalse())
			Ω(err).Should(HaveOccurred())
		})
	})

	Describe("GetAttribute", func() {
		It("captures the raw attribute into the destination pointer", func() {
			var href string
			Eventually("#link").Should(b.GetAttribute("href", &href))
			Ω(href).Should(Equal("/about"))

			var role string
			Eventually("#link").Should(b.GetAttribute("data-role", &role))
			Ω(role).Should(Equal("nav"))
		})

		It("reads the raw attribute, not the resolved property", func() {
			var attr, prop string
			Eventually("#link").Should(b.GetAttribute("href", &attr))
			Eventually("#link").Should(b.GetProperty("href", &prop))
			Ω(attr).Should(Equal("/about"))
			Ω(prop).Should(HaveSuffix("/about"))
		})

		It("retries when the attribute is not present (no error)", func() {
			var s string
			match, err := b.GetAttribute("data-missing", &s).Match("#link")
			Ω(match).Should(BeFalse())
			Ω(err).ShouldNot(HaveOccurred())
		})

		It("retries (and times out) when the element does not exist", func() {
			var s string
			match, err := b.GetAttribute("href", &s).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("GetValue", func() {
		It("captures string form values", func() {
			var v string
			Eventually("#hidden-text-input").Should(b.GetValue(&v))
			Ω(v).Should(Equal("my-hidden-value"))

			var counter string
			Eventually("#counter-input").Should(b.GetValue(&counter))
			Ω(counter).Should(Equal("0"))

			var droid string
			Eventually("#droid").Should(b.GetValue(&droid))
			Ω(droid).Should(Equal("r2d2"))
		})

		It("captures boolean checkbox values, including false", func() {
			var red, blue bool
			Eventually("#red").Should(b.GetValue(&red))
			Eventually("#blue").Should(b.GetValue(&blue))
			Ω(red).Should(BeTrue())
			Ω(blue).Should(BeFalse())
		})

		It("captures multi-select values into a string slice", func() {
			var party []string
			Eventually("#party").Should(b.GetValue(&party))
			Ω(party).Should(ConsistOf("luke", "han", "vader"))
		})

		It("captures an empty-string value as \"\" rather than treating it as absent", func() {
			// GetValue is allowNil: a present-but-falsy value (false/""/empty) must be
			// captured, not retried away. Empty the field, then confirm we read back "".
			Eventually("#text-input").Should(b.SetValue(""))
			var v string
			Eventually("#text-input").Should(b.GetValue(&v))
			Ω(v).Should(Equal(""))
		})

		It("retries (and times out) when the element does not exist", func() {
			var v string
			match, err := b.GetValue(&v).Match("#non-existing")
			Ω(match).Should(BeFalse())
			Ω(err).Should(MatchError("could not find DOM element matching selector: #non-existing"))
		})
	})

	Describe("GetInnerText and GetTextContent", func() {
		It("captures the innerText of the first matching element", func() {
			var text string
			Eventually(".notice").Should(b.GetInnerText(&text))
			Ω(text).Should(Equal("Some Text"))
		})

		It("captures the textContent of the first matching element", func() {
			var text string
			Eventually(".notice").Should(b.GetTextContent(&text))
			Ω(text).Should(Equal("Some Text"))
		})
	})

	Describe("EachHaveAttribute", func() {
		It("asserts that every matching element has the attribute when passed only a name", func() {
			Expect(".notice").To(b.EachHaveAttribute("magic"))
			Expect(".notice").NotTo(b.EachHaveAttribute("data-name"))
		})

		It("verifies the collected attribute values match the expected arguments", func() {
			Expect(".notice").To(b.EachHaveAttribute("magic", "on", "on", "off"))
			Expect(".notice").NotTo(b.EachHaveAttribute("magic", "on", "on", "on"))
		})

		It("uses the passed-in matcher when given a single expected argument", func() {
			Expect(".notice").To(b.EachHaveAttribute("magic", ContainElement("off")))
			Expect(".notice").NotTo(b.EachHaveAttribute("magic", ContainElement("nope")))
		})

		It("returns empty if no elements are found", func() {
			Expect(".non-existing").NotTo(b.EachHaveAttribute("magic"))
			Expect(".non-existing").To(b.EachHaveAttribute("magic", BeEmpty()))
		})
	})
})
