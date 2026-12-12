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

// Do returns a copy of the client's response, never the response itself, so
// the generated code's writes to it (a replaced Body) and the limit never
// reach a response a custom client keeps or hands out again.
func (c limitedClient) Do(req *http.Request) (*http.Response, error) {
	res, err := c.next.Do(req)
	if res == nil {
		return res, err
	}
	own := *res
	own.Header = res.Header.Clone()
	own.TransferEncoding = append([]string(nil), res.TransferEncoding...)
	if res.Body != nil && res.Body != http.NoBody {
		own.Body = &limitedBody{rc: res.Body, left: c.limit}
	}
	return &own, err
}

// limitedBody reads at most left bytes of rc, and fails rather than ending
// early: a body cut short would decode as a shorter answer. Any read error but
// io.EOF closes rc at once, because the generated code returns on a read error
// without closing the body.
type limitedBody struct {
	rc     io.ReadCloser
	left   int64
	closed bool
}

func (b *limitedBody) Read(p []byte) (int, error) {
	n, err := b.read(p)
	if err != nil && err != io.EOF {
		_ = b.Close()
	}
	return n, err
}

func (b *limitedBody) read(p []byte) (int, error) {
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

func (b *limitedBody) Close() error {
	if b.closed {
		return nil
	}
	b.closed = true
	return b.rc.Close()
}
