package argo

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// What is below a credential's name or beside it is one, whatever it is called.
func TestAPasswordIsSeenWhereverItIsFiled(t *testing.T) {
	for _, c := range []struct{ want, text string }{
		{"hidden", "secretEnv: {DB: hunter2}"},
		{"hidden", "passwordsByUser: {alice: hunter2}"},
		{"refused", "tokenList: [hunter2]"},
		{"hidden", "apiKeysByUser: {alice: hunter2}"},
		{"kept", "tokenWebhook: {port: 9443}"},
		{"hidden", "tokenWebhook: {password: hunter2}"},
		{"hidden", "password: '$Secret123'"},
		{"hidden", "password: '$12345678'"},
		{"hidden", "u: 'postgres://a:$Secret123@h/x'"},
		{"kept", "password: '$DB_PASSWORD'"},
		{"kept", "password: '$pw'"},
		{"refused", "jwtSecrets: [hunter2]"},
		{"refused", "secrets: [hunter2]"},
		{"refused", "extraSecrets: ['Hunter2!']"},
		{"kept", "prometheus: {prometheusSpec: {secrets: [etcd-certs]}}"},
		{"refused", "prometheus: {otherSpec: {secrets: [hunter2]}}"},
		{"hidden", "extra: [{kind: Secret, stringData: {API: hunter2}}]"},
		{"hidden", "extra: [{kind: List, items: [{kind: Secret, data: {API: aHVudGVyMg==}}]}]"},
		{"kept", "extra: [{kind: ConfigMap, data: {API: x}}]"},
		{"hidden", "credentials: {database: {main: hunter2}}"},
		{"hidden", "secret: {user: {main: hunter2}}"},
		{"kept", "credentials: {database: shop, annotations: {a: b}}"},
		{"refused", "args: ['--password', '-hunter2']"},
		{"refused", "args: ['--password', '--hunter2']"},
		{"kept", "args: ['--password', '--dry-run=client']"},
		{"refused", "env: [{Name: DB_PASSWORD, Value: hunter2}]"},
		{"refused", "params: [{name: token, default: hunter2}]"},
		{"hidden", "env: [{name: DB, value: {password: hunter2}}]"},
		{"refused", "a: {db.password/main: hunter2}"},
		{"hidden", "pass1: hunter2"},
		{"hidden", "DB_PASS1: hunter2"},
		{"hidden", "passcode: hunter2"}, {"hidden", "pwd2_primary: hunter2"},
		{"kept", "bypass1: x"},
		{"refused", "args: [\"--c=user=postgres password='hunter2' host=h\"]"},
		{"kept", "args: [\"--db.connectionString=user=postgres password='$(P)' host=h\"]"},
		{"refused", "args: [\"--db.connectionString=user=postgres password='hunter2' host=h\"]"},
	} {
		if got := judge(t, c.text); got != c.want {
			t.Errorf("%s: %s, want %s", c.text, got, c.want)
		}
	}
}

