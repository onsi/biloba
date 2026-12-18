package biloba_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/formatter"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
	"github.com/onsi/gomega/gbytes"
	"github.com/onsi/gomega/ghttp"
)

func TestBiloba(t *testing.T) {
	gt = newBilobaT(GinkgoT())
	gt.showAlways = true
	RegisterFailHandler(Fail)
	RunSpecs(t, "Biloba Suite")
}

var ginkgoFormatter = formatter.New(formatter.ColorModePassthrough)

var b *biloba.Biloba
var gt *bilobaT
var fixtureServer string

// crossOriginFixtureServer serves the same fixtures from another port: a different origin on the same
// site, which is what a cross-origin iframe spec needs to embed.
var crossOriginFixtureServer string
var failures []string

// chromeNotNeeded reports whether the configured label filter rules out every spec that needs a
// browser, in which case the suite neither resolves, installs, starts nor connects to Chrome.
//
// This relies on `no-browser` being the only Ginkgo label any spec in this suite carries: a filter
// that rejects an unlabelled spec therefore rejects every browser spec, and only browser-free specs
// can run.  It must be revisited if browser specs ever get a label of their own.
func chromeNotNeeded() bool {
	return !Labels{}.MatchesLabelFilter(GinkgoLabelFilter())
}

var _ = SynchronizedBeforeSuite(func() {
	if chromeNotNeeded() {
		return
	}
	// Biloba's own suite runs in the default (pragmatic) chrome-headless-shell mode and
	// auto-installs the binary so a fresh checkout / CI runs zero-config. Setting
	// BILOBA_TEST_HIGH_FIDELITY exercises the full ("new") headless Chrome path instead
	// (used by the high-fidelity CI lane).
	opts := []biloba.SpinUpOption{biloba.AutoInstallHeadlessShell()}
	if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
		// Chrome's sandbox needs unprivileged user namespaces, which Ubuntu 23.10+ restricts
		// through AppArmor, per binary.  Relaxing apparmor_restrict_unprivileged_userns in CI
		// covers most Chrome installs but not every AppArmor profile.  High-fidelity is about
		// rendering realism, not sandbox realism, so --no-sandbox here is harmless.
		opts = []biloba.SpinUpOption{biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.NoSandbox)}
	}
	biloba.SpinUpChrome(gt, opts...)
	// gt captures Fatal/Fatalf instead of aborting (so specs can assert on Biloba
	// failures), which means a genuine spin-up failure here would otherwise be
	// swallowed - leaving every spec to nil-deref on a nil b. Surface it loudly.
	Ω(gt.failures).Should(BeEmpty(), "SpinUpChrome failed during suite setup")
}, func() {
	// Pin the shared b to interactive ("human") mode so its failure-artifact defaults are
	// deterministic regardless of where the suite runs. Biloba auto-flips to text-friendly
	// artifacts (outlines on, inline off, screenshots to disk) under CI or an AI agent - and this
	// very suite is often run under both - which would otherwise change the baseline the
	// inline-imgcat specs assert against. Specs that exercise automation mode opt in locally via
	// biloba.SetAutomationDetectedForTest.
	biloba.SetAutomationDetectedForTest(func() bool { return false })
	// Under a label filter that rules out browser specs there is no Chrome to connect to, and b stays nil.
	if !chromeNotNeeded() {
		b = biloba.ConnectToChrome(gt) //, biloba.BilobaConfigDebugLogging())
		Ω(gt.failures).Should(BeEmpty(), "ConnectToChrome failed during suite setup")
		Ω(b).ShouldNot(BeNil())
	}
	ServeFixtures()

	// Gomega's 1s default is too tight for this suite. Every bare Eventually here is guarding a
	// browser round-trip, and the heaviest of them - a response-stage interception - pauses the
	// request twice (request stage, a CDP ContinueRequest(WithInterceptResponse), the real fetch,
	// then the response stage). hold.Await() always budgeted 30s for that chain, but every other
	// wait on it silently inherited 1s, so the first held response got 30s and the second got 1s for
	// identical work. Under the full-headless lane at -p that chain can exceed 1s, which flaked the
	// network, download, and interception-cache specs - always with "Timed out after 1.00s".
	//
	// This costs nothing: the ~180 specs that assert a Biloba call *fails* fail fast on their own
	// (an explicit b.WithTimeout, a config guard, or Gomega's StopTrying), so they never burn the
	// default. Measured suite runtime is unchanged at 1s vs 5s vs 10s.
	SetDefaultEventuallyTimeout(10 * time.Second)
})

var _ = BeforeEach(func() {
	gt.reset()
	if matches, _ := CurrentSpecReport().MatchesLabelFilter("!no-browser"); matches {
		if b == nil {
			Fail("the label filter ruled out Chrome, but this spec needs it: label a spec no-browser only if it never touches b")
		}
		b.Prepare()
	}
}, OncePerOrdered)

var _ = AfterEach(func() {
	Ω(gt.failures).Should(BeEmpty(), func() string { return "Did you forget to call ExpectFailures?" + leakedSpecNote() })
})

