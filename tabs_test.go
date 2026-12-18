package biloba_test

import (
	"strings"
	"sync/atomic"
	"time"

	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
)

var _ = Describe("Tabs", func() {
	Describe("creating new tabs", func() {
		Context("explicitly", func() {
			It("allows the user to create a new tab that is its own universe", func() {
				b.Navigate(fixtureServer + "/nav-a.html")
				Eventually(b.GetTitle).Should(Equal("Nav-A Testpage"))

				tab := b.NewTab().Navigate(fixtureServer + "/dom.html")
				Eventually(tab.GetTitle).Should(Equal("DOM Testpage"))
				Ω(b.GetTitle()).Should(Equal("Nav-A Testpage"))

				By("it correctly wires up logging and directs interactions to the correct tab")
				Eventually("#increment").Should(tab.Click())
				tab.Click("#increment")
				tab.Click("#increment")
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
				tab.Click("#increment")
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

		Context("when the tab that opened another closes", func() {
			It("closes the tab it opened too", func() {
				opener := b.NewTab().Navigate(fixtureServer + "/auto-open.html")
				Eventually(opener).Should(opener.HaveSpawnedTab().WithURL(ContainSubstring("dom.html")))
				popup := opener.AllSpawnedTabs().Find(opener.TabMatching().WithURL(ContainSubstring("dom.html")))
				Ω(popup).ShouldNot(BeNil())
				popupID := chromedp.FromContext(popup.Context).Target.TargetID

				Ω(opener.Close()).Should(Succeed())
				// ask Chrome, not AllTabs: a popup whose context ended reads as no match there even while
				// Chrome still has it open
				Eventually(func() []target.ID {
					targets, err := chromedp.Targets(b.Context)
					Ω(err).ShouldNot(HaveOccurred())
					ids := []target.ID{}
					for _, info := range targets {
						ids = append(ids, info.TargetID)
					}
					return ids
				}).ShouldNot(ContainElement(popupID))
			})
		})

		Context("when a spawned tab closes without Biloba closing it", func() {
			var popup *biloba.Biloba
			BeforeEach(func() {
				b.Navigate(fixtureServer + "/dom.html")
				Eventually("#hello").Should(b.Exist())
				b.Run(`window.popup = window.open("/dom.html?popup", "_blank"); null`)
				Eventually(b).Should(b.HaveSpawnedTab().WithURL(ContainSubstring("popup")))
				popup = b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("popup")))
				Eventually("#hello").Should(popup.Exist())
			})

			// its opener closes it, which is deterministic where the page closing itself is not
			closeThePopup := func() {
				GinkgoHelper()
				b.Run(`window.popup.close(); null`)
				Eventually(popup.TabClosedForTest).Should(BeTrue())
			}

			It("fails a command on it at once, naming the cause, and refuses a navigation", func() {
				closeThePopup()
				start := time.Now()
				popup.Run("1+1")
				Expect(time.Since(start)).To(BeNumerically("<", 2*time.Second), "well under the 30s backstop")
				ExpectFailures(ContainSubstring("tab_closed: this tab was closed, so Chrome could not evaluate JavaScript in the page"))
				popup.Navigate(fixtureServer + "/dom.html")
				ExpectFailures(ContainSubstring("tab_closed: this tab was closed, so Chrome could not navigate"))
			})

			It("interrupts a command already waiting on it when it closes", func() {
				// the popup's next command waits until something ends it, as one Chrome never answers does
				var wedgeNext atomic.Bool
				wedgeNext.Store(true)
				DeferCleanup(biloba.SetWedgedCDPForTest(func() bool { return wedgeNext.CompareAndSwap(true, false) }))
				done := make(chan struct{})
				go func() {
					defer GinkgoRecover()
					defer close(done)
					popup.Run("1+1")
				}()
				Eventually(wedgeNext.Load).Should(BeFalse(), "the popup's command is waiting")
				start := time.Now()
				closeThePopup()
				Eventually(done).WithTimeout(5 * time.Second).Should(BeClosed())
				Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second), "well under the 30s backstop")
				ExpectFailures(ContainSubstring("tab_closed: this tab was closed"))
			})

			It("leaves the next spec's downloads working: its closing reset them, and Prepare sets them again", func() {
				closeThePopup()
				b.Prepare() // as the next spec's would
				b.Navigate(fixtureServer + "/downloads.html")
				Eventually("#download").Should(b.Exist())
				b.Click("#download")
				Eventually(b.AllCompleteDownloads).Should(HaveLen(1))
			})

			It("closes quietly, and the spec's cleanups on it stay quiet too", func() {
				popup.SetWindowSize(900, 700)
				popup.StartScreencast(biloba.ScreencastOptions{})
				closeThePopup()
				Expect(popup.Close()).To(Succeed())
			})
		})

		Context("when a spawned tab closes while Biloba is setting it up", func() {
			It("leaves it out of the tabs, without waiting on it or retrying its setup", func() {
				b.Navigate(fixtureServer + "/dom.html")
				Eventually("#hello").Should(b.Exist())
				// the popup's setup lookup goes unanswered until something ends it
				var lookups atomic.Int32
				DeferCleanup(biloba.SetWedgedCDPWhenForTest(func(what string) bool {
					if what == "look up the tab's browser context" {
						lookups.Add(1)
						return true
					}
					return false
				}))
				b.Run(`window.popup = window.open("/dom.html?closing", "_blank"); null`)
				var popupID target.ID
				Eventually(func() target.ID {
					targets, err := chromedp.Targets(b.Context)
					Ω(err).ShouldNot(HaveOccurred())
					for _, info := range targets {
						if strings.Contains(info.URL, "closing") {
							popupID = info.TargetID
						}
					}
					return popupID
				}).ShouldNot(BeEmpty())

				done := make(chan biloba.Tabs, 1)
				go func() {
					defer GinkgoRecover()
					done <- b.AllSpawnedTabs()
				}()
				Eventually(lookups.Load).Should(BeNumerically(">", 0), "the registration got as far as setting the popup up")
				start := time.Now()
				_, err := chromedp.CallBrowser(b.Context, target.CloseTarget, target.CloseTargetParams{TargetID: popupID})
				Ω(err).ShouldNot(HaveOccurred())

				var tabs biloba.Tabs
				Eventually(done).WithTimeout(5 * time.Second).Should(Receive(&tabs))
				Ω(time.Since(start)).Should(BeNumerically("<", 5*time.Second), "well under the 30s backstop")
				Ω(tabs.Find(b.TabMatching().WithURL(ContainSubstring("closing")))).Should(BeNil(), "a tab gone before it was registered is skipped")
				Ω(lookups.Load()).Should(Equal(int32(1)), "a tab that closed is not retried")
			})
		})

		Context("when the watchdog gives up on an attach that got through", func() {
			It("closes the tab rather than leaving it open and unattached", func() {
				// this process's tabs, which open in the root's browser context
				targetIDs := func() []target.ID {
					targets, err := chromedp.Targets(b.Context)
					Ω(err).ShouldNot(HaveOccurred())
					ids := []target.ID{}
					for _, info := range targets {
						if info.Type == "page" && info.BrowserContextID == b.BrowserContextID() {
							ids = append(ids, info.TargetID)
						}
					}
					return ids
				}
				rootID := chromedp.FromContext(b.Context).Target.TargetID
				b.Navigate(fixtureServer + "/auto-open.html")
				Eventually(targetIDs).Should(HaveLen(2))
				var popupID target.ID
				for _, id := range targetIDs() {
					if id != rootID {
						popupID = id
					}
				}

				// The attempt attaches the popup and then outlives the watchdog, so the cleanup only
				// sees the attach if it waits for the attempt.
				restore := biloba.SetTabAttachProbeForTest(200*time.Millisecond, func() { time.Sleep(600 * time.Millisecond) })
				tabs := b.AllTabs()
				restore()
				Ω(tabs).Should(HaveLen(1), "the popup's attach was given up on")

				Eventually(targetIDs).ShouldNot(ContainElement(popupID), "the attach got through, so giving up on it closes the popup")
			})
		})

		Context("when javacript opens a new tab", func() {
			It("can find the tab and latch onto it", func() {
				b.Navigate(fixtureServer + "/auto-open.html")
				Eventually(b).Should(b.HaveSpawnedTab().WithURL(ContainSubstring("dom.html")))
				tab := b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("dom.html")))
				Eventually("#increment").Should(tab.Click())
				tab.Click("#increment")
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
			Ω(b.AllTabs()).Should(ConsistOf(
				HaveField("GetTitle()", "Nav-A Testpage"),
				HaveField("GetTitle()", "DOM Testpage"),
				HaveField("GetTitle()", "XPath Testpage"),
			))
		})

		It("any tab, in fact, can return all tabs", func() {
			tab := b.AllTabs().Find(b.TabMatching().WithTitle("DOM Testpage"))
			Ω(tab.AllTabs()).Should(ConsistOf(
				HaveField("GetTitle()", "Nav-A Testpage"),
				HaveField("GetTitle()", "DOM Testpage"),
				HaveField("GetTitle()", "XPath Testpage"),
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
			b.Click("#to-b-new")
			Eventually(b).Should(b.HaveSpawnedTab().WithTitle("Nav-B Testpage"))
		})

		It("groups spawned tabs appropriately", func() {
			tab := b.NewTab()
			Ω(tab.AllSpawnedTabs()).Should(BeEmpty())

			tab.Navigate(fixtureServer + "/auto-open.html")
			Eventually(tab).Should(tab.HaveSpawnedTab().WithTitle("DOM Testpage"))
			Ω(tab.AllSpawnedTabs()).Should(HaveLen(1))
			spawnedTab := tab.AllSpawnedTabs().Find(tab.TabMatching().WithDOMElement("#hello"))
			Ω(spawnedTab.GetTitle()).Should(Equal("DOM Testpage"))

			By("this is currently a bit weird, but spawned tabs consider everything in the browser context to be their spawned tabs")
			Ω(spawnedTab.AllSpawnedTabs()).Should(HaveLen(1))
			Ω(spawnedTab).Should(spawnedTab.HaveSpawnedTab().WithTitle("AutoOpen Testpage"))
			Ω(spawnedTab.AllSpawnedTabs().Find(spawnedTab.TabMatching().WithTitle("AutoOpen Testpage"))).Should(Equal(tab))

			By("the root tab doens't have any of these spawned tabs")
			Ω(b.AllSpawnedTabs()).Should(BeEmpty())
			Ω(b).ShouldNot(b.HaveSpawnedTab().WithTitle("DOM Testpage"))
			Ω(b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement("#hello"))).Should(BeNil())

			By("and when we open a tab from the root tab - it dosn't get attached to the other tabs")
			b.Click("#to-b-new")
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
			Ω(tab.GetTitle()).Should(Equal("DOM Testpage"))

			tab = b.AllTabs().Find(b.TabMatching().WithDOMElement(b.XPath().WithID("aquarium")))
			Ω(tab.GetTitle()).Should(Equal("XPath Testpage"))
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

	Describe("a WithDOMElement selector that can never work", func() {
		refusal := SatisfyAll(
			ContainSubstring("Told to stop trying"),
			ContainSubstring("::before is a pseudo-element, which only the computed-style methods can read"),
		)
		snapshotRefusal := SatisfyAll(
			ContainSubstring("TabQuery.WithDOMElement was given a selector that can never work"),
			ContainSubstring("::before is a pseudo-element, which only the computed-style methods can read"),
		)
		pseudo := func() biloba.Locator { return b.ByCSS("#hello").PseudoElement("::before") }

		BeforeEach(func() {
			b.Navigate(fixtureServer + "/dom.html")
			Eventually("#hello").Should(b.Exist())
		})

		It("fails the assertion at once in either direction, with no spawned tabs to ask", func() {
			Ω(b.AllSpawnedTabs()).Should(BeEmpty())
			start := time.Now()
			NewWithT(gt).Eventually(b, 10*time.Second).Should(b.HaveSpawnedTab().WithDOMElement(pseudo()))
			ExpectFailures(refusal)
			NewWithT(gt).Eventually(b, 10*time.Second).ShouldNot(b.HaveSpawnedTab().WithDOMElement(pseudo()))
			ExpectFailures(refusal)
			NewWithT(gt).Eventually(b, 10*time.Second).ShouldNot(b.HaveSpawnedTab().WithDOMElement(b.ByCSS("[")))
			ExpectFailures(SatisfyAll(ContainSubstring("Told to stop trying"), ContainSubstring("is not a valid selector")))
			Ω(time.Since(start)).Should(BeNumerically("<", 3*time.Second))
		})

		It("fails HaveTab at once in either direction, rather than failing inside the match", func() {
			start := time.Now()
			NewWithT(gt).Eventually(b, 10*time.Second).Should(b.HaveTab().WithDOMElement(pseudo()))
			ExpectFailures(refusal)
			NewWithT(gt).Eventually(b, 10*time.Second).ShouldNot(b.HaveTab().WithDOMElement(pseudo()))
			ExpectFailures(refusal)
			Ω(time.Since(start)).Should(BeNumerically("<", 3*time.Second))
		})

		It("fails the spec in the snapshot methods instead of matching nothing", func() {
			Ω(b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement(pseudo()))).Should(BeNil())
			ExpectFailures(snapshotRefusal)
			Ω(b.AllSpawnedTabs().Filter(b.TabMatching().WithDOMElement(pseudo()))).Should(BeEmpty())
			ExpectFailures(snapshotRefusal)
			Ω(b.AllTabs().Find(b.TabMatching().WithDOMElement(pseudo()))).Should(BeNil())
			ExpectFailures(snapshotRefusal)
			Ω(b.AllTabs().Filter(b.TabMatching().WithDOMElement(b.ByCSS("[")))).Should(BeEmpty())
			ExpectFailures(SatisfyAll(ContainSubstring("TabQuery.WithDOMElement was given a selector that can never work"), ContainSubstring("is not a valid selector")))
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
			Eventually(b.GetTitle).Should(Equal("Nav-A Testpage"))
			Ω(b.AllTabs()).Should(ConsistOf(HaveField("GetTitle()", "Nav-A Testpage")))

			b.Click("#to-b-new")
			Eventually(b).Should(b.HaveSpawnedTab().WithTitle("Nav-B Testpage"))
			g2 := b.AllTabs().Find(b.TabMatching().WithTitle("Nav-B Testpage"))
			Ω(g2).Should(Equal(b.AllSpawnedTabs().Find(b.TabMatching().WithURL(ContainSubstring("/nav-b.html")))))
			Ω(g2).Should(Equal(b.AllSpawnedTabs().Find(b.TabMatching().WithDOMElement("#to-a"))))

			g3 := b.NewTab().Navigate(fixtureServer + "/dom.html")
			Eventually(g3.GetTitle).Should(Equal("DOM Testpage"))

			Ω(b.GetTitle()).Should(Equal("Nav-A Testpage"))
			Ω(g2.GetTitle()).Should(Equal("Nav-B Testpage"))
			Ω(g3.GetTitle()).Should(Equal("DOM Testpage"))
			Ω(b.AllTabs()).Should(ConsistOf(
				HaveField("GetTitle()", "Nav-A Testpage"),
				HaveField("GetTitle()", "DOM Testpage"),
				HaveField("GetTitle()", "Nav-B Testpage"),
			))

			Ω(g2.Close()).Should(Succeed())
			Ω(g3.Close()).Should(Succeed())
			Eventually(b.AllTabs).Should(ConsistOf(HaveField("GetTitle()", "Nav-A Testpage")))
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
