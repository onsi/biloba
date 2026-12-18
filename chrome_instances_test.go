package biloba_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	"github.com/onsi/ginkgo/v2/types"
	. "github.com/onsi/gomega"
)

// chromeRunCounts is what a tool reading Ginkgo's JSON report gets out of the entry SpinUpChrome adds.
type chromeRunCounts struct {
	Instances         int `json:"instances"`
	ParallelProcesses int `json:"parallelProcesses"`
}

// readChromeReportEntry serializes a report entry the way Ginkgo's JSON report does and reads the
// counts back as a tool would: find the entry whose name starts with "Biloba: using ", then decode
// Value.AsJSON, a string inside Ginkgo's {AsJSON, Representation} envelope.
func readChromeReportEntry(name string, value any) chromeRunCounts {
	GinkgoHelper()
	entry := types.ReportEntry{Name: name, Visibility: types.ReportEntryVisibilityAlways, Value: types.WrapEntryValue(value)}
	serialized, err := json.Marshal(entry)
	Ω(err).ShouldNot(HaveOccurred())
	var decoded struct {
		Name  string
		Value struct{ AsJSON, Representation string }
	}
	Ω(json.Unmarshal(serialized, &decoded)).Should(Succeed())
	Ω(decoded.Name).Should(HavePrefix("Biloba: using "))
	var counts chromeRunCounts
	Ω(json.Unmarshal([]byte(decoded.Value.AsJSON), &counts)).Should(Succeed())
	return counts
}

// multiChromeT stands in for a Ginkgo process of a larger run: it reports its own process number and
// parallel total, and keeps the cleanups SpinUpChrome registers so a spec can run them on demand.
type multiChromeT struct {
	*bilobaT
	process, total int
	cleanups       []any
}

func (m *multiChromeT) ParallelProcess() int { return m.process }
func (m *multiChromeT) ParallelTotal() int   { return m.total }
func (m *multiChromeT) DeferCleanup(args ...any) {
	m.cleanups = append(m.cleanups, args[0])
}

// teardown runs the registered cleanups, last registered first, as Ginkgo would.
func (m *multiChromeT) teardown() {
	GinkgoHelper()
	for i := len(m.cleanups) - 1; i >= 0; i-- {
		switch cleanup := m.cleanups[i].(type) {
		case func():
			cleanup()
		case func() error:
			Ω(cleanup()).Should(Succeed())
		default:
			Fail(fmt.Sprintf("unexpected cleanup %T", cleanup))
		}
	}
	m.cleanups = nil
}

// inScratchDir moves the spec into an empty directory for the rest of the node, so the connection
// files SpinUpChrome writes for processes 1..N cannot replace the ones this suite's own run reads.
// Specs in a process run one at a time and nothing here reads a relative path, so it is safe to move.
func inScratchDir() string {
	GinkgoHelper()
	original, err := os.Getwd()
	Ω(err).ShouldNot(HaveOccurred())
	dir := GinkgoT().TempDir()
	Ω(os.Chdir(dir)).Should(Succeed())
	DeferCleanup(func() { Ω(os.Chdir(original)).Should(Succeed()) })
	return dir
}

func chromeInstanceOptions() []biloba.SpinUpOption {
	if os.Getenv("BILOBA_TEST_HIGH_FIDELITY") != "" {
		return []biloba.SpinUpOption{biloba.HighFidelityHeadless(), biloba.ChromeFlags(chromedp.NoSandbox)}
	}
	return []biloba.SpinUpOption{biloba.AutoInstallHeadlessShell()}
}

func readConfig(dir string, process int) biloba.ChromeConnection {
	GinkgoHelper()
	data, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf(".biloba-config-%d", process)))
	Ω(err).ShouldNot(HaveOccurred())
	var cc biloba.ChromeConnection
	Ω(cc.UnmarshalForTest(data)).Should(Succeed())
	return cc
}

// debuggerAnswers reports whether the Chrome behind a websocket URL still serves its debugging port.
func debuggerAnswers(webSocketURL string) bool {
	u, err := url.Parse(webSocketURL)
	Ω(err).ShouldNot(HaveOccurred())
	response, err := http.Get("http://" + u.Host + "/json/version")
	if err != nil {
		return false
	}
	response.Body.Close()
	return response.StatusCode == http.StatusOK
}

