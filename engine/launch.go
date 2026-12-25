package engine

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/chromedp/chromedp"
)

// DefaultLaunchAttemptTimeout is how long each launch attempt waits for Chrome to print its DevTools
// line.  LaunchChrome makes at most two attempts, so the whole wait stays at the 60s a single attempt
// used to get.
const DefaultLaunchAttemptTimeout = 30 * time.Second

// launchAttemptTimeout is DefaultLaunchAttemptTimeout, shortened by specs (see export_test.go).
var launchAttemptTimeout = DefaultLaunchAttemptTimeout

// LaunchOptions configures LaunchChrome.
type LaunchOptions struct {
	// ProfilePrefix names the temporary profile directory LaunchChrome makes for each attempt.
	ProfilePrefix string
	// Allocator holds the Chrome flags.  LaunchChrome adds the profile and the DevTools-line
	// timeout ahead of them.
	Allocator []chromedp.ExecAllocatorOption
	// Browser holds the options for the browser context Start runs on.
	Browser []chromedp.ContextOption
	// Slowf, when not nil, is told about listeners that hold their target's messages too long.
	Slowf func(string, ...any)
	// Logf, when not nil, is told when an attempt fails and LaunchChrome tries again.
	Logf func(string, ...any)
	// AttemptTimeout overrides the time each attempt waits for the DevTools line.  Zero uses
	// DefaultLaunchAttemptTimeout.
	AttemptTimeout time.Duration
	// Start runs the first chromedp command on the browser context, which is what starts Chrome.
	Start func(context.Context) error
	// Track, when not nil, is handed each attempt's kill before Start runs, so a caller that stops
	// waiting (an interrupted Ginkgo node) can still end Chrome from its cleanup.  The kill may be
	// called while Start is still waiting, and more than once.
	Track func(kill func())
}

// LaunchedChrome is a Chrome process LaunchChrome started.
type LaunchedChrome struct {
	// Context is the browser context Start ran on.  Cancelling it ends Chrome.
	Context context.Context
	// Profile is the profile directory LaunchChrome made for this Chrome.
	Profile string
	cancel  func()
}

// Cancel ends Chrome and removes its profile directory.
func (l *LaunchedChrome) Cancel() { l.cancel() }

/*
LaunchChrome starts one Chrome process with a fresh temporary profile and runs opts.Start on it.

Chrome occasionally hangs before it prints its DevTools line (on macOS a forked child deadlocks before
it execs, which leaves an orphan behind).  When that happens LaunchChrome kills every process the
attempt left behind, removes its profile, and tries once more with a new one.  Each attempt gets half
of the 60s budget.  Other launch errors are returned straight away.

On macOS and Linux the kill matches processes whose command line names the profile directory
LaunchChrome made for the attempt, so it never reaches a Chrome it did not start.  A user-data-dir
passed in opts.Allocator replaces that profile on Chrome's command line, so nothing matches and
nothing is killed.  On Windows each attempt has a job object that holds the processes it starts (see
launch_windows.go), and Windows also ends those when this process goes away.
*/
func LaunchChrome(parent context.Context, opts LaunchOptions) (*LaunchedChrome, error) {
	timeout := opts.AttemptTimeout
	if timeout <= 0 {
		timeout = launchAttemptTimeout
	}
	launched, err := launchAttempt(parent, opts, timeout)
	if !printedNoDevToolsLine(err) {
		return launched, err
	}
	if opts.Logf != nil {
		opts.Logf("Chrome printed no DevTools line within %s; retrying once with a fresh profile", timeout)
	}
	launched, err = launchAttempt(parent, opts, timeout)
	switch {
	case printedNoDevToolsLine(err):
		return nil, fmt.Errorf("Chrome printed no DevTools line on either of two attempts, each with a fresh profile: %w", err)
	case err != nil:
		return nil, fmt.Errorf("retried once with a fresh profile after Chrome printed no DevTools line: %w", err)
	}
	return launched, nil
}

func launchAttempt(parent context.Context, opts LaunchOptions, timeout time.Duration) (*LaunchedChrome, error) {
	profile, err := os.MkdirTemp("", opts.ProfilePrefix)
	if err != nil {
		return nil, err
	}
	if err := prepareProfile(profile); err != nil {
		removeDir(profile)
		return nil, fmt.Errorf("prepare Chrome's profile directory: %w", err)
	}
	processes := newChromeProcesses(profile, opts.Logf)
	allocator := append([]chromedp.ExecAllocatorOption{
		chromedp.UserDataDir(profile),
		chromedp.WSURLReadTimeout(timeout),
	}, processes.allocatorOptions()...)
	allocator = append(allocator, opts.Allocator...)
	allocCtx, cancelAllocator := NewExecAllocator(parent, opts.Slowf, allocator...)
	browserCtx, cancelBrowser := chromedp.NewContext(allocCtx, opts.Browser...)
	var started atomic.Bool
	cancel := sync.OnceFunc(func() {
		cancelBrowser()
		cancelAllocator()
		// The main process is gone now, but a process it started can outlive it.
		processes.end(started.Load())
		removeDir(profile)
	})
	if opts.Track != nil {
		opts.Track(cancel)
	}
	if err := opts.Start(browserCtx); err != nil {
		cancel()
		return nil, err
	}
	started.Store(true)
	if browser := chromedp.FromContext(browserCtx).Browser; browser != nil {
		processes.started(browser.Process())
	}
	return &LaunchedChrome{Context: browserCtx, Profile: profile, cancel: cancel}, nil
}

// printedNoDevToolsLine reports chromedp's error for a Chrome that printed no DevTools line in time.
// chromedp has no sentinel for it.
func printedNoDevToolsLine(err error) bool {
	return err != nil && strings.Contains(err.Error(), "websocket url timeout reached")
}
