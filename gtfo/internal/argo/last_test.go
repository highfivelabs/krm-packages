package argo

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A connection string, a label of two words and an entry of a list hold a
// password as any other place does.
func TestAPasswordIsSeenInWhatLooksOrdinary(t *testing.T) {
	azure := "BlobEndpoint=https://a.blob.example.com/;SharedAccessSignature=sv=2022&sig=hunter2abc%3D"
	for _, c := range []struct{ want, text string }{
		{"hidden", "a: \"LOG=info\\nAZURE_STORAGE_CONNECTION_STRING=" + azure + "\\n\""},
		{"refused", "args: ['--storage.connection-string=" + azure + "']"},
		{"hidden", "a: 'CONNECTION_STRING=Endpoint=https://h;Key=hunter2'"},
		{"refused", "args: ['--db.connectionString=host=h;SharedAccessSignature=hunter2;user=$(U)']"},
		{"refused", "args: ['--ai.connectionString=InstrumentationKey=hunter2;user=$(U)']"},
		{"kept", "args: ['--db.connectionString=host=h user=$(U)']"},
		{"hidden", "notes: 'API Key: hunter2'"},
		{"hidden", "config: '{\"Secret Key\": \"hunter2\"}'"},
		{"hidden", "banner: 'Password for admin: hunter2'"},
		{"kept", "run: 'curl -H \"Authorization: Bearer $TOKEN\" https://h'"},
		{"hidden", "passwordMap: {items: [{name: alice, value: hunter2}]}"},
		{"hidden", "tokenConfig: {items: [{name: ci, value: hunter2}]}"},
		{"refused", "credentials: {database: [hunter2]}"},
		{"kept", "secret: {items: [{key: token, path: token}]}"},
		{"kept", "secret: {names: [web-tls]}"},
		{"hidden", "a: \"kind: Secret\\nstringData: {name: hunter2}\""},
		{"hidden", "run: \"mysql -u a -p'hunter2' db\""},
		{"kept", "run: 'mysql -h h -P3306 db'"},
		{"hidden", "run: 'curl -uadmin:hunter2 https://h'"},
		{"hidden", "run: 'docker login -u a -p hunter2 h'"},
		{"hidden", "run: 'sshpass -phunter2 ssh h'"},
		{"kept", "run: 'sshpass -p $PW ssh h'"},
		{"kept", "run: 'docker login -u a -p \"$PW\" h'"},
		{"hidden", "run: 'redis-cli -h h -a hunter2 ping'"},
		{"hidden", "run: 'PGPASSWORD=hunter2 pg_dump db > /b/app.sql && echo Written file: /b/app.sql'"},
		{"refused", "args: ['./app --db-password=hunter2 --header X-Version: 2']"},
		{"hidden", "note: 'user=admin, password=hunter2, url: https://h'"},
		{"hidden", "run: 'REDIS_AUTH=hunter2 ./x; echo Done: x'"},
		{"refused", "a: {'x password=hunter2 file': y}"},
		{"kept", "run: 'pg_dump db > /b/app.sql && echo Written file: /b/app.sql'"},
		{"kept", "run: 'docker login -u AWS -p $(aws ecr get-login-password --region us-east-1) h'"},
		{"kept", "run: 'sshpass -p $SFTP_PASSWORD ssh -p 2222 me@h'"},
		{"kept", "run: 'sshpass -e ssh -p 2222 h'"},
		{"hidden", "run: 'sshpass -v -p hunter2 ssh h'"},
		{"kept", "run: 'redis-cli -h redis -a $REDIS_AUTH ping'"},
		{"kept", "run: 'redis-cli -h r ping && ls -a /data'"},
		{"hidden", "run: \"docker login \\\\\\n  -u a \\\\\\n  -p hunter2\""},
		{"hidden", "run: 'curl -sSu admin:hunter2 https://h'"},
		{"hidden", "run: 'oc login -u a -p hunter2 h'"},
		{"kept", "secrets: [{name: db, items: [{key: tls.crt, path: ca.crt}]}]"},
		{"kept", "passwords: {items: [{key: db, path: db.txt}]}"},
		{"hidden", "secrets: [{path: /etc/app/api.key, key: hunter2}]"},
		{"hidden", "apiKeys: [{path: /v1/orders, key: hunter2}]"},
		{"hidden", "run: \"mysql -e 'delete from s where a < 1 && b = 2' -phunter2 app\""},
		{"hidden", "run: \"mysql -e it's -phunter2 app\""},
		{"hidden", "run: 'docker login -u ci -p ${DOCKER_PAT:-hunter2} h'"},
		{"kept", "run: 'docker login -u ci -p ${DOCKER_PAT} h'"},
		{"hidden", "passwords: {items: [{key: db, path: db.txt, value: hunter2}]}"},
	} {
		if got := judge(t, c.text); got != c.want {
			t.Errorf("%s: %s, want %s", c.text, got, c.want)
		}
	}
	for _, said := range []string{"credentials:token: hunter2", "password=yes;auth = \"hunter2\""} {
		if got := scrubbed(said); strings.Contains(got, "hunter2") {
			t.Errorf("%s: a message keeps %s", said, got)
		}
	}
}

