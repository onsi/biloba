package biloba_test

import (
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
)

// tabTitles captures the window title of every tab via the GetTitle capture matcher, polling each tab
// until its title is readable.  It replaces the removed Biloba.Title() accessor in ConsistOf assertions.
func tabTitles(tabs biloba.Tabs) []string {
	GinkgoHelper()
	titles := []string{}
	for _, tab := range tabs {
		var t string
		Eventually(tab).Should(tab.GetTitle(&t))
		titles = append(titles, t)
	}
	return titles
}

var _ = Describe("Tabs", func() {
	Describe("creating new tabs", func() {
		Context("explicitly", func() {
			It("allows the user to create a new tab that is its own universe", func() {
				b.Navigate(fixtureServer + "/nav-a.html")
				Eventually(b).Should(b.HaveTitle("Nav-A Testpage"))

				tab := b.NewTab().Navigate(fixtureServer + "/dom.html")
				Eventually(tab).Should(tab.HaveTitle("DOM Testpage"))
				Eventually(b).Should(b.HaveTitle("Nav-A Testpage"))

				By("it correctly wires up logging and directs interactions to the correct tab")
				Eventually("#increment").Should(tab.Click())
				Eventually("#increment").Should(tab.Click())
				Eventually("#increment").Should(tab.Click())
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("1"))
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("2"))
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("3"))
			})

			It("the new tab has a different BrowserContextID than the original tab", func() {
				tab := b.NewTab()
				Ω(b.BrowserContextID()).ShouldNot(Equal(tab.BrowserContextID()))
			})
		})

		Context("when a user-interaction opens a new tab (href target=_blank)", func() {
			It("can find the tab and latch onto it", func() {
				b.Navigate(fixtureServer + "/nav-a.html")
				Eventually(b.XPath().WithTextContains("Go to DOM (new tab)")).Should(b.Click())

				Eventually(b).Should(b.HaveSpawnedTab().WithURL(ContainSubstring("dom.html")))
				tab := b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("dom.html")))
				Eventually("#increment").Should(tab.Click())
				Eventually("#increment").Should(tab.Click())
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("1"))
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("2"))
			})

			It("should have the same BrowserContextID as the spawning tab", func() {
				b.Navigate(fixtureServer + "/nav-a.html")
				Eventually(b.XPath().WithTextContains("Go to DOM (new tab)")).Should(b.Click())
				time.Sleep(time.Millisecond * 200)
				Eventually(b).Should(b.HaveSpawnedTab().WithURL(ContainSubstring("dom.html")))
				tab := b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("dom.html")))

				Ω(b.BrowserContextID()).Should(Equal(tab.BrowserContextID()))
			})
		})

		Context("when javacript opens a new tab", func() {
			It("can find the tab and latch onto it", func() {
				b.Navigate(fixtureServer + "/auto-open.html")
				Eventually(b).Should(b.HaveSpawnedTab().WithURL(ContainSubstring("dom.html")))
				tab := b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("dom.html")))
				Eventually("#increment").Should(tab.Click())
				Eventually("#increment").Should(tab.Click())
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("1"))
				Eventually(gt.buffer).Should(gbytes.Say("increment to"))
				Eventually(gt.buffer).Should(gbytes.Say("2"))
			})
		})

		It("wires up events correctly for new tabs", func() {
			b.Run("console.log('this is the main tab')")
			Eventually(gt.buffer).Should(gbytes.Say("this is the main tab"))

			g2 := b.NewTab()
			g2.Run("console.log('this is the new tab')")
			Eventually(gt.buffer).Should(gbytes.Say("this is the new tab"))
		})
	})

	Describe("looking for tabs", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/nav-a.html")
			b.NewTab().Navigate(fixtureServer + "/dom.html")
			b.NewTab().Navigate(fixtureServer + "/xpath.html")
			Eventually(b.AllTabs).Should(HaveLen(3))
		})

		It("can return all tabs", func() {
			Ω(tabTitles(b.AllTabs())).Should(ConsistOf(
				"Nav-A Testpage",
				"DOM Testpage",
				"XPath Testpage",
			))
		})

		It("any tab, in fact, can return all tabs", func() {
			tab := b.AllTabs().Find(b.TabMatching().WithTitle("DOM Testpage"))
			Ω(tabTitles(tab.AllTabs())).Should(ConsistOf(
				"Nav-A Testpage",
				"DOM Testpage",
				"XPath Testpage",
			))
		})

		It("returns nil when the tab can't be found", func() {
			Ω(b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement("#non-existing"))).Should(BeNil())
			Ω(b.AllSpawnedTabs().Find(b.TabMatching().WithTitle("non-existing"))).Should(BeNil())
			Ω(b.AllSpawnedTabs().Find(b.TabMatching().WithURL("non-existing.html"))).Should(BeNil())
			Ω(b.AllTabs().Find(b.TabMatching().WithDOMElement("#non-existing"))).Should(BeNil())
			Ω(b.AllTabs().Find(b.TabMatching().WithTitle("non-existing"))).Should(BeNil())
			Ω(b.AllTabs().Find(b.TabMatching().WithURL("non-existing.html"))).Should(BeNil())
		})

		It("does not include non-spawned tabs in spawned tabs", func() {
			Ω(b.AllSpawnedTabs()).Should(BeEmpty())
			Eventually("#to-b-new").Should(b.Click())
			Eventually(b).Should(b.HaveSpawnedTab().WithTitle("Nav-B Testpage"))
		})

		It("groups spawned tabs appropriately", func() {
			tab := b.NewTab()
			Ω(tab.AllSpawnedTabs()).Should(BeEmpty())

			tab.Navigate(fixtureServer + "/auto-open.html")
			Eventually(tab).Should(tab.HaveSpawnedTab().WithTitle("DOM Testpage"))
			Ω(tab.AllSpawnedTabs()).Should(HaveLen(1))
			spawnedTab := tab.AllSpawnedTabs().Find(tab.TabMatching().WithDOMElement("#hello"))
			Eventually(spawnedTab).Should(spawnedTab.HaveTitle("DOM Testpage"))

			By("this is currently a bit weird, but spawned tabs consider everything in the browser context to be their spawned tabs")
			Ω(spawnedTab.AllSpawnedTabs()).Should(HaveLen(1))
			Ω(spawnedTab).Should(spawnedTab.HaveSpawnedTab().WithTitle("AutoOpen Testpage"))
			Ω(spawnedTab.AllSpawnedTabs().Find(spawnedTab.TabMatching().WithTitle("AutoOpen Testpage"))).Should(Equal(tab))

			By("the root tab doens't have any of these spawned tabs")
			Ω(b.AllSpawnedTabs()).Should(BeEmpty())
			Ω(b).ShouldNot(b.HaveSpawnedTab().WithTitle("DOM Testpage"))
			Ω(b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement("#hello"))).Should(BeNil())

			By("and when we open a tab from the root tab - it dosn't get attached to the other tabs")
			Eventually("#to-b-new").Should(b.Click())
			Eventually(b).Should(b.HaveSpawnedTab().WithTitle("Nav-B Testpage"))
			Ω(tab).ShouldNot(tab.HaveSpawnedTab().WithTitle("Nav-B Testpage"))
			Ω(tab.AllSpawnedTabs().Find(tab.TabMatching().WithTitle("Nav-B Testpage"))).Should(BeNil())
		})

		It("can find tabs by title", func() {
			tab := b.AllTabs().Find(b.TabMatching().WithTitle("Nav-A Testpage"))
			Eventually("#to-b").Should(tab.Exist())

			tab = b.AllTabs().Find(b.TabMatching().WithTitle(ContainSubstring("DOM")))
			Eventually("#increment").Should(tab.Exist())
		})

		It("can find tabs by URL", func() {
			tab := b.AllTabs().Find(b.TabMatching().WithURL(HaveSuffix("xpath.html")))
			Eventually("#aquarium").Should(tab.Exist())

			tab = b.AllTabs().Find(b.TabMatching().WithURL(fixtureServer + "/dom.html"))
			Eventually("#increment").Should(tab.Exist())
		})

		It("can find tabs by DOM element", func() {
			tab := b.AllTabs().Find(b.TabMatching().WithDOMElement("#increment"))
			Eventually(tab).Should(tab.HaveTitle("DOM Testpage"))

			tab = b.AllTabs().Find(b.TabMatching().WithDOMElement(b.XPath().WithID("aquarium")))
			Eventually(tab).Should(tab.HaveTitle("XPath Testpage"))
		})

		It("can match by title, URL, and DOM element", func() {
			Ω(b).Should(b.HaveTab().WithTitle("Nav-A Testpage"))
			Ω(b).ShouldNot(b.HaveTab().WithTitle("Nav-B Testpage"))

			Ω(b).Should(b.HaveTab().WithURL(fixtureServer + "/dom.html"))
			Ω(b).ShouldNot(b.HaveTab().WithURL(HaveSuffix(".htm")))

			Ω(b).Should(b.HaveTab().WithDOMElement(b.XPath().WithID("increment")))
			Ω(b).Should(b.HaveTab().WithDOMElement("#aquarium"))
			Ω(b).ShouldNot(b.HaveTab().WithDOMElement("#non-existing"))
		})
	})

	Describe("closing tabs", func() {
		It("closes non-root tabs", func() {
			b.Navigate(fixtureServer + "/nav-a.html")
			tab := b.NewTab().Navigate(fixtureServer + "/dom.html")

			Ω(b).Should(b.HaveTab().WithTitle("DOM Testpage"))
			Ω(b.AllTabs()).Should(HaveLen(2))
			Ω(tab.Close()).Should(Succeed())

			Eventually(b.AllTabs).Should(HaveLen(1))
			Ω(b).ShouldNot(b.HaveTab().WithTitle("DOM Testpage"))
		})

		It("fails when attempting to close the root tab", func() {
			Ω(b.Close()).Should(MatchError("invalid attempt to close the root tab"))
		})
	})

	Describe("a tab flow with stuff going on", Ordered, func() {
		It("can spawn new tabs, etc.", func() {
			b.Navigate(fixtureServer + "/nav-a.html")
			Eventually(b).Should(b.HaveTitle("Nav-A Testpage"))
			Ω(tabTitles(b.AllTabs())).Should(ConsistOf("Nav-A Testpage"))

			Eventually("#to-b-new").Should(b.Click())
			Eventually(b).Should(b.HaveSpawnedTab().WithTitle("Nav-B Testpage"))
			g2 := b.AllTabs().Find(b.TabMatching().WithTitle("Nav-B Testpage"))
			Ω(g2).Should(Equal(b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("/nav-b.html")))))
			Ω(g2).Should(Equal(b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement("#to-a"))))

			g3 := b.NewTab().Navigate(fixtureServer + "/dom.html")
			Eventually(g3).Should(g3.HaveTitle("DOM Testpage"))

			Eventually(b).Should(b.HaveTitle("Nav-A Testpage"))
			Eventually(g2).Should(g2.HaveTitle("Nav-B Testpage"))
			Eventually(g3).Should(g3.HaveTitle("DOM Testpage"))
			Ω(tabTitles(b.AllTabs())).Should(ConsistOf(
				"Nav-A Testpage",
				"DOM Testpage",
				"Nav-B Testpage",
			))

			Ω(g2.Close()).Should(Succeed())
			Ω(g3.Close()).Should(Succeed())
			Eventually(b.AllTabs).Should(HaveLen(1))
			Ω(tabTitles(b.AllTabs())).Should(ConsistOf("Nav-A Testpage"))
			Ω(b).ShouldNot(b.HaveTab().WithTitle("DOM Testpage"))
			Ω(b).ShouldNot(b.HaveTab().WithTitle("Nav-B Testpage"))
			Ω(b).Should(b.HaveTab().WithTitle("Nav-A Testpage"))

			Ω(b.Close()).Should(MatchError("invalid attempt to close the root tab"))
		})

		It("cleans up tabs between tests", func() {
			Ω(b.AllTabs()).Should(ConsistOf(b))
		})
	})
})
