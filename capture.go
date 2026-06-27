package biloba

import (
	"fmt"
	"reflect"

	"github.com/onsi/gomega/gcustom"
	"github.com/onsi/gomega/types"
)

// assignCaptured assigns value - a JSON-decoded JS value (string, bool, float64, []any,
// map[string]any, or nil) - into the pointer dest, coercing where sensible.  It backs every Get*
// capture matcher and the InvokeOn/InvokeWith capture path.
//
//   - dest == nil is a no-op (the Invoke "discard the return value" opt-out).
//   - dest must otherwise be a non-nil pointer.
//   - *any takes the value as-is; *string/*bool require a matching JS type; the numeric pointer
//     kinds require a numeric value (coerced through float64); *[]string/*[]any require a JS array.
//   - anything else falls back to reflection: assign if value is assignable/convertible to the
//     pointee type, otherwise error.
//
// A returned error is surfaced by the capture matcher as a failed (retrying) attempt, so a
// wrong/uncoercible type makes Eventually time out with a clear message rather than aborting.
func assignCaptured(dest any, value any) error {
	if dest == nil {
		return nil
	}
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer {
		return fmt.Errorf("capture destination must be a pointer, got %T", dest)
	}
	if rv.IsNil() {
		return fmt.Errorf("capture destination is a nil %T pointer", dest)
	}

	switch d := dest.(type) {
	case *any:
		*d = value
		return nil
	case *string:
		s, ok := value.(string)
		if !ok {
			return fmt.Errorf("cannot capture %T into *string", value)
		}
		*d = s
		return nil
	case *bool:
		bv, ok := value.(bool)
		if !ok {
			return fmt.Errorf("cannot capture %T into *bool", value)
		}
		*d = bv
		return nil
	case *int:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*int")
		}
		*d = int(f)
		return nil
	case *int8:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*int8")
		}
		*d = int8(f)
		return nil
	case *int16:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*int16")
		}
		*d = int16(f)
		return nil
	case *int32:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*int32")
		}
		*d = int32(f)
		return nil
	case *int64:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*int64")
		}
		*d = int64(f)
		return nil
	case *uint:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*uint")
		}
		*d = uint(f)
		return nil
	case *uint8:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*uint8")
		}
		*d = uint8(f)
		return nil
	case *uint16:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*uint16")
		}
		*d = uint16(f)
		return nil
	case *uint32:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*uint32")
		}
		*d = uint32(f)
		return nil
	case *uint64:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*uint64")
		}
		*d = uint64(f)
		return nil
	case *float32:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*float32")
		}
		*d = float32(f)
		return nil
	case *float64:
		f, ok := asFloat64(value)
		if !ok {
			return numericCaptureErr(value, "*float64")
		}
		*d = f
		return nil
	case *[]string:
		slice, ok := value.([]any)
		if !ok {
			return fmt.Errorf("cannot capture %T into *[]string", value)
		}
		out := make([]string, len(slice))
		for i, v := range slice {
			s, ok := v.(string)
			if !ok {
				return fmt.Errorf("cannot capture %T element into *[]string", v)
			}
			out[i] = s
		}
		*d = out
		return nil
	case *[]any:
		slice, ok := value.([]any)
		if !ok {
			return fmt.Errorf("cannot capture %T into *[]any", value)
		}
		*d = slice
		return nil
	default:
		pointee := rv.Elem()
		val := reflect.ValueOf(value)
		if !val.IsValid() {
			return fmt.Errorf("cannot capture nil into %T", dest)
		}
		if val.Type().AssignableTo(pointee.Type()) {
			pointee.Set(val)
			return nil
		}
		if val.Type().ConvertibleTo(pointee.Type()) {
			pointee.Set(val.Convert(pointee.Type()))
			return nil
		}
		return fmt.Errorf("cannot capture %T into %T", value, dest)
	}
}

func numericCaptureErr(value any, target string) error {
	return fmt.Errorf("cannot capture %T into %s (the value is not numeric)", value, target)
}

// validateCaptureDest checks the trailing capture argument shared by InvokeOn/InvokeWith: it must be
// nil (discard the return value) or a pointer (a destination assignCaptured can write to).
func validateCaptureDest(dest any) error {
	if dest == nil {
		return nil
	}
	if reflect.ValueOf(dest).Kind() != reflect.Pointer {
		return fmt.Errorf("the last argument must be a capture pointer or nil, got %T", dest)
	}
	return nil
}

// captureMatcher builds a Get* capture matcher.  read runs the JS handler (or page read) against the
// matcher's actual and returns the decoded value (or an error when the element is absent).  An error
// is returned as a failed attempt so Eventually retries; a nil value retries too unless allowNil is
// set (GetValue, where false/""/empty are valid form values).  Otherwise the value is coerced into
// dest via assignCaptured.  Biloba never polls - the caller wraps this in Eventually/Consistently.
func (b *Biloba) captureMatcher(dest any, allowNil bool, description string, read func(actual any) (any, error)) types.GomegaMatcher {
	return gcustom.MakeMatcher(func(actual any) (bool, error) {
		value, err := read(actual)
		if err != nil {
			return false, err
		}
		if value == nil && !allowNil {
			return false, nil
		}
		if err := assignCaptured(dest, value); err != nil {
			return false, err
		}
		return true, nil
	}).WithMessage("capture " + description + " (the element or value was not present, or could not be coerced into the destination)")
}

// failingMatcher returns a matcher that always reports the given error.  It is used for programmer
// errors detected when a matcher is constructed (e.g. a missing capture pointer) - returning a
// matcher that errors keeps Biloba's "never act immediately, never panic" contract: the error
// surfaces through Eventually/Expect rather than aborting at construction time.
func failingMatcher(format string, args ...any) types.GomegaMatcher {
	err := fmt.Errorf(format, args...)
	return gcustom.MakeMatcher(func(_ any) (bool, error) {
		return false, err
	})
}