// A text that is no YAML, or that YAML reads only in part, is read as it stands.
func TestATextIsReadToItsEnd(t *testing.T) {
	for _, c := range []struct{ want, text string }{
		{"hidden", "a: b\npassword: hunter2\npassword: ''\n"},
		{"hidden", "a: b\n...\npassword: hunter2\n"},
		{"hidden", "x secret:hunter2"},
		{"kept", "arn:aws:secretsmanager:us-east-1:123456789012:secret:db-AbCdEf"},
		{"hidden", "[a]\npassword = no one hunter2"},
		{"kept", "[a]\npassword = no"},
		{"kept", "[a]\npassword = yes # hunter2"},
		{"hidden", "x\nPASSWORD=0;hunter2"},
		{"hidden", "x\nPASSWORD=1,hunter2"},
		{"hidden", "login --password \"no way hunter2\" x"},
		{"hidden", "login --password -hunter2"},
		{"kept", "login --password --verbose"},
		{"hidden", "{{ if .x }}\n- name: DB_PASSWORD\n  value: hunter2\n{{ end }}"},
		{"kept", "{{ if .x }}\n- name: DB_HOST\n  value: h\n{{ end }}"},
		{"hidden", "a: b\n# - name: DB_PASSWORD\n#   value: hunter2"},
		{"hidden", "<Resource name=\"password\" value=\"hunter2\"/>"},
		{"hidden", "<property name=\"password\">hunter2</property>"},
		{"hidden", "<property><name>db.password</name><value>hunter2</value></property>"},
		{"kept", "<property><name>db.host</name><value>h</value></property>"},
		{"hidden", "kind: Secret\nstringData:\n  a: {{ .x }}\n  b: {{ .y }}\n{{ x }}\n---\nkind: Secret\nstringData:\n  API: hunter2\n"},
		{"kept", "kind: Secret\nstringData:\n  API: {{ .x }}\n"}, {"hidden", "kind: Secret\nstringData:\n  a: {{ .x }}\n  API: hunter2\n"},
		{"hidden", "ALTER USER a PASSWORD 'hunter2'"},
		{"hidden", "CREATE USER a IDENTIFIED BY 'hunter2'"},
		{"hidden", "curl -u admin:hunter2 https://h/x"},
		{"kept", "docker run -u 1000:1000 x"},
		{"hidden", "mysql -uroot -phunter2 db"},
		{"kept", "mysql -p db"},
		{"hidden", "{secret:hunter2}"},
		{"kept", "curl -H \"Authorization: Bearer $TOKEN\" https://h/x"},
		{"hidden", "curl -H \"Authorization: Bearer hunter2\" https://h/x"},
	} {
		v := doc{"file": c.text}
		hidden, err := hide(v)
		must(t, err)
		if got := map[bool]string{true: "hidden", false: "kept"}[len(hidden) > 0]; got != c.want {
			t.Errorf("%q: %s, want %s", c.text, got, c.want)
		}
	}
	config := func(value string) doc {
		return doc{"apiVersion": "v1", "kind": "ConfigMap", "binaryData": doc{"app.ini": value}}
	}
	if written(config("cGFzc3dvcmQgPSBodW50ZXIy")) == "" || written(config("aG9zdCA9IGg=")) != "" {
		t.Error("binaryData is judged by what it encodes")
	}
}

// Values in one another, and a long message, are read once.
func TestReadingTakesNoLongerThanItsInput(t *testing.T) {
	v := any("x")
	for range 40 {
		v = doc{"name": "a", "key": "b", "value": v}
	}
	begin := time.Now()
	_, err := hide(doc{"v": v})
	must(t, err)
	if got := scrubbed(strings.Repeat("password=hunter2 ", 1000)); strings.Contains(got, "hunter2") {
		t.Error("a password is left in a message")
	}
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("it took %v", took)
	}
}

