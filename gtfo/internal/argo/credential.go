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

	"sigs.k8s.io/yaml"
)

// What may be a credential is left out, and named where it was. So a doubt is
// settled that way: a value whose name is a credential's counts as one unless the
// whole of it is known to say something else. Values, objects, the texts in them
// and what a message quotes are all judged by isCredential and inText.

const (
	// inCommand is the rest of one command, over lines that a backslash joins and
	// with whatever stands in quotes.
	inCommand = `(?:\\\r?\n|'[^'\n]*'|"[^"\n]*"|[^\n|;&]|&[^\n&])*`
	// noVariable is a password written out, or the default of a variable, and no
	// variable or what a command prints.
	noVariable = "(?:[^\\s\"'$`-]\\S*|\\$\\{\\w+:?[-=][^\\s}$\"'`]+)"
)

var (
	// credentialNames are what the name of a credential holds.
	credentialNames = []string{
		"password", "passwd", "passphrase", "passcode", "secret", "token", "credential", "privatekey", "apikey", "accesskey", "accountkey", "signingkey", "encryptionkey",
		"licensekey", "masterkey", "sessionkey", "sharedkey", "authkey", "jwtkey", "hmackey", "sshkey", "deploykey", "storagekey", "servicekey", "connectionstring", "sharedaccesssignature", "instrumentationkey", "dockerconfigjson",
	}
	// credentialEnds are those only at the end of a name: appKeyspace is none.
	credentialEnds = []string{"fernetkey", "appkey", "aeskey", "erlangcookie", "pass", "pwd"}
	// credentialWords are those only as a word of their own, or at the end.
	credentialWords = []string{"pass", "pwd", "pw"}
	noPassword      = regexp.MustCompile(`(?:by|com|tres|under|over|sur)pass$`)
	// notCredential is how a name ends that only says where a credential is, or
	// something about it.
	notCredential = []string{
		"name", "names", "ref", "refs", "existingsecret", "pullsecrets", "file", "path", "url", "uri", "endpoint", "issuer", "audience", "audiences",
		"ttl", "duration", "seconds", "minutes", "interval", "timeout", "expiry", "expiration", "enabled", "disabled", "type", "kind", "length", "size", "limit", "count", "policy",
		"class", "algorithm", "encoding", "namespace", "provider", "description", "reference", "references", "strategy", "version", "mounts", "location",
	}
	// noCredential are whole names that hold a credential's and are none: charts,
	// tokenizers of a language model, and annotations that name a Secret.
	noCredential = []string{
		"externalsecrets", "sealedsecrets", "secretsstorecsidriver", "onepassword", "tokenizer", "tokenizers", "tokenization",
		"nginx.ingress.kubernetes.io/auth-secret", "nginx.ingress.kubernetes.io/auth-tls-secret",
	}
	// aboutOne are the names below a credential's that say nothing secret, and
	// aboutLogin those of whom it is for.
	aboutOne = []string{
		"name", "namespace", "annotations", "labels", "optional", "items", "defaultmode", "secretname", "existingsecret", "mountpath", "subpath", "enabled", "create",
	}
	// aboutAll are those whose own fields say nothing secret either.
	aboutAll     = []string{"annotations", "labels", "namespace"}
	aboutOnlyOne = []string{"version", "apiversion", "mode", "group", "resource", "rotationpolicy"}
	// secretsByName are lists of the names of Secrets.
	secretsByName = []string{"extrasecrets", "additionalsecrets", "prometheusspecsecrets", "alertmanagerspecsecrets"}
	// aValue are the names that hold a value where little says what it is.
	aValue     = []string{"value", "val", "key", "data", "stringdata", "content", "text", "plain", "plaintext", "literal", "raw", "string", "default"}
	aboutLogin = []string{"username", "user", "email", "host", "port", "database"}

	word = regexp.MustCompile(`[A-Z]?[a-z0-9]+|[A-Z0-9]+`)
	// counted is a name that counts tokens, and countOf the word that says so.
	countOf = []string{"max", "min", "num", "total", "limit", "budget", "context", "completion", "prompt", "input", "output"}
	// keysName is the name of a key of a Secret, and ofKey how a field ends that
	// has one: passwordKey, never apiKey or secretKey, which are credentials.
	keysName = regexp.MustCompile(`^(?:[a-z]+[._-])*(?:password|secret|token|key)(?:[._-][a-z]+)*$`)
	ofKey    = regexp.MustCompile(`(?:password|passphrase|token|credentials?|secretkey|accesskey|apikey)key$`)
	// ofSecret is how a name ends that has a Secret by its namespace and name.
	ofSecret = regexp.MustCompile(`(?:default|tls|ca|cert|certificate)secret$`)
	aSecret  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?/[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	// inCloud is a secret of a cloud by its name there.
	inCloud = regexp.MustCompile(`^(?:arn:aws[\w-]*:[a-z0-9-]+:[\w-]*:\d*:[\w:/.+=@-]+|projects/[\w-]+/(?:locations/[\w-]+/)?(?:secrets/[\w-]+(?:/versions/\w+)?|keyRings/[\w-]+/cryptoKeys/[\w-]+))$`)
	// public is a key that anybody may read.
	public = regexp.MustCompile(`^(?:ssh-(?:rsa|dss|ed25519)|ecdsa-sha2-[\w-]+|sk-[\w-]+@openssh\.com) AAAA[\w+/=]+(?: [\w.@-]+)?$`)
	// ofDomain is the domain that a label or an annotation begins with.
	ofDomain = regexp.MustCompile(`^(?:[\w-]+\.)+[\w-]+/`)
	digits   = regexp.MustCompile(`[0-9]+$`)
	// tight is a name that a colon without a space follows, as in password:x. It
	// has to be plainer there: secretsmanager:GetSecretValue is an action, and
	// arn:aws:...:secret:db a name.
	tight = regexp.MustCompile(`(?i)(?:password|passwd|passphrase|pwd|pass|token|api[_-]?key|access[_-]?key|private[_-]?key|(?:master|signing|encryption|shared|auth|session)[_-]?key|passwords|credentials?|secret)$`)
	// waysToSignIn are what a field called auth has that is no credential.
	waysToSignIn = []string{
		"ldap", "ldaps", "basic", "digest", "bearer", "oidc", "oauth", "oauth2", "saml", "ntlm", "kerberos", "gssapi", "jwt", "token", "password", "trust", "peer", "md5", "scram-sha-256",
		"iam", "mtls", "tls", "native", "internal", "external", "anonymous", "github", "gitlab", "google", "azure", "keycloak", "database", "certificate", "rbac", "auth_none", "auth_mutual_tls",
	}

	// variable is what stands for a value kept elsewhere: a whole variable or
	// template. One with a default of its own is none, for that may be a password.
	variable = regexp.MustCompile(`\$\{\w+(?::?[-?])?\}|\$\(\w+\)|\$\(cat [\w/.$-]+\)|\{\{-?\s*[\w.$-]+\s*(?:\|\s*\w+\s*)*-?\}\}|\$(?:[A-Z][A-Z0-9_]*|[a-z_]+|\d)\b` +
		// A key that documentation leaves for its reader to fill in.
		`|-----BEGIN [A-Z ]*PRIVATE KEY-----(?:\\n|\s)*<[\w -]+>`)

	// known finds a credential in a text by its own form: a login, a private key, a
	// token of a service that marks its own. Each takes all of it, for scrubbed.
	known = regexp.MustCompile(`(?i)-----BEGIN [A-Z ]*PRIVATE KEY(?s:.*)|[^\s:@/]+:[^\s@]+@(?:tcp|udp|unix)\(|jdbc:oracle:\w+:[^\s/@]+/[^\s@]+@` +
		`|hooks\.slack\.com/services/\S+|discord(?:app)?\.com/api/webhooks/\S+` +
		`|\b(?:gh[oprsu]_|github_pat_|glpat-|xox[abeprs]-|sk_live_|rk_live_|dckr_pat_|hvs\.)\w[^\s"'<]*|\b(?:sk-|npm_|hf_|SG\.|AIza)[\w-]{16}[^\s"'<]*|\beyJ[\w-]+\.eyJ[\w-]+\.[^\s"'<]*` +
		`|authorization(?:["']?\s*[:=]\s*["']?|\s+["'])(?:basic|bearer|token)\s+[^\s"']+|^\s*(?:basic|bearer)\s+\S{6,}\s*$|"auth"\s*:\s*"[^"]+` +
		`|(?m:^\s*(?:requirepass|masterauth)\s+\S+)|\blogin\s+\S+\s+password\s+\S+` +
		// SQL and commands: PASSWORD 'x', curl -u me:x, mysql -px.
		`|\b(?:password|identified\s+by)\s+(?:'[^'\n]+'|"[^"\n]+")|\s(?:-u|--user)[ =]["']?[a-z][^\s:"']*:[^\s"']+|\bcurl\s(?:` + inCommand + `\s)?-[a-z]{0,6}u ?["']?[a-z][^\s:"']*:[^\s"']+` +
		`|\b(?:mysql\w*|mariadb(?:-\w+)?)\s(?:` + inCommand + `\s)?(?-i:-p)["']?[^\s"']\S*` +
		`|\b(?:sshpass\s+(?:-[^\sp]\S*\s+)*|(?:docker|podman|nerdctl|registry|oc|az)\s+login\s(?:` + inCommand + `\s)?)(?-i:-p)[ =]?["']?` + noVariable + `|\b(?:redis|valkey)-cli\s(?:` + inCommand + `\s)?-a[ =]["']?` + noVariable)
	inQuotes = regexp.MustCompile(`'[^'\n]*'|"[^"\n]*"`)
	inAWord  = regexp.MustCompile("[\\s;|&'\"\\\\]")
	goesOn   = regexp.MustCompile(`[ \t]*\\\r?\n[ \t]*`)
	// takesNext is an option whose password is the next word, which may begin with
	// a dash as an option does.
	takesNext    = regexp.MustCompile(`^-[ap]$`)
	afterFlag    = regexp.MustCompile(`^-`)
	dashInQuotes = regexp.MustCompile(`(\s["']?-[ap]["']?[ =]["'])-`)
	afterDollar  = regexp.MustCompile(`\$\w+`)
	aName        = regexp.MustCompile(`^\$[A-Z_][A-Z0-9_]*$`)
	// packed is the start of a PEM text or of a registry's logins in base64.
	packed = regexp.MustCompile(`LS0tLS1CRUdJTi[A-Za-z0-9+/]+|eyJhdXRocyI6[A-Za-z0-9+/]+`)
	// loginIn is a login before an address with no scheme, which has a port or a
	// path: user:ana@example.com is a member of a policy.
	loginIn = regexp.MustCompile(`(?:^|[\s"'=])([\w.-]+):[^\s@/"']+@[\w-]+\.[\w.-]+(?::\d|/[^\s"'])`)

	// setting finds what a text sets, whatever its name: name = value, name: value
	// or the value on the next line, further in. element and flag are the same in
	// XML and in a command.
	setting = regexp.MustCompile(`(?:^|[\s{,;?&"'<$([|>` + "`" + `-])([A-Za-z_][\w.-]*)\]?\\*["']?[ \t]*[:=]+>?(?:[ \t]*\r?\n[ \t]+)?[ \t]*(?:"([^"\n]*)"|'([^'\n]*)'|\\*["']?([^\s"',;}&]+))`)
	element = regexp.MustCompile(`<([\w.:-]+)[^<>]*>\s*(?:<!\[CDATA\[)?([^<\s][^<]*)`)
	flag    = regexp.MustCompile(`(?:^|[\s"'\[,])--?([A-Za-z][\w.-]*)[ \t]+(?:"([^"\n]*)"|'([^'\n]*)'|["']?([^\s"']+))`)
	// namedSet is a name with the value beside it or on the next line, as env has it,
	// and property the same in XML.
	namedSet = regexp.MustCompile(`(?i)\b(?:name|key)["']?\s*[:=]\s*["']?([\w.-]+)["']?,?\s+(?:- )?["']?value["']?\s*[:=]\s*(?:"([^"\n]*)"|'([^'\n]*)'|([^\s"'<>]+))`)
	property = regexp.MustCompile(`(?i)<[^<>]*\bname=["']([\w.-]+)["'][^<>]*>\s*([^<\s][^<]*)`)
	// tagged is a name and its value, each in an element of its own.
	tagged = regexp.MustCompile(`(?i)<name>\s*([\w.-]+)\s*</name>\s*<value>\s*([^<\s][^<]*)`)
	// aSwitch is a value that says nothing in itself, and more what may follow one
	// in the same value: no one knows, 0;x.
	aSwitch = regexp.MustCompile(`(?i)^(?:true|false|yes|no|on|off|null|none|0|1|enabled|disabled|required|optional)$`)
	glued   = regexp.MustCompile(`^[;,][^\s=;,]+(?:$|[\s;,])`)
	more    = regexp.MustCompile(`^[ \t]+[^\s#;][^\n]*`)
	// inSecret is a Secret in a text that is no YAML, such as a template of one,
	// with a value that is no template.
	inSecret = regexp.MustCompile(`(?m)^\s*kind:\s*["']?Secret["']?\s*$(?s:.*)^\s*(?:stringData|data):\s*(?:\n(?:[ \t]+[^\n]*\n)*?[ \t]+[\w.-]+:[ \t]*["']?\x01*[^\s{\x01"']|\{\s*[\w.-]+:\s*["']?\x01*[^\s{\x01"'])`)
	// toItsEnd is a line that ends a document of YAML, after which nothing is read.
	toItsEnd = regexp.MustCompile(`(?m)^\.\.\.\s*$`)
	// option is the next one, and no value of the one before it. A password may
	// begin with a dash, and has more in it than words.
	option = regexp.MustCompile(`^--?[A-Za-z][a-z]*(?:-[a-z]+)*(?:=.*)?$|^[|&;>\\]+$`)
	// aFile is a name that a message or a list gives before a colon.
	aFile = regexp.MustCompile(`\.(?:ya?ml|json|tpl|tgz)$`)
	// comment is one of YAML, which reading it drops.
	comment = regexp.MustCompile(`(?m)(?:^|\s)#(.*)$`)
)

func flatName(name string) string {
	return strings.NewReplacer("_", "", "-", "", ".", "", "/", "", " ", "").Replace(strings.ToLower(name))
}

func endsWith(flat string, ends []string) bool {
	return slices.ContainsFunc(ends, func(w string) bool { return strings.HasSuffix(flat, w) })
}

func readsLikeCredential(name string) bool {
	if slices.Contains(noCredential, strings.ToLower(name)) {
		return false
	}
	if domain := ofDomain.FindString(name); !endsWith(strings.TrimSuffix(strings.ToLower(domain), "/"), credentialNames) {
		name = strings.TrimPrefix(name, domain)
	}
	flat := flatName(name)
	if slices.Contains(noCredential, flat) || strings.HasPrefix(flat, "existingsecret") || strings.HasPrefix(flat, "checksum") || endsWith(flat, notCredential) {
		return false
	}
	return slices.ContainsFunc(credentialNames, func(w string) bool { return strings.Contains(flat, w) }) ||
		endsWith(digits.ReplaceAllString(flat, ""), credentialEnds) && !noPassword.MatchString(digits.ReplaceAllString(flat, "")) ||
		slices.ContainsFunc(word.FindAllString(name, -1), func(w string) bool {
			return slices.Contains(credentialWords, digits.ReplaceAllString(strings.ToLower(w), ""))
		})
}

// depth says what a value stands below. The later, the less its name excuses it.
type depth int

const (
	outside depth = iota
	// near is below a name that says what is done with a credential:
	// createSecretJob. Only a value called so may be one.
	near
	// ofLogin is below a credential, credentials or a secret, which may say whom it is for.
	ofLogin
	ofOne
	// ofMany is below passwords, secrets, tokens or secretEnv, whose keys may be anybody's names.
	ofMany
	// inASecret is below the data of a Secret, where every value may be one.
	inASecret
)

// under is what the values below a name stand in.
func under(name string) depth {
	flat := flatName(name)
	switch {
	case !readsLikeCredential(name):
		return outside
	case endsWith(flat, []string{"job", "init", "perreplica", "hook", "webhook"}):
		return near
	case endsWith(flat, []string{"passwords", "passphrases", "secrets", "tokens", "keys"}):
		return ofMany
	case endsWith(flat, []string{"credential", "credentials", "secret"}):
		return ofLogin
	case endsWith(digits.ReplaceAllString(flat, ""), credentialNames), endsWith(flat, credentialWords):
		return ofOne
	}
	// passwordsByUser, secretEnv: whatever is below may be one.
	return ofMany
}

// saysSecret reports whether a name below a credential's may hold it.
func saysSecret(name string, in depth) bool {
	flat := flatName(name)
	switch {
	case in == inASecret:
		return true
	case in == outside || slices.Contains(aboutOne, flat):
		return false
	case in == near:
		return slices.Contains(aValue, flat)
	case in == ofMany:
		return true
	}
	return !slices.Contains(aboutOnlyOne, flat) && !endsWith(flat, notCredential) && (in != ofLogin || !slices.Contains(aboutLogin, flat))
}

// blank is a text with a mark for each variable in it. A dollar before a word is
// a variable only if the word is a credential's name or a number: a password may
// begin with one.
func blank(v string) string {
	return variable.ReplaceAllStringFunc(v, func(m string) string {
		if name := strings.TrimLeft(m, "$"); len(name) == len(m)-1 && !strings.HasPrefix(name, "{") && !strings.HasPrefix(name, "(") {
			if _, err := strconv.Atoi(name); err != nil && !readsLikeCredential(name) {
				return m
			}
		}
		return blanked
	})
}

const blanked = "\x01"

// harmless is a value that is no credential whatever its name: a switch, a
// number where the name counts something, a variable, or where another is.
func harmless(name, v string) bool {
	switch strings.ToLower(v) {
	case "", "true", "false", "yes", "no", "on", "off", "null", "none", "0", "1", "enabled", "disabled", "required", "optional":
		return true
	}
	if inCloud.MatchString(v) || public.MatchString(v) {
		return true
	}
	if text := blank(v); strings.Contains(text, blanked) && strings.Trim(text, blanked+":-_/. ") == "" {
		return true
	}
	flat := flatName(name)
	if _, err := strconv.Atoi(v); err == nil && len(v) < 8 && strings.HasSuffix(flat, "tokens") {
		return slices.ContainsFunc(word.FindAllString(name, -1), func(w string) bool { return slices.Contains(countOf, strings.ToLower(w)) })
	}
	return ofSecret.MatchString(flat) && aSecret.MatchString(v) || ofKey.MatchString(flat) && keysName.MatchString(v)
}

// isCredential reports whether a value may be a credential: by its name, by
// what it stands below, or by its text.
func isCredential(name string, v any, in depth) bool {
	switch v := v.(type) {
	case string:
		return isSetTo(name, v, in) || inText(v)
	case int, int64, float64:
		return isSetTo(name, fmt.Sprint(v), in)
	}
	return false
}

// isSetTo is isCredential without what the text of the value holds.
func isSetTo(name, v string, in depth) bool {
	if harmless(name, v) {
		return false
	}
	flat := flatName(name)
	return readsLikeCredential(name) || saysSecret(name, in) || strings.Contains(flat, "webhook") && strings.Contains(v, "://") ||
		(strings.HasSuffix(flat, "auth") || strings.HasSuffix(flat, "authorization")) && !slices.Contains(waysToSignIn, strings.ToLower(v))
}

// inText reports whether a text holds a credential.
func inText(v string) bool {
	marked := blank(v)
	if inItsForm(marked) || len(logins(marked)) > 0 {
		return true
	}
	for _, one := range packed.FindAllString(v, -1) {
		if text, err := base64.RawStdEncoding.DecodeString(one[:min(len(one), 64)/4*4]); err == nil && (known.Match(text) || strings.HasPrefix(string(text), `{"auths"`)) {
			return true
		}
	}
	held, parsed := inDocuments(v)
	if held {
		return true
	}
	if parsed {
		var said []string
		for _, m := range comment.FindAllStringSubmatch(marked, -1) {
			said = append(said, m[1])
		}
		marked = strings.Join(said, "\n")
	}
	return !parsed && inSecret.MatchString(marked) || len(settings(marked)) > 0
}

// inDocuments reads a text that is itself YAML or JSON, such as a file in a
// ConfigMap, and judges what it holds as any other value. parsed: each document
// of it is a map or a list.
func inDocuments(v string) (held, parsed bool) {
	if !strings.ContainsAny(v, ":{") && !strings.Contains(v, "- ") {
		return false, false
	}
	parsed = !toItsEnd.MatchString(v)
	for _, one := range texts([]byte(v)) {
		d, err := decode([]byte(one))
		// A key that stands twice counts once, and what else it had is not seen.
		if parsed && err == nil {
			parsed = yaml.UnmarshalStrict([]byte(one), new(any)) == nil
		}
		// A command or a note with a colon in it reads as a map, and is judged as a
		// text too: PGPASSWORD=x pg_dump && echo file: y. With a quote before the
		// colon it is no map: curl -H "Authorization: x".
		if m := asDoc(d); len(m) == 1 && !strings.Contains(strings.TrimSpace(one), "\n") {
			if name := slices.Collect(maps.Keys(m))[0]; strings.ContainsAny(name, " =\"'") {
				parsed = false
				if strings.ContainsAny(name, "\"'") {
					continue
				}
			}
		}
		switch d := d.(type) {
		case map[string]any:
			if written(d) != "" {
				return true, true
			}
		case []any:
			if hidden, err := hide(d); err != nil || len(hidden) > 0 {
				return true, true
			}
		default:
			parsed = parsed && err == nil && strings.TrimSpace(comment.ReplaceAllString(one, "")) == ""
		}
	}
	return false, parsed
}

// settings are the places in a text of what sets a credential, its name first.
func settings(text string) [][2]int {
	var out [][2]int
	for _, one := range []*regexp.Regexp{setting, element, flag, namedSet, property, tagged} {
		for at := 0; at < len(text); {
			m := one.FindStringSubmatchIndex(text[at:])
			if m == nil {
				break
			}
			name, value := text[at+m[2]:at+m[3]], ""
			from, to, quoted := m[1], m[1], true
			for i := 4; i < len(m); i += 2 {
				if m[i] >= 0 {
					from, to = m[i], m[i+1]
					value = strings.TrimSpace(text[at+from : at+to])
					quoted = i < len(m)-2
				}
			}
			// A connection string whose password is a variable is judged by what it sets.
			if one == setting && strings.HasSuffix(flatName(name), "connectionstring") && anySetting.MatchString(value) && strings.Contains(strings.SplitN(text[at+from:], "\n", 2)[0], blanked) {
				at += from
				continue
			}
			if one == setting && !quoted && aSwitch.MatchString(value) {
				rest := glued.FindString(text[at+to:])
				if begins := strings.LastIndex(text[:at+m[2]], "\n") + 1; rest == "" && strings.TrimSpace(text[begins:at+m[2]]) == "" && text[at+from-1] == ' ' {
					rest = more.FindString(text[at+to:])
				}
				value, to = value+rest, to+len(rest)
			}
			if one == setting && text[at+m[3]] == ':' && from == m[3]+1 && !tight.MatchString(name) {
				at += from
				continue
			}
			if isSetTo(name, value, outside) && !aFile.MatchString(name) && (one != flag || !option.MatchString(value)) {
				out = append(out, [2]int{at + m[2], at + to})
			}
			// A value may set something in its turn.
			at += max(from, m[3])
		}
	}
	return out
}

// logins are the places in a text of an address with a user and a password, or of
// one that can't be told from it.
func logins(text string) [][2]int {
	var at [][2]int
	for _, m := range loginIn.FindAllStringSubmatchIndex(text, -1) {
		at = append(at, [2]int{m[2], m[1]})
	}
	for _, m := range addressIn.FindAllStringIndex(text, -1) {
		if a := split(text[m[0]:m[1]]); a.secret {
			at = append(at, [2]int{m[0], m[1]})
		}
	}
	return at
}

// inEnv is the name that an entry of a list, such as env, has for the value
// beside it, and the field with the value.
func inEnv(v doc) (name, valued string) {
	field := func(names ...string) string {
		for _, want := range names {
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if strings.EqualFold(k, want) && v[k] != nil {
					return k
				}
			}
		}
		return ""
	}
	valued = field("value", "default")
	named, keyed := str(v[field("name")]), str(v[field("key")])
	if valued == "" || named+keyed == "" {
		return "", ""
	}
	if keyed != "" && (named == "" || readsLikeCredential(keyed)) {
		return keyed, valued
	}
	return named, valued
}

