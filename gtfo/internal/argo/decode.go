// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"sigs.k8s.io/yaml"
)

// decode reads a text as Helm, Argo CD and Kubernetes do: YAML 1.1, in which no
// is false and a date is a text, by way of JSON, in which each key is a text.
func decode(text []byte) (any, error) {
	b, err := yaml.YAMLToJSON(text)
	if err != nil {
		return nil, fmt.Errorf("it is no YAML%s", lineOf(err))
	}
	in := json.NewDecoder(bytes.NewReader(b))
	in.UseNumber()
	var v any
	if err := in.Decode(&v); err != nil {
		return nil, fmt.Errorf("it is no YAML")
	}
	return numbers(v), nil
}

var atLine = regexp.MustCompile(`line \d+`)

// lineOf is where an error is. The rest of its text may quote a value.
func lineOf(err error) string {
	if at := atLine.FindString(err.Error()); at != "" {
		return ": " + at
	}
	return ""
}

// numbers has each whole number as one, and any other as a float.
func numbers(v any) any {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			v[k] = numbers(x)
		}
	case []any:
		for i, x := range v {
			v[i] = numbers(x)
		}
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		if f, err := v.Float64(); err == nil {
			return f
		}
		return v.String()
	}
	return v
}

// decodeMap reads a text that holds a map, or nothing.
func decodeMap(text []byte) (doc, error) {
	v, err := decode(text)
	if err != nil || v == nil {
		return doc{}, err
	}
	d, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("it is no map")
	}
	return d, nil
}

// texts are the documents of a text: a line that starts with --- begins one.
func texts(text []byte) []string {
	out := []string{""}
	for line := range strings.Lines(string(text)) {
		// A directive belongs to the document after it.
		if out[len(out)-1] != "" && strings.HasPrefix(out[len(out)-1], "%") && !strings.Contains(out[len(out)-1], "\n---") {
			out[len(out)-1] += line
			continue
		}
		if rest, starts := strings.CutPrefix(line, "---"); starts && (strings.TrimSpace(rest) == "" || rest[0] == ' ' || rest[0] == '\t') {
			out = append(out, rest)
			continue
		}
		out[len(out)-1] += line
	}
	return out
}

// readDocs reads the documents of a text; a List's items stand for it.
func readDocs(text []byte) ([]doc, error) {
	var out []doc
	for _, one := range texts(text) {
		v, err := decode([]byte(one))
		if err != nil {
			return out, err
		}
		out = append(out, opened(v)...)
	}
	return out, nil
}

func opened(v any) []doc {
	d, ok := v.(map[string]any)
	if !ok || len(d) == 0 {
		return nil
	}
	items, isList := d["items"].([]any)
	if !strings.HasSuffix(str(d["kind"]), "List") || !isList {
		return []doc{d}
	}
	var out []doc
	for _, item := range items {
		out = append(out, opened(item)...)
	}
	return out
}

var schemeOf = regexp.MustCompile(`^(?i)[a-z][a-z0-9+.-]*://`)

// bare is an address without the user, the password and the query a person may
// keep in it. The user of an SSH address says nothing secret, and stays.
func bare(address string) string {
	address = strings.TrimSpace(address)
	scheme := schemeOf.FindString(address)
	rest, _, _ := strings.Cut(address[len(scheme):], "?")
	rest, _, _ = strings.Cut(rest, "#")
	host, _, _ := strings.Cut(rest, "/")
	at := strings.LastIndex(host, "@")
	// A slash in a password that nobody escaped: what is before it is no port.
	if _, port, has := strings.Cut(host, ":"); at < 0 && has && scheme != "" && strings.Trim(port, "0123456789") != "" {
		at = strings.LastIndex(rest, "@")
	}
	if at < 0 {
		return scheme + rest
	}
	user, rest := rest[:at], rest[at+1:]
	isSSH := strings.Contains(strings.ToLower(scheme), "ssh") || scheme == "" && strings.Contains(rest, ":")
	if isSSH && !strings.Contains(user, ":") {
		return scheme + user + "@" + rest
	}
	return scheme + rest
}

var (
	addressIn = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s"',]+`)
	userIn    = regexp.MustCompile(`[^\s"'/@:]*:[^\s"'/@][^\s"'@]*@`)
	// aPort is where a registry listens, and no password.
	aPort = regexp.MustCompile(`^[^:]*:[0-9]+/`)
)

// placeAsked is what a person fills in, which reads like an address's user.
const placeAsked = "=ENVIRONMENT@CLUSTER"

// scrubbed is a text for people without any password it quotes.
func scrubbed(s string) string {
	parts := strings.Split(s, placeAsked)
	for i, one := range parts {
		one = userIn.ReplaceAllStringFunc(addressIn.ReplaceAllStringFunc(one, bare), func(m string) string {
			if aPort.MatchString(m) {
				return m
			}
			return ""
		})
		parts[i] = setting.ReplaceAllStringFunc(known.ReplaceAllString(one, "(left out)"), func(m string) string {
			if found := setting.FindStringSubmatch(m); harmless(found[1], found[2]) || !readsLikeCredential(found[1]) {
				return m
			}
			return " (left out)"
		})
	}
	return strings.Join(parts, placeAsked)
}