func converted(r *Result) []string {
	var out []string
	for _, o := range r.Record {
		if o["kind"] != "StackInstance" {
			continue
		}
		for c := range asDoc(dig(o, "spec", "components")) {
			out = append(out, nameOf(o)+"/"+c)
		}
	}
	slices.Sort(out)
	return out
}

// Where Argo CD manages itself, its Applications give each other. Each is still
// read, once, from whichever folder and in whatever order the files come.
func TestApplicationsThatGiveEachOtherAreRead(t *testing.T) {
	object := func(name string) string { return strings.Replace(configMap, "name: c", "name: "+name, 1) }
	bare := func(name, namespace, at string) string {
		return strings.Replace(application(name, namespace, at), ", namespace: argocd}", "}", 1)
	}
	for name, of := range map[string]func(name, namespace, at string) string{"named": application, "with no namespace": bare} {
		circle := map[string]string{
			"bootstrap/kustomization.yaml": "resources: [install.yaml, root.yaml]\n", "bootstrap/install.yaml": object("cm"), "bootstrap/root.yaml": of("root", "argocd", at("apps")),
			"apps/kustomization.yaml": "resources: [argocd.yaml, web.yaml, api.yaml]\n", "apps/argocd.yaml": of("argocd", "argocd", at("bootstrap")),
			"apps/web.yaml": of("web", "web", at("one")), "apps/api.yaml": of("api", "api", at("two")), "one/a.yaml": object("one"), "two/a.yaml": object("two"),
		}
		for _, from := range []string{".", "bootstrap", "apps"} {
			r := importing(t, circle, func(o *Options) { o.Path = from })
			got := fmt.Sprint(converted(r))
			if !strings.Contains(got, "/web") || !strings.Contains(got, "/api") || len(converted(r)) != 2 || len(r.Left()) > 0 {
				t.Errorf("%s, from %s: %s, left out %v", name, from, got, r.Left())
			}
		}
	}
	files := map[string]string{
		"infra/argocd/kustomization.yaml": "resources: [install.yaml, apps.yaml]\n", "infra/argocd/install.yaml": object("cm"),
		"infra/argocd/apps.yaml": set + "  generators: [{git: {repoURL: " + here + ", revision: HEAD, directories: [{path: 'infra/*'}]}}]\n  template: {metadata: {name: '{{path.basename}}'}, spec: {destination: {server: 'https://kubernetes.default.svc', namespace: x}, source: " + at("'{{path}}'") + "}}\n",
		"infra/web/a.yaml":       object("one"), "infra/api/a.yaml": object("two"),
	}
	// One beside the ApplicationSet is a component of the app that both make.
	files["infra/argocd/kustomization.yaml"] = "resources: [install.yaml, apps.yaml, extra.yaml]\n"
	files["infra/argocd/extra.yaml"] = application("extra", "x", at("infra/web"))
	for _, from := range []string{".", "infra/argocd"} {
		r := importing(t, files, func(o *Options) { o.Path = from })
		if got := fmt.Sprint(converted(r)); !strings.Contains(got, "/web") || !strings.Contains(got, "/api") || !strings.Contains(got, "argocd/extra") || len(r.Left()) > 0 {
			t.Errorf("an ApplicationSet that gives itself, from %s: %s, %v", from, got, r.Ledger)
		}
	}
}

// An app of apps on a plain folder has what is in it, whoever made it.
func TestAPlainFolderBelongsToTheAppThatReadsIt(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/s.yaml":   set + "  generators: [{list: {elements: [{app: eu}]}}]\n  template: {metadata: {name: 'root-{{app}}'}, spec: {destination: {server: 'https://kubernetes.default.svc', namespace: argocd}, source: " + at("kids") + "}}\n",
		"kids/web.yaml": application("web", "web", at("one")), "kids/api.yaml": application("api", "api", at("two")),
		"one/a.yaml": strings.Replace(configMap, "name: c", "name: one", 1), "two/a.yaml": strings.Replace(configMap, "name: c", "name: two", 1),
	}, func(o *Options) { o.Path = "." })
	same(t, "the components", converted(r), []string{"root-eu/api", "root-eu/web"})
	if left := r.Left(); len(left) > 0 {
		t.Errorf("left out: %v", left)
	}
}

