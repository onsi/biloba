package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/page"
)

const DefaultMaxScreenshotBytes = 16 << 20
const DefaultMaxScreenshotPixels = 64 << 20

var visualFilenameRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// ScreenshotCaptureOptions configures a plain capture.  The zero value captures the page as it is,
// animations and all, the way the Go client's CaptureScreenshot does.  Frozen captures it the way a
// visual assertion does: it waits for web fonts, then turns off CSS animations and transitions and
// hides the caret for the duration of the capture.  HideCaret hides only the caret.  Viewport captures
// exactly what is on screen and never expands the viewport (an element capture refuses an element that
// is not entirely in view); Clip, in viewport CSS pixels, captures one region of it and applies only
// to page captures.
type ScreenshotCaptureOptions struct {
	Masks       []Selector
	Frozen      bool
	HideCaret   bool
	Viewport    bool
	Clip        *page.Viewport
	ColorScheme string
	MaxBytes    int
	// comparison marks a visual assertion's capture, which always waits for web fonts: see
	// compareScreenshot.
	comparison bool
}

type Screenshot struct {
	PNG           []byte
	Width, Height int
	Warning       string
	FullyClipped  bool
	Vanished      bool
}

type ScreenshotTarget struct{ selector *Selector }

func PageScreenshotTarget() ScreenshotTarget { return ScreenshotTarget{} }

func ElementScreenshotTarget(selector Selector) ScreenshotTarget {
	return ScreenshotTarget{selector: &selector}
}

type VisualOptions struct {
	BaselineDir, ArtifactDir string
	Update                   bool
	Masks                    []Selector
	Tolerance                ScreenshotTolerance
	Animated                 bool
	ColorSchemes             []string
	MaxBytes                 int
	SettleAttempts           int
	SettleStreak             int
	SettleInterval           time.Duration
	// WriteArtifacts controls actual/diff artifact generation for a mismatch. Nil preserves the
	// ordinary one-attempt behavior and writes them; false lets a polling caller defer the expensive
	// reporting work until its final attempt.
	WriteArtifacts *bool
}

type ScreenshotUpdateDisposition string

const (
	ScreenshotCreated   ScreenshotUpdateDisposition = "created"
	ScreenshotUpdated   ScreenshotUpdateDisposition = "updated"
	ScreenshotUnchanged ScreenshotUpdateDisposition = "unchanged"
)

type VisualResult struct {
	Match, Updated bool
	Schemes        []VisualSchemeResult
	Warnings       []string
}

type VisualSchemeResult struct {
	Scheme                             string
	Match, Updated                     bool
	BaselinePath, ActualPath, DiffPath string
	Diff                               ScreenshotDiff
	Diagnosis                          string
	Warning                            string
	UpdateDisposition                  ScreenshotUpdateDisposition
	PreviousDiff                       *ScreenshotDiff
	UpdateSummary                      string
}

func (s *Session) CapturePageScreenshot(ctx context.Context, options ScreenshotCaptureOptions) (shot Screenshot, err error) {
	err = s.serial(ctx, "capture page screenshot", func(opCtx context.Context) error {
		shot, err = s.captureScreenshot(opCtx, nil, options)
		return err
	})
	return
}

func (s *Session) CaptureElementScreenshot(ctx context.Context, selector Selector, options ScreenshotCaptureOptions) (shot Screenshot, err error) {
	err = s.serial(ctx, "capture element screenshot", func(opCtx context.Context) error {
		shot, err = s.captureScreenshot(opCtx, &selector, options)
		return err
	})
	return
}

