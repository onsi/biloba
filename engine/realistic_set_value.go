package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// valueLabelKey is the key of the object a ValueLabel crosses the wire as; see setValue in biloba.js.
const valueLabelKey = "__biloba_value_label"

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
	// Move moves the real pointer onto a point Point returned, which runs the page's own handlers.
	Move func(point Point) error
	// Click presses and releases the left button at a point Point returned.  The pointer is already
	// there: RealisticSetValue moved it with Move and looked again before it asks for the press.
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
	// clickAt moves the pointer onto the point, decides again where the page is now (settle runs the same
	// handler with its "after the pointer moved" arguments, so the page's handlers have had their say), and
	// only then presses.  A control the page put in the desired state meanwhile is left alone, and one it
	// moved, covered, replaced or disabled sends the caller back to start.
	clickAt := func(handler string, response HandlerResponse, settle func() (HandlerResponse, error)) (bool, error) {
		point, ready, err := ops.Point(handler, response)
		if err != nil || !ready {
			return false, err
		}
		if err := ops.Move(point); err != nil {
			return false, err
		}
		again, err := settle()
		if err != nil {
			return false, err
		}
		if m, ok := again.Result.(map[string]any); ok && (m["satisfied"] == true || m["checked"] == true) {
			return true, nil // the page's own handler got there first - nothing to click
		}
		settled, ready, pointErr := ops.Point(handler, again)
		if pointErr == nil && !ready {
			pointErr = fmt.Errorf("a real click would not land on it")
		}
		if message := PointerMoveChange(point, settled, pointErr); message != "" {
			return false, &Error{Code: CodeActionFailed, Operation: ops.Operation, Message: message}
		}
		if err := ops.Click(settled); err != nil {
			return false, err
		}
		return true, nil
	}
	click := func() (bool, error) {
		response, err := ops.HandlerAsync("scrollToStablePoint")
		if err != nil {
			return false, err
		}
		return clickAt("scrollToStablePoint", response, func() (HandlerResponse, error) { return ops.Handler("measurePointNow") })
	}
	typed, err := decodeValue(value)
	if err != nil {
		return false, &Error{Code: CodeInvalidArgument, Operation: ops.Operation, Message: fmt.Sprintf("the value cannot be encoded: %v", err)}
	}
	kindName := fmt.Sprint(kind.Result)
	if m, isMap := typed.(map[string]any); isMap && kindName != "select" {
		if _, isLabel := m[valueLabelKey]; isLabel {
			return false, &Error{Code: CodeInvalidArgument, Operation: ops.Operation, Message: "ValueLabel is only supported for <select> elements"}
		}
	}
	switch kindName {
	case "checkbox":
		desired, ok := typed.(bool) // the decoded value, so a named bool type counts as the boolean it is
		if !ok {
			return false, &Error{Code: CodeInvalidArgument, Operation: ops.Operation, Message: "checkboxes only accept boolean values"}
		}
		response, err := ops.HandlerAsync("scrollToStableCheckboxPoint", desired)
		if err != nil {
			return false, err
		}
		if m, ok := response.Result.(map[string]any); ok && m["satisfied"] == true {
			return true, nil // already in the desired state - nothing to click
		}
		return clickAt("scrollToStableCheckboxPoint", response, func() (HandlerResponse, error) {
			return ops.HandlerAsync("scrollToStableCheckboxPoint", desired, true)
		})
	case "text":
		if ok, err := click(); err != nil || !ok { // a real click to focus
			return ok, err
		}
		if _, err := ops.Handler("setProperty", "value", ""); err != nil {
			return false, err
		}
		if err := ops.Keys(keysFor(typed)); err != nil {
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
		return clickAt("scrollToStableRadioPoint", response, func() (HandlerResponse, error) {
			return ops.HandlerAsync("scrollToStableRadioPoint", value, true)
		})
	default: // select, multi-select
		response, err := ops.Handler("setValue", value)
		return response.Success && err == nil, err
	}
}

// decodeValue is value as the page would receive it: a JSON round trip, with numbers kept as the text
// they were written in.  The Go client holds native values (an int, a ValueLabel) and the daemon holds
// decoded JSON, so this is what makes both look the same to the rules below.
func decodeValue(value any) (any, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var decoded any
	return decoded, decoder.Decode(&decoded)
}

// keysFor is the text a realistic SetValue types for a decoded value: a string as it is, a number as
// the digits it was written with, a boolean as "true" or "false", and nil nothing, as the JS path sets "".
func keysFor(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}
