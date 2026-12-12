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
