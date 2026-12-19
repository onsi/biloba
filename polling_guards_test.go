package biloba_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/types"
)

// These specs exercise the four-bucket config enforcement: snapshot reads and one-shot mutations
// reject every poll-config knob, while the waiting commands (Navigate, screenshots) accept
// WithTimeout/WithContext (and honor them) but reject WithPolling/Immediate.  Each guard fails the
// spec via gt - which the test harness captures - so we assert with ExpectFailures.
var _ = Describe("Bucket-guard config enforcement", func() {
	BeforeEach(func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
	})

	Describe("snapshot reads (Cat 3) reject all config", func() {
		It("rejects every knob on a 3a primitive (HasElement), naming the method and knob", func() {
			b.WithTimeout(time.Second).HasElement("#hello")
			ExpectFailures(ContainSubstring("HasElement does not support WithTimeout"))

			b.WithPolling(time.Second).HasElement("#hello")
			ExpectFailures(ContainSubstring("HasElement does not support WithPolling"))

			b.WithContext(context.Background()).HasElement("#hello")
			ExpectFailures(ContainSubstring("HasElement does not support WithContext"))

			b.Immediate().HasElement("#hello")
			ExpectFailures(ContainSubstring("HasElement does not support Immediate"))
		})

		It("rejects config on a 3b snapshot getter (CurrentPropertyForEach)", func() {
			b.Immediate().CurrentPropertyForEach("#hello", "tagName")
			ExpectFailures(ContainSubstring("CurrentPropertyForEach does not support Immediate"))
		})

		It("rejects config on a 3a storage snapshot (GetAll)", func() {
			b.WithTimeout(time.Second).LocalStorage().GetAll()
			ExpectFailures(ContainSubstring("localStorage.GetAll does not support WithTimeout"))
		})
	})

	Describe("value-label reads", func() {
		BeforeEach(func() {
			b.Navigate(fixtureServer + "/select_labels.html")
			Eventually("#model").Should(b.Exist())
		})

		It("honors every knob on the polling getter (GetValueLabel)", func() {
			Expect(b.WithTimeout(time.Second).WithPolling(10 * time.Millisecond).GetValueLabel("#model")).To(Equal("Sonnet 4.6"))
			Expect(b.Immediate().GetValueLabel("#model")).To(Equal("Sonnet 4.6"))
			b.WithTimeout(60 * time.Millisecond).GetValueLabel("#non-existing")
			ExpectFailures(ContainSubstring("Timed out after"))
		})

		It("rejects every knob on the snapshot (CurrentValueLabelForEach), as on CurrentValueForEach", func() {
			b.WithTimeout(time.Second).CurrentValueForEach(".pick")
			ExpectFailures(ContainSubstring("CurrentValueForEach does not support WithTimeout"))
			b.WithTimeout(time.Second).CurrentValueLabelForEach(".pick")
			ExpectFailures(ContainSubstring("CurrentValueLabelForEach does not support WithTimeout"))
			b.Immediate().CurrentValueLabelForEach(".pick")
			ExpectFailures(ContainSubstring("CurrentValueLabelForEach does not support Immediate"))
		})

		It("rejects every knob on the bare matcher (HaveValueLabel)", func() {
			b.WithTimeout(time.Second).HaveValueLabel("Haiku")
			ExpectFailures(ContainSubstring("HaveValueLabel(...) returns a matcher"))
			b.WithPolling(time.Second).HaveValueLabel("Haiku")
			ExpectFailures(ContainSubstring("HaveValueLabel(...) returns a matcher"))
			b.WithContext(context.Background()).HaveValueLabel("Haiku")
			ExpectFailures(ContainSubstring("HaveValueLabel(...) returns a matcher"))
			b.Immediate().HaveValueLabel("Haiku")
			ExpectFailures(ContainSubstring("HaveValueLabel(...) returns a matcher"))
		})

		It("leaves a configuration-free HaveValueLabel working", func() {
			Expect("#model").To(b.HaveValueLabel("Sonnet 4.6"))
		})
	})

	Describe("snapshot actions (Cat 4) reject all config", func() {
		It("rejects config on a *Immediately action (ClickEachImmediately)", func() {
			b.WithPolling(time.Second).ClickEachImmediately("#non-existing")
			ExpectFailures(ContainSubstring("ClickEachImmediately does not support WithPolling"))
		})
	})

	Describe("one-shot mutations (Cat 5b) reject all config", func() {
		It("rejects config on a pure mutation (SetWindowSize)", func() {
			b.WithTimeout(time.Second).SetWindowSize(640, 480)
			ExpectFailures(ContainSubstring("SetWindowSize does not support WithTimeout"))
		})

		It("rejects config on a storage mutation (Set)", func() {
			b.Immediate().LocalStorage().Set("k", "v")
			ExpectFailures(ContainSubstring("localStorage.Set does not support Immediate"))
		})
	})

	Describe("Run/RunAsync sit outside the polling model and reject all config", func() {
		It("rejects config on Run", func() {
			b.Immediate().Run("1+1")
			ExpectFailures(ContainSubstring("Run does not support Immediate"))
		})

		It("rejects config on RunAsync", func() {
			b.WithPolling(time.Second).RunAsync("return 1+1")
			ExpectFailures(ContainSubstring("RunAsync does not support WithPolling"))
		})
	})

	Describe("waiting commands (Cat 5a) honor WithTimeout/WithContext and reject WithPolling/Immediate", func() {
		It("rejects WithPolling and Immediate on Navigate but allows WithTimeout/WithContext", func() {
			// WithPolling/Immediate are hard errors.  (After the captured guard failure the navigation
			// still proceeds against a healthy fixture, which succeeds and adds no further failure.)
			b.WithPolling(time.Second).Navigate(fixtureServer + "/nav-a.html")
			ExpectFailures(ContainSubstring("Navigate does not support WithPolling"))

			b.Immediate().Navigate(fixtureServer + "/nav-a.html")
			ExpectFailures(ContainSubstring("Navigate does not support Immediate"))

			// WithTimeout/WithContext are allowed and must NOT raise a guard failure.
			b.WithTimeout(10 * time.Second).WithContext(context.Background()).Navigate(fixtureServer + "/nav-a.html")
			Eventually("body a").Should(b.Exist())
		})

		It("rejects WithPolling/Immediate on a screenshot command", func() {
			b.WithPolling(time.Second).CaptureScreenshot()
			ExpectFailures(ContainSubstring("CaptureScreenshot does not support WithPolling"))

			b.Immediate().CaptureScreenshot()
			ExpectFailures(ContainSubstring("CaptureScreenshot does not support Immediate"))
		})

		It("actually honors a short WithTimeout, bounding a wedged navigation", func() {
			// A server that accepts the connection but never responds wedges chromedp.Navigate on the load
			// event.  WithTimeout must override the generous navigationTimeout default so the call fails
			// promptly with the overridden deadline in the message.
			block := make(chan struct{})
			hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-block:
				case <-r.Context().Done():
				}
			}))
			DeferCleanup(func() {
				close(block)
				hang.Close()
			})

			start := time.Now()
			b.WithTimeout(300 * time.Millisecond).Navigate(hang.URL)
			Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
			ExpectFailures(ContainSubstring("Timed out after 300ms navigating to " + hang.URL))
		})

		It("actually honors WithContext, aborting a navigation when the context is cancelled", func() {
			block := make(chan struct{})
			hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-block:
				case <-r.Context().Done():
				}
			}))
			DeferCleanup(func() {
				close(block)
				hang.Close()
			})

			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			start := time.Now()
			b.WithContext(ctx).Navigate(hang.URL)
			Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
			ExpectFailures(ContainSubstring("failed to navigate to " + hang.URL))
		})
	})
})

