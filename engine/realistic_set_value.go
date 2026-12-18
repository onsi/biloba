package engine

import "fmt"

// RealisticSetValueOps are the client-specific steps RealisticSetValue drives, each bound to the
// element being set.  The Go client and the daemon's Session reach the page differently (the Go
// client bounds each call to Chrome on its own, a Session runs inside one serialised operation) and
// report an element that is not actionable yet differently, so they supply these and share the
// per-kind sequence.
type RealisticSetValueOps struct {
	// Operation names the call in the errors RealisticSetValue raises itself; empty for none.
	Operation string
	// Handler and HandlerAsync run a biloba.js handler against the element (HandlerAsync awaits a
	// handler that returns a Promise).  A non-nil error is the handler's failure.
	Handler      func(name string, args ...any) (HandlerResponse, error)
	HandlerAsync func(name string, args ...any) (HandlerResponse, error)
	// Point reads the point a scroll handler returned and moves it into the tab's viewport.  ready is
	// false, with a nil error, when the element is there but a real click would not land on it yet.
	Point func(handler string, response HandlerResponse) (point Point, ready bool, err error)
	// Click dispatches a real left click at a point Point returned.
	Click func(point Point) error
	// Keys types text with real key events into the focused element.
	Keys func(text string) error
}

// RealisticSetValue is realistic SetValue for both clients.  Text inputs are focused with a real
// click, cleared, typed with real key events, then blurred to fire change; checkboxes are real-clicked
// only when not already in the desired state; radios are real-clicked on the option holding value,
// unless it is already checked.  <select> and multi-selects use the JS path - a native picker cannot be
// driven by a real pointer.  It returns (true, nil) when the value is set, (false, nil) when the element
// is not actionable yet, and (false, err) on a failure.
func RealisticSetValue(value any, ops RealisticSetValueOps) (bool, error) {
	kind, err := ops.Handler("inputKind")
	if err != nil {
		return false, err
	}
	clickAt := func(handler string, response HandlerResponse) (bool, error) {
		point, ready, err := ops.Point(handler, response)
		if err != nil || !ready {
			return false, err
		}
		if err := ops.Click(point); err != nil {
			return false, err
		}
		return true, nil
	}
	click := func() (bool, error) {
		response, err := ops.HandlerAsync("scrollToStablePoint")
		if err != nil {
			return false, err
		}
		return clickAt("scrollToStablePoint", response)
	}
	switch fmt.Sprint(kind.Result) {
	case "checkbox":
		desired, ok := value.(bool)
		if !ok {
			return false, &Error{Code: CodeInvalidArgument, Operation: ops.Operation, Message: "checkboxes only accept boolean values"}
		}
		current, err := ops.Handler("getValue")
		if err != nil {
			return false, err
		}
		if current.Result == desired {
			return true, nil // already in the desired state - nothing to click
		}
		return click()
	case "text":
		if ok, err := click(); err != nil || !ok { // a real click to focus
			return ok, err
		}
		if _, err := ops.Handler("setProperty", "value", ""); err != nil {
			return false, err
		}
		if err := ops.Keys(keysFor(value)); err != nil {
			return false, err
		}
		if _, err := ops.Handler("blur"); err != nil {
			return false, err
		}
		return true, nil
	case "radio":
		response, err := ops.HandlerAsync("scrollToStableRadioPoint", value)
		if err != nil {
			return false, err
		}
		if m, ok := response.Result.(map[string]any); ok && m["checked"] == true {
			return true, nil // already selected - nothing to click
		}
		return clickAt("scrollToStableRadioPoint", response)
	default: // select, multi-select
		response, err := ops.Handler("setValue", value)
		return response.Success && err == nil, err
	}
}

// keysFor is the text a realistic SetValue types for value: nil types nothing, as the JS path sets "".
func keysFor(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}
