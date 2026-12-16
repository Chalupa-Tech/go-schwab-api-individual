// Command specmerge merges Schwab's two OpenAPI specs into one, for
// scripts/generate.sh. Not generated.
//
//	go run ./internal/specmerge -o merged.json docs/account-access.openapispec.json docs/market-data.openapispec.json
//
// Each spec names one server, https://api.schwabapi.com plus a base path
// (/trader/v1, /marketdata/v1). The merged spec has the one host as its
// server and every path prefixed with its own spec's base path, so the
// generated client reaches both APIs from one base URL and no operation can
// be sent to the other API's host.
//
// Components are merged by name. A name in both specs must hold the same
// value, except where sameMeaning lists the exact members allowed to differ;
// the first spec's copy is kept for those. Any other clash stops the merge,
// so a newer spec cannot replace a type silently.
//
// It also refuses what it cannot merge faithfully: a JSON key given twice, any
// content after the document, two paths that differ only in a parameter's
// name, a tag defined twice differently, a reference outside
// #/components/ (it would still point into the spec it came from), and an
// operation whose method is not GET, POST, PUT or DELETE (overlay action 0
// removes only those three writes).
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
)

// sameMeaning lists, for the components both specs define differently
// (checked 2026-12-16 against the 2026-01-22 specs), the members that may
// differ: dotted paths into the component. Any other difference stops the
// merge.
//
//   - The correlation-id response header: its description and example, and
//     required, which only the market-data spec sets. The generated client
//     reads the header as optional either way (it never fails a response on
//     it), so the account spec's copy, kept, says what the client does.
//   - The oauth scheme: the client_id in its authorization URL, the portal's
//     own for each API. The client sends tokens and runs no OAuth flow.
var sameMeaning = map[string][]string{
	"headers/Schwab-Client-CorrelId": {"description", "example", "schema.example", "required"},
	"securitySchemes/oauth":          {"flows.authorizationCode.authorizationUrl?client_id"},
}

// sameExcept reports whether a and b are equal once the members listed are
// removed from both. A member "x.y?q" is query parameter q of the URL at x.y.
func sameExcept(a, b any, allowed []string) bool {
	a, b = clone(a), clone(b)
	for _, m := range allowed {
		path, query, isQuery := strings.Cut(m, "?")
		for _, v := range []any{a, b} {
			parts := strings.Split(path, ".")
			obj, _ := v.(map[string]any)
			for _, p := range parts[:len(parts)-1] {
				obj, _ = obj[p].(map[string]any)
			}
			if obj == nil {
				continue
			}
			last := parts[len(parts)-1]
			if !isQuery {
				delete(obj, last)
				continue
			}
			s, _ := obj[last].(string)
			u, err := url.Parse(s)
			if err != nil {
				continue
			}
			q, err := url.ParseQuery(u.RawQuery)
			if err != nil {
				continue // compared as written
			}
			q.Del(query)
			u.RawQuery = q.Encode()
			obj[last] = u.String()
		}
	}
	return reflect.DeepEqual(a, b)
}

// clone copies a decoded JSON value, so removing members changes no spec.
func clone(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = clone(e)
		}
		return m
	case []any:
		s := make([]any, len(x))
		for i, e := range x {
			s[i] = clone(e)
		}
		return s
	}
	return v
}

func main() {
	out := flag.String("o", "", "output file")
	flag.Parse()
	if *out == "" || flag.NArg() < 2 {
		fmt.Fprintln(os.Stderr, "usage: specmerge -o merged.json spec.json spec.json...")
		os.Exit(2)
	}
	var specs []map[string]any
	for _, path := range flag.Args() {
		s, err := read(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		specs = append(specs, s)
	}
	merged, err := merge(specs)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	b, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func read(path string) (map[string]any, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := noDuplicateKeys(b); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var s map[string]any
	if err := d.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, fmt.Errorf("%s: content after the document", path)
	}
	// The merge writes OpenAPI 3.0.3; a 3.1 schema (type: [string, "null"])
	// would be invalid there.
	if v, _ := s["openapi"].(string); !strings.HasPrefix(v, "3.0.") {
		return nil, fmt.Errorf("%s: OpenAPI %q, want 3.0.x", path, v)
	}
	if err := onlyComponentRefs(s, "", s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

// noDuplicateKeys refuses a JSON document in which an object gives one key
// twice: decoding keeps the last, and the merge would never see the first.
func noDuplicateKeys(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	type frame struct {
		object bool
		keys   map[string]bool
		key    bool // the next token in this object is a key
	}
	var stack []*frame
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if top != nil && top.object && top.key {
			if delim, ok := tok.(json.Delim); ok && delim == '}' {
				stack = stack[:len(stack)-1]
				continue
			}
			k := tok.(string)
			if top.keys[k] {
				return fmt.Errorf("key %q given twice in one object", k)
			}
			top.keys[k] = true
			top.key = false
			continue
		}
		if top != nil && top.object {
			top.key = true // this token is the member's value
		}
		switch tok {
		case json.Delim('{'):
			stack = append(stack, &frame{object: true, keys: map[string]bool{}, key: true})
		case json.Delim('['):
			stack = append(stack, &frame{})
		case json.Delim(']'):
			stack = stack[:len(stack)-1]
		}
	}
}

// onlyComponentRefs refuses a reference the merge would leave pointing into
// the wrong document: every $ref must name a component (components keep
// their names), and an operationRef is refused outright.
func onlyComponentRefs(doc map[string]any, at string, v any) error {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if k == "operationRef" {
				return fmt.Errorf("%s: an operationRef, which the merge would leave stale", at)
			}
			if k == "$ref" {
				ref, _ := e.(string)
				if !strings.HasPrefix(ref, "#/components/") {
					return fmt.Errorf("%s: $ref %q is not a component of this document", at, ref)
				}
				// Resolved in its own document: after the merge a name that
				// only the other spec defines would resolve there instead.
				if !resolves(doc, ref) {
					return fmt.Errorf("%s: $ref %q names no component of this document", at, ref)
				}
				continue
			}
			if err := onlyComponentRefs(doc, at+"/"+k, e); err != nil {
				return err
			}
		}
	case []any:
		for i, e := range x {
			if err := onlyComponentRefs(doc, fmt.Sprintf("%s/%d", at, i), e); err != nil {
				return err
			}
		}
	}
	return nil
}

