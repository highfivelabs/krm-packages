// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"strings"
	"testing"
)

// judge says what becomes of a value: hidden (taken out), refused or kept.
func judge(t *testing.T, text string) string {
	t.Helper()
	v, err := decode([]byte(text))
	must(t, err)
	hidden, err := hide(v)
	switch {
	case err != nil:
		if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: the message quotes it: %v", text, err)
		}
		return "refused"
	case len(hidden) > 0:
		return "hidden"
	}
	return "kept"
}

// Each thing that excuses a value is tried on what it is for and, right after it,
// on a password in the same place.
func TestNoExcuseCoversAPassword(t *testing.T) {
	for _, c := range []struct{ want, text string }{
		// The end of a name.
		{"kept", "env: [{name: NEXTAUTH_URL, value: 'https://h/x'}]"}, {"refused", "env: [{name: NEXTAUTH_SECRET, value: hunter2}]"}, {"refused", "env: [{name: AUTH_SECRET, value: hunter2}]"},
		{"kept", "a: {nginx.ingress.kubernetes.io/auth-secret: basic-auth}"}, {"hidden", "a: {auth-secret: hunter2}"}, {"hidden", "googleOauthSecret: hunter2"}, {"hidden", "authSecret: hunter2"},
		{"kept", "secretName: web-tls"}, {"hidden", "secretNamed: hunter2"}, {"kept", "bypass: x"}, {"hidden", "dbpass: hunter2"}, {"hidden", "DBPass: hunter2"}, {"hidden", "DBPwd: hunter2"},
		// A whole name.
		{"kept", "external-secrets: {webhook: {port: 9443}, replicas: 2}"}, {"hidden", "externalSecret: {value: hunter2}"}, {"hidden", "externalSecretToken: hunter2"},
		{"kept", "tokenizer: cl100k_base"}, {"hidden", "tokenizerSecret: hunter2"},
		// A value that says where another is, only where that is all of it.
		{"kept", "password: '${DB_PASSWORD}'"}, {"hidden", "password: '${DB_PASSWORD:-hunter2}'"}, {"hidden", "password: '{hunter2'"}, {"hidden", "password: '$hunter2'"},
		{"kept", "password: '{{ .password | toString }}'"}, {"hidden", "password: '{{ .x | default \"hunter2\" }}'"}, {"hidden", "password: '{{ .x }}hunter2'"}, {"hidden", "password: '{{ .x | default hunter2 }}'"},
		{"hidden", `credentials: '{"user":"a","key":"hunter2"}'`}, {"hidden", `dbSecret: '{"username":"a","pw":"hunter2"}'`},
		{"kept", "args: [--default-secret=ns/name]"}, {"refused", "args: ['--password=hunter2/x']"}, {"hidden", "clientSecret: ab/hunter2"}, {"hidden", "token: 9f8e7d6c/hunter2"}, {"refused", "args: [--password, hunter2/x]"},
		{"kept", "args: [--use-token, --verbose, --password, $(DB_PASSWORD)]"}, {"refused", "args: ['x --password hunter2 y']"},
		// The key of a Secret, and one that is a credential itself.
		{"kept", "passwordKey: postgres-password"}, {"hidden", "passwordKey: supersecret"}, {"hidden", "secretKey: supersecret"}, {"hidden", "secretKey: minio-secret-key"}, {"hidden", "apiKey: my-secret-token"}, {"hidden", "encryptionKey: changeme-key"},
		{"kept", "db: {password: {name: db, key: password}}"}, {"hidden", "secrets: [{name: api, key: hunter2}]"}, {"hidden", "secret: {key: hunter2}"},
		// A list of names, and what is in one of them.
		{"kept", "extraSecrets: [app-tls]"}, {"hidden", "secrets: [{name: api, value: hunter2}]"}, {"hidden", "extraSecrets: [{name: api, data: {a: hunter2}}]"}, {"hidden", "secrets: [{name: api, stringData: {a: hunter2}}]"},
		// Whose a credential is, and a password filed under a name.
		{"kept", "credentials: {username: app, database: shop}"}, {"hidden", "passwords: {user: hunter2}"}, {"hidden", "passwords: {login: hunter2}"}, {"hidden", "secrets: {email: hunter2}"}, {"hidden", "token: {user: hunter2}"}, {"hidden", "secrets: {API_URL: hunter2}"},
		// A name with a credential's in it, and the value of one.
		{"kept", "createSecretJob: {securityContext: {capabilities: {drop: [ALL]}, runAsUser: 2000}}"}, {"hidden", "passwordSettings: {value: hunter2}"}, {"hidden", "passwordSettings: {main: {value: hunter2}}"}, {"hidden", "createSecretJob: {password: hunter2}"}, {"hidden", "password2: {main: hunter2}"},
		{"kept", "a: {external-secrets.io/component: controller}"}, {"refused", "a: {external-secrets.io/password: hunter2}"}, {"kept", "secrets: [{name: a, secretRef: {name: b, key: c}}]"}, {"hidden", "secrets: [{name: a, secretRef: {value: hunter2}}]"},
		// The name of one in a cloud, a member of a policy and a public key.
		{"kept", "secretArn: 'arn:aws:secretsmanager:us-east-1:123456789012:secret:db-AbCdEf'"}, {"hidden", "secretArn: hunter2"}, {"kept", "token: projects/a/secrets/b/versions/3"}, {"hidden", "token: projects/hunter2"}, {"kept", "actions: ['secretsmanager:GetSecretValue', 'sts:GetSessionToken']"},
		{"kept", "members: ['serviceAccount:app@a.iam.gserviceaccount.com', 'user:ana@example.com']"}, {"kept", "ssh_keys: [ssh-ed25519 AAAAC3Nza ana@example.com]"}, {"refused", "ssh_keys: [hunter2]"}, {"kept", "httpTokens: required"}, {"hidden", "x: 'password:hunter2'"},
		// What counts, switches or names a way to sign in.
		{"kept", "maxTokens: 4096"}, {"hidden", "adminTokens: 1234567"}, {"hidden", "accessTokens: 1234567"}, {"hidden", "pwd: 1234567"},
		{"kept", "env: [{name: PROXY_AUTH, value: ldap}]"}, {"refused", "env: [{name: REDIS_AUTH, value: hunter2}]"}, {"kept", "authorization: enabled"}, {"hidden", "authorization: hunter2"}, {"kept", "plan: basic tier"}, {"hidden", "h: 'Basic aHVudGVyMg=='"},
		// Addresses.
		{"kept", "u: 'postgres://app:$(DB_PASSWORD)@db/x'"}, {"kept", "u: 'postgres://app:{{.password}}@db/x'"}, {"hidden", "u: 'postgres://app:{{.p}}hunter2@db/x'"}, {"kept", "url: 'https://example.com/@user/post'"},
		{"kept", "image: 'https://h:5000/a@sha256:ab'"}, {"hidden", "u: 'https://me:hunter2#1@h/x'"}, {"hidden", "u: 'https://me:hun,ter2@h/x'"}, {"hidden", "u: 'jdbc:oracle:thin:a/hunter2@h:1521/x'"}, {"hidden", "u: 'me:hunter2@charts.example.com/x'"},
		{"refused", "users: {'postgres://a:hunter2@h/x': y}"}, {"refused", "env: [{name: DB_PASSWORD, value: {x: hunter2}}]"}, {"kept", "env: [{name: DB_PASSWORD, valueFrom: {secretKeyRef: {name: a, key: password}}}]"},
		{"hidden", "x: eyJhdXRocyI6eyJyIjp7ImF1dGgiOiJodW50ZXIyIn19fQ=="},
	} {
		if got := judge(t, c.text); got != c.want {
			t.Errorf("%s: %s, want %s", c.text, got, c.want)
		}
	}
}

