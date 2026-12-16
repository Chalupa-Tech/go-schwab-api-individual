package schwab_test

// Not generated. The transport New installs: the response-body limit and
// Schwab's "+0000" offsets, both tested through the generated client.

import (
	"context"
	"errors"
	"io"
	"net/http"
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
// or not; a body of exactly the limit is read.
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
}

// Order and transaction times with an offset written "+0000" decode (phase
// 42, D2), to the same instant.
func TestTransportAcceptsOffsetWithoutColon(t *testing.T) {
	body := `[{"orderId":1,
		"enteredTime":"2026-11-19T18:20:36+0000",
		"closeTime":"2026-11-19T13:20:36.123-0500",
		"tag":"text \"2026-11-19T18:20:36+0000\" inside",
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
	// A string that only contains a timestamp is left alone; one that is
	// exactly one gets the colon, whatever its field (NewTransport says so).
	if *o.Tag != `text "2026-11-19T18:20:36+0000" inside` {
		t.Errorf("tag changed to %q", *o.Tag)
	}
	if *o.DestinationLinkName != "2026-11-19T18:20:36+00:00" {
		t.Errorf("destinationLinkName %q", *o.DestinationLinkName)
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