// isPlain reports whether a value is a text or a number.
func isPlain(v any) bool {
	switch v.(type) {
	case string, int, int64, float64:
		return true
	}
	return false
}

// anySetting is a value that begins with one, as user=app does.
var anySetting = regexp.MustCompile(`^[A-Za-z_]\w*=`)

// unmarkable stands for a key that no mark can name.
const unmarkable = "\x00"

// hide takes out of a chart's values each one that may be a password, and
// returns their paths, a list's index left out, as a mark names them.
func hide(v any) (hidden []string, err error) { return hideIn(v, "", outside) }

func hideIn(v any, at string, in depth) (hidden []string, err error) {
	where := strings.ReplaceAll(at, unmarkable, "*")
	switch v := v.(type) {
	case map[string]any:
		entry, valued := inEnv(v)
		if command, args := asList(v["command"]), asList(v["args"]); command != nil && args != nil && inWords(slices.Concat(command, args)) {
			return nil, fmt.Errorf("the command and args of its value %s hold a password, and an item of a list can't be left out: give it by a Secret", where)
		}
		held := fmt.Errorf("the entry %s of its value %s holds a password, and an item of a list can't be left out: give it by a Secret", scrubbed(entry), where)
		if isPlain(v[valued]) {
			if isSetTo(entry, fmt.Sprint(v[valued]), outside) {
				return nil, held
			}
			entry = "" // its value is judged as any other
		} else if under(entry) == outside {
			entry = ""
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if marked := blank(k); inItsForm(marked) || len(logins(marked)) > 0 || strings.ContainsAny(k, ":= ") && len(settings(marked)) > 0 {
				return nil, fmt.Errorf("a name in its value %s holds a password: give it by a Secret", where)
			}
			here := k
			if strings.ContainsAny(k, `.,[]" `) {
				here = unmarkable
			}
			if at != "" {
				here = at + "." + here
			}
			// A key beside a name is that of a Secret, and one alone may be its value.
			its := in
			if k == "key" && in < ofMany && (v["name"] != nil || v["path"] != nil) {
				its = outside
			}
			// Beside a path in items it is one that is mounted there.
			if (k == "key" || k == "path") && in != inASecret && v["key"] != nil && v["path"] != nil && strings.HasSuffix("."+at, ".items") {
				its = outside
			}
			ofEntry := entry != "" && k == valued
			if ofEntry {
				its = max(its, under(entry))
			}
			// The values of a Secret, wherever one stands.
			if (k == "data" || k == "stringData") && str(v["kind"]) == "Secret" {
				its = inASecret
			}
			if !isCredential(k, v[k], its) {
				_, isMap := v[k].(map[string]any)
				_, isList := v[k].([]any)
				// passwords.items may be a list of them, and secret.names is none.
				isMap = isMap || isList && (slices.Contains(aboutOne, flatName(k)) || slices.Contains(aboutLogin, flatName(k)))
				if its == inASecret {
					// every value below may be one
				} else if isMap && its != outside && endsWith(flatName(k), []string{"ref", "reference"}) {
					its = near
				} else if its > near && !readsLikeCredential(k) && !saysSecret(k, its) && (!isMap || slices.Contains(aboutAll, flatName(k))) {
					its = outside
				}
				more, err := hideIn(v[k], here, max(its, under(k)))
				if err != nil {
					return nil, err
				}
				if ofEntry && len(more) > 0 {
					return nil, held
				}
				hidden = append(hidden, more...)
				continue
			}
			if ofEntry {
				return nil, held
			}
			if strings.Contains(here, unmarkable) {
				return nil, fmt.Errorf("its value %s may be a password, and a name with a dot in it can't be marked confidential: give it by a Secret", scrubbed(k))
			}
			delete(v, k)
			hidden = append(hidden, here)
		}
	case []any:
		if inWords(v) {
			return nil, fmt.Errorf("its value %s has the words of a command with a password in it, and an item of a list can't be left out: give it by a Secret", where)
		}
		// A text in a list of these is the name of a Secret.
		names := slices.ContainsFunc(secretsByName, func(n string) bool {
			steps := strings.Split(at, ".")
			return flatName(steps[len(steps)-1]) == n || flatName(strings.Join(steps[max(0, len(steps)-2):], "")) == n
		})
		for i, x := range v {
			its := in
			if name, isText := x.(string); isText && names && dnsName.MatchString(name) {
				its = outside
			}
			after := false
			if i > 0 {
				before := str(v[i-1])
				name := strings.TrimLeft(before, "-")
				after = name != before && readsLikeCredential(name) && !harmless(name, fmt.Sprint(x)) && !option.MatchString(fmt.Sprint(x))
			}
			if after || isCredential("", x, its) {
				return nil, fmt.Errorf("item %d of its value %s holds a password, and an item of a list can't be left out: give it by a Secret", i, where)
			}
			more, err := hideIn(x, at, its)
			if err != nil {
				return nil, err
			}
			hidden = append(hidden, more...)
		}
	}
	slices.Sort(hidden)
	return slices.Compact(hidden), nil
}

