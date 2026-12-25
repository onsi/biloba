//go:build darwin || linux

package engine

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/chromedp/chromedp"
)

// chromeProcesses finds the processes one launch attempt starts by the profile on their command line.
type chromeProcesses struct{ profile string }

func newChromeProcesses(profile string, _ func(string, ...any)) *chromeProcesses {
	return &chromeProcesses{profile: profile}
}

func (c *chromeProcesses) allocatorOptions() []chromedp.ExecAllocatorOption { return nil }

func (c *chromeProcesses) started(*os.Process) {}

// end kills what a launch that never started left behind: a child Chrome forked before the DevTools
// line can outlive it.
func (c *chromeProcesses) end(started bool) {
	if !started {
		killProcessesNaming(c.profile)
	}
}

func prepareProfile(string) error { return nil }

func removeDir(dir string) { _ = os.RemoveAll(dir) }

// killProcessesNaming kills the processes whose command line has --user-data-dir=profile as a whole
// argument, until a few passes in a row find none (a child can fork just as its parent dies).  It is
// how chromedp cleans up after the temporary profiles it makes itself.
func killProcessesNaming(profile string) {
	if profile == "" {
		return
	}
	const (
		quietPasses = 3
		pause       = 10 * time.Millisecond
		limit       = 2 * time.Second
	)
	want := "--user-data-dir=" + profile
	deadline := time.Now().Add(limit)
	for quiet := 0; quiet < quietPasses && time.Now().Before(deadline); time.Sleep(pause) {
		if killCommandLinesContaining(want) == 0 {
			quiet++
		} else {
			quiet = 0
		}
	}
}

// killCommandLinesContaining SIGKILLs every other process whose command line has want as a whole
// argument, and returns how many it found.  Linux reads /proc; macOS has no /proc, so it asks ps.
func killCommandLinesContaining(want string) int {
	self := os.Getpid()
	killed := 0
	for pid, commandLine := range commandLines() {
		if pid != self && namesArgument(commandLine, want) && syscall.Kill(pid, syscall.SIGKILL) == nil {
			killed++
		}
	}
	return killed
}

// commandLines maps each running process to its command line, arguments joined by spaces.
func commandLines() map[int]string {
	lines := map[int]string{}
	if runtime.GOOS == "linux" {
		entries, err := os.ReadDir("/proc")
		if err != nil {
			return lines
		}
		for _, entry := range entries {
			pid, err := strconv.Atoi(entry.Name())
			if err != nil {
				continue
			}
			cmdline, err := os.ReadFile("/proc/" + entry.Name() + "/cmdline")
			if err != nil {
				continue
			}
			lines[pid] = strings.TrimRight(strings.ReplaceAll(string(cmdline), "\x00", " "), " ")
		}
		return lines
	}
	out, err := exec.Command("ps", "-ax", "-o", "pid=,command=").Output()
	if err != nil {
		return lines
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		pidText, commandLine, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok {
			continue
		}
		if pid, err := strconv.Atoi(pidText); err == nil {
			lines[pid] = strings.TrimSpace(commandLine)
		}
	}
	return lines
}

// namesArgument reports whether a command line (arguments joined by spaces) has want as a whole
// argument, so that /tmp/profile-1 never matches /tmp/profile-12.
func namesArgument(commandLine string, want string) bool {
	return strings.Contains(" "+commandLine+" ", " "+want+" ")
}
