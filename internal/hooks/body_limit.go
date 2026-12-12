package hooks

// Not generated: Speakeasy creates registration.go once and never touches
// files it did not generate, so this hook survives a regeneration.

import (
	"errors"
	"io"
	"net/http"

	"github.com/Chalupa-Tech/go-schwab-api-individual/internal/config"
)

// MaxResponseBody is the most of one response the SDK reads. Schwab's largest
// answers (a full price history, a wide option chain) are a few MB.
const MaxResponseBody int64 = 64 << 20

// ErrResponseTooLarge is the read error of a response body longer than the
// limit: the SDK's generated code reads bodies whole (io.ReadAll in
// internal/utils), and this is what bounds them.
var ErrResponseTooLarge = errors.New("response body exceeds the SDK's limit")

// bodyLimitHook wraps the SDK's HTTP client so that every response body it
// returns, success or error, ends in ErrResponseTooLarge past limit bytes.
type bodyLimitHook struct{ limit int64 }

func (h bodyLimitHook) SDKInit(cfg config.SDKConfiguration) config.SDKConfiguration {
	if cfg.Client != nil {
		cfg.Client = limitedClient{next: cfg.Client, limit: h.limit}
	}
	return cfg
}

type limitedClient struct {
	next  config.HTTPClient
	limit int64
}

func (c limitedClient) Do(req *http.Request) (*http.Response, error) {
	res, err := c.next.Do(req)
	if res != nil && res.Body != nil {
		res.Body = &limitedBody{rc: res.Body, left: c.limit}
	}
	return res, err
}

// limitedBody reads at most left bytes of rc, and fails rather than ending
// early: a body cut short would decode as a shorter answer.
type limitedBody struct {
	rc   io.ReadCloser
	left int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left <= 0 {
		// One more byte tells a body of exactly the limit from a longer one.
		var one [1]byte
		n, err := b.rc.Read(one[:])
		if n > 0 {
			return 0, ErrResponseTooLarge
		}
		return 0, err
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.rc.Read(p)
	b.left -= int64(n)
	return n, err
}

func (b *limitedBody) Close() error { return b.rc.Close() }
