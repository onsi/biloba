package biloba

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

// navigationTimeout bounds a single navigation so a wedged target can't hang the whole suite.  Real
// Chrome occasionally never acknowledges chromedp.Navigate under parallel/CI load, leaving the call
// blocked on b.Context (which has no deadline) until the entire Ginkgo suite timeout elapses - one
// stuck navigation in a BeforeEach then reads as a multi-minute suite failure.  The bound is generous
// enough that a healthy navigation (even a slow real-network page load) never trips it.  It is a var
// (not a const) only so navigation_test.go can shrink it via SetNavigationTimeoutForTest.
var navigationTimeout = 30 * time.Second

/*
Navigate() causes this tab to navigate to the provided URL.  The spec fails if the response does not have status code 200

Read https://onsi.github.io/biloba/#navigation to learn more about navigation
*/
func (b *Biloba) Navigate(url string) *Biloba {
	return b.NavigateWithStatus(url, http.StatusOK)
}

/*
NavigateWithStatus() causes this tab to navigate to the provided URL and asserts that the response has the provided status code.

Read https://onsi.github.io/biloba/#navigation to learn more about navigation
*/
func (b *Biloba) NavigateWithStatus(url string, status int) *Biloba {
	b.gt.Helper()

	// Chrome 149+ fires Network.loadingFailed (ERR_HTTP_RESPONSE_CODE_FAILURE) for 4xx/5xx
	// responses, causing chromedp.Navigate to return an error instead of a success.
	// We capture the actual HTTP status via a network listener and check it ourselves.
	lctx, lcancel := context.WithCancel(b.Context)
	defer lcancel()
	var capturedStatus int64
	chromedp.ListenTarget(lctx, func(ev any) {
		if e, ok := ev.(*network.EventResponseReceived); ok {
			if e.Type == network.ResourceTypeDocument {
				capturedStatus = e.Response.Status
			}
		}
	})

	nctx, ncancel := context.WithTimeout(b.Context, navigationTimeout)
	defer ncancel()
	err := chromedp.Run(nctx, chromedp.Navigate(url))
	isHTTPError := err != nil && strings.Contains(err.Error(), "ERR_HTTP_RESPONSE_CODE_FAILURE")

	if errors.Is(err, context.DeadlineExceeded) {
		b.gt.Fatalf("timed out after %s navigating to %s: the navigation never completed (Chrome may have wedged)", navigationTimeout, url)
		return b
	}

	if err != nil && !isHTTPError {
		b.gt.Fatalf("failed to navigate to %s: %s", url, err.Error())
		return b
	}

	// In high-fidelity mode the compositor's trusted-input surface is (re)sized from the device
	// metrics in effect at page commit, so re-assert the viewport emulation now that the new page has
	// loaded - otherwise realistic-mode wheel/scroll input is silently dropped near the viewport
	// bottom.  No-op in the default chrome-headless-shell lane.
	b.reassertViewportForCompositor()

	if capturedStatus != 0 {
		if int(capturedStatus) != status {
			b.gt.Fatalf("failed to navigate to %s: expected status code %d, got %d", url, status, capturedStatus)
		}
		return b
	}

	// No HTTP response received (e.g. about:blank). If we got an error, report it.
	if err != nil {
		b.gt.Fatalf("failed to navigate to %s: %s", url, err.Error())
	}
	return b
}

// location reads the current tab's URL.  It is the internal read behind HaveURL/GetLocation and the
// tab/cookie helpers; an error is propagated so matcher callers keep polling and surfaced as "" to
// plain-string callers.
func (b *Biloba) location() (string, error) {
	var location string
	err := chromedp.Run(b.Context, chromedp.Location(&location))
	return location, err
}

/*
GetLocation(dest) is a Gomega capture matcher that reads the current tab's location (URL) and coerces it into the pointer dest.  It is page-level: it ignores the matcher's actual and reads the location each poll, so apply it to the tab itself as a carrier:

	var url string
	Eventually(b).Should(b.GetLocation(&url))

Read https://onsi.github.io/biloba/#navigation to learn more about navigation
*/
func (b *Biloba) GetLocation(dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, false, "location", func(_ any) (any, error) {
		return b.location()
	})
}

/*
HaveURL(expected) is a Gomega matcher that matches against the current tab's location.  Apply it to the tab itself so you can poll for navigation:

	Eventually(b).Should(b.HaveURL("https://onsi.github.io/biloba/"))
	Eventually(b).Should(b.HaveURL(HaveSuffix("biloba/")))

expected can be a string (exact match) or a Gomega matcher.
*/
func (b *Biloba) HaveURL(expected any) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(_ *Biloba) (bool, error) {
		location, err := b.location()
		if err != nil {
			return false, err
		}
		data["Result"] = location
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveURL:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}

// title reads the current tab's window title.  It is the internal read behind HaveTitle/GetTitle and
// the tab/identity helpers; an error is propagated for matcher callers and surfaced as "" elsewhere.
func (b *Biloba) title() (string, error) {
	var title string
	err := chromedp.Run(b.Context, chromedp.Title(&title))
	return title, err
}

/*
GetTitle(dest) is a Gomega capture matcher that reads the current tab's window title and coerces it into the pointer dest.  Like [Biloba.GetLocation] it is page-level - it ignores the matcher's actual and reads the title each poll, so apply it to the tab itself as a carrier:

	var t string
	Eventually(b).Should(b.GetTitle(&t))

Read https://onsi.github.io/biloba/#navigation to learn more about navigation
*/
func (b *Biloba) GetTitle(dest any) types.GomegaMatcher {
	return b.captureMatcher(dest, false, "title", func(_ any) (any, error) {
		return b.title()
	})
}

/*
HaveTitle(expected) is a Gomega matcher that matches against the current tab's window title.  Apply it to the tab itself so you can poll for the title to change:

	Eventually(b).Should(b.HaveTitle("Introduction"))
	Eventually(b).Should(b.HaveTitle(HaveSuffix("Introduction")))

expected can be a string (exact match) or a Gomega matcher.
*/
func (b *Biloba) HaveTitle(expected any) types.GomegaMatcher {
	var data = map[string]any{}
	var matcher = matcherOrEqual(expected)
	data["Matcher"] = matcher
	return gcustom.MakeMatcher(func(_ *Biloba) (bool, error) {
		title, err := b.title()
		if err != nil {
			return false, err
		}
		data["Result"] = title
		return matcher.Match(data["Result"])
	}).WithTemplate("HaveTitle:\n{{if .Failure}}{{.Data.Matcher.FailureMessage .Data.Result}}{{else}}{{.Data.Matcher.NegatedFailureMessage .Data.Result}}{{end}}", data)
}
