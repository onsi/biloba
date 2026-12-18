package engine_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba/engine"
)

var _ = Describe("typed DOM engine surface", func() {
	It("normalizes the rendered text, not the raw DOM tree", func(ctx SpecContext) {
		// Go's HaveText is normalizeWhitespace(innerText) - the rendered, visible text.  Normalizing
		// textContent instead silently changes the answer: hidden children and <script> bodies come
		// back, and CSS text-transform is ignored, which is exactly what docs/index.md warns about.
		session := openDOMSurfaceSession(ctx)

		normalized, err := session.TextByMode(ctx, engine.CSS("#texts"), engine.NormalizedText)
		Expect(err).NotTo(HaveOccurred())
		Expect(normalized.Value).To(Equal("visible SHOUT"), "hidden text must stay hidden and text-transform must be honored")

		raw, err := session.TextByMode(ctx, engine.CSS("#texts"), engine.InnerText)
		Expect(err).NotTo(HaveOccurred())
		Expect(raw.Value).To(ContainSubstring("SHOUT"))

		content, err := session.TextByMode(ctx, engine.CSS("#texts"), engine.TextContent)
		Expect(err).NotTo(HaveOccurred())
		Expect(content.Value).To(ContainSubstring("SECRET"), "textContent keeps its own layout-independent meaning")

		each, err := session.Texts(ctx, engine.CSS("#texts"), engine.NormalizedText)
		Expect(err).NotTo(HaveOccurred())
		Expect(each.Value).To(Equal([]any{"visible SHOUT"}))
	})

	It("warns when a fast click was dispatched under another element", func(ctx SpecContext) {
		// A swallowed click fails somewhere downstream, where nothing points back at the click.
		// biloba.js measures the occluder before dispatching precisely so the failure can say so.
		session := openDOMSurfaceSession(ctx)
		warnings, err := session.SubscribeWarnings(4)
		Expect(err).NotTo(HaveOccurred())
		_, err = session.Evaluate(ctx, `document.body.insertAdjacentHTML("beforeend", '<div id="cover" style="position:fixed;inset:0;background:rgba(0,0,0,0.1);z-index:99"></div>')`)
		Expect(err).NotTo(HaveOccurred())

		Expect(session.ClickWith(ctx, engine.CSS("#action"), engine.ClickOptions{Count: 1, Mode: engine.Fast})).To(Succeed())

		var warning engine.Warning
		Eventually(warnings.Events()).Should(Receive(&warning))
		Expect(warning.Code).To(Equal(engine.WarningClickOccluded))
		Expect(warning.Message).To(ContainSubstring("cover"))
		Expect(warning.Message).To(ContainSubstring("#action"))
	})

	It("stops a poll at once on a selector built wrong, and keeps retrying a JSON attribute the page has not finished writing", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)
		policy := engine.PollPolicy{Timeout: 10 * time.Second, Interval: 10 * time.Millisecond}
		started := time.Now()
		_, err := engine.Poll(ctx, policy, func(attemptCtx context.Context) (engine.Observation, bool, error) {
			observation, err := session.Visible(attemptCtx, engine.CSS("#action").PseudoElement("before"))
			return observation, err == nil, err
		})
		Expect(err).To(MatchError(ContainSubstring(`PseudoElement requires a name starting with "::", got "before"`)))
		Expect(engine.IsFatal(err)).To(BeTrue())
		Expect(time.Since(started)).To(BeNumerically("<", 5*time.Second), "an invalid argument must not wait out the timeout")

		_, err = session.Evaluate(ctx, `document.getElementById("action").setAttribute("data-later", "loading"); setTimeout(() => document.getElementById("action").setAttribute("data-later", "[1, 2]"), 100)`)
		Expect(err).NotTo(HaveOccurred())
		result, err := engine.Poll(ctx, policy, func(attemptCtx context.Context) (engine.Observation, bool, error) {
			observation, err := session.JSONAttribute(attemptCtx, engine.CSS("#action"), "data-later")
			return observation, err == nil, err
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Final.Value).To(Equal([]any{1.0, 2.0}))
		Expect(result.Attempts[0].Error).To(ContainSubstring(`attribute "data-later" is not valid JSON`))
	})

	It("encodes extended semantic locators and custom test-id attributes", func() {
		Expect(engine.Label("Email", engine.Contains).Encoded()).To(ContainSubstring(`"by":"label"`))
		Expect(engine.Placeholder("you@", engine.Contains).Description()).To(Equal(`getByPlaceholder("you@", contains)`))
		Expect(engine.AltText("Portrait", engine.Exact).Encoded()).To(ContainSubstring(`"by":"alttext"`))
		Expect(engine.Title("Ada", engine.Contains).Encoded()).To(ContainSubstring(`"by":"title"`))
		Expect(engine.TestIDAttribute("email", "data-qa").Encoded()).To(ContainSubstring(`"attr":"data-qa"`))
	})

	It("reads typed DOM values, collections, state, geometry, and style", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)

		labelValue, err := session.Value(ctx, engine.Label("Email", engine.Contains))
		Expect(err).NotTo(HaveOccurred())
		Expect(labelValue.Value).To(Equal("Ada"))
		placeholderValue, err := session.Value(ctx, engine.Placeholder("you@", engine.Contains))
		Expect(err).NotTo(HaveOccurred())
		Expect(placeholderValue.Value).To(Equal("Ada"))
		customTestIDValue, err := session.Value(ctx, engine.TestIDAttribute("email", "data-qa"))
		Expect(err).NotTo(HaveOccurred())
		Expect(customTestIDValue.Value).To(Equal("Ada"))

		text, err := session.TextContent(ctx, engine.CSS("#target"))
		Expect(err).NotTo(HaveOccurred())
		Expect(text.Value).To(Equal("target text"))
		texts, err := session.Texts(ctx, engine.CSS(".item"), engine.InnerText)
		Expect(err).NotTo(HaveOccurred())
		Expect(texts.Value).To(Equal([]any{"One", "Two"}))
		classes, err := session.Classes(ctx, engine.CSS("#action"))
		Expect(err).NotTo(HaveOccurred())
		Expect(classes.Value).To(Equal([]any{"primary", "wide"}))
		attributes, err := session.Attributes(ctx, engine.CSS("#action"), []engine.NameSpec{engine.RequiredName("data-note"), engine.OptionalName("missing")})
		Expect(err).NotTo(HaveOccurred())
		Expect(attributes.Value).To(Equal(map[string]any{"data-note": "memo", "missing": nil}))
		jsonValue, err := session.JSONAttribute(ctx, engine.CSS("#action"), "data-json")
		Expect(err).NotTo(HaveOccurred())
		Expect(jsonValue.Value).To(Equal(map[string]any{"ready": true}))
		properties, err := session.Properties(ctx, engine.CSS("#email"), []engine.NameSpec{engine.RequiredName("value"), engine.OptionalName("missing")})
		Expect(err).NotTo(HaveOccurred())
		Expect(properties.Value).To(Equal(map[string]any{"value": "Ada", "missing": nil}))
		values, err := session.Values(ctx, engine.CSS("input"))
		Expect(err).NotTo(HaveOccurred())
		Expect(values.Value).To(HaveLen(2))
		checked, err := session.State(ctx, engine.CSS("#check"), engine.StateChecked)
		Expect(err).NotTo(HaveOccurred())
		Expect(checked.Value).To(BeFalse())

		box, err := session.BoundingBox(ctx, engine.CSS("#target"))
		Expect(err).NotTo(HaveOccurred())
		Expect(box.Width).To(Equal(80.0))
		offset, err := session.OffsetWithin(ctx, engine.CSS("#target"), engine.CSS("#scroll"))
		Expect(err).NotTo(HaveOccurred())
		Expect(offset.Top).To(BeNumerically(">", 100))
		style, err := session.ComputedStyle(ctx, engine.CSS("#hover"), "display")
		Expect(err).NotTo(HaveOccurred())
		Expect(style.Value).To(Equal("block"))
		inViewport, err := session.InViewport(ctx, engine.CSS("#target"), false)
		Expect(err).NotTo(HaveOccurred())
		Expect(inViewport.Value).To(BeTrue())
		order, err := session.DocumentOrder(ctx, engine.CSS("#email"), engine.CSS("#action"))
		Expect(err).NotTo(HaveOccurred())
		Expect(order).To(Equal(engine.Before))
	})

	It("performs typed DOM mutations, selection, element JavaScript, and fast input", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)

		Expect(session.SetValue(ctx, engine.CSS("#choice"), engine.OptionLabel("Beta"))).To(Succeed())
		Expect(session.SetProperty(ctx, engine.CSS("#action"), "dataset.changed", "yes", engine.FirstMatch)).To(Succeed())
		changed, err := session.Property(ctx, engine.CSS("#action"), "dataset.changed")
		Expect(err).NotTo(HaveOccurred())
		Expect(changed.Value).To(Equal("yes"))
		Expect(session.Focus(ctx, engine.CSS("#email"))).To(Succeed())
		focused, err := session.State(ctx, engine.CSS("#email"), engine.StateFocused)
		Expect(err).NotTo(HaveOccurred())
		Expect(focused.Value).To(BeTrue())
		Expect(session.Blur(ctx, engine.CSS("#email"))).To(Succeed())
		Expect(session.Hover(ctx, engine.CSS("#hover"), engine.Fast)).To(Succeed())
		Expect(session.Hover(ctx, engine.CSS("#hover"), engine.Realistic)).To(Succeed())
		hoverColor, err := session.ComputedStyle(ctx, engine.CSS("#hover"), "color")
		Expect(err).NotTo(HaveOccurred())
		Expect(hoverColor.Value).To(Equal("rgb(1, 2, 3)"))
		Expect(session.ClickWith(ctx, engine.CSS("#action"), engine.ClickOptions{Button: engine.LeftButton, Count: 2, Modifiers: engine.ShiftModifier, Mode: engine.Fast})).To(Succeed())
		Expect(session.ClickWith(ctx, engine.CSS("#action"), engine.ClickOptions{Button: engine.RightButton, Count: 1, Mode: engine.Fast})).To(Succeed())
		Expect(session.Tap(ctx, engine.CSS("#action"), engine.PointerOptions{Mode: engine.Fast})).To(Succeed())
		Expect(session.ScrollIntoView(ctx, engine.CSS("#target"), engine.ScrollIntoViewOptions{Container: engine.CSS("#scroll"), TopOffset: 5, HasTopOffset: true})).To(Succeed())
		Expect(session.ScrollWheel(ctx, engine.CSS("#scroll"), 0, 10, engine.Fast)).To(Succeed())
		// a zero deltaX still goes on the wire: Chrome rejects a mouseWheel without both deltas
		Expect(session.ScrollWheel(ctx, engine.CSS("#scroll"), 0, 10, engine.Realistic)).To(Succeed())
		Expect(session.Select(ctx, engine.CSS("#selection"), engine.Selection{Substring: "alpha", Occurrence: 2})).To(Succeed())
		selected, err := session.Evaluate(ctx, `window.getSelection().toString()`)
		Expect(err).NotTo(HaveOccurred())
		Expect(selected).To(Equal("alpha"))
		result, err := session.InvokeMethod(ctx, engine.CSS("#action"), "customEcho", "ok")
		Expect(err).NotTo(HaveOccurred())
		Expect(result.Value).To(Equal("action:ok"))
		Expect(session.ClearSelection(ctx)).To(Succeed())
	})

	DescribeTable("a key sent with a modifier held",
		func(ctx SpecContext, modifiers engine.Modifier, typed string, events []any) {
			// A shortcut fires keydown and keyup with the modifier set, but no keypress and no text.
			// Shift is not a shortcut modifier, so it still types.
			session := openDOMSurfaceSession(ctx)
			_, err := session.Evaluate(ctx, `(() => {
				const input = document.createElement("input")
				input.id = "recorder"
				window.keyEvents = []
				for (const type of ["keydown", "keypress", "keyup"]) {
					input.addEventListener(type, e => window.keyEvents.push(type + ":" + e.key + ":" + e.shiftKey + e.ctrlKey + e.altKey + e.metaKey))
				}
				document.body.appendChild(input)
			})()`)
			Expect(err).NotTo(HaveOccurred())
			Expect(session.Focus(ctx, engine.CSS("#recorder"))).To(Succeed())

			Expect(session.SendKeysWith(ctx, "a", modifiers)).To(Succeed())

			value, err := session.Value(ctx, engine.CSS("#recorder"))
			Expect(err).NotTo(HaveOccurred())
			Expect(value.Value).To(Equal(typed))
			recorded, err := session.Evaluate(ctx, `window.keyEvents`)
			Expect(err).NotTo(HaveOccurred())
			Expect(recorded).To(Equal(events))

			// TypeWith goes through the same dispatch
			Expect(session.Evaluate(ctx, `document.getElementById("recorder").value = ""; window.keyEvents = []`)).Error().NotTo(HaveOccurred())
			Expect(session.TypeWith(ctx, engine.CSS("#recorder"), "a", engine.KeyboardOptions{Modifiers: modifiers, Mode: engine.Fast})).To(Succeed())
			value, err = session.Value(ctx, engine.CSS("#recorder"))
			Expect(err).NotTo(HaveOccurred())
			Expect(value.Value).To(Equal(typed))
		},
		Entry("Ctrl types nothing", engine.ControlModifier, "", []any{"keydown:a:falsetruefalsefalse", "keyup:a:falsetruefalsefalse"}),
		Entry("Alt types nothing", engine.AltModifier, "", []any{"keydown:a:falsefalsetruefalse", "keyup:a:falsefalsetruefalse"}),
		Entry("Meta types nothing", engine.MetaModifier, "", []any{"keydown:a:falsefalsefalsetrue", "keyup:a:falsefalsefalsetrue"}),
		Entry("Ctrl+Shift types nothing", engine.ControlModifier|engine.ShiftModifier, "", []any{"keydown:a:truetruefalsefalse", "keyup:a:truetruefalsefalse"}),
		Entry("Shift alone still types", engine.ShiftModifier, "a", []any{"keydown:a:truefalsefalsefalse", "keypress:a:truefalsefalsefalse", "keyup:a:truefalsefalsefalse"}),
	)

	DescribeTable("the events a typed key produces",
		func(ctx SpecContext, selector string, keys string, value string, events []any) {
			fixtures := httptest.NewServer(http.FileServer(http.Dir("../fixtures")))
			DeferCleanup(fixtures.Close)
			session, err := browser.OpenSession(ctx)
			Expect(err).NotTo(HaveOccurred())
			DeferCleanup(session.Close)
			Expect(session.Navigate(ctx, fixtures.URL+"/key_events.html")).To(Succeed())

			Expect(session.TypeWith(ctx, engine.CSS(selector), keys, engine.KeyboardOptions{Mode: engine.Fast})).To(Succeed())

			Expect(session.Evaluate(ctx, `[...document.querySelectorAll("#events li")].map(li => li.innerText)`)).To(Equal(events))
			typed, err := session.Value(ctx, engine.CSS(selector))
			Expect(err).NotTo(HaveOccurred())
			Expect(typed.Value).To(Equal(value))
		},
		Entry("a cancelled Enter types nothing", "#cancels-enter", "\r", "", []any{"keydown:Enter", "keyup:Enter"}),
		Entry("a cancelled printable key types nothing", "#cancels-every-key", "a", "", []any{"keydown:a", "keyup:a"}),
		Entry("the key after a cancelled one still types", "#cancels-enter", "\ra", "a", []any{"keydown:Enter", "keyup:Enter", "keydown:a", "keypress:a", "beforeinput:insertText", "input:insertText", "keyup:a"}),
		Entry("an uncancelled Enter types a newline", "#plain-textarea", "\r", "\n", []any{"keydown:Enter", "keypress:Enter", "beforeinput:insertLineBreak", "input:insertLineBreak", "keyup:Enter"}),
		Entry("an uncancelled printable key types itself", "#plain-textarea", "a", "a", []any{"keydown:a", "keypress:a", "beforeinput:insertText", "input:insertText", "keyup:a"}),
		Entry("Enter submits a single-input form", "#solo-input", "\r", "", []any{"keydown:Enter", "keypress:Enter", "beforeinput:insertLineBreak", "submit", "keyup:Enter"}),
	)

	It("rejects invalid typed options before dispatch", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)
		Expect(session.ClickWith(ctx, engine.CSS("#action"), engine.ClickOptions{Count: 0})).To(MatchError(ContainSubstring("click count must be positive")))
		_, err := session.TextByMode(ctx, engine.CSS("#action"), engine.TextMode("script"))
		Expect(err).To(MatchError(ContainSubstring("unsupported text mode")))
		Expect(session.Select(ctx, engine.CSS("#selection"), engine.Selection{Start: 5, End: 2, Range: true})).To(MatchError(ContainSubstring("selection end")))
	})

	It("reads computed style on a pseudo-element, and refuses everything else on one", func(ctx SpecContext) {
		fixtures := httptest.NewServer(http.FileServer(http.Dir("../fixtures")))
		DeferCleanup(fixtures.Close)
		session, err := browser.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.Navigate(ctx, fixtures.URL+"/pseudo_elements.html")).To(Succeed())

		card := engine.CSS("#card")
		color, err := session.ComputedStyle(ctx, card.PseudoElement("::before"), "color")
		Expect(err).NotTo(HaveOccurred())
		Expect(color.Value).To(Equal("rgb(255, 0, 0)"))
		width, err := session.ComputedStyleNumber(ctx, card.PseudoElement("::before"), "width")
		Expect(err).NotTo(HaveOccurred())
		Expect(width.Value).To(BeNumerically("==", 12))
		_, err = session.SameComputedStyle(ctx, card.PseudoElement("::after"), card, []engine.StylePair{engine.SameStyle("color")})
		Expect(err).NotTo(HaveOccurred())
		_, err = session.SameComputedStyle(ctx, card, card.PseudoElement("::before"), []engine.StylePair{engine.SameStyle("color")})
		Expect(err).To(MatchError(ContainSubstring("computed style differs")))
		Expect(engine.CSS(".tile").Nth(1).PseudoElement("::before").Description()).To(Equal(`locator(".tile").nth(1).pseudoElement("::before")`))

		for name, run := range map[string]func() error{
			"click": func() error { return session.Click(ctx, card.PseudoElement("::before")) },
			"count": func() error { _, err := session.Count(ctx, card.PseudoElement("::before")); return err },
			"within": func() error {
				_, err := session.Count(ctx, engine.CSS("div").Within(card.PseudoElement("::before")))
				return err
			},
			"nested": func() error {
				_, err := session.SameComputedStyle(ctx, card, engine.CSS("#plain").Containing(card.PseudoElement("::before")), []engine.StylePair{engine.SameStyle("color")})
				return err
			},
		} {
			err := run()
			Expect(err).To(MatchError(ContainSubstring("::before is a pseudo-element, which only the computed-style methods can read")), name)
			Expect(engine.IsFatal(err)).To(BeTrue(), "%s: no amount of polling makes a pseudo-element an element", name)
		}
	})

	It("refuses a selector that can never work in a tab query, a missing screenshot subject's mask, and a comparison, before waiting on anything", func(ctx SpecContext) {
		fixtures := httptest.NewServer(http.FileServer(http.Dir("../fixtures")))
		DeferCleanup(fixtures.Close)
		session, err := browser.OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(session.Close)
		Expect(session.Navigate(ctx, fixtures.URL+"/pseudo_elements.html")).To(Succeed())

		pseudo := engine.CSS("#card").PseudoElement("::before")
		missing := engine.CSS("#missing")
		slow := engine.PollPolicy{Timeout: 10 * time.Second, Interval: 5 * time.Millisecond}
		root := GinkgoT().TempDir()
		started := time.Now()
		for name, run := range map[string]func() error{
			"a tab query with no tab to ask": func() error {
				_, err := session.WaitForTab(ctx, engine.TabQuery{SpawnedOnly: true, HasElement: &pseudo}, slow)
				return err
			},
			"a page capture with a pseudo-element mask": func() error {
				_, err := session.CapturePageScreenshot(ctx, engine.ScreenshotCaptureOptions{Masks: []engine.Selector{pseudo}})
				return err
			},
			"a missing subject with a pseudo-element mask": func() error {
				_, err := session.CaptureElementScreenshot(ctx, missing, engine.ScreenshotCaptureOptions{Masks: []engine.Selector{engine.CSS("#card"), pseudo}})
				return err
			},
			"a missing subject in a comparison with a pseudo-element mask": func() error {
				_, err := session.CompareScreenshot(ctx, "missing", engine.ElementScreenshotTarget(missing), engine.VisualOptions{
					BaselineDir: filepath.Join(root, "baselines"), ArtifactDir: filepath.Join(root, "artifacts"),
					Masks: []engine.Selector{pseudo},
				})
				return err
			},
		} {
			err := run()
			Expect(err).To(MatchError(ContainSubstring("::before is a pseudo-element, which only the computed-style methods can read")), name)
			Expect(engine.IsFatal(err)).To(BeTrue(), name)
		}
		Expect(time.Since(started)).To(BeNumerically("<", 5*time.Second))
	})

	It("refuses to run a selector with an invalid pseudo-element name", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)
		_, err := session.ComputedStyle(ctx, engine.CSS("button").PseudoElement("before"), "color")
		Expect(err).To(MatchError(ContainSubstring(`PseudoElement requires a name starting with "::", got "before"`)))
	})

	It("refuses to run a selector with an invalid attribute filter", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)
		_, err := session.Count(ctx, engine.CSS("button").HavingAttribute(""))
		Expect(err).To(MatchError(ContainSubstring("HavingAttribute requires an attribute name")))
		_, err = session.Count(ctx, engine.CSS("button").HavingAttribute("id", "action", "other"))
		Expect(err).To(MatchError(ContainSubstring("HavingAttribute takes at most one value, got 2")))
		count, err := session.Count(ctx, engine.CSS("button").HavingAttribute("id", ""))
		Expect(err).NotTo(HaveOccurred())
		Expect(count.Value).To(BeNumerically("==", 0), "an explicit empty value is valid and matches only an empty attribute")
	})

	It("refuses an invalid attribute filter on any selector a call takes, not only the one it runs against", func(ctx SpecContext) {
		session := openDOMSurfaceSession(ctx)
		good := engine.CSS("#action")
		bad := engine.CSS("button").HavingAttribute("")
		refused := ContainSubstring("HavingAttribute requires an attribute name")

		_, err := session.BoundingBoxes(ctx, []engine.Selector{good, bad}, nil)
		Expect(err).To(MatchError(refused), "a later box slot")
		_, err = session.BoundingBoxes(ctx, []engine.Selector{good, good, bad}, []int{2})
		Expect(err).To(MatchError(refused), "an all-matches slot")
		_, err = session.GapBetween(ctx, good, bad)
		Expect(err).To(MatchError(refused), "the other side of a gap")
		_, err = session.RelativeBoxes(ctx, good, bad)
		Expect(err).To(MatchError(refused), "the other side of a pair")
		_, err = session.GeometryRelation(ctx, good, bad, engine.Above)
		Expect(err).To(MatchError(refused), "the other side of a relation")
		_, err = session.OffsetWithin(ctx, good, bad)
		Expect(err).To(MatchError(refused), "an offset container")
		_, err = session.DocumentOrder(ctx, good, bad)
		Expect(err).To(MatchError(refused), "the other side of a document order")
		_, err = session.SameComputedStyle(ctx, good, bad, []engine.StylePair{engine.SameStyle("color")})
		Expect(err).To(MatchError(refused), "the other element of a style comparison")
		Expect(session.FastDragTo(ctx, good, bad)).To(MatchError(refused), "a drag target")
		Expect(session.ScrollIntoView(ctx, good, engine.ScrollIntoViewOptions{Container: bad})).To(MatchError(refused), "a scroll container")
		_, err = session.CaptureElementScreenshot(ctx, good, engine.ScreenshotCaptureOptions{Masks: []engine.Selector{bad}})
		Expect(err).To(MatchError(refused), "a screenshot mask")
		_, err = session.CaptureElementScreenshot(ctx, bad, engine.ScreenshotCaptureOptions{})
		Expect(err).To(MatchError(refused), "a screenshot subject")
		_, err = session.SetUpload(ctx, bad, []string{"unused"})
		Expect(err).To(MatchError(refused), "an upload input")

		// the valid selector in the same position still works
		_, err = session.BoundingBoxes(ctx, []engine.Selector{good, good}, nil)
		Expect(err).NotTo(HaveOccurred())
	})
})

func openDOMSurfaceSession(ctx context.Context) *engine.Session {
	GinkgoHelper()
	session, err := browser.OpenSession(ctx)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(session.Close)
	Expect(session.Navigate(ctx, server.URL+"/dom-surface")).To(Succeed())
	return session
}
