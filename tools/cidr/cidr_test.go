// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package cidr checks lib/_cidr.tpl against go-cidr, the library Terraform's
// cidrsubnet calls, at the version Terraform pins.
package cidr

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/big"
	"math/rand/v2"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/apparentlymart/go-cidr/cidr"
)

type testCase struct {
	Prefix  string `json:"p"`
	Newbits any    `json:"b"`
	Netnum  any    `json:"n"`
}

// render runs cidrsubnet on every case in one helm template.
func render(t *testing.T, cases []testCase) (string, error) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	lib, err := os.ReadFile(filepath.Join("..", "..", "lib", "_cidr.tpl"))
	if err != nil {
		t.Fatal(err)
	}
	values, err := json.Marshal(map[string]any{"cases": cases})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, content := range map[string]string{
		"Chart.yaml":          "apiVersion: v2\nname: cidr\nversion: 1.0.0\n",
		"templates/_cidr.tpl": string(lib),
		"templates/out.yaml":  "{{- range $i, $c := .Values.cases }}\nc{{ $i }}: {{ include \"cidrsubnet\" (list $c.p $c.b $c.n) }}\n{{- end }}\n",
		"values.json":         string(values),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("helm", "template", "x", dir, "-f", filepath.Join(dir, "values.json")).CombinedOutput()
	return string(out), err
}

func TestMatchesGoCidr(t *testing.T) {
	r := rand.New(rand.NewPCG(19, 19))
	var cases []testCase
	var want []string
	for range 20000 {
		have := r.IntN(33)
		newbits := r.IntN(33 - have)
		count := uint64(1) << newbits
		netnum := []uint64{0, count - 1, r.Uint64N(count)}[r.IntN(3)]
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], r.Uint32())
		// Bits after the prefix stay set: they are to be cleared.
		prefix := fmt.Sprintf("%s/%d", net.IP(b[:]), have)
		_, network, err := net.ParseCIDR(prefix)
		if err != nil {
			t.Fatal(err)
		}
		block, err := cidr.SubnetBig(network, newbits, new(big.Int).SetUint64(netnum))
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, testCase{prefix, newbits, netnum})
		want = append(want, block.String())
	}
	check(t, cases, want)
}

// What `terraform console` (1.17.3) prints for cidrsubnet. Leading zeros are
// here because net.ParseCIDR, unlike Terraform's parser, refuses them.
func TestMatchesTerraformConsole(t *testing.T) {
	check(t, []testCase{
		{"100.72.0.0/13", 4, 2},
		{"10.1.2.3/16", 4, 1},
		{"010.001.0.0/016", 4, 1},
		{"10.0.0.0/16", 0, 0},
		{"0.0.0.0/0", 32, 4294967295},
	}, []string{
		"100.73.0.0/17",
		"10.1.16.0/20",
		"10.1.16.0/20",
		"10.0.0.0/16",
		"255.255.255.255/32",
	})
}

func check(t *testing.T, cases []testCase, want []string) {
	t.Helper()
	out, err := render(t, cases)
	if err != nil {
		t.Fatalf("helm template: %v\n%.2000s", err, out)
	}
	got := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if key, value, ok := strings.Cut(line, ": "); ok {
			got[key] = value
		}
	}
	for i, w := range want {
		if g := got[fmt.Sprintf("c%d", i)]; g != w {
			t.Fatalf("cidrsubnet(%q, %v, %v) = %q, want %s", cases[i].Prefix, cases[i].Newbits, cases[i].Netnum, g, w)
		}
	}
}

func TestRefuses(t *testing.T) {
	for _, c := range []struct {
		testCase
		want string
	}{
		{testCase{"10.0.0.0/16", 4, 16}, "number 16 blocks; netnum 16 is outside them"},
		{testCase{"10.0.0.0/16", 17, 0}, "has no room for 17 more bits"},
		{testCase{"10.0.0.0/16", -4, 0}, "whole numbers of 0 or more"},
		{testCase{"10.0.0.0/16", 4, -1}, "whole numbers of 0 or more"},
		{testCase{"10.0.0.0/16", 4, 1.5}, "whole numbers of 0 or more"},
		{testCase{"10.0.0.0/16", 4, "1"}, "whole numbers of 0 or more"},
		{testCase{"10.0.0.0/16", "a", 0}, "whole numbers of 0 or more"},
		{testCase{"10.0.0.0", 4, 0}, "is not an IPv4 range"},
		{testCase{"10.0.0.256/16", 4, 0}, "is not an IPv4 range"},
		{testCase{"10.0.0.0/33", 0, 0}, "is not an IPv4 range"},
		{testCase{"fd00::/48", 16, 0}, "is IPv6"},
	} {
		out, err := render(t, []testCase{c.testCase})
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("cidrsubnet(%q, %v, %v): got %v %s, want %q", c.Prefix, c.Newbits, c.Netnum, err, out, c.want)
		}
	}
}
