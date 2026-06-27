package biloba

import (
	"fmt"

	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

// clickModifier is a keyboard modifier held down during a pointer interaction (shift-click,
// ctrl-click, ...) or keyboard input (Shift-Enter, ...).  It is internal: users build modifiers with
// b.Shift/Ctrl/Alt/Meta.  The string values double as the keys the biloba.js pointer handlers read
// (see pointerConfig.encode).
type clickModifier string

const (
	modShift   clickModifier = "shift"
	modControl clickModifier = "control"
	modAlt     clickModifier = "alt"
	modMeta    clickModifier = "meta" // Command on macOS, the Windows key elsewhere
)

// pointerConfig accumulates the optional knobs (offset position, held modifiers) for a pointer
// interaction.  It is built up by applying PointerOptions and consumed by both the fast JS path
// (via encode) and the realistic CDP path (via resolvePointerTarget/modifierMask).
type pointerConfig struct {
	offsetX, offsetY float64
	hasOffset        bool
	modifiers        []clickModifier
}

// encode renders the config into the plain object the biloba.js pointer handlers expect.  An
// empty config encodes to an empty object, which the handlers treat as "no offset, no modifiers"
// and so take the native element.click() fast path.
func (cfg pointerConfig) encode() map[string]any {
	o := map[string]any{}
	if cfg.hasOffset {
		o["hasOffset"], o["ox"], o["oy"] = true, cfg.offsetX, cfg.offsetY
	}
	for _, m := range cfg.modifiers {
		o[string(m)] = true
	}
	return o
}

/*
PointerOption configures a pointer interaction.  Build positional options with [Biloba.At] and
modifier options with [Biloba.Shift], [Biloba.Ctrl], [Biloba.Alt], and [Biloba.Meta], then pass
them after the selector (or, in the matcher form, in place of it):

	Eventually("#canvas").Should(b.Click(b.At(30, 40), b.Shift()))
	Eventually("#canvas").Should(b.Click(b.At(30, 40), b.Shift()))

Options are honored by Click, DblClick, RightClick, MiddleClick, and Tap (Tap ignores keyboard
modifiers, which don't apply to touch).

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
type PointerOption func(*pointerConfig)

/*
Modifier is a held keyboard modifier - Shift, Ctrl, Alt, or Meta - shared by pointer interactions
(shift-click) and keyboard input (Shift-Enter).  Build them with [Biloba.Shift], [Biloba.Ctrl],
[Biloba.Alt], and [Biloba.Meta] and pass them to a pointer method ([Biloba.Click] and friends) or a
keyboard method ([Biloba.Type], [Biloba.SendKeys]):

	Eventually("#row").Should(b.Click(b.Shift()))                     // shift-click
	Eventually("textarea").Should(b.Type(biloba.Keys.Enter, b.Shift())) // Shift-Enter

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
type Modifier struct{ modifier clickModifier }

/*
At(offsetX, offsetY) targets a point measured in CSS pixels from the element's top-left corner
(matching Playwright's position option), instead of the element's center:

	Eventually("#canvas").Should(b.Click(b.At(30, 40)))   // click 30px right and 40px down from the top-left corner

The interaction carries the real coordinates, so apps reading e.clientX/e.offsetX see the point
you targeted.  In fast mode, adding any option makes the click dispatch synthetic MouseEvents at
those coordinates instead of calling element.click() - see [Biloba.Click].

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) At(offsetX, offsetY float64) PointerOption {
	return func(c *pointerConfig) { c.offsetX, c.offsetY, c.hasOffset = offsetX, offsetY, true }
}

/*
Shift() holds the Shift key down during a pointer interaction or keyboard input:

	Eventually("#row").Should(b.Click(b.Shift()))                           // shift-click
	Eventually("textarea").Should(b.Type(biloba.Keys.Enter, b.Shift())) // Shift-Enter

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Shift() Modifier { return Modifier{modShift} }

/*
Ctrl() holds the Control key down during a pointer interaction (e.g. ctrl-click) or keyboard input.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Ctrl() Modifier { return Modifier{modControl} }

/*
Alt() holds the Alt/Option key down during a pointer interaction (e.g. alt-click) or keyboard input.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Alt() Modifier { return Modifier{modAlt} }

/*
Meta() holds the Meta key down during a pointer interaction (e.g. cmd-click) or keyboard input -
Command on macOS, the Windows key elsewhere.

Read https://onsi.github.io/biloba/#interacting-with-elements to learn more about interacting with elements
*/
func (b *Biloba) Meta() Modifier { return Modifier{modMeta} }

// applyPointerOption applies a positional option (b.At, a PointerOption) or a shared modifier
// (b.Shift/b.Ctrl/..., a Modifier) to cfg, reporting whether a was one of those option types
// (false => it's a selector or an invalid argument).
func applyPointerOption(a any, cfg *pointerConfig) bool {
	switch o := a.(type) {
	case PointerOption:
		o(cfg)
	case Modifier:
		cfg.modifiers = append(cfg.modifiers, o.modifier)
	default:
		return false
	}
	return true
}

// parsePointerArgs folds a pointer method's variadic args into a pointerConfig.  Every pointer
// method is matcher-only now (the selector is supplied by Eventually/Expect), so the args are only
// PointerOptions/Modifiers (b.At/b.Shift/...).  A non-option arg (most commonly a stray selector,
// left over from the old immediate form) is a programmer error reported via the returned error.
func (b *Biloba) parsePointerArgs(args []any) (cfg pointerConfig, err error) {
	for _, a := range args {
		if !applyPointerOption(a, &cfg) {
			return cfg, fmt.Errorf("expected a biloba pointer option (b.At/b.Shift/...), got %T", a)
		}
	}
	return cfg, nil
}

// pointerInteraction wires up the fast/realistic fork that every single-selector pointer interaction
// shares.  It is matcher-only: the selector is the matcher's actual, and act performs the interaction
// on it, returning (didIt, err) - a non-nil err is a hard failure (missing/hidden element) and a
// false didIt with a nil err is a soft "present but not actionable yet".  Either way Eventually
// retries; Biloba itself never polls.
func (b *Biloba) pointerInteraction(verb, matcherMessage string, args []any, act func(selector any, cfg pointerConfig) (bool, error)) types.GomegaMatcher {
	cfg, err := b.parsePointerArgs(args)
	if err != nil {
		return failingMatcher("Failed to %s: %s", verb, err.Error())
	}
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return act(selector, cfg)
	}).WithMessage(matcherMessage)
}