func (s *Session) captureScreenshot(ctx context.Context, selector *Selector, options ScreenshotCaptureOptions) (shot Screenshot, err error) {
	if s.frameOOPIF {
		// Chrome captures only top-level targets, and an out-of-process frame is its own target.
		return shot, &Error{Code: CodeInvalidArgument, Operation: "capture screenshot", Message: "Chrome cannot screenshot an out-of-process frame directly: capture the iframe element from the session that owns the frame"}
	}
	if err = s.ensureBiloba(ctx); err != nil {
		return shot, err
	}
	if options.ColorScheme != "" && options.ColorScheme != "light" && options.ColorScheme != "dark" {
		return shot, fmt.Errorf("unsupported color scheme %q: use light or dark", options.ColorScheme)
	}
	if options.Clip != nil && selector != nil {
		return shot, &Error{Code: CodeInvalidArgument, Operation: "capture screenshot", Message: "clip selects a region of the viewport, so it applies to page captures: an element capture is already clipped to its element"}
	}
	if err = validateCaptureSelectors(ctx, selector, options.Masks); err != nil {
		return shot, err
	}
	if options.Frozen || options.comparison {
		if response, callErr := RunHandlerAsyncContext(ctx, "fontsReady", ""); callErr != nil || response.Err != "" {
			return shot, handlerCallError("wait for fonts", response, callErr)
		}
	}
	if options.ColorScheme != "" {
		defer func() {
			cleanupCtx, cancel := s.visualCleanupContext()
			defer cancel()
			if restoreErr := s.clearVisualColor(cleanupCtx); restoreErr != nil {
				err = errors.Join(err, fmt.Errorf("restore color scheme emulation: %w", restoreErr))
			}
		}()
		if err = s.applyVisualColor(ctx, options.ColorScheme); err != nil {
			return shot, err
		}
	}
	if options.Frozen {
		defer func() {
			cleanupCtx, cancel := s.visualCleanupContext()
			defer cancel()
			if restoreErr := s.clearVisualFreeze(cleanupCtx); restoreErr != nil {
				err = errors.Join(err, restoreErr)
			}
		}()
		if err = s.applyVisualFreeze(ctx); err != nil {
			return shot, err
		}
	} else if options.HideCaret {
		defer func() {
			cleanupCtx, cancel := s.visualCleanupContext()
			defer cancel()
			if response, restoreErr := s.runVisualHandler(cleanupCtx, "showCaret", ""); restoreErr != nil || response.Err != "" || !response.Success {
				err = errors.Join(err, handlerCallError("show caret", response, restoreErr))
			}
		}()
		if response, caretErr := s.runVisualHandler(ctx, "hideCaret", ""); caretErr != nil || response.Err != "" || !response.Success {
			return shot, handlerCallError("hide caret", response, caretErr)
		}
	}

	var pngBytes []byte
	var originX, originY, cssWidth float64
	if selector == nil && s.frameID != "" {
		// A frame's capture is its viewport, clipped out of the tab; a region is a smaller clip at an
		// offset into it.
		var clip *page.Viewport
		clip, err = s.frameViewportClip(ctx)
		if err == nil && options.Clip != nil {
			clip, err = ViewportRegionClip(options.Clip, clip.X, clip.Y, clip.Width, clip.Height)
		}
		if err == nil {
			originX, originY, cssWidth = clip.X, clip.Y, clip.Width
			pngBytes, err = CaptureClipContext(ctx, clip, false)
		}
	} else if selector == nil && (options.Viewport || options.Clip != nil) {
		var viewport *page.Viewport
		viewport, err = VisualViewportContext(ctx)
		if err == nil {
			originX, originY, cssWidth = viewport.X, viewport.Y, viewport.Width
			if options.Clip == nil {
				pngBytes, err = CaptureViewportContext(ctx, nil)
			} else {
				var clip *page.Viewport
				if clip, err = ViewportRegionClip(options.Clip, viewport.X, viewport.Y, viewport.Width, viewport.Height); err == nil {
					originX, originY, cssWidth = clip.X, clip.Y, clip.Width
					pngBytes, err = CaptureClipContext(ctx, clip, false)
				}
			}
		}
	} else if selector == nil {
		pngBytes, err = CapturePageContext(ctx, &cssWidth)
	} else {
		if selectorErr := selector.Err(); selectorErr != nil {
			return shot, invalidArgument("capture screenshot", selectorErr.Error())
		}
		response, callErr := RunHandlerContext(ctx, "boundingBox", selector.Encoded())
		if callErr != nil || response.Err != "" || !response.Success {
			return shot, handlerCallError("resolve screenshot element", response, callErr)
		}
		box, ok := response.Result.(map[string]any)
		if !ok {
			return shot, fmt.Errorf("unexpected bounding box result: %v", response.Result)
		}
		if clipper, clipped := box["clipper"].(string); clipped && clipper != "" {
			visibleFraction := floatValue(box["visibleFraction"])
			if visibleFraction <= 0 {
				shot.Warning = fmt.Sprintf("element %s was not painted because it is clipped by %s", selector.Description(), clipper)
				shot.FullyClipped = true
			} else {
				shot.Warning = fmt.Sprintf("element %s is partially clipped by %s (%.0f%% visible)", selector.Description(), clipper, visibleFraction*100)
			}
		}
		x, y, width, height, translateErr := s.translateScreenshotRect(ctx,
			floatValue(box["x"]), floatValue(box["y"]),
			floatValue(box["width"]), floatValue(box["height"]),
		)
		if translateErr != nil {
			return shot, translateErr
		}
		clip := EnclosingClip(&page.Viewport{X: x, Y: y, Width: width, Height: height, Scale: 1})
		originX, originY, cssWidth = clip.X, clip.Y, clip.Width
		inViewport, _ := box["inViewport"].(bool)
		if options.Viewport && !inViewport {
			return shot, &Error{Code: CodeActionFailed, Operation: "capture screenshot", Message: fmt.Sprintf("element %s is not entirely in the viewport, and a viewport capture never resizes the viewport to reach the rest of it: scroll it into view first", selector.Description())}
		}
		pngBytes, err = CaptureClipContext(ctx, clip, !inViewport)
		if err == nil && !inViewport {
			stillThere, existsErr := RunHandlerContext(ctx, "exists", selector.Encoded())
			if existsErr == nil && stillThere.Err == "" && !stillThere.Success {
				shot.Vanished = true
				shot.Warning = fmt.Sprintf("element %s was present before this capture and gone after it; viewport expansion caused the page to remove its own subject", selector.Description())
			}
		}
	}
	if err != nil {
		return shot, err
	}
	if err = validateScreenshotPNG(pngBytes, options.MaxBytes); err != nil {
		return shot, err
	}

	if len(options.Masks) > 0 {
		config, _ := png.DecodeConfig(bytes.NewReader(pngBytes))
		scale := 1.0
		if cssWidth > 0 {
			scale = float64(config.Width) / cssWidth
		}
		encoded, maskErr := encodedArguments("capture screenshot", options.Masks...)
		if maskErr != nil {
			return shot, maskErr
		}
		response, callErr := RunHandlerContext(ctx, "maskBoxes", "", encoded)
		if callErr != nil || response.Err != "" || !response.Success {
			return shot, handlerCallError("resolve screenshot masks", response, callErr)
		}
		var rects []image.Rectangle
		for _, entry := range anySlice(response.Result) {
			box, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			x, y, w, h, translateErr := s.translateScreenshotRect(ctx,
				floatValue(box["x"]), floatValue(box["y"]),
				floatValue(box["width"]), floatValue(box["height"]),
			)
			if translateErr != nil {
				return shot, translateErr
			}
			x, y = x-originX, y-originY
			rects = append(rects, image.Rect(int(math.Floor(x*scale)), int(math.Floor(y*scale)), int(math.Ceil((x+w)*scale)), int(math.Ceil((y+h)*scale))))
		}
		pngBytes, err = maskScreenshotPNG(pngBytes, rects)
		if err != nil {
			return shot, err
		}
		if err = validateScreenshotPNG(pngBytes, options.MaxBytes); err != nil {
			return shot, err
		}
	}
	config, _ := png.DecodeConfig(bytes.NewReader(pngBytes))
	shot.PNG, shot.Width, shot.Height = pngBytes, config.Width, config.Height
	return shot, nil
}

