package schwab_test

// Not generated. Every read operation is served a real or synthetic Schwab
// response through the public constructor (so through the module's
// transport), and what it decodes, with every union resolved to its typed
// member, must encode back to the same paths and JSON types: a path missing
// after the round trip is a field the client drops (phase 42, D1: the option
// contract's bid and ask), one that appears is a field it invents, and a type
// change is a field it misreads.
//
// testdata/live holds public market-data responses recorded from Schwab
// (session 458's probe, 2026-12-13). testdata/synthetic holds account,
// order, transaction and preference responses built by hand from the shapes
// that probe recorded (testdata/shapes: key paths and JSON types, no values):
// a real one would carry account data. See testdata/synthetic/README.md.
//
// Known differences are listed per body in `known`. A fix that closes one
// makes the test fail until the entry is removed, so the list is always the
// client's current gap, never a stale one.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	schwab "github.com/Chalupa-Tech/go-schwab-api-individual"
)

// served is a transport that answers every request with one body.
type served struct {
	body   []byte
	status int
}

func (s served) RoundTrip(req *http.Request) (*http.Response, error) {
	status := s.status
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(string(s.body))),
		Request:    req,
	}, nil
}

func clientServing(t *testing.T, rt http.RoundTripper) *schwab.ClientWithResponses {
	t.Helper()
	c, err := schwab.New(&http.Client{Transport: rt}, schwab.StaticToken("token"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

var ctx = context.Background()

// json200 returns the decoded 200 body of a generated response, or an error
// naming the status when there is none.
func json200(res any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	v := reflect.ValueOf(res).Elem()
	body := v.FieldByName("JSON200")
	if body.IsNil() {
		return nil, fmt.Errorf("HTTP %d decoded no JSON200", v.FieldByName("HTTPResponse").Interface().(*http.Response).StatusCode)
	}
	return body.Interface(), nil
}

// call runs one operation; the parameters do not matter to a served body.
type call func(*schwab.ClientWithResponses) (any, error)

var calls = map[string]call{
	"getChain": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"}))
	},
	"getExpirationChain": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetExpirationChainWithResponse(ctx, &schwab.GetExpirationChainParams{Symbol: "SPY"}))
	},
	"getQuotes": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetQuotesWithResponse(ctx, &schwab.GetQuotesParams{}))
	},
	"getQuote": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetQuoteWithResponse(ctx, "AAPL", &schwab.GetQuoteParams{}))
	},
	"getPriceHistory": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetPriceHistoryWithResponse(ctx, &schwab.GetPriceHistoryParams{Symbol: "SPY"}))
	},
	"getMarketHours": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetMarketHoursWithResponse(ctx, &schwab.GetMarketHoursParams{}))
	},
	"getMarketHour": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetMarketHourWithResponse(ctx, "equity", &schwab.GetMarketHourParams{}))
	},
	"getMovers": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetMoversWithResponse(ctx, "$SPX", &schwab.GetMoversParams{}))
	},
	"getInstruments": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetInstrumentsWithResponse(ctx, &schwab.GetInstrumentsParams{}))
	},
	"getInstrumentsByCusip": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetInstrumentsByCusipWithResponse(ctx, "037833100"))
	},
	"getAccountNumbers": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetAccountNumbersWithResponse(ctx))
	},
	"getAccounts": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetAccountsWithResponse(ctx, &schwab.GetAccountsParams{}))
	},
	"getAccount": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetAccountWithResponse(ctx, "HASH", &schwab.GetAccountParams{}))
	},
	"getOrdersByPathParam": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetOrdersByPathParamWithResponse(ctx, "HASH", &schwab.GetOrdersByPathParamParams{}))
	},
	"getOrdersByQueryParam": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetOrdersByQueryParamWithResponse(ctx, &schwab.GetOrdersByQueryParamParams{}))
	},
	"getOrder": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetOrderWithResponse(ctx, "HASH", 1))
	},
	"getTransactionsByPathParam": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetTransactionsByPathParamWithResponse(ctx, "HASH", &schwab.GetTransactionsByPathParamParams{}))
	},
	"getTransactionsById": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetTransactionsByIdWithResponse(ctx, "HASH", 1))
	},
	"getUserPreference": func(c *schwab.ClientWithResponses) (any, error) {
		return json200(c.GetUserPreferenceWithResponse(ctx))
	},
}

// bodies pairs each response body with the operation that reads it and the
// differences it is known to have. Every operation in calls has at least one.
var bodies = []struct {
	file  string // under testdata
	op    string
	known []string
}{
	{"live/chain-spy.json", "getChain", nil},
	{"live/expirationchain-spy.json", "getExpirationChain", nil},
	{"live/quotes-every-asset-type.json", "getQuotes", nil},
	{"live/quote-single-aapl.json", "getQuote", nil},
	{"live/pricehistory-spy-daily.json", "getPriceHistory", nil},
	{"live/pricehistory-spy-minute.json", "getPriceHistory", nil},
	{"live/markets-all.json", "getMarketHours", nil},
	{"live/markets-equity.json", "getMarketHour", nil},
	{"live/movers-spx.json", "getMovers", nil},
	{"synthetic/movers-spx.json", "getMovers", nil},
	{"live/instruments-fundamental.json", "getInstruments", nil},
	{"live/instruments-cusip.json", "getInstrumentsByCusip", nil},
	{"synthetic/account-numbers.json", "getAccountNumbers", nil},
	{"synthetic/accounts.json", "getAccounts", nil},
	{"synthetic/account.json", "getAccount", nil},
	{"synthetic/orders.json", "getOrdersByPathParam", nil},
	{"synthetic/orders.json", "getOrdersByQueryParam", nil},
	{"synthetic/order.json", "getOrder", nil},
	{"synthetic/transactions.json", "getTransactionsByPathParam", nil},
	{"synthetic/transaction.json", "getTransactionsById", nil},
	{"synthetic/user-preference.json", "getUserPreference", nil},
}

