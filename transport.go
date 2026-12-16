package schwab

// Not generated.

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// MaxResponseBody is the most of one response the client reads. Schwab's
// largest answers (a full price history, a wide option chain) are a few MB.
const MaxResponseBody int64 = 64 << 20

// ErrResponseTooLarge is the error of a response whose body is longer than
// MaxResponseBody. The generated client reads bodies whole (io.ReadAll), and
// this is what bounds them. A call returns it wrapped: test with errors.Is.
var ErrResponseTooLarge = errors.New("schwab: response body exceeds MaxResponseBody")

// NewTransport wraps base (http.DefaultTransport when nil) for Schwab's
// responses. New uses it; use it directly only to build a client by hand.
//
//   - Every response body, success or error, is limited to MaxResponseBody:
//     a longer one fails the request with ErrResponseTooLarge.
//   - A JSON body is read before it is returned, and every string in it that is
//     exactly a timestamp with a numeric offset written without a colon,
//     "2026-11-19T18:20:36+0000" (optionally with fractional seconds), gets
//     the colon, "2026-11-19T18:20:36+00:00". Schwab writes order and
//     transaction times that way (phase 42, D2), and Go's time.Time reads RFC
//     3339 only, so without it one such time fails the whole response. The
//     same instant is kept. Any JSON string of exactly that form changes,
//     whether or not the spec types it date-time.
func NewTransport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return transport{base: base}
}

type transport struct{ base http.RoundTripper }

func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.base.RoundTrip(req)
	if res == nil || err != nil {
		return res, err
	}
	// A copy, never the response itself, so the replaced body never reaches
	// a response the base transport keeps or hands out again.
	own := *res
	own.Header = res.Header.Clone()
	if res.Body == nil || res.Body == http.NoBody {
		return &own, nil
	}
	if !isJSON(res.Header.Get("Content-Type")) {
		own.Body = &limitedBody{rc: res.Body, left: MaxResponseBody}
		return &own, nil
	}
	// One byte past the limit tells a body of exactly the limit from a
	// longer one.
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxResponseBody+1))
	_ = res.Body.Close()
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > MaxResponseBody {
		return nil, ErrResponseTooLarge
	}
	b = colonOffsets(b)
	own.Body = io.NopCloser(bytes.NewReader(b))
	own.ContentLength = int64(len(b))
	own.Header.Set("Content-Length", strconv.Itoa(len(b)))
	own.TransferEncoding = nil
	return &own, nil
}

func isJSON(contentType string) bool {
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return mt == "application/json" || strings.HasSuffix(mt, "+json")
}

// offsetWithoutColon matches a whole JSON string holding a timestamp whose
// offset has no colon. The quotes are part of the match, so a string that
// only contains such a timestamp, or one inside an escaped quote, is left
// alone.
var offsetWithoutColon = regexp.MustCompile(`"(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?)([+-]\d{2})(\d{2})"`)

func colonOffsets(b []byte) []byte {
	if !offsetWithoutColon.Match(b) {
		return b
	}
	return offsetWithoutColon.ReplaceAll(b, []byte(`"$1$2:$3"`))
}

// limitedBody reads at most left bytes of rc, and fails rather than ending
// early: a body cut short would decode as a shorter answer. Any read error but
// io.EOF closes rc at once, because the generated code returns on a read
// error without closing the body.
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