// frameViewportClip is a same-process frame's page capture (see FrameViewportClipContext).
func (s *Session) frameViewportClip(ctx context.Context) (*page.Viewport, error) {
	return FrameViewportClipContext(ctx, s.frameID)
}

// translateScreenshotRect maps a rectangle from a same-process frame's document into the owning
// renderer target's document (see FrameScreenshotRectContext). Tab rectangles need no translation, and
// captureScreenshot rejects out-of-process frames before measuring anything.
func (s *Session) translateScreenshotRect(ctx context.Context, x, y, width, height float64) (float64, float64, float64, float64, error) {
	if s.frameOOPIF || s.frameID == "" {
		return x, y, width, height, nil
	}
	return FrameScreenshotRectContext(ctx, s.frameID, x, y, width, height)
}

func (s *Session) visualCleanupContext() (context.Context, context.CancelFunc) {
	requestCtx, requestCancel := context.WithTimeout(context.Background(), 5*time.Second)
	cleanupCtx, cleanupCancel := executorContext(s.ctx, requestCtx)
	if s.frameWorld.id != 0 {
		cleanupCtx = withExecutionContext(cleanupCtx, s.frameWorld)
	}
	return cleanupCtx, func() {
		cleanupCancel()
		requestCancel()
	}
}

func (s *Session) CompareScreenshot(ctx context.Context, name string, target ScreenshotTarget, options VisualOptions) (result VisualResult, err error) {
	err = s.serial(ctx, "compare screenshot", func(opCtx context.Context) error {
		result, err = s.compareScreenshot(opCtx, name, target, options)
		return err
	})
	return
}

