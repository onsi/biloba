package engine_test

import (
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

	BeforeEach(func() {
		kind, ready, steps = "text", true, nil
		results = map[string]engine.HandlerResponse{}
		handler := func(name string, args ...any) (engine.HandlerResponse, error) {
			steps = append(steps, fmt.Sprint(append([]any{name}, args...)))
			if name == "inputKind" {
				return engine.HandlerResponse{Success: true, Result: kind}, nil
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
				return engine.Point{X: 1, Y: 2}, ready, nil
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
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStablePoint]", "point scrollToStablePoint", "click 1,2", "[setProperty value ]", "keys 42", "[blur]"}))
	})

	It("reports a text input that is not actionable yet without typing", func() {
		ready = false
		Expect(engine.RealisticSetValue("hi", ops)).To(BeFalse())
		Expect(steps).NotTo(ContainElement("keys hi"))
	})

	It("clicks a checkbox only when it is not in the desired state", func() {
		kind = "checkbox"
		results["getValue"] = engine.HandlerResponse{Success: true, Result: true}
		Expect(engine.RealisticSetValue(true, ops)).To(BeTrue())
		Expect(steps).NotTo(ContainElement(HavePrefix("click")))
		Expect(engine.RealisticSetValue(false, ops)).To(BeTrue())
		Expect(steps).To(ContainElement("click 1,2"))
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

	It("clicks the radio holding the value unless it is already checked", func() {
		kind = "radio"
		results["scrollToStableRadioPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"checked": true}}
		Expect(engine.RealisticSetValue("b", ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableRadioPoint b]"}))

		steps = nil
		results["scrollToStableRadioPoint"] = engine.HandlerResponse{Success: true, Result: map[string]any{"checked": false}}
		Expect(engine.RealisticSetValue("b", ops)).To(BeTrue())
		Expect(steps).To(Equal([]string{"[inputKind]", "[scrollToStableRadioPoint b]", "point scrollToStableRadioPoint", "click 1,2"}))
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
