package schwab_test

// Not generated. A live response decoded into the SDK's own type and encoded
// again must come back with the same paths and JSON types: a path missing
// after the round trip is a field the SDK drops (phase 42, D1: the option
// contract's bid and ask), one that appears is a field it invents, and a type
// change is a field it misreads.
//
// The bodies in testdata/live are public market-data responses recorded from
// Schwab (session 458's probe, 2026-12-13). Account responses are not
// recorded here: they would carry account data.
//
// Known differences are listed per body in `known`. A fix to the overlay
// that closes one makes the test fail until the entry is removed, so the list
// is always the SDK's current gap, never a stale one.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Chalupa-Tech/go-schwab-api-individual/internal/utils"
	"github.com/Chalupa-Tech/go-schwab-api-individual/models/components"
	"github.com/Chalupa-Tech/go-schwab-api-individual/models/operations"
)

// roundTrip decodes body the way the generated operations do and encodes the
// result again.
func roundTrip[T any](body []byte) ([]byte, error) {
	var out T
	if err := utils.UnmarshalJsonFromResponseBody(bytes.NewReader(body), &out, ""); err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

var liveBodies = []struct {
	file   string
	decode func([]byte) ([]byte, error)
	known  []string
}{
	{"chain-spy.json", roundTrip[components.OptionChain], nil},
	{"expirationchain-spy.json", roundTrip[components.ExpirationChain], []string{
		"dropped expirationList[].expirationDate",
	}},
	{"quotes-every-asset-type.json", roundTrip[map[string]components.QuoteResponseObject], []string{
		"dropped *.fundamental.lastEarningsDate",
		"dropped *.fundamental.sharesOutstanding",
		"dropped *.quote.lastPrice",
		"dropped *.quote.postMarketChange",
		"dropped *.quote.postMarketPercentChange",
		"dropped *.reference.ethOptionEligible",
		"dropped *.reference.hasBinaryOptions",
		"dropped *.reference.optionable",
		"dropped *.reference.underlyingAssetType",
		"dropped *.regular",
	}},
	{"quote-single-aapl.json", roundTrip[map[string]components.QuoteResponseObject], []string{
		"dropped *.fundamental.lastEarningsDate",
		"dropped *.fundamental.sharesOutstanding",
		"dropped *.quote.postMarketChange",
		"dropped *.quote.postMarketPercentChange",
		"dropped *.reference.ethOptionEligible",
		"dropped *.reference.optionable",
	}},
	{"pricehistory-spy-daily.json", roundTrip[components.CandleList], nil},
	{"pricehistory-spy-minute.json", roundTrip[components.CandleList], nil},
	{"markets-all.json", roundTrip[map[string]map[string]components.Hours], nil},
	{"markets-equity.json", roundTrip[map[string]map[string]components.Hours], nil},
	{"movers-spx.json", roundTrip[operations.GetMoversResponseBody], nil},
	{"instruments-fundamental.json", roundTrip[operations.GetInstrumentsResponseBody], nil},
}

func TestLiveResponsesSurviveTheSDK(t *testing.T) {
	for _, c := range liveBodies {
		t.Run(c.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "live", c.file))
			if err != nil {
				t.Fatal(err)
			}
			again, err := c.decode(body)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			got := shapeDiff(t, body, again)
			want := map[string]bool{}
			for _, k := range c.known {
				want[k] = true
			}
			var extra, gone []string
			for k := range got {
				if !want[k] {
					extra = append(extra, k)
				}
			}
			for k := range want {
				if !got[k] {
					gone = append(gone, k)
				}
			}
			sort.Strings(extra)
			sort.Strings(gone)
			if len(extra) > 0 {
				t.Errorf("the SDK changes these paths of a live response:\n  %s", strings.Join(extra, "\n  "))
			}
			if len(gone) > 0 {
				t.Errorf("listed as known but no longer different (remove from known):\n  %s", strings.Join(gone, "\n  "))
			}
		})
	}
}

