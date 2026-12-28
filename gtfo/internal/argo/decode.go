// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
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

// address is a repository's or a server's as a person wrote it.
type address struct {
	// clean is it without the user, the password and the query a person may keep
	// in it. The user of an SSH address says nothing secret, and stays.
	clean string
	// secret: it has a user or a password. unclear: which of its parts is the
	// server can't be told, and clean is only its scheme.
	secret, unclear bool
}

// unclear is the rest of an address that can't be read without a doubt.
const unclear = "(an address that can't be read)"

var (
	// aServer is a server by its full name, with a port or without: a user and a
	// password that begin an address don't look like one.
	aServer = regexp.MustCompile(`^(?:localhost|(?:[\w-]*\x01[\w.\x01-]*)|(?:[A-Za-z0-9][\w-]*\.)+[A-Za-z][\w-]*|\d+\.\d+\.\d+\.\d+|\[[0-9A-Fa-f:.]+\])(?::(?:\d{1,5}|\x01))?$`)
	anyHost = regexp.MustCompile(`^(?:[\w.\x01-]+|\[[0-9A-Fa-f:.]+\])(?::(?:\d{1,5}|\x01))?$`)
	// aVersion and aDigest are what stands after an @ that is part of a path.
	aVersion = regexp.MustCompile(`^v?\d[\w.+-]*(?:=.*)?$`)
	aDigest  = regexp.MustCompile(`^sha\d+:\w+$`)
	aUser    = regexp.MustCompile(`^[\w.-]+$`)
)

// split takes an address apart. A password may hold any character that has a
// meaning in an address, for few people escape one: what is before the last @
// is the login, unless the @ is known to be part of the path.
func split(s string) address {
	s = strings.TrimSpace(s)
	scheme := schemeOf.FindString(s)
	rest := s[len(scheme):]
	end := func(s string) int {
		if i := strings.IndexAny(s, "/?#"); i >= 0 {
			return i
		}
		return len(s)
	}
	path := func(s string) string { return s[:end(strings.ReplaceAll(s, "/", "-"))] }
	server, tail := rest[:end(rest)], rest[end(rest):]
	isSSH := strings.Contains(strings.ToLower(scheme), "ssh") || scheme == "" && aUser.MatchString(server[:max(strings.LastIndex(server, "@"), 0)]) && strings.Contains(server, ":")
	login := ""
	if at := strings.LastIndex(server, "@"); at >= 0 {
		login, server = server[:at], server[at+1:]
	}
	if strings.Contains(tail, "@") && (scheme != "" || strings.ContainsAny(login+server, ":")) && !isSSH {
		inPath := strings.Split(path(tail), "@")[1:]
		all := func(is *regexp.Regexp) bool {
			for _, one := range inPath {
				if !is.MatchString(one) && !aDigest.MatchString(one) {
					return false
				}
			}
			return len(inPath) > 0 && !strings.Contains(tail[len(path(tail)):], "@")
		}
		switch isServer := aServer.MatchString(server); {
		case all(aDigest) && anyHost.MatchString(server), isServer && all(aVersion):
		case !isServer:
			at := strings.LastIndex(rest, "@")
			login, rest = rest[:at], rest[at+1:]
			server, tail = rest[:end(rest)], rest[end(rest):]
		default:
			return address{clean: scheme + unclear, secret: login != "" || strings.Contains(server, ":"), unclear: true}
		}
	}
	a := address{secret: login != ""}
	if name, password, has := strings.Cut(login, ":"); has {
		a.secret = strings.Trim(password, blanked) != ""
	} else if !strings.HasPrefix(strings.ToLower(scheme), "http") || strings.Trim(name, blanked) == "" {
		a.secret = false
	}
	if scheme != "" && !anyHost.MatchString(server) && (server != "" || !strings.EqualFold(scheme, "file://")) {
		return address{clean: scheme + unclear, secret: a.secret, unclear: true}
	}
	if isSSH && login != "" && aUser.MatchString(login) {
		login += "@"
	} else {
		login = ""
	}
	a.clean = scheme + login + server + path(tail)
	return a
}

// bare is an address without what may be secret in it.
func bare(s string) string { return split(s).clean }

var (
	addressIn = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s"<>` + "`" + `]*[^\s"<>` + "`" + `',.;:)\]}]`)
	userIn    = regexp.MustCompile(`[^\s"'/@:]*:[^\s"'/@][^\s"'@]*@`)
	// aRegistry is where a registry listens, and no password.
	aRegistry = regexp.MustCompile(`^(?:[A-Za-z0-9][\w-]*\.)+[\w-]+:[0-9]+/`)
	toBlank   = regexp.MustCompile(`\S*`)
)

// placeAsked is what a person fills in, which reads like an address's user.
const placeAsked = "=ENVIRONMENT@CLUSTER"

// scrubbed is a text for people without any password it quotes. It takes out
// what inText finds, and all of it.
func scrubbed(s string) string {
	if before, after, has := strings.Cut(s, placeAsked); has {
		return scrubbed(before) + placeAsked + scrubbed(after)
	}
	s = strings.ReplaceAll(addressIn.ReplaceAllStringFunc(s, bare), "@sha256:", "\x02sha256:")
	s = userIn.ReplaceAllStringFunc(s, func(m string) string {
		if aRegistry.MatchString(m) {
			return m
		}
		return ""
	})
	// Beside quotes a pattern may end within the password, so none of it stays.
	if plain := unquoted(s); plain != s && known.MatchString(plain) {
		return "(left out)"
	}
	s = strings.ReplaceAll(known.ReplaceAllString(s, "(left out)"), "\x02", "@")
	found := settings(s)
	slices.SortFunc(found, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	var out strings.Builder
	at := 0
	for _, f := range found {
		if f[1] <= at {
			continue
		}
		if f[0] >= at {
			out.WriteString(s[at:f[0]] + "(left out)")
		}
		// A value may go on after what looks like its end.
		at = f[1] + len(toBlank.FindString(s[f[1]:]))
	}
	return out.String() + s[at:]
}
