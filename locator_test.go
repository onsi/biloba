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
			Eventually(b.ByRole("button").WithName("Save")).Should(b.HaveInnerText("Save"))
		})

		It("matches a heading by name", func() {
			Expect(b.ByRole("heading").WithName("Getting Started")).To(b.BeVisible())
		})

		It("matches an implicit link role", func() {
			Eventually(b.ByRole("link").WithName("Documentation")).Should(b.HaveProperty("tagName", "A"))
		})

		It("uses aria-label as the accessible name", func() {
			Expect(b.ByRole("button").WithName("Close dialog")).To(b.Exist())
		})

		It("matches by accessible name substring", func() {
			Expect(b.ByRole("heading").WithNameContains("Getting")).To(b.Exist())
		})

		It("matches all elements of a role when no name is given", func() {
			Expect(b.ByRole("button")).To(b.HaveCount(14))
		})

		It("flows through actions (Click)", func() {
			Eventually(b.ByRole("button").WithName("Save")).Should(b.Click())
			Eventually("#clicked").Should(b.HaveInnerText("Save"))
		})

		It("flows through realistic mode", func() {
			Eventually(b.ByRole("button").WithName("Save")).Should(b.Realistic().Click())
			Eventually("#clicked").Should(b.HaveInnerText("Save"))
		})
	})

	Describe("ByText", func() {
		It("matches the smallest element with exact visible text", func() {
			Eventually(b.ByText("Save")).Should(b.HaveProperty("tagName", "BUTTON"))
		})

		It("matches by substring", func() {
			Expect(b.ByTextContains("Welcome back")).To(b.Exist())
		})
	})

	Describe("ByLabel", func() {
		It("matches a form control by its <label for=...>", func() {
			Eventually(b.ByLabel("Email")).Should(b.SetValue("jane@example.com"))
			Expect(b.ByLabel("Email")).To(b.HaveValue("jane@example.com"))
		})

		It("matches a form control by its wrapping <label>", func() {
			Eventually(b.ByLabel("Password")).Should(b.HaveProperty("id", "pw"))
		})

		It("matches a form control by aria-label", func() {
			Eventually(b.ByLabel("Site search")).Should(b.HaveProperty("id", "search"))
		})

		It("matches a form control by its placeholder", func() {
			Eventually(b.ByLabel("Phone number")).Should(b.HaveProperty("id", "phone"))
		})
	})

	Describe("Within", func() {
		It("restricts matches to descendants of the scope element", func() {
			Expect(b.ByRole("button").WithName("Delete")).To(b.HaveCount(2))
			Expect(b.ByRole("button").WithName("Delete").Within("#dialog-a")).To(b.HaveCount(1))
			Eventually(b.ByRole("button").WithName("Delete").Within("#dialog-b")).Should(b.Click())
		})

		It("accepts a CSS scope and finds the right element", func() {
			Eventually(b.ByText("Delete").Within("#dialog-a")).Should(b.HaveProperty("tagName", "BUTTON"))
		})

		It("matches nothing when the scope is not found", func() {
			Expect(b.ByRole("button").WithName("Delete").Within("#nope")).To(b.HaveCount(0))
			Expect(b.ByRole("button").WithName("Delete").Within("#nope")).NotTo(b.Exist())
		})
	})

	Describe("Nth / First / Last", func() {
		It("selects the first match", func() {
			Eventually(b.ByRole("listitem").Within("#fruits").First()).Should(b.HaveInnerText("Apple"))
		})

		It("selects the nth match", func() {
			Eventually(b.ByRole("listitem").Within("#fruits").Nth(2)).Should(b.HaveInnerText("Cherry"))
		})

		It("selects the last match", func() {
			Eventually(b.ByRole("listitem").Within("#fruits").Last()).Should(b.HaveInnerText("Date"))
		})

		It("matches nothing for an out-of-range index", func() {
			Expect(b.ByRole("listitem").Nth(99)).NotTo(b.Exist())
			Expect(b.ByRole("listitem").Nth(99)).To(b.HaveCount(0))
		})

		It("composes with Within", func() {
			Eventually(b.ByRole("listitem").Within("#fruits").Last()).Should(b.HaveInnerText("Date"))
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
			Eventually(b.ByPlaceholder("Phone number")).Should(b.HaveProperty("id", "phone"))
			Eventually(b.ByPlaceholderContains("Phone")).Should(b.HaveProperty("id", "phone"))
		})

		It("matches an element by alt text", func() {
			Eventually(b.ByAltText("Company logo")).Should(b.HaveProperty("id", "logo"))
			Expect(b.ByAltTextContains("logo")).To(b.Exist())
		})

		It("matches an element by title", func() {
			Eventually(b.ByTitle("Tooltip help")).Should(b.HaveProperty("id", "help"))
		})

		It("matches an element by test id", func() {
			Eventually(b.ByTestID("submit-btn")).Should(b.HaveInnerText("Go"))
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
			Eventually(b.ByRole("listitem").ContainingText("Product 2")).Should(b.HaveInnerText(ContainSubstring("Product 2")))
		})

		It("filters out elements containing a string", func() {
			// of the three #products items, only "Product 2" has no Remove button
			Expect(b.ByRole("listitem").Within("#products").NotContainingText("Remove")).To(b.HaveCount(1))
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
			Eventually(b.ByRole("listitem").Within("#products").NotContaining(".del")).Should(b.HaveInnerText(ContainSubstring("Product 2")))
		})
	})

	Describe("And / Or", func() {
		It("intersects with another selector", func() {
			Expect(b.ByRole("button").And(".primary")).To(b.HaveCount(1))
			Eventually(b.ByRole("button").And(".primary")).Should(b.HaveInnerText("Primary Action"))
		})

		It("unions with another selector", func() {
			both := b.ByRole("button").WithName("Primary Action").Or(b.ByRole("button").WithName("Secondary Action"))
			Expect(both).To(b.HaveCount(2))
		})

		It("unions in document order regardless of operand order", func() {
			both := b.ByRole("button").WithName("Secondary Action").Or(b.ByRole("button").WithName("Primary Action"))
			Eventually(both.First()).Should(b.HaveInnerText("Primary Action")) // primary precedes secondary in the DOM
		})
	})

	Describe("Level (heading level)", func() {
		It("matches a heading at a given level", func() {
			Eventually(b.ByRole("heading").Level(1)).Should(b.HaveInnerText("Locators"))
			Eventually(b.ByRole("heading").Level(2)).Should(b.HaveInnerText("Getting Started"))
			Eventually(b.ByRole("heading").Level(3)).Should(b.HaveInnerText("Subsection"))
		})

		It("composes with a name filter", func() {
			Expect(b.ByRole("heading").Level(2).WithName("Getting Started")).To(b.Exist())
			Expect(b.ByRole("heading").Level(3).WithName("Getting Started")).NotTo(b.Exist())
		})
	})

	Describe("ARIA state filters", func() {
		It("filters by checked", func() {
			Expect(b.ByRole("checkbox").Checked()).To(b.HaveCount(1))
			Eventually(b.ByRole("checkbox").Checked()).Should(b.HaveProperty("id", "checked-box"))
		})

		It("filters by disabled", func() {
			Eventually(b.ByRole("button").Disabled()).Should(b.HaveProperty("id", "disabled-btn"))
		})

		It("filters by expanded", func() {
			Eventually(b.ByRole("button").Expanded()).Should(b.HaveProperty("id", "menu-btn"))
		})

		It("filters by pressed", func() {
			Eventually(b.ByRole("button").Pressed()).Should(b.HaveProperty("id", "toggle-btn"))
		})

		It("filters by selected", func() {
			Eventually(b.ByRole("option").Selected()).Should(b.HaveProperty("id", "opt-2"))
		})
	})
})
