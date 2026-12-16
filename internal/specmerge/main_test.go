package main

import (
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
			"in two specs",
		},
	} {
		_, err := merge(c.specs)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want one containing %q", name, err, c.want)
		}
	}
}

// The two clashes the saved specs have are accepted, the first spec's copy
// kept.
func TestMergeAcceptsTheListedClashes(t *testing.T) {
	a := spec("https://api.example.com/a/v1", map[string]any{"/x": map[string]any{}}, map[string]any{"A": map[string]any{}})
	b := spec("https://api.example.com/b/v1", map[string]any{"/y": map[string]any{}}, map[string]any{"B": map[string]any{}})
	a["components"].(map[string]any)["headers"] = map[string]any{"Schwab-Client-CorrelId": map[string]any{"description": "one"}}
	b["components"].(map[string]any)["headers"] = map[string]any{"Schwab-Client-CorrelId": map[string]any{"description": "two"}}
	m, err := merge([]map[string]any{a, b})
	if err != nil {
		t.Fatal(err)
	}
	h := m["components"].(map[string]any)["headers"].(map[string]any)["Schwab-Client-CorrelId"].(map[string]any)
	if h["description"] != "one" {
		t.Errorf("kept %v", h)
	}
}
