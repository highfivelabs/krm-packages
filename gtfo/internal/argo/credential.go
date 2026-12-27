// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"encoding/base64"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// credentialNames are what the name of a credential holds. notCredential is how
// a name ends that only says where one is, or something about it.
var (
	credentialNames = []string{
		"password", "passwd", "passphrase", "secret", "token", "credential", "privatekey", "apikey", "accesskey", "accountkey", "signingkey", "encryptionkey",
		"licensekey", "masterkey", "sessionkey", "sharedkey", "authkey", "jwtkey", "hmackey", "sshkey", "deploykey", "storagekey", "servicekey", "connectionstring",
	}
	// credentialWords are those only as a word of their own: bypass has none.
	credentialWords = []string{"pass", "pwd", "pw"}
	notCredential   = []string{
		"name", "names", "ref", "refs", "existingsecret", "pullsecrets", "secretkeys", "file", "path", "url", "uri", "endpoint", "issuer", "audience", "audiences",
		"ttl", "duration", "seconds", "minutes", "interval", "timeout", "expiry", "expiration", "enabled", "disabled", "login", "type", "kind", "length", "size", "limit", "count", "policy",
		"class", "algorithm", "encoding", "namespace", "provider", "authsecret", "authtlssecret",
	}
	// aboutOne are the names below a credential's that say nothing secret.
	aboutOne = []string{
		"name", "namespace", "annotations", "labels", "version", "apiversion", "optional", "items", "mode", "defaultmode", "group", "resource", "rotationpolicy",
		"username", "user", "email", "host", "port", "database",
	}

	// known finds, in a text, a credential by its own form: an address with a
	// password, a private key, a token of a service that marks its own.
	known = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://[^\s/:@]*:[^\s@]+@|https?://[^\s/@]+@|[^\s:@/]+:[^\s@]+@(?:tcp|udp|unix)\(|-----BEGIN [A-Z ]*PRIVATE KEY` +
		`|hooks\.slack\.com/services/\S|discord(?:app)?\.com/api/webhooks/\S|\b(?:gh[oprsu]_|github_pat_|glpat-|xox[abeprs]-|sk_live_|rk_live_)\w|\beyJ[\w-]+\.eyJ[\w-]+\.` +
		`|authorization["']?\s*[:=]\s*["']?(?:basic|bearer|token)\s+\S|^\s*(?:basic|bearer)\s+\S+\s*$|"auth"\s*:\s*"[^"]|<[\w.:-]*(?:password|passwd|passphrase|secret|token)>[^<\s]` +
		`|(?m:^\s*(?:requirepass|masterauth)\s+\S)|\blogin\s+\S+\s+password\s+\S`)
	// setting finds what a text sets, for the names of credentials.
	setting = regexp.MustCompile(`(?i)(?:^|[\s{,;?&"'<-])((?:[\w.-]*(?:password|passwd|passphrase|pwd|secret|secret[_-]?key|token|(?:api|access|account|private|signing|encryption|license)[_-]?key))|(?:[\w.-]*[_.-])?pass)["']?\s*[:=]\s*["']?([^\s"',;}&]+)`)
	// packed is the start of a PEM text in base64.
	packed = regexp.MustCompile(`LS0tLS1CRUdJTi[A-Za-z0-9+/]+`)
	// asArgument is an argument that has a credential in the one after it.
	asArgument = regexp.MustCompile(`(?i)^--?[\w-]*(?:password|passwd|passphrase|pass|secret|token|api-?key|private-?key)$`)
	// elsewhere is a value that only says where another is: a variable, a
	// template, or an object by its namespace and name.
	elsewhere = regexp.MustCompile(`^(?:\$?\{|\$\(|\$[A-Z_][A-Z0-9_]*$|[a-z0-9-]+/[a-z0-9.-]+$)`)
	word      = regexp.MustCompile(`[A-Z]?[a-z0-9]+|[A-Z0-9]+`)
	// aKeysName is the name of a Secret's key: words, and one of a credential.
	aKeysName = regexp.MustCompile(`^[a-z._-]*(?:password|secret|token|key)[a-z._-]*$`)
)

func readsLikeCredential(name string) bool {
	flat := strings.NewReplacer("_", "", "-", "", ".", "", "/", "").Replace(strings.ToLower(name))
	for _, begins := range []string{"existingsecret", "externalsecret", "checksum", "tokeniz"} {
		if strings.HasPrefix(flat, begins) {
			return false
		}
	}
	if slices.ContainsFunc(notCredential, func(w string) bool { return strings.HasSuffix(flat, w) }) {
		return false
	}
	return slices.ContainsFunc(credentialNames, func(w string) bool { return strings.Contains(flat, w) }) ||
		slices.ContainsFunc(word.FindAllString(name, -1), func(w string) bool { return slices.Contains(credentialWords, strings.ToLower(w)) })
}

