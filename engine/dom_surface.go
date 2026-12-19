package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// TextMode selects the browser text representation returned by a text read.
type TextMode string

const (
	InnerText      TextMode = "innerText"
	TextContent    TextMode = "textContent"
	NormalizedText TextMode = "normalizedText"
)

// NameSpec controls whether an absent attribute or property blocks a read.
type NameSpec struct {
	Name     string
	Required bool
}

func RequiredName(name string) NameSpec { return NameSpec{Name: name, Required: true} }
func OptionalName(name string) NameSpec { return NameSpec{Name: name} }

type allowMissingName struct {
	Name string `json:"__biloba_allow_missing"`
}

// MatchScope selects the first match or every current match for a mutation.
type MatchScope uint8

const (
	FirstMatch MatchScope = iota
	AllMatches
)

// InteractionMode selects atomic JavaScript simulation or trusted CDP input.
type InteractionMode uint8

const (
	Fast InteractionMode = iota
	Realistic
)

type MouseButton uint8

const (
	LeftButton MouseButton = iota
	RightButton
	MiddleButton
)

type Modifier uint8

const (
	ShiftModifier Modifier = 1 << iota
	ControlModifier
	AltModifier
	MetaModifier
)

type Point struct{ X, Y float64 }

// ValueLabel selects an option by its rendered label instead of its raw value.
type ValueLabel struct {
	Label string `json:"__biloba_value_label"`
}

func OptionLabel(label string) ValueLabel { return ValueLabel{Label: label} }

type PointerOptions struct {
	Mode      InteractionMode
	Offset    *Point
	Modifiers Modifier
}

type ClickOptions struct {
	Mode      InteractionMode
	Button    MouseButton
	Count     int
	Offset    *Point
	Modifiers Modifier
}

type ScrollIntoViewOptions struct {
	Container    Selector
	TopOffset    float64
	HasTopOffset bool
	// Block and Inline align the element as the DOM's scrollIntoView({block, inline}) does: "start",
	// "center", "end", or "nearest".  Empty leaves the axis at its default (start, nearest); setting either
	// is an alignment, which cannot be combined with a top offset.
	Block  string
	Inline string
}

// ScrollPosition is what ScrollTo writes: an axis left nil is not touched.
type ScrollPosition struct {
	Left *float64
	Top  *float64
}

type KeyboardOptions struct {
	Mode      InteractionMode
	Modifiers Modifier
}

// Selection chooses all text, a one-based substring occurrence, or a flat character range.
type Selection struct {
	Substring  string
	Occurrence int
	Start      int
	End        int
	Range      bool
}

type ElementState string

const (
	StateVisible   ElementState = "visible"
	StateEnabled   ElementState = "enabled"
	StateClickable ElementState = "clickable"
	StateChecked   ElementState = "checked"
	StateFocused   ElementState = "focused"
)

type Box struct {
	Top          float64 `json:"top"`
	Left         float64 `json:"left"`
	Width        float64 `json:"width"`
	Height       float64 `json:"height"`
	Bottom       float64 `json:"bottom"`
	Right        float64 `json:"right"`
	CenterX      float64 `json:"centerX"`
	CenterY      float64 `json:"centerY"`
	ClientWidth  float64 `json:"clientWidth"`
	ClientHeight float64 `json:"clientHeight"`
}

type ScrollOffset struct {
	Top     float64 `json:"top"`
	Left    float64 `json:"left"`
	MaxTop  float64 `json:"maxTop"`
	MaxLeft float64 `json:"maxLeft"`
}
type Offset struct {
	Top  float64 `json:"top"`
	Left float64 `json:"left"`
}
type BoxPair struct {
	Subject Box `json:"subject"`
	Other   Box `json:"other"`
}
type BoxDelta struct {
	Top     float64 `json:"top"`
	Left    float64 `json:"left"`
	Width   float64 `json:"width"`
	Height  float64 `json:"height"`
	Bottom  float64 `json:"bottom"`
	Right   float64 `json:"right"`
	CenterX float64 `json:"centerX"`
	CenterY float64 `json:"centerY"`
}

type GeometryRelation string

const (
	Above    GeometryRelation = "above"
	Below    GeometryRelation = "below"
	LeftOf   GeometryRelation = "leftOf"
	RightOf  GeometryRelation = "rightOf"
	Encloses GeometryRelation = "encloses"
	Overlaps GeometryRelation = "overlaps"
)

type DocumentOrder string

const (
	Before       DocumentOrder = "before"
	After        DocumentOrder = "after"
	Same         DocumentOrder = "same"
	Disconnected DocumentOrder = "disconnected"
)

func (s *Session) TextContent(ctx context.Context, selector Selector) (Observation, error) {
	return s.TextByMode(ctx, selector, TextContent)
}

func (s *Session) TextByMode(ctx context.Context, selector Selector, mode TextMode) (Observation, error) {
	property, err := textProperty(mode)
	if err != nil {
		return Observation{}, err
	}
	response, err := s.handler(ctx, "getProperty", selector, property)
	observation := response.observation(response.Result)
	if err == nil && mode == NormalizedText {
		observation.Value = normalizeWhitespace(fmt.Sprint(observation.Value))
	}
	return observation, err
}

func (s *Session) Texts(ctx context.Context, selector Selector, mode TextMode) (Observation, error) {
	property, err := textProperty(mode)
	if err != nil {
		return Observation{}, err
	}
	response, err := s.handler(ctx, "getPropertyForEach", selector, property)
	observation := response.observation(response.Result)
	if err == nil && mode == NormalizedText {
		values, _ := observation.Value.([]any)
		for index := range values {
			values[index] = normalizeWhitespace(fmt.Sprint(values[index]))
		}
	}
	return observation, err
}

func textProperty(mode TextMode) (string, error) {
	switch mode {
	// NormalizedText is Go's HaveText: whitespace-normalized innerText, i.e. the rendered, visible
	// text.  Normalizing textContent instead would quietly hand back the text of display:none
	// children and of <script>/<style> bodies, and would ignore CSS text-transform - the differences
	// docs/index.md tells callers to reach for HaveText to avoid.
	case InnerText, NormalizedText:
		return "innerText", nil
	case TextContent:
		return "textContent", nil
	default:
		return "", invalidArgument("read text", fmt.Sprintf("unsupported text mode %q", mode))
	}
}

