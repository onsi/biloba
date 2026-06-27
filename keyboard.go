package biloba

import (
	"fmt"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"
	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

/*
Key represents a single named key (e.g. Enter, Tab, Escape).  Use the [Keys] namespace to access the available keys, and pass them to [Biloba.Type] (to send to a selected element) or [Biloba.SendKeys] (to send to whatever currently has focus):

	Eventually("input").Should(b.Type(biloba.Keys.Enter))
	b.SendKeys(biloba.Keys.Escape) // to the focused element

A Key is a distinct type so the keyboard methods can tell a named key apart from literal text in the same call.

Read https://onsi.github.io/biloba/#keyboard-input to learn more about keyboard input
*/
type Key string

/*
Keys is a namespace of the named keys you can send with [Biloba.Type] and [Biloba.SendKeys].  The values mirror chromedp's keyboard runes (the [github.com/chromedp/chromedp/kb] package):

	Eventually("input.search").Should(b.Type(biloba.Keys.Enter))
	b.SendKeys(biloba.Keys.Escape) // sent to the currently focused element

It covers the editing, navigation, lock, and function keys you reach for in a browser test.  For an
exotic key not listed here (media, IME, launch keys) drop down to chromedp via b.Context and the
[github.com/chromedp/chromedp/kb] package.

Read https://onsi.github.io/biloba/#keyboard-input to learn more about keyboard input
*/
var Keys = struct {
	// editing & whitespace
	Backspace Key
	Tab       Key
	Enter     Key
	Escape    Key
	Space     Key
	Delete    Key
	Insert    Key

	// navigation
	ArrowDown  Key
	ArrowLeft  Key
	ArrowRight Key
	ArrowUp    Key
	End        Key
	Home       Key
	PageDown   Key
	PageUp     Key

	// locks
	CapsLock   Key
	NumLock    Key
	ScrollLock Key

	// misc control keys
	ContextMenu Key
	PrintScreen Key
	Pause       Key
	Help        Key
	Clear       Key

	// function keys
	F1  Key
	F2  Key
	F3  Key
	F4  Key
	F5  Key
	F6  Key
	F7  Key
	F8  Key
	F9  Key
	F10 Key
	F11 Key
	F12 Key
	F13 Key
	F14 Key
	F15 Key
	F16 Key
	F17 Key
	F18 Key
	F19 Key
	F20 Key
	F21 Key
	F22 Key
	F23 Key
	F24 Key
}{
	Backspace: Key(kb.Backspace),
	Tab:       Key(kb.Tab),
	Enter:     Key(kb.Enter),
	Escape:    Key(kb.Escape),
	Space:     Key(" "),
	Delete:    Key(kb.Delete),
	Insert:    Key(kb.Insert),

	ArrowDown:  Key(kb.ArrowDown),
	ArrowLeft:  Key(kb.ArrowLeft),
	ArrowRight: Key(kb.ArrowRight),
	ArrowUp:    Key(kb.ArrowUp),
	End:        Key(kb.End),
	Home:       Key(kb.Home),
	PageDown:   Key(kb.PageDown),
	PageUp:     Key(kb.PageUp),

	CapsLock:   Key(kb.CapsLock),
	NumLock:    Key(kb.NumLock),
	ScrollLock: Key(kb.ScrollLock),

	ContextMenu: Key(kb.ContextMenu),
	PrintScreen: Key(kb.PrintScreen),
	Pause:       Key(kb.Pause),
	Help:        Key(kb.Help),
	Clear:       Key(kb.Clear),

	F1:  Key(kb.F1),
	F2:  Key(kb.F2),
	F3:  Key(kb.F3),
	F4:  Key(kb.F4),
	F5:  Key(kb.F5),
	F6:  Key(kb.F6),
	F7:  Key(kb.F7),
	F8:  Key(kb.F8),
	F9:  Key(kb.F9),
	F10: Key(kb.F10),
	F11: Key(kb.F11),
	F12: Key(kb.F12),
	F13: Key(kb.F13),
	F14: Key(kb.F14),
	F15: Key(kb.F15),
	F16: Key(kb.F16),
	F17: Key(kb.F17),
	F18: Key(kb.F18),
	F19: Key(kb.F19),
	F20: Key(kb.F20),
	F21: Key(kb.F21),
	F22: Key(kb.F22),
	F23: Key(kb.F23),
	F24: Key(kb.F24),
}

// splitModifiers peels any b.Shift()/b.Ctrl()/b.Alt()/b.Meta() modifiers out of a keyboard method's
// variadic args, returning the remaining (selector/key/text) args alongside the held modifiers.
// Modifiers may appear in any position.
func splitModifiers(args []any) (rest []any, mods []clickModifier) {
	for _, a := range args {
		if m, ok := a.(Modifier); ok {
			mods = append(mods, m.modifier)
		} else {
			rest = append(rest, a)
		}
	}
	return rest, mods
}

// joinKeys concatenates the text/named-key parts of a keyboard call into a single string for
// chromedp.KeyEvent.  Each part must be a string (literal text) or a biloba.Key (a named key);
// mixing the two in one call is allowed (e.g. "x", Keys.Backspace, "y").
func joinKeys(parts []any) (string, error) {
	keys := ""
	for _, p := range parts {
		switch v := p.(type) {
		case Key:
			keys += string(v)
		case string:
			keys += v
		default:
			return "", fmt.Errorf("keys must be strings or biloba.Keys, got %T", v)
		}
	}
	return keys, nil
}

// dispatchKeys sends keys as real keyboard events via chromedp, holding any modifiers down for each
// key (so an app reading e.shiftKey/e.metaKey in a keydown handler sees them).  An empty key string
// is a no-op (callers use it to mean "focus only").
func (b *Biloba) dispatchKeys(keys string, mods []clickModifier) error {
	if keys == "" {
		return nil
	}
	var opts []chromedp.KeyOption
	if len(mods) > 0 {
		opts = append(opts, chromedp.KeyModifiers(modifierMask(mods)))
	}
	return chromedp.Run(b.Context, chromedp.KeyEvent(keys, opts...))
}

// focusAndSendKeys focuses the element matching selector (failing if it is missing, hidden, or
// disabled) then dispatches keys as real keyboard events via chromedp, holding mods down.  The
// element is resolved fresh in the browser so keydown/keypress/keyup all fire.
func (b *Biloba) focusAndSendKeys(selector any, keys string, mods []clickModifier) (bool, error) {
	if b.realistic {
		// realistically bring the element into view before focusing+typing (Playwright focuses
		// inputs via JS too, so the keys path is unchanged - only the scroll is added)
		if sr := b.runBilobaHandler("scrollIntoView", selector); sr.Error() != nil {
			return false, sr.Error()
		}
	}
	r := b.runBilobaHandler("focus", selector)
	if r.Error() != nil {
		return false, r.Error()
	}
	if !r.Success {
		return false, nil
	}
	if err := b.dispatchKeys(keys, mods); err != nil {
		return false, err
	}
	return true, nil
}

/*
Type(parts..., mods...) returns a Gomega matcher that sends keyboard input to the first element matching the matcher's actual selector as real keyboard events.  Unlike [Biloba.SetValue] (which sets the value directly and dispatches input/change events) Type focuses the element and dispatches genuine keydown/keypress/keyup events - exercising apps that are wired to real key events (search-as-you-type, editors, hotkeys).

The selector is supplied by Eventually/Expect, so the matcher polls until an element is found, focusable, and the input has been sent:

	Eventually("input.search").Should(b.Type("hello"))

The parts can be literal text strings, named keys from the [Keys] namespace, or a mix of the two (sent in order):

	Eventually("input.search").Should(b.Type("gophers", biloba.Keys.Enter)) // type then submit
	Eventually("#field").Should(b.Type("x", biloba.Keys.Backspace, "y"))     // mix text and named keys

You can hold keyboard modifiers ([Biloba.Shift], [Biloba.Ctrl], [Biloba.Alt], [Biloba.Meta]) down while typing (in any position) - handy for hotkeys like Cmd-A (select all):

	Eventually("input.search").Should(b.Type("a", b.Meta()))

To send keys to whatever element currently has focus (rather than selecting one), use [Biloba.SendKeys].

Read https://onsi.github.io/biloba/#keyboard-input to learn more about keyboard input
*/
func (b *Biloba) Type(args ...any) types.GomegaMatcher {
	rest, mods := splitModifiers(args)
	if len(rest) == 0 {
		return failingMatcher("Type requires text or named keys to send (optionally with modifiers like b.Shift())")
	}
	keys, err := joinKeys(rest)
	if err != nil {
		return failingMatcher("Type received an invalid argument: %s", err.Error())
	}
	return gcustom.MakeMatcher(func(selector any) (bool, error) {
		return b.focusAndSendKeys(selector, keys, mods)
	}).WithMessage("be typable")
}

/*
SendKeys() sends text and/or named keys (such as Enter, Tab, or Escape) as real keyboard events to whichever element currently has focus.  Use the [Keys] namespace for the named keys.

SendKeys does not select an element - it targets the focused element, so focus something first (via [Biloba.Click], [Biloba.Focus], or [Biloba.Type]):

	Eventually("#editor").Should(b.Focus())
	b.SendKeys(biloba.Keys.Escape)             // send Escape to the focused editor
	b.SendKeys("x", biloba.Keys.Backspace)     // mix text and named keys

Hold keyboard modifiers ([Biloba.Shift], [Biloba.Ctrl], [Biloba.Alt], [Biloba.Meta]) down by passing them alongside the keys (in any position) - so an app reading e.shiftKey/e.metaKey in a keydown handler sees them:

	b.SendKeys(biloba.Keys.Enter, b.Meta())    // Cmd-Enter to the focused element

SendKeys is one of the few methods that acts immediately rather than returning a matcher - because it targets the focused element there is no selector to poll on.  To send keys to a *selected* element, use the [Biloba.Type] matcher instead (which polls until the element is ready, focuses it, then sends the keys):

	Eventually("input.search").Should(b.Type(biloba.Keys.Enter))

Read https://onsi.github.io/biloba/#keyboard-input to learn more about keyboard input
*/
func (b *Biloba) SendKeys(args ...any) {
	b.gt.Helper()
	rest, mods := splitModifiers(args)
	if len(rest) == 0 {
		b.gt.Fatalf("SendKeys requires at least one key to send")
		return
	}
	keys, err := joinKeys(rest)
	if err != nil {
		b.gt.Fatalf("SendKeys received an invalid key: %s", err.Error())
		return
	}
	if err := b.dispatchKeys(keys, mods); err != nil {
		b.gt.Fatalf("Failed to send keys:\n%s", err.Error())
	}
}