// inWords reports whether a list that has the options of a command among its
// words, such as [mysql, -px], holds a password when it is read as one line.
func inWords(list []any) bool {
	options := false
	var asIs, quoted, words []string
	for i, x := range list {
		if !isPlain(x) {
			return false
		}
		word := blank(fmt.Sprint(x))
		options = options || strings.HasPrefix(word, "-")
		one := oneWord(word, true)
		if i > 0 && takesNext.MatchString(fmt.Sprint(list[i-1])) {
			one = afterFlag.ReplaceAllString(one, ",")
		}
		words = append(words, one)
		word = strings.ReplaceAll(word, blanked, "")
		asIs = append(asIs, word)
		if strings.ContainsAny(word, " ;|&\n") && !strings.Contains(word, "'") {
			word = "'" + word + "'"
		}
		quoted = append(quoted, word)
	}
	// A word may be the start of a command, hold a whole one that gives its options
	// on (mysql "$@"), or be a password with anything in it.
	return options && slices.ContainsFunc([][]string{asIs, quoted, words}, func(line []string) bool { return known.MatchString(strings.Join(line, " ")) })
}

// oneWord is a word of a command with a comma for whatever would end it where the
// command is read as a line: a space, a quote or what ends the command. Where it is
// literal, the shell puts nothing in it, and only $NAME or ${name} is read as a
// variable: $ecret1 is a password.
func oneWord(word string, literal bool) string {
	word = strings.ReplaceAll(word, blanked, "")
	if literal {
		word = afterDollar.ReplaceAllStringFunc(word, func(m string) string {
			if aName.MatchString(m) {
				return m
			}
			return "," + m[1:]
		})
		word = strings.ReplaceAll(word, "`", ",")
	}
	return inAWord.ReplaceAllString(word, ",")
}

