package biloba_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
)

var _ = Describe("Screenshots", func() {
	Describe("it can take screenshots", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/screenshots.html")
			Eventually(`body`).Should(b.Exist())
		})

		It("can take screenshots", func() {
			b.SetWindowSize(50, 40)
			data := b.CaptureScreenshot()
			img, _, err := image.Decode(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())

			Ω(img.Bounds().Max.X).Should(Equal(50))
			Ω(img.Bounds().Max.Y).Should(Equal(40))
			Ω(img.At(10, 5)).Should(Equal(color.RGBA{0, 0, 255, 255}))
		})
	})

	Describe("CaptureScreenshotToFile", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/screenshots.html")
			Eventually(`body`).Should(b.Exist())
		})

		It("writes a valid PNG file and returns its absolute path", func() {
			dir := GinkgoT().TempDir()
			path := filepath.Join(dir, "shot.png")
			returned := b.CaptureScreenshotToFile(path)

			Ω(returned).Should(Equal(path))

			raw, err := os.ReadFile(returned)
			Ω(err).ShouldNot(HaveOccurred())
			img, _, err := image.Decode(bytes.NewBuffer(raw))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(img.Bounds().Dx()).Should(BeNumerically(">", 0))
		})

		It("creates missing intermediate directories", func() {
			dir := GinkgoT().TempDir()
			path := filepath.Join(dir, "nested", "dir", "shot.png")
			returned := b.CaptureScreenshotToFile(path)

			Ω(returned).Should(Equal(path))
			Ω(returned).Should(BeAnExistingFile())
		})

		It("prints the path to test output", func() {
			dir := GinkgoT().TempDir()
			path := filepath.Join(dir, "shot.png")
			b.CaptureScreenshotToFile(path)

			Ω(gt.buffer).Should(gbytes.Say("Screenshot written to:"))
			Ω(gt.buffer).Should(gbytes.Say(regexp.QuoteMeta(path)))
		})
	})

	Describe("CaptureScreenshotOf", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/element_screenshots.html")
			Eventually("#box").Should(b.Exist())
		})

		It("returns PNG bytes clipped to the element's bounding box", func() {
			data := b.CaptureScreenshotOf("#box")
			Ω(data).ShouldNot(BeEmpty())

			cfg, _, err := image.DecodeConfig(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())

			// #box is 120x80; assert the capture is clipped to roughly that (allowing for
			// device-pixel scaling), and is nowhere near the 800x600 viewport.
			Ω(cfg.Width).Should(BeNumerically("~", 120, 40))
			Ω(cfg.Height).Should(BeNumerically("~", 80, 40))
			Ω(cfg.Width).Should(BeNumerically("<", 400))

			// the element is solid green; sample a pixel to confirm we captured the element.
			img, _, err := image.Decode(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())
			r, g, bl, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
			Ω(g >> 8).Should(BeNumerically(">", 200))
			Ω(r >> 8).Should(BeNumerically("<", 60))
			Ω(bl >> 8).Should(BeNumerically("<", 60))
		})

		It("captures an element below the fold without scrolling", func() {
			data := b.CaptureScreenshotOf("#below-the-fold")
			Ω(data).ShouldNot(BeEmpty())

			cfg, _, err := image.DecodeConfig(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(cfg.Width).Should(BeNumerically("~", 64, 40))
			Ω(cfg.Height).Should(BeNumerically("~", 48, 40))

			img, _, err := image.Decode(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())
			r, g, bl, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
			Ω(r >> 8).Should(BeNumerically(">", 200))
			Ω(g >> 8).Should(BeNumerically("<", 60))
			Ω(bl >> 8).Should(BeNumerically("<", 60))
		})

		It("rounds a fractional box outward, so the capture holds every pixel the element touches", func() {
			b.Run(`const d = document.createElement("div"); d.id = "fractional"; d.style.cssText = "position:absolute;left:10.5px;top:20.25px;width:100.5px;height:50.5px;background:#f00"; document.body.appendChild(d)`)
			cfg, _, err := image.DecodeConfig(bytes.NewBuffer(b.CaptureScreenshotOf("#fractional")))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(cfg.Width).Should(Equal(101))
			Ω(cfg.Height).Should(Equal(51))
		})

		It("fails the spec when no element matches", func() {
			b.CaptureScreenshotOf("#does-not-exist")
			ExpectFailures(ContainSubstring("Failed to capture screenshot of element"))
		})
	})

	Describe("Frozen", func() {
		// centerOf decodes a capture and reports the colour at the centre of the given CSS-pixel box.
		centerOf := func(data []byte, x, y float64) color.Color {
			GinkgoHelper()
			img, _, err := image.Decode(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())
			return img.At(int(x), int(y))
		}
		green, red, blue := color.RGBA{0, 0xaa, 0, 0xff}, color.RGBA{0xaa, 0, 0, 0xff}, color.RGBA{0, 0, 0xaa, 0xff}

		BeforeEach(func() {
			b.Navigate(fixtureServer + "/visual_scroll_driven.html")
			Eventually("#scrolled").Should(b.Exist())
			b.SetWindowSize(400, 300)
			b.Run(`window.scrollTo(0, 1500)`)
		})

		It("leaves animations running without the option", func() {
			Ω(centerOf(b.CaptureScreenshotOf("#timed"), 40, 40)).Should(Equal(red))
			Ω(centerOf(b.CaptureScreenshotOf("#scrolled"), 40, 40)).Should(Equal(blue))
		})

		It("turns off time-based CSS animations for the capture, and only for the capture", func() {
			Ω(centerOf(b.CaptureScreenshotOf("#timed", b.Frozen()), 40, 40)).Should(Equal(green))
			Ω(b.CaptureScreenshot(b.Frozen())).ShouldNot(BeEmpty())
			Ω(b.HasElement("#_biloba-freeze")).Should(BeFalse())
			Ω(b.HasElement("[data-biloba-scroll-driven]")).Should(BeFalse())
			Ω(centerOf(b.CaptureScreenshotOf("#timed"), 40, 40)).Should(Equal(red))
		})

		It("leaves animations on a scroll timeline running", func() {
			Ω(centerOf(b.CaptureScreenshotOf("#scrolled", b.Frozen()), 40, 40)).Should(Equal(blue))
		})

		It("works with the to-file and imgcat variants", func() {
			dir := GinkgoT().TempDir()
			path := b.CaptureScreenshotOfToFile("#timed", filepath.Join(dir, "timed.png"), b.Frozen())
			data, err := os.ReadFile(path)
			Ω(err).ShouldNot(HaveOccurred())
			Ω(centerOf(data, 40, 40)).Should(Equal(green))
			Ω(b.CaptureImgcatScreenshot(b.Frozen())).ShouldNot(BeEmpty())
		})
	})

	Describe("capturing only the viewport", func() {
		decode := func(data []byte) image.Image {
			GinkgoHelper()
			img, _, err := image.Decode(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())
			return img
		}
		red, green := color.RGBA{0xff, 0, 0, 0xff}, color.RGBA{0, 0xff, 0, 0xff}

		BeforeEach(func() {
			b.SetWindowSize(300, 250)
			b.Navigate(fixtureServer + "/viewport_capture.html")
			Eventually("#filler").Should(b.Exist())
			b.Run(`window.scrollTo(0, 150)`) // the viewport now shows the bottom 50px of red, then all of green
			Eventually(`window.scrollY`).Should(b.EvaluateTo(150.))
			b.Run(`window.resizes = 0`)
		})

		It("captures a full page by laying it out at the document's size", func() {
			img := decode(b.CaptureScreenshot())
			Ω(img.Bounds().Dy()).Should(BeNumerically(">", 2000))
		})

		It("captures exactly what is on screen with Viewport, without resizing it", func() {
			img := decode(b.CaptureScreenshot(b.Viewport()))
			Ω(img.Bounds().Dx()).Should(Equal(300))
			Ω(img.Bounds().Dy()).Should(Equal(250))
			Ω(img.At(150, 25)).Should(Equal(red))
			Ω(img.At(150, 100)).Should(Equal(green))
			Ω(img.At(150, 245)).Should(Equal(green), "blue starts just below the fold, and a viewport capture stops there")
			Ω(`window.resizes`).Should(b.EvaluateTo(0.))
			Ω(`window.scrollY`).Should(b.EvaluateTo(150.))
		})

		It("captures a region of the viewport with Clip", func() {
			img := decode(b.CaptureScreenshot(b.Clip(10, 25, 100, 50)))
			Ω(img.Bounds().Dx()).Should(Equal(100))
			Ω(img.Bounds().Dy()).Should(Equal(50))
			Ω(img.At(50, 5)).Should(Equal(red))
			Ω(img.At(50, 45)).Should(Equal(green))
			Ω(`window.resizes`).Should(b.EvaluateTo(0.))
		})

		It("refuses a Clip that reaches outside the viewport", func() {
			b.CaptureScreenshot(b.Clip(250, 0, 100, 100))
			b.CaptureScreenshot(b.Clip(0, 0, 0, 100))
			ExpectFailures(
				ContainSubstring("reaches outside the 300 x 250 viewport"),
				ContainSubstring("must have a positive width and height"),
			)
		})

		It("refuses Clip on an element capture", func() {
			b.CaptureScreenshotOf("#green", b.Clip(0, 0, 10, 10))
			ExpectFailures(ContainSubstring("b.Clip() selects a region of the viewport, so it applies to CaptureScreenshot"))
		})

		It("captures an element in view with Viewport, and refuses one it would have to resize the viewport to reach", func() {
			img := decode(b.CaptureScreenshotOf("#green", b.Viewport()))
			Ω(img.Bounds().Dy()).Should(Equal(200))
			Ω(img.At(150, 100)).Should(Equal(green))

			b.CaptureScreenshotOf("#filler", b.Viewport())
			ExpectFailures(ContainSubstring("is not entirely in the viewport, and b.Viewport() never resizes the viewport"))
			Ω(`window.resizes`).Should(b.EvaluateTo(0.))
		})

		It("captures in device pixels", func() {
			b.SetWindowSize(300, 250, b.DeviceScaleFactor(2))
			Eventually(`window.devicePixelRatio`).Should(b.EvaluateTo(2.))
			img := decode(b.CaptureScreenshot(b.Clip(0, 0, 100, 50)))
			Ω(img.Bounds().Dx()).Should(Equal(200))
			Ω(img.Bounds().Dy()).Should(Equal(100))
		})
	})

	Describe("progress report screenshots", func() {
		var dir string

		// connect returns a fresh root tab, parked at a scrolled position on a page much taller than its
		// viewport, with every signal the page could notice a capture by at zero.
		connect := func(options ...biloba.BilobaConfigOption) *biloba.Biloba {
			GinkgoHelper()
			dir = GinkgoT().TempDir()
			options = append(options, biloba.BilobaConfigScreenshotsToDir(dir), biloba.BilobaConfigInlineScreenshots(false))
			tab := biloba.ConnectToChrome(gt, options...)
			tab.SetWindowSize(300, 250)
			tab.Navigate(fixtureServer + "/viewport_capture.html")
			Eventually("#filler").Should(tab.Exist())
			tab.Run(`window.scrollTo(0, 150)`)
			Eventually(`window.scrolls > 0 && window.layoutObservations > 0 && window.scrollY === 150`).Should(tab.EvaluateTo(true))
			tab.Run(`window.resizes = 0; window.scrolls = 0; window.layoutObservations = 0; window.mediaChanges = 0`)
			return tab
		}

		screenshot := func() image.Image {
			GinkgoHelper()
			paths, err := filepath.Glob(filepath.Join(dir, "*.png"))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(paths).Should(HaveLen(1))
			raw, err := os.ReadFile(paths[0])
			Ω(err).ShouldNot(HaveOccurred())
			img, _, err := image.Decode(bytes.NewBuffer(raw))
			Ω(err).ShouldNot(HaveOccurred())
			return img
		}

		const noticed = `["resizes", "scrolls", "layoutObservations", "mediaChanges"].map(k => k + "=" + window[k]).join(" ")`

		It("shows the viewport as it stands, and the page cannot tell", func() {
			tab := connect()
			Ω(tab.ProgressReporterForTest()).Should(ContainSubstring("Screenshot for: 'Viewport Capture Testpage'"))

			// the page hears about a resize a frame or two after it happens, so reading once right after the
			// capture would pass even on a capture that resized it
			Consistently(noticed).WithTimeout(300 * time.Millisecond).Should(tab.EvaluateTo("resizes=0 scrolls=0 layoutObservations=0 mediaChanges=0"))
			Ω(`window.scrollY`).Should(tab.EvaluateTo(150.))

			img := screenshot()
			Ω(img.Bounds().Dx()).Should(Equal(300))
			Ω(img.Bounds().Dy()).Should(Equal(250))
			Ω(img.At(150, 25)).Should(Equal(color.RGBA{0xff, 0, 0, 0xff}), "the viewport is scrolled 150px down, so red ends 50px in")
			Ω(img.At(150, 100)).Should(Equal(color.RGBA{0, 0xff, 0, 0xff}))
		})

		It("resizes the page only when a size was asked for, and says it did", func() {
			tab := connect(biloba.BilobaConfigProgressReportScreenshotSize(400, 300))
			Ω(tab.ProgressReporterForTest()).Should(ContainSubstring("resized to 400x300 and back"))
			Eventually(`window.resizes`).Should(tab.EvaluateTo(BeNumerically(">", 0.)))

			width, height := tab.WindowSize()
			Ω(width).Should(Equal(300))
			Ω(height).Should(Equal(250))

			img := screenshot()
			Ω(img.Bounds().Dx()).Should(Equal(400))
			Ω(img.Bounds().Dy()).Should(Equal(300))
		})

		Context("when Ginkgo itself asks for the report", func() {
			BeforeEach(func() {
				connect().Prepare() // Prepare is what attaches the reporter
			})

			// ProgressReporterForTest can't stand in for this: Ginkgo holds a lock while it queries
			// reporters, and a reporter that needs that lock only hangs when Ginkgo is the caller
			It("delivers the screenshot before Ginkgo's deadline", PollProgressAfter(50*time.Millisecond), func() {
				Eventually(func() []string {
					reports := []string{}
					for _, report := range CurrentSpecReport().ProgressReports {
						reports = append(reports, report.AdditionalReports...)
					}
					return reports
				}).WithTimeout(10 * time.Second).Should(ContainElement(SatisfyAll(
					ContainSubstring("Screenshot for:"),
					ContainSubstring(filepath.Join(dir, "screenshot-")),
				)))
			})
		})

		It("leaves failure screenshots showing the whole page", func() {
			tab := connect()
			shots := tab.SafeAllTabScreenshotsForTest(0, 0)
			Ω(shots).Should(HaveLen(1))
			Ω(shots[0].Failure).Should(BeEmpty())
			Ω(screenshot().Bounds().Dy()).Should(BeNumerically(">", 2000))
		})
	})

	// Ginkgo runs a DeferOnFailure callback only for a spec that really fails, so these specs run the
	// one Prepare registers themselves: gt records it on its way to Ginkgo.
	Describe("the failure capture", func() {
		var tab *biloba.Biloba
		var capture func(context.Context)
		BeforeEach(func() {
			tab = biloba.ConnectToChrome(gt, biloba.BilobaConfigFailureOutlines(), biloba.BilobaConfigFailureScreenshots(false))
			gt.onFailure = nil
			tab.Prepare()
			Ω(gt.onFailure).Should(HaveLen(1), "Prepare registers the capture with DeferOnFailure")
			capture = gt.onFailure[0]
			tab.Navigate(fixtureServer + "/dom.html")
			Eventually("#hello").Should(tab.Exist())
		})

		It("attaches the page as it stands when Ginkgo calls it", func() {
			capture(context.Background())
			Ω(gt.reportEntries).Should(ContainElement(HavePrefix("DOM Outline for:")))
		})

		It("names the Chrome that ran the spec in one line", func() {
			capture(context.Background())
			Ω(gt.reportEntries).Should(ContainElement(MatchRegexp(`^Chrome: \w*Chrome/\d+\.\d+\.\d+\.\d+ \(.+\)$`)))
			Ω(gt.reportEntries).Should(ContainElement(HaveSuffix("(" + tab.ChromeConnection.ChromePath + ")")))
		})

		It("stops calling Chrome once its context is cancelled", func() {
			restore := biloba.SetWedgedCDPForTest(func() bool { return true })
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			start := time.Now()
			capture(ctx)
			elapsed := time.Since(start)
			restore()
			// a wedged call that ignored ctx would wait out the 30s cdpTimeout backstop
			Ω(elapsed).Should(BeNumerically("<", 5*time.Second))
			Ω(gt.reportEntries).Should(ContainElement(ContainSubstring("Failed to capture DOM outline")))
		})
	})

	Describe("the failure callback with failure screenshots and outlines off", func() {
		It("still names the Chrome that ran the spec, and captures nothing else", func() {
			tab := biloba.ConnectToChrome(gt, biloba.BilobaConfigFailureOutlines(false), biloba.BilobaConfigFailureScreenshots(false))
			gt.onFailure = nil
			tab.Prepare()
			Ω(gt.onFailure).Should(HaveLen(1))

			gt.onFailure[0](context.Background())

			Ω(gt.reportEntries).Should(ConsistOf(MatchRegexp(`^Chrome: \w*Chrome/\d+\.\d+\.\d+\.\d+ \(.+\)$`)))
		})
	})

	Describe("HideCaret", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/visual_scroll_driven.html")
			Eventually("#timed").Should(b.Exist())
		})

		It("hides the caret for the capture and leaves animations running", func() {
			b.Run(`window._caretDuring = null; const orig = _biloba.showCaret; _biloba.showCaret = () => { window._caretDuring = getComputedStyle(document.body).caretColor; return orig() }`)
			data := b.CaptureScreenshotOf("#timed", b.HideCaret())
			Ω(b.Run(`window._caretDuring`)).Should(Equal("rgba(0, 0, 0, 0)"), "the caret was transparent while the capture ran")
			img, _, err := image.Decode(bytes.NewBuffer(data))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(img.At(40, 40)).Should(Equal(color.RGBA{0xaa, 0, 0, 0xff}), "the animation kept running")
			Ω(b.HasElement("#_biloba-caret")).Should(BeFalse())
		})
	})

	Describe("CaptureScreenshotOfToFile", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/element_screenshots.html")
			Eventually("#box").Should(b.Exist())
		})

		It("writes a valid PNG file and returns its absolute path", func() {
			dir := GinkgoT().TempDir()
			path := filepath.Join(dir, "box.png")
			returned := b.CaptureScreenshotOfToFile("#box", path)

			Ω(returned).Should(Equal(path))
			Ω(returned).Should(BeAnExistingFile())

			raw, err := os.ReadFile(returned)
			Ω(err).ShouldNot(HaveOccurred())
			cfg, _, err := image.DecodeConfig(bytes.NewBuffer(raw))
			Ω(err).ShouldNot(HaveOccurred())
			Ω(cfg.Width).Should(BeNumerically("<", 400))
		})

		It("fails the spec when no element matches", func() {
			dir := GinkgoT().TempDir()
			b.CaptureScreenshotOfToFile("#nope", filepath.Join(dir, "x.png"))
			ExpectFailures(ContainSubstring("Failed to capture screenshot of element"))
		})
	})

	Describe("inlineImagesSupported", Label("no-browser"), func() {
		// detection reads several terminal environment variables; save and clear the
		// full set so each spec controls exactly the inputs it sets.
		detectionEnvKeys := []string{
			"TERM", "TERM_PROGRAM", "KITTY_WINDOW_ID", "LC_TERMINAL", "KONSOLE_VERSION",
			"BILOBA_INLINE_SCREENSHOTS", "BILOBA_PROBE_TERMINAL",
		}
		var origEnv map[string]string

		BeforeEach(func() {
			origEnv = map[string]string{}
			for _, k := range detectionEnvKeys {
				origEnv[k] = os.Getenv(k)
				os.Unsetenv(k)
			}
		})

		AfterEach(func() {
			for _, k := range detectionEnvKeys {
				if origEnv[k] == "" {
					os.Unsetenv(k)
				} else {
					os.Setenv(k, origEnv[k])
				}
			}
		})

		It("returns true when TERM_PROGRAM=iTerm.app", func() {
			os.Setenv("TERM_PROGRAM", "iTerm.app")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns true when TERM_PROGRAM=vscode", func() {
			os.Setenv("TERM_PROGRAM", "vscode")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns true when TERM_PROGRAM=WezTerm", func() {
			os.Setenv("TERM_PROGRAM", "WezTerm")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns true when TERM_PROGRAM=ghostty (kitty protocol)", func() {
			os.Setenv("TERM_PROGRAM", "ghostty")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns true when KITTY_WINDOW_ID is set", func() {
			os.Setenv("KITTY_WINDOW_ID", "1")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns true when LC_TERMINAL=iTerm2 (e.g. forwarded over ssh)", func() {
			os.Setenv("LC_TERMINAL", "iTerm2")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns false for an unknown TERM_PROGRAM", func() {
			os.Setenv("TERM_PROGRAM", "xterm")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeFalse())
		})

		It("returns false when no terminal env vars are set", func() {
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeFalse())
		})

		It("returns false when BILOBA_INLINE_SCREENSHOTS=none regardless of TERM_PROGRAM", func() {
			os.Setenv("TERM_PROGRAM", "iTerm.app")
			os.Setenv("BILOBA_INLINE_SCREENSHOTS", "none")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeFalse())
		})

		It("returns true when BILOBA_INLINE_SCREENSHOTS=iterm regardless of TERM_PROGRAM", func() {
			os.Setenv("BILOBA_INLINE_SCREENSHOTS", "iterm")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("returns true when BILOBA_INLINE_SCREENSHOTS=sixel", func() {
			os.Setenv("BILOBA_INLINE_SCREENSHOTS", "sixel")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})

		It("falls back to terminal auto-detection for an unrecognized BILOBA_INLINE_SCREENSHOTS value", func() {
			os.Setenv("TERM_PROGRAM", "iTerm.app")
			os.Setenv("BILOBA_INLINE_SCREENSHOTS", "bogus")
			Ω(biloba.InlineImagesSupportedForTest()).Should(BeTrue())
		})
	})

	Describe("BilobaConfigInlineScreenshots", func() {
		var origTermProgram, origInline string
		var restoreDetector func()

		BeforeEach(func() {
			origTermProgram = os.Getenv("TERM_PROGRAM")
			origInline = os.Getenv("BILOBA_INLINE_SCREENSHOTS")
			// keep these specs in interactive mode so automation doesn't pre-disable inline
			restoreDetector = biloba.SetAutomationDetectedForTest(func() bool { return false })
		})

		AfterEach(func() {
			os.Setenv("TERM_PROGRAM", origTermProgram)
			os.Setenv("BILOBA_INLINE_SCREENSHOTS", origInline)
			restoreDetector()
		})

		It("disables inline screenshots even when iTerm2 is detected", func() {
			os.Setenv("TERM_PROGRAM", "iTerm.app")
			os.Unsetenv("BILOBA_INLINE_SCREENSHOTS")
			bDisabled := biloba.ConnectToChrome(gt, biloba.BilobaConfigInlineScreenshots(false))
			Ω(bDisabled.InlineScreenshotsEnabledForTest()).Should(BeFalse())
		})

		It("still uses inline screenshots when not configured and iTerm2 is detected", func() {
			os.Setenv("TERM_PROGRAM", "iTerm.app")
			os.Unsetenv("BILOBA_INLINE_SCREENSHOTS")
			bEnabled := biloba.ConnectToChrome(gt)
			Ω(bEnabled.InlineScreenshotsEnabledForTest()).Should(BeTrue())
		})
	})

	Describe("imgcat suppression in safeAllTabScreenshots", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/screenshots.html")
			Eventually(`body`).Should(b.Exist())
		})

		var origInline, origTermProgram string
		BeforeEach(func() {
			origTermProgram = os.Getenv("TERM_PROGRAM")
			origInline = os.Getenv("BILOBA_INLINE_SCREENSHOTS")
			os.Unsetenv("TERM_PROGRAM")
		})
		AfterEach(func() {
			os.Setenv("TERM_PROGRAM", origTermProgram)
			os.Setenv("BILOBA_INLINE_SCREENSHOTS", origInline)
		})

		Context("when BILOBA_INLINE_SCREENSHOTS=none", func() {
			BeforeEach(func() { os.Setenv("BILOBA_INLINE_SCREENSHOTS", "none") })

			It("does not include an inline blob in the screenshot", func() {
				shots := b.SafeAllTabScreenshotsForTest(0, 0)
				Ω(shots).ShouldNot(BeEmpty())
				Ω(shots[0].ImgcatScreenshot).Should(BeEmpty())
			})
		})

		Context("when BILOBA_INLINE_SCREENSHOTS=iterm", func() {
			BeforeEach(func() { os.Setenv("BILOBA_INLINE_SCREENSHOTS", "iterm") })

			It("includes an iTerm2 blob in the screenshot", func() {
				shots := b.SafeAllTabScreenshotsForTest(0, 0)
				Ω(shots).ShouldNot(BeEmpty())
				Ω(shots[0].ImgcatScreenshot).ShouldNot(BeEmpty())
				Ω(shots[0].ImgcatScreenshot).Should(HavePrefix("\033]1337"))
			})
		})

		Context("when BILOBA_INLINE_SCREENSHOTS=kitty", func() {
			BeforeEach(func() { os.Setenv("BILOBA_INLINE_SCREENSHOTS", "kitty") })

			It("emits a kitty graphics sequence", func() {
				shots := b.SafeAllTabScreenshotsForTest(0, 0)
				Ω(shots).ShouldNot(BeEmpty())
				Ω(shots[0].ImgcatScreenshot).Should(HavePrefix("\033_G"))
			})
		})

		Context("when BILOBA_INLINE_SCREENSHOTS=sixel", func() {
			BeforeEach(func() { os.Setenv("BILOBA_INLINE_SCREENSHOTS", "sixel") })

			It("emits a sixel sequence", func() {
				shots := b.SafeAllTabScreenshotsForTest(0, 0)
				Ω(shots).ShouldNot(BeEmpty())
				Ω(shots[0].ImgcatScreenshot).Should(HavePrefix("\033P"))
			})
		})
	})

	Describe("sanitizeForFilename", Label("no-browser"), func() {
		It("replaces non-filename characters with underscores and collapses them", func() {
			Ω(biloba.SanitizeForFilenameForTest("My Suite/some spec")).Should(Equal("My_Suite_some_spec"))
			Ω(biloba.SanitizeForFilenameForTest("  leading  ")).Should(Equal("leading"))
			Ω(biloba.SanitizeForFilenameForTest("a b  c")).Should(Equal("a_b_c"))
			Ω(biloba.SanitizeForFilenameForTest(strings.Repeat("x", 100))).Should(HaveLen(80))
			Ω(biloba.SanitizeForFilenameForTest("valid-name_v1.0")).Should(Equal("valid-name_v1.0"))
		})
	})

	Describe("BilobaConfigScreenshotsToDir", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/screenshots.html")
			Eventually(`body`).Should(b.Exist())
		})

		It("writes PNG files to the configured directory when safeAllTabScreenshots is called", func() {
			dir := GinkgoT().TempDir()
			bWithDir := biloba.ConnectToChrome(gt, biloba.BilobaConfigScreenshotsToDir(dir))

			bWithDir.Navigate(fixtureServer + "/screenshots.html")
			Eventually(`body`).Should(bWithDir.Exist())

			// Under heavy parallel load a single screenshot capture can exceed
			// safeAllTabScreenshots' internal 1s per-tab timeout; retry until the
			// capture succeeds, then assert on the file it wrote.
			// A single capture pass internally caps at ~1s per tab, so give the
			// retry a budget well beyond Gomega's 1s default to absorb contention.
			var shots []biloba.TabScreenshotForTest
			Eventually(func() string {
				shots = bWithDir.SafeAllTabScreenshotsForTest(0, 0)
				if len(shots) == 0 {
					return "no screenshots returned"
				}
				return shots[0].Failure
			}).WithTimeout(30 * time.Second).WithPolling(time.Second).Should(BeEmpty())

			Ω(shots[0].FilePath).ShouldNot(BeEmpty())

			// The file must exist and be a valid PNG.
			raw, err := os.ReadFile(shots[0].FilePath)
			Ω(err).ShouldNot(HaveOccurred())
			_, _, err = image.Decode(bytes.NewBuffer(raw))
			Ω(err).ShouldNot(HaveOccurred())

			// The filename must be inside the configured dir.
			Ω(shots[0].FilePath).Should(HavePrefix(dir))
			// The filename must start with "screenshot-" and end with ".png".
			Ω(filepath.Base(shots[0].FilePath)).Should(HavePrefix("screenshot-"))
			Ω(filepath.Base(shots[0].FilePath)).Should(HaveSuffix(".png"))
		})
	})

	Describe("on-failure artifact configuration", func() {
		// Pin the detector per-spec so these assertions don't depend on whether the suite itself
		// happens to be running under CI or an AI agent.  Default each spec to interactive ("human")
		// mode; automation specs flip it on locally.
		var restoreDetector func()
		var origScreenshotsDir string
		var hadScreenshotsDir bool
		BeforeEach(func() {
			restoreDetector = biloba.SetAutomationDetectedForTest(func() bool { return false })
			origScreenshotsDir, hadScreenshotsDir = os.LookupEnv("BILOBA_SCREENSHOTS_DIR")
			os.Unsetenv("BILOBA_SCREENSHOTS_DIR")
		})
		AfterEach(func() {
			restoreDetector()
			if hadScreenshotsDir {
				os.Setenv("BILOBA_SCREENSHOTS_DIR", origScreenshotsDir)
			} else {
				os.Unsetenv("BILOBA_SCREENSHOTS_DIR")
			}
		})

		Context("the interactive (human) default", func() {
			It("keeps inline screenshots on, outlines off, and writes nothing to disk", func() {
				bWith := biloba.ConnectToChrome(gt)
				outlines, screenshots, inline, dir := bWith.FailureArtifactConfigForTest()
				Ω(outlines).Should(BeFalse())
				Ω(screenshots).Should(BeTrue())
				Ω(inline).Should(BeTrue())
				Ω(dir).Should(BeEmpty())
			})

			It("still writes screenshots to disk when BILOBA_SCREENSHOTS_DIR is set", func() {
				dir := GinkgoT().TempDir()
				os.Setenv("BILOBA_SCREENSHOTS_DIR", dir)
				bWith := biloba.ConnectToChrome(gt)
				outlines, _, inline, gotDir := bWith.FailureArtifactConfigForTest()
				Ω(gotDir).Should(Equal(dir))
				Ω(outlines).Should(BeFalse()) // env dir alone does not flip the rest of the policy
				Ω(inline).Should(BeTrue())
			})
		})

		Context("the automation (CI / AI agent) default", func() {
			BeforeEach(func() {
				restoreDetector()
				restoreDetector = biloba.SetAutomationDetectedForTest(func() bool { return true })
			})

			It("turns outlines on, inline blobs off, and writes screenshots to the default dir", func() {
				bWith := biloba.ConnectToChrome(gt)
				outlines, screenshots, inline, dir := bWith.FailureArtifactConfigForTest()
				Ω(outlines).Should(BeTrue())
				Ω(inline).Should(BeFalse())
				Ω(screenshots).Should(BeTrue()) // screenshots stay on, just written to files
				Ω(dir).Should(Equal(biloba.DefaultAutomationScreenshotsDirForTest()))
			})

			It("honors BILOBA_SCREENSHOTS_DIR for the screenshots location", func() {
				dir := GinkgoT().TempDir()
				os.Setenv("BILOBA_SCREENSHOTS_DIR", dir)
				bWith := biloba.ConnectToChrome(gt)
				_, _, _, gotDir := bWith.FailureArtifactConfigForTest()
				Ω(gotDir).Should(Equal(dir))
			})
		})

		Context("explicit suite configuration always wins (per knob)", func() {
			It("keeps an explicit screenshots dir even under automation", func() {
				restoreDetector()
				restoreDetector = biloba.SetAutomationDetectedForTest(func() bool { return true })

				suiteDir := GinkgoT().TempDir()
				bWith := biloba.ConnectToChrome(gt, biloba.BilobaConfigScreenshotsToDir(suiteDir))
				outlines, _, inline, gotDir := bWith.FailureArtifactConfigForTest()
				Ω(gotDir).Should(Equal(suiteDir)) // explicit dir wins over the automation default...
				Ω(outlines).Should(BeTrue())      // ...but the other automation knobs still apply
				Ω(inline).Should(BeFalse())
			})

			It("lets a human suite force outlines on without affecting screenshots", func() {
				bWith := biloba.ConnectToChrome(gt, biloba.BilobaConfigFailureOutlines())
				outlines, _, inline, dir := bWith.FailureArtifactConfigForTest()
				Ω(outlines).Should(BeTrue())
				Ω(inline).Should(BeTrue()) // inline still on - only outlines were opted into
				Ω(dir).Should(BeEmpty())
			})

			It("lets a suite force outlines OFF and inline ON under automation", func() {
				restoreDetector()
				restoreDetector = biloba.SetAutomationDetectedForTest(func() bool { return true })

				bWith := biloba.ConnectToChrome(gt,
					biloba.BilobaConfigFailureOutlines(false),
					biloba.BilobaConfigInlineScreenshots(true),
				)
				outlines, _, inline, _ := bWith.FailureArtifactConfigForTest()
				Ω(outlines).Should(BeFalse()) // explicit false beats automation's auto-on
				Ω(inline).Should(BeTrue())    // explicit true beats automation's auto-off
			})
		})
	})
})
