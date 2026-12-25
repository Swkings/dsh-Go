package tavern

import (
	"encoding/json"
	"math"
	"math/big"
	"slices"
)

// State comparisons keep a native integer distinct from its rounded double.
// JsonLogic number coercion would lose this distinction beyond 2^53.
func stateNumber(value any) *big.Float {
	var f float64
	switch n := value.(type) {
	case int:
		return new(big.Float).SetInt64(int64(n))
	case int64:
		return new(big.Float).SetInt64(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return new(big.Float).SetInt64(i)
		}
		var err error
		f, err = n.Float64()
		if err != nil {
			return nil
		}
	case float64:
		f = n
	default:
		return nil
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	return big.NewFloat(f)
}

func (s *stateSchema) compileBounds(raw storyObject, invalid func(string, string)) {
	for _, key := range []string{"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "x-dsh-step", "minItems", "maxItems", "minLength", "maxLength"} {
		v, ok := raw[key]
		if !ok {
			continue
		}
		n := stateNumber(v)
		switch key {
		case "minItems", "maxItems", "minLength", "maxLength":
			if n == nil || n.Sign() < 0 || !n.IsInt() {
				invalid(key, "A nonnegative integer is required.")
				continue
			}
		default:
			if n == nil {
				invalid(key, "A finite number is required.")
				continue
			}
			if key == "x-dsh-step" && n.Sign() < 0 {
				invalid(key, "Step must be nonnegative.")
			}
		}
		if s.bounds == nil {
			s.bounds = make(map[string]*big.Float)
		}
		s.bounds[key] = n
	}
	if len(s.bounds) == 0 {
		return
	}
	if lo, hi := s.bounds["minItems"], s.bounds["maxItems"]; lo != nil && hi != nil && lo.Cmp(hi) > 0 {
		invalid("maxItems", "Array length interval is empty.")
	}
	if lo, hi := s.bounds["minLength"], s.bounds["maxLength"]; lo != nil && hi != nil && lo.Cmp(hi) > 0 {
		invalid("maxLength", "String length interval is empty.")
	}
	lo, openLo := s.endpoint("minimum", "exclusiveMinimum", true)
	hi, openHi := s.endpoint("maximum", "exclusiveMaximum", false)
	if lo == nil || hi == nil {
		return
	}
	cmp := lo.Cmp(hi)
	if cmp > 0 || cmp == 0 && (openLo || openHi) {
		invalid("minimum", "Numeric interval is empty.")
	}
	if slices.Contains(s.types, "integer") && !slices.Contains(s.types, "number") &&
		stateIntegerEndpoint(lo, true, openLo).Cmp(stateIntegerEndpoint(hi, false, openHi)) > 0 {
		invalid("minimum", "Integer interval is empty.")
	}
}

func (s *stateSchema) endpoint(closed, open string, lower bool) (*big.Float, bool) {
	a, b := s.bounds[closed], s.bounds[open]
	if b != nil && (a == nil || lower && b.Cmp(a) >= 0 || !lower && b.Cmp(a) <= 0) {
		return b, true
	}
	return a, false
}

// Round inward to an integer, then to the next representable double only
// outside the native integer range. Ordinary numeric bounds stay exact.
func stateIntegerEndpoint(n *big.Float, lower, open bool) *big.Float {
	i, acc := n.Int(nil)
	if lower && (acc == big.Below || open && acc == big.Exact) {
		i.Add(i, big.NewInt(1))
	}
	if !lower && (acc == big.Above || open && acc == big.Exact) {
		i.Sub(i, big.NewInt(1))
	}
	result := new(big.Float).SetInt(i)
	if i.IsInt64() {
		return result
	}
	f, acc := result.Float64()
	if lower && acc == big.Below {
		f = math.Nextafter(f, math.Inf(1))
	}
	if !lower && acc == big.Above {
		f = math.Nextafter(f, math.Inf(-1))
	}
	return big.NewFloat(f)
}
