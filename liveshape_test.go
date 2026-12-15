package schwab_test

// Not generated. A live response, served to the SDK's public operation by a
// stub HTTP client and encoded again from what the operation returns, must
// come back with the same paths and JSON types: a path missing
// after the round trip is a field the SDK drops (phase 42, D1: the option
// contract's bid and ask), one that appears is a field it invents, and a type
// change is a field it misreads.
//
// The bodies in testdata/live are public market-data responses recorded from
// Schwab (session 458's probe, 2026-12-13). Account responses are not
// recorded here: they would carry account data.
//
// Paths are exact: a key that is not a field name (a date, a strike, a
// symbol) is written in brackets, so a loss on one symbol is not hidden by a
// known gap on another. Array elements are written [] and compared one by
// one; each difference carries how often it occurs, so losing a field from
// one element of 32 is a different result from losing it from all of them. Numbers are compared exactly as decimals, so 1.7968824E12 equals
// 1796882400000 and two distinct large integers never compare equal.
//
// Known differences are listed per body in `known`. A fix to the overlay
// that closes one makes the test fail until the entry is removed, so the list
// is always the SDK's current gap, never a stale one.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	schwab "github.com/Chalupa-Tech/go-schwab-api-individual"
	"github.com/Chalupa-Tech/go-schwab-api-individual/internal/hooks"
	"github.com/Chalupa-Tech/go-schwab-api-individual/models/components"
	"github.com/Chalupa-Tech/go-schwab-api-individual/models/operations"
)

// served is an HTTP client that answers every request with one body.
type served struct {
	body   io.Reader
	status int
}

func (c served) Do(req *http.Request) (*http.Response, error) {
	status := c.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(c.body),
		Request:    req,
	}, nil
}

func sdkServing(body []byte) *schwab.SDK {
	return schwab.New("", schwab.WithClient(served{body: bytes.NewReader(body)}), schwab.WithSecurity("token"))
}

var ctx = context.Background()

// call runs one public operation against body and returns what it decoded.
type call func(*schwab.SDK) (any, error)

func getChain(s *schwab.SDK) (any, error) {
	r, err := s.OptionChains.GetChain(ctx, operations.GetChainRequest{Symbol: "SPY"})
	if err != nil {
		return nil, err
	}
	return r.OptionChain, nil
}

func getExpirationChain(s *schwab.SDK) (any, error) {
	r, err := s.OptionExpirationChain.GetExpirationChain(ctx, "SPY")
	if err != nil {
		return nil, err
	}
	return r.ExpirationChain, nil
}

func getQuotes(s *schwab.SDK) (any, error) {
	r, err := s.Quotes.GetQuotes(ctx, schwab.String("AAPL"), nil, nil)
	if err != nil {
		return nil, err
	}
	return r.QuoteResponse, nil
}

func getQuote(s *schwab.SDK) (any, error) {
	r, err := s.Quotes.GetQuote(ctx, "AAPL", nil)
	if err != nil {
		return nil, err
	}
	return r.QuoteResponse, nil
}

func getPriceHistory(s *schwab.SDK) (any, error) {
	r, err := s.PriceHistory.GetPriceHistory(ctx, operations.GetPriceHistoryRequest{Symbol: "SPY"})
	if err != nil {
		return nil, err
	}
	return r.CandleList, nil
}

func getMarketHours(s *schwab.SDK) (any, error) {
	r, err := s.MarketHours.GetMarketHours(ctx, []components.QueryParamMarkets{components.QueryParamMarkets("equity")}, nil)
	if err != nil {
		return nil, err
	}
	return r.Object, nil
}

func getMarketHour(s *schwab.SDK) (any, error) {
	r, err := s.MarketHours.GetMarketHour(ctx, components.PathParamMarket("equity"), nil)
	if err != nil {
		return nil, err
	}
	return r.Object, nil
}

func getMovers(s *schwab.SDK) (any, error) {
	r, err := s.Movers.GetMovers(ctx, components.PathParamSymbol("$SPX"), nil, nil)
	if err != nil {
		return nil, err
	}
	return r.Object, nil
}

func getInstruments(s *schwab.SDK) (any, error) {
	r, err := s.Instruments.GetInstruments(ctx, "AAPL", components.QueryParamprojectionFundamental)
	if err != nil {
		return nil, err
	}
	return r.Object, nil
}

func getInstrumentByCusip(s *schwab.SDK) (any, error) {
	r, err := s.Instruments.GetInstrumentsByCusip(ctx, "037833100")
	if err != nil {
		return nil, err
	}
	return r.InstrumentResponse, nil
}