// leakedSpec is the last spec on this process whose node outlived its timeout's grace period.  Ginkgo
// can't stop a goroutine, so it moves on and leaves the node running; any Biloba call still going in
// it records its failure into the shared gt while a later spec runs, and that spec gets charged with
// it.  Nothing in the failure itself can say where it came from (the shared b's gt is the same object
// for every spec), so the harness names the leaked spec whenever a later one fails on unexpected
// Biloba failures.  The fix for the leaking spec is to bind its Biloba calls to the spec's ctx
// (WithContext), which makes them return within the grace period, and to give any Biloba it connects
// itself (ConnectToChrome takes no context) a bilobaT of its own.
var leakedSpec struct {
	text string
	at   time.Time
}

var _ = ReportAfterEach(func(report SpecReport) {
	if b == nil && report.State.Is(types.SpecStatePanicked) {
		fmt.Fprintln(GinkgoWriter, "Chrome was skipped by the label filter, so b is nil: a spec labelled no-browser that touches b, or ConnectToChrome, panics like this.  Drop the label from the spec.")
	}
	for _, progressReport := range report.ProgressReports {
		// Ginkgo's own wording for a node that did not exit within its grace period
		if strings.Contains(progressReport.Message, "failed to exit in time") {
			leakedSpec.text, leakedSpec.at = report.FullText(), report.EndTime
		}
	}
})

func leakedSpecNote() string {
	if leakedSpec.text == "" {
		return ""
	}
	return fmt.Sprintf("\n\nNote: %q timed out and was left running on this process %s before this spec started.  A Biloba call still running there records its failure into whichever spec is current, so some of these may be its.",
		leakedSpec.text, CurrentSpecReport().StartTime.Sub(leakedSpec.at).Round(time.Millisecond))
}

func ExpectFailures(expectedFailures ...any) {
	GinkgoHelper()
	matchers := []any{}
	for _, failure := range expectedFailures {
		matchers = append(matchers, matcherOrEqual(failure))
	}
	Expect(gt.failures).To(ConsistOf(matchers...), leakedSpecNote)
	gt.failures = []string{}
}

type bilobaT struct {
	ginkgoT  biloba.GinkgoTInterface
	buffer   *gbytes.Buffer
	failures []string
	// failed makes Failed() report true, for a spec that checks what Biloba does on a failed spec
	// without failing; reportEntries records the names of the report entries Biloba adds.
	failed        bool
	reportEntries []string
	// alwaysShown records the report entries Biloba asks Ginkgo to show whatever the verbosity.
	// showAlways also passes them on to Ginkgo: only the suite's own gt sets it, so the notice
	// SpinUpChrome gives is shown, while a throwaway bilobaT keeps its entries to itself.
	alwaysShown []string
	// alwaysShownValues records each such entry's value: the arguments after its name that are
	// neither a code location nor a visibility.
	alwaysShownValues []any
	showAlways        bool
	// onFailure records the callbacks Biloba registers with DeferOnFailure (they are also passed on
	// to Ginkgo), so a spec can run one against a page it controls.
	onFailure []func(context.Context)
}

func newBilobaT(ginkgoT biloba.GinkgoTInterface) *bilobaT {
	return &bilobaT{
		ginkgoT:  ginkgoT,
		buffer:   gbytes.NewBuffer(),
		failures: []string{},
	}
}
func (b *bilobaT) reset() {
	Ω(b.buffer.Clear()).Should(Succeed())
	b.failures = []string{}
	b.failed = false
	b.reportEntries = nil
	b.alwaysShown = nil
	b.alwaysShownValues = nil
	b.onFailure = nil
}

func (b *bilobaT) Name() string { return b.ginkgoT.Name() }
func (b *bilobaT) Helper()      { types.MarkAsHelper(1) }
func (b *bilobaT) Logf(format string, args ...interface{}) {
	fmt.Fprintf(b.buffer, format, args...)
	GinkgoWriter.Printf(format+"\n", args...)
}
func (b *bilobaT) Fatal(args ...interface{}) { b.failures = append(b.failures, fmt.Sprintln(args...)) }
func (b *bilobaT) Fatalf(format string, args ...interface{}) {
	b.failures = append(b.failures, fmt.Sprintf(format, args...))
}
func (b *bilobaT) TempDir() string { return b.ginkgoT.TempDir() }
func (b *bilobaT) Failed() bool    { return b.failed || b.ginkgoT.Failed() }