// performClick / performDblClick / performRightClick / performMiddleClick / performTap are the
// fork points handed to pointerInteraction: each routes to the realistic CDP path when the tab is
// realistic, and otherwise to the fast JS handler, passing the encoded option object along.
func (b *Biloba) performClick(selector any, cfg pointerConfig) (bool, error) {
	if b.realistic {
		return b.realisticClick(selector, cfg)
	}
	return b.runBilobaHandler("click", selector, cfg.encode()).MatcherResult()
}

func (b *Biloba) performDblClick(selector any, cfg pointerConfig) (bool, error) {
	if b.realistic {
		return b.realisticDblClick(selector, cfg)
	}
	return b.runBilobaHandler("dblClick", selector, cfg.encode()).MatcherResult()
}

func (b *Biloba) performRightClick(selector any, cfg pointerConfig) (bool, error) {
	if b.realistic {
		return b.realisticRightClick(selector, cfg)
	}
	return b.runBilobaHandler("rightClick", selector, cfg.encode()).MatcherResult()
}

func (b *Biloba) performMiddleClick(selector any, cfg pointerConfig) (bool, error) {
	if b.realistic {
		return b.realisticMiddleClick(selector, cfg)
	}
	return b.runBilobaHandler("middleClick", selector, cfg.encode()).MatcherResult()
}

func (b *Biloba) performTap(selector any, cfg pointerConfig) (bool, error) {
	if b.realistic {
		return b.realisticTap(selector, cfg)
	}
	return b.runBilobaHandler("tap", selector, cfg.encode()).MatcherResult()
}

// performHover ignores cfg - Hover takes no pointer options (it has no button to position or
// modify) - but it shares the same fast/realistic fork shape, so it rides pointerInteraction too.
func (b *Biloba) performHover(selector any, _ pointerConfig) (bool, error) {
	if b.realistic {
		return b.realisticHover(selector)
	}
	return b.runBilobaHandler("hover", selector).MatcherResult()
}
