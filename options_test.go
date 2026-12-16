package schwab_test

// Not generated. Option chains: every contract under every strike keeps its
// prices (phase 42, D1), a strike holding several contracts keeps them all,
// and one bad contract cannot fail the chain.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	schwab "github.com/Chalupa-Tech/go-schwab-api-individual"
)

func chainOf(t *testing.T, body []byte) *schwab.OptionChain {
	t.Helper()
	res, err := clientServing(t, served{body: body}).GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"})
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON200 == nil {
		t.Fatalf("HTTP %d decoded no chain", res.StatusCode())
	}
	return res.JSON200
}

// Every strike of the recorded chain is an array (OptionContractList), each
// decodes with all its contracts, and a live bid, ask, last or mark is the
// client's, never nil.
func TestOptionContractKeepsEveryContractAndPrice(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "live", "chain-spy.json"))
	if err != nil {
		t.Fatal(err)
	}
	chain := chainOf(t, body)
	var raw struct {
		Call map[string]map[string][]map[string]any `json:"callExpDateMap"`
		Put  map[string]map[string][]map[string]any `json:"putExpDateMap"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	check := func(side string, live map[string]map[string][]map[string]any, got *map[string]schwab.OptionContractMap) {
		if got == nil {
			t.Fatalf("%s map not decoded", side)
		}
		for exp, strikes := range live {
			for strike, contracts := range strikes {
				oc, ok := (*got)[exp][strike]
				if !ok {
					t.Fatalf("%s %s %s: strike missing", side, exp, strike)
				}
				list, err := oc.AsOptionContractList()
				if err != nil {
					t.Fatalf("%s %s %s: %v", side, exp, strike, err)
				}
				if len(list) != len(contracts) {
					t.Fatalf("%s %s %s: %d contracts decoded, %d live", side, exp, strike, len(list), len(contracts))
				}
				for i, lc := range contracts {
					for field, v := range map[string]*float64{"bid": list[i].Bid, "ask": list[i].Ask, "last": list[i].Last, "mark": list[i].Mark} {
						want, ok := lc[field].(float64)
						if !ok {
							continue
						}
						seen[side+" "+field]++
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
	// Every field on both sides was compared at least once, so no check can
	// pass by never running.
	for _, side := range []string{"call", "put"} {
		for _, field := range []string{"bid", "ask", "last", "mark"} {
			if seen[side+" "+field] == 0 {
				t.Errorf("no %s contract in the fixture carries %s; that check ran on nothing", side, field)
			}
		}
	}
	if chain.IsChainTruncated == nil || chain.NumberOfContracts == nil {
		t.Errorf("chain-level isChainTruncated and numberOfContracts not decoded")
	}

	// A strike holding two contracts keeps both, in order.
	two := []byte(`{"symbol":"X","callExpDateMap":{"2026-12-19:5":{"100.0":[` +
		`{"putCall":"CALL","symbol":"X  261219C00100000","bid":1.5,"ask":1.6},` +
		`{"putCall":"CALL","symbol":"X1 261219C00100000","bid":0.5,"ask":0.7,"nonStandard":true}]}}}`)
	list, err := (*chainOf(t, two).CallExpDateMap)["2026-12-19:5"]["100.0"].AsOptionContractList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || *list[0].Bid != 1.5 || *list[1].Bid != 0.5 || list[1].NonStandard == nil || !*list[1].NonStandard {
		t.Fatalf("two contracts at one strike decoded as %+v", list)
	}
}

// The other shape the overlay allows (patch 3): a strike holding one
// contract object instead of an array.
func TestOptionContractSingleObjectShape(t *testing.T) {
	body := []byte(`{"symbol":"X","callExpDateMap":{"2026-12-19:5":{"100.0":{"putCall":"CALL","bid":1.5,"ask":1.6,"strikePrice":100.0}}}}`)
	oc := (*chainOf(t, body).CallExpDateMap)["2026-12-19:5"]["100.0"]
	got, err := oc.AsOptionContractObject()
	if err != nil {
		t.Fatal(err)
	}
	if got.Bid == nil || *got.Bid != 1.5 || got.Ask == nil || *got.Ask != 1.6 {
		t.Fatalf("bid %v ask %v, want 1.5 and 1.6", got.Bid, got.Ask)
	}
}

// A contract price Schwab sends as the string "NaN" (seen by a probe in
// phase 42, in no recorded response) is nil: the rest of its contract, the
// other contracts at its strike, and the chain all decode.
func TestNaNPriceIsNilAndKeepsTheRest(t *testing.T) {
	body := []byte(`{"symbol":"X","callExpDateMap":{"2026-12-19:5":{` +
		`"100.0":[{"putCall":"CALL","bid":"NaN","ask":1.6,"totalVolume":3},{"putCall":"CALL","bid":0.7,"ask":0.8}],` +
		`"105.0":[{"putCall":"CALL","bid":0.5,"ask":0.6}]}}}`)
	strikes := (*chainOf(t, body).CallExpDateMap)["2026-12-19:5"]
	list, err := strikes["100.0"].Contracts()
	if err != nil || len(list) != 2 {
		t.Fatalf("the NaN strike: %v, %+v", err, list)
	}
	if list[0].Bid != nil || *list[0].Ask != 1.6 || *list[0].TotalVolume != 3 || *list[0].PutCall != "CALL" {
		t.Errorf("the NaN contract: %+v", list[0])
	}
	if *list[1].Bid != 0.7 || *list[1].Ask != 0.8 {
		t.Errorf("its sibling: %+v", list[1])
	}
	other, err := strikes["105.0"].Contracts()
	if err != nil || len(other) != 1 || *other[0].Bid != 0.5 {
		t.Fatalf("the other strike: %v, %+v", err, other)
	}
}

// A strike that is null, or holds a null or non-object contract, is an
// error, never a contract of zeros.
func TestContractsRefusesNull(t *testing.T) {
	for _, raw := range []string{`null`, `[null]`, `[{"bid":1},null]`, `[5]`, `"x"`} {
		var c schwab.OptionContract
		if err := c.UnmarshalJSON([]byte(raw)); err != nil {
			t.Fatal(err)
		}
		if list, err := c.Contracts(); err == nil {
			t.Errorf("%s: %+v, no error", raw, list)
		}
	}
}

// Contracts reads a strike in either shape.
func TestContractsReadsBothShapes(t *testing.T) {
	body := []byte(`{"symbol":"X","callExpDateMap":{"2026-12-19:5":{` +
		`"100.0":{"putCall":"CALL","bid":1.5},` +
		`"105.0":[{"putCall":"CALL","bid":0.5},{"putCall":"CALL","bid":0.4}]}}}`)
	strikes := (*chainOf(t, body).CallExpDateMap)["2026-12-19:5"]
	for strike, want := range map[string][]float64{"100.0": {1.5}, "105.0": {0.5, 0.4}} {
		got, err := strikes[strike].Contracts()
		if err != nil {
			t.Fatalf("%s: %v", strike, err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: %d contracts, want %d", strike, len(got), len(want))
		}
		for i := range want {
			if *got[i].Bid != want[i] {
				t.Errorf("%s[%d]: bid %v, want %v", strike, i, *got[i].Bid, want[i])
			}
		}
	}
}

// Value returns each recorded quote as the type its assetMainType names.
func TestQuoteValueReadsEveryAssetType(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "live", "quotes-every-asset-type.json"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := clientServing(t, served{body: body}).GetQuotesWithResponse(ctx, &schwab.GetQuotesParams{})
	if err != nil || res.JSON200 == nil {
		t.Fatalf("%v, HTTP %d", err, res.StatusCode())
	}
	seen := map[string]bool{}
	for sym, q := range *res.JSON200 {
		v, err := q.Value()
		if err != nil {
			t.Errorf("%s: %v", sym, err)
			continue
		}
		var asset *schwab.AssetMainType
		switch x := v.(type) {
		case schwab.EquityResponse:
			asset = x.AssetMainType
		case schwab.OptionResponse:
			asset = x.AssetMainType
		case schwab.ForexResponse:
			asset = x.AssetMainType
		case schwab.FutureResponse:
			asset = x.AssetMainType
		case schwab.IndexResponse:
			asset = x.AssetMainType
		case schwab.MutualFundResponse:
			asset = x.AssetMainType
		default:
			t.Errorf("%s: %T", sym, v)
			continue
		}
		if asset == nil {
			t.Errorf("%s: %T without assetMainType", sym, v)
			continue
		}
		seen[string(*asset)] = true
	}
	for _, a := range []string{"EQUITY", "OPTION", "FOREX", "FUTURE", "INDEX", "MUTUAL_FUND"} {
		if !seen[a] {
			t.Errorf("no %s quote read", a)
		}
	}
	value := func(raw string) (any, error) {
		var q schwab.QuoteResponseObject
		if err := q.UnmarshalJSON([]byte(raw)); err != nil {
			t.Fatal(err)
		}
		return q.Value()
	}
	for _, raw := range []string{`{"assetMainType":"WARRANT"}`, `null`, `{}`, `{"invalidSymbols":[]}`, `{"symbol":"X","quote":{"lastPrice":1}}`, `{"assetMainType":5}`} {
		if v, err := value(raw); err == nil {
			t.Errorf("%s read as %T without error", raw, v)
		}
	}
	// The two branches the recorded quotes do not hold.
	if v, err := value(`{"assetMainType":"FUTURE_OPTION","symbol":"./OZCZ26C565","quote":{"bidPrice":1.5}}`); err != nil {
		t.Errorf("a future option: %v", err)
	} else if fo, ok := v.(schwab.FutureOptionResponse); !ok || *fo.Quote.BidPrice != 1.5 {
		t.Errorf("a future option read as %#v", v)
	}
	if v, err := value(`{"invalidSymbols":["NOPE"]}`); err != nil {
		t.Errorf("a quote error: %v", err)
	} else if qe, ok := v.(schwab.QuoteError); !ok || (*qe.InvalidSymbols)[0] != "NOPE" {
		t.Errorf("a quote error read as %#v", v)
	}
}
