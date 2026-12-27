// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// credentialNames are what the name of a credential holds, as Bundt's outpost
// reads one. notCredential is how a name ends that only says where one is, or
// something about it.
var (
	credentialNames = []string{"password", "passwd", "secret", "token", "credential", "apikey", "privatekey"}
	notCredential   = []string{
		"name", "names", "ref", "refs", "existingsecret", "pullsecrets", "passwordkey", "tokenkey", "secretkeys", "file", "path", "url", "uri", "issuer", "audience",
		"ttl", "duration", "seconds", "expiry", "expiration", "enabled", "type", "kind", "length", "size", "policy", "class", "algorithm", "encoding", "namespace", "provider",
	}
	// aboutOne are the names below a credential's that say nothing secret.
	aboutOne = []string{"name", "key", "namespace", "annotations", "labels", "version", "apiversion", "optional", "items", "mode", "defaultmode", "group", "resource", "rotationpolicy"}

	// withPassword finds, in a text, a connection string with a password, a
	// private key, or a setting whose name is a credential's.
	withPassword = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s/:@]*:[^\s/@]+@|-----BEGIN [A-Z ]*PRIVATE KEY|(?:^|[\s{,;?&"'])[\w.-]*(?:password|passwd|pwd|secret|secret[_-]?key|api[_-]?key|token|private[_-]?key)["']?\s*[:=]\s*["']?[^\s"'${\[,;}]+`)
	// asArgument is an argument that has a credential in the one after it.
	asArgument = regexp.MustCompile(`(?i)^--?[\w-]*(?:password|passwd|secret|token|api-?key|private-?key)$`)
)

func readsLikeCredential(name string) bool {
	name = strings.NewReplacer("_", "", "-", "", ".", "").Replace(strings.ToLower(name))
	if strings.HasPrefix(name, "existingsecret") || slices.ContainsFunc(notCredential, func(w string) bool { return strings.HasSuffix(name, w) }) {
		return false
	}
	return slices.ContainsFunc(credentialNames, func(w string) bool { return strings.Contains(name, w) })
}

// isCredential reports whether a value may be a credential: by its name, by
// that of what it is in (below), or by its text.
func isCredential(name string, v any, below bool) bool {
	switch v := v.(type) {
	case string:
		return v != "" && (readsLikeCredential(name) || below && saysSecret(name) || withPassword.MatchString(v))
	case int, int64, float64:
		name = strings.ToLower(name)
		return strings.HasSuffix(name, "password") || strings.HasSuffix(name, "passwd") || below && name == "value"
	}
	return false
}

// saysSecret reports whether a name below a credential's may hold it.
func saysSecret(name string) bool {
	name = strings.ToLower(name)
	return !slices.Contains(aboutOne, name) && !slices.ContainsFunc(notCredential, func(w string) bool { return strings.HasSuffix(name, w) })
}

// inEnv is the name of an env entry whose value is written out and may be a
// credential.
func inEnv(v doc) string {
	if name, value := str(v["name"]), v["value"]; name != "" && value != nil && isCredential(name, value, false) {
		return name
	}
	return ""
}

// unmarkable stands for a key that no mark can name.
const unmarkable = "\x00"

// hide takes out of a chart's values each one that may be a password, and
// returns their paths, a list's index left out, as a mark names them. below:
// they are in one whose name is a credential's.
func hide(v any, at string, below bool) (hidden []string, err error) {
	where := strings.ReplaceAll(at, unmarkable, "*")
	switch v := v.(type) {
	case map[string]any:
		if name := inEnv(v); name != "" {
			return nil, fmt.Errorf("the entry %s of its value %s holds a password, and an item of a list can't be left out: give it by a Secret", name, where)
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			here := k
			if strings.ContainsAny(k, `.,[]" `) {
				here = unmarkable
			}
			if at != "" {
				here = at + "." + here
			}
			if !isCredential(k, v[k], below) {
				more, err := hide(v[k], here, readsLikeCredential(k) || below && saysSecret(k))
				if err != nil {
					return nil, err
				}
				hidden = append(hidden, more...)
				continue
			}
			if strings.Contains(here, unmarkable) {
				return nil, fmt.Errorf("its value %s may be a password, and a name with a dot in it can't be marked confidential: give it by a Secret", k)
			}
			delete(v, k)
			hidden = append(hidden, here)
		}
	case []any:
		for i, x := range v {
			after := i > 0 && asArgument.MatchString(str(v[i-1])) && str(x) != "" && !strings.HasPrefix(str(x), "$")
			if after || isCredential("", x, below) {
				return nil, fmt.Errorf("item %d of its value %s holds a password, and an item of a list can't be left out: give it by a Secret", i, where)
			}
			more, err := hide(x, at, below)
			if err != nil {
				return nil, err
			}
			hidden = append(hidden, more...)
		}
	}
	slices.Sort(hidden)
	return slices.Compact(hidden), nil
}

// copied is a value that shares nothing with another.
func copied(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := doc{}
		for k, x := range v {
			out[k] = copied(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = copied(x)
		}
		return out
	}
	return v
}

// written says where an object has what may be a password written out, "" for
// nowhere. A kind of External Secrets only names where each is.
func written(o doc) string {
	if strings.HasPrefix(str(o["apiVersion"]), "external-secrets.io/") {
		return ""
	}
	hidden, err := hide(copied(o), "", false)
	if err != nil {
		return err.Error()
	}
	return strings.Join(hidden, ", ")
}
