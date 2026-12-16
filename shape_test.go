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

	schwab "github.com/Chalupa-Tech/go-schwab-api-individual"
)

// schwabPkg is the generated package's path: a struct of it with no
// exported fields is a union, and must be resolved before comparison.
var schwabPkg = reflect.TypeOf(schwab.Client{}).PkgPath()

// isUnion reports whether t is a generated union: a struct of the package
// with no exported fields. The test fails on one it cannot read (resolveUnion),
// so a union, renamed or new, never reaches the comparison unresolved, where
// encoding it would hand back the input unchanged and hide any field the
// client drops.
func isUnion(t reflect.Type) bool {
	if t.Kind() != reflect.Struct || t.PkgPath() != schwabPkg {
		return false
	}
	for i := 0; i < t.NumField(); i++ {
		if t.Field(i).IsExported() {
			return false
		}
	}
	return true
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

// resolveUnion reads one union with the reader a caller uses (Contracts,
// Value, or the generated ValueByDiscriminator), resolves the unions inside
// the member, and puts the member's encoding back as the union's JSON. The
// member is encoded as it decoded: no From method runs, so a discriminator
// the decode lost is not written back, and two members of one Go type
// (AccountEquity and AccountMutualFund) cannot be confused.
func resolveUnion(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	typ := v.Type().Name()
	var member any
	var err error
	switch u := v.Interface().(type) {
	case schwab.OptionContract:
		var list []schwab.OptionContractObject
		list, err = u.Contracts()
		raw, _ := u.MarshalJSON()
		member = list
		if b := bytes.TrimSpace(raw); err == nil && len(b) > 0 && b[0] != '[' {
			member = list[0]
		}
	case schwab.QuoteResponseObject:
		member, err = u.Value()
	default:
		d := v.MethodByName("ValueByDiscriminator")
		if !d.IsValid() {
			t.Fatalf("%s: union %s has no reader (no discriminator, not OptionContract or QuoteResponseObject)", path, typ)
		}
		out := d.Call(nil)
		if !out[1].IsNil() {
			err = out[1].Interface().(error)
		} else {
			member = out[0].Interface()
		}
	}
	if err != nil {
		t.Errorf("%s (%s): %v", path, typ, err)
		return
	}
	typed := reflect.New(reflect.TypeOf(member)).Elem()
	typed.Set(reflect.ValueOf(member))
	resolveUnions(t, path+"("+typed.Type().Name()+")", typed)
	b, err := json.Marshal(typed.Interface())
	if err != nil {
		t.Fatalf("%s (%s): %v", path, typ, err)
	}
	if err := v.Addr().Interface().(json.Unmarshaler).UnmarshalJSON(b); err != nil {
		t.Fatalf("%s (%s): %v", path, typ, err)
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
		if a != b && (!isDateTimePath(path) || !sameInstant(a, b)) {
			out["revalued "+path]++
		}
	}
}

// isDateTimePath reports whether path ends in a member the guard may rewrite
// (schwab.DateTimeKeys, the names the types decode as time.Time): only there
// may a timestamp come back as the same instant written otherwise, and every
// other string must come back exactly as sent. The scope is the rewrite's, by
// name: the two names also typed string elsewhere (DateTimeKeysOtherwise) are
// rewritten there too, by design, and a name cannot tell the two apart inside
// a union.
func isDateTimePath(path string) bool {
	key := path
	if i := strings.LastIndexAny(path, ".["); i >= 0 {
		key = strings.Trim(path[i+1:], "]\"")
	}
	return schwab.DateTimeKeys[key]
}

// timeLayouts are the forms a timestamp takes in a response: RFC 3339, and
// Schwab's offset without a colon (phase 42, D2), which the guard New installs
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
