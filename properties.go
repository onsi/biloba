package biloba

// This file holds the small JSON-value converters shared by the bilobaJSResponse decoders
// (Result*), the realistic-mode geometry decoders, and the assignCaptured capture coercion helper.
// They turn JSON-decoded JS values (where numbers arrive as float64 and nil stands in for
// missing/undefined) into Go values, treating nil as the zero value.

func toString(input any) string {
	if input == nil {
		return ""
	}
	return input.(string)
}
func toBool(input any) bool {
	if input == nil {
		return false
	}
	return input.(bool)
}
func toInt(input any) int {
	if input == nil {
		return 0
	}
	return int(input.(float64))
}
func toFloat64(input any) float64 {
	if input == nil {
		return 0
	}
	return input.(float64)
}

// asFloat64 coerces a numeric value supplied through a variadic any argument (where untyped int
// literals arrive as int, not float64) to a float64, reporting whether the value was numeric at all.
func asFloat64(input any) (float64, bool) {
	switch n := input.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int8:
		return float64(n), true
	case int16:
		return float64(n), true
	case int32:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint:
		return float64(n), true
	case uint8:
		return float64(n), true
	case uint16:
		return float64(n), true
	case uint32:
		return float64(n), true
	case uint64:
		return float64(n), true
	default:
		return 0, false
	}
}
func toAnySlice(input any) []any {
	if input == nil {
		return []any{}
	}
	return input.([]any)
}
func toStringSlice(input any) []string {
	if input == nil {
		return []string{}
	}
	vs := input.([]any)
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = toString(v)
	}
	return out
}