// A chart that reads a large number right is no reason to refuse, and a wrong
// number is one wherever it stands.
func TestALargeNumberBesideWhatAChartMakesUp(t *testing.T) {
	chart := func(name, template string) map[string]string {
		return map[string]string{
			name + "/Chart.yaml":       "apiVersion: v2\nname: " + name + "\nversion: 1.0.0\n",
			name + "/templates/a.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: " + name + "}\ndata:\n  right: '{{ int64 .Values.acct }}'\n" + template,
		}
	}
	files, apps := map[string]string{}, []string{}
	for name, c := range map[string]struct{ values, template string }{
		"packed": {"", "  a: '{{ printf \"account=%v pass=%s\" .Values.acct (randAlphaNum 12) | b64enc }}'\n"},
		"signed": {"", "  a: '{{ .Values.acct | toString | replace \"+\" \"_\" }}-{{ randAlphaNum 4 }}'\n"},
		"listed": {"secrets: [{name: api, value: hunter2}]", "  a: '{{ range .Values.secrets }}{{ .name }}{{ end }}'\n"},
		"long":   {"password: hunter2", "  a: '{{ if lt (len .Values.password) 12 }}{{ fail \"too short\" }}{{ end }}'\n"},
		"short":  {"password: hunter2", "  a: '{{ if gt (len .Values.password) 16 }}{{ fail \"too long\" }}{{ end }}'\n"},
		"upper":  {"", "  a: '{{ .Values.acct | toString | upper }}-{{ randAlphaNum 4 }}'\n"},
		"timed":  {"", "  a: '{{ now | unixEpoch }}'\n"},
		"random": {"", "  a: '{{ randAlphaNum 40 | b64enc }}'\nport: {{ randInt 1 60000 }}\n"},
	} {
		for k, v := range chart(name, c.template) {
			files[k] = v
		}
		apps = append(apps, application(name, "n", "{repoURL: "+here+", path: "+name+", helm: {valuesObject: {"+c.values+"}, parameters: [{name: acct, value: '123456789012'}]}}"))
	}
	files["apps/a.yaml"] = strings.Join(apps, "---\n")
	r := importing(t, files, nil)
	want := map[string]any{"packed": "123456789012", "signed": "123456789012", "listed": int64(123456789012), "long": int64(123456789012), "short": int64(123456789012), "upper": "123456789012", "timed": int64(123456789012), "random": int64(123456789012)}
	if left := r.Left(); len(left) > 0 {
		t.Fatalf("left out: %v", left)
	}
	for name, w := range want {
		if got := dig(the(t, r.Record, "StackInstance", name), "components", name, "inputs", "acct"); got != w {
			t.Errorf("%s: %T %v, want %T %v", name, got, got, w, w)
		}
	}
	if strings.Contains(fmt.Sprint(r), "hunter2") {
		t.Error("a password is written")
	}
}

// Of two files with one Application's name, of which one names no namespace, the
// other is named, also where the first gives itself.
func TestASecondOfOneNameIsNamed(t *testing.T) {
	r := importing(t, map[string]string{
		"z/kustomization.yaml": "resources: [root.yaml, web.yaml]\n", "z/root.yaml": application("one", "argocd", at("a")), "z/web.yaml": application("web", "web", at("m")),
		"a/two.yaml": application("two", "argocd", at("z")), "c/two.yaml": strings.Replace(application("two", "other", at("m")), ", namespace: argocd}", "}", 1),
		"m/a.yaml": configMap,
	}, func(o *Options) { o.Path = "." })
	if left := r.Left(); len(left) != 1 || left[0].Object != "Application/argocd/two" {
		t.Errorf("left out: %v; %v", left, r.Ledger)
	}
}

// What an app of apps gives with other settings than its file has is read as given,
// and so is all that comes of it, before anything is read from a file.
func TestAnAppOfAppsWithAnotherPathKeepsWhatTheOldOneGives(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/root.yaml":                   application("root", "argocd", at("teams/overlay")),
		"teams/base/kustomization.yaml":    "resources: [team.yaml]\n",
		"teams/base/team.yaml":             application("team", "argocd", at("dev")),
		"teams/overlay/kustomization.yaml": "resources: [../base]\npatches:\n- target: {kind: Application}\n  patch: |-\n    - op: replace\n      path: /spec/source/path\n      value: prod\n",
		"dev/svc.yaml":                     application("svc-dev", "argocd", at("svc/dev")), "prod/svc.yaml": application("svc-prod", "argocd", at("m")),
		"svc/base/kustomization.yaml": "resources: [web.yaml]\n", "svc/base/web.yaml": application("web", "web", at("m")),
		"svc/dev/kustomization.yaml": "resources: [../base]\nnamePrefix: dev-\n", "m/a.yaml": configMap,
	}, func(o *Options) { o.Path = "." })
	if got := converted(r); slices.Contains(got, "web/web") || !slices.Contains(got, "svc-dev/dev-web") {
		t.Errorf("converted: %v", got)
	}
}

// An ApplicationSet is none of the apps of apps that may stand in one another.
func TestAnApplicationSetIsNoAppOfApps(t *testing.T) {
	files := map[string]string{
		"apps/s.yaml": set + "  generators: [{list: {elements: [{app: a1}]}}]\n  template: {metadata: {name: '{{app}}'}, spec: {destination: {server: 'https://kubernetes.default.svc', namespace: argocd}, source: " + at("d1") + "}}\n",
		"d5/web.yaml": application("web", "web", at("m")), "m/a.yaml": configMap,
	}
	for i := 1; i < deepest; i++ {
		files[fmt.Sprintf("d%d/a.yaml", i)] = application(fmt.Sprintf("a%d", i+1), "argocd", at(fmt.Sprintf("d%d", i+1)))
	}
	r := importing(t, files, nil)
	same(t, "the components", converted(r), []string{"a5/web"})
	if left := r.Left(); len(left) > 0 {
		t.Errorf("left out: %v", left)
	}
}