var _ = Describe("Bucket-guard regression: clean calls are unaffected", func() {
	// A guard with no knob set is a no-op, so the ordinary (config-free) call paths keep working.
	It("leaves a config-free snapshot, mutation, and waiting command working", func() {
		b.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(b.Exist())
		Expect(b.HasElement("#hello")).To(BeTrue())
		b.LocalStorage().Set("k", "v")
		Expect(b.LocalStorage().GetAll()).To(HaveKeyWithValue("k", "v"))
		Expect(b.CaptureScreenshot()).NotTo(BeEmpty())
	})
})

// bareMatchers lists, by name, a constructor thunk for every exported *Biloba method that returns a
// Gomega matcher (or a type implementing one, like *ValueMatcher or the *Query refinements).  The
// "completeness" spec below reflects over *Biloba and fails if a matcher-returning method is missing
// here, so a new matcher cannot ship without both a b.guardBareMatcher call and a table entry.
//
// The dual methods (Click, SetValue, Type, ...) appear too: they return a matcher only in their
// under-applied form, so each thunk passes the under-applied arguments.  Their fully-applied forms
// poll and honor the knobs, and are covered by the polling specs elsewhere.
var bareMatchers = map[string]func(b *biloba.Biloba){
	"BeAbove":                  func(b *biloba.Biloba) { b.BeAbove("#other") },
	"BeBelow":                  func(b *biloba.Biloba) { b.BeBelow("#other") },
	"BeChecked":                func(b *biloba.Biloba) { b.BeChecked() },
	"BeClickable":              func(b *biloba.Biloba) { b.BeClickable() },
	"BeEnabled":                func(b *biloba.Biloba) { b.BeEnabled() },
	"BeFocused":                func(b *biloba.Biloba) { b.BeFocused() },
	"BeFollowedBy":             func(b *biloba.Biloba) { b.BeFollowedBy("#other") },
	"BeInViewport":             func(b *biloba.Biloba) { b.BeInViewport() },
	"BeLeftOf":                 func(b *biloba.Biloba) { b.BeLeftOf("#other") },
	"BeNetworkIdle":            func(b *biloba.Biloba) { b.BeNetworkIdle() },
	"BePrecededBy":             func(b *biloba.Biloba) { b.BePrecededBy("#other") },
	"BeRightOf":                func(b *biloba.Biloba) { b.BeRightOf("#other") },
	"BeVisible":                func(b *biloba.Biloba) { b.BeVisible() },
	"Blur":                     func(b *biloba.Biloba) { b.Blur() },
	"Click":                    func(b *biloba.Biloba) { b.Click() },
	"CookieMatching":           func(b *biloba.Biloba) { b.CookieMatching("name") },
	"DblClick":                 func(b *biloba.Biloba) { b.DblClick() },
	"DownloadMatching":         func(b *biloba.Biloba) { b.DownloadMatching("report.csv") },
	"DragTo":                   func(b *biloba.Biloba) { b.DragTo("#other") },
	"EachBeEnabled":            func(b *biloba.Biloba) { b.EachBeEnabled() },
	"EachBeVisible":            func(b *biloba.Biloba) { b.EachBeVisible() },
	"EachHaveClass":            func(b *biloba.Biloba) { b.EachHaveClass("x") },
	"EachHaveInnerText":        func(b *biloba.Biloba) { b.EachHaveInnerText("x") },
	"EachHaveProperty":         func(b *biloba.Biloba) { b.EachHaveProperty("id", "x") },
	"EachHaveTextContent":      func(b *biloba.Biloba) { b.EachHaveTextContent("x") },
	"Encloses":                 func(b *biloba.Biloba) { b.Encloses("#other") },
	"EvaluateTo":               func(b *biloba.Biloba) { b.EvaluateTo(1) },
	"Exist":                    func(b *biloba.Biloba) { b.Exist() },
	"Focus":                    func(b *biloba.Biloba) { b.Focus() },
	"FrameMatching":            func(b *biloba.Biloba) { b.FrameMatching() },
	"HaveAttribute":            func(b *biloba.Biloba) { b.HaveAttribute("id", "x") },
	"HaveBoundingBox":          func(b *biloba.Biloba) { b.HaveBoundingBox(Not(BeNil())) },
	"HaveBoundingBoxes":        func(b *biloba.Biloba) { b.HaveBoundingBoxes(Not(BeNil())) },
	"HaveClass":                func(b *biloba.Biloba) { b.HaveClass("x") },
	"HaveComputedStyle":        func(b *biloba.Biloba) { b.HaveComputedStyle("color", "x") },
	"HaveComputedStyleNumeric": func(b *biloba.Biloba) { b.HaveComputedStyleNumeric("width", 1) },
	"HaveCookie":               func(b *biloba.Biloba) { b.HaveCookie("name") },
	"HaveCount":                func(b *biloba.Biloba) { b.HaveCount(1) },
	"HaveDistinctCount":        func(b *biloba.Biloba) { b.HaveDistinctCount("id", 1) },
	"HaveDownloaded":           func(b *biloba.Biloba) { b.HaveDownloaded("report.csv") },
	"HaveFrame":                func(b *biloba.Biloba) { b.HaveFrame() },
	"HaveGapBetween":           func(b *biloba.Biloba) { b.HaveGapBetween("#other", 1) },
	"HaveInnerText":            func(b *biloba.Biloba) { b.HaveInnerText("x") },
	"HaveJSONAttribute":        func(b *biloba.Biloba) { b.HaveJSONAttribute("data-x", Equal(1)) },
	"HaveLocalStorageItem":     func(b *biloba.Biloba) { b.HaveLocalStorageItem("k", "v") },
	"HaveMadeRequest":          func(b *biloba.Biloba) { b.HaveMadeRequest("/x") },
	"HaveNothingFocused":       func(b *biloba.Biloba) { b.HaveNothingFocused() },
	"HaveNumCookies":           func(b *biloba.Biloba) { b.HaveNumCookies(1) },
	"HaveNumLocalStorageItems": func(b *biloba.Biloba) { b.HaveNumLocalStorageItems(1) },
	"HaveNumSessionStorageItems": func(b *biloba.Biloba) {
		b.HaveNumSessionStorageItems(1)
	},
	"HaveOffsetLeftWithin":    func(b *biloba.Biloba) { b.HaveOffsetLeftWithin("#other", 1) },
	"HaveOffsetTopWithin":     func(b *biloba.Biloba) { b.HaveOffsetTopWithin("#other", 1) },
	"HaveProperty":            func(b *biloba.Biloba) { b.HaveProperty("id", "x") },
	"HaveSameComputedStyleAs": func(b *biloba.Biloba) { b.HaveSameComputedStyleAs("#other", "color") },
	"HaveScreenshot":          func(b *biloba.Biloba) { b.HaveScreenshot("baseline") },
	"HaveScrollOffset":        func(b *biloba.Biloba) { b.HaveScrollOffset(Not(BeNil())) },
	"HaveSessionStorageItem":  func(b *biloba.Biloba) { b.HaveSessionStorageItem("k", "v") },
	"HaveSpawnedTab":          func(b *biloba.Biloba) { b.HaveSpawnedTab() },
	"HaveTab":                 func(b *biloba.Biloba) { b.HaveTab() },
	"HaveText":                func(b *biloba.Biloba) { b.HaveText("x") },
	"HaveTextContent":         func(b *biloba.Biloba) { b.HaveTextContent("x") },
	"HaveTitle":               func(b *biloba.Biloba) { b.HaveTitle("x") },
	"HaveURL":                 func(b *biloba.Biloba) { b.HaveURL("x") },
	"HaveValue":               func(b *biloba.Biloba) { b.HaveValue("x") },
	"HaveValueLabel":          func(b *biloba.Biloba) { b.HaveValueLabel("x") },
	"Hover":                   func(b *biloba.Biloba) { b.Hover() },
	"MatchColor":              func(b *biloba.Biloba) { b.MatchColor("#fff") },
	"MiddleClick":             func(b *biloba.Biloba) { b.MiddleClick() },
	"Overlaps":                func(b *biloba.Biloba) { b.Overlaps("#other") },
	"RequestMatching":         func(b *biloba.Biloba) { b.RequestMatching("/x") },
	"RightClick":              func(b *biloba.Biloba) { b.RightClick() },
	"ScrollIntoView":          func(b *biloba.Biloba) { b.ScrollIntoView() },
	"ScrollWheel":             func(b *biloba.Biloba) { b.ScrollWheel(0, 10) },
	"ScrollTo":                func(b *biloba.Biloba) { b.ScrollTo(b.ScrollTop(0)) },
	"ScrollBy":                func(b *biloba.Biloba) { b.ScrollBy(0, 10) },
	"SelectRange":             func(b *biloba.Biloba) { b.SelectRange(0, 1) },
	"SelectText":              func(b *biloba.Biloba) { b.SelectText() },
	"SetProperty":             func(b *biloba.Biloba) { b.SetProperty("id", "x") },
	"SetUpload":               func(b *biloba.Biloba) { b.SetUpload("./fixtures/dom.html") },
	"SetValue":                func(b *biloba.Biloba) { b.SetValue("x") },
	"TabMatching":             func(b *biloba.Biloba) { b.TabMatching() },
	"Tap":                     func(b *biloba.Biloba) { b.Tap() },
	"Type":                    func(b *biloba.Biloba) { b.Type("x") },
}

