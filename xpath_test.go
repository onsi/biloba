package biloba_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba"
)

var _ = Describe("Text and TextContains selectors", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/xpath.html")
		Eventually(b.XPath().WithID("hometown-label")).Should(b.Exist())
	})

	Describe("b.ByText", func() {
		It("selects the element whose text matches exactly", func() {
			Ω(b.ByText("Hometown:")).Should(b.HaveProperty("id", "hometown-label"))
		})

		It("composes with matchers like BeVisible and Exist", func() {
			Eventually(b.ByText("Hometown:")).Should(b.Exist())
			Ω(b.ByText("Hometown:")).Should(b.BeVisible())
		})

		It("composes with actions like Click", func() {
			// clicking a label is fine; we just assert no test failure occurs
			b.Click(b.ByText("Hometown:"))
		})

		It("returns the first match when multiple elements share the same text", func() {
			// both age-label and age-label-2 have text "Age:" — first is returned
			Ω(b.ByText("Age:")).Should(b.HaveProperty("id", "age-label"))
		})

		It("does not match on a partial string", func() {
			Ω(b.HasElement(b.ByText("ometow"))).Should(BeFalse())
		})

		It("fails the spec when no element matches", func() {
			b.Click(b.ByText("no such text"))
			ExpectFailures(ContainSubstring("no such text"))
		})
	})

	Describe("b.ByTextContains", func() {
		It("selects an element whose text contains the substring", func() {
			Ω(b.ByTextContains("ometow")).Should(b.HaveProperty("id", "hometown-label"))
		})

		It("composes with matchers like Exist", func() {
			Eventually(b.ByTextContains("ometow")).Should(b.Exist())
		})

		It("does not match when the substring is absent", func() {
			Ω(b.HasElement(b.ByTextContains("zzzzzz"))).Should(BeFalse())
		})

		It("fails the spec when no element matches", func() {
			b.Click(b.ByTextContains("no-such-substring"))
			ExpectFailures(ContainSubstring("no-such-substring"))
		})
	})
})

var _ = DescribeTable("Xpath DSL",
	func(path biloba.XPath, expectedId string) {
		b.Navigate(fixtureServer + "/xpath.html")
		Ω(path).Should(b.HaveProperty("id", expectedId))
	},
	func(path biloba.XPath, _ string) string {
		return path.String()
	},
	//empty and specific tag variants
	Entry(nil, b.XPath().WithAttr("type", "number"), "age-input"),
	Entry(nil, b.XPath("input").WithAttr("type", "number"), "age-input"),
	Entry(nil, b.XPath("input").HasAttr("disabled"), "phone-input"),

	//WithClass combined with different tags
	Entry(nil, b.XPath().WithClass("highlight"), "age-label"),
	Entry(nil, b.XPath("label").WithClass("highlight"), "age-label"),
	Entry(nil, b.XPath("input").WithClass("highlight"), "age-input"),

	//WithID
	Entry(nil, b.XPath("input").WithID("hometown-input"), "hometown-input"),

	//attr start/contain
	Entry(nil, b.XPath("input").WithAttrStartsWith("id", "hometown"), "hometown-input"),
	Entry(nil, b.XPath("input").WithAttrContains("id", "wn-in"), "hometown-input"),

	//text start/contain
	Entry(nil, b.XPath().WithText("Hometown:"), "hometown-label"),
	Entry(nil, b.XPath().WithTextStartsWith("Hometown"), "hometown-label"),
	Entry(nil, b.XPath().WithTextContains("ometow"), "hometown-label"),

	//with class
	Entry(nil, b.XPath("div").WithClass("fish"), "aquarium"),
	Entry(nil, b.XPath("div").WithClass("otter"), "aquarium"),
	Entry(nil, b.XPath("div").WithClass("octopus"), "aquarium"),

	//boolean logic
	Entry(nil, b.XPath("div").WithAttr("name", "habitat").WithClass("tiger"), "zoo"),
	Entry(nil, b.XPath("div").WithAttr("name", "habitat"), "aquarium"),
	Entry(nil, b.XPath("div").WithAttr("name", "habitat").Not(
		b.XPredicate().WithClass("otter"),
	), "zoo"),
	Entry(nil, b.XPath("div").And(
		b.XPredicate().WithAttr("name", "habitat"),
		b.XPredicate().WithClass("bear"),
	), "zoo"),
	Entry(nil, b.XPath("div").And(
		b.XPredicate().WithAttr("name", "habitat"),
	).Or(
		b.XPredicate().WithClass("octopus"),
		b.XPredicate().WithClass("bear"),
	), "aquarium"),
	Entry(nil, b.XPath("div").Or(
		b.XPredicate().And(
			b.XPredicate().WithClass("red"),
			b.XPredicate().WithText("Error"),
		),
		b.XPredicate().And(
			b.XPredicate().WithClass("orange"),
			b.XPredicate().WithText("Warning"),
		),
	).Not(b.XPredicate().HasAttr("fire-drill")), "orange-flag"),

	//indexing
	Entry(nil, b.XPath("div").WithAttr("name", "habitat").First(), "aquarium"),
	Entry(nil, b.XPath("div").WithAttr("name", "habitat").Nth(2), "zoo"),
	Entry(nil, b.XPath("div").WithAttr("name", "habitat").Last(), "rainforest"),
	Entry(nil, b.XPath("div").WithClass("habitats").Descendant().First(), "common-habitats"),
	Entry(nil, b.XPath("div").WithClass("habitats").Descendant().Nth(4), "obscure-habitats"),
	Entry(nil, b.XPath("div").WithClass("habitats").Descendant().Last(), "all-microbiota"),

	// navigating the tree
	// - descendant
	Entry(nil, b.XPath("div").WithID("reference").Descendant(), "all-habitats"),
	Entry(nil, b.XPath("div").WithID("reference").Descendant().WithAttr("name", "habitat"), "aquarium"),
	Entry(nil, b.XPath("div").WithID("reference").Descendant("ul"), "all-microbiota"),
	Entry(nil, b.XPath("div").WithID("reference").Descendant().WithAttr("color", "blue"), "common-habitats"),

	// - child
	Entry(nil, b.XPath("div").WithID("reference").Child(), "all-habitats"),
	Entry(nil, b.XPath("div").WithID("reference").Child("ul"), "all-languages"),

	// - parent
	Entry(nil, b.XPath("li").WithID("critters").Parent(), "all-microbiota"),
	Entry(nil, b.XPath("li").WithText("Engli\"sh").Parent(), "all-languages"),

	// - ancestor
	// a reverse axis lists its matches in document order (outermost first), so First() is what asks for the nearest
	Entry(nil, b.XPath("li").WithID("critters").Ancestor().First(), "critters"),
	Entry(nil, b.XPath("li").WithID("critters").AncestorNotSelf().First(), "all-microbiota"),
	Entry(nil, b.XPath("li").WithID("critters").Ancestor("div").First(), "all-habitats"),
	Entry(nil, b.XPath("li").WithID("critters").Ancestor("div"), "reference"),
	Entry(nil, b.XPath("li").WithID("critters").Ancestor("div").Nth(2), "reference"),

	// - siblings
	Entry(nil, b.XPath().WithID("zoo").FollowingSibling(), "obscure-habitats"),
	Entry(nil, b.XPath().WithID("zoo").FollowingSibling("ul"), "all-microbiota"),
	Entry(nil, b.XPath("li").WithID("english").FollowingSibling("li"), "spanish"),
	Entry(nil, b.XPath("li").WithID("english").FollowingSibling("li").Last(), "arabic"),
	Entry(nil, b.XPath("li").WithID("english").PrecedingSibling("li").First(), "french"),
	Entry(nil, b.XPath("li").WithID("english").PrecedingSibling("li"), "swedish"),
	Entry(nil, b.XPath("li").WithID("english").PrecedingSibling("li").Last(), "swedish"),

	// - whith child matching
	Entry(nil, b.XPath("ul").WithChildMatching(b.RelativeXPath("li").WithText("Francais")), "all-languages"),
	Entry(nil, b.XPath("ul").WithChildMatching(
		b.RelativeXPath("li").Or(
			b.XPredicate().WithText("Francais"),
			b.XPredicate().WithText("Germs"),
		)), "all-microbiota"),
)