func (s *Session) compareScreenshot(ctx context.Context, name string, target ScreenshotTarget, options VisualOptions) (VisualResult, error) {
	if err := validateScreenshotTolerance(options.Tolerance); err != nil {
		return VisualResult{}, Fatal(err)
	}
	schemes := options.ColorSchemes
	if len(schemes) == 0 {
		schemes = []string{""}
	}
	if options.Update {
		return s.updateScreenshots(ctx, name, target, schemes, options)
	}
	result := VisualResult{Match: true}
	captures := map[string][]byte{}
	for _, scheme := range schemes {
		relative, err := ScreenshotBaselinePath(name, scheme)
		if err != nil {
			return result, Fatal(err)
		}
		baselinePath := filepath.Join(options.BaselineDir, relative)
		entry := VisualSchemeResult{Scheme: scheme, BaselinePath: absolutePath(baselinePath)}
		captureOptions := ScreenshotCaptureOptions{Masks: options.Masks, Frozen: !options.Animated, ColorScheme: scheme, MaxBytes: options.MaxBytes, comparison: true}
		shot, err := s.captureScreenshot(ctx, target.selector, captureOptions)
		if err != nil {
			return result, err
		}
		if shot.Warning != "" {
			entry.Warning = shot.Warning
			result.Warnings = append(result.Warnings, shot.Warning)
		}
		if shot.FullyClipped || shot.Vanished {
			result.Match = false
			result.Schemes = append(result.Schemes, entry)
			return result, fmt.Errorf("%s", shot.Warning)
		}
		if warning := identicalSchemesWarning(name, scheme, shot.PNG, captures); warning != "" {
			result.Warnings = append(result.Warnings, warning)
		}
		captures[scheme] = append([]byte(nil), shot.PNG...)
		baseline, readErr := readScreenshotFile(baselinePath)
		if os.IsNotExist(readErr) {
			entry.ActualPath, err = s.writeVisualArtifact(options.ArtifactDir, name, scheme, "actual", shot.PNG, options.MaxBytes)
			if err != nil {
				result.Warnings = append(result.Warnings, err.Error())
			}
			result.Match = false
			result.Schemes = append(result.Schemes, entry)
			return result, Fatal(fmt.Errorf("there is no screenshot baseline for %s; expected %s; captured actual: %s; rerun in update mode after reviewing it", visualLabel(name, scheme), entry.BaselinePath, entry.ActualPath))
		}
		if readErr != nil {
			return result, Fatal(fmt.Errorf("read screenshot baseline %s: %w", baselinePath, readErr))
		}
		if err := validateScreenshotPNG(baseline, options.MaxBytes); err != nil {
			return result, Fatal(fmt.Errorf("invalid screenshot baseline %s: %w", baselinePath, err))
		}
		diff, diffPNG, err := CompareScreenshotPNGs(baseline, shot.PNG, options.Tolerance)
		if err != nil {
			return result, Fatal(err)
		}
		entry.Match, entry.Diff = diff.Match, diff
		if !diff.Match {
			if shouldWriteVisualArtifacts(options) {
				entry.ActualPath, err = s.writeVisualArtifact(options.ArtifactDir, name, scheme, "actual", shot.PNG, options.MaxBytes)
				if err != nil {
					result.Warnings = append(result.Warnings, err.Error())
				}
				if len(diffPNG) > 0 {
					entry.DiffPath, err = s.writeVisualArtifact(options.ArtifactDir, name, scheme, "diff", diffPNG, options.MaxBytes)
					if err != nil {
						result.Warnings = append(result.Warnings, err.Error())
					}
				}
				entry.Diagnosis = diff.Diagnose(visualLabel(name, scheme), ScreenshotPaths{Baseline: entry.BaselinePath, Actual: entry.ActualPath, Diff: entry.DiffPath})
			}
			result.Match = false
		}
		result.Schemes = append(result.Schemes, entry)
	}
	return result, nil
}

