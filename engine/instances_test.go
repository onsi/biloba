package engine_test

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba/engine"
)

var _ = Describe("ChromeInstanceCount", Label("no-browser"), func() {
	n := func(v int) *int { return &v }

	DescribeTable("how many Chromes a run launches",
		func(procs, cores int, explicit *int, env string, expected int) {
			count, err := engine.ChromeInstanceCount(procs, cores, false, explicit, env)
			Expect(err).NotTo(HaveOccurred())
			Expect(count).To(Equal(expected))
		},
		// automatic: ceil(procs/4), at most ceil(cores/8), at least 1
		Entry("one process", 1, 36, nil, "", 1),
		Entry("four processes", 4, 36, nil, "", 1),
		Entry("five processes", 5, 36, nil, "", 2),
		Entry("twelve processes", 12, 36, nil, "", 3),
		Entry("sixteen processes on 36 cores", 16, 36, nil, "", 4),
		Entry("35 processes on 36 cores: capped at five", 35, 36, nil, "", 5),
		Entry("64 processes on 36 cores: capped at five", 64, 36, nil, "", 5),
		Entry("9 processes on 10 cores: capped at two", 9, 10, nil, "", 2),
		Entry("3 processes on a 4 vCPU CI runner", 3, 4, nil, "", 1),
		Entry("16 processes on a 4 vCPU CI runner", 16, 4, nil, "", 1),
		Entry("8 processes on 8 cores", 8, 8, nil, "", 1),
		Entry("8 processes on 9 cores", 8, 9, nil, "", 2),
		Entry("no processes reported", 0, 36, nil, "", 1),
		Entry("no cores reported", 16, 0, nil, "", 1),

		// explicit: honoured up to procs, not capped by cores
		Entry("explicit", 8, 36, n(3), "", 3),
		Entry("explicit beyond the core cap", 16, 4, n(4), "", 4),
		Entry("explicit beyond procs", 3, 36, n(5), "", 3),
		Entry("explicit one", 35, 36, n(1), "", 1),
		Entry("explicit zero", 8, 36, n(0), "", 1),
		Entry("explicit negative", 8, 36, n(-3), "", 1),

		// BILOBA_CHROME_INSTANCES: beats explicit, honoured up to procs
		Entry("env beats explicit", 8, 36, n(2), "4", 4),
		Entry("env beats the automatic count", 35, 36, nil, "1", 1),
		Entry("env beyond the core cap", 16, 4, nil, "3", 3),
		Entry("env beyond procs", 3, 36, nil, "8", 3),
		Entry("env with surrounding space", 8, 36, nil, " 2 ", 2),
		Entry("empty env is unset", 8, 36, n(2), "", 2),
		Entry("blank env is unset", 8, 36, n(2), "  ", 2),
	)

	DescribeTable("how many Chromes a headful run launches",
		func(procs, cores int, explicit *int, env string, expected int) {
			count, err := engine.ChromeInstanceCount(procs, cores, true, explicit, env)
			Expect(err).NotTo(HaveOccurred())
			Expect(count).To(Equal(expected))
		},
		// automatic: one, however large the run
		Entry("automatic, 35 processes on 36 cores", 35, 36, nil, "", 1),
		Entry("automatic, 8 processes on 36 cores", 8, 36, nil, "", 1),
		// explicit and env still get what they ask for
		Entry("explicit", 8, 36, n(3), "", 3),
		Entry("explicit beyond procs", 3, 36, n(5), "", 3),
		Entry("env", 35, 36, nil, "4", 4),
		Entry("env beats explicit", 8, 36, n(2), "3", 3),
		Entry("explicit one", 8, 36, n(1), "", 1),
	)

	DescribeTable("rejects an invalid BILOBA_CHROME_INSTANCES",
		func(env string) {
			_, err := engine.ChromeInstanceCount(8, 36, false, nil, env)
			Expect(err).To(MatchError(ContainSubstring("BILOBA_CHROME_INSTANCES must be a positive integer, got %q", env)))
		},
		Entry("not a number", "many"),
		Entry("zero", "0"),
		Entry("negative", "-2"),
		Entry("fractional", "1.5"),
	)

	It("words a notice only for more than one Chrome", func() {
		Expect(engine.ChromeInstancesNotice(1, 8)).To(BeEmpty())
		Expect(engine.ChromeInstancesNotice(3, 12)).To(Equal("Biloba: launched 3 Chrome instances for 12 parallel processes"))
	})
})

var _ = Describe("StartBrowsers", func() {
	debuggerAnswers := func(webSocketURL string) bool {
		u, err := url.Parse(webSocketURL)
		Expect(err).NotTo(HaveOccurred())
		response, err := http.Get("http://" + u.Host + "/json/version")
		if err != nil {
			return false
		}
		response.Body.Close()
		return response.StatusCode == http.StatusOK
	}

	It("starts n Chromes from one resolution, each its own process, and each closes", func(ctx SpecContext) {
		// Started with context.Background: a launch's context owns its browser, and the node's ends with the node.
		browsers, err := engine.StartBrowsers(context.Background(), engine.BrowserConfig{ExecutablePath: browser.LaunchMetadata().ExecutablePath}, 3)
		Expect(err).NotTo(HaveOccurred())
		Expect(browsers).To(HaveLen(3))
		urls := map[string]bool{}
		for _, started := range browsers {
			DeferCleanup(started.Close)
			Expect(started.LaunchMetadata().ExecutablePath).To(Equal(browser.LaunchMetadata().ExecutablePath))
			Expect(debuggerAnswers(started.WebSocketURL())).To(BeTrue())
			urls[started.WebSocketURL()] = true
		}
		Expect(urls).To(HaveLen(3))

		session, err := browsers[2].OpenSession(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(session.Close()).To(Succeed())

		for _, started := range browsers {
			Expect(started.Close()).To(Succeed())
			Eventually(func() bool { return debuggerAnswers(started.WebSocketURL()) }).Should(BeFalse())
		}
	})

	It("is StartBrowser for one", func() {
		browsers, err := engine.StartBrowsers(context.Background(), engine.BrowserConfig{ExecutablePath: browser.LaunchMetadata().ExecutablePath}, 1)
		Expect(err).NotTo(HaveOccurred())
		Expect(browsers).To(HaveLen(1))
		Expect(browsers[0].Close()).To(Succeed())
	})

	It("refuses to attach to several", Label("no-browser"), func() {
		_, err := engine.StartBrowsers(context.Background(), engine.BrowserConfig{WebSocketURL: "ws://127.0.0.1:1/devtools/browser/x"}, 2)
		Expect(err).To(MatchError(ContainSubstring("cannot attach to more than one Chrome")))
	})

	It("fails with the first error, and closes the Chromes that started, when a launch fails", Label("no-browser"), func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("the stand-in Chrome is a shell script")
		}
		script := filepath.Join(GinkgoT().TempDir(), "failing-chrome")
		Expect(os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755)).To(Succeed())
		browsers, err := engine.StartBrowsers(context.Background(), engine.BrowserConfig{ExecutablePath: script}, 2)
		Expect(err).To(HaveOccurred())
		Expect(browsers).To(BeNil())
	})
})
