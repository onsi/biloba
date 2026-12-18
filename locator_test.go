package biloba_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba"
)

var _ = Describe("Role / text / label locators", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/locator.html")
		Eventually("#heading").Should(b.Exist())
	})

	Describe("ByRole", func() {
		It("matches an element by role and accessible name", func() {
			Expect(b.ByRole("button").WithName("Save")).To(b.Exist())
			Expect(b.GetInnerText(b.ByRole("button").WithName("Save"))).To(Equal("Save"))
		})

		It("matches a heading by name", func() {
			Expect(b.ByRole("heading").WithName("Getting Started")).To(b.BeVisible())
		})

		It("matches an implicit link role", func() {
			Expect(b.GetProperty(b.ByRole("link").WithName("Documentation"), "tagName")).To(Equal("A"))
		})

		It("uses aria-label as the accessible name", func() {
			Expect(b.ByRole("button").WithName("Close dialog")).To(b.Exist())
		})

		It("matches by accessible name substring", func() {
			Expect(b.ByRole("heading").WithNameContains("Getting")).To(b.Exist())
		})

		It("matches all elements of a role when no name is given", func() {
			Expect(b.ByRole("button")).To(b.HaveCount(15))
		})

		It("flows through actions (Click)", func() {
			b.Click(b.ByRole("button").WithName("Save"))
			Expect("#clicked").To(b.HaveInnerText("Save"))
		})

		It("flows through realistic mode", func() {
			b.Realistic().Click(b.ByRole("button").WithName("Save"))
			Eventually("#clicked").Should(b.HaveInnerText("Save"))
		})
	})

	Describe("ByText", func() {
		It("matches the smallest element with exact visible text", func() {
			Expect(b.GetProperty(b.ByText("Save"), "tagName")).To(Equal("BUTTON"))
		})

		It("matches by substring", func() {
			Expect(b.ByTextContains("Welcome back")).To(b.Exist())
		})
	})

	Describe("ByLabel", func() {
		It("matches a form control by its <label for=...>", func() {
			b.SetValue(b.ByLabel("Email"), "jane@example.com")
			Expect(b.ByLabel("Email")).To(b.HaveValue("jane@example.com"))
		})

		It("matches a form control by its wrapping <label>", func() {
			Expect(b.GetProperty(b.ByLabel("Password"), "id")).To(Equal("pw"))
		})

		It("matches a form control by aria-label", func() {
			Expect(b.GetProperty(b.ByLabel("Site search"), "id")).To(Equal("search"))
		})

		It("matches a form control by its placeholder", func() {
			Expect(b.GetProperty(b.ByLabel("Phone number"), "id")).To(Equal("phone"))
		})
	})

	Describe("Within", func() {
		It("restricts matches to descendants of the scope element", func() {
			Expect(b.ByRole("button").WithName("Delete")).To(b.HaveCount(2))
			Expect(b.ByRole("button").WithName("Delete").Within("#dialog-a")).To(b.HaveCount(1))
			b.Click(b.ByRole("button").WithName("Delete").Within("#dialog-b"))
		})

		It("accepts a CSS scope and finds the right element", func() {
			Expect(b.GetProperty(b.ByText("Delete").Within("#dialog-a"), "tagName")).To(Equal("BUTTON"))
		})

		It("matches nothing when the scope is not found", func() {
			Expect(b.ByRole("button").WithName("Delete").Within("#nope")).To(b.HaveCount(0))
			Expect(b.ByRole("button").WithName("Delete").Within("#nope")).NotTo(b.Exist())
		})
	})

	Describe("NotWithin", func() {
		It("excludes matches nested inside the scope", func() {
			// "Continue" text appears both inside #quiz (a span) and as a sibling button after it
			Expect(b.ByText("Continue")).To(b.HaveCount(2))
			Expect(b.ByText("Continue").NotWithin("#quiz")).To(b.HaveCount(1))
			Expect(b.GetProperty(b.ByText("Continue").NotWithin("#quiz"), "tagName")).To(Equal("BUTTON"))
		})

		It("composes with the document-order matchers to mean follows-in-flow-not-nested", func() {
			// the surviving match is the sibling button, which follows #quiz in document order
			Expect(b.ByText("Continue").NotWithin("#quiz")).To(b.BePrecededBy("#quiz"))
			// the nested span would (wrongly) also be "preceded by" #quiz on document order alone -
			// NotWithin is what removes it from consideration
			Expect(b.ByText("Continue").NotWithin("#quiz")).NotTo(b.BeFollowedBy("#quiz"))
		})
	})

	Describe("Nth / First / Last", func() {
		It("selects the first match", func() {
			Expect(b.GetInnerText(b.ByRole("listitem").Within("#fruits").First())).To(Equal("Apple"))
		})

		It("selects the nth match", func() {
			Expect(b.GetInnerText(b.ByRole("listitem").Within("#fruits").Nth(2))).To(Equal("Cherry"))
		})

		It("selects the last match", func() {
			Expect(b.GetInnerText(b.ByRole("listitem").Within("#fruits").Last())).To(Equal("Date"))
		})

		It("matches nothing for an out-of-range index", func() {
			Expect(b.ByRole("listitem").Nth(99)).NotTo(b.Exist())
			Expect(b.ByRole("listitem").Nth(99)).To(b.HaveCount(0))
		})

		It("composes with Within", func() {
			Expect(b.GetInnerText(b.ByRole("listitem").Within("#fruits").Last())).To(Equal("Date"))
		})
	})

	Describe("shadow-DOM piercing", func() {
		It("finds a role+name match inside an open shadow root", func() {
			Expect(b.ByRole("button").WithName("Shadow Action")).To(b.Exist())
		})

		It("flows through actions into the shadow root", func() {
			Eventually(b.ByRole("button").WithName("Shadow Action")).Should(b.BeVisible())
		})
	})

	Describe("ByPlaceholder / ByAltText / ByTitle / ByTestID", func() {
		It("matches an input by placeholder", func() {
			Expect(b.GetProperty(b.ByPlaceholder("Phone number"), "id")).To(Equal("phone"))
			Expect(b.GetProperty(b.ByPlaceholderContains("Phone"), "id")).To(Equal("phone"))
		})

		It("matches an element by alt text", func() {
			Expect(b.GetProperty(b.ByAltText("Company logo"), "id")).To(Equal("logo"))
			Expect(b.ByAltTextContains("logo")).To(b.Exist())
		})

		It("matches an element by title", func() {
			Expect(b.GetProperty(b.ByTitle("Tooltip help"), "id")).To(Equal("help"))
		})

		It("matches an element by test id", func() {
			Expect(b.GetInnerText(b.ByTestID("submit-btn"))).To(Equal("Go"))
		})

		It("honors a custom TestIDAttribute", func() {
			biloba.TestIDAttribute = "data-test"
			DeferCleanup(func() { biloba.TestIDAttribute = "data-testid" })
			b.Run(`document.querySelector('[data-testid=submit-btn]').setAttribute('data-test', 'custom')`)
			Expect(b.ByTestID("custom")).To(b.Exist())
		})
	})

	Describe("ContainingText / NotContainingText", func() {
		It("filters a role to elements whose visible text contains a string", func() {
			Expect(b.ByRole("listitem").ContainingText("Product 2")).To(b.HaveCount(1))
			Expect(b.GetInnerText(b.ByRole("listitem").ContainingText("Product 2"))).To(ContainSubstring("Product 2"))
		})

		It("filters out elements containing a string", func() {
			// of the three #products items, only "Product 2" has no Remove button
			Expect(b.ByRole("listitem").Within("#products").NotContainingText("Remove")).To(b.HaveCount(1))
		})
	})

	Describe("HavingAttribute / NotHavingAttribute", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/locator-attributes.html")
			Eventually("#plain").Should(b.Exist())
		})

		ids := func(locator biloba.Locator) []string {
			var out []string
			b.CurrentPropertyForEach(locator, "id", &out)
			return out
		}

		It("filters a role to elements whose attribute equals a value", func() {
			Expect(ids(b.ByRole("link").HavingAttribute("target", "_blank"))).To(Equal([]string{"external"}))
		})

		It("matches an empty value exactly", func() {
			Expect(ids(b.ByRole("link").HavingAttribute("target", ""))).To(Equal([]string{"empty-target"}))
		})

		It("filters by presence when no value is given, counting an empty value as present", func() {
			Expect(ids(b.ByRole("link").HavingAttribute("target"))).To(Equal([]string{"external", "internal", "empty-target"}))
		})

		It("matches nothing when no element qualifies", func() {
			Expect(b.ByRole("link").HavingAttribute("target", "_top")).NotTo(b.Exist())
			Expect(b.ByRole("link").HavingAttribute("download")).NotTo(b.Exist())
		})

		It("keeps elements that lack the attribute with NotHavingAttribute(name)", func() {
			Expect(ids(b.ByRole("link").NotHavingAttribute("target"))).To(Equal([]string{"plain"}))
		})

		It("keeps elements whose attribute is absent or different with NotHavingAttribute(name, value)", func() {
			Expect(ids(b.ByRole("link").NotHavingAttribute("target", "_blank"))).To(Equal([]string{"internal", "empty-target", "plain"}))
		})

		It("composes with other filters and flows through actions", func() {
			Expect(b.ByRole("link").HavingAttribute("rel", "noopener").WithName("External")).To(b.HaveCount(1))
			Expect(b.ByRole("link").HavingAttribute("target").NotHavingAttribute("target", "_self").NotHavingAttribute("rel")).To(b.HaveCount(1))
			Expect(b.GetProperty(b.ByRole("link").NotHavingAttribute("target"), "id")).To(Equal("plain"))
		})

		It("shows the filters in the locator's description", func() {
			Expect(b.ByRole("link").HavingAttribute("target", "_blank").NotHavingAttribute("rel").String()).To(Equal(`role=link attr(target="_blank") !attr(rel)`))
		})

		It("fails the test when given more than one value", func() {
			b.Immediate().Click(b.ByRole("link").HavingAttribute("target", "_blank", "_self"))
			ExpectFailures(ContainSubstring(`HavingAttribute takes at most one value, got 2`))
		})

		It("fails the test when given more than one value to NotHavingAttribute", func() {
			b.Immediate().Click(b.ByRole("link").NotHavingAttribute("target", "_blank", "_self"))
			ExpectFailures(ContainSubstring(`NotHavingAttribute takes at most one value, got 2`))
		})

		It("fails the test when given an empty name, rather than matching everything", func() {
			b.Immediate().Click(b.ByRole("link").HavingAttribute(""))
			ExpectFailures(ContainSubstring(`HavingAttribute requires an attribute name`))
			b.Immediate().Click(b.ByRole("link").NotHavingAttribute(""))
			ExpectFailures(ContainSubstring(`NotHavingAttribute requires an attribute name`))
		})

		It("is not changed by the caller mutating the slice it passed", func() {
			values := []string{"_blank"}
			having := b.ByRole("link").HavingAttribute("target", values...)
			notHaving := b.ByRole("link").NotHavingAttribute("target", values...)
			values[0] = "_self"
			Expect(ids(having)).To(Equal([]string{"external"}))
			Expect(ids(notHaving)).To(Equal([]string{"internal", "empty-target", "plain"}))
			Expect(having.String()).To(Equal(`role=link attr(target="_blank")`))
		})
	})

	Describe("Visible / NotVisible", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/locator-visibility.html")
			Eventually("#desktop-save").Should(b.Exist())
		})

		ids := func(locator biloba.Locator) []string {
			var out []string
			b.CurrentPropertyForEach(locator, "id", &out)
			return out
		}

		It("narrows a locator that matches hidden and shown elements to the shown one", func() {
			Expect(ids(b.ByCSS(".save"))).To(Equal([]string{"mobile-save", "desktop-save", "nested-save"}))
			Expect(ids(b.ByCSS(".save").Visible())).To(Equal([]string{"desktop-save"}))
			Expect(ids(b.ByText("Save").Visible())).To(Equal([]string{"desktop-save"}))
		})

		It("narrows to the hidden elements with NotVisible, including those inside a hidden ancestor", func() {
			Expect(ids(b.ByCSS(".save").NotVisible())).To(Equal([]string{"mobile-save", "nested-save"}))
		})

		It("agrees with BeVisible about what visible means", func() {
			for _, id := range []string{"mobile-save", "desktop-save", "nested-save", "other"} {
				visible, err := b.BeVisible().Match("#" + id)
				Expect(err).NotTo(HaveOccurred())
				expected := 0
				if visible {
					expected = 1
				}
				Expect(b.ByCSS("#" + id).Visible()).To(b.HaveCount(expected), id)
				Expect(b.ByCSS("#" + id).NotVisible()).To(b.HaveCount(1-expected), id)
			}
		})

		It("applies BeVisible's offset test: a zero-size element still in the layout is visible, and so is one that is not painted", func() {
			Expect("#zero-size").To(b.BeVisible())
			Expect("#see-through").To(b.BeVisible())
			Expect(ids(b.ByCSS(".odd").Visible())).To(Equal([]string{"zero-size", "see-through"}))
			Expect(b.ByCSS(".odd").NotVisible()).NotTo(b.Exist())
		})

		It("composes with Nth, First and Last, which choose among the elements that remain", func() {
			Expect(ids(b.ByCSS(".save").Visible().First())).To(Equal([]string{"desktop-save"}))
			Expect(ids(b.ByCSS(".save").First().Visible())).To(Equal([]string{"desktop-save"}))
			Expect(ids(b.ByCSS(".save").NotVisible().Nth(1))).To(Equal([]string{"nested-save"}))
			Expect(ids(b.ByCSS(".save").NotVisible().Last())).To(Equal([]string{"nested-save"}))
			Expect(b.ByCSS(".save").Visible().Nth(1)).NotTo(b.Exist())
		})

		It("flows through actions, so the shown element is the one acted on", func() {
			b.Click(b.ByCSS(".save").Visible())
			Expect("#desktop-save").To(b.HaveAttribute("data-clicked", "yes"))
		})

		It("shows the filters in the locator's description", func() {
			Expect(b.ByCSS(".save").Visible().String()).To(Equal("css=.save visible"))
			Expect(b.ByCSS(".save").NotVisible().String()).To(Equal("css=.save !visible"))
		})
	})

	Describe("Containing / NotContaining", func() {
		It("filters a role to elements that have a matching descendant", func() {
			Expect(b.ByRole("listitem").Containing(".del")).To(b.HaveCount(2))
		})

		It("accepts a sub-locator as the descendant matcher", func() {
			Expect(b.ByRole("listitem").Containing(b.ByRole("button").WithName("Remove"))).To(b.HaveCount(2))
		})

		It("filters out elements that have a matching descendant", func() {
			Expect(b.GetInnerText(b.ByRole("listitem").Within("#products").NotContaining(".del"))).To(ContainSubstring("Product 2"))
		})
	})

	Describe("And / Or", func() {
		It("intersects with another selector", func() {
			Expect(b.ByRole("button").And(".primary")).To(b.HaveCount(1))
			Expect(b.GetInnerText(b.ByRole("button").And(".primary"))).To(Equal("Primary Action"))
		})

		It("unions with another selector", func() {
			both := b.ByRole("button").WithName("Primary Action").Or(b.ByRole("button").WithName("Secondary Action"))
			Expect(both).To(b.HaveCount(2))
		})

		It("unions in document order regardless of operand order", func() {
			both := b.ByRole("button").WithName("Secondary Action").Or(b.ByRole("button").WithName("Primary Action"))
			Expect(b.GetInnerText(both.First())).To(Equal("Primary Action")) // primary precedes secondary in the DOM
		})
	})

	Describe("ByCSS", func() {
		It("takes a raw CSS selector into the locator algebra", func() {
			Expect(b.ByCSS("#fruits li")).To(b.HaveCount(4))
			Expect(b.GetInnerText(b.ByCSS("#fruits li").First())).To(Equal("Apple"))
			Expect(b.GetInnerText(b.ByCSS("#fruits li").Nth(1))).To(Equal("Banana"))
			Expect(b.GetInnerText(b.ByCSS("#fruits li").Last())).To(Equal("Date"))
		})

		It("composes with Within and the filters", func() {
			Expect(b.ByCSS("li").Within("#products")).To(b.HaveCount(3))
			Expect(b.GetInnerText(b.ByCSS("li").Within("#products").NotContaining(".del"))).To(ContainSubstring("Product 2"))
		})

		It("combines with semantic locators via And", func() {
			Expect(b.GetInnerText(b.ByRole("button").And(b.ByCSS(".primary")))).To(Equal("Primary Action"))
		})

		It("matches nothing for an out-of-range ordinal", func() {
			Expect(b.ByCSS("#fruits li").Nth(99)).NotTo(b.Exist())
		})
	})

	Describe("Level (heading level)", func() {
		It("matches a heading at a given level", func() {
			Expect(b.GetInnerText(b.ByRole("heading").Level(1))).To(Equal("Locators"))
			Expect(b.GetInnerText(b.ByRole("heading").Level(2))).To(Equal("Getting Started"))
			Expect(b.GetInnerText(b.ByRole("heading").Level(3))).To(Equal("Subsection"))
		})

		It("composes with a name filter", func() {
			Expect(b.ByRole("heading").Level(2).WithName("Getting Started")).To(b.Exist())
			Expect(b.ByRole("heading").Level(3).WithName("Getting Started")).NotTo(b.Exist())
		})
	})

	Describe("ARIA state filters", func() {
		It("filters by checked", func() {
			Expect(b.ByRole("checkbox").Checked()).To(b.HaveCount(1))
			Expect(b.GetProperty(b.ByRole("checkbox").Checked(), "id")).To(Equal("checked-box"))
		})

		It("filters by disabled", func() {
			Expect(b.GetProperty(b.ByRole("button").Disabled(), "id")).To(Equal("disabled-btn"))
		})

		It("filters by expanded", func() {
			Expect(b.GetProperty(b.ByRole("button").Expanded(), "id")).To(Equal("menu-btn"))
		})

		It("filters by pressed", func() {
			Expect(b.GetProperty(b.ByRole("button").Pressed(), "id")).To(Equal("toggle-btn"))
		})

		It("filters by selected", func() {
			Expect(b.GetProperty(b.ByRole("option").Selected(), "id")).To(Equal("opt-2"))
		})
	})
})
