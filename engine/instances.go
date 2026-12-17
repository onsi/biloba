package engine

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

// ChromeInstancesEnvVar sets how many Chromes a run launches.  Unlike Biloba's other environment
// variables it beats the option set in code: the right count depends on the machine a run is on, so
// it is chosen at run time (a sweep, a CI job) rather than in the suite.
const ChromeInstancesEnvVar = "BILOBA_CHROME_INSTANCES"

// ChromeInstanceCount is how many Chromes a run of procs parallel test processes launches, on a
// machine with cores CPUs.  Both clients use it, so both launch the same number.
//
// env is the value of BILOBA_CHROME_INSTANCES; when it is not empty it wins, and it must be a
// positive integer.  Otherwise explicit (the ChromeInstances / chromeInstances option) wins when it
// is not nil.  Otherwise the count is automatic: one Chrome per four processes, at most one per eight
// cores.  One chrome-headless-shell saturates at around four to five cores of rendering, so past four
// processes a second browser removes contention, while past one Chrome per eight cores more only add
// load.  A headful run (a visible browser, someone watching it) is automatically one Chrome, as extra
// windows are noise rather than speed; only explicit and env ask for more.  Whatever chose it, the
// count is at least one and never more than procs.
func ChromeInstanceCount(procs, cores int, headful bool, explicit *int, env string) (int, error) {
	var n int
	if env = strings.TrimSpace(env); env != "" {
		parsed, err := strconv.Atoi(env)
		if err != nil || parsed < 1 {
			return 0, fmt.Errorf("%s must be a positive integer, got %q", ChromeInstancesEnvVar, env)
		}
		n = parsed
	} else if explicit != nil {
		n = *explicit
	} else if headful {
		n = 1
	} else {
		n = min(ceilDiv(procs, 4), ceilDiv(cores, 8))
	}
	return max(min(n, procs), 1), nil
}

func ceilDiv(a, b int) int {
	if a <= 0 {
		return 0
	}
	return (a + b - 1) / b
}

// ChromeInstancesNotice is the line both clients print when a run launches more than one Chrome, and
// "" when it launches one.
func ChromeInstancesNotice(instances, procs int) string {
	if instances <= 1 {
		return ""
	}
	return fmt.Sprintf("Biloba: launched %d Chrome instances for %d parallel processes", instances, procs)
}

// StartBrowsers starts n Chromes with the same configuration, concurrently, each with its own
// profile.  The executable is resolved (and, with AutoInstall, installed) once, before any of them
// launches, so concurrent launches never race an install; every launch then reports the resolution's
// AutoInstalled.  If any launch fails, the ones that started are closed and the first error is
// returned.  An attaching config (WebSocketURL) launches nothing and is only valid for n = 1.
func StartBrowsers(ctx context.Context, config BrowserConfig, n int) ([]*Browser, error) {
	if n <= 1 || config.WebSocketURL != "" {
		if n > 1 {
			return nil, &Error{Code: CodeInvalidArgument, Operation: "start browser", Message: "cannot attach to more than one Chrome"}
		}
		browser, err := StartBrowser(ctx, config)
		if err != nil {
			return nil, err
		}
		return []*Browser{browser}, nil
	}
	mode := config.Mode
	if mode == "" {
		mode = ChromeModeHeadlessShell
	}
	autoInstalled := false
	if mode == ChromeModeHeadlessShell {
		path, installed, err := ResolveHeadlessShell(ctx, config.ExecutablePath, config.AutoInstall)
		if err != nil {
			return nil, &Error{Code: CodeBrowserStart, Operation: "start browser", Message: err.Error(), Cause: err}
		}
		config.ExecutablePath, autoInstalled = path, installed
	}
	// Full Chrome is located inside StartBrowser; that search installs nothing, so repeating it is safe.
	config.AutoInstall = false

	browsers := make([]*Browser, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range browsers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			browsers[i], errs[i] = StartBrowser(ctx, config)
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			for _, browser := range browsers {
				if browser != nil {
					_ = browser.Close()
				}
			}
			return nil, err
		}
	}
	for _, browser := range browsers {
		browser.launch.AutoInstalled = autoInstalled
	}
	return browsers, nil
}
