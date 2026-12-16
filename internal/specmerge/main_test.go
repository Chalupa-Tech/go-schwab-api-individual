package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func spec(server string, paths map[string]any, schemas map[string]any) map[string]any {
	return map[string]any{
		"servers":    []any{map[string]any{"url": server}},
		"security":   []any{map[string]any{"oauth": []any{}}},
		"paths":      paths,
		"components": map[string]any{"schemas": schemas},
	}
}

func TestMergePrefixesEachSpecsBasePath(t *testing.T) {
	a := spec("https://api.example.com/trader/v1", map[string]any{"/accounts": map[string]any{}}, map[string]any{"A": map[string]any{"type": "object"}})
	b := spec("https://api.example.com/marketdata/v1", map[string]any{"/quotes": map[string]any{}}, map[string]any{"B": map[string]any{"type": "object"}})
	m, err := merge([]map[string]any{a, b})
	if err != nil {
		t.Fatal(err)
	}
	paths := m["paths"].(map[string]any)
	for _, p := range []string{"/trader/v1/accounts", "/marketdata/v1/quotes"} {
		if _, ok := paths[p]; !ok {
			t.Errorf("path %s missing from %v", p, paths)
		}
	}
	if len(paths) != 2 {
		t.Errorf("paths %v", paths)
	}
	if got := m["servers"].([]any)[0].(map[string]any)["url"]; got != "https://api.example.com" {
		t.Errorf("server %v", got)
	}
	schemas := m["components"].(map[string]any)["schemas"].(map[string]any)
	if len(schemas) != 2 {
		t.Errorf("schemas %v", schemas)
	}
}

func TestMergeRefuses(t *testing.T) {
	ok := func(server string, schemas map[string]any) map[string]any {
		return spec(server, map[string]any{"/x" + server[len(server)-2:]: map[string]any{}}, schemas)
	}
	for name, c := range map[string]struct {
		specs []map[string]any
		want  string
	}{
		"a schema that differs": {
			[]map[string]any{
				ok("https://api.example.com/a/v1", map[string]any{"S": map[string]any{"type": "object"}}),
				ok("https://api.example.com/b/v1", map[string]any{"S": map[string]any{"type": "string"}}),
			},
			"components.schemas.S differs",
		},
		"an escaped base path": {
			[]map[string]any{ok("https://api.example.com/a%2Fb/v1", nil), ok("https://api.example.com/c/v1", nil)},
			"more than a host",
		},
		"a server with variables": {
			[]map[string]any{
				ok("https://api.example.com/a/v1", nil),
				func() map[string]any {
					s := ok("https://api.example.com/b/v1", nil)
					s["servers"].([]any)[0].(map[string]any)["variables"] = map[string]any{"v": map[string]any{"default": "x"}}
					return s
				}(),
			},
			"more than a host",
		},
		"two hosts": {
			[]map[string]any{
				ok("https://api.example.com/a/v1", map[string]any{"A": map[string]any{}}),
				ok("https://other.example.com/b/v1", map[string]any{"B": map[string]any{}}),
			},
			"server host",
		},
		"no base path": {
			[]map[string]any{ok("https://api.example.com/", map[string]any{"A": map[string]any{}})},
			"no base path",
		},
		"the same path twice": {
			[]map[string]any{
				spec("https://api.example.com/a/v1", map[string]any{"/x": map[string]any{}}, map[string]any{"A": map[string]any{}}),
				spec("https://api.example.com/a/v1", map[string]any{"/x": map[string]any{}}, map[string]any{"B": map[string]any{}}),
			},
			"are one route",
		},
		"one route with two parameter names": {
			[]map[string]any{
				spec("https://api.example.com/a/v1", map[string]any{"/x/{id}": map[string]any{}, "/x/{key}": map[string]any{}}, map[string]any{"A": map[string]any{}}),
			},
			"are one route",
		},
		"a PATCH operation": {
			[]map[string]any{
				spec("https://api.example.com/a/v1", map[string]any{"/x": map[string]any{"patch": map[string]any{}}}, map[string]any{"A": map[string]any{}}),
			},
			"PATCH operation",
		},
		"a header that differs beyond its wording": {
			[]map[string]any{
				withHeader(ok("https://api.example.com/a/v1", map[string]any{"A": map[string]any{}}), map[string]any{"description": "one", "schema": map[string]any{"type": "string"}}),
				withHeader(ok("https://api.example.com/b/v1", map[string]any{"B": map[string]any{}}), map[string]any{"description": "two", "schema": map[string]any{"type": "integer"}}),
			},
			"components.headers.Schwab-Client-CorrelId differs",
		},
		"an oauth scheme with another token URL": {
			[]map[string]any{
				withOAuth(ok("https://api.example.com/a/v1", map[string]any{"A": map[string]any{}}), "AAA", "https://api.example.com/v1/oauth/token"),
				withOAuth(ok("https://api.example.com/b/v1", map[string]any{"B": map[string]any{}}), "BBB", "https://evil.example.com/token"),
			},
			"components.securitySchemes.oauth differs",
		},
		"a tag defined twice differently": {
			[]map[string]any{
				withTag(ok("https://api.example.com/a/v1", map[string]any{"A": map[string]any{}}), "one"),
				withTag(ok("https://api.example.com/b/v1", map[string]any{"B": map[string]any{}}), "two"),
			},
			"defined twice differently",
		},
	} {
		_, err := merge(c.specs)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want one containing %q", name, err, c.want)
		}
	}
}