// A chart that needs the password that is left out is still held to the number
// that Argo CD gives it, and what a chart makes up is no difference.
func TestALargeNumberIsHeldThoughAPasswordIsLeftOut(t *testing.T) {
	object := "apiVersion: v1\nkind: ServiceAccount\nmetadata: {name: s, annotations: {arn: 'arn:{{ .Values.acct }}:x', "
	r := importing(t, map[string]string{
		"apps/a.yaml": application("a", "n", "{repoURL: "+here+", path: need, helm: {parameters: [{name: acct, value: '123456789012'}, {name: auth.password, value: hunter2}]}}") + "---\n" +
			application("random", "n", "{repoURL: "+here+", path: random, helm: {parameters: [{name: id, value: '1000650000'}]}}") + "---\n" +
			application("twice", "n", "{repoURL: "+here+", path: random, helm: {parameters: [{name: 'id[0]', value: '1000000'}, {name: id, value: '{x,y}'}]}}") + "---\n" +
			application("both", "n", "{repoURL: "+here+", path: both, helm: {parameters: [{name: acct, value: '1000000'}, {name: password, value: hunter2}]}}"),
		"need/Chart.yaml":         "apiVersion: v2\nname: need\nversion: 1.0.0\n",
		"need/templates/a.yaml":   object + "p: '{{ required \"set auth.password\" .Values.auth.password | b64enc }}'}}\n",
		"random/Chart.yaml":       "apiVersion: v2\nname: random\nversion: 1.0.0\n",
		"random/templates/a.yaml": "apiVersion: v1\nkind: Pod\nmetadata: {name: p, annotations: {r: '{{ randAlphaNum 10 }}'}}\nspec: {id: {{ toJson .Values.id }}}\n",
		"both/Chart.yaml":         "apiVersion: v2\nname: both\nversion: 1.0.0\n",
		"both/templates/a.yaml":   object + "p: '{{ .Values.password }}'}}\nid: {{ toYaml .Values.acct }}\n",
	}, nil)
	if got := dig(the(t, r.Record, "StackInstance", "a"), "components", "a", "inputs", "acct"); got != "123456789012" {
		t.Errorf("the number that a chart prints is %T %v", got, got)
	}
	if got := dig(the(t, r.Record, "StackInstance", "random"), "components", "random", "inputs", "id"); got != int64(1000650000) {
		t.Errorf("the number beside a random text is %T %v", got, got)
	}
	left := r.Left()
	if len(left) != 1 || left[0].Object != "Application/argocd/both" || !strings.Contains(left[0].Why, "parameter acct") {
		t.Errorf("left out: %v", left)
	}
	if strings.Contains(fmt.Sprint(r), "hunter2") {
		t.Error("a password is written")
	}
}

// An app of apps that an ApplicationSet or another app of apps makes has its own
// Applications to itself too.
func TestAnAppOfAppsThatIsMadeKeepsItsOwn(t *testing.T) {
	kid := strings.Replace(application("web", "web", at("one")), ", namespace: argocd}", "}", 1)
	files := func(extra map[string]string) map[string]string {
		all := map[string]string{
			"kids/base/web.yaml": kid, "kids/base/kustomization.yaml": "resources: [web.yaml]\n",
			"kids/prod/kustomization.yaml": "resources: [../base]\npatches:\n- target: {kind: Application}\n  patch: |-\n    - op: replace\n      path: /spec/source/path\n      value: two\n",
			"one/a.yaml":                   strings.Replace(configMap, "name: c", "name: one", 1), "two/a.yaml": strings.Replace(configMap, "name: c", "name: two", 1),
		}
		for k, v := range extra {
			all[k] = v
		}
		return all
	}
	for name, extra := range map[string]map[string]string{
		"an ApplicationSet": {"apps/s.yaml": set + "  generators: [{list: {elements: [{env: prod}]}}]\n  template: {metadata: {name: 'root'}, spec: {destination: {server: 'https://kubernetes.default.svc', namespace: argocd}, source: " + at("'kids/{{env}}'") + "}}\n"},
		"mid of a chart": {
			"apps/root.yaml": application("root", "argocd", at("top")), "top/Chart.yaml": "apiVersion: v2\nname: top\nversion: 1.0.0\n", "top/templates/mid.yaml": application("mid", "argocd", at("kids/prod")),
		},
	} {
		r := importing(t, files(extra), func(o *Options) { o.Path = "." })
		same(t, name+": the StackInstances", instances(r), []string{map[bool]string{true: "mid", false: "root"}[strings.HasPrefix(name, "mid")]})
		if left := r.Left(); len(left) > 0 {
			t.Errorf("%s: left out: %v", name, left)
		}
		if got := fmt.Sprint(r.Catalog); !strings.Contains(got, "two") || strings.Contains(got, "path:one") {
			t.Errorf("%s: the source is not the changed one: %s", name, got)
		}
	}
}