func identicalSchemesWarning(name, scheme string, png []byte, captures map[string][]byte) string {
	for previousScheme, previous := range captures {
		if bytes.Equal(previous, png) {
			return fmt.Sprintf("%q captured byte-identical images under prefers-color-scheme %q and %q; only one rendering may have been exercised", name, previousScheme, scheme)
		}
	}
	return ""
}

// settleState tracks one colour scheme through updateScreenshots' settle rounds.
type settleState struct {
	entry              VisualSchemeResult
	path, label        string
	baseline           []byte // the existing baseline; nil when there is none to keep
	previous           []byte
	streak             int
	settled, unchanged bool
	baselineDiff       *ScreenshotDiff
}

func (st *settleState) done() bool { return st.settled || st.unchanged }

// updateScreenshots is update mode: it captures in rounds until every scheme has either matched its
// existing baseline or settled (SettleStreak captures in a row that compare equal), then writes what
// settled.  Each round captures every scheme in order, exactly as one comparison attempt does, even a
// scheme that is already done: what Chrome paints can depend on what it painted just before, so
// settling one scheme at a time would write a rendering that only back-to-back captures produce and
// that the alternating comparison never sees again.  A capture that matches the existing baseline
// within tolerance leaves that baseline untouched, because the comparison would accept it.
func (s *Session) updateScreenshots(ctx context.Context, name string, target ScreenshotTarget, schemes []string, options VisualOptions) (VisualResult, error) {
	result := VisualResult{Match: true}
	states := make([]*settleState, len(schemes))
	for i, scheme := range schemes {
		relative, err := ScreenshotBaselinePath(name, scheme)
		if err != nil {
			return result, Fatal(err)
		}
		path := filepath.Join(options.BaselineDir, relative)
		st := &settleState{entry: VisualSchemeResult{Scheme: scheme, BaselinePath: absolutePath(path)}, path: path, label: visualLabel(name, scheme)}
		existing, readErr := readScreenshotFile(path)
		if readErr != nil && !os.IsNotExist(readErr) {
			return result, Fatal(fmt.Errorf("read screenshot baseline %s: %w", path, readErr))
		}
		if readErr == nil {
			st.baseline = existing
		}
		states[i] = st
	}
	warned := map[string]bool{}
	warn := func(warning string) {
		if warning != "" && !warned[warning] {
			warned[warning] = true
			result.Warnings = append(result.Warnings, warning)
		}
	}

	attempts, streakTarget, interval := resolvedSettleAttempts(options), resolvedSettleStreak(options), options.SettleInterval
	if interval <= 0 {
		interval = 100 * time.Millisecond
	}
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(screenshotSettleGap(interval, attempt-1))
			select {
			case <-ctx.Done():
				timer.Stop()
				return result, ctx.Err()
			case <-timer.C:
			}
		}
		captures := map[string][]byte{}
		allDone := true
		for i, scheme := range schemes {
			st := states[i]
			captureOptions := ScreenshotCaptureOptions{Masks: options.Masks, Frozen: !options.Animated, ColorScheme: scheme, MaxBytes: options.MaxBytes, comparison: true}
			shot, err := s.captureScreenshot(ctx, target.selector, captureOptions)
			if err != nil {
				return result, err
			}
			if shot.Warning != "" {
				st.entry.Warning = shot.Warning
				warn(shot.Warning)
			}
			if shot.FullyClipped {
				result.Match = false
				result.Schemes = append(result.Schemes, st.entry)
				return result, Fatal(fmt.Errorf("refusing to write a screenshot baseline: %s", shot.Warning))
			}
			if shot.Vanished {
				result.Match = false
				result.Schemes = append(result.Schemes, st.entry)
				return result, fmt.Errorf("%s", shot.Warning)
			}
			warn(identicalSchemesWarning(name, scheme, shot.PNG, captures))
			captures[scheme] = shot.PNG
			if st.done() {
				continue
			}
			if st.baseline != nil {
				if diff, _, err := CompareScreenshotPNGs(st.baseline, shot.PNG, options.Tolerance); err == nil && diff.Match {
					st.unchanged, st.baselineDiff = true, &diff
					continue
				}
			}
			repeated := false
			if st.previous != nil {
				diff, _, err := CompareScreenshotPNGs(st.previous, shot.PNG, options.Tolerance)
				repeated = err == nil && diff.Match
			}
			if repeated {
				st.streak++
			} else {
				st.streak = 1
			}
			st.previous = shot.PNG
			st.settled = st.streak >= streakTarget
			allDone = allDone && st.done()
		}
		if allDone {
			break
		}
	}

	for _, st := range states {
		entry := st.entry
		entry.Match = true
		if st.unchanged {
			entry.UpdateDisposition, entry.PreviousDiff, entry.UpdateSummary = ScreenshotUnchanged, st.baselineDiff, st.baselineDiff.Summary(st.label)
		} else {
			if !st.settled {
				warn(fmt.Sprintf("the screenshot for %s never settled: no %d captures in a row matched across %d captures; writing the last frame", st.label, streakTarget, attempts))
			}
			disposition, previousDiff, summary, err := updateScreenshotBaseline(st.path, st.previous, options.MaxBytes, options.Tolerance, st.label)
			if err != nil {
				return result, Fatal(err)
			}
			entry.UpdateDisposition, entry.PreviousDiff, entry.UpdateSummary = disposition, previousDiff, summary
			entry.Updated = disposition == ScreenshotCreated || disposition == ScreenshotUpdated
		}
		result.Updated = result.Updated || entry.Updated
		result.Schemes = append(result.Schemes, entry)
	}
	return result, nil
}