// harmless is a value that is no credential whatever its name: a switch, a
// number of few digits where the name counts something, or where another is.
func harmless(name, v string) bool {
	switch strings.ToLower(v) {
	case "", "true", "false", "yes", "no", "on", "off", "null", "none", "0", "1":
		return true
	}
	name = strings.ToLower(name)
	if _, err := strconv.Atoi(v); err == nil && len(v) < 8 && strings.HasSuffix(name, "tokens") {
		return true
	}
	return elsewhere.MatchString(v) || strings.HasSuffix(name, "key") && !strings.Contains(name, "private") && aKeysName.MatchString(v)
}

// isCredential reports whether a value may be a credential: by its name, by
// that of what it is in (below), or by its text.
func isCredential(name string, v any, below bool) bool {
	flat := strings.ToLower(word.ReplaceAllString(name, "$0"))
	named := readsLikeCredential(name) || below && saysSecret(name)
	switch v := v.(type) {
	case string:
		alone := strings.HasSuffix(flat, "auth") || strings.HasSuffix(flat, "authorization") || strings.Contains(flat, "webhook") && strings.Contains(v, "://")
		return (named || alone) && !harmless(name, v) || inText(v)
	case int, int64, float64:
		return named && !harmless(name, fmt.Sprint(v))
	}
	return false
}

// inText reports whether a text holds a credential.
func inText(v string) bool {
	if known.MatchString(v) {
		return true
	}
	for _, m := range setting.FindAllStringSubmatch(v, -1) {
		if (readsLikeCredential(m[1]) || strings.Contains(strings.ToLower(m[1]), "pwd")) && !harmless(m[1], m[2]) {
			return true
		}
	}
	for _, one := range packed.FindAllString(v, -1) {
		text, err := base64.RawStdEncoding.DecodeString(one[:min(len(one), 64)/4*4])
		if err == nil && known.Match(text) {
			return true
		}
	}
	return false
}

// saysSecret reports whether a name below a credential's may hold it.
func saysSecret(name string) bool {
	name = strings.ToLower(name)
	return !slices.Contains(aboutOne, name) && !slices.ContainsFunc(notCredential, func(w string) bool { return strings.HasSuffix(name, w) })
}

// inEnv is the name of an entry of a list, such as env, whose value is written
// out and may be a credential.
func inEnv(v doc) string {
	for _, k := range []string{"name", "key"} {
		if name, value := str(v[k]), v["value"]; name != "" && value != nil && isCredential(name, value, false) {
			return name
		}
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
			// A key beside a name is that of a Secret, and one alone may be its value.
			under := below && !(k == "key" && (v["name"] != nil || v["path"] != nil))
			if !isCredential(k, v[k], under) {
				more, err := hide(v[k], here, readsLikeCredential(k) || under && saysSecret(k))
				if err != nil {
					return nil, err
				}
				hidden = append(hidden, more...)
				continue
			}
			if strings.Contains(here, unmarkable) {
				return nil, fmt.Errorf("its value %s may be a password, and a name with a dot in it can't be marked confidential: give it by a Secret", scrubbed(k))
			}
			delete(v, k)
			hidden = append(hidden, here)
		}
	case []any:
		// A list called secrets has their names.
		below = below && !strings.HasSuffix(strings.ToLower(at), "secrets")
		for i, x := range v {
			after := i > 0 && asArgument.MatchString(str(v[i-1])) && !harmless("", str(x))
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

// references are, by the start of an apiVersion and a kind, the fields that only
// say where a password is, or hold one that nobody can read.
var references = map[string][][]string{
	"external-secrets.io/ExternalSecret":             {{"spec", "data"}, {"spec", "dataFrom"}},
	"external-secrets.io/ClusterExternalSecret":      {{"spec", "externalSecretSpec", "data"}, {"spec", "externalSecretSpec", "dataFrom"}},
	"bitnami.com/SealedSecret":                       {{"spec", "encryptedData"}},
	"secrets-store.csi.x-k8s.io/SecretProviderClass": {{"parameters", "objects"}, {"parameters", "secrets"}, {"spec", "parameters", "objects"}, {"spec", "parameters", "secrets"}, {"spec", "secretObjects"}},
	"traefik.io/Middleware":                          {{"spec", "basicAuth", "secret"}, {"spec", "digestAuth", "secret"}},
	"traefik.containo.us/Middleware":                 {{"spec", "basicAuth", "secret"}, {"spec", "digestAuth", "secret"}},
}

// written says where an object has what may be a password written out, "" for
// nowhere. A CustomResourceDefinition only describes fields.
func written(o doc) string {
	group, _, _ := strings.Cut(str(o["apiVersion"]), "/")
	if group == "apiextensions.k8s.io" {
		return ""
	}
	o = copied(o).(doc)
	for _, field := range references[group+"/"+str(o["kind"])] {
		last := len(field) - 1
		delete(asDoc(dig(o, field[:last]...)), field[last])
	}
	hidden, err := hide(o, "", false)
	if err != nil {
		return err.Error()
	}
	return strings.Join(hidden, ", ")
}
