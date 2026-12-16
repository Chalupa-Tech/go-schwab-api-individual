package schwab_test

// Not generated. The comparison behind TestResponsesSurviveTheClient: a body
// is decoded by the client, every union in it is resolved to its typed
// member (resolveUnions), the result is encoded again, and the two JSON
// documents are walked side by side.
//
// Paths are exact: a key that is not a field name (a date, a strike, a
// symbol) is written in brackets, so a loss on one symbol is not hidden by a
// known gap on another. Array elements are written [] and compared one by
// one; each difference carries how often it occurs, so losing a field from
// one element of 32 is a different result from losing it from all of them.
// Numbers are compared exactly as decimals, so 1.7968824E12 equals
// 1796882400000 and two distinct large integers never compare equal.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// unionChoice names the member of a union without a discriminator from its
// JSON: the suffix of its As and From methods. A union type the generator
// adds that is not here, and has no discriminator, fails the test, because
// encoding it unresolved would hand back the input unchanged and hide any
// field the client drops.
var unionChoice = map[string]func(raw []byte) (string, error){
	// A strike holds an array of contracts in every recorded response; the
	// overlay allows a single object too (patch 3).
	"OptionContract": func(raw []byte) (string, error) {
		if b := bytes.TrimSpace(raw); len(b) > 0 && b[0] == '[' {
			return "OptionContractList", nil
		}
		return "OptionContractObject", nil
	},
	// A quote is chosen by its assetMainType; an entry without one is the
	// error Schwab puts in place of a symbol it does not know.
	"QuoteResponseObject": func(raw []byte) (string, error) {
		var q struct {
			AssetMainType *string `json:"assetMainType"`
		}
		if err := json.Unmarshal(raw, &q); err != nil {
			return "", err
		}
		if q.AssetMainType == nil {
			return "QuoteError", nil
		}
		m, ok := map[string]string{
			"EQUITY":        "EquityResponse",
			"OPTION":        "OptionResponse",
			"FOREX":         "ForexResponse",
			"FUTURE":        "FutureResponse",
			"FUTURE_OPTION": "FutureOptionResponse",
			"INDEX":         "IndexResponse",
			"MUTUAL_FUND":   "MutualFundResponse",
		}[*q.AssetMainType]
		if !ok {
			return "", fmt.Errorf("no quote type for assetMainType %q", *q.AssetMainType)
		}
		return m, nil
	},
}

var rawMessageType = reflect.TypeOf(json.RawMessage{})

func isUnion(t reflect.Type) bool {
	f, ok := t.FieldByName("union")
	return ok && f.Type == rawMessageType
}

// resolveUnions replaces, in place, every union's raw JSON under v (which
// must be addressable) with the encoding of its decoded member.
func resolveUnions(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			resolveUnions(t, path, v.Elem())
		}
	case reflect.Struct:
		if isUnion(v.Type()) {
			resolveUnion(t, path, v)
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				resolveUnions(t, path+"."+v.Type().Field(i).Name, v.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			resolveUnions(t, path+"[]", v.Index(i))
		}
	case reflect.Map:
		iter := v.MapRange()
		type kv struct{ k, v reflect.Value }
		var all []kv
		for iter.Next() {
			e := reflect.New(v.Type().Elem()).Elem()
			e.Set(iter.Value())
			resolveUnions(t, path+"[]", e)
			all = append(all, kv{iter.Key(), e})
		}
		for _, p := range all {
			v.SetMapIndex(p.k, p.v)
		}
	}
}

func resolveUnion(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	typ := v.Type().Name()
	var member string
	if d := v.MethodByName("ValueByDiscriminator"); d.IsValid() {
		out := d.Call(nil)
		if !out[1].IsNil() {
			t.Errorf("%s (%s): %v", path, typ, out[1].Interface())
			return
		}
		got := reflect.TypeOf(out[0].Interface())
		for i := 0; i < v.Type().NumMethod(); i++ {
			m := v.Type().Method(i)
			if strings.HasPrefix(m.Name, "As") && m.Type.NumOut() == 2 && m.Type.Out(0) == got {
				member = strings.TrimPrefix(m.Name, "As")
				break
			}
		}
		if member == "" {
			t.Errorf("%s (%s): no As method returns %s", path, typ, got)
			return
		}
	} else {
		choose, ok := unionChoice[typ]
		if !ok {
			t.Fatalf("%s: union %s has no discriminator and no entry in unionChoice", path, typ)
		}
		raw, err := v.Interface().(json.Marshaler).MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if member, err = choose(raw); err != nil {
			t.Errorf("%s (%s): %v", path, typ, err)
			return
		}
	}
	out := v.MethodByName("As" + member).Call(nil)
	if !out[1].IsNil() {
		t.Errorf("%s (%s) as %s: %v", path, typ, member, out[1].Interface())
		return
	}
	typed := reflect.New(out[0].Type()).Elem()
	typed.Set(out[0])
	resolveUnions(t, path+"("+member+")", typed)
	if res := v.Addr().MethodByName("From" + member).Call([]reflect.Value{typed}); !res[0].IsNil() {
		t.Errorf("%s (%s) from %s: %v", path, typ, member, res[0].Interface())
	}
}