func screenshotSettleGap(base time.Duration, followup int) time.Duration {
	return base * time.Duration(followup*followup+3*followup+10) / 10
}

func resolvedSettleAttempts(options VisualOptions) int {
	if options.SettleAttempts > 0 {
		return options.SettleAttempts
	}
	return 8
}
func resolvedSettleStreak(options VisualOptions) int {
	if options.SettleStreak > 0 {
		return options.SettleStreak
	}
	return 3
}

// maxVisualPathSegment mirrors sanitizeForFilename's cap in screenshots.go.
const maxVisualPathSegment = 80

func ScreenshotBaselinePath(name, scheme string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("screenshot baseline name must not be empty")
	}
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") {
		return "", fmt.Errorf("screenshot baseline name %q must be relative", name)
	}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", fmt.Errorf("screenshot baseline name %q contains an invalid path segment", name)
		}
		parts[i] = strings.Trim(visualFilenameRE.ReplaceAllString(part, "_"), "_")
		if parts[i] == "" {
			return "", fmt.Errorf("screenshot baseline name %q contains an unusable path segment", name)
		}
		// Same 80-character cap as sanitizeForFilename in screenshots.go.  Without it a long spec name
		// produces a path the filesystem rejects with ENAMETOOLONG, which reads as an I/O fault rather
		// than as a name to shorten.
		if len(parts[i]) > maxVisualPathSegment {
			parts[i] = parts[i][:maxVisualPathSegment]
		}
	}
	if scheme != "" {
		if scheme != "light" && scheme != "dark" {
			return "", fmt.Errorf("unsupported color scheme %q", scheme)
		}
		parts[len(parts)-1] += "-" + scheme
	}
	parts[len(parts)-1] += ".png"
	return filepath.Join(parts...), nil
}

