// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// A proven chart is kept: composing again with the same gtfo, states,
// converted objects and module source, over the same written files, gives
// the same chart and the same proof, so neither is redone (BND-488).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"sync"
)

// proof is <out>/proofs/<package>.json.
type proof struct {
	Inputs   string       `json:"inputs"`
	Charts   []provenFile `json:"charts"`
	Findings []Finding    `json:"findings,omitempty"`
	Notes    []string     `json:"notes,omitempty"`
}

type provenFile struct {
	Dir    string             `json:"dir"` // under <out>
	Files  string             `json:"files"`
	Spec   *ChartSpec         `json:"spec"`
	Verify *FleetVerification `json:"verify"`
}

// thisBinary is a digest of the running gtfo, so a new one composes again.
var thisBinary = sync.OnceValue(func() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	f, err := os.Open(p)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
})

// BuildVersion identifies the executable that generated an import bundle.
func BuildVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		if info.Main.Version != "" && info.Main.Version != "(devel)" {
			return info.Main.Version
		}
		var revision string
		var modified bool
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.revision":
				revision = setting.Value
			case "vcs.modified":
				modified = setting.Value == "true"
			}
		}
		if revision != "" && !modified {
			return "git:" + revision
		}
	}
	if digest := thisBinary(); digest != "" {
		return "sha256:" + digest
	}
	return ""
}

// proofInputs is a digest of everything a Package's chart is composed from,
// or "" when gtfo cannot tell, which composes again.
func proofInputs(pkg, version string, insts []*FleetInstance, moduleDir string, k *KCC, portable bool) string {
	if thisBinary() == "" {
		return ""
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	moduleID := moduleDir
	if portable {
		moduleID = ""
	}
	_ = enc.Encode([]string{thisBinary(), pkg, version, moduleID})
	for _, in := range insts {
		res := ConvertState(in.State, k, Options{DeletionPolicy: "abandon"})
		state, err := os.ReadFile(in.StatePath)
		if err != nil {
			return ""
		}
		if err := enc.Encode([]any{in.Name, in.Unit, state, in.Source, in.Ref, in.Modules, res.Objects}); err != nil {
			return ""
		}
	}
	if moduleDir != "" {
		if err := hashModule(h, moduleDir, map[string]bool{}); err != nil {
			return ""
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

var localModule = regexp.MustCompile(`(?m)^\s*source\s*=\s*"(\.\.?/[^"]*)"`)

// hashModule hashes a module's Terraform and OpenTofu files and those of the local modules it
// calls.
func hashModule(h io.Writer, dir string, seen map[string]bool) error {
	dir = filepath.Clean(dir)
	if seen[dir] {
		return nil
	}
	seen[dir] = true
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !isRootFile(n) && filepath.Ext(n) != ".json" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %d\n%s", n, len(b), b)
		for _, m := range localModule.FindAllSubmatch(b, -1) {
			if err := hashModule(h, filepath.Join(dir, string(m[1])), seen); err != nil {
				return err
			}
		}
	}
	return nil
}

// hashTree is a digest of every file under dir, or "".
func hashTree(dir string) string {
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s %d\n%s", rel, len(b), b)
		return nil
	})
	if err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

func proofPath(out, pkg string) string { return filepath.Join(out, "proofs", pkg+".json") }

// readProof is the Package's earlier proof, if it was made from these inputs
// and its chart is as it was written.
func readProof(out, pkg, inputs string) *proof {
	b, err := os.ReadFile(proofPath(out, pkg))
	if err != nil || inputs == "" {
		return nil
	}
	var p proof
	if json.Unmarshal(b, &p) != nil || p.Inputs != inputs || len(p.Charts) == 0 {
		return nil
	}
	for _, c := range p.Charts {
		if c.Spec == nil || c.Verify == nil || !c.Verify.OK() || hashTree(filepath.Join(out, c.Dir)) != c.Files {
			return nil
		}
	}
	return &p
}

// writeProof keeps a Package's proof, or drops an earlier one when this
// composing did not prove every chart.
func writeProof(out, pkg, inputs string, res *FleetResult, notes []string) error {
	p := proof{Inputs: inputs, Findings: res.Findings, Notes: notes}
	ok := inputs != "" && len(res.Blocked) == 0 && len(res.Charts) > 0
	for _, c := range res.Charts {
		if !ok || c.Verify == nil || !c.Verify.OK() {
			ok = false
			break
		}
		rel, err := filepath.Rel(out, c.Dir)
		if err != nil {
			return err
		}
		p.Charts = append(p.Charts, provenFile{Dir: rel, Files: hashTree(c.Dir), Spec: c.Spec, Verify: c.Verify})
	}
	path := proofPath(out, pkg)
	if !ok {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// result is a kept proof as composing would have returned it.
func (p *proof) result(out string) *FleetResult {
	r := &FleetResult{Findings: p.Findings}
	for _, c := range p.Charts {
		r.Charts = append(r.Charts, &FleetComposed{Spec: c.Spec, Dir: filepath.Join(out, c.Dir), Verify: c.Verify})
	}
	return r
}
