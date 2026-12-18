package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

type executionContextKey struct{}

func withExecutionContext(ctx context.Context, world frameWorld) context.Context {
	return context.WithValue(ctx, executionContextKey{}, world)
}

func executionContext(ctx context.Context) runtime.ExecutionContextID {
	world, _ := ctx.Value(executionContextKey{}).(frameWorld)
	return world.id
}

// evaluateParams is Runtime.evaluate's params as cdproto's old runtime.Evaluate constructor built
// them: allowUnsafeEvalBlockedByCSP is sent, as true, rather than left to Chrome's default.
func evaluateParams(expression string) runtime.EvaluateParams {
	return runtime.EvaluateParams{Expression: expression, AllowUnsafeEvalBlockedByCSP: ptr(true)}
}

func withUserGesture(params runtime.EvaluateParams) runtime.EvaluateParams {
	params.UserGesture = ptr(true)
	return params
}

// Unique IDs cannot be reused after a renderer swap. Do not fall back to the
// target's default world when a frame document disappears between validation and evaluation.
func scopeEvaluation(ctx context.Context, params runtime.EvaluateParams) runtime.EvaluateParams {
	world, _ := ctx.Value(executionContextKey{}).(frameWorld)
	if world.uniqueID != "" {
		params.UniqueContextID = world.uniqueID
	}
	return params
}

// HandlerResponse is the typed wire-neutral result returned by a biloba.js atomic handler.
type HandlerResponse struct {
	Success bool   `json:"success"`
	Err     string `json:"error"`
	Result  any    `json:"result"`
	Found   *bool  `json:"found"`
	// Fatal marks an error no amount of polling can fix: the selector names a pseudo-element, which only
	// the computed-style reads accept.
	Fatal bool `json:"fatal"`
	// Argument marks a fatal error as an argument the element can never take (a ValueLabel on a text
	// input) rather than a selector that can never work.
	Argument bool `json:"argument"`
	// Multiple marks a getValue result as a <select multiple>'s selected values; MultipleEach marks which
	// matches of getValueForEach are one.  Only the Go client reads them, to type those arrays as []string.
	Multiple     bool   `json:"multiple"`
	MultipleEach []bool `json:"multipleEach"`
}

// EvaluateContext evaluates JavaScript against an attached chromedp target without changing its executor.
func EvaluateContext(ctx context.Context, script string, awaitPromise bool, result any) error {
	encoded, err := EvaluateRawContext(ctx, script, awaitPromise)
	if err != nil {
		return err
	}
	if result == nil || len(encoded) == 0 {
		return nil
	}
	return json.Unmarshal(encoded, result)
}

// EvaluateRawContext evaluates JavaScript and returns its JSON encoding; undefined is empty bytes.
func EvaluateRawContext(ctx context.Context, script string, awaitPromise bool) ([]byte, error) {
	encoded, err := chromedp.Run(ctx, chromedp.EvaluateAsDevTools[[]byte](script, func(params *runtime.EvaluateParams) {
		params.AllowUnsafeEvalBlockedByCSP = ptr(true) // as cdproto's old constructor sent it
		params.UserGesture = ptr(true)
		*params = scopeEvaluation(ctx, *params)
		if awaitPromise {
			params.AwaitPromise = ptr(true)
		}
	}))
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

// RawJSArg is an argument that must land in a generated call as a raw JavaScript expression
// rather than as a JSON literal - biloba's JSVar is the implementation.  It marshals to a
// unique placeholder string, which EncodeArgs then swaps for the expression, so `app.count`
// is evaluated by the page instead of passed as the string "app.count".
type RawJSArg interface {
	// RawJSPlaceholder is the JSON-encoded token this argument marshals to.
	RawJSPlaceholder() string
	// RawJSExpression is the JavaScript source to substitute for that token.
	RawJSExpression() string
}

// EncodeArgs JSON-encodes an argument list into the `[...]` a spread call takes, honoring any
// RawJSArg in the list.  Every path that generates a JavaScript call from Go arguments goes
// through here - the biloba.js handler calls below and the runner's own JSFunc.Invoke - so an
// argument encodes identically no matter which path carries it.
func EncodeArgs(args ...any) (string, error) {
	encoded, err := json.Marshal(args)
	if err != nil {
		return "", err
	}
	out := string(encoded)
	for _, arg := range args {
		if raw, ok := arg.(RawJSArg); ok {
			// each placeholder is unique, so replacing the first occurrence replaces the right one
			out = strings.Replace(out, raw.RawJSPlaceholder(), raw.RawJSExpression(), 1)
		}
	}
	return out, nil
}

// BilobaMissing reports whether err, from calling biloba.js's handler (or, with handler "", from a
// script), is a page without biloba.js: a document that turned over before it was installed in it, or
// a page that cleared _biloba.  It is the one failure both clients reinstall biloba.js and run again
// for.  Anything else, a target that has gone away included, is the answer.
func BilobaMissing(err error, handler string) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "_biloba is not defined") ||
		(handler != "" && strings.Contains(message, "Cannot read properties of undefined (reading '"+handler+"')"))
}

// RunHandlerContext invokes one existing biloba.js handler atomically with an encoded selector.
func RunHandlerContext(ctx context.Context, name string, encodedSelector string, args ...any) (HandlerResponse, error) {
	return runHandlerContext(ctx, name, encodedSelector, false, args...)
}

// RunHandlerAsyncContext invokes a biloba.js handler that returns a Promise.
func RunHandlerAsyncContext(ctx context.Context, name string, encodedSelector string, args ...any) (HandlerResponse, error) {
	return runHandlerContext(ctx, name, encodedSelector, true, args...)
}

func runHandlerContext(ctx context.Context, name string, encodedSelector string, awaitPromise bool, args ...any) (HandlerResponse, error) {
	parameters := append([]any{encodedSelector}, args...)
	if encodedSelector == "" {
		parameters = append([]any{}, args...)
	}
	encoded, err := EncodeArgs(parameters...)
	if err != nil {
		return HandlerResponse{}, err
	}
	var response HandlerResponse
	err = EvaluateContext(ctx, fmt.Sprintf("_biloba.%s(...%s)", name, encoded), awaitPromise, &response)
	return response, err
}
