package biloba

import (
	"context"
	"fmt"
	"reflect"

	"github.com/chromedp/chromedp"
	"github.com/onsi/biloba/engine"
)

const fullChromeEnvVar = engine.FullChromeEnvVar

var locateFullChrome = engine.LocateFullChrome

func fullChromeInstructions() string {
	return fmt.Sprintf(`Biloba could not find a full Chrome or Chromium to run HighFidelityHeadless (or BILOBA_INTERACTIVE).

Install Chrome or Chromium and put it on your PATH, or set %s=/path/to/chrome.`, fullChromeEnvVar)
}

// noExecPath stands in for "no path chosen" while execPathOf builds an allocator: chromedp fills an
// empty path with its own search result, which would hide whether the caller chose one.
const noExecPath = "biloba: no executable path chosen"

// execPathOf returns the executable path options select, or "" if they select none.  chromedp
// keeps the path in an unexported field of ExecAllocator, so the only way to see what a caller's
// chromedp.ExecPath chose is to build the allocator and read it back.
func execPathOf(options []chromedp.ExecAllocatorOption) string {
	ctx, cancel := chromedp.NewExecAllocator(context.Background(), append([]chromedp.ExecAllocatorOption{chromedp.ExecPath(noExecPath)}, options...)...)
	defer cancel()
	allocator, ok := chromedp.FromContext(ctx).Allocator.(*chromedp.ExecAllocator)
	if !ok {
		return ""
	}
	field := reflect.ValueOf(allocator).Elem().FieldByName("execPath")
	if !field.IsValid() || field.Kind() != reflect.String || field.String() == noExecPath {
		return ""
	}
	return field.String()
}
