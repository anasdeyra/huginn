package adapter

import (
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"
)

// Narrow applies a partial descriptor of the same shape, a Connection's
// restrict, and returns the narrower result (D50, D54, D63):
//
//   - lists are intersected, keeping the base's order;
//   - maps merge key by key;
//   - a boolean only goes from true to false;
//   - a number takes the smaller value;
//   - a string must equal the base value, any other value is an error;
//   - `false` on an operation removes it;
//   - keys absent from the base are dropped, except a boolean false, which
//     turns "unknown" into "unsupported" (D61).
//
// The result is validated again, and its hash differs from d's only when
// something changed. A restrict cannot carry a carriers block: select one
// with Carrier.
func (d Descriptor) Narrow(restrict []byte) (Descriptor, error) {
	p, err := parseTree(restrict)
	if err != nil {
		return Descriptor{}, err
	}
	if _, ok := p["carriers"]; ok {
		return Descriptor{}, fmt.Errorf("adapter: restrict cannot carry carriers")
	}
	t, err := narrowMap(d.tree, p, "")
	if err != nil {
		return Descriptor{}, err
	}
	return build(t)
}

// Carrier returns d narrowed by the carriers entry for an airline code, with
// the carriers block removed (D54). A code with no entry gives d without it.
func (d Descriptor) Carrier(code string) (Descriptor, error) {
	t := maps.Clone(d.tree)
	cs, _ := t["carriers"].(map[string]any)
	delete(t, "carriers")
	if e, ok := cs[code].(map[string]any); ok {
		var err error
		if t, err = narrowMap(t, e, ""); err != nil {
			return Descriptor{}, fmt.Errorf("carrier %s: %w", code, err)
		}
	}
	return build(t)
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func narrowMap(b, p map[string]any, path string) (map[string]any, error) {
	out := maps.Clone(b)
	for k, pv := range p {
		here := join(path, k)
		bv, ok := b[k]
		if !ok {
			if pv == false {
				out[k] = false
			}
			continue
		}
		var err error
		if here == "operations" {
			out[k], err = narrowOps(bv, pv)
		} else {
			out[k], err = narrowVal(bv, pv, here)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func narrowVal(bv, pv any, path string) (any, error) {
	mismatch := fmt.Errorf("adapter: narrow %s: cannot apply %v to %v", path, pv, bv)
	switch b := bv.(type) {
	case map[string]any:
		p, ok := pv.(map[string]any)
		if !ok {
			return nil, mismatch
		}
		return narrowMap(b, p, path)
	case []any:
		p, ok := pv.([]any)
		if !ok {
			return nil, mismatch
		}
		out := []any{}
		for _, e := range b {
			if slices.ContainsFunc(p, func(x any) bool { return reflect.DeepEqual(x, e) }) {
				out = append(out, e)
			}
		}
		return out, nil
	case bool:
		p, ok := pv.(bool)
		if !ok {
			return nil, mismatch
		}
		return b && p, nil
	case float64:
		p, ok := pv.(float64)
		if !ok {
			return nil, mismatch
		}
		return math.Min(b, p), nil
	case string:
		if p, ok := pv.(string); !ok || p != b {
			return nil, fmt.Errorf("adapter: narrow %s: %v does not equal %q", path, pv, b)
		}
		return b, nil
	}
	return nil, mismatch
}

// narrowOps narrows the operations map: false removes an operation, and an
// operation the base lacks stays absent.
func narrowOps(bv, pv any) (any, error) {
	b, _ := bv.(map[string]any)
	p, ok := pv.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("adapter: narrow operations: must be an object")
	}
	out := maps.Clone(b)
	for k, v := range p {
		bo, ok := b[k].(map[string]any)
		switch po, isMap := v.(map[string]any); {
		case v == false:
			delete(out, k)
		case !ok || v == true:
			// absent from the base, or kept as it is
		case !isMap:
			return nil, fmt.Errorf("adapter: narrow operations.%s: must be an object or a boolean", k)
		default:
			n, err := narrowOp(bo, po, "operations."+k)
			if err != nil {
				return nil, err
			}
			out[k] = n
		}
	}
	return out, nil
}

// narrowOp narrows one operation. A restrict's top-level keys also narrow the
// held and issued overrides of the base, so an override cannot stay wider than
// the restrict (D53, D54).
func narrowOp(b, p map[string]any, path string) (map[string]any, error) {
	bSet, pSet := without(b, "held", "issued"), without(p, "held", "issued")
	if _, ok := pSet["when"]; ok && bSet["when"] == nil {
		bSet["when"] = []any{"shop", "held", "issued"} // a bare entry means every state
	}
	out, err := narrowMap(bSet, pSet, path)
	if err != nil {
		return nil, err
	}
	pTop := without(pSet, "when")
	for _, s := range []string{"held", "issued"} {
		bs, hasB := b[s].(map[string]any)
		ps, hasP := p[s].(map[string]any)
		if p[s] != nil && !hasP {
			return nil, fmt.Errorf("adapter: narrow %s.%s: must be an object", path, s)
		}
		switch {
		case !hasB && !hasP:
		case !hasP && len(pTop) == 0:
			out[s] = bs
		default:
			eff := without(bSet, "when")
			maps.Copy(eff, bs)
			if eff, err = narrowMap(eff, pTop, path+"."+s); err != nil {
				return nil, err
			}
			if eff, err = narrowMap(eff, ps, path+"."+s); err != nil {
				return nil, err
			}
			out[s] = eff
		}
	}
	return out, nil
}

func without(m map[string]any, keys ...string) map[string]any {
	out := maps.Clone(m)
	if out == nil {
		out = map[string]any{}
	}
	for _, k := range keys {
		delete(out, k)
	}
	return out
}
