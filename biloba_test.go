package biloba_test

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/onsi/biloba"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("ConnectToChrome", func() {
	It("finds the browser's endpoint itself when handed only its debugging address", func() {
		endpoint, err := url.Parse(b.ChromeConnection.WebSocketURL)
		Ω(err).ShouldNot(HaveOccurred())
		connection := b.ChromeConnection
		connection.WebSocketURL = "http://" + endpoint.Host + "/"

		tab := biloba.ConnectToChrome(gt, biloba.BilobaConfigWithChromeConnection(connection))
		Ω(tab).ShouldNot(BeNil())
		tab.Navigate(fixtureServer + "/dom.html")
		Eventually("#hello").Should(tab.Exist())
	})
})

// silentChrome writes a stand-in for Chrome that records each launch's profile in attempts, then
// starts a child holding stdout that never prints, with every one of Chrome's arguments on its command
// line: the shape of Chrome's fork child deadlocking before it execs.
func silentChrome() (script string, profiles func() []string) {
	GinkgoHelper()
	dir := GinkgoT().TempDir()
	attempts := filepath.Join(dir, "attempts")
	script = filepath.Join(dir, "silent-chrome")
	Ω(os.WriteFile(script, []byte("#!/bin/sh\n"+
		"for a in \"$@\"; do case \"$a\" in --user-data-dir=*) printf '%s\\n' \"${a#--user-data-dir=}\" >> '"+attempts+"';; esac; done\n"+
		"sh -c 'while :; do sleep 1 >/dev/null 2>&1; done' biloba-silent-child \"$@\" &\n"+
		"wait\n"), 0o755)).Should(Succeed())
	return script, func() []string {
		contents, _ := os.ReadFile(attempts)
		return strings.Fields(string(contents))
	}
}

// processesNaming lists the running processes whose command line names path.
func processesNaming(path string) []string {
	GinkgoHelper()
	out, err := exec.Command("ps", "-ax", "-o", "pid=,command=").Output()
	Ω(err).ShouldNot(HaveOccurred())
	var matches []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, path) {
			matches = append(matches, strings.TrimSpace(line))
		}
	}
	return matches
}

// cleanupHoldingT keeps the cleanups registered through it, for the spec to run when it chooses.
type cleanupHoldingT struct {
	*bilobaT
	lock     sync.Mutex
	cleanups []func()
}

func (t *cleanupHoldingT) DeferCleanup(args ...any) {
	t.lock.Lock()
	defer t.lock.Unlock()
	switch cleanup := args[0].(type) {
	case func():
		t.cleanups = append(t.cleanups, cleanup)
	case func() error:
		t.cleanups = append(t.cleanups, func() { _ = cleanup() })
	default:
		Fail(fmt.Sprintf("unexpected cleanup %T", args[0]))
	}
}

// runCleanups runs the cleanups registered so far, newest first, as Ginkgo does.
func (t *cleanupHoldingT) runCleanups() {
	t.lock.Lock()
	cleanups := t.cleanups
	t.cleanups = nil
	t.lock.Unlock()
	for i := len(cleanups) - 1; i >= 0; i-- {
		cleanups[i]()
	}
}

var _ = Describe("SpinUpChrome", Label("no-browser"), func() {
	BeforeEach(func() {
		if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
			Skip("leftover processes are only reaped on macOS and Linux")
		}
	})

	It("retries once when Chrome prints no DevTools line, then fails and kills what is left", func() {
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(time.Second))
		script, profiles := silentChrome()

		// Its own bilobaT, so nothing this launch does can reach the suite's shared gt.
		spinUpT := newBilobaT(GinkgoT())
		connection := biloba.SpinUpChrome(spinUpT, biloba.HeadlessShellPath(script))

		Ω(connection.WebSocketURL).Should(BeEmpty())
		Ω(spinUpT.failures).Should(ConsistOf(SatisfyAll(
			ContainSubstring("failed to spin up chrome"),
			ContainSubstring("two attempts, each with a fresh profile"),
			ContainSubstring("websocket url timeout reached after 1s"),
		)))
		Ω(profiles()).Should(HaveLen(2))
		for _, profile := range profiles() {
			Ω(processesNaming(profile)).Should(BeEmpty())
			Ω(profile).ShouldNot(BeADirectory())
		}
	})

	It("registers its cleanup before Chrome starts, so an interrupt during spin-up leaves no Chrome behind", func() {
		DeferCleanup(biloba.SetLaunchAttemptTimeoutForTest(20 * time.Second))
		script, profiles := silentChrome()
		DeferCleanup(func() {
			for _, profile := range profiles() {
				_ = exec.Command("pkill", "-9", "-f", profile).Run()
			}
		})

		spinUpT := &cleanupHoldingT{bilobaT: newBilobaT(GinkgoT())}
		spunUp := make(chan biloba.ChromeConnection, 1)
		go func() {
			defer GinkgoRecover()
			spunUp <- biloba.SpinUpChrome(spinUpT, biloba.HeadlessShellPath(script))
		}()
		Eventually(profiles).Should(HaveLen(1))
		profile := profiles()[0]
		Eventually(func() []string { return processesNaming(profile) }).Should(ContainElement(ContainSubstring("biloba-silent-child")))
		Ω(spunUp).ShouldNot(Receive(), "Chrome printed no DevTools line, so SpinUpChrome is still waiting")

		// An interrupt abandons the node SpinUpChrome is waiting in and runs the cleanups it registered.
		spinUpT.runCleanups()

		Ω(processesNaming(profile)).Should(BeEmpty())
		Ω(profile).ShouldNot(BeADirectory())
		var connection biloba.ChromeConnection
		Eventually(spunUp).Should(Receive(&connection))
		Ω(connection.WebSocketURL).Should(BeEmpty())
		Ω(spinUpT.failures).Should(BeEmpty(), "Ginkgo has moved on from the abandoned node, so SpinUpChrome reports nothing to it")
		Ω(profiles()).Should(HaveLen(1), "the launch is not retried")
	})
})