// recordedShape is the shape session 458's probe recorded from one live
// response (testdata/shapes): file, and prefix when the body is one element
// of a recorded list.
type recordedShape struct{ file, prefix string }

// syntheticShapes binds each synthetic body to the recording of every
// operation it is served to: orders.json to both order lists, each against
// its own recording. getOrder and getTransactionsById have no recording
// (docs/OVERLAY_STRATEGY.md, "not checked live"): order.json is held to one
// element of an order list, transaction.json to the transactions list.
var syntheticShapes = map[string][]recordedShape{
	"account-numbers.json": {{"account-numbers.txt", ""}},
	"accounts.json":        {{"accounts.txt", ""}},
	"account.json":         {{"account.txt", ""}},
	"orders.json":          {{"orders-all.txt", ""}, {"account-orders.txt", ""}},
	"order.json":           {{"orders-all.txt", "[]"}, {"account-orders.txt", "[]"}},
	"transactions.json":    {{"transactions-all-types-in-one-call.txt", ""}},
	"transaction.json":     {{"transactions-all-types-in-one-call.txt", ""}},
	"user-preference.json": {{"user-preference.txt", ""}},
}

// Each synthetic body has exactly the leaf paths and JSON types of every
// shape it is bound to, so a synthetic body cannot drift from what Schwab
// sends. Each recording is used.
func TestSyntheticBodiesHaveTheRecordedShape(t *testing.T) {
	used := map[string]bool{}
	for _, shapes := range syntheticShapes {
		for _, s := range shapes {
			used[s.file] = true
		}
	}
	recordings, err := filepath.Glob(filepath.Join("testdata", "shapes", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recordings {
		if !used[filepath.Base(r)] {
			t.Errorf("recording %s holds no synthetic body", r)
		}
	}
	for file, shapes := range syntheticShapes {
		for _, shape := range shapes {
			t.Run(file+"~"+shape.file, func(t *testing.T) {
				want := map[string]bool{}
				raw, err := os.ReadFile(filepath.Join("testdata", "shapes", shape.file))
				if err != nil {
					t.Fatal(err)
				}
				for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
					if shape.prefix != "" {
						// One element of a list: "[].x" is ".x" of the element.
						line = "." + strings.TrimPrefix(line, shape.prefix+".")
					}
					want[line] = true
				}
				body, err := os.ReadFile(filepath.Join("testdata", "synthetic", file))
				if err != nil {
					t.Fatal(err)
				}
				v, err := decodeNumbers(body)
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]bool{}
				leaves("", v, got)
				for p := range got {
					if !want[p] {
						t.Errorf("%s is not in the recorded shape", p)
					}
				}
				for p := range want {
					if !got[p] {
						t.Errorf("%s is in the recorded shape and not in the body", p)
					}
				}
			})
		}
	}
}

// leaves records every leaf of v as "path type", in the probe's notation:
// ".key" for an object member, "[]" for an array element.
func leaves(path string, v any, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			leaves(path+"."+k, e, out)
		}
	case []any:
		if len(x) == 0 {
			out[path+" array"] = true
		}
		for _, e := range x {
			leaves(path+"[]", e, out)
		}
	case json.Number:
		out[path+" number"] = true
	case string:
		out[path+" string"] = true
	case bool:
		out[path+" boolean"] = true
	case nil:
		out[path+" null"] = true
	}
}

func TestResponsesSurviveTheClient(t *testing.T) {
	covered := map[string]bool{}
	ran := 0
	for _, b := range bodies {
		t.Run(b.op+"~"+b.file, func(t *testing.T) {
			call, ok := calls[b.op]
			if !ok {
				t.Fatalf("no call for %s", b.op)
			}
			body, err := os.ReadFile(filepath.Join("testdata", b.file))
			if err != nil {
				t.Fatal(err)
			}
			v, err := call(clientServing(t, served{body: body}))
			if err != nil {
				t.Fatalf("%s: %v", b.op, err)
			}
			rv := reflect.ValueOf(v)
			resolveUnions(t, b.op, rv)
			again, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			got := shapeDiff(t, body, again)
			want := map[string]bool{}
			for _, k := range b.known {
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
				t.Errorf("the client changes these paths of the response:\n  %s", strings.Join(extra, "\n  "))
			}
			if len(gone) > 0 {
				t.Errorf("listed as known but no longer different (remove from known):\n  %s", strings.Join(gone, "\n  "))
			}
			// Counted only once the body was compared.
			covered[b.op] = true
			ran++
		})
	}
	if ran == 0 {
		t.Fatal("no response body was compared")
	}
	if ran < len(bodies) && strings.Contains(flag.Lookup("test.run").Value.String(), "/") {
		t.Logf("%d of %d bodies compared (a subtest filter); coverage not checked", ran, len(bodies))
		return
	}
	// Coverage is of the operations oapi-codegen.yaml generates, not of the
	// calls table, so an operation cannot leave the check by leaving both
	// tables.
	var missing []string
	for _, op := range readOperations(t) {
		if !covered[op] {
			missing = append(missing, op)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("operations with no response body to decode: %v", missing)
	}
}
