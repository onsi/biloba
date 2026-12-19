package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/onsi/biloba/engine"
)

var _ = Describe("RealisticSetValue", Label("no-browser"), func() {
	var kind string
	var results map[string]engine.HandlerResponse
	var ready bool
	var steps []string
	var ops engine.RealisticSetValueOps
	// what the page looks like once the pointer has moved onto the control: the handler answers (by name,
	// when the handler is asked a second time), and where Point puts the control then
	var settled map[string]engine.HandlerResponse
	var settledAt engine.Point
	var settledErr error
	var pointCalls int

	BeforeEach(func() {
		kind, ready, steps = "text", true, nil
		results = map[string]engine.HandlerResponse{}
		settled, settledAt, settledErr, pointCalls = map[string]engine.HandlerResponse{}, engine.Point{X: 1, Y: 2}, nil, 0
		handler := func(name string, args ...any) (engine.HandlerResponse, error) {
			steps = append(steps, fmt.Sprint(append([]any{name}, args...)))
			if name == "inputKind" {
				return engine.HandlerResponse{Success: true, Result: kind}, nil
			}
			if r, ok := settled[name]; ok && (name == "measurePointNow" || (len(args) == 2 && args[1] == true)) {
				return r, nil
			}
			if r, ok := results[name]; ok {
				return r, nil
			}
			return engine.HandlerResponse{Success: true}, nil
		}
		ops = engine.RealisticSetValueOps{
			Operation:    "realistic set value",
			Handler:      handler,
			HandlerAsync: handler,
			Point: func(name string, _ engine.HandlerResponse) (engine.Point, bool, error) {
				steps = append(steps, "point "+name)
				pointCalls++
				if pointCalls > 1 {
					return settledAt, settledErr == nil, settledErr
				}
				return engine.Point{X: 1, Y: 2}, ready, nil
			},
			Move: func(p engine.Point) error {
				steps = append(steps, fmt.Sprintf("move %v,%v", p.X, p.Y))
				return nil
			},
			Click: func(p engine.Point) error {
				steps = append(steps, fmt.Sprintf("click %v,%v", p.X, p.Y))
				return nil
			},
			Keys: func(text string) error {
				steps = append(steps, "keys "+text)
				return nil
			},
		}
	})

	It("clicks a text input to focus it, clears it, types and blurs", func() {
		Expect(engine.RealisticSetValue(42, ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStablePoint]", "point scrollToStablePoint", "move 1,2", "[measurePointNow]", "point scrollToStablePoint", "click 1,2", "[setProperty value ]", "keys 42", "[blur]"}))
	})

	It("reports a text input that is not actionable yet without typing", func() {
		ready = false
		Expect(engine.RealisticSetValue("hi", ops)).To(BeFalse())
		Expect(steps).NotTo(ContainElement("keys hi"))
	})

	It("clicks a checkbox only when its handler does not say it is already in the desired state", func() {
		kind = "checkbox"
		results["scrollToStableCheckboxPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"satisfied": true}}
		Expect(engine.RealisticSetValue(true, ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableCheckboxPoint true]"}))

		steps = nil
		results["scrollToStableCheckboxPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"x": 1.0, "y": 2.0}}
		Expect(engine.RealisticSetValue(false, ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableCheckboxPoint false]", "point scrollToStableCheckboxPoint", "move 1,2", "[scrollToStableCheckboxPoint false true]", "point scrollToStableCheckboxPoint", "click 1,2"}))
	})

	Describe("when the pointer moving onto the control changes the page", func() {
		It("leaves a checkbox alone that the page checked on the way", func() {
			kind = "checkbox"
			results["scrollToStableCheckboxPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"x": 1.0, "y": 2.0}}
			settled["scrollToStableCheckboxPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"satisfied": true}}
			Expect(engine.RealisticSetValue(true, ops)).To(BeTrue())
			Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableCheckboxPoint true]", "point scrollToStableCheckboxPoint", "move 1,2", "[scrollToStableCheckboxPoint true true]"}))
		})

		It("leaves a radio alone that the page selected on the way", func() {
			kind = "radio"
			results["scrollToStableRadioPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"checked": false}}
			settled["scrollToStableRadioPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"checked": true}}
			Expect(engine.RealisticSetValue("b", ops)).To(BeTrue())
			Expect(steps).NotTo(ContainElement(HavePrefix("click")))
		})

		It("does not press when the page covered or disabled the control, and says so", func() {
			settledErr = errors.New("hit-test at its centre landed on div#cover")
			done, err := engine.RealisticSetValue("hi", ops)
			Expect(done).To(BeFalse())
			Expect(err).To(MatchError(ContainSubstring("the page changed the target when the pointer moved onto it: hit-test at its centre landed on div#cover")))
			Expect(steps).NotTo(ContainElement(HavePrefix("click")))
			Expect(steps).NotTo(ContainElement(HavePrefix("keys")))
		})

		It("does not press when the page moved the control, and presses where it is once it has settled", func() {
			settledAt = engine.Point{X: 40, Y: 50}
			done, err := engine.RealisticSetValue("hi", ops)
			Expect(done).To(BeFalse())
			Expect(err).To(MatchError(ContainSubstring("the point moved from (1.0,2.0) to (40.0,50.0)")))
			Expect(steps).NotTo(ContainElement(HavePrefix("click")))
		})

		It("presses at the settled point when the page only nudged the control", func() {
			settledAt = engine.Point{X: 1.4, Y: 2.5}
			Expect(engine.RealisticSetValue("hi", ops)).To(BeTrue())
			Expect(steps).To(ContainElement("click 1.4,2.5"))
		})
	})

	It("takes a named bool type as the boolean it is", func() {
		type checked bool
		kind = "checkbox"
		results["scrollToStableCheckboxPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"x": 1.0, "y": 2.0}}
		Expect(engine.RealisticSetValue(checked(true), ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableCheckboxPoint true]", "point scrollToStableCheckboxPoint", "move 1,2", "[scrollToStableCheckboxPoint true true]", "point scrollToStableCheckboxPoint", "click 1,2"}))
	})

	It("does not click a checkbox that is not actionable yet", func() {
		kind, ready = "checkbox", false
		Expect(engine.RealisticSetValue(true, ops)).To(BeFalse())
		Expect(steps).NotTo(ContainElement(HavePrefix("click")))
	})

	It("refuses a checkbox value that is not a boolean", func() {
		kind = "checkbox"
		done, err := engine.RealisticSetValue("yes", ops)
		Expect(done).To(BeFalse())
		var e *engine.Error
		Expect(errors.As(err, &e)).To(BeTrue())
		Expect(e.Code).To(Equal(engine.CodeInvalidArgument))
		Expect(err).To(MatchError("realistic set value: checkboxes only accept boolean values"))
	})

	It("types a number as the digits it was written with, whatever type holds it", func() {
		for value, typed := range map[any]string{
			12345678901:          "12345678901",
			int64(12345678901):   "12345678901",
			float64(12345678901): "12345678901",
			1.5:                  "1.5",
			json.Number("1e21"):  "1e21",
			true:                 "true",
			false:                "false",
			"as is":              "as is",
			"":                   "",
			nil:                  "",
		} {
			steps = nil
			Expect(engine.RealisticSetValue(value, ops)).To(BeTrue(), "%#v", value)
			Expect(steps).To(ContainElement("keys "+typed), "%#v", value)
		}
	})

	It("refuses a label wrapper on anything but a select, in either client's form", func() {
		for _, kindName := range []string{"text", "checkbox", "radio"} {
			kind = kindName
			for _, label := range []any{map[string]any{"__biloba_value_label": "Sonnet"}, labelLike("Sonnet")} {
				steps = nil
				done, err := engine.RealisticSetValue(label, ops)
				Expect(done).To(BeFalse())
				var e *engine.Error
				Expect(errors.As(err, &e)).To(BeTrue())
				Expect(e.Code).To(Equal(engine.CodeInvalidArgument))
				Expect(err).To(MatchError("realistic set value: ValueLabel is only supported for <select> elements"))
				Expect(steps).To(Equal([]string{"[inputKind]"})) // nothing typed, nothing clicked
			}
		}
	})

	It("passes a label wrapper to a select", func() {
		kind = "select"
		results["setValue"] = engine.HandlerResponse{Success: true}
		Expect(engine.RealisticSetValue(labelLike("Sonnet"), ops)).To(BeTrue())
	})

	It("clicks the radio holding the value unless it is already checked", func() {
		kind = "radio"
		results["scrollToStableRadioPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"checked": true}}
		Expect(engine.RealisticSetValue("b", ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableRadioPoint b]"}))

		steps = nil
		results["scrollToStableRadioPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"checked": false}}
		Expect(engine.RealisticSetValue("b", ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableRadioPoint b]", "point scrollToStableRadioPoint", "move 1,2", "[scrollToStableRadioPoint b true]", "point scrollToStableRadioPoint", "click 1,2"}))
	})

	It("sets a select through the JS path", func() {
		kind = "select"
		results["setValue"] = engine.HandlerResponse{Success: false}
		Expect(engine.RealisticSetValue("x", ops)).To(BeFalse())
		results["setValue"] = engine.HandlerResponse{Success: true}
		Expect(engine.RealisticSetValue("x", ops)).To(BeTrue())
		Expect(steps).NotTo(ContainElement(HavePrefix("click")))
	})
})

// labelLike is how the Go client's ValueLabel crosses a JSON boundary.
type labelLike string

func (l labelLike) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"__biloba_value_label": string(l)})
}