func (b *bilobaT) GinkgoRecover()           { b.ginkgoT.GinkgoRecover() }
func (b *bilobaT) DeferCleanup(args ...any) { b.ginkgoT.DeferCleanup(args...) }
func (b *bilobaT) DeferOnFailure(args ...any) {
	if callback, ok := args[0].(func(context.Context)); ok {
		b.onFailure = append(b.onFailure, callback)
	}
	b.ginkgoT.DeferOnFailure(args...)
}
func (b *bilobaT) Print(args ...any) {
	fmt.Fprint(b.buffer, args...)
	GinkgoWriter.Print(args...)
}
func (b *bilobaT) Printf(format string, args ...any) {
	fmt.Fprintf(b.buffer, format, args...)
	GinkgoWriter.Printf(format, args...)
}
func (b *bilobaT) Println(args ...interface{}) {
	fmt.Fprintln(b.buffer, args...)
	GinkgoWriter.Println(args...)
}
func (b *bilobaT) F(format string, args ...any) string {
	return ginkgoFormatter.F(format, args...)
}
func (b *bilobaT) Fi(indentation uint, format string, args ...any) string {
	return ginkgoFormatter.Fi(indentation, format, args...)
}
func (b *bilobaT) Fiw(indentation uint, maxWidth uint, format string, args ...any) string {
	return ginkgoFormatter.Fiw(indentation, maxWidth, format, args...)
}
func (b *bilobaT) AddReportEntryVisibilityFailureOrVerbose(name string, args ...any) {
	b.reportEntries = append(b.reportEntries, name)
	b.ginkgoT.AddReportEntryVisibilityFailureOrVerbose(name, args...)
}
func (b *bilobaT) AddReportEntryVisibilityAlways(name string, args ...any) {
	b.alwaysShown = append(b.alwaysShown, name)
	for _, arg := range args {
		switch arg.(type) {
		case types.CodeLocation, types.ReportEntryVisibility:
		default:
			b.alwaysShownValues = append(b.alwaysShownValues, arg)
		}
	}
	if reporter, ok := b.ginkgoT.(interface {
		AddReportEntryVisibilityAlways(name string, args ...any)
	}); ok && b.showAlways {
		reporter.AddReportEntryVisibilityAlways(name, args...)
	}
}

// announceChrome only reaches Ginkgo's report if what GinkgoT() returns still has this method; without it
// SpinUpChrome quietly falls back to the GinkgoWriter, which a passing suite-setup node hides.
var _ interface {
	AddReportEntryVisibilityAlways(name string, args ...any)
} = FullGinkgoTInterface(nil)

func (b *bilobaT) ParallelProcess() int {
	return b.ginkgoT.ParallelProcess()
}
func (b *bilobaT) ParallelTotal() int {
	return b.ginkgoT.ParallelTotal()
}
func (b *bilobaT) AttachProgressReporter(f func() string) func() {
	return b.ginkgoT.AttachProgressReporter(f)
}
func (b *bilobaT) RenderTimeline() string {
	return b.ginkgoT.RenderTimeline()
}

func matcherOrEqual(expected interface{}) OmegaMatcher {
	var matcher OmegaMatcher
	switch v := expected.(type) {
	case OmegaMatcher:
		matcher = v
	default:
		matcher = Equal(v)
	}
	return matcher
}

func ServeFixtures() {
	fixtureServer = newFixtureServer()
	crossOriginFixtureServer = newFixtureServer()
}

func newFixtureServer() string {
	s := ghttp.NewServer()
	s.RouteToHandler("GET", regexp.MustCompile(`^/held$`), func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	// /status/500 answers with that status; /redirect/api/users answers 302 to /api/users
	s.RouteToHandler("GET", regexp.MustCompile(`^/status/\d+$`), func(w http.ResponseWriter, r *http.Request) {
		code, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/status/"))
		w.WriteHeader(code)
	})
	// /hang never answers: it holds the request until the browser gives up on it
	s.RouteToHandler("GET", regexp.MustCompile(`^/hang$`), func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	// /cached/<anything> answers with a fresh value the browser may cache for an hour
	s.RouteToHandler("GET", regexp.MustCompile(`^/cached/.+$`), func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "max-age=3600")
		fmt.Fprintf(w, "%d", time.Now().UnixNano())
	})
	s.RouteToHandler("GET", regexp.MustCompile(`^/redirect/.+$`), func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/"+strings.TrimPrefix(r.URL.Path, "/redirect/"), http.StatusFound)
	})
	s.RouteToHandler("GET", regexp.MustCompile(`^/[\w.\-]*$`), func(w http.ResponseWriter, r *http.Request) {
		fname := strings.Trim(r.URL.Path, "/")
		fixture, err := os.ReadFile("./fixtures/" + fname)
		if err != nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(fixture)
	})
	// a tiny JSON API used by the network specs to exercise observation/idle/stubbing
	apiHandler := func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "slow") {
			time.Sleep(300 * time.Millisecond)
		}
		if strings.Contains(r.URL.Path, "empty") {
			// a 202 with no body, like a fire-and-forget POST
			w.WriteHeader(http.StatusAccepted)
			return
		}
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"path":   r.URL.Path,
			"method": r.Method,
			"body":   string(body),
		})
	}
	s.RouteToHandler("GET", regexp.MustCompile(`/api/.*`), apiHandler)
	s.RouteToHandler("POST", regexp.MustCompile(`/api/.*`), apiHandler)
	s.RouteToHandler("POST", regexp.MustCompile(`^/observed$`), apiHandler)
	DeferCleanup(s.Close)
	return s.URL()
}