var _ = DescribeTable("XPath() passes already-formed expressions through verbatim (no auto-prepended axis)",
	func(in string, expected string) {
		Ω(b.XPath(in).String()).Should(Equal(expected))
	},
	// a bare element name gets the // axis prepended...
	Entry("bare element name", "div", "//div"),
	// ...but already-formed expressions are left untouched:
	Entry("absolute path", "/html/body/div", "/html/body/div"),
	Entry("descendant axis", "//div[@id='foo']", "//div[@id='foo']"),
	Entry("relative path", "./span", "./span"),
	Entry("wildcard step", "*[@id='foo']", "*[@id='foo']"),
	// the regression: a parenthesized/grouped expression must not become //(...)[3]
	Entry("parenthesized ordinal", "(//ul[@class='x'])[3]", "(//ul[@class='x'])[3]"),
)

var _ = DescribeTable("RelativeXPath() passes already-formed expressions through verbatim",
	func(in string, expected string) {
		Ω(b.RelativeXPath(in).String()).Should(Equal(expected))
	},
	Entry("bare element name", "li", "./li"),
	Entry("relative path", "./li", "./li"),
	Entry("parenthesized ordinal", "(./li)[1]", "(./li)[1]"),
)

var _ = Describe("XPath results come back in document order", func() {
	// a union written in reverse document order: the browser's unordered evaluation may hand back either
	reversed := func() biloba.XPath { return b.XPath("//p[@id='c'] | //p[@id='a'] | //p[@id='b']") }

	BeforeEach(func() {
		b.Navigate(fixtureServer + "/xpath_order.html")
		Eventually("#a").Should(b.Exist())
	})

	It("acts on the first match in document order", func() {
		Ω(b.GetInnerText(reversed())).Should(Equal("Alpha"))
	})

	It("lists every match in document order", func() {
		Ω(b.CurrentInnerTextForEach(reversed())).Should(Equal([]string{"Alpha", "Beta", "Gamma"}))
		Ω(reversed()).Should(b.EachHaveInnerText("Alpha", "Beta", "Gamma"))
	})

	It("expands an AllMatches slot in document order", func() {
		boxes := b.GetBoundingBoxes(b.AllMatches(reversed()))
		Ω(boxes).Should(HaveLen(3))
		Ω(boxes[0].Top).Should(BeNumerically("<", boxes[1].Top))
		Ω(boxes[1].Top).Should(BeNumerically("<", boxes[2].Top))
	})
})