// pointerVerbs are the dual methods that guard under the lowercase verb they hand pointerInteraction,
// not under their own name.
var pointerVerbs = map[string]string{
	"Click":       "click",
	"DblClick":    "double-click",
	"RightClick":  "right-click",
	"MiddleClick": "middle-click",
	"Tap":         "tap",
	"Hover":       "hover",
}

var _ = Describe("Bare matchers reject every poll-config knob", func() {
	knobs := []struct {
		name  string
		apply func(*biloba.Biloba) *biloba.Biloba
	}{
		{"WithTimeout", func(b *biloba.Biloba) *biloba.Biloba { return b.WithTimeout(time.Second) }},
		{"WithPolling", func(b *biloba.Biloba) *biloba.Biloba { return b.WithPolling(time.Second) }},
		{"WithContext", func(b *biloba.Biloba) *biloba.Biloba { return b.WithContext(context.Background()) }},
		{"Immediate", func(b *biloba.Biloba) *biloba.Biloba { return b.Immediate() }},
	}

	names := make([]string, 0, len(bareMatchers))
	for name := range bareMatchers {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		construct := bareMatchers[name]
		It(name+" rejects every knob under its own name", func() {
			guardName := name
			if verb, ok := pointerVerbs[name]; ok {
				guardName = verb
			}
			for _, knob := range knobs {
				construct(knob.apply(b))
				// Exactly one failure, and under this method's own name: the harness's Fatalf does not stop
				// the call, so a method that lost its guard but delegates to a guarded one would still
				// fail under the delegate's name (or twice, if both guard).  A delegate's matcher is
				// built by an unguarded helper for that reason.
				Expect(gt.failures).NotTo(BeEmpty(), name+" did not reject "+knob.name)
				Expect(gt.failures[0]).To(And(
					HavePrefix(guardName+"(...) returns a matcher - configure the Eventually/Expect that polls it"),
					HaveSuffix(" with "+knob.name),
				), name+" must guard under its own name")
				Expect(gt.failures).To(HaveLen(1), name+" guards more than once: build a delegate's matcher without its guard")
				gt.failures = []string{}
			}
		})
	}

	It("accepts a config-free call", func() {
		for _, name := range names {
			bareMatchers[name](b)
		}
		ExpectFailures()
	})

	// This is what keeps the table from going stale: every exported *Biloba method whose return
	// type is (or implements) types.GomegaMatcher must have an entry above - and so, because the
	// table spec checks it, a guard - and every entry must name a method that still exists.
	It("covers every exported *Biloba method that returns a matcher", func() {
		matcherType := reflect.TypeOf((*types.GomegaMatcher)(nil)).Elem()
		tabType := reflect.TypeOf(b)
		found := []string{}
		for i := 0; i < tabType.NumMethod(); i++ {
			method := tabType.Method(i)
			for j := 0; j < method.Type.NumOut(); j++ {
				if method.Type.Out(j).Implements(matcherType) {
					found = append(found, method.Name)
					break
				}
			}
		}
		Expect(found).NotTo(BeEmpty())
		Expect(names).To(ConsistOf(found), "add a b.guardBareMatcher(...) call and a bareMatchers entry for each new matcher, or remove the stale entry")
	})
})