// inItsForm reports whether a text, blanked, holds what known finds, as it is or
// where quotes stand around an option or a word.
func inItsForm(marked string) bool {
	return known.MatchString(strings.ReplaceAll(marked, blanked, "")) || known.MatchString(unquoted(marked))
}

// unquoted is a command as the shell reads it: a line that goes on is one, and
// each part in quotes is one word without them, so that mysql '-pa b' reads as
// mysql -pa,b does.
func unquoted(text string) string {
	text = dashInQuotes.ReplaceAllString(goesOn.ReplaceAllString(text, " "), "$1,")
	return strings.ReplaceAll(inQuotes.ReplaceAllStringFunc(text, func(m string) string { return oneWord(m[1:len(m)-1], m[0] == '\'') }), blanked, "")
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
	"external-secrets.io/PushSecret":                 {{"spec", "data"}, {"spec", "selector"}},
	"external-secrets.io/ClusterPushSecret":          {{"spec", "pushSecretSpec", "data"}, {"spec", "pushSecretSpec", "selector"}},
	"bitnami.com/SealedSecret":                       {{"spec", "encryptedData"}},
	"secrets-store.csi.x-k8s.io/SecretProviderClass": {{"parameters", "objects"}, {"parameters", "secrets"}, {"spec", "parameters", "objects"}, {"spec", "parameters", "secrets"}, {"spec", "secretObjects"}},
	"monitoring.coreos.com/Alertmanager":             {{"spec", "secrets"}},
	"monitoring.coreos.com/Prometheus":               {{"spec", "secrets"}},
	"traefik.io/Middleware":                          {{"spec", "basicAuth", "secret"}, {"spec", "digestAuth", "secret"}},
	"traefik.containo.us/Middleware":                 {{"spec", "basicAuth", "secret"}, {"spec", "digestAuth", "secret"}},
}

