package schwab

// Not generated. The guard New puts in front of every request, and what it
// does to every response.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// MaxResponseBody is the most of one response the client reads. Schwab's
// largest answers (a full price history, a wide option chain) are a few MB.
const MaxResponseBody int64 = 64 << 20

// ErrResponseTooLarge is the error of a response whose body is longer than
// MaxResponseBody, before or after its timestamps are rewritten. The
// generated client reads bodies whole (io.ReadAll), and this is what bounds
// them. A call returns it wrapped: test with errors.Is.
var ErrResponseTooLarge = errors.New("schwab: response body exceeds MaxResponseBody")

// ErrNotARead is the error of a request the client refused to send because
// it is not a GET without a body. The generated methods send only such
// requests; this stops a request editor from changing one.
var ErrNotARead = errors.New("schwab: the client sends only GET requests without a body")

// ErrNullBody is the error of a JSON response whose body is null: it would
// decode as an empty value of the expected type.
var ErrNullBody = errors.New("schwab: the JSON response body is null")

// readOnly is the doer New installs over the configured one, after every
// option: requests are checked when they are final, and responses are
// handled whichever http.Client sent them.
type readOnly struct{ next HttpRequestDoer }

func (d readOnly) Do(req *http.Request) (*http.Response, error) {
	if err := notARead(req); err != nil {
		return nil, err
	}
	res, err := d.next.Do(req)
	if res == nil {
		return nil, err
	}
	if err != nil {
		// A doer that returns a response with its error: the body is still
		// bounded, and nothing else is done to it.
		own := *res
		if res.Body != nil && res.Body != http.NoBody {
			own.Body = &limitedBody{rc: res.Body, left: MaxResponseBody, status: res.StatusCode}
		}
		return &own, err
	}
	return readResponse(res)
}

// notARead is ErrNotARead for a request that is not a GET without a body: no
// body, no length and no GetBody, from which a 307 or 308 would make one.
func notARead(req *http.Request) error {
	if req.Method != http.MethodGet || (req.Body != nil && req.Body != http.NoBody) || req.ContentLength != 0 || req.GetBody != nil {
		return fmt.Errorf("%w: %s %s", ErrNotARead, req.Method, req.URL.Redacted())
	}
	return nil
}

// readResponse bounds and normalises one response, returning a copy, never the
// response itself.
//
//   - Every body, success or error, is limited to MaxResponseBody: a longer one
//     fails the request with ErrResponseTooLarge, whose message names the
//     status.
//   - Only a 200's body is changed. A refusal's body is passed on as Schwab
//     sent it (bounded), so its status, headers and bytes reach the caller.
//   - A 200's JSON body (a Content-Type containing "json", in any case: the
//     generated parsers' own test) is read whole, and
//     its media type is written in lower case: the generated parsers look for
//     "json" case-sensitively. A body that is null fails with ErrNullBody.
//   - In a JSON body, the string value of a member named in dateTimeKeys that is
//     exactly a timestamp with a numeric offset written without a colon,
//     "2026-11-19T18:20:36+0000" (optionally with fractional seconds, and a
//     date that exists), gets the colon: "2026-11-19T18:20:36+00:00". Schwab
//     writes order and transaction times that way (phase 42, D2), and Go's
//     time.Time reads RFC 3339 only, so without it one such time fails the whole
//     response. The same instant is kept. Object keys, other members, and
//     strings with escapes are never changed.
func readResponse(res *http.Response) (*http.Response, error) {
	own := *res
	own.Header = res.Header.Clone()
	if res.Body == nil || res.Body == http.NoBody {
		return &own, nil
	}
	// The generated parsers decode a body whose Content-Type contains "json"
	// anywhere; the guard uses the same test, without regard to case, so
	// every body they decode has been through it.
	ct := res.Header.Get("Content-Type")
	if res.StatusCode != http.StatusOK || !strings.Contains(strings.ToLower(ct), "json") {
		own.Body = &limitedBody{rc: res.Body, left: MaxResponseBody, status: res.StatusCode}
		return &own, nil
	}
	// One byte past the limit tells a body of exactly the limit from a
	// longer one.
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxResponseBody+1))
	_ = res.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("HTTP %d: reading the body: %w", res.StatusCode, err)
	}
	if int64(len(b)) > MaxResponseBody {
		return nil, fmt.Errorf("HTTP %d: %w", res.StatusCode, ErrResponseTooLarge)
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return nil, ErrNullBody
	}
	b = colonOffsets(b)
	if int64(len(b)) > MaxResponseBody {
		return nil, fmt.Errorf("HTTP %d: %w", res.StatusCode, ErrResponseTooLarge)
	}
	if mt, params, err := mime.ParseMediaType(ct); err == nil {
		own.Header.Set("Content-Type", mime.FormatMediaType(mt, params))
	} else {
		own.Header.Set("Content-Type", strings.ToLower(ct))
	}
	own.Body = io.NopCloser(bytes.NewReader(b))
	own.ContentLength = int64(len(b))
	own.Header.Set("Content-Length", strconv.Itoa(len(b)))
	own.TransferEncoding = nil
	return &own, nil
}

