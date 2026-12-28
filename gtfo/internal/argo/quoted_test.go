// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

// clients are the ways a client that the scanner knows takes a password, the
// words of one command each; %s is the password.
var clients = [][]string{
	{"mysql", "-p%s"}, {"mysqldump", "-u", "root", "-p%s", "shop"}, {"mariadb", "-p%s"}, {"mariadb-dump", "-uroot", "-p%s", "shop"},
	{"curl", "-u", "me:%s", "https://h"}, {"curl", "-sSume:%s", "https://h"}, {"curl", "--user", "me:%s", "https://h"}, {"curl", "--user=me:%s", "https://h"},
	{"redis-cli", "-h", "h", "-a", "%s", "ping"}, {"valkey-cli", "-a", "%s"},
	{"sshpass", "-p", "%s", "ssh", "h"}, {"sshpass", "-v", "-p%s", "ssh", "h"},
	{"docker", "login", "-u", "a", "-p", "%s", "h"}, {"podman", "login", "-p%s", "h"}, {"nerdctl", "login", "-p", "%s"},
	{"helm", "registry", "login", "-u", "a", "-p", "%s", "h"}, {"oc", "login", "-p", "%s"}, {"az", "login", "-u", "a", "-p", "%s"},
}

// A password is seen however it is quoted: as a word of a list, whatever is in it,
// and in a text with the quotes around it, around its option too, or around each word.
func TestAQuotedPasswordOfEachClientIsSeen(t *testing.T) {
	seen := func(what string, v any) {
		t.Helper()
		text, err := yaml.Marshal(map[string]any{"spec": map[string]any{"containers": []any{map[string]any{"name": "a", "command": v}}}})
		must(t, err)
		var pod doc
		must(t, yaml.Unmarshal(text, &pod))
		if where := written(pod); where == "" || strings.Contains(where, "hunter2") {
			t.Errorf("%s %q: %q", what, v, where)
		}
	}
	for _, client := range clients {
		for _, password := range []string{"hunter2", "hunter2 bar", "foo hunter2", "hunter2;x", "a&hunter2", "a|hunter2", "it's hunter2", `a"hunter2`, "'hunter2", " hunter2"} {
			var words []any
			for _, w := range client {
				words = append(words, strings.ReplaceAll(w, "%s", password))
			}
			seen("list", words)
			// What stands before it in the list hides nothing.
			if client[0] != "sshpass" {
				first := slices.IndexFunc(client, func(w string) bool { return strings.HasPrefix(w, "-") })
				seen("list", slices.Insert(slices.Clone(words), first, any("-e"), any("select 'a'; select \"b\" | c & it's")))
			}
			for _, quote := range []string{"'", `"`} {
				if strings.ContainsAny(password, `'"`) {
					continue
				}
				var some, all []string
				for _, w := range client {
					one := strings.ReplaceAll(w, "%s", password)
					all = append(all, quote+one+quote)
					if one != w {
						w = quote + one + quote
					}
					some = append(some, w)
				}
				seen("text", strings.Join(some, " "))
				seen("text", strings.Join(all, " "))
				if password[0] != ' ' {
					seen("text", fmt.Sprintf(strings.ReplaceAll(strings.Join(client, " "), "%s", "%[1]s"), quote+password+quote))
				}
			}
		}
	}
}

// A word that is the start of a command itself is read as one.
func TestACommandBegunInOneWordIsSeen(t *testing.T) {
	for _, one := range []string{`["docker login", -u, a, -p, hunter2]`, `["redis-cli -h h", -a, hunter2]`, `["mysql -h h", -phunter2]`,
		`[sh, -c, 'exec mysql "$@"', --, -e, "SELECT 1; SELECT 2", -phunter2]`, `[sh, -c, 'exec mysql "$@"', --], args: [-e, "SELECT 1; SELECT 2", -phunter2]`,
		`[redis-cli, -a, $hunter2]`, `[redis-cli, -a, "-hunter2!", ping]`, `"redis-cli -a '-hunter2!' ping"`, `[docker, login, -p, "-hunter2!", h]`, "[redis-cli, -a, '`hunter2`', ping]", "\"redis-cli -a '`hunter2`' ping\"", `"sshpass '-p' \"-hunter2!\" ssh h"`, `"redis-cli \"-a\" \\\n  hunter2 ping"`, `[sshpass, -p$hunter2, ssh, h]`, `"redis-cli -a '$hunter2' ping"`,
	} {
		var pod doc
		must(t, yaml.Unmarshal([]byte("spec: {containers: [{name: a, command: "+one+"}]}"), &pod))
		if where := written(pod); where == "" || strings.Contains(where, "hunter2") {
			t.Errorf("%s: %q", one, where)
		}
	}
}