// The option contract carries Schwab's own field names (D1): a live bid is
// the SDK's Bid, never nil while the response holds one.
func TestOptionContractKeepsBidAndAsk(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "live", "chain-spy.json"))
	if err != nil {
		t.Fatal(err)
	}
	var chain components.OptionChain
	if err := utils.UnmarshalJsonFromResponseBody(bytes.NewReader(body), &chain, ""); err != nil {
		t.Fatal(err)
	}
	var raw struct {
		Call map[string]map[string][]map[string]any `json:"callExpDateMap"`
		Put  map[string]map[string][]map[string]any `json:"putExpDateMap"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	n := 0
	check := func(side string, live map[string]map[string][]map[string]any, sdk map[string]map[string]components.OptionContract) {
		for exp, strikes := range live {
			for strike, contracts := range strikes {
				got := contractsOf(sdk[exp][strike])
				if len(got) != len(contracts) {
					t.Fatalf("%s %s %s: %d contracts decoded, %d live", side, exp, strike, len(got), len(contracts))
				}
				for i, lc := range contracts {
					for field, v := range map[string]*float64{"bid": got[i].Bid, "ask": got[i].Ask, "last": got[i].Last, "mark": got[i].Mark} {
						want, ok := lc[field].(float64)
						if !ok {
							continue
						}
						n++
						if v == nil || *v != want {
							t.Errorf("%s %s %s: %s = %v, live %v", side, exp, strike, field, v, want)
						}
					}
				}
			}
		}
	}
	check("call", raw.Call, chain.CallExpDateMap)
	check("put", raw.Put, chain.PutExpDateMap)
	if n == 0 {
		t.Fatal("the fixture holds no contract price; the test checked nothing")
	}
	if chain.IsChainTruncated == nil || chain.NumberOfContracts == nil {
		t.Errorf("chain-level isChainTruncated and numberOfContracts not decoded")
	}
}

func contractsOf(c components.OptionContract) []components.OptionContractObject {
	if c.OptionContractObject != nil {
		return []components.OptionContractObject{*c.OptionContractObject}
	}
	return c.ArrayOfOptionContractObject
}

// dataKey is a key that names data (a date, a strike, a symbol) rather than
// a field; such keys are written `*` so that one difference is one entry.
var fieldKey = regexp.MustCompile(`^[a-z][A-Za-z0-9_]*$`)

func shapeDiff(t *testing.T, live, again []byte) map[string]bool {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(live, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(again, &b); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	walk("", a, b, out)
	return out
}

func join(path, key string) string {
	if !fieldKey.MatchString(key) {
		key = "*"
	}
	if path == "" {
		return key
	}
	return path + "." + key
}

func walk(path string, a, b any, out map[string]bool) {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			out["retyped "+path+fmt.Sprintf(" (object, sdk %T)", b)] = true
			return
		}
		for k, av := range x {
			bv, ok := y[k]
			if !ok {
				// A null Schwab sends is "not sent"; the SDK leaving it out
				// says the same.
				if av != nil {
					out["dropped "+join(path, k)] = true
				}
				continue
			}
			walk(join(path, k), av, bv, out)
		}
		for k := range y {
			if _, ok := x[k]; !ok {
				out["invented "+join(path, k)] = true
			}
		}
	case []any:
		y, ok := b.([]any)
		if !ok {
			out["retyped "+path+fmt.Sprintf(" (array, sdk %T)", b)] = true
			return
		}
		if len(x) != len(y) {
			out["revalued "+path+" (length)"] = true
		}
		for i := 0; i < len(x) && i < len(y); i++ {
			walk(path+"[]", x[i], y[i], out)
		}
	default:
		if fmt.Sprintf("%T", a) != fmt.Sprintf("%T", b) {
			out["retyped "+path+fmt.Sprintf(" (%T, sdk %T)", a, b)] = true
			return
		}
		if fa, ok := a.(float64); ok {
			fb := b.(float64)
			if fa != fb && !(math.IsNaN(fa) && math.IsNaN(fb)) {
				out["revalued "+path] = true
			}
			return
		}
		if a != b {
			out["revalued "+path] = true
		}
	}
}