// A file in a value or a ConfigMap is judged as the values themselves are: a name
// means in a text what it means outside one.
func TestATextIsJudgedAsAValue(t *testing.T) {
	for _, c := range []struct{ want, text string }{
		{"hidden", `{"smtpPass":"hunter2"}`}, {"hidden", "smtpPass: hunter2"}, {"hidden", "MEILI_MASTER_KEY=hunter2"}, {"hidden", `{"masterKey":"hunter2"}`}, {"hidden", "passwords:\n  app: hunter2\n"}, {"hidden", "credentials:\n  app: hunter2\n"},
		{"hidden", "secret:\n  key: hunter2\n"}, {"hidden", "basicAuth: admin:hunter2"}, {"hidden", "Driver={ODBC 17};UID=a;PWD={hunter2}"}, {"hidden", "password=${DB_PASSWORD:-hunter2}"}, {"hidden", "password: hunter2/x"}, {"hidden", "secretKey: supersecret"},
		{"hidden", "password: no one hunter2"}, {"hidden", `x password="no one hunter2"`}, {"hidden", "[db]\nuser = a\npassword =\n  hunter2\n"}, {"hidden", `run "{\"password\": \"hunter2\"}" now`}, {"hidden", "# password: hunter2\na: b\n"}, {"hidden", "<db><dbPass>hunter2</dbPass></db>"},
		{"hidden", "apiVersion: v1\nkind: Secret\nmetadata: {name: a}\nstringData: {a: hunter2}\n"}, {"hidden", "a: b\n---\npasswords: [{a: hunter2}]\n"}, {"hidden", "a: |\n  b: |\n    password: hunter2\n"}, {"hidden", "- env: [{name: DB_PASSWORD, value: hunter2}]\n"},
		{"kept", "server:\n  port: 80\n  auth: {type: ldap}\n"}, {"kept", "TOKEN=$1\nPASSWORD=$pw\n"}, {"kept", "x password=${DB_PASSWORD:-} y"}, {"kept", "password:\n"}, {"kept", "use-token: true"}, {"kept", "db:\n  password: ${DB_PASSWORD}\n  user: app\n"},
		{"kept", "apiVersion: external-secrets.io/v1\nkind: ExternalSecret\nspec: {data: [{secretKey: password, remoteRef: {key: db}}]}\n"},
	} {
		v := doc{"file": c.text}
		hidden, err := hide(v)
		must(t, err)
		if got := map[bool]string{true: "hidden", false: "kept"}[len(hidden) > 0]; got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
}

// An object is judged by what its kind says, and nothing of a kind is unread.
func TestAnObjectsKindExcusesOnlyItsReferences(t *testing.T) {
	crd := func(meta, schema string) string {
		return "{apiVersion: apiextensions.k8s.io/v1, kind: CustomResourceDefinition, metadata: {name: a" + meta + "}, spec: {versions: [{schema: {openAPIV3Schema: {properties: {password: {type: string" + schema + "}}}}}]}}"
	}
	secrets := func(kind, spec string) string {
		return "{apiVersion: external-secrets.io/v1, kind: " + kind + ", spec: {" + spec + "}}"
	}
	for text, want := range map[string]bool{
		crd("", ", description: 'a token: it names one'"): false, crd("", ", default: ''"): false, crd("", ", default: hunter2"): true, crd("", ", example: hunter2"): true, crd("", ", description: '-----BEGIN PRIVATE KEY-----\\n<private-key>\\n'"): false, crd("", ", description: '-----BEGIN PRIVATE KEY-----\\nMIIhunter2\\n'"): true, crd("", ", description: 'as in postgres://a:hunter2@h/x'"): true,
		crd(", annotations: {note: 'password: hunter2'}", ""):                                      true,
		secrets("ExternalSecret", "target: {template: {data: {url: 'postgres://a:{{.p}}@db/x'}}}"): false, secrets("ExternalSecret", "target: {template: {data: {password: '{{ .p }}hunter2'}}}"): true,
		secrets("PushSecret", "data: [{match: {secretKey: password, remoteRef: {remoteKey: db}}}]"): false, secrets("PushSecret", "template: {data: {password: hunter2}}"): true,
		secrets("SecretStore", "provider: {vault: {auth: {tokenSecretRef: {name: vault, key: token}}}}"): false, secrets("SecretStore", "provider: {fake: {data: [{key: db, value: hunter2}]}}"): true,
		"{apiVersion: generators.external-secrets.io/v1alpha1, kind: Fake, spec: {data: {a: hunter2}}}": true, "{apiVersion: generators.external-secrets.io/v1alpha1, kind: Password, spec: {length: 42}}": false,
		"{apiVersion: v1, kind: ServiceAccount, metadata: {name: a}, secrets: [{name: a-token}], imagePullSecrets: [{name: r}], automountServiceAccountToken: false}":                 false,
		"{apiVersion: cert-manager.io/v1, kind: Certificate, spec: {secretName: tls, privateKey: {algorithm: RSA}, keystores: {jks: {passwordSecretRef: {name: a, key: password}}}}}": false,
	} {
		v, err := decode([]byte(text))
		must(t, err)
		if got := written(asDoc(v)); (got != "") != want || strings.Contains(got, "hunter2") {
			t.Errorf("%s: %q", text, got)
		}
	}
}

// An address in a doubt is no address, and two of them are not one repository.
func TestAnAddressIsReadFromItsServer(t *testing.T) {
	const h = "https://git.example.com/x"
	for in, want := range map[string]string{
		"https://me:hunter2#1@git.example.com/x": h, "https://me:hunter2?1@git.example.com/x": h, "https://me:2024/hunter2@git.example.com/x": h, "https://hunt/er2@git.example.com/x": h, "https://git.example.com/x?token=hunter2": h, "https://git.example.com/x#hunter2": h,
		"me:hunter2#1@git.example.com/x": "git.example.com/x", "https://me:pw@h.example.com/x@v1": "https://h.example.com/x@v1", "ssh://git@git.example.com/a": "ssh://git@git.example.com/a", "../base": "../base", "file:///srv/git/x": "file:///srv/git/x",
	} {
		same(t, in, bare(in), want)
	}
	for _, in := range []string{"https://me:hunter2", "https://my.token:2024/hunter2@git.example.com/x", "https://my.token/hunter2@git.example.com/x", "https://git.example.com/x?t=p@hunter2", "https://"} {
		if got := split(in); !got.unclear || strings.Contains(got.clean, "hunter2") || strings.Contains(got.clean, "my.token") {
			t.Errorf("%s: %+v", in, got)
		}
	}
	for other, one := range map[string]bool{"https://git.example.com:443/x": true, "https://git.example.com:8443/x": false} {
		if got := normalURL(h) == normalURL(other); got != one {
			t.Errorf("%s is %s: %v", other, h, got)
		}
	}
	r := importing(t, map[string]string{"apps/a.yaml": application("b", "n", "{repoURL: 'https://me:hunter2', path: m}"), "m/a.yaml": deployment}, nil)
	if e := entry(t, r, "Application/argocd/b"); !strings.Contains(e.Why, "can't be told") {
		t.Errorf("the address in a doubt: %q", e.Why)
	}
	if _, err := Import(Options{Repo: checkout(t, map[string]string{"apps/a.yaml": application("a", "n", at("m"))}), URL: "https://me:hunter2", Path: "apps", Team: "shop", Version: "0.1.0"}); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the repository's own address: %v", err)
	}
}

