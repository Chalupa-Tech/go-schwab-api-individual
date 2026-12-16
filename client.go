package schwab

// Not generated. schwab.gen.go is; see scripts/generate.sh.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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

// New returns a client for every read operation of Schwab's Trader API.
//
// Requests go through a copy of hc (http.DefaultClient's settings when nil)
// whose transport is wrapped by NewTransport, so every response body is
// limited to MaxResponseBody and its "+0000" offsets are read as RFC 3339.
// hc itself is not changed. Each request carries "Authorization: Bearer"
// with the token from token; a nil token means hc authenticates every
// request itself (an oauth2.Transport, say), and New sends no header. Options
// are applied after these, so WithBaseURL points the client at a test server.
func New(hc *http.Client, token TokenSource, opts ...ClientOption) (*ClientWithResponses, error) {
	own := &http.Client{}
	if hc != nil {
		*own = *hc
	}
	own.Transport = NewTransport(own.Transport)
	all := []ClientOption{WithHTTPClient(own)}
	if token != nil {
		all = append(all, WithRequestEditorFn(bearer(token)))
	}
	return NewClientWithResponses(BaseURL, append(all, opts...)...)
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