// dateTimeKeys are the member names the generated types decode into a
// time.Time. dateTimeKeysOtherwise are those of them that some other type
// also uses for a string: a timestamp-shaped value there is rewritten too.
// TestDateTimeKeysAreTheGeneratedOnes holds both lists to schwab.gen.go, so a
// regeneration that adds or retypes one fails until they are updated.
var dateTimeKeys = map[string]bool{
	"cancelTime": true, "closeTime": true, "declarationDate": true, "divPayDate": true,
	"enteredTime": true, "exchangeCutoffTime": true, "expirationDate": true,
	"firstNoticeDate": true, "lastEarningsDate": true, "lastTradingDate": true,
	"maturityDate": true, "nextDivExDate": true, "nextDivPayDate": true,
	"purchaseCutoffTime": true, "redemptionCutoffTime": true, "releaseTime": true,
	"settlementDate": true, "time": true, "tradeDate": true,
}

var dateTimeKeysOtherwise = map[string]bool{"declarationDate": true, "expirationDate": true}

// compactOffset is a whole timestamp whose offset has no colon.
var compactOffset = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?[+-]\d{4}$`)

// colonOffsets rewrites, in a JSON document, the timestamps readResponse
// describes. It scans the document's strings itself, so it can tell a key
// from a value and the end of a string from an escaped quote. A document it
// cannot scan is returned as it is, for the decoder to refuse.
func colonOffsets(b []byte) []byte {
	var out []byte
	last := 0
	key := ""
	valueOfKey := false // the next value is the member named key
	for i := 0; i < len(b); i++ {
		c := b[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			continue
		}
		if c != '"' {
			valueOfKey = false
			continue
		}
		end, escaped := i+1, false
		for ; end < len(b) && b[end] != '"'; end++ {
			if b[end] == '\\' {
				escaped = true
				end++
			}
		}
		if end >= len(b) {
			return b
		}
		s := b[i+1 : end]
		next := end + 1
		for next < len(b) && (b[next] == ' ' || b[next] == '\t' || b[next] == '\n' || b[next] == '\r') {
			next++
		}
		switch {
		case !valueOfKey && next < len(b) && b[next] == ':':
			key, valueOfKey = "", true
			if !escaped {
				key = string(s)
			}
			i = next
			continue
		case valueOfKey && !escaped && dateTimeKeys[key]:
			if fixed, ok := withColon(s); ok {
				out = append(out, b[last:i+1]...)
				out = append(out, fixed...)
				last = end
			}
		}
		valueOfKey = false
		i = end
	}
	if out == nil {
		return b
	}
	return append(out, b[last:]...)
}

// withColon is s with a colon in its offset, when s is a timestamp of a date
// that exists with an offset written without one.
func withColon(s []byte) ([]byte, bool) {
	if !compactOffset.Match(s) {
		return nil, false
	}
	if _, err := time.Parse("2006-01-02T15:04:05.999999999-0700", string(s)); err != nil {
		return nil, false
	}
	n := len(s)
	fixed := make([]byte, 0, n+1)
	fixed = append(fixed, s[:n-2]...)
	fixed = append(fixed, ':')
	return append(fixed, s[n-2:]...), true
}

// limitedBody reads at most left bytes of rc, and fails rather than ending
// early: a body cut short would decode as a shorter answer. Any read error but
// io.EOF closes rc at once, because the generated code returns on a read
// error without closing the body.
type limitedBody struct {
	rc     io.ReadCloser
	left   int64
	closed bool
	status int // named in the error, which is all a caller gets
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
			return 0, fmt.Errorf("HTTP %d: %w", b.status, ErrResponseTooLarge)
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