var liveBodies = []struct {
	file  string
	call  call
	known []string
}{
	{"chain-spy.json", getChain, nil},
	{"expirationchain-spy.json", getExpirationChain, []string{
		"dropped expirationList[].expirationDate (32)",
	}},
	{"quotes-every-asset-type.json", getQuotes, []string{
		"dropped [\"$DJI\"].reference.ethOptionEligible (1)",
		"dropped [\"$DJI\"].reference.hasBinaryOptions (1)",
		"dropped [\"$DJI\"].reference.optionable (1)",
		"dropped [\"$SPX\"].reference.ethOptionEligible (1)",
		"dropped [\"$SPX\"].reference.hasBinaryOptions (1)",
		"dropped [\"$SPX\"].reference.optionable (1)",
		"dropped [\"AAPL\"].fundamental.lastEarningsDate (1)",
		"dropped [\"AAPL\"].fundamental.sharesOutstanding (1)",
		"dropped [\"AAPL\"].quote.postMarketChange (1)",
		"dropped [\"AAPL\"].quote.postMarketPercentChange (1)",
		"dropped [\"AAPL\"].reference.ethOptionEligible (1)",
		"dropped [\"AAPL\"].reference.optionable (1)",
		"dropped [\"BRK/B\"].fundamental.lastEarningsDate (1)",
		"dropped [\"BRK/B\"].fundamental.sharesOutstanding (1)",
		"dropped [\"BRK/B\"].quote.postMarketChange (1)",
		"dropped [\"BRK/B\"].quote.postMarketPercentChange (1)",
		"dropped [\"BRK/B\"].reference.ethOptionEligible (1)",
		"dropped [\"BRK/B\"].reference.optionable (1)",
		"dropped [\"KO\"].fundamental.lastEarningsDate (1)",
		"dropped [\"KO\"].fundamental.sharesOutstanding (1)",
		"dropped [\"KO\"].quote.postMarketChange (1)",
		"dropped [\"KO\"].quote.postMarketPercentChange (1)",
		"dropped [\"KO\"].reference.ethOptionEligible (1)",
		"dropped [\"KO\"].reference.optionable (1)",
		"dropped [\"SPY   261214C00707000\"].quote.postMarketChange (1)",
		"dropped [\"SPY   261214C00707000\"].quote.postMarketPercentChange (1)",
		"dropped [\"SPY   261214C00707000\"].reference.underlyingAssetType (1)",
		"dropped [\"SPY   261214C00707000\"].regular (1)",
		"dropped [\"SPY\"].fundamental.lastEarningsDate (1)",
		"dropped [\"SPY\"].fundamental.sharesOutstanding (1)",
		"dropped [\"SPY\"].quote.postMarketChange (1)",
		"dropped [\"SPY\"].quote.postMarketPercentChange (1)",
		"dropped [\"SPY\"].reference.ethOptionEligible (1)",
		"dropped [\"SPY\"].reference.optionable (1)",
		"dropped [\"TSLA\"].fundamental.lastEarningsDate (1)",
		"dropped [\"TSLA\"].fundamental.sharesOutstanding (1)",
		"dropped [\"TSLA\"].quote.postMarketChange (1)",
		"dropped [\"TSLA\"].quote.postMarketPercentChange (1)",
		"dropped [\"TSLA\"].reference.ethOptionEligible (1)",
		"dropped [\"TSLA\"].reference.optionable (1)",
		"dropped [\"VFIAX\"].fundamental.lastEarningsDate (1)",
		"dropped [\"VFIAX\"].quote.lastPrice (1)",
	}},
	{"quote-single-aapl.json", getQuote, []string{
		"dropped [\"AAPL\"].fundamental.lastEarningsDate (1)",
		"dropped [\"AAPL\"].fundamental.sharesOutstanding (1)",
		"dropped [\"AAPL\"].quote.postMarketChange (1)",
		"dropped [\"AAPL\"].quote.postMarketPercentChange (1)",
		"dropped [\"AAPL\"].reference.ethOptionEligible (1)",
		"dropped [\"AAPL\"].reference.optionable (1)",
	}},
	{"pricehistory-spy-daily.json", getPriceHistory, nil},
	{"pricehistory-spy-minute.json", getPriceHistory, nil},
	{"markets-all.json", getMarketHours, nil},
	{"markets-equity.json", getMarketHour, nil},
	{"movers-spx.json", getMovers, nil},
	{"instruments-fundamental.json", getInstruments, nil},
	// GetInstrumentsByCusip decodes a bare InstrumentResponse; Schwab wraps it
	// in {"instruments": [...]}, so the instrument is lost (action item 4).
	{"instruments-cusip.json", getInstrumentByCusip, []string{
		"dropped instruments (1)",
	}},
}