// What a client takes from a variable, or takes as no password, stays.
func TestAClientWithoutAPasswordIsKept(t *testing.T) {
	for _, one := range []string{
		`[mysql, "-h", "my db", -P3306]`, `[mysql, -p, "my db"]`, `[redis-cli, -a, "", ping]`, `[redis-cli, -a, $REDIS_AUTH]`, `"redis-cli -a \"$pw\" ping"`, `"redis-cli -a '$PASSWORD' ping"`, `"redis-cli \"-a\" \\\n  \"$REDIS_PASSWORD\" ping"`, `"docker login \"-p\" \\\n  \"$TOKEN\" \\\n -uci2 h"`, `[docker, login, "-p$(REGISTRY)", -uci2, h]`, `[mysql, -p, -hdb1]`, "\"redis-cli -a `cat /run/pw` ping\"", "'redis-cli -a \"`cat /run/pw`\" ping'", `[mysql, -e, "select 1; select -px"]`, `"mysql '-p' 'db'"`, `"mysql \"-h\" \"h\" '-P3306'"`,
		`[redis-cli, -a, "$(REDIS_AUTH)", ping]`, `"redis-cli '-a' \"$REDIS_AUTH\" ping"`, `"redis-cli ping && ls '-a' '/data'"`,
		`[sshpass, -p, "$(PW)", ssh, -p, "2222", h]`, `"sshpass '-e' ssh '-p' '2222' h"`, `[docker, login, -u, a, -p, "$(TOKEN)"]`, `"docker login '-u' 'a' '-p' \"$TOKEN\" h"`,
		`[curl, -u, "me:$(PASSWORD)", h]`, `[curl, -H, "Accept: a/b; q=1", h]`, `"curl '-H' 'Accept: a/b' h"`, `[sh, -c, "mysqladmin ping -h db", "--", "-x"]`,
	} {
		var pod doc
		must(t, yaml.Unmarshal([]byte("spec: {containers: [{name: a, command: "+one+"}]}"), &pod))
		if where := written(pod); where != "" {
			t.Errorf("%s holds no password: %q", one, where)
		}
	}
}

// Whatever a folder is kept for, the report says to read its files: here for what
// kubectl left on an object, for a hook, for a Secret, for a text with ${ in it.
func TestEachKeptFolderSaysToReadIt(t *testing.T) {
	pod := func(annotations, spec string) string {
		return "apiVersion: v1\nkind: Pod\nmetadata: {name: db, annotations: {" + annotations + "}}\nspec: {containers: [{name: db, image: mysql, command: " + spec + "}]}\n"
	}
	last := lastApplied + `: "{}"`
	r := importing(t, map[string]string{
		"apps/a.yaml":    application("applied", "a", at("applied")) + "---\n" + application("hook", "b", at("hook")) + "---\n" + application("secret", "c", at("secret")) + "---\n" + application("text", "d", at("text")) + "---\n" + application("plain", "e", at("plain")) + "---\n" + application("leak", "f", at("leak")),
		"applied/a.yaml": pod(last, "[mysqld]"),
		"hook/a.yaml":    pod("", "[mysqld]") + "---\n" + pod(hookAnnotation+": PreSync", "[mysqld]"),
		"secret/a.yaml":  "apiVersion: v1\nkind: Secret\nmetadata: {name: s}\nstringData: {a: hunter2}\n",
		"text/a.yaml":    pod("", `[echo, "${HOME}"]`),
		"plain/a.yaml":   pod("", "[mysqld]"),
		"leak/a.yaml":    pod(last, `[mysql, "-phunter2 bar"]`),
	}, nil)
	if strings.Contains(fmt.Sprint(r.Packages), "hunter2") {
		t.Error("a password is in the files")
	}
	for _, e := range r.Ledger {
		app := e.Object[strings.LastIndex(e.Object, "/")+1:]
		says := strings.Contains(fmt.Sprint(e.Notes), "Read them for a password")
		switch app {
		case "applied", "hook", "secret", "text":
			if !says || e.Why != "" {
				t.Errorf("%s: why %q, notes %q", app, e.Why, e.Notes)
			}
		case "plain":
			if says {
				t.Errorf("a folder read from Git isn't in Bundt's files: %q", e.Notes)
			}
		case "leak":
			if !strings.Contains(e.Why, "move it to a Secret") || strings.Contains(e.Why, "hunter2") {
				t.Errorf("leak: why %q", e.Why)
			}
		default:
			t.Errorf("an entry of %s", e.Object)
		}
	}
	if len(r.Ledger) != 6 {
		t.Errorf("%d entries", len(r.Ledger))
	}
}

// A message doesn't quote a password that quotes hide from the patterns.
func TestAMessageLeavesOutAQuotedPassword(t *testing.T) {
	for _, said := range []string{"run mysql '-pfoo hunter2'", `'redis-cli' "-a" "a hunter2" ping`, `run mysql -p"foo hunter2"`, "curl -u 'me:foo hunter2' h", "redis-cli -a '-hunter2!' ping"} {
		if got := scrubbed(said); strings.Contains(got, "hunter2") {
			t.Errorf("%s: %s", said, got)
		}
	}
	if said := `mysql '-h' "db" failed`; scrubbed(said) != said {
		t.Errorf("%s: %s", said, scrubbed(said))
	}
}
