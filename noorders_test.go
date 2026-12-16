package schwab_test

// Not generated. The client holds read operations only (market-data phase
// 48): nothing in it can create, change, cancel or preview an order. Overlay
// action 0 removes every POST, PUT and DELETE before generation and
// oapi-codegen.yaml lists the read operations; these tests check the result.

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	schwab "github.com/Chalupa-Tech/go-schwab-api-individual"
)

// recorder answers every request with an empty JSON object and keeps it.
type recorder struct{ seen []*http.Request }

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.seen = append(r.seen, req)
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader("{}")),
		Request:    req,
	}, nil
}

// readOperations returns the operation ids oapi-codegen.yaml lists.
// readOperationCount is the number of read operations in Schwab's two specs
// (2026-01-22): 9 on the trader API, 10 on market data.
const readOperationCount = 19

func readOperations(t *testing.T) []string {
	t.Helper()
	f, err := os.Open("oapi-codegen.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var ids []string
	in := false
	item := regexp.MustCompile(`^\s+- (\w+)\s*(#.*)?$`)
	found := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.TrimSpace(line) == "include-operation-ids:":
			in, found = true, true
		case in && strings.HasPrefix(strings.TrimSpace(line), "#"):
		case in && item.MatchString(line):
			ids = append(ids, item.FindStringSubmatch(line)[1])
		case in && strings.HasPrefix(strings.TrimSpace(line), "-"):
			t.Fatalf("oapi-codegen.yaml: an operation line not read: %q", line)
		case in:
			in = false
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	// Every caller gets the full list or fails: a list read short would let
	// a coverage check pass with operations missing.
	if !found || len(ids) != readOperationCount {
		t.Fatalf("oapi-codegen.yaml: %d operations read under include-operation-ids, want %d", len(ids), readOperationCount)
	}
	return ids
}

// Every method of the generated client, called once, sends a GET, and the
// client has exactly the operations oapi-codegen.yaml lists.
func TestOnlyReadOperations(t *testing.T) {
	ids := readOperations(t)
	if len(ids) != 19 {
		t.Fatalf("oapi-codegen.yaml lists %d operations, want the 19 reads: %v", len(ids), ids)
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[strings.ToUpper(id[:1])+id[1:]] = true
	}

	rec := &recorder{}
	c, err := schwab.NewClient(schwab.BaseURL, schwab.WithHTTPClient(&http.Client{Transport: rec}))
	if err != nil {
		t.Fatal(err)
	}
	iface := reflect.TypeOf((*schwab.ClientInterface)(nil)).Elem()
	var got []string
	for i := 0; i < iface.NumMethod(); i++ {
		name := iface.Method(i).Name
		got = append(got, name)
		m := reflect.ValueOf(c).MethodByName(name)
		mt := m.Type()
		args := []reflect.Value{reflect.ValueOf(context.Background())}
		// Every argument after the context but the variadic editors gets
		// its zero value; a parameter struct is passed non-nil.
		for j := 1; j < mt.NumIn()-1; j++ {
			at := mt.In(j)
			if at.Kind() == reflect.Pointer {
				args = append(args, reflect.New(at.Elem()))
			} else {
				args = append(args, reflect.Zero(at))
			}
		}
		before := len(rec.seen)
		out := m.Call(args)
		if res, ok := out[0].Interface().(*http.Response); ok && res != nil {
			_ = res.Body.Close()
		}
		if !out[1].IsNil() {
			t.Errorf("%s: %v", name, out[1].Interface())
			continue
		}
		if len(rec.seen) == before {
			t.Errorf("%s sent no request", name)
			continue
		}
		for _, req := range rec.seen[before:] {
			if req.Method != http.MethodGet {
				t.Errorf("%s sent %s %s; the client must send GET only", name, req.Method, req.URL.Path)
			}
			if req.Body != nil && req.Body != http.NoBody {
				t.Errorf("%s sent a request body", name)
			}
		}
	}
	sort.Strings(got)
	var missing, extra []string
	for _, n := range got {
		if !want[n] {
			extra = append(extra, n)
		}
	}
	for n := range want {
		if !contains(got, n) {
			missing = append(missing, n)
		}
	}
	sort.Strings(missing)
	if len(extra) > 0 || len(missing) > 0 {
		t.Errorf("client operations differ from oapi-codegen.yaml: not listed %v, missing %v", extra, missing)
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// The generated code names no write operation, builds no request body and
// uses no HTTP method but GET.
func TestNoWriteOperationInGeneratedCode(t *testing.T) {
	src, err := os.ReadFile("schwab.gen.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, re := range []*regexp.Regexp{
		// The four order-entry operations of the 2026-01-22 specs, in any
		// case, and the order request body only they use.
		regexp.MustCompile(`(?i)placeOrder|replaceOrder|cancelOrder|previewOrder|\bOrderRequest\b`),
		// Any HTTP method but GET, as a constant or a literal.
		regexp.MustCompile(`http\.Method(Post|Put|Patch|Delete|Head|Options|Connect|Trace)\b`),
		regexp.MustCompile(`http\.NewRequest(WithContext)?\(\s*"`),
		// oapi-codegen's methods for an operation with a request body.
		regexp.MustCompile(`WithBody\(|RequestBody\b`),
	} {
		if loc := re.FindIndex(src); loc != nil {
			line := 1 + strings.Count(string(src[:loc[0]]), "\n")
			t.Errorf("schwab.gen.go:%d matches %s: %q", line, re, src[loc[0]:loc[1]])
		}
	}
	if n := strings.Count(string(src), "http.NewRequest(http.MethodGet,"); n != 19 {
		t.Errorf("schwab.gen.go builds %d GET requests, want 19", n)
	}
}