// resolves reports whether a local JSON pointer ("#/components/schemas/X")
// names a member of doc.
func resolves(doc map[string]any, ref string) bool {
	var at any = doc
	for _, seg := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
		seg = strings.ReplaceAll(strings.ReplaceAll(seg, "~1", "/"), "~0", "~")
		m, ok := at.(map[string]any)
		if !ok {
			return false
		}
		if at, ok = m[seg]; !ok {
			return false
		}
	}
	return true
}

// otherMethods are the operations overlay action 0 does not remove.
var otherMethods = []string{"patch", "head", "options", "trace"}

// routeParam is a path template's parameter, so /a/{x} and /a/{y} compare
// as one route.
var routeParam = regexp.MustCompile(`\{[^}]*\}`)

func merge(specs []map[string]any) (map[string]any, error) {
	var host string
	paths := map[string]any{}
	components := map[string]any{}
	var tags []any
	seenTag := map[string]any{}
	routes := map[string]string{}
	var security any
	for i, s := range specs {
		h, base, err := server(s)
		if err != nil {
			return nil, fmt.Errorf("spec %d: %w", i+1, err)
		}
		if host == "" {
			host = h
		} else if h != host {
			return nil, fmt.Errorf("spec %d: server host %s, the first spec's is %s", i+1, h, host)
		}
		if i == 0 {
			security = s["security"]
		} else if !reflect.DeepEqual(s["security"], security) {
			return nil, fmt.Errorf("spec %d: top-level security differs from the first spec's", i+1)
		}
		ps, _ := s["paths"].(map[string]any)
		if len(ps) == 0 {
			return nil, fmt.Errorf("spec %d: no paths", i+1)
		}
		for p, item := range ps {
			full := base + p
			route := routeParam.ReplaceAllString(full, "{}")
			if prev, dup := routes[route]; dup {
				return nil, fmt.Errorf("paths %s and %s are one route", prev, full)
			}
			routes[route] = full
			ops, _ := item.(map[string]any)
			for _, m := range otherMethods {
				if _, ok := ops[m]; ok {
					return nil, fmt.Errorf("%s has a %s operation, which overlay action 0 does not remove", full, strings.ToUpper(m))
				}
			}
			paths[full] = item
		}
		cs, _ := s["components"].(map[string]any)
		for section, v := range cs {
			entries, ok := v.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("spec %d: components.%s is not an object", i+1, section)
			}
			dst, _ := components[section].(map[string]any)
			if dst == nil {
				dst = map[string]any{}
				components[section] = dst
			}
			for name, val := range entries {
				prev, dup := dst[name]
				if !dup {
					dst[name] = val
					continue
				}
				if reflect.DeepEqual(prev, val) || sameExcept(prev, val, sameMeaning[section+"/"+name]) {
					continue
				}
				return nil, fmt.Errorf("components.%s.%s differs between the specs", section, name)
			}
		}
		tl, _ := s["tags"].([]any)
		for _, t := range tl {
			tm, _ := t.(map[string]any)
			name, _ := tm["name"].(string)
			if prev, ok := seenTag[name]; ok {
				if !reflect.DeepEqual(prev, t) {
					return nil, fmt.Errorf("tag %q is defined twice differently", name)
				}
				continue
			}
			seenTag[name] = t
			tags = append(tags, t)
		}
	}
	for _, v := range components {
		if len(v.(map[string]any)) == 0 {
			return nil, errors.New("an empty components section")
		}
	}
	return map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "Schwab Trader API (Accounts and Trading, Market Data)",
			"version":     "1.0.0",
			"description": "Schwab's two Trader API specs merged by internal/specmerge: every path carries its API's base path.",
		},
		"servers":    []any{map[string]any{"url": host}},
		"security":   security,
		"tags":       tags,
		"paths":      paths,
		"components": components,
	}, nil
}

// server splits a spec's single server URL into its host and base path.
func server(s map[string]any) (host, base string, err error) {
	list, _ := s["servers"].([]any)
	if len(list) != 1 {
		return "", "", fmt.Errorf("%d servers, want exactly one", len(list))
	}
	m, _ := list[0].(map[string]any)
	raw, _ := m["url"].(string)
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", "", fmt.Errorf("server URL %q is not an https URL", raw)
	}
	if u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.User != nil || len(m) != 1 {
		return "", "", fmt.Errorf("server %q has more than a host and a plain base path (escapes, a query, variables)", raw)
	}
	base = strings.TrimRight(u.Path, "/")
	if base == "" {
		return "", "", fmt.Errorf("server URL %q has no base path", raw)
	}
	return u.Scheme + "://" + u.Host, base, nil
}
