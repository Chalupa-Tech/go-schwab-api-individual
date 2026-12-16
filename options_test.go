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
// phase 42, in no recorded response) fails its own strike's decode and no
// other: the chain and every other strike still decode. Reading the rest of
// that strike is the caller's (go-schwab-feed decodes it leniently).
func TestNaNPriceFailsOnlyItsStrike(t *testing.T) {
	body := []byte(`{"symbol":"X","callExpDateMap":{"2026-12-19:5":{` +
		`"100.0":[{"putCall":"CALL","bid":"NaN","ask":1.6}],` +
		`"105.0":[{"putCall":"CALL","bid":0.5,"ask":0.6}]}}}`)
	strikes := (*chainOf(t, body).CallExpDateMap)["2026-12-19:5"]
	if _, err := strikes["100.0"].AsOptionContractList(); err == nil {
		t.Errorf("a \"NaN\" bid decoded into a float64 without error")
	}
	list, err := strikes["105.0"].AsOptionContractList()
	if err != nil || len(list) != 1 || *list[0].Bid != 0.5 {
		t.Fatalf("the other strike: %v, %+v", err, list)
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
	var q schwab.QuoteResponseObject
	if err := q.UnmarshalJSON([]byte(`{"assetMainType":"WARRANT"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Value(); err == nil {
		t.Errorf("an unknown assetMainType read without error")
	}
}