func shouldWriteVisualArtifacts(options VisualOptions) bool {
	return options.WriteArtifacts == nil || *options.WriteArtifacts
}

func updateScreenshotBaseline(path string, data []byte, maxBytes int, tolerance ScreenshotTolerance, label string) (ScreenshotUpdateDisposition, *ScreenshotDiff, string, error) {
	unlock := lockScreenshotPath(path)
	defer unlock()
	previous, readErr := os.ReadFile(path)
	if readErr != nil && !os.IsNotExist(readErr) {
		return "", nil, "", fmt.Errorf("read screenshot baseline %s: %w", path, readErr)
	}
	disposition := ScreenshotCreated
	var previousDiff *ScreenshotDiff
	summary := fmt.Sprintf("screenshot %q written (new baseline)", label)
	if readErr == nil {
		diff, _, err := CompareScreenshotPNGs(previous, data, tolerance)
		if err != nil {
			return "", nil, "", fmt.Errorf("compare existing screenshot baseline %s: %w", path, err)
		}
		previousDiff = &diff
		summary = diff.Summary(label)
		if diff.Match {
			// The comparison would accept this capture, so rewriting the file would only churn it.
			return ScreenshotUnchanged, previousDiff, summary, nil
		}
		disposition = ScreenshotUpdated
	}
	if err := writeScreenshotPNGUnlocked(path, data, maxBytes); err != nil {
		return "", previousDiff, summary, fmt.Errorf("write screenshot baseline: %w", err)
	}
	return disposition, previousDiff, summary, nil
}

func WriteScreenshotPNG(path string, data []byte, maxBytes int) error {
	unlock := lockScreenshotPath(path)
	defer unlock()
	return writeScreenshotPNGUnlocked(path, data, maxBytes)
}

func writeScreenshotPNGUnlocked(path string, data []byte, maxBytes int) error {
	if err := validateScreenshotPNG(data, maxBytes); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	if _, err = file.Write(data); err == nil {
		err = file.Close()
	} else {
		_ = file.Close()
	}
	if err != nil {
		return err
	}
	if err = os.Chmod(temporary, 0o644); err != nil {
		return err
	}
	return replaceScreenshotFile(temporary, path)
}

func validateScreenshotPNG(data []byte, maxBytes int) error {
	limit := maxBytes
	if limit <= 0 {
		limit = DefaultMaxScreenshotBytes
	}
	if len(data) > limit {
		return fmt.Errorf("screenshot is %d bytes and exceeds the %d-byte limit", len(data), limit)
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("decode PNG: %w", err)
	}
	if uint64(config.Width)*uint64(config.Height) > DefaultMaxScreenshotPixels {
		return fmt.Errorf("screenshot declares %dx%d pixels and exceeds the %d-pixel limit", config.Width, config.Height, DefaultMaxScreenshotPixels)
	}
	return nil
}

func (s *Session) WriteScreenshotArtifact(name string, data []byte, maxBytes int) (string, error) {
	relative, err := ScreenshotBaselinePath(name, "")
	if err != nil {
		return "", err
	}
	if s.artifactDir == "" {
		return "", fmt.Errorf("screenshot artifact directory is not configured")
	}
	filename := strings.TrimSuffix(strings.ReplaceAll(relative, string(filepath.Separator), "_"), ".png")
	if err := validateScreenshotPNG(data, maxBytes); err != nil {
		return "", err
	}
	if err := os.MkdirAll(s.artifactDir, 0o755); err != nil {
		return "", fmt.Errorf("create screenshot artifact directory: %w", err)
	}
	temporary, err := os.CreateTemp(s.artifactDir, ".capture-"+filename+"-*.tmp")
	if err != nil {
		return "", fmt.Errorf("reserve screenshot artifact path: %w", err)
	}
	temporaryPath := temporary.Name()
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return "", fmt.Errorf("reserve screenshot artifact path: %w", err)
	}
	if err := os.Remove(temporaryPath); err != nil {
		return "", fmt.Errorf("reserve screenshot artifact path: %w", err)
	}
	base := strings.TrimSuffix(strings.TrimPrefix(filepath.Base(temporaryPath), "."), ".tmp") + ".png"
	path := filepath.Join(s.artifactDir, base)
	if err := WriteScreenshotPNG(path, data, maxBytes); err != nil {
		return "", fmt.Errorf("write screenshot artifact: %w", err)
	}
	return absolutePath(path), nil
}

