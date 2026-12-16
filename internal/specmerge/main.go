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
// value, except the few listed in sameMeaning, which differ only in wording
// or the portal's client id; the first spec's copy is kept for those. Any
// other clash stops the merge, so a newer spec cannot replace a type
// silently.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
)

// sameMeaning lists the components both specs define differently in wording
// only (checked 2026-12-16 against the 2026-01-22 specs): the correlation-id
// header's description and the oauth scheme's authorization URL, whose
// client_id is the portal's own.
var sameMeaning = map[string]bool{
	"headers/Schwab-Client-CorrelId": true,
	"securitySchemes/oauth":          true,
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
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var s map[string]any
	if err := d.Decode(&s); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func merge(specs []map[string]any) (map[string]any, error) {
	var host string
	paths := map[string]any{}
	components := map[string]any{}
	var tags []any
	seenTag := map[string]bool{}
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
			if _, dup := paths[full]; dup {
				return nil, fmt.Errorf("path %s is in two specs", full)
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
				if reflect.DeepEqual(prev, val) || sameMeaning[section+"/"+name] {
					continue
				}
				return nil, fmt.Errorf("components.%s.%s differs between the specs", section, name)
			}
		}
		tl, _ := s["tags"].([]any)
		for _, t := range tl {
			tm, _ := t.(map[string]any)
			name, _ := tm["name"].(string)
			if seenTag[name] {
				continue
			}
			seenTag[name] = true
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
	base = strings.TrimRight(u.Path, "/")
	if base == "" {
		return "", "", fmt.Errorf("server URL %q has no base path", raw)
	}
	return u.Scheme + "://" + u.Host, base, nil
}