// fieldKey matches a key that names a field; any other key (a date, a
// strike, a symbol) is written in brackets.
var fieldKey = regexp.MustCompile(`^[a-z][A-Za-z0-9_]*$`)

func shapeDiff(t *testing.T, live, again []byte) map[string]bool {
	t.Helper()
	a, err := decodeNumbers(live)
	if err != nil {
		t.Fatal(err)
	}
	b, err := decodeNumbers(again)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	walk("", a, b, counts)
	out := map[string]bool{}
	for k, n := range counts {
		out[fmt.Sprintf("%s (%d)", k, n)] = true
	}
	return out
}

func decodeNumbers(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

func join(path, key string) string {
	if !fieldKey.MatchString(key) {
		return path + "[" + strconv.Quote(key) + "]"
	}
	if path == "" {
		return key
	}
	return path + "." + key
}

// sameNumber compares two JSON numbers as exact decimals.
func sameNumber(a, b json.Number) bool {
	x, ok1 := new(big.Rat).SetString(a.String())
	y, ok2 := new(big.Rat).SetString(b.String())
	if !ok1 || !ok2 {
		return a == b
	}
	return x.Cmp(y) == 0
}

func walk(path string, a, b any, out map[string]int) {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			out["retyped "+path+fmt.Sprintf(" (object, sdk %T)", b)]++
			return
		}
		for k, av := range x {
			bv, ok := y[k]
			if !ok {
				// A null Schwab sends is "not sent"; the SDK leaving it out
				// says the same.
				if av != nil {
					out["dropped "+join(path, k)]++
				}
				continue
			}
			walk(join(path, k), av, bv, out)
		}
		for k, bv := range y {
			// A null the client writes for a field Schwab did not send (a
			// nullable field has no omitempty) says the same as leaving it out.
			if _, ok := x[k]; !ok && bv != nil {
				out["invented "+join(path, k)]++
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok {
			out["retyped "+path+fmt.Sprintf(" (array, sdk %T)", b)]++
			return
		}
		if len(x) != len(y) {
			out["revalued "+path+" (length)"]++
		}
		for i := 0; i < len(x) && i < len(y); i++ {
			walk(path+"[]", x[i], y[i], out)
		}
	default:
		if fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
			out["retyped "+path+fmt.Sprintf(" (%T, sdk %T)", a, b)]++
			return
		}
		if na, ok := a.(json.Number); ok {
			if !sameNumber(na, b.(json.Number)) {
				out["revalued "+path]++
			}
			return
		}
		if a != b && !sameInstant(a, b) {
			out["revalued "+path]++
		}
	}
}

// timeLayouts are the forms a timestamp takes in a response: RFC 3339, and
// Schwab's offset without a colon (phase 42, D2), which NewTransport
// rewrites to RFC 3339.
var timeLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999-0700"}

// sameInstant reports whether a and b are both timestamps of one instant:
// "2026-11-19T18:20:36+0000" and "2026-11-19T18:20:36Z" say the same.
func sameInstant(a, b any) bool {
	x, ok1 := a.(string)
	y, ok2 := b.(string)
	if !ok1 || !ok2 {
		return false
	}
	parse := func(s string) (time.Time, bool) {
		for _, l := range timeLayouts {
			if t, err := time.Parse(l, s); err == nil {
				return t, true
			}
		}
		return time.Time{}, false
	}
	tx, ok1 := parse(x)
	ty, ok2 := parse(y)
	return ok1 && ok2 && tx.Equal(ty)
}