func normalizeWhitespace(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func (s *Session) Classes(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getProperty", selector, "classList")
	return response.observation(response.Result), err
}

func (s *Session) ClassesForEach(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getPropertyForEach", selector, "classList")
	return response.observation(response.Result), err
}

func (s *Session) DistinctAttributeCount(ctx context.Context, selector Selector, attribute string) (Observation, error) {
	if attribute == "" {
		return Observation{}, invalidArgument("count distinct attributes", "attribute name must not be empty")
	}
	response, err := s.handler(ctx, "distinctCountByAttr", selector, attribute)
	return response.observation(intValue(response.Result)), err
}

func (s *Session) Attributes(ctx context.Context, selector Selector, names []NameSpec) (Observation, error) {
	args, err := encodeNameSpecs("read attributes", names)
	if err != nil {
		return Observation{}, err
	}
	response, err := s.handler(ctx, "getAttributesP", selector, args)
	return response.observation(response.Result), err
}

func (s *Session) AttributesForEach(ctx context.Context, selector Selector, names []string) (Observation, error) {
	if err := validateNames("read attributes for each", names); err != nil {
		return Observation{}, err
	}
	response, err := s.handler(ctx, "getAttributesForEach", selector, names)
	return response.observation(response.Result), err
}

func (s *Session) JSONAttribute(ctx context.Context, selector Selector, name string) (Observation, error) {
	if name == "" {
		return Observation{}, invalidArgument("read JSON attribute", "attribute name must not be empty")
	}
	response, err := s.handler(ctx, "getAttributesP", selector, []any{name})
	if err != nil {
		return response.observation(response.Result), err
	}
	// What the page holds can change, so these are worth retrying, unlike an invalid argument.
	notYet := func(message string) error {
		return &Error{Code: CodeActionFailed, Operation: "read JSON attribute", Message: message}
	}
	attributes, ok := response.Result.(map[string]any)
	if !ok {
		return Observation{}, notYet("browser returned malformed attributes")
	}
	raw, ok := attributes[name].(string)
	if !ok {
		return Observation{}, notYet(fmt.Sprintf("attribute %q is not a string", name))
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return Observation{Value: raw, Found: response.Found}, notYet(fmt.Sprintf("attribute %q is not valid JSON: %v", name, err))
	}
	return Observation{Value: value, Found: response.Found}, nil
}

func (s *Session) Properties(ctx context.Context, selector Selector, names []NameSpec) (Observation, error) {
	args, err := encodeNameSpecs("read properties", names)
	if err != nil {
		return Observation{}, err
	}
	response, err := s.handler(ctx, "getPropertiesP", selector, args)
	return response.observation(response.Result), err
}

func (s *Session) PropertiesForEach(ctx context.Context, selector Selector, names []string) (Observation, error) {
	if err := validateNames("read properties for each", names); err != nil {
		return Observation{}, err
	}
	response, err := s.handler(ctx, "getPropertiesForEach", selector, names)
	return response.observation(response.Result), err
}

func (s *Session) PropertyForEach(ctx context.Context, selector Selector, name string) (Observation, error) {
	if name == "" {
		return Observation{}, invalidArgument("read property for each", "property name must not be empty")
	}
	response, err := s.handler(ctx, "getPropertyForEach", selector, name)
	return response.observation(response.Result), err
}

func (s *Session) Values(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getValueForEach", selector)
	return response.observation(response.Result), err
}

func (s *Session) ValueLabels(ctx context.Context, selector Selector) (Observation, error) {
	response, err := s.handler(ctx, "getValueLabelForEach", selector)
	return response.observation(response.Result), err
}

func encodeNameSpecs(operation string, names []NameSpec) ([]any, error) {
	if len(names) == 0 {
		return nil, invalidArgument(operation, "at least one name is required")
	}
	args := make([]any, len(names))
	for index, spec := range names {
		if spec.Name == "" {
			return nil, invalidArgument(operation, "names must not be empty")
		}
		if spec.Required {
			args[index] = spec.Name
		} else {
			args[index] = allowMissingName{Name: spec.Name}
		}
	}
	return args, nil
}

func validateNames(operation string, names []string) error {
	if len(names) == 0 {
		return invalidArgument(operation, "at least one name is required")
	}
	for _, name := range names {
		if name == "" {
			return invalidArgument(operation, "names must not be empty")
		}
	}
	return nil
}

func (s *Session) SetProperty(ctx context.Context, selector Selector, path string, value any, scope MatchScope) error {
	if path == "" {
		return invalidArgument("set property", "property path must not be empty")
	}
	handler := "setProperty"
	if scope == AllMatches {
		handler = "setPropertyForEach"
	} else if scope != FirstMatch {
		return invalidArgument("set property", "unsupported match scope")
	}
	_, err := s.handler(ctx, handler, selector, path, value)
	return err
}

func (s *Session) State(ctx context.Context, selector Selector, state ElementState) (Observation, error) {
	var handler string
	switch state {
	case StateVisible:
		handler = "isVisible"
	case StateEnabled:
		handler = "isEnabled"
	case StateClickable:
		handler = "isClickable"
	case StateChecked:
		handler = "isChecked"
	case StateFocused:
		handler = "isFocused"
	default:
		return Observation{}, invalidArgument("read element state", fmt.Sprintf("unsupported element state %q", state))
	}
	response, err := s.handler(ctx, handler, selector)
	if err != nil && response.Found != nil && *response.Found && response.Err == "" {
		return response.observation(false), nil
	}
	return response.observation(response.Success), err
}

func (s *Session) AllState(ctx context.Context, selector Selector, state ElementState) (Observation, error) {
	handler := ""
	switch state {
	case StateVisible:
		handler = "eachIsVisible"
	case StateEnabled:
		handler = "eachIsEnabled"
	default:
		return Observation{}, invalidArgument("read every element state", "only visible and enabled support all-match reads")
	}
	response, err := s.handler(ctx, handler, selector)
	if err != nil && response.Err == "" {
		return response.observation(false), nil
	}
	return response.observation(response.Success), err
}

func (s *Session) Focus(ctx context.Context, selector Selector) error {
	_, err := s.handler(ctx, "focus", selector)
	return err
}
func (s *Session) Blur(ctx context.Context, selector Selector) error {
	_, err := s.handler(ctx, "blur", selector)
	return err
}

// BlurFocused blurs the document's focused element (a frame handle's own document, on a frame handle).
// With nothing focused - no activeElement, or the <body> - it does nothing and succeeds.
func (s *Session) BlurFocused(ctx context.Context) error {
	_, err := s.handler(ctx, "blurFocused", Selector{})
	return err
}

// FocusedElement describes the element holding focus in the document, "" when nothing does (no
// activeElement, or the <body>).  A focused <iframe> is the element that holds focus.
func (s *Session) FocusedElement(ctx context.Context) (string, error) {
	response, err := s.handler(ctx, "describeFocused", Selector{})
	if err != nil {
		return "", err
	}
	description, _ := response.Result.(string)
	return description, nil
}

func (s *Session) Hover(ctx context.Context, selector Selector, mode InteractionMode) error {
	if mode == Fast {
		_, err := s.handler(ctx, "hover", selector)
		return err
	}
	if mode != Realistic {
		return invalidArgument("hover", "unsupported interaction mode")
	}
	return s.serial(ctx, "realistic hover", func(opCtx context.Context) error {
		point, err := s.stablePointerPoint(opCtx, selector)
		if err != nil {
			return err
		}
		if !point.inViewport {
			return &Error{Code: CodeActionFailed, Operation: "realistic hover", Message: "element is outside the viewport"}
		}
		return MouseMoveContext(opCtx, point.x, point.y)
	})
}

func (s *Session) TypeWith(ctx context.Context, selector Selector, keys string, options KeyboardOptions) error {
	if keys == "" {
		return invalidArgument("type", "keys must not be empty")
	}
	if options.Mode != Fast && options.Mode != Realistic {
		return invalidArgument("type", "unsupported interaction mode")
	}
	return s.serial(ctx, "type", func(opCtx context.Context) error {
		if options.Mode == Realistic {
			if _, err := s.runHandler(opCtx, "scrollIntoView", selector); err != nil {
				return err
			}
		}
		if _, err := s.runHandler(opCtx, "focus", selector); err != nil {
			return err
		}
		return KeyEventContext(opCtx, keys, chromedp.KeyModifiers(cdpModifiers(options.Modifiers)))
	})
}

func (s *Session) SendKeysWith(ctx context.Context, keys string, modifiers Modifier) error {
	if keys == "" {
		return invalidArgument("send keys", "keys must not be empty")
	}
	return s.serial(ctx, "send keys", func(opCtx context.Context) error {
		return KeyEventContext(opCtx, keys, chromedp.KeyModifiers(cdpModifiers(modifiers)))
	})
}

func (s *Session) ClickWith(ctx context.Context, selector Selector, options ClickOptions) error {
	if options.Count == 0 {
		return invalidArgument("click", "click count must be positive")
	}
	if options.Count < 0 || options.Count > 2 {
		return invalidArgument("click", "click count must be one or two")
	}
	if options.Button > MiddleButton {
		return invalidArgument("click", "unsupported mouse button")
	}
	if options.Mode == Fast {
		handler := "click"
		switch {
		case options.Button == LeftButton && options.Count == 2:
			handler = "dblClick"
		case options.Button == RightButton && options.Count == 1:
			handler = "rightClick"
		case options.Button == MiddleButton && options.Count == 1:
			handler = "middleClick"
		case options.Button != LeftButton || options.Count != 1:
			return invalidArgument("click", "unsupported fast click combination")
		}
		response, err := s.handler(ctx, handler, selector, pointerPayload(options.Offset, options.Modifiers))
		// biloba.js measures the topmost element at the target's centre before dispatching and reports
		// it only when it was not the target itself.  Dropping that leaves a swallowed click to fail
		// somewhere downstream, pointing nowhere near the click.  clicks.go renders the same fact.
		if err == nil {
			if occluder, ok := response.Result.(string); ok && occluder != "" {
				s.recordWarning(Warning{
					Code: WarningClickOccluded,
					Message: fmt.Sprintf("Click on %s was dispatched while %s was the topmost element at its centre - the click may have been swallowed. Consider asserting it is clickable first, or using realistic mode.",
						selector.Description(), occluder),
				})
			}
		}
		return err
	}
	if options.Mode != Realistic {
		return invalidArgument("click", "unsupported interaction mode")
	}
	return s.serial(ctx, "realistic click", func(opCtx context.Context) error {
		point, err := s.resolvePointerTarget(opCtx, selector, options.Offset)
		if err != nil {
			return err
		}
		// moving the pointer runs the page's handlers, so look at the target again before pressing
		if err := MouseMoveContext(opCtx, point.x, point.y); err != nil {
			return err
		}
		point, err = s.settledPointerTarget(opCtx, selector, options.Offset, point)
		if err != nil {
			return err
		}
		return MousePressContext(opCtx, point.x, point.y, cdpButton(options.Button), options.Count, cdpModifiers(options.Modifiers))
	})
}

// ClickEach acts once on every element currently matching selector; it never waits for new matches.
func (s *Session) ClickEach(ctx context.Context, selector Selector, mode InteractionMode) error {
	if mode == Fast {
		_, err := s.handler(ctx, "clickEach", selector)
		return err
	}
	if mode != Realistic {
		return invalidArgument("click each", "unsupported interaction mode")
	}
	return s.serial(ctx, "realistic click each", func(opCtx context.Context) error {
		countResponse, err := s.runHandler(opCtx, "count", selector)
		if err != nil {
			return err
		}
		for index := 0; index < int(numeric(countResponse.Result)); index++ {
			pointResponse, pointErr := s.runHandler(opCtx, "scrollToAndPointAt", selector, index)
			if pointErr != nil {
				return pointErr
			}
			pointMap, ok := pointResponse.Result.(map[string]any)
			if !ok {
				continue
			}
			// a match that is disabled, off-screen or covered (in the page or in a frame's embedding page)
			// is skipped, as in the Go client's realistic click-each: nothing real would reach it
			if pointMap["enabled"] != true || pointMap["inViewport"] != true || pointMap["hittable"] != true {
				continue
			}
			point, reachable, translateErr := s.translatePointerPoint(opCtx, actionPoint{x: numeric(pointMap["x"]), y: numeric(pointMap["y"])})
			if translateErr != nil {
				return translateErr
			}
			if !reachable {
				continue
			}
			if moveErr := MouseMoveContext(opCtx, point.x, point.y); moveErr != nil {
				return moveErr
			}
			// the move ran the page's handlers: measure again, and skip the match if it has moved off,
			// been covered or been disabled, as for any unreachable match
			againResponse, againErr := s.runHandler(opCtx, "scrollToAndPointAt", selector, index, true)
			if againErr != nil {
				return againErr
			}
			againMap, ok := againResponse.Result.(map[string]any)
			if !ok || againMap["enabled"] != true || againMap["inViewport"] != true || againMap["hittable"] != true {
				continue
			}
			settled, reachable, translateErr := s.translatePointerPoint(opCtx, actionPoint{x: numeric(againMap["x"]), y: numeric(againMap["y"])})
			if translateErr != nil {
				return translateErr
			}
			if !reachable || PointerMoveChange(Point{X: point.x, Y: point.y}, Point{X: settled.x, Y: settled.y}, nil) != "" {
				continue
			}
			if clickErr := MousePressContext(opCtx, settled.x, settled.y, input.MouseButtonLeft, 1, 0); clickErr != nil {
				return clickErr
			}
		}
		return nil
	})
}

func (s *Session) Tap(ctx context.Context, selector Selector, options PointerOptions) error {
	if options.Mode == Fast {
		_, err := s.handler(ctx, "tap", selector, pointerPayload(options.Offset, options.Modifiers))
		return err
	}
	if options.Mode != Realistic {
		return invalidArgument("tap", "unsupported interaction mode")
	}
	return s.serial(ctx, "realistic tap", func(opCtx context.Context) error {
		point, err := s.resolvePointerTarget(opCtx, selector, options.Offset)
		if err != nil {
			return err
		}
		return TouchTapContext(opCtx, point.x, point.y)
	})
}

// settledPointerTarget measures the target again once the pointer has moved onto before, without
// scrolling or waiting, and says whether the click can still go ahead (see PointerMoveChange).  The
// point it returns is where the target is now.
func (s *Session) settledPointerTarget(ctx context.Context, selector Selector, offset *Point, before actionPoint) (actionPoint, error) {
	args := []any{}
	if offset != nil {
		args = append(args, offset.X, offset.Y)
	}
	var after actionPoint
	response, err := s.runHandler(ctx, "measurePointNow", selector, args...)
	if err == nil {
		after, err = s.actionablePointIn(ctx, response)
	}
	if message := PointerMoveChange(Point{X: before.x, Y: before.y}, Point{X: after.x, Y: after.y}, err); message != "" {
		return actionPoint{}, &Error{Code: CodeActionFailed, Operation: "resolve pointer target", Message: message}
	}
	return after, nil
}

func (s *Session) resolvePointerTarget(ctx context.Context, selector Selector, offset *Point) (actionPoint, error) {
	if offset == nil {
		return s.actionablePoint(ctx, selector)
	}
	// the point is measured and hit-tested where it will land, so a disabled element, an offset outside
	// the viewport and something covering that point (in the page or any parent frame) are all refused
	response, err := s.runHandlerAsync(ctx, "scrollToStableOffsetPoint", selector, offset.X, offset.Y)
	if err != nil {
		return actionPoint{}, err
	}
	return s.actionablePointIn(ctx, response)
}

func frameObscuredError() error {
	return &Error{Code: CodeActionFailed, Operation: "resolve pointer target", Message: "element is obscured by the page that embeds its frame"}
}

type stablePointerPoint struct {
	x, y                          float64
	enabled, inViewport, hittable bool
	reason                        string
}

func (s *Session) stablePointerPoint(ctx context.Context, selector Selector) (stablePointerPoint, error) {
	response, err := s.runHandlerAsync(ctx, "scrollToStablePoint", selector)
	if err != nil {
		return stablePointerPoint{}, err
	}
	point, ok := response.Result.(map[string]any)
	if !ok {
		return stablePointerPoint{}, malformed("resolve pointer target", response.Result)
	}
	x, xOK := number(point["x"])
	y, yOK := number(point["y"])
	if !xOK || !yOK {
		return stablePointerPoint{}, malformed("resolve pointer target", response.Result)
	}
	translated, reachable, err := s.translatePointerPoint(ctx, actionPoint{x: x, y: y})
	if err != nil {
		return stablePointerPoint{}, err
	}
	return stablePointerPoint{x: translated.x, y: translated.y, enabled: point["enabled"] == true, inViewport: point["inViewport"] == true, hittable: point["hittable"] == true && reachable, reason: pointReason(point, reachable)}, nil
}

// pointReason is why a real click at a measured point would be refused: what biloba.js said, or that
// the embedding page covers a point it found clear in the frame.
func pointReason(point map[string]any, reachable bool) string {
	if point["hittable"] == true && !reachable {
		return "the point is covered in the embedding document"
	}
	reason, _ := point["reason"].(string)
	return reason
}

// translateFramePoint maps a point in this session's viewport into the viewport of the renderer target
// that receives trusted CDP input (see TranslateFramePointsContext). A tab and an out-of-process frame
// receive input in their own viewport, so their points pass through.
func (s *Session) translateFramePoint(ctx context.Context, point actionPoint) (actionPoint, error) {
	points, err := s.translateFramePoints(ctx, []actionPoint{point})
	if err != nil {
		return actionPoint{}, err
	}
	return points[0], nil
}

// translatePointerPoint translates a pointer target like translateFramePoint and also reports whether
// trusted input at the translated point would land in this frame's document (see
// FramePointReachableContext).
func (s *Session) translatePointerPoint(ctx context.Context, point actionPoint) (actionPoint, bool, error) {
	translated, err := s.translateFramePoint(ctx, point)
	if err != nil || s.frameOOPIF || s.frameID == "" {
		return translated, err == nil, err
	}
	reachable, err := framePointReachable(ctx, s.frameID, translated)
	if err != nil {
		return actionPoint{}, false, err
	}
	return translated, reachable, nil
}

// translateFramePoints maps several points from one snapshot of the frame owner's geometry. A
// screenshot rectangle needs all four corners to agree even when page script is moving the frame.
func (s *Session) translateFramePoints(ctx context.Context, points []actionPoint) ([]actionPoint, error) {
	if s.frameOOPIF || s.frameID == "" {
		return points, nil
	}
	return translateFramePoints(ctx, s.frameID, points, true)
}

func pointerPayload(offset *Point, modifiers Modifier) map[string]any {
	payload := map[string]any{"shift": modifiers&ShiftModifier != 0, "control": modifiers&ControlModifier != 0, "alt": modifiers&AltModifier != 0, "meta": modifiers&MetaModifier != 0}
	if offset != nil {
		payload["hasOffset"], payload["ox"], payload["oy"] = true, offset.X, offset.Y
	}
	return payload
}

func cdpButton(button MouseButton) input.MouseButton {
	switch button {
	case RightButton:
		return input.MouseButtonRight
	case MiddleButton:
		return input.MouseButtonMiddle
	default:
		return input.MouseButtonLeft
	}
}

func cdpModifiers(modifiers Modifier) chromedp.Modifier {
	var result chromedp.Modifier
	if modifiers&AltModifier != 0 {
		result |= chromedp.ModifierAlt
	}
	if modifiers&ControlModifier != 0 {
		result |= chromedp.ModifierCtrl
	}
	if modifiers&MetaModifier != 0 {
		result |= chromedp.ModifierMeta
	}
	if modifiers&ShiftModifier != 0 {
		result |= chromedp.ModifierShift
	}
	return result
}

func (s *Session) FastDragTo(ctx context.Context, source, target Selector) error {
	encoded, err := encodedArguments("drag", target)
	if err != nil {
		return err
	}
	_, err = s.handler(ctx, "dragTo", source, encoded[0])
	return err
}

func (s *Session) DragWith(ctx context.Context, source, target Selector, mode InteractionMode) error {
	if mode == Fast {
		return s.FastDragTo(ctx, source, target)
	}
	if mode == Realistic {
		return s.DragTo(ctx, source, target)
	}
	return invalidArgument("drag", "unsupported interaction mode")
}

func (s *Session) ScrollIntoView(ctx context.Context, selector Selector, options ScrollIntoViewOptions) error {
	payload := map[string]any{"hasOffset": options.HasTopOffset, "offset": options.TopOffset}
	if options.Container.kind != "" {
		encoded, err := encodedArguments("scroll into view", options.Container)
		if err != nil {
			return err
		}
		payload["container"] = encoded[0]
	}
	for _, a := range [][2]string{{"block", options.Block}, {"inline", options.Inline}} {
		axis, alignment := a[0], a[1]
		if alignment == "" {
			continue
		}
		if alignment != "start" && alignment != "center" && alignment != "end" && alignment != "nearest" {
			return invalidArgument("scroll into view", fmt.Sprintf("%s must be one of start, center, end, or nearest, got %q", axis, alignment))
		}
		payload[axis] = alignment
	}
	if (options.Block != "" || options.Inline != "") && options.HasTopOffset {
		return invalidArgument("scroll into view", "an alignment cannot be combined with a top offset")
	}
	_, err := s.handler(ctx, "scrollIntoViewP", selector, payload)
	return err
}

// ScrollTo writes the first match's scroll position, instantly, on the axes position names.  It does not
// wait for the scroll event the write queues.
func (s *Session) ScrollTo(ctx context.Context, selector Selector, position ScrollPosition) error {
	if position.Left == nil && position.Top == nil {
		return invalidArgument("scroll to", "at least one of left and top is required")
	}
	_, err := s.handler(ctx, "scrollToP", selector, position.Left, position.Top)
	return err
}

// ScrollBy scrolls the first match by (deltaX, deltaY), instantly, without waiting for the scroll event.
func (s *Session) ScrollBy(ctx context.Context, selector Selector, deltaX, deltaY float64) error {
	_, err := s.handler(ctx, "scrollByP", selector, deltaX, deltaY)
	return err
}

func (s *Session) ScrollWheel(ctx context.Context, selector Selector, deltaX, deltaY float64, mode InteractionMode) error {
	if mode == Fast {
		_, err := s.handler(ctx, "scrollWheel", selector, deltaX, deltaY)
		return err
	}
	if mode != Realistic {
		return invalidArgument("scroll wheel", "unsupported interaction mode")
	}
	return s.serial(ctx, "realistic scroll wheel", func(opCtx context.Context) error {
		point, err := s.stablePointerPoint(opCtx, selector)
		if err != nil {
			return err
		}
		if !point.inViewport || !point.hittable {
			message := "element is outside the viewport or obscured"
			if point.reason != "" {
				message = "element is not actionable: " + point.reason
			}
			return &Error{Code: CodeActionFailed, Operation: "realistic scroll wheel", Message: message}
		}
		return ScrollWheelContext(opCtx, point.x, point.y, deltaX, deltaY)
	})
}

func (s *Session) Select(ctx context.Context, selector Selector, selection Selection) error {
	handler := "selectText"
	args := []any{}
	if selection.Range {
		if selection.Start < 0 || selection.End < selection.Start {
			return invalidArgument("select text", "selection end must be at or after its non-negative start")
		}
		handler, args = "selectRange", []any{selection.Start, selection.End}
	} else if selection.Substring != "" {
		if selection.Occurrence <= 0 {
			return invalidArgument("select text", "occurrence must be positive")
		}
		handler, args = "selectOccurrence", []any{selection.Substring, selection.Occurrence}
	} else if selection.Occurrence != 0 {
		return invalidArgument("select text", "substring is required when occurrence is set")
	}
	_, err := s.handler(ctx, handler, selector, args...)
	return err
}

func (s *Session) ClearSelection(ctx context.Context) error {
	return s.serial(ctx, "clear selection", func(opCtx context.Context) error {
		return EvaluateContext(opCtx, `window.getSelection()?.removeAllRanges()`, false, nil)
	})
}

func (s *Session) InvokeMethod(ctx context.Context, selector Selector, method string, args ...any) (Observation, error) {
	if method == "" {
		return Observation{}, invalidArgument("invoke method", "method name must not be empty")
	}
	response, err := s.handler(ctx, "invokeOnP", selector, append([]any{method}, args...)...)
	return response.observation(response.Result), err
}

func (s *Session) InvokeFunction(ctx context.Context, selector Selector, function string, args ...any) (Observation, error) {
	if function == "" {
		return Observation{}, invalidArgument("invoke function", "function source must not be empty")
	}
	response, err := s.handler(ctx, "invokeWithP", selector, append([]any{function}, args...)...)
	return response.observation(response.Result), err
}

func (s *Session) InvokeMethodForEach(ctx context.Context, selector Selector, method string, args ...any) (Observation, error) {
	if method == "" {
		return Observation{}, invalidArgument("invoke method for each", "method name must not be empty")
	}
	response, err := s.handler(ctx, "invokeOnEach", selector, append([]any{method}, args...)...)
	return response.observation(response.Result), err
}

func (s *Session) InvokeFunctionForEach(ctx context.Context, selector Selector, function string, args ...any) (Observation, error) {
	if function == "" {
		return Observation{}, invalidArgument("invoke function for each", "function source must not be empty")
	}
	response, err := s.handler(ctx, "invokeWithEach", selector, append([]any{function}, args...)...)
	return response.observation(response.Result), err
}

func (s *Session) BoundingBox(ctx context.Context, selector Selector) (Box, error) {
	response, err := s.handler(ctx, "boundingBoxP", selector)
	if err != nil {
		return Box{}, unmeasured(err, func(map[string]any) string { return selector.Description() }, "nothing to read")
	}
	return boxFrom(response.Result)
}

// unmeasured rewords the condition-not-met a box read reports when biloba.js found the element but it
// had no layout box to measure (zero width or height), naming the element (what) and the box it read.
// It stays CodeConditionNotMet, so a poll retries it, and the read observed no value, so an
// expectation - negated or not - never passes on it.
func unmeasured(err error, what func(u map[string]any) string, consequence string) error {
	var engineErr *Error
	if !errors.As(err, &engineErr) || engineErr.Code != CodeConditionNotMet {
		return err
	}
	result, _ := engineErr.Observed.(map[string]any)
	u, ok := result["unmeasured"].(map[string]any)
	if !ok {
		return err
	}
	engineErr.Observed = nil
	if skipped, _ := u["skipped"].(bool); skipped {
		engineErr.Message = fmt.Sprintf("every match of %s had zero size and skipZeroSize dropped them all, so there was %s; add allowNone if no boxes is an answer", what(u), consequence)
		return err
	}
	if noBox, _ := u["noBox"].(bool); noBox {
		// no box at all: allowZeroSize() would only read a 0x0 box at the origin, so it is not suggested
		display, _ := u["display"].(string)
		switch display {
		case "contents":
			engineErr.Message = fmt.Sprintf("%s was present but has no box of its own (display: contents), so there was %s; its box belongs to its children: assert on a child, or on the structure (within/exist), instead", what(u), consequence)
		case "none":
			engineErr.Message = fmt.Sprintf("%s was present but has no box of its own (display: none), so there was %s", what(u), consequence)
		default:
			engineErr.Message = fmt.Sprintf("%s was present but has no box of its own (display: %s; an ancestor is probably not displayed), so there was %s", what(u), display, consequence)
		}
		return err
	}
	engineErr.Message = fmt.Sprintf("%s was present but had no layout box (width %g, height %g), so there was %s; if a zero-size box is the answer, read it through a locator with allowZeroSize()", what(u), numeric(u["width"]), numeric(u["height"]), consequence)
	return err
}

func (s *Session) ScrollOffset(ctx context.Context, selector Selector) (ScrollOffset, error) {
	response, err := s.handler(ctx, "scrollOffsetP", selector)
	if err != nil {
		return ScrollOffset{}, err
	}
	m, ok := response.Result.(map[string]any)
	if !ok {
		return ScrollOffset{}, malformed("read scroll offset", response.Result)
	}
	return ScrollOffset{Top: numeric(m["top"]), Left: numeric(m["left"]), MaxTop: numeric(m["maxTop"]), MaxLeft: numeric(m["maxLeft"])}, nil
}

func (s *Session) OffsetWithin(ctx context.Context, selector, container Selector) (Offset, error) {
	encoded, err := encodedArguments("read offset", container)
	if err != nil {
		return Offset{}, err
	}
	response, err := s.handler(ctx, "offsetWithinP", selector, encoded[0])
	if err != nil {
		return Offset{}, unmeasured(err, func(map[string]any) string { return selector.Description() }, "no offset to read")
	}
	m, ok := response.Result.(map[string]any)
	if !ok {
		return Offset{}, malformed("read offset", response.Result)
	}
	return Offset{Top: numeric(m["top"]), Left: numeric(m["left"])}, nil
}

func (s *Session) RelativeBoxes(ctx context.Context, selector, other Selector) (BoxPair, error) {
	encoded, err := encodedArguments("read relative boxes", other)
	if err != nil {
		return BoxPair{}, err
	}
	response, err := s.handler(ctx, "relativeBoxesP", selector, encoded[0])
	if err != nil {
		return BoxPair{}, unmeasured(err, func(u map[string]any) string {
			if u["side"] == "other" {
				return "the other element " + other.Description()
			}
			return "the subject " + selector.Description()
		}, "nothing to compare")
	}
	m, ok := response.Result.(map[string]any)
	if !ok {
		return BoxPair{}, malformed("read relative boxes", response.Result)
	}
	a, err := boxFrom(m["a"])
	if err != nil {
		return BoxPair{}, err
	}
	b, err := boxFrom(m["b"])
	if err != nil {
		return BoxPair{}, err
	}
	return BoxPair{Subject: a, Other: b}, nil
}

// manyHandler runs one of biloba.js's many()-backed handlers, which read every selector's element in a
// single eval, taking each selector's first match.
func (s *Session) manyHandler(ctx context.Context, name string, selectors []Selector, describe func(index int) string, args ...any) (HandlerResponse, error) {
	return s.manyHandlerExpanding(ctx, name, selectors, nil, describe, args...)
}

// manyHandlerExpanding is manyHandler with the slots listed in allMatches expanded into every element
// their selector matches, in document order.  A selector that matched nothing comes back as the
// not-found error reworded by describe(i), so it names the selector by its description rather than its
// wire encoding.
func (s *Session) manyHandlerExpanding(ctx context.Context, name string, selectors []Selector, allMatches []int, describe func(index int) string, args ...any) (HandlerResponse, error) {
	others, err := encodedArguments(name, selectors[1:]...)
	if err != nil {
		return HandlerResponse{}, err
	}
	if allMatches == nil {
		allMatches = []int{}
	}
	response, err := s.handler(ctx, name, selectors[0], append([]any{others, allMatches}, args...)...)
	var engineErr *Error
	if errors.As(err, &engineErr) && engineErr.Code == CodeNotFound {
		if result, ok := response.Result.(map[string]any); ok {
			if missing, ok := number(result["missing"]); ok && int(missing) >= 0 && int(missing) < len(selectors) {
				engineErr.Message = "could not find DOM element matching " + describe(int(missing))
			}
		}
	}
	return response, err
}

// AllMatchesOptions configures the all-matches slots of a [Session.BoundingBoxes] read.  All lists the
// slots (indexes into the selectors) that expand into every match.  AllowNone lists the ones of them
// that may match nothing, contributing no boxes; SkipZeroSize the ones whose zero-width or zero-height
// matches are dropped.  Both must name slots listed in All.
type AllMatchesOptions struct {
	All          []int
	AllowNone    []int
	SkipZeroSize []int
}

// BoundingBoxes reads the box of the first element matching each selector, in order, in one eval so
// every box comes from a single layout instant.  The slots listed in allMatches (indexes into
// selectors) expand into the box of every element their selector matches, in document order, inline.
// A selector that matches nothing is a not-found error naming it; an element with no layout box yet is
// a condition-not-met retry.
func (s *Session) BoundingBoxes(ctx context.Context, selectors []Selector, allMatches []int) ([]Box, error) {
	return s.BoundingBoxesWith(ctx, selectors, AllMatchesOptions{All: allMatches})
}

// BoundingBoxesWith is [Session.BoundingBoxes] with the all-matches slots configured by options.  A slot
// listed in SkipZeroSize whose selector is AllowZeroSize is refused as an invalid argument.
func (s *Session) BoundingBoxesWith(ctx context.Context, selectors []Selector, options AllMatchesOptions) ([]Box, error) {
	if len(selectors) == 0 {
		return nil, invalidArgument("read bounding boxes", "at least one selector is required")
	}
	all := map[int]bool{}
	for _, index := range options.All {
		if index < 0 || index >= len(selectors) {
			return nil, invalidArgument("read bounding boxes", fmt.Sprintf("all-matches slot %d is out of range", index))
		}
		all[index] = true
	}
	for _, list := range [][]int{options.AllowNone, options.SkipZeroSize} {
		for _, index := range list {
			if !all[index] {
				return nil, invalidArgument("read bounding boxes", fmt.Sprintf("slot %d is not an all-matches slot, so allowNone and skipZeroSize do not apply to it", index))
			}
		}
	}
	describe := func(index int) string {
		return fmt.Sprintf("%s (selector %d of %d)", selectors[index].Description(), index+1, len(selectors))
	}
	response, err := s.manyHandlerExpanding(ctx, "boundingBoxesP", selectors, options.All, func(index int) string {
		return "selector: " + describe(index)
	}, map[string][]int{"allowNone": nonNil(options.AllowNone), "skipZeroSize": nonNil(options.SkipZeroSize)})
	if err != nil {
		return nil, unmeasured(err, func(u map[string]any) string {
			slot := int(numeric(u["slot"]))
			if slot < 0 || slot >= len(selectors) {
				return "an element"
			}
			if all[slot] && u["match"] != nil {
				return fmt.Sprintf("match %d of %s", int(numeric(u["match"]))+1, describe(slot))
			}
			return describe(slot)
		}, "nothing to read")
	}
	values, ok := response.Result.([]any)
	if !ok {
		return nil, malformed("read bounding boxes", response.Result)
	}
	boxes := make([]Box, len(values))
	for index, value := range values {
		if boxes[index], err = boxFrom(value); err != nil {
			return nil, err
		}
	}
	return boxes, nil
}

func (s *Session) GeometryRelation(ctx context.Context, selector, other Selector, relation GeometryRelation) (Observation, error) {
	pair, err := s.RelativeBoxes(ctx, selector, other)
	if err != nil {
		return Observation{}, err
	}
	a, b := pair.Subject, pair.Other
	var matched bool
	switch relation {
	case Above:
		matched = a.Bottom <= b.Top
	case Below:
		matched = a.Top >= b.Bottom
	case LeftOf:
		matched = a.Right <= b.Left
	case RightOf:
		matched = a.Left >= b.Right
	case Encloses:
		matched = a.Top <= b.Top && a.Left <= b.Left && a.Bottom >= b.Bottom && a.Right >= b.Right
	case Overlaps:
		matched = a.Left < b.Right && a.Right > b.Left && a.Top < b.Bottom && a.Bottom > b.Top
	default:
		return Observation{}, invalidArgument("read geometry relation", fmt.Sprintf("unsupported geometry relation %q", relation))
	}
	return Observation{Value: matched}, nil
}

func (s *Session) GapBetween(ctx context.Context, selector, other Selector) (BoxDelta, error) {
	pair, err := s.RelativeBoxes(ctx, selector, other)
	if err != nil {
		return BoxDelta{}, err
	}
	a, b := pair.Subject, pair.Other
	return BoxDelta{Top: a.Top - b.Top, Left: a.Left - b.Left, Width: a.Width - b.Width, Height: a.Height - b.Height, Bottom: a.Bottom - b.Bottom, Right: a.Right - b.Right, CenterX: a.CenterX - b.CenterX, CenterY: a.CenterY - b.CenterY}, nil
}

func (s *Session) InViewport(ctx context.Context, selector Selector, fully bool) (Observation, error) {
	response, err := s.handler(ctx, "inViewportP", selector)
	if err != nil {
		// an unmeasured box observed nothing: handing its description on as the value would let an
		// expectation judge it
		err = unmeasured(err, func(map[string]any) string { return selector.Description() }, "nothing to place in the viewport")
		var engineErr *Error
		if errors.As(err, &engineErr) && engineErr.Code == CodeConditionNotMet {
			return Observation{Found: response.Found}, err
		}
		return response.observation(response.Result), err
	}
	m, ok := response.Result.(map[string]any)
	if !ok {
		return Observation{}, malformed("read viewport state", response.Result)
	}
	top, left, bottom, right, width, height := numeric(m["top"]), numeric(m["left"]), numeric(m["bottom"]), numeric(m["right"]), numeric(m["vw"]), numeric(m["vh"])
	inside := bottom > 0 && right > 0 && top < height && left < width
	if fully {
		inside = top >= 0 && left >= 0 && bottom <= height && right <= width
	}
	return response.observation(inside), nil
}

func (s *Session) DocumentOrder(ctx context.Context, selector, other Selector) (DocumentOrder, error) {
	encoded, err := encodedArguments("read document order", other)
	if err != nil {
		return "", err
	}
	response, err := s.handler(ctx, "documentOrderP", selector, encoded[0])
	if err != nil {
		return "", err
	}
	mask := int(numeric(response.Result))
	switch {
	case mask == 0:
		return Same, nil
	case mask&0x04 != 0:
		return Before, nil
	case mask&0x02 != 0:
		return After, nil
	default:
		return Disconnected, nil
	}
}

func (s *Session) ComputedStyle(ctx context.Context, selector Selector, property string) (Observation, error) {
	if property == "" {
		return Observation{}, invalidArgument("read computed style", "property must not be empty")
	}
	response, err := s.handler(ctx, "getComputedStyleP", selector, property)
	return response.observation(response.Result), err
}

func (s *Session) ComputedStyleNumber(ctx context.Context, selector Selector, property string) (Observation, error) {
	if property == "" {
		return Observation{}, invalidArgument("read computed style", "property must not be empty")
	}
	response, err := s.handler(ctx, "getComputedStyleNumericP", selector, property)
	return response.observation(response.Result), err
}

// StylePair names the computed property SameComputedStyle reads on each side: Here on the subject, There
// on the other element.  SameStyle(name) reads the same property on both.
type StylePair struct{ Here, There string }

// SameStyle is the StylePair that reads name on both elements.
func SameStyle(name string) StylePair { return StylePair{Here: name, There: name} }

// Label names the pair in observations and failures: the property, or "here / there" when they differ.
func (p StylePair) Label() string {
	if p.Here == p.There {
		return p.Here
	}
	return p.Here + " / " + p.There
}

// SameComputedStyle reads every paired computed property of the subject and the other element in one
// eval, trimmed of surrounding whitespace, and reports them per pair as {subject, other}.  When any pair
// differs it fails with a condition-not-met error listing each one, so a poll keeps going.  A missing
// element on either side is a not-found error naming which.
func (s *Session) SameComputedStyle(ctx context.Context, selector, other Selector, pairs []StylePair) (Observation, error) {
	if len(pairs) == 0 {
		return Observation{}, invalidArgument("compare computed style", "at least one property is required")
	}
	here, there := make([]string, len(pairs)), make([]string, len(pairs))
	for index, pair := range pairs {
		if pair.Here == "" || pair.There == "" {
			return Observation{}, invalidArgument("compare computed style", "property names must not be empty")
		}
		here[index], there[index] = pair.Here, pair.There
	}
	response, err := s.manyHandler(ctx, "computedStylesP", []Selector{selector, other}, func(index int) string {
		if index == 0 {
			return "selector: " + selector.Description()
		}
		return "other selector: " + other.Description()
	}, [][]string{here, there})
	if err != nil {
		return Observation{}, err
	}
	values, ok := response.Result.([]any)
	if !ok || len(values) != 2 {
		return Observation{}, malformed("compare computed style", response.Result)
	}
	subject, subjectOK := values[0].([]any)
	others, otherOK := values[1].([]any)
	if !subjectOK || !otherOK || len(subject) != len(pairs) || len(others) != len(pairs) {
		return Observation{}, malformed("compare computed style", response.Result)
	}
	observed := map[string]any{}
	var differing []string
	for index, pair := range pairs {
		observed[pair.Label()] = map[string]any{"subject": subject[index], "other": others[index]}
		if subject[index] != others[index] {
			differing = append(differing, fmt.Sprintf("%s: %q vs %q", pair.Label(), subject[index], others[index]))
		}
	}
	observation := Observation{Value: observed}
	if len(differing) > 0 {
		return observation, &Error{Code: CodeConditionNotMet, Operation: "compare computed style", Message: "computed style differs: " + strings.Join(differing, "; "), Observed: observed}
	}
	return observation, nil
}

func (s *Session) NormalizeColor(ctx context.Context, color string) (Observation, error) {
	if color == "" {
		return Observation{}, invalidArgument("normalize color", "color must not be empty")
	}
	response, err := s.globalHandler(ctx, "normalizeColor", color)
	return response.observation(response.Result), err
}

func (s *Session) globalHandler(ctx context.Context, name string, args ...any) (HandlerResponse, error) {
	var response HandlerResponse
	err := s.serial(ctx, name, func(opCtx context.Context) error {
		if err := s.ensureBiloba(opCtx); err != nil {
			return err
		}
		var err error
		response, err = RunHandlerContext(opCtx, name, "", args...)
		if err != nil {
			return err
		}
		if response.Err != "" {
			return &Error{Code: CodeActionFailed, Operation: name, Message: response.Err, Observed: response.Result}
		}
		if !response.Success {
			return &Error{Code: CodeActionFailed, Operation: name, Message: "operation did not succeed", Observed: response.Result}
		}
		return nil
	})
	return response, err
}

func nonNil(list []int) []int {
	if list == nil {
		return []int{}
	}
	return list
}

func boxFrom(value any) (Box, error) {
	m, ok := value.(map[string]any)
	if !ok {
		return Box{}, malformed("read bounding box", value)
	}
	return Box{Top: numeric(m["top"]), Left: numeric(m["left"]), Width: numeric(m["width"]), Height: numeric(m["height"]), Bottom: numeric(m["bottom"]), Right: numeric(m["right"]), CenterX: numeric(m["centerX"]), CenterY: numeric(m["centerY"]), ClientWidth: numeric(m["clientWidth"]), ClientHeight: numeric(m["clientHeight"])}, nil
}

func numeric(value any) float64 { number, _ := number(value); return number }
func malformed(operation string, value any) error {
	return &Error{Code: CodeJavaScript, Operation: operation, Message: fmt.Sprintf("unexpected browser result: %v", value)}
}
func invalidArgument(operation, message string) error {
	return &Error{Code: CodeInvalidArgument, Operation: operation, Message: message}
}
