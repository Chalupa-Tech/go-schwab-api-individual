package hooks

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Chalupa-Tech/go-schwab-api-individual/internal/config"
)

type fixedClient struct{ body string }

func (c fixedClient) Do(req *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(c.body)), Request: req}, nil
}

func readThrough(t *testing.T, h *Hooks, body string) ([]byte, error) {
	t.Helper()
	cfg := h.SDKInit(config.SDKConfiguration{Client: fixedClient{body: body}})
	req, _ := http.NewRequest(http.MethodGet, "https://api.schwabapi.com/trader/v1/accounts", nil)
	res, err := cfg.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	return io.ReadAll(res.Body)
}

// A body up to the limit is read whole; one byte more is an error, not a
// shorter answer.
func TestBodyLimit(t *testing.T) {
	h := &Hooks{}
	h.registerSDKInitHook(bodyLimitHook{limit: 8})

	got, err := readThrough(t, h, "12345678")
	if err != nil || !bytes.Equal(got, []byte("12345678")) {
		t.Fatalf("body at the limit: %q, %v", got, err)
	}
	if _, err := readThrough(t, h, "123456789"); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("body past the limit: err = %v, want ErrResponseTooLarge", err)
	}
}

// The SDK's hooks bound bodies: New registers the limit.
func TestNewRegistersBodyLimit(t *testing.T) {
	cfg := New().SDKInit(config.SDKConfiguration{Client: fixedClient{}})
	lc, ok := cfg.Client.(limitedClient)
	if !ok || lc.limit != MaxResponseBody {
		t.Fatalf("SDK client = %T %+v, want the body limit of %d", cfg.Client, cfg.Client, MaxResponseBody)
	}
}

type closeCounter struct {
	io.Reader
	closes int
}

func (c *closeCounter) Close() error { c.closes++; return nil }

type responseClient struct{ res *http.Response }

func (c responseClient) Do(*http.Request) (*http.Response, error) { return c.res, nil }

// A body past the limit is closed when the read fails, without waiting for a
// Close the generated code never makes on that path; a later Close is a no-op.
func TestBodyLimit_ClosesBodyPastLimit(t *testing.T) {
	h := &Hooks{}
	h.registerSDKInitHook(bodyLimitHook{limit: 8})
	body := &closeCounter{Reader: strings.NewReader("123456789")}
	cfg := h.SDKInit(config.SDKConfiguration{Client: responseClient{res: &http.Response{StatusCode: http.StatusOK, Body: body}}})
	req, _ := http.NewRequest(http.MethodGet, "https://api.schwabapi.com/trader/v1/accounts", nil)
	res, err := cfg.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(res.Body); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("err = %v, want ErrResponseTooLarge", err)
	}
	if body.closes != 1 {
		t.Fatalf("body closed %d times after the failed read, want 1", body.closes)
	}
	_ = res.Body.Close()
	if body.closes != 1 {
		t.Fatalf("body closed %d times after Close, want 1", body.closes)
	}
}

// The client's own response is never changed, and an empty body is passed
// through as it is.
func TestBodyLimit_LeavesClientResponseAlone(t *testing.T) {
	h := &Hooks{}
	h.registerSDKInitHook(bodyLimitHook{limit: 8})
	req, _ := http.NewRequest(http.MethodGet, "https://api.schwabapi.com/trader/v1/accounts", nil)

	shared := &http.Response{StatusCode: http.StatusCreated, Body: io.NopCloser(strings.NewReader("ok"))}
	orig := shared.Body
	cfg := h.SDKInit(config.SDKConfiguration{Client: responseClient{res: shared}})
	if _, err := cfg.Client.Do(req); err != nil {
		t.Fatal(err)
	}
	if shared.Body != orig {
		t.Fatal("the client's response body was replaced")
	}
	shared.Header = http.Header{"X-Seen": {"client"}}
	res0, _ := cfg.Client.Do(req)
	res0.Header.Set("X-Seen", "sdk")
	if shared.Header.Get("X-Seen") != "client" {
		t.Fatal("a header write on the SDK's response reached the client's")
	}

	empty := &http.Response{StatusCode: http.StatusBadRequest, Body: http.NoBody}
	cfg = h.SDKInit(config.SDKConfiguration{Client: responseClient{res: empty}})
	res, err := cfg.Client.Do(req)
	if err != nil || res.Body != http.NoBody {
		t.Fatalf("NoBody not passed through: %v, %T", err, res.Body)
	}
	res.Body = io.NopCloser(strings.NewReader("")) // what the generated code does
	if empty.Body != http.NoBody {
		t.Fatal("a write to the SDK's response reached the client's")
	}
}

type failingBody struct{ closeCounter }

func (b *failingBody) Read([]byte) (int, error) { return 0, errors.New("gzip: invalid header") }

// A read that fails before the limit closes the body too.
func TestBodyLimit_ClosesBodyOnReadError(t *testing.T) {
	h := &Hooks{}
	h.registerSDKInitHook(bodyLimitHook{limit: 8})
	body := &failingBody{}
	cfg := h.SDKInit(config.SDKConfiguration{Client: responseClient{res: &http.Response{StatusCode: http.StatusOK, Body: body}}})
	req, _ := http.NewRequest(http.MethodGet, "https://api.schwabapi.com/trader/v1/accounts", nil)
	res, err := cfg.Client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(res.Body); err == nil {
		t.Fatal("the read error was lost")
	}
	if body.closes != 1 {
		t.Fatalf("body closed %d times after a read error, want 1", body.closes)
	}
}