func withHeader(s map[string]any, h map[string]any) map[string]any {
	s["components"].(map[string]any)["headers"] = map[string]any{"Schwab-Client-CorrelId": h}
	return s
}

func withOAuth(s map[string]any, clientID, tokenURL string) map[string]any {
	s["components"].(map[string]any)["securitySchemes"] = map[string]any{"oauth": map[string]any{
		"type": "oauth2",
		"flows": map[string]any{"authorizationCode": map[string]any{
			"authorizationUrl": "https://api.example.com/v1/oauth/authorize?response_type=code&client_id=" + clientID + "&scope=readonly",
			"tokenUrl":         tokenURL,
			"scopes":           map[string]any{},
		}},
	}}
	return s
}

func withTag(s map[string]any, description string) map[string]any {
	s["tags"] = []any{map[string]any{"name": "Quotes", "description": description}}
	return s
}

// The two clashes the saved specs have are accepted, the first spec's copy
// kept: the header's wording, example and required, and the portal's
// client_id in the oauth authorization URL.
func TestMergeAcceptsTheListedClashes(t *testing.T) {
	a := spec("https://api.example.com/a/v1", map[string]any{"/x": map[string]any{}}, map[string]any{"A": map[string]any{}})
	b := spec("https://api.example.com/b/v1", map[string]any{"/y": map[string]any{}}, map[string]any{"B": map[string]any{}})
	withHeader(a, map[string]any{"description": "one", "schema": map[string]any{"type": "string"}})
	withHeader(b, map[string]any{"description": "two", "required": true, "schema": map[string]any{"type": "string", "example": "0a7f"}})
	withOAuth(a, "AAA", "https://api.example.com/v1/oauth/token")
	withOAuth(b, "BBB", "https://api.example.com/v1/oauth/token")
	m, err := merge([]map[string]any{a, b})
	if err != nil {
		t.Fatal(err)
	}
	// The first spec's copies, whole.
	for _, k := range []string{"headers/Schwab-Client-CorrelId", "securitySchemes/oauth"} {
		section, name, _ := strings.Cut(k, "/")
		got := m["components"].(map[string]any)[section].(map[string]any)[name]
		want := a["components"].(map[string]any)[section].(map[string]any)[name]
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s kept as %v, want the first spec's %v", k, got, want)
		}
	}
}

// read refuses a document the merge could not see whole, or whose
// references would point into the wrong document after it.
func TestReadRefuses(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"a key given twice":     {`{"openapi":"3.0.1","paths":{"/x":{},"/x":{"get":{}}}}`, "given twice"},
		"content after it":      {`{"openapi":"3.0.1","paths":{}} {"paths":{}}`, "content after"},
		"a reference elsewhere": {`{"openapi":"3.0.1","paths":{"/x":{"get":{"responses":{"200":{"$ref":"#/paths/~1y"}}}}}}`, "not a component"},
		"an operationRef":       {`{"openapi":"3.0.1","components":{"links":{"L":{"operationRef":"#/paths/~1x/get"}}}}`, "operationRef"},
		"a dangling reference":  {`{"openapi":"3.0.1","paths":{"/x":{"get":{"responses":{"200":{"$ref":"#/components/responses/R"}}}}}}`, "names no component"},
		"OpenAPI 3.1":           {`{"openapi":"3.1.0","paths":{}}`, "want 3.0.x"},
		"no version":            {`{"paths":{}}`, "want 3.0.x"},
	} {
		path := filepath.Join(t.TempDir(), "spec.json")
		if err := os.WriteFile(path, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := read(path)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want one containing %q", name, err, c.want)
		}
	}
	path := filepath.Join(t.TempDir(), "spec.json")
	if err := os.WriteFile(path, []byte(`{"openapi":"3.0.1","paths":{"/x":{"get":{"responses":{"200":{"$ref":"#/components/responses/R"}}}}},"components":{"responses":{"R":{"description":"r"}}}, "a":[{"k":1},{"k":2}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := read(path); err != nil {
		t.Errorf("a well-formed spec: %v", err)
	}
}
