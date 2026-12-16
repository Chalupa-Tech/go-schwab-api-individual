package schwab

// Not generated. schwab.gen.go is; see scripts/generate.sh.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"
)

// BaseURL is the host both of Schwab's APIs share. Every generated path
// already carries its API's base path (/trader/v1 or /marketdata/v1), so one
// client reaches both.
const BaseURL = "https://api.schwabapi.com"

// TokenSource returns the OAuth access token to send with a request. The
// client keeps no token of its own: obtaining and refreshing one (Schwab's
// authorization code flow; access tokens last 30 minutes) is the caller's.
type TokenSource func(ctx context.Context) (string, error)

// StaticToken is a TokenSource that always returns token.
func StaticToken(token string) TokenSource {
	return func(context.Context) (string, error) { return token, nil }
}

// DefaultTimeout bounds one call, the response body included, when New is
// given no http.Client.
const DefaultTimeout = 60 * time.Second

// New returns a client for every read operation of Schwab's Trader API. It
// is the client's only supported constructor: the generated NewClient and
// NewClientWithResponses have none of what follows.
//
// Requests go through a copy of hc; hc itself is not changed. With hc nil,
// the copy is of http.DefaultClient with a Timeout of DefaultTimeout. A copy
// with no CheckRedirect follows a redirect only to https, so a token is never
// sent in the clear.
//
// Each request carries "Authorization: Bearer" with the token from token; a
// nil token means hc authenticates every request itself (an oauth2.Transport,
// say), and New sends no header. Options are applied after these, so
// WithBaseURL points the client at a test server.
//
// Whatever the options, every request then passes one guard before it is
// sent, which no option or request editor can replace: a request that is not
// a GET, or has a body, fails with ErrNotARead, and so does every redirect hop
// (checked after the client's own CheckRedirect); and every response is bounded
// and normalised (readResponse): its body is at most MaxResponseBody, a JSON
// body's media type is written in lower case, a JSON body that is null fails
// with ErrNullBody, and its timestamps with an offset written "+0000" are read
// as RFC 3339.
func New(hc *http.Client, token TokenSource, opts ...ClientOption) (*ClientWithResponses, error) {
	own := *http.DefaultClient
	if hc != nil {
		own = *hc
	} else {
		own.Timeout = DefaultTimeout
	}
	all := []ClientOption{WithHTTPClient(&own)}
	if token != nil {
		all = append(all, WithRequestEditorFn(bearer(token)))
	}
	c, err := NewClientWithResponses(BaseURL, append(all, opts...)...)
	if err != nil {
		return nil, err
	}
	inner, ok := c.ClientInterface.(*Client)
	if !ok {
		return nil, errors.New("schwab: the generated client is not a *Client")
	}
	// The client the options leave, New's own or a caller's, gets the redirect
	// check on a copy: a WithHTTPClient option cannot drop it.
	if hc, ok := inner.Client.(*http.Client); ok {
		cp := *hc
		cp.CheckRedirect = guardedRedirect(hc.CheckRedirect)
		inner.Client = readOnly{&cp}
	} else {
		inner.Client = readOnly{inner.Client}
	}
	return c, nil
}

// guardedRedirect checks every hop of a redirect as the first request is,
// after the client's own policy (httpsOnly when it has none) has run: a 307
// or 308, or a policy that edits the request, cannot turn a read into
// anything else, or send the token over http.
func guardedRedirect(policy func(*http.Request, []*http.Request) error) func(*http.Request, []*http.Request) error {
	if policy == nil {
		policy = httpsOnly
	}
	return func(req *http.Request, via []*http.Request) error {
		if err := policy(req, via); err != nil {
			return err
		}
		return notARead(req)
	}
}

// httpsOnly follows at most 10 redirects (net/http's default), and none to
// a URL that is not https.
func httpsOnly(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("schwab: stopped after 10 redirects")
	}
	if req.URL.Scheme != "https" {
		return fmt.Errorf("schwab: refused a redirect to %s, which is not https", req.URL.Redacted())
	}
	return nil
}

func bearer(token TokenSource) RequestEditorFn {
	return func(ctx context.Context, req *http.Request) error {
		t, err := token(ctx)
		if err != nil {
			return fmt.Errorf("schwab: access token: %w", err)
		}
		if t == "" {
			return errors.New("schwab: the TokenSource returned an empty access token")
		}
		req.Header.Set("Authorization", "Bearer "+t)
		return nil
	}
}

// Ptr returns a pointer to v, for the optional (pointer) fields of the
// generated parameter types: &GetChainParams{Symbol: "SPY", StrikeCount: schwab.Ptr(30)}.
func Ptr[T any](v T) *T { return &v }

// CorrelID returns the Schwab-Client-CorrelId header of a response, the id
// Schwab support asks for about a failed request; empty when res is nil or
// carries none.
func CorrelID(res *http.Response) string {
	if res == nil {
		return ""
	}
	return res.Header.Get("Schwab-Client-CorrelId")
}