// What a message quotes loses the whole of a credential, by the same judgement.
func TestAMessageLosesAllOfACredential(t *testing.T) {
	for _, in := range []string{
		"at https://me:hunter2#1@h/x now", "see https://hooks.slack.com/services/T0/B0/hunter2 now", "token is ghp_hunter2hunter2 now", "xoxb-hunter2-hunter2 now", `{"auth":"hunter2"} now`, "requirepass hunter2 now", "Authorization: Bearer hunter2 now", "dbpwd=hunter2 now",
		"secretKey: supersecret now", "password: hunter2/x now", "password: a,hunter2 now", "--password={hunter2} now", "me:2024/hunter2@h now", "<password>hunter2</password> now", `password="no one hunter2" now`, "a password: x b token: hunter2 now", "https://e.com/raw/ghp_hunter2hunter2/v.yaml now",
	} {
		if got := scrubbed(in); strings.Contains(got, "unter2") || strings.Contains(got, "supersecret") || !strings.HasSuffix(got, " now") {
			t.Errorf("%s: %s", in, got)
		}
	}
	for _, in := range []string{"apps/secret.yaml: it is no YAML: line 3", "the Cluster keeps its own: auth.password, secrets.one", "Secret/db: its folder holds no object", "see https://h.example.com/x."} {
		same(t, "a message", scrubbed(in), in)
	}
}
