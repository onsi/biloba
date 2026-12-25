//go:build !darwin && !linux && !windows

package engine

import (
	"os"

	"github.com/chromedp/chromedp"
)

// chromeProcesses does nothing where Biloba has no way to follow the processes Chrome starts.
type chromeProcesses struct{}

func newChromeProcesses(string, func(string, ...any)) *chromeProcesses { return &chromeProcesses{} }

func (*chromeProcesses) allocatorOptions() []chromedp.ExecAllocatorOption { return nil }

func (*chromeProcesses) started(*os.Process) {}

func (*chromeProcesses) end(bool) {}

func prepareProfile(string) error { return nil }

func removeDir(dir string) { _ = os.RemoveAll(dir) }