func TestLiveResponsesSurviveTheSDK(t *testing.T) {
	for _, c := range liveBodies {
		t.Run(c.file, func(t *testing.T) {
			body, err := os.ReadFile(filepath.Join("testdata", "live", c.file))
			if err != nil {
				t.Fatal(err)
			}
			v, err := c.call(sdkServing(body))
			if err != nil {
				t.Fatalf("operation: %v", err)
			}
			again, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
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
	v, err := getChain(sdkServing(body))
	if err != nil {
		t.Fatal(err)
	}
	chain := *v.(*components.OptionChain)
	var raw struct {
		Call map[string]map[string][]map[string]any `json:"callExpDateMap"`
		Put  map[string]map[string][]map[string]any `json:"putExpDateMap"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	seen := map[string]int{}
	check := func(side string, live map[string]map[string][]map[string]any, sdk map[string]map[string]components.OptionContract) {
		for exp, strikes := range live {
			for strike, contracts := range strikes {
				oc := sdk[exp][strike]
				// Schwab sends every strike as an array of contracts.
				if oc.Type != components.OptionContractTypeArrayOfOptionContractObject || oc.ArrayOfOptionContractObject == nil || oc.OptionContractObject != nil {
					t.Fatalf("%s %s %s: union Type %q, object set %v, array set %v; want the array member alone", side, exp, strike, oc.Type, oc.OptionContractObject != nil, oc.ArrayOfOptionContractObject != nil)
				}
				got := contractsOf(oc)
				if len(got) != len(contracts) {
					t.Fatalf("%s %s %s: %d contracts decoded, %d live", side, exp, strike, len(got), len(contracts))
				}
				for i, lc := range contracts {
					for field, v := range map[string]*float64{"bid": got[i].Bid, "ask": got[i].Ask, "last": got[i].Last, "mark": got[i].Mark} {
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
}

// The other shape the overlay allows (patch 3): a strike holding one
// contract object instead of an array.
func TestOptionContractSingleObjectShape(t *testing.T) {
	body := []byte(`{"symbol":"X","callExpDateMap":{"2026-12-19:5":{"100.0":{"putCall":"CALL","bid":1.5,"ask":1.6,"strikePrice":100.0}}}}`)
	v, err := getChain(sdkServing(body))
	if err != nil {
		t.Fatal(err)
	}
	oc := v.(*components.OptionChain).CallExpDateMap["2026-12-19:5"]["100.0"]
	if oc.Type != components.OptionContractTypeOptionContractObject || oc.OptionContractObject == nil || oc.ArrayOfOptionContractObject != nil {
		t.Fatalf("union Type %q, object set %v, array set %v; want the object member alone", oc.Type, oc.OptionContractObject != nil, oc.ArrayOfOptionContractObject != nil)
	}
	if got := oc.OptionContractObject; got.Bid == nil || *got.Bid != 1.5 || got.Ask == nil || *got.Ask != 1.6 {
		t.Fatalf("bid %v ask %v, want 1.5 and 1.6", got.Bid, got.Ask)
	}
}

// The SDK built by the public constructor bounds what an operation reads: a
// body past hooks.MaxResponseBody fails the call instead of being read whole.
func TestPublicOperationBoundsTheBody(t *testing.T) {
	long := io.LimitReader(zeros{}, hooks.MaxResponseBody+1)
	s := schwab.New("", schwab.WithClient(served{body: long}), schwab.WithSecurity("token"))
	_, err := s.OptionChains.GetChain(ctx, operations.GetChainRequest{Symbol: "SPY"})
	if !errors.Is(err, hooks.ErrResponseTooLarge) {
		t.Fatalf("err = %v, want ErrResponseTooLarge", err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

func contractsOf(c components.OptionContract) []components.OptionContractObject {
	if c.OptionContractObject != nil {
		return []components.OptionContractObject{*c.OptionContractObject}
	}
	return c.ArrayOfOptionContractObject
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
		for k := range y {
			if _, ok := x[k]; !ok {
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
		if a != b {
			out["revalued "+path]++
		}
	}
}
