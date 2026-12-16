package schwab_test

// Not generated. The guard New installs: GET only, the response-body limit,
// JSON media types and Schwab's "+0000" offsets, all tested through the
// generated client.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	schwab "github.com/Chalupa-Tech/go-schwab-api-individual"
)

// spaces is an endless body of JSON whitespace.
type spaces struct{}

func (spaces) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

// streamed answers with a body read from r and the given content type.
type streamed struct {
	r           func() io.Reader
	contentType string
}

func (s streamed) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{s.contentType}},
		Body:       io.NopCloser(s.r()),
		Request:    req,
	}, nil
}

// A body past MaxResponseBody fails the call with ErrResponseTooLarge, JSON
// or not; a body of exactly the limit is read, unless rewriting its
// timestamps takes it past the limit. An http.Client given as an option
// after New's own is bounded too.
func TestTransportBoundsTheBody(t *testing.T) {
	over := func() io.Reader { return io.LimitReader(spaces{}, schwab.MaxResponseBody+1) }
	for _, ct := range []string{"application/json", "text/plain"} {
		c := clientServing(t, streamed{r: over, contentType: ct})
		_, err := c.GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"})
		if !errors.Is(err, schwab.ErrResponseTooLarge) {
			t.Errorf("%s: err = %v, want ErrResponseTooLarge", ct, err)
		}
	}
	exact := func() io.Reader {
		return io.MultiReader(strings.NewReader("{}"), io.LimitReader(spaces{}, schwab.MaxResponseBody-2))
	}
	res, err := clientServing(t, streamed{r: exact, contentType: "application/json"}).
		GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"})
	if err != nil || res.JSON200 == nil {
		t.Fatalf("a body of exactly MaxResponseBody: err %v, chain %v", err, res)
	}
	stamp := `[{"enteredTime":"2026-11-19T18:20:36+0000"}`
	expands := func() io.Reader {
		return io.MultiReader(strings.NewReader(stamp), io.LimitReader(spaces{}, schwab.MaxResponseBody-int64(len(stamp))-1), strings.NewReader("]"))
	}
	_, err = clientServing(t, streamed{r: expands, contentType: "application/json"}).
		GetOrdersByQueryParamWithResponse(ctx, &schwab.GetOrdersByQueryParamParams{})
	if !errors.Is(err, schwab.ErrResponseTooLarge) {
		t.Errorf("a body the rewrite takes past the limit: err = %v", err)
	}
	optioned, err := schwab.New(nil, schwab.StaticToken("t"),
		schwab.WithHTTPClient(&http.Client{Transport: streamed{r: over, contentType: "application/json"}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := optioned.GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"}); !errors.Is(err, schwab.ErrResponseTooLarge) {
		t.Errorf("WithHTTPClient as an option: err = %v, want ErrResponseTooLarge", err)
	}
}

// Order and transaction times with an offset written "+0000" decode (phase
// 42, D2), to the same instant.
func TestTransportAcceptsOffsetWithoutColon(t *testing.T) {
	body := `[{"orderId":1,
		"enteredTime":"2026-11-19T18:20:36+0000",
		"closeTime":"2026-11-19T13:20:36.123-0500",
		"tag":"text \"2026-11-19T18:20:36+0000\" inside",
		"statusDescription":"x\\",
		"destinationLinkName":"2026-11-19T18:20:36+0000",
		"orderActivityCollection":[{"executionLegs":[{"time":"2026-11-19T18:20:36.5+0000"}]}]}]`
	res, err := clientServing(t, served{body: []byte(body)}).
		GetOrdersByQueryParamWithResponse(ctx, &schwab.GetOrdersByQueryParamParams{})
	if err != nil {
		t.Fatal(err)
	}
	if res.JSON200 == nil || len(*res.JSON200) != 1 {
		t.Fatalf("HTTP %d: no order decoded: %s", res.StatusCode(), res.Body)
	}
	o := (*res.JSON200)[0]
	at := time.Date(2026, 11, 19, 18, 20, 36, 0, time.UTC)
	for name, got := range map[string]*time.Time{
		"enteredTime": o.EnteredTime,
		"closeTime":   o.CloseTime,
		"leg time":    (*(*o.OrderActivityCollection)[0].ExecutionLegs)[0].Time,
	} {
		if got == nil {
			t.Errorf("%s not decoded", name)
		}
	}
	if !o.EnteredTime.Equal(at) {
		t.Errorf("enteredTime %v, want %v", o.EnteredTime, at)
	}
	if want := at.Add(123 * time.Millisecond); !o.CloseTime.Equal(want) {
		t.Errorf("closeTime %v, want %v", o.CloseTime, want)
	}
	if leg := (*(*o.OrderActivityCollection)[0].ExecutionLegs)[0].Time; !leg.Equal(at.Add(500 * time.Millisecond)) {
		t.Errorf("leg time %v", leg)
	}
	// Only a date-time member's whole value changes: never another member,
	// a key, a string with escapes, or a date that does not exist.
	if *o.Tag != `text "2026-11-19T18:20:36+0000" inside` {
		t.Errorf("tag changed to %q", *o.Tag)
	}
	if *o.DestinationLinkName != "2026-11-19T18:20:36+0000" {
		t.Errorf("destinationLinkName changed to %q", *o.DestinationLinkName)
	}
	if res.HTTPResponse.ContentLength != int64(len(res.Body)) {
		t.Errorf("Content-Length %d for a body of %d bytes", res.HTTPResponse.ContentLength, len(res.Body))
	}
}

// New sends the token on every request, refuses an empty one, sends none
// without a TokenSource, and leaves the caller's http.Client as it was.
func TestNewSendsTheTokenAndKeepsTheCallersClient(t *testing.T) {
	rec := &recorder{}
	hc := &http.Client{Transport: rec, Timeout: 7 * time.Second}
	c, err := schwab.New(hc, schwab.StaticToken("abc"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.GetAccountNumbers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if got := rec.seen[0].Header.Get("Authorization"); got != "Bearer abc" {
		t.Errorf("Authorization %q", got)
	}
	if rec.seen[0].URL.String() != "https://api.schwabapi.com/trader/v1/accounts/accountNumbers" {
		t.Errorf("URL %s", rec.seen[0].URL)
	}
	if hc.Transport != rec {
		t.Errorf("New replaced the caller's transport")
	}
	empty, err := schwab.New(nil, func(context.Context) (string, error) { return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := empty.GetAccountNumbersWithResponse(ctx); err == nil {
		t.Errorf("an empty token was sent")
	}
	// A nil TokenSource leaves authentication to the caller's client.
	rec2 := &recorder{}
	bare, err := schwab.New(&http.Client{Transport: rec2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	res2, err := bare.GetAccountNumbers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	_ = res2.Body.Close()
	if got := rec2.seen[0].Header.Get("Authorization"); got != "" {
		t.Errorf("Authorization %q with no TokenSource", got)
	}
}

// colonOffsets on what it must change and what it must leave alone, on the
// bytes themselves, so no case can pass by the decoder refusing its body.
func TestTransportRewritesOnlyDateTimeValues(t *testing.T) {
	for name, c := range map[string]struct{ in, want string }{
		"a date-time member":           {`[{"enteredTime":"2026-11-19T18:20:36+0000"}]`, `[{"enteredTime":"2026-11-19T18:20:36+00:00"}]`},
		"a key shaped like a time":     {`{"2026-11-19T18:20:36+0000":"2026-11-19T18:20:36+0000"}`, `{"2026-11-19T18:20:36+0000":"2026-11-19T18:20:36+0000"}`},
		"a date that does not exist":   {`[{"enteredTime":"2026-02-30T18:20:36+0000"}]`, `[{"enteredTime":"2026-02-30T18:20:36+0000"}]`},
		"an escaped quote before it":   {`[{"tag":"a\"","enteredTime":"2026-11-19T18:20:36+0000"}]`, `[{"tag":"a\"","enteredTime":"2026-11-19T18:20:36+00:00"}]`},
		"a time inside a longer value": {`[{"enteredTime":"x 2026-11-19T18:20:36+0000"}]`, `[{"enteredTime":"x 2026-11-19T18:20:36+0000"}]`},
		"another member":               {`[{"tag":"2026-11-19T18:20:36+0000"}]`, `[{"tag":"2026-11-19T18:20:36+0000"}]`},
		"a value in an array":          {`[{"enteredTime":["2026-11-19T18:20:36+0000"]}]`, `[{"enteredTime":["2026-11-19T18:20:36+0000"]}]`},
		"a key with an escape":         {`{"entered\u0054ime":"2026-11-19T18:20:36+0000"}`, `{"entered\u0054ime":"2026-11-19T18:20:36+0000"}`},
		"spaces around the colon":      {`{"closeTime" : "2026-11-19T18:20:36-0500"}`, `{"closeTime" : "2026-11-19T18:20:36-05:00"}`},
		"an unterminated string":       {`{"closeTime":"2026-11-19T18:20:36+0000`, `{"closeTime":"2026-11-19T18:20:36+0000`},
	} {
		if got := string(schwab.ColonOffsets([]byte(c.in))); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// The members colonOffsets rewrites are those the generated types decode into
// a time.Time, and the ones another type uses for something else are listed,
// so a regeneration that adds, removes or retypes one fails here.
func TestDateTimeKeysAreTheGeneratedOnes(t *testing.T) {
	src, err := os.ReadFile("schwab.gen.go")
	if err != nil {
		t.Fatal(err)
	}
	field := regexp.MustCompile("(?m)^\\s+\\w+\\s+(\\S+)\\s+`json:\"([^\",]+)")
	times, others := map[string]bool{}, map[string]bool{}
	for _, m := range field.FindAllStringSubmatch(string(src), -1) {
		if strings.Contains(m[1], "time.Time") {
			times[m[2]] = true
		}
	}
	for _, m := range field.FindAllStringSubmatch(string(src), -1) {
		if times[m[2]] && !strings.Contains(m[1], "time.Time") && strings.Contains(m[1], "string") {
			others[m[2]] = true
		}
	}
	if !reflect.DeepEqual(times, schwab.DateTimeKeys) {
		t.Errorf("time.Time members %v, dateTimeKeys %v", keys(times), keys(schwab.DateTimeKeys))
	}
	if !reflect.DeepEqual(others, schwab.DateTimeKeysOtherwise) {
		t.Errorf("date-time members also typed string %v, dateTimeKeysOtherwise %v", keys(others), keys(schwab.DateTimeKeysOtherwise))
	}
}

func keys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// A JSON media type in any case decodes, a null body is an error, and a body
// the transport passes on carries its media type in lower case.
func TestTransportReadsJSONMediaTypes(t *testing.T) {
	for _, ct := range []string{"Application/JSON", "application/json; charset=UTF-8", "APPLICATION/JSON;charset=utf-8"} {
		c := clientServing(t, streamed{r: func() io.Reader { return strings.NewReader(`{"symbol":"SPY"}`) }, contentType: ct})
		res, err := c.GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"})
		if err != nil || res.JSON200 == nil {
			t.Errorf("%s: err %v, decoded %v", ct, err, res != nil && res.JSON200 != nil)
			continue
		}
		if got := res.HTTPResponse.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
			t.Errorf("%s passed on as %q", ct, got)
		}
	}
	// Any type the generated parsers would decode goes through the guard.
	for _, ct := range []string{"application/json", "text/plain; profile=json", "Text/JSON"} {
		c := clientServing(t, streamed{r: func() io.Reader { return strings.NewReader(" null ") }, contentType: ct})
		if _, err := c.GetChainWithResponse(ctx, &schwab.GetChainParams{Symbol: "SPY"}); !errors.Is(err, schwab.ErrNullBody) {
			t.Errorf("a null body as %s: err = %v, want ErrNullBody", ct, err)
		}
	}
}

// A request editor cannot make the client send anything but a GET without a
// body: the guard checks the request after every editor.
func TestGuardRefusesAWrite(t *testing.T) {
	rec := &recorder{}
	for name, edit := range map[string]schwab.RequestEditorFn{
		"method": func(_ context.Context, req *http.Request) error { req.Method = http.MethodPost; return nil },
		"body": func(_ context.Context, req *http.Request) error {
			req.Body = io.NopCloser(strings.NewReader("{}"))
			req.ContentLength = 2
			return nil
		},
	} {
		c, err := schwab.New(&http.Client{Transport: rec}, schwab.StaticToken("t"), schwab.WithRequestEditorFn(edit))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetAccountNumbers(ctx); !errors.Is(err, schwab.ErrNotARead) {
			t.Errorf("%s, a client editor: err = %v, want ErrNotARead", name, err)
		}
		plain, err := schwab.New(&http.Client{Transport: rec}, schwab.StaticToken("t"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := plain.GetAccountNumbers(ctx, edit); !errors.Is(err, schwab.ErrNotARead) {
			t.Errorf("%s, a call editor: err = %v, want ErrNotARead", name, err)
		}
	}
	if len(rec.seen) != 0 {
		t.Errorf("%d refused requests were sent", len(rec.seen))
	}
}

// A redirect cannot turn a read into anything else: each hop is checked as
// the first request is, after the caller's own redirect policy, so neither a
// body factory a 307 or 308 would replay nor a policy that edits the next
// request gets a write sent.
func TestGuardChecksEveryRedirectHop(t *testing.T) {
	for name, c := range map[string]struct {
		status int
		edit   schwab.RequestEditorFn
		policy func(*http.Request, []*http.Request) error
	}{
		"a 307 with GetBody": {http.StatusTemporaryRedirect, func(_ context.Context, req *http.Request) error {
			req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader("{}")), nil }
			return nil
		}, nil},
		"a policy that posts": {http.StatusFound, nil, func(req *http.Request, _ []*http.Request) error {
			req.Method = http.MethodPost
			return nil
		}},
	} {
		var hops []string
		redirect := roundTrip(func(req *http.Request) (*http.Response, error) {
			hops = append(hops, req.Method)
			if len(hops) > 1 {
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
			}
			return &http.Response{StatusCode: c.status, Header: http.Header{"Location": {"https://api.schwabapi.com/next"}}, Body: http.NoBody, Request: req}, nil
		})
		var opts []schwab.ClientOption
		if c.edit != nil {
			opts = append(opts, schwab.WithRequestEditorFn(c.edit))
		}
		cl, err := schwab.New(&http.Client{Transport: redirect, CheckRedirect: c.policy}, schwab.StaticToken("t"), opts...)
		if err != nil {
			t.Fatal(err)
		}
		_, err = cl.GetAccountNumbers(ctx)
		if !errors.Is(err, schwab.ErrNotARead) || len(hops) > 1 {
			t.Errorf("%s: err %v, hops sent %v", name, err, hops)
		}
	}
}

// A caller's doer (WithHTTPClient) that returns a response with its error
// still has the body bounded.
func TestResponseWithErrorIsBounded(t *testing.T) {
	both := doer(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(io.LimitReader(spaces{}, schwab.MaxResponseBody+10)), Request: req}, errors.New("and an error")
	})
	c, err := schwab.New(nil, schwab.StaticToken("t"), schwab.WithHTTPClient(both))
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.GetAccountNumbers(ctx)
	if err == nil || res == nil {
		t.Fatalf("res %v, err %v", res, err)
	}
	if _, err := io.ReadAll(res.Body); !errors.Is(err, schwab.ErrResponseTooLarge) {
		t.Errorf("read past the limit: %v", err)
	}
}

// New's own http.Client, with none given, has a deadline; a redirect to a
// URL that is not https is refused, so the token is not sent in the clear.
func TestNewDefaultsAndRedirects(t *testing.T) {
	c, err := schwab.New(nil, schwab.StaticToken("t"))
	if err != nil {
		t.Fatal(err)
	}
	hc := schwab.HTTPClientOf(c)
	if hc.Timeout != schwab.DefaultTimeout || hc.CheckRedirect == nil {
		t.Errorf("Timeout %v, CheckRedirect set %v", hc.Timeout, hc.CheckRedirect != nil)
	}
	redirect := roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Scheme == "http" {
			t.Errorf("followed a redirect to %s", req.URL)
		}
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": {"http://api.schwabapi.com/x"}}, Body: http.NoBody, Request: req}, nil
	})
	c, err = schwab.New(&http.Client{Transport: redirect}, schwab.StaticToken("t"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetAccountNumbers(ctx); err == nil || !strings.Contains(err.Error(), "not https") {
		t.Errorf("a redirect to http: err = %v", err)
	}
	// The same when the client comes in as an option.
	c, err = schwab.New(nil, schwab.StaticToken("t"), schwab.WithHTTPClient(&http.Client{Transport: redirect}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetAccountNumbers(ctx); err == nil || !strings.Contains(err.Error(), "not https") {
		t.Errorf("a redirect to http, client as an option: err = %v", err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

type doer func(*http.Request) (*http.Response, error)

func (f doer) Do(req *http.Request) (*http.Response, error) { return f(req) }

// A refusal comes back as a response, whatever its body: the status, the
// correlation id and the raw body, never a decode error in their place
// (overlay patch 14).
func TestRefusalKeepsItsStatusAndBody(t *testing.T) {
	for _, body := range []string{`{"errors":[{"id":"not-a-uuid","status":"401"}]}`, `not json`, ``, `null`, `{"time":"2026-11-19T18:20:36+0000"}`} {
		refused := roundTrip(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusUnauthorized,
				Header:     http.Header{"Content-Type": {"application/json"}, "Schwab-Client-Correlid": {"corr-1"}},
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    req,
			}, nil
		})
		res, err := clientServing(t, refused).GetQuotesWithResponse(ctx, &schwab.GetQuotesParams{})
		if err != nil {
			t.Errorf("%q: %v", body, err)
			continue
		}
		if res.StatusCode() != http.StatusUnauthorized || string(res.Body) != body || schwab.CorrelID(res.HTTPResponse) != "corr-1" || res.JSON200 != nil {
			t.Errorf("%q: HTTP %d, body %q, correl %q", body, res.StatusCode(), res.Body, schwab.CorrelID(res.HTTPResponse))
		}
	}
}
