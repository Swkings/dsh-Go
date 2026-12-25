package tavern

import (
	"encoding/json"
	"math"
	"math/big"
	"slices"
	"strconv"
)

func stateNativeInt(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	default:
		return 0, false
	}
}

func stateAdd(old, delta any, path string) (any, storyObject) {
	a, ai := stateNativeInt(old)
	b, bi := stateNativeInt(delta)
	if ai && bi {
		sum := new(big.Int).Add(big.NewInt(a), big.NewInt(b))
		if sum.IsInt64() {
			return sum.Int64(), nil
		}
		if f, acc := sum.Float64(); acc == big.Exact {
			return f, nil
		}
		return nil, storyIssue("numeric_precision", path, "Integer sum cannot be represented without loss.")
	}
	if !storyNumber(old) || !storyNumber(delta) {
		return nil, storyIssue("add_number", path, "add requires an existing finite number and a finite numeric delta.")
	}
	x, _ := logicNumeric(old)
	y, _ := logicNumeric(delta)
	if math.IsInf(x+y, 0) {
		return nil, storyIssue("numeric_overflow", path, "Addition overflowed.")
	}
	return x + y, nil
}

func stateStepRange(start, step any) (*big.Float, *big.Float) {
	a, ai := stateNativeInt(start)
	b, bi := stateNativeInt(step)
	if ai && bi {
		lo := new(big.Int).Sub(big.NewInt(a), big.NewInt(b))
		hi := new(big.Int).Add(big.NewInt(a), big.NewInt(b))
		return stateIntegerEndpoint(new(big.Float).SetInt(lo), true, false), stateIntegerEndpoint(new(big.Float).SetInt(hi), false, false)
	}
	x, _ := logicNumeric(start)
	y, _ := logicNumeric(step)
	return big.NewFloat(x - y), big.NewFloat(x + y)
}

// Integer limits round inward. Ordinary open bounds are left exact for
// schema validation, rather than silently inventing an epsilon.
func stateClamp(node *stateSchema, n *big.Float, value any, path []string, baseline any, initial bool, result *stateCandidate) (any, storyObject) {
	ptr := statePointer(path)
	if !node.accepts(value, n) {
		return nil, storyIssue("value_type", ptr, "Numeric value has the wrong type; integers are not rounded.")
	}
	integer := slices.Contains(node.types, "integer") && !slices.Contains(node.types, "number")
	lo, openLo := node.endpoint("minimum", "exclusiveMinimum", true)
	hi, openHi := node.endpoint("maximum", "exclusiveMaximum", false)
	if integer {
		if lo != nil {
			lo = stateIntegerEndpoint(lo, true, openLo)
		}
		if hi != nil {
			hi = stateIntegerEndpoint(hi, false, openHi)
		}
	}
	if !initial && node.bounds["x-dsh-step"] != nil {
		base, _ := stateLookup(baseline, path)
		if !storyNumber(base) {
			return nil, storyIssue("step_baseline", ptr, "A finite numeric value at this fixed baseline path is required.")
		}
		a, b := stateStepRange(base, node.raw["x-dsh-step"])
		if integer {
			if !a.IsInf() {
				a = stateIntegerEndpoint(a, true, false)
			}
			if !b.IsInf() {
				b = stateIntegerEndpoint(b, false, false)
			}
		}
		if lo == nil || lo.Cmp(a) < 0 {
			lo = a
		}
		if hi == nil || hi.Cmp(b) > 0 {
			hi = b
		}
	}
	if lo != nil && hi != nil && lo.Cmp(hi) > 0 {
		return nil, storyIssue("numeric_interval", ptr, "Range and fixed-step intervals do not intersect.")
	}
	switch {
	case lo != nil && n.Cmp(lo) < 0:
		n = lo
	case hi != nil && n.Cmp(hi) > 0:
		n = hi
	default:
		return value, nil
	}
	if n.IsInf() {
		return nil, storyIssue("numeric_overflow", ptr, "A numeric operation overflowed.")
	}
	var actual any
	if i, acc := n.Int64(); acc == big.Exact && (integer || n.Prec() > 53) {
		actual = i
	} else {
		actual, _ = n.Float64()
	}
	result.Clamps = append(result.Clamps, storyObject{"path": ptr, "requested": value, "actual": actual})
	return actual, nil
}

func stateAssigned(node *stateSchema, value any, path []string, baseline any, initial bool, result *stateCandidate) (any, storyObject) {
	if node.blocked {
		return value, nil
	}
	if !storyFinite(value) {
		return nil, storyIssue("value_json", statePointer(path), "Assigned values must be finite JSON.")
	}
	if n := stateNumber(value); n != nil {
		return stateClamp(node, n, value, path, baseline, initial, result)
	}
	switch data := value.(type) {
	case storyObject:
		for _, key := range storyKeys(data) {
			if child := node.props[key]; child != nil {
				next, err := stateAssigned(child, data[key], append(path, key), baseline, initial, result)
				if err != nil {
					return nil, err
				}
				data[key] = next
			}
		}
	case []any:
		if node.items != nil {
			for i, v := range data {
				next, err := stateAssigned(node.items, v, append(path, strconv.Itoa(i)), baseline, initial, result)
				if err != nil {
					return nil, err
				}
				data[i] = next
			}
		}
	}
	return value, nil
}

func stateSteps(root *stateSchema, candidate, baseline any) storyObject {
	var issue storyObject
	stateWalk(root, candidate, false, func(item stateInstance) {
		if issue != nil || item.node.bounds["x-dsh-step"] == nil {
			return
		}
		n := stateNumber(item.value)
		if n == nil {
			return
		}
		base, _ := stateLookup(baseline, item.tokens)
		if !storyNumber(base) {
			issue = storyIssue("step_baseline", statePointer(item.tokens), "A numeric baseline is required at the final path.")
			return
		}
		lo, hi := stateStepRange(base, item.node.raw["x-dsh-step"])
		if n.Cmp(lo) < 0 || n.Cmp(hi) > 0 {
			issue = storyIssue("step_structural", statePointer(item.tokens), "Structural changes must retain payloads within the fixed path step interval.")
		}
	})
	return issue
}