// written says where an object has what may be a password written out, "" for
// nowhere.
func written(o doc) string {
	group, _, _ := strings.Cut(str(o["apiVersion"]), "/")
	o = copied(o).(doc)
	if group == "apiextensions.k8s.io" {
		if where := described(o["spec"], "spec"); where != "" {
			return where
		}
		delete(o, "spec")
	}
	// The provider of External Secrets for tests has its values in the open.
	if strings.HasSuffix(group, "external-secrets.io") && (dig(o, "spec", "provider", "fake") != nil || str(o["kind"]) == "Fake") {
		return "spec, whose fake provider has its values in the open"
	}
	if str(o["kind"]) == "ConfigMap" {
		files := asDoc(o["binaryData"])
		for _, k := range slices.Sorted(maps.Keys(files)) {
			if text, err := base64.StdEncoding.DecodeString(str(files[k])); err != nil || isCredential(k, string(text), outside) {
				return "binaryData." + k
			}
		}
	}
	for _, field := range references[group+"/"+str(o["kind"])] {
		last := len(field) - 1
		delete(asDoc(dig(o, field[:last]...)), field[last])
	}
	hidden, err := hide(o)
	if err != nil {
		return err.Error()
	}
	return strings.Join(hidden, ", ")
}

// described is written for the schema of a CustomResourceDefinition, which only
// describes fields: the names of its properties say nothing, but what one has by
// default is judged by its name. Its prose names passwords and is not read as
// settings, only for a credential's own form.
func described(v any, name string) string {
	switch v := v.(type) {
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			switch props := asDoc(v[k]); {
			case k == "properties" && props != nil:
				for _, p := range slices.Sorted(maps.Keys(props)) {
					if where := described(props[p], p); where != "" {
						return where
					}
				}
			case k == "default" || k == "example":
				if hidden, err := hide(doc{name: copied(v[k])}); err != nil || len(hidden) > 0 {
					return "the " + k + " of " + name
				}
			default:
				if where := described(v[k], name); where != "" {
					return where
				}
			}
		}
	case []any:
		for _, x := range v {
			if where := described(x, name); where != "" {
				return where
			}
		}
	case string:
		if v = blank(v); inItsForm(v) || len(logins(v)) > 0 {
			return "the description of " + name
		}
	}
	return ""
}