var _ = Describe("ChromeInstances", func() {
	// These specs stand in for process 1's SynchronizedBeforeSuite, and start from an unset
	// BILOBA_CHROME_INSTANCES (a run under BILOBA_CHROME_INSTANCES=n proves the suite on n Chromes)
	// and BILOBA_INTERACTIVE.  OncePerOrdered, so an Ordered container's BeforeAll sees all of it, and
	// all of it is restored after.
	BeforeEach(func() {
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "")
		GinkgoT().Setenv("BILOBA_INTERACTIVE", "")
		DeferCleanup(biloba.SetSpinUpServesEveryProcessForTest(true))
	}, OncePerOrdered)

	Describe("how many Chromes", Label("no-browser"), func() {
		BeforeEach(func() {
			DeferCleanup(biloba.SetNumCPUForTest(36))
		})

		count := func(total int, options ...biloba.SpinUpOption) int {
			GinkgoHelper()
			n, err := biloba.ChromeInstanceCountForTest(total, options...)
			Ω(err).ShouldNot(HaveOccurred())
			return n
		}

		It("is automatic by default: one per four processes, at most one per eight cores", func() {
			Ω(count(4)).Should(Equal(1))
			Ω(count(8)).Should(Equal(2))
			Ω(count(16)).Should(Equal(4))
			Ω(count(35)).Should(Equal(5))
			DeferCleanup(biloba.SetNumCPUForTest(10))
			Ω(count(9)).Should(Equal(2))
			DeferCleanup(biloba.SetNumCPUForTest(4))
			Ω(count(16)).Should(Equal(1))
		})

		It("is automatically one for a headful (BILOBA_INTERACTIVE) run, however large", func() {
			GinkgoT().Setenv("BILOBA_INTERACTIVE", "true")
			Ω(count(35)).Should(Equal(1))
			Ω(count(8)).Should(Equal(1))
		})

		It("is still what the option or BILOBA_CHROME_INSTANCES asks for in a headful run", func() {
			GinkgoT().Setenv("BILOBA_INTERACTIVE", "true")
			Ω(count(8, biloba.ChromeInstances(3))).Should(Equal(3))
			GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "2")
			Ω(count(8, biloba.ChromeInstances(3))).Should(Equal(2))
			Ω(count(35)).Should(Equal(2))
		})

		It("is the option's value, which is not capped by the cores", func() {
			Ω(count(8, biloba.ChromeInstances(3))).Should(Equal(3))
			Ω(count(35, biloba.ChromeInstances(1))).Should(Equal(1))
			DeferCleanup(biloba.SetNumCPUForTest(4))
			Ω(count(8, biloba.ChromeInstances(4))).Should(Equal(4))
		})

		It("never exceeds the parallel processes", func() {
			Ω(count(2, biloba.ChromeInstances(5))).Should(Equal(2))
			Ω(count(1, biloba.ChromeInstances(5))).Should(Equal(1))
		})

		It("is at least one", func() {
			Ω(count(4, biloba.ChromeInstances(0))).Should(Equal(1))
			Ω(count(4, biloba.ChromeInstances(-3))).Should(Equal(1))
			Ω(count(0, biloba.ChromeInstances(3))).Should(Equal(1))
			Ω(count(0)).Should(Equal(1))
		})

		It("is BILOBA_CHROME_INSTANCES when set, whatever the option says, still clamped", func() {
			GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "4")
			Ω(count(8, biloba.ChromeInstances(2))).Should(Equal(4))
			Ω(count(8)).Should(Equal(4))
			Ω(count(3)).Should(Equal(3))
			GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "1")
			Ω(count(8, biloba.ChromeInstances(5))).Should(Equal(1))
			Ω(count(35)).Should(Equal(1))
		})

		It("ignores an empty BILOBA_CHROME_INSTANCES", func() {
			GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "")
			Ω(count(8, biloba.ChromeInstances(3))).Should(Equal(3))
		})

		DescribeTable("rejects an invalid BILOBA_CHROME_INSTANCES",
			func(value string) {
				GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", value)
				_, err := biloba.ChromeInstanceCountForTest(8, biloba.ChromeInstances(2))
				Ω(err).Should(MatchError(ContainSubstring("BILOBA_CHROME_INSTANCES must be a positive integer")))
			},
			Entry("not a number", "many"),
			Entry("zero", "0"),
			Entry("negative", "-2"),
			Entry("fractional", "1.5"),
		)
	})

	It("fails SpinUpChrome, before anything is launched or written, on an invalid BILOBA_CHROME_INSTANCES", Label("no-browser"), func() {
		dir := inScratchDir()
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "lots")
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 1, total: 4}

		connection := biloba.SpinUpChrome(spinUpT, biloba.ChromeInstances(2))

		Ω(connection).Should(Equal(biloba.ChromeConnection{}))
		Ω(spinUpT.failures).Should(ConsistOf(ContainSubstring(`BILOBA_CHROME_INSTANCES must be a positive integer, got "lots"`)))
		Ω(spinUpT.cleanups).Should(BeEmpty())
		Ω(os.ReadDir(dir)).Should(BeEmpty())
	})

	It("launches every Chrome it was asked for, then fails once and writes nothing when they cannot start", Label("no-browser"), func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("the stand-in Chrome is a shell script")
		}
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(time.Second))
		dir := inScratchDir()
		launches := filepath.Join(GinkgoT().TempDir(), "launches")
		script := filepath.Join(GinkgoT().TempDir(), "failing-chrome")
		// Records each launch's profile directory, then exits without ever printing a DevTools line.
		Ω(os.WriteFile(script, []byte("#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --user-data-dir=*) printf '%s\\n' \"${a#--user-data-dir=}\" >> '"+launches+"';; esac; done\nexit 1\n"), 0o755)).Should(Succeed())
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 1, total: 3}

		connection := biloba.SpinUpChrome(spinUpT, biloba.HeadlessShellPath(script), biloba.ChromeInstances(3))

		Ω(connection).Should(Equal(biloba.ChromeConnection{}))
		Ω(spinUpT.failures).Should(ConsistOf(ContainSubstring("failed to spin up chrome")))
		contents, err := os.ReadFile(launches)
		Ω(err).ShouldNot(HaveOccurred())
		profiles := strings.Fields(string(contents))
		Ω(profiles).Should(HaveLen(3), "one launch per Chrome: this one exits at once, so there is no retry")
		Ω(profiles[0]).ShouldNot(Equal(profiles[1]), "each launch has its own profile")
		Ω(profiles[0]).ShouldNot(Equal(profiles[2]))
		Ω(profiles[1]).ShouldNot(Equal(profiles[2]))
		Ω(os.ReadDir(dir)).Should(BeEmpty())
	})

	Describe("launching several Chromes", Ordered, func() {
		var dir string
		var spinUpT *multiChromeT
		var connection biloba.ChromeConnection

		BeforeAll(func() {
			dir = inScratchDir()
			// Asks for more Chromes than there are processes: the count is clamped to 3.
			spinUpT = &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 1, total: 3}
			connection = biloba.SpinUpChrome(spinUpT, append(chromeInstanceOptions(), biloba.ChromeInstances(5))...)
			Ω(spinUpT.failures).Should(BeEmpty())
			DeferCleanup(spinUpT.teardown)
		})

		It("writes one connection file per process, each to a different live Chrome", func() {
			urls := map[string]bool{}
			for process := 1; process <= 3; process++ {
				cc := readConfig(dir, process)
				Ω(cc.WebSocketURL).ShouldNot(BeEmpty())
				Ω(cc.ChromeProduct).ShouldNot(BeEmpty())
				Ω(debuggerAnswers(cc.WebSocketURL)).Should(BeTrue(), "Chrome for process %d", process)
				urls[cc.WebSocketURL] = true
			}
			Ω(urls).Should(HaveLen(3))
		})

		It("returns process 1's connection", func() {
			Ω(connection).Should(Equal(readConfig(dir, 1)))
		})

		It("says so once, naming the clamped count", func() {
			Ω(strings.Count(string(spinUpT.buffer.Contents()), "launched 3 Chrome instances for 3 parallel processes")).Should(Equal(1))
			Ω(spinUpT.alwaysShown).Should(HaveLen(1))
		})

		It("puts the count in the report entry's value, for a reader of the report", func() {
			Ω(spinUpT.alwaysShownValues).Should(HaveLen(1))
			Ω(spinUpT.alwaysShown).Should(HaveLen(1))
			Ω(readChromeReportEntry(spinUpT.alwaysShown[0], spinUpT.alwaysShownValues[0])).Should(Equal(chromeRunCounts{Instances: 3, ParallelProcesses: 3}))
			Ω(fmt.Sprint(spinUpT.alwaysShownValues[0])).Should(Equal("3 Chrome instances for 3 parallel processes"))
		})

		It("lets every process connect to its own Chrome and drive it", func() {
			for process := 1; process <= 3; process++ {
				cc := readConfig(dir, process)
				tabT := newBilobaT(GinkgoT())
				tab := biloba.ConnectToChrome(tabT, biloba.BilobaConfigWithChromeConnection(cc))
				Ω(tabT.failures).Should(BeEmpty())
				// the fixture server reads ./fixtures, which this scratch directory does not have
				tab.Navigate("data:text/html,<p id=hello>hello</p>")
				Eventually("#hello").Should(tab.Exist())
			}
		})

		It("cancels every Chrome and removes every file on teardown", func() {
			urls := []string{}
			for process := 1; process <= 3; process++ {
				urls = append(urls, readConfig(dir, process).WebSocketURL)
			}

			spinUpT.teardown()

			Ω(os.ReadDir(dir)).Should(BeEmpty())
			for _, webSocketURL := range urls {
				Eventually(func() bool { return debuggerAnswers(webSocketURL) }).Should(BeFalse())
			}
		})
	})

	It("deals processes to Chromes round-robin, and BILOBA_CHROME_INSTANCES overrides the option", func() {
		dir := inScratchDir()
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "2")
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 1, total: 5}
		DeferCleanup(spinUpT.teardown)

		biloba.SpinUpChrome(spinUpT, append(chromeInstanceOptions(), biloba.ChromeInstances(1))...)

		Ω(spinUpT.failures).Should(BeEmpty())
		urls := make([]string, 6)
		for process := 1; process <= 5; process++ {
			urls[process] = readConfig(dir, process).WebSocketURL
		}
		Ω(urls[1]).ShouldNot(Equal(urls[2]))
		Ω(urls[3]).Should(Equal(urls[1]))
		Ω(urls[4]).Should(Equal(urls[2]))
		Ω(urls[5]).Should(Equal(urls[1]))
		Ω(string(spinUpT.buffer.Contents())).Should(ContainSubstring("launched 2 Chrome instances for 5 parallel processes"))
	})

	It("launches the automatic count when neither the option nor BILOBA_CHROME_INSTANCES says otherwise", func() {
		dir := inScratchDir()
		DeferCleanup(biloba.SetNumCPUForTest(16))
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 1, total: 8}
		DeferCleanup(spinUpT.teardown)

		biloba.SpinUpChrome(spinUpT, chromeInstanceOptions()...)

		Ω(spinUpT.failures).Should(BeEmpty())
		urls := map[string]bool{}
		for process := 1; process <= 8; process++ {
			urls[readConfig(dir, process).WebSocketURL] = true
		}
		Ω(urls).Should(HaveLen(2), "eight processes on sixteen cores: two Chromes")
		Ω(string(spinUpT.buffer.Contents())).Should(ContainSubstring("launched 2 Chrome instances for 8 parallel processes"))
	})

	It("launches one Chrome for its own process, whatever is asked, outside a SynchronizedBeforeSuite", func() {
		// A BeforeSuite runs on every process, so each would otherwise launch several Chromes and write
		// every process's file.
		DeferCleanup(biloba.SetSpinUpServesEveryProcessForTest(false))
		dir := inScratchDir()
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "3")
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 2, total: 8}
		DeferCleanup(spinUpT.teardown)

		biloba.SpinUpChrome(spinUpT, append(chromeInstanceOptions(), biloba.ChromeInstances(4))...)

		Ω(spinUpT.failures).Should(BeEmpty())
		entries, err := os.ReadDir(dir)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(entries).Should(HaveLen(1))
		Ω(entries[0].Name()).Should(Equal(".biloba-config-2"))
		Ω(string(spinUpT.buffer.Contents())).ShouldNot(ContainSubstring("Chrome instances"))
	})

	It("keeps one Chrome, writing only its own file, for a run of four processes", func() {
		dir := inScratchDir()
		DeferCleanup(biloba.SetNumCPUForTest(36))
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 1, total: 4}
		DeferCleanup(spinUpT.teardown)

		biloba.SpinUpChrome(spinUpT, chromeInstanceOptions()...)

		Ω(spinUpT.failures).Should(BeEmpty())
		entries, err := os.ReadDir(dir)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(entries).Should(HaveLen(1))
		Ω(string(spinUpT.buffer.Contents())).ShouldNot(ContainSubstring("Chrome instances"))
		// the line stays silent for one Chrome, but the report entry records the count anyway
		Ω(spinUpT.alwaysShownValues).Should(HaveLen(1))
		Ω(json.Marshal(spinUpT.alwaysShownValues[0])).Should(MatchJSON(`{"instances": 1, "parallelProcesses": 4}`))
	})

	It("launches one Chrome and writes only its own file when BILOBA_CHROME_INSTANCES is 1", func() {
		dir := inScratchDir()
		GinkgoT().Setenv("BILOBA_CHROME_INSTANCES", "1")
		spinUpT := &multiChromeT{bilobaT: newBilobaT(GinkgoT()), process: 2, total: 4}
		DeferCleanup(spinUpT.teardown)

		connection := biloba.SpinUpChrome(spinUpT, append(chromeInstanceOptions(), biloba.ChromeInstances(3))...)

		Ω(spinUpT.failures).Should(BeEmpty())
		entries, err := os.ReadDir(dir)
		Ω(err).ShouldNot(HaveOccurred())
		Ω(entries).Should(HaveLen(1))
		Ω(entries[0].Name()).Should(Equal(".biloba-config-2"))
		Ω(readConfig(dir, 2)).Should(Equal(connection))
		Ω(string(spinUpT.buffer.Contents())).ShouldNot(ContainSubstring("Chrome instances"))
	})
})