func (s *Session) writeVisualArtifact(dir, name, scheme, kind string, data []byte, maxBytes int) (string, error) {
	filename := strings.Trim(visualFilenameRE.ReplaceAllString(strings.ReplaceAll(name, "/", "_"), "_"), "_")
	if scheme != "" {
		filename += "-" + scheme
	}
	path := filepath.Join(dir, filename+"."+kind+".png")
	if err := WriteScreenshotPNG(path, data, maxBytes); err != nil {
		return "", fmt.Errorf("write screenshot %s artifact: %w", kind, err)
	}
	return absolutePath(path), nil
}

type screenshotPathLock struct {
	mu   sync.Mutex
	refs int
}

var screenshotPathLocks = struct {
	sync.Mutex
	entries map[string]*screenshotPathLock
}{entries: map[string]*screenshotPathLock{}}

var replaceScreenshotFile = atomicReplaceScreenshotFile

func lockScreenshotPath(path string) func() {
	path = absolutePath(filepath.Clean(path))
	screenshotPathLocks.Lock()
	entry := screenshotPathLocks.entries[path]
	if entry == nil {
		entry = &screenshotPathLock{}
		screenshotPathLocks.entries[path] = entry
	}
	entry.refs++
	screenshotPathLocks.Unlock()
	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		screenshotPathLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(screenshotPathLocks.entries, path)
		}
		screenshotPathLocks.Unlock()
	}
}

func readScreenshotFile(path string) ([]byte, error) {
	unlock := lockScreenshotPath(path)
	defer unlock()
	return os.ReadFile(path)
}

// validateCaptureSelectors refuses a subject or mask that can never work before the subject is resolved or
// anything is captured.  The masks are otherwise first read after the capture, so a subject that has not
// appeared yet would hide an invalid mask behind a retry until the timeout.
func validateCaptureSelectors(ctx context.Context, subject *Selector, masks []Selector) error {
	selectors := masks
	if subject != nil {
		selectors = append([]Selector{*subject}, masks...)
	}
	for _, selector := range selectors {
		if err := selector.Err(); err != nil {
			return invalidArgument("capture screenshot", err.Error())
		}
		response, callErr := RunHandlerContext(ctx, "validate", selector.Encoded())
		if callErr == nil && response.Fatal {
			return handlerCallError("validate screenshot selector", response, nil)
		}
	}
	return nil
}

func handlerCallError(operation string, response HandlerResponse, err error) error {
	if err != nil {
		return fmt.Errorf("%s: %w", operation, err)
	}
	if response.Err != "" && response.Fatal {
		// biloba.js refused a selector that can never work: keep it fatal, as runHandler does
		return &Error{Code: CodeInvalidSelector, Operation: operation, Message: response.Err}
	}
	if response.Err != "" {
		return fmt.Errorf("%s: %s", operation, response.Err)
	}
	return fmt.Errorf("%s failed", operation)
}

func anySlice(value any) []any { values, _ := value.([]any); return values }

func floatValue(value any) float64 {
	switch value := value.(type) {
	case float64:
		return value
	case int:
		return float64(value)
	case int64:
		return float64(value)
	}
	return 0
}

func maskScreenshotPNG(data []byte, rects []image.Rectangle) ([]byte, error) {
	img, err := decodeScreenshot(data)
	if err != nil {
		return nil, err
	}
	fill := color.NRGBA{R: 128, G: 128, B: 128, A: 255}
	for _, rect := range rects {
		for y := rect.Intersect(img.Bounds()).Min.Y; y < rect.Intersect(img.Bounds()).Max.Y; y++ {
			for x := rect.Intersect(img.Bounds()).Min.X; x < rect.Intersect(img.Bounds()).Max.X; x++ {
				img.SetNRGBA(x, y, fill)
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func visualLabel(name, scheme string) string {
	if scheme == "" {
		return name
	}
	return fmt.Sprintf("%s (prefers-color-scheme: %s)", name, scheme)
}
func absolutePath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}
