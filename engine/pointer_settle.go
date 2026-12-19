package engine

import "fmt"

// PointerMoveChange decides whether a realistic click may go ahead once the pointer has moved onto the
// point it measured.  Moving the pointer runs the page's own handlers (pointerenter, mousemove, :hover
// rules), and they can move the target, cover it, replace it or disable it before the press.  after is
// the point the client measured again, with refusal the error it got when that measurement said a real
// click would not land.  It returns "", or why the click must be tried again from the start.
func PointerMoveChange(before, after Point, refusal error) string {
	if refusal != nil {
		return "the page changed the target when the pointer moved onto it: " + refusal.Error()
	}
	if abs(after.X-before.X) > 1 || abs(after.Y-before.Y) > 1 {
		return fmt.Sprintf("the page changed the target when the pointer moved onto it: the point moved from (%.1f,%.1f) to (%.1f,%.1f)", before.X, before.Y, after.X, after.Y)
	}
	return ""
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
