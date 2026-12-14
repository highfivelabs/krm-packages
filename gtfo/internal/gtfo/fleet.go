// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Fleet mode (BND-216): one state tells what exists, not what is
// configurable. Given every state of one root module, compose compares
// them: a field the instances set differently is a value, one they all
// set alike is fixed, one built from other values in every instance is
// derived and not exposed, one the provider computes is dropped, and a
// reference is wiring. Resources whose count or for_each differs become a
// list value or a toggle. The house rules still win: the placement block
// is always exposed. Where there are too few instances to tell, the
// ChartSpec carries questions for the customer.
//
// The states are grouped into flavors first: by the module's source and
// ref when known, else by the set of resource blocks. Each flavor gets its
// own chart, verified against every one of its instances with zero diff.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Field buckets.
const (
	BucketConstant  = "constant"  // the same in every instance: fixed, or a default
	BucketVaries    = "varies"    // a value
	BucketDerived   = "derived"   // built from other values in every instance: not exposed
	BucketComputed  = "computed"  // the provider's: dropped
	BucketReference = "reference" // wiring: a ref, not a value
)

// SpecLocal is a helper's result over a value: regionShort(region).
type SpecLocal struct {
	Name string `json:"name"`
	Fn   string `json:"fn"`
	Arg  string `json:"arg"`
}

// SpecFleet is what a fleet of states showed about a chart.
type SpecFleet struct {
	// Flavor keys the group of instances the chart was composed from.
	Flavor string `json:"flavor"`
	// Grouping is how: source (module source and ref) or fingerprint
	// (the set of resource blocks).
	Grouping     string `json:"grouping"`
	Source       string `json:"source,omitempty"`
	Ref          string `json:"ref,omitempty"`
	MinInstances int    `json:"minInstances"`
	// Reference is the instance whose values are the chart's defaults.
	Reference string         `json:"reference"`
	Instances []SpecInstance `json:"instances"`
	Shapes    []SpecShape    `json:"shapes,omitempty"`
	Fields    []SpecField    `json:"fields"`
}

// SpecInstance is one instance and the values that render it.
type SpecInstance struct {
	Name  string `json:"name"`
	State string `json:"state"`
	// Unit is the Terragrunt unit (its path) the instance is, when the
	// chart was composed from a structure map's units.
	Unit             string         `json:"unit,omitempty"`
	Tool             string         `json:"tool,omitempty"`
	Form             string         `json:"form,omitempty"`
	TerraformVersion string         `json:"terraformVersion,omitempty"`
	Values           map[string]any `json:"values"`
}

// SpecShape is a resource block whose count or for_each differs.
type SpecShape struct {
	Resource string `json:"resource"`
	Address  string `json:"address"`
	// Shape is list (count), map (for_each) or toggle (0 or 1).
	Shape  string         `json:"shape"`
	Value  string         `json:"value"`
	Counts map[string]int `json:"counts"`
}

// SpecField is one field's bucket.
type SpecField struct {
	Resource string `json:"resource,omitempty"`
	Path     string `json:"path"`
	Bucket   string `json:"bucket"`
	// Value is the value it binds (a list value's field as list.field).
	Value    string `json:"value,omitempty"`
	Template string `json:"template,omitempty"`
	// Distinct counts the different values across instances (and
	// elements); an absent field counts as one.
	Distinct      int    `json:"distinct"`
	ProviderFills bool   `json:"providerFills,omitempty"`
	Note          string `json:"note,omitempty"`
	// SourceExpr is the module source's argument for the field and what
	// it is built from (node_config.machine_type = var.machine_type),
	// when the source is given and holds it.
	SourceExpr string `json:"sourceExpr,omitempty"`
}

// SpecQuestion is a decision for the customer, machine-readable so an
// agent can ask it later.
type SpecQuestion struct {
	ID      string              `json:"id"`
	Kind    string              `json:"kind"`
	Text    string              `json:"text"`
	Fields  []SpecQuestionField `json:"fields,omitempty"`
	Options []SpecOption        `json:"options"`
	Default string              `json:"default"`
}

type SpecQuestionField struct {
	Resource string `json:"resource,omitempty"`
	Path     string `json:"path"`
	Value    any    `json:"value,omitempty"`
	Template string `json:"template,omitempty"`
}

type SpecOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// FleetOptions steer ComposeFleet.
type FleetOptions struct {
	Out     string
	Package string // explicit Package identity for a single chart
	Single  string
	Calls   []string
	Prefix  string
	// Environment is every instance's environment unless it gives its own.
	Environment string
	Version     string
	// MinInstances is how many instances a flavor needs before a field
	// the same in all of them is trusted as fixed (default 3).
	MinInstances int
	Schema       *ProviderSchema
	// Source is the module's source (ReadModule), read as evidence
	// beside the states (sourcefleet.go); nil composes from the states
	// alone.
	Source *Module

	// cases and caseFindings are set by ComposeFromSource: the inputs
	// each synthetic instance was evaluated from.
	cases          []InputCase
	caseFindings   []SpecFinding
	reportOut      string
	portableOutput bool
}

// FleetComposed is one chart composed from a flavor.
type FleetComposed struct {
	Spec   *ChartSpec
	Dir    string
	Verify *FleetVerification
}

// FleetResult is a fleet's charts, with the conversions' findings.
type FleetResult struct {
	Charts   []*FleetComposed
	Findings []Finding
	// Blocked says what kept a chart from being written.
	Blocked []string
}

type fleetMember struct {
	inst    *FleetInstance
	callKey string // the call's key (vpc), "" for the root module or a single chart
	objs    []*Object
	res     []SpecRes
	attrs   map[string]map[string]any // Terraform attributes by address
	place   placement
	vals    map[string]any // this instance's values
}

type placement struct {
	project, region, network, subnet, codeName, env, short string
	labels                                                 map[string]any
}

type fleetFlavor struct {
	key, grouping, source, ref string
	members                    []*fleetMember
	blocks                     map[string]bool
	findings                   []SpecFinding
	questions                  []SpecQuestion
}

// ComposeFleet composes one chart per flavor of each call (or of the
// whole root module with Single), compiles it and verifies it against
// every instance.
func ComposeFleet(insts []*FleetInstance, k *KCC, opt FleetOptions) (*FleetResult, error) {
	if len(insts) == 0 {
		return nil, fmt.Errorf("no states")
	}
	if opt.MinInstances <= 0 {
		opt.MinInstances = 3
	}
	if opt.Version == "" {
		opt.Version = "0.1.0"
	}
	insts = sortedInstances(insts)
	if opt.Source != nil {
		applySourceGrouping(insts, opt.Source)
	}
	out := &FleetResult{}
	calls := map[string][]*fleetMember{}
	for _, in := range insts {
		res := ConvertState(in.State, k, Options{DeletionPolicy: "abandon"})
		for _, f := range res.Findings {
			f.Source = in.Name + ": " + f.Source
			out.Findings = append(out.Findings, f)
		}
		attrs := map[string]map[string]any{}
		for _, r := range in.State.Instances() {
			attrs[r.Address] = r.Attrs
		}
		byCall := map[string]*fleetMember{}
		for _, o := range res.Objects {
			name, key := componentName(o.Call), o.Call
			if opt.Single != "" {
				name, key = opt.Single, ""
			}
			m := byCall[name]
			if m == nil {
				m = &fleetMember{inst: in, callKey: key, attrs: attrs}
				byCall[name] = m
				calls[name] = append(calls[name], m)
			}
			m.objs = append(m.objs, o)
		}
	}
	want := map[string]bool{}
	for _, c := range opt.Calls {
		want[componentName(c)] = true
	}
	for _, call := range sortedKeys(calls) {
		if len(want) > 0 && !want[call] {
			continue
		}
		flavors := groupFlavors(calls[call])
		if opt.Package != "" && len(flavors) != 1 {
			out.Blocked = append(out.Blocked, opt.Package+": its units have incompatible shapes for the chosen Package")
			continue
		}
		for _, fl := range flavors {
			// A root module with a known source is named for its module
			// (app-stack), a call for the call.
			mod := call
			if fl.grouping == "source" && fl.members[0].callKey == "" && opt.Single == "" {
				mod = moduleName(fl.source)
			}
			name := sanitize(strings.Trim(opt.Prefix+"-"+mod, "-"))
			if len(flavors) > 1 {
				name = sanitize(name + "-" + flavorSuffix(fl))
			}
			spec, err := composeFlavor(name, fl, opt)
			if err != nil {
				return out, fmt.Errorf("%s: %w", name, err)
			}
			spec.Metadata.Package = opt.Package
			if opt.portableOutput && spec.ModuleSource != nil && filepath.IsAbs(spec.ModuleSource.Dir) {
				spec.ModuleSource.Dir = filepath.Base(spec.ModuleSource.Dir)
			}
			if blocked := declareSecrets(spec, k, fl.members); len(blocked) > 0 {
				for _, b := range blocked {
					out.Blocked = append(out.Blocked, name+": "+b)
				}
				continue
			}
			var outputs map[string]outputRef
			if mod := opt.Source; mod != nil && fl.members[0].callKey == "" {
				outputs = declareOutputs(spec, mod, k)
			}
			dir := filepath.Join(opt.Out, name)
			if err := Compile(spec, dir); err != nil {
				return out, fmt.Errorf("%s: compile: %w", name, err)
			}
			objs := map[string][]*Object{}
			for _, m := range fl.members {
				objs[m.inst.Name] = m.objs
			}
			if err := checkOutputs(spec, dir, fl.members, outputs); err != nil {
				return out, fmt.Errorf("%s: outputs: %w", name, err)
			}
			// Written again: the chart's files hold what the check found.
			if len(outputs) > 0 {
				if err := Compile(spec, dir); err != nil {
					return out, fmt.Errorf("%s: compile: %w", name, err)
				}
			}
			v := VerifyFleet(spec, dir, objs)
			switch {
			case opt.Package != "" || opt.portableOutput:
				v.renameDiagnosticPath(dir, name)
			case opt.reportOut != "":
				v.renameDiagnosticPath(dir, filepath.Join(opt.reportOut, name))
			}
			if err := os.WriteFile(filepath.Join(dir, "verify.md"), []byte(FleetVerifyReport(v)), 0o644); err != nil {
				return out, err
			}
			out.Charts = append(out.Charts, &FleetComposed{Spec: spec, Dir: dir, Verify: v})
		}
	}
	return out, nil
}

// groupFlavors groups a call's instances by module source and ref, or by
// the set of resource blocks where the source is not known, largest
// first, and records drift.
func groupFlavors(ms []*fleetMember) []*fleetFlavor {
	byKey := map[string]*fleetFlavor{}
	for _, m := range ms {
		blocks := map[string]bool{}
		for _, o := range m.objs {
			b, _, _ := splitAddress(relAddress(o.Source, m.callKey))
			blocks[b] = true
		}
		var src ModuleSource
		if m.callKey == "" {
			src = ModuleSource{m.inst.Source, m.inst.Ref}
		} else if s, ok := m.inst.Modules[m.callKey]; ok {
			src = s
		}
		key, grouping := "", "source"
		if src.Source != "" {
			key = "source:" + src.Source + "@" + src.Ref
		} else {
			grouping = "fingerprint"
			key = "fingerprint:" + shortHash(strings.Join(sortedKeys(blocks), "\n"))
		}
		fl := byKey[key]
		if fl == nil {
			fl = &fleetFlavor{key: key, grouping: grouping, source: src.Source, ref: src.Ref, blocks: map[string]bool{}}
			byKey[key] = fl
		}
		fl.members = append(fl.members, m)
		for b := range blocks {
			fl.blocks[b] = true
		}
	}
	var fls []*fleetFlavor
	for _, k := range sortedKeys(byKey) {
		fls = append(fls, byKey[k])
	}
	sort.SliceStable(fls, func(i, j int) bool { return len(fls[i].members) > len(fls[j].members) })
	names := func(f *fleetFlavor) string {
		var n []string
		for _, m := range f.members {
			n = append(n, m.inst.Name)
		}
		return strings.Join(n, ", ")
	}
	for i, f := range fls {
		for _, g := range fls[:i] {
			if f.grouping == "source" && g.grouping == "source" && f.source == g.source {
				f.findings = append(f.findings, SpecFinding{Reason: fmt.Sprintf("version drift: %s %s %s at ref %q, while %s %s ref %q (a separate chart); upgrading joins the larger flavor", names(f), verb(f, "runs", "run"), f.source, f.ref, names(g), verb(g, "runs", "run"), g.ref)})
				break
			}
			if f.grouping != "fingerprint" || g.grouping != "fingerprint" {
				continue
			}
			var missing, extra []string
			for _, b := range sortedKeys(g.blocks) {
				if !f.blocks[b] {
					missing = append(missing, b)
				}
			}
			for _, b := range sortedKeys(f.blocks) {
				if !g.blocks[b] {
					extra = append(extra, b)
				}
			}
			if len(missing)+len(extra) >= len(g.blocks) {
				continue // a different module, not drift
			}
			f.findings = append(f.findings, SpecFinding{Reason: fmt.Sprintf("drift: %s %s from %s (a larger flavor) by resources: lacking %v, adding %v. Drift to fix, or an optional part of one module (count or for_each 0); a fleet manifest giving the module's source and ref groups them into one chart with a toggle", names(f), verb(f, "differs", "differ"), names(g), missing, extra)})
			var fields []SpecQuestionField
			for _, b := range missing {
				fields = append(fields, SpecQuestionField{Path: b, Value: "absent"})
			}
			for _, b := range extra {
				fields = append(fields, SpecQuestionField{Path: b, Value: "present"})
			}
			f.questions = append(f.questions, SpecQuestion{
				Kind:   "drift",
				Text:   fmt.Sprintf("%s %s from %s by %d resource(s). Is that drift to fix, or an optional part of the same module?", names(f), verb(f, "differs", "differ"), names(g), len(fields)),
				Fields: fields,
				Options: []SpecOption{
					{"drift", "Drift: keep a separate chart, and fix the instances"},
					{"optional", "Optional: one chart, with a toggle for these resources"},
				},
				Default: "drift",
			})
			break
		}
	}
	return fls
}

// moduleName is a module source's last path segment:
// git::https://host/platform/app-stack.git//modules/x is x.
func moduleName(source string) string {
	s := source
	if i := strings.Index(s, "?"); i >= 0 {
		s = s[:i]
	}
	if i := strings.LastIndex(s, "//"); i > strings.Index(s, "://")+2 {
		s = s[i+2:]
	}
	s = strings.TrimSuffix(strings.TrimRight(s, "/"), ".git")
	return orDefault(lastSegment(s), "root")
}

func verb(f *fleetFlavor, one, many string) string {
	if len(f.members) == 1 {
		return one
	}
	return many
}

func flavorSuffix(f *fleetFlavor) string {
	if f.grouping == "source" {
		return orDefault(f.ref, "noref")
	}
	return strings.TrimPrefix(f.key, "fingerprint:")
}

// relAddress is an address relative to its root module call.
func relAddress(addr, call string) string {
	if call == "" {
		return addr
	}
	rest := strings.TrimPrefix(addr, "module."+call)
	if strings.HasPrefix(rest, "[") {
		if i := bracketEnd(rest, 0); i > 0 {
			rest = rest[i:]
		}
	}
	return strings.TrimPrefix(rest, ".")
}

// splitAddress splits an address into its block (no instance keys), the
// instance keys as written, and the key a template sees (https, 0).
func splitAddress(addr string) (block, raw, key string) {
	var b, r strings.Builder
	var keys []string
	for i := 0; i < len(addr); {
		if addr[i] != '[' {
			b.WriteByte(addr[i])
			i++
			continue
		}
		end := bracketEnd(addr, i)
		if end < 0 {
			b.WriteString(addr[i:])
			break
		}
		g := addr[i:end]
		r.WriteString(g)
		k := g[1 : len(g)-1]
		if u, err := strconv.Unquote(k); err == nil {
			k = u
		}
		keys = append(keys, k)
		i = end
	}
	return b.String(), r.String(), strings.Join(keys, "-")
}

// bracketEnd is the index after the ] closing the [ at i, quotes honoured.
func bracketEnd(s string, i int) int {
	inQ := false
	for j := i + 1; j < len(s); j++ {
		switch {
		case s[j] == '\\' && inQ:
			j++
		case s[j] == '"':
			inQ = !inQ
		case s[j] == ']' && !inQ:
			return j + 1
		}
	}
	return -1
}

// fslot is one resource of the chart: the same address (and kind) in
// every instance.
type fslot struct {
	id, kind, block, tfType, tfName string
	labelled, stateful              bool
	fixed                           bool   // one key of a count or for_each every instance has
	shape                           string // single, toggle, list, map
	elems                           [][]*felem
	value                           string // the list or toggle value
}

type felem struct {
	m        int
	raw, key string
	res      *SpecRes
	obj      *Object
}

func (s *fslot) all() []*felem {
	var out []*felem
	for _, es := range s.elems {
		out = append(out, es...)
	}
	return out
}

func (s *fslot) ranged() bool { return s.shape == "list" || s.shape == "map" }

var (
	digitKeyRE = regexp.MustCompile(`^\[[0-9]+\]$`)
	nonAlnumRE = regexp.MustCompile(`[^A-Za-z0-9]+`)
)

// fleetChooser builds a fleet chart.
type fleetChooser struct {
	chooser
	ms     []*fleetMember
	slots  []*fslot
	bySlot map[*fslot]int
	idOf   []map[string]*fslot // per member: object ID -> slot
	opt    FleetOptions
	fields []SpecField
	locals bool
	// src is the module source's evidence (nil without --source); srcCall
	// the call whose module it is; declared maps each declared variable
	// to the chart value it became.
	src      *SourceEvidence
	srcCall  string
	declared map[string]string
}

func composeFlavor(name string, fl *fleetFlavor, opt FleetOptions) (*ChartSpec, error) {
	ms := fl.members
	spec := &ChartSpec{
		APIVersion: ChartSpecAPIVersion,
		Kind:       "ChartSpec",
		Metadata:   SpecMeta{Name: name},
		Chart: SpecChart{
			Name:    name,
			Version: opt.Version,
		},
		Fleet: &SpecFleet{Flavor: fl.key, Grouping: fl.grouping, Source: fl.source, Ref: fl.ref, MinInstances: opt.MinInstances, Reference: ms[0].inst.Name},
	}
	var insts []*FleetInstance
	for _, m := range ms {
		insts = append(insts, m.inst)
	}
	call := ms[0].callKey
	spec.Source = SpecSource{Kind: "terraform-fleet", Call: call,
		Tool:             fleetTool(insts, func(s *State) string { return s.Tool }),
		Form:             fleetTool(insts, func(s *State) string { return s.Form }),
		TerraformVersion: fleetTool(insts, func(s *State) string { return s.TerraformVersion })}
	spec.Chart.Description = fmt.Sprintf("Composed by the Bundt chart composer from %d states of the %s.", len(ms), describeSource(spec.Source))
	f := &fleetChooser{chooser: chooser{spec: spec}, ms: ms, opt: opt, bySlot: map[*fslot]int{}}
	if opt.Source != nil {
		var notes []SpecFinding
		f.src, f.srcCall, notes = sourceFor(fl, opt)
		spec.Findings = append(spec.Findings, notes...)
	}

	// Normalize each instance.
	for _, m := range ms {
		m.res = nil
		for _, o := range m.objs {
			obj := deepCopy(o.Obj).(map[string]any)
			ann, _ := obj["metadata"].(map[string]any)["annotations"].(map[string]any)
			delete(ann, AnnAddress)
			m.res = append(m.res, SpecRes{ID: str(ann[AnnID]), Kind: o.Kind, Stateful: holdsData(o), Object: obj})
		}
		internalRefs(m.res, true)
		m.place = placementOf(m.res, m.inst, opt.Environment)
		m.vals = map[string]any{}
	}
	f.locals = true
	for _, m := range ms {
		if m.place.short == "" {
			f.locals = false
		}
	}
	f.slotsOf()

	// The placement block: always exposed (house rules).
	pl := func(m *fleetMember) map[string]string {
		return map[string]string{"projectId": m.place.project, "region": m.place.region, "network": m.place.network,
			"subnetwork": m.place.subnet, "codeName": m.place.codeName, "environment": m.place.env}
	}
	for _, p := range placementBlock {
		if p.Name == "labels" {
			continue
		}
		v := placementSpecValue(p, pl(ms[0])[p.Name])
		v.Evidence = "house-rule"
		distinct := map[string]bool{}
		for _, m := range ms {
			m.vals[v.Name] = pl(m)[v.Name]
			distinct[pl(m)[v.Name]] = true
		}
		f.put(v)
		b := BucketConstant
		if len(distinct) > 1 {
			b = BucketVaries
		}
		f.fields = append(f.fields, SpecField{Path: "values." + v.Name, Bucket: b, Value: v.Name, Distinct: len(distinct), Note: "placement: always a value (house rule)"})
	}
	f.placementDerivations(pl)
	lv := placementSpecValue(placementValueNamed("labels"), ms[0].place.labels)
	lv.Evidence = "house-rule"
	f.put(lv)
	for _, m := range ms {
		m.vals["labels"] = m.place.labels
	}
	f.put(SpecValue{Name: "deletionPolicy", Tier: TierAdoption, Type: "string", Default: "abandon",
		Description: "deletion-policy of resources that hold no data (stateful ones always abandon)."})
	f.put(SpecValue{Name: "names", Tier: TierOverride, Type: "object", Default: map[string]any{}, Identity: true,
		Description: "Full names by resource ID, replacing the codename convention for that resource, for an organization's own naming. References inside the chart follow."})
	if f.locals {
		spec.Locals = []SpecLocal{{Name: "regionShort", Fn: "regionShort", Arg: "region"}}
	}
	f.declareFromSource()

	for _, s := range f.slots {
		r, err := f.resource(s)
		if err != nil {
			return nil, err
		}
		spec.Resources = append(spec.Resources, r)
	}
	f.bindNames()
	if !f.locals || !usesLocal(spec, "regionShort") {
		spec.Locals = nil
	}
	f.countUses()
	f.sourceFindings()
	f.accountForVariables()
	if spec.ModuleSource != nil {
		spec.ModuleSource.Cases = opt.cases
	}
	spec.Findings = append(spec.Findings, opt.caseFindings...)
	var plain []SpecRes
	for _, r := range spec.Resources {
		if r.ForEach == "" && r.When == "" {
			plain = append(plain, r)
		}
	}
	spec.Outputs = outputsOf(plain)
	for _, r := range spec.Resources {
		spec.Source.Addresses = append(spec.Source.Addresses, r.Address)
	}
	sort.Strings(spec.Source.Addresses)
	for _, m := range ms {
		spec.Fleet.Instances = append(spec.Fleet.Instances, SpecInstance{Name: m.inst.Name, Unit: m.inst.Unit, State: filepath.Base(m.inst.StatePath),
			Tool: m.inst.State.Tool, Form: m.inst.State.Form, TerraformVersion: m.inst.State.TerraformVersion, Values: m.vals})
	}
	sort.SliceStable(f.fields, func(i, j int) bool {
		if f.fields[i].Resource != f.fields[j].Resource {
			return f.fields[i].Resource < f.fields[j].Resource
		}
		return f.fields[i].Path < f.fields[j].Path
	})
	spec.Fleet.Fields = f.fields
	spec.Findings = append(spec.Findings, fl.findings...)
	f.findings()
	spec.Questions = append(spec.Questions, fl.questions...)
	f.questions()
	for i := range spec.Questions {
		if spec.Questions[i].ID == "" {
			spec.Questions[i].ID = name + "." + spec.Questions[i].Kind
		}
	}
	return spec, nil
}

// placementOf finds an instance's placement literals as the one-state
// composer does.
func placementOf(res []SpecRes, in *FleetInstance, env string) placement {
	project := mostCommon(res, func(r SpecRes) string { return str(dig(r.Object, "metadata", "annotations", annProject)) })
	for _, r := range res {
		if r.Kind == "Project" {
			project = orDefault(str(dig(r.Object, "spec", "resourceID")), str(dig(r.Object, "metadata", "name")))
		}
	}
	region := mostCommon(res, func(r SpecRes) string {
		for _, f := range []string{"region", "location", "zone"} {
			s := str(dig(r.Object, "spec", f))
			if regionRE.MatchString(s) {
				return s
			}
			if m := zoneRE.FindStringSubmatch(s); m != nil {
				return m[1]
			}
		}
		return ""
	})
	network, subnet := networkNames(res)
	p := placement{project: project, region: region, network: network, subnet: subnet, short: RegionShort(region), env: orDefault(in.Environment, env), labels: commonLabels(res)}
	p.codeName = in.CodeName
	if p.codeName == "" {
		p.codeName = deriveCodeName(res, project)
		// A region in the shared prefix is the region's, not the codename's.
		for _, sfx := range []string{p.short, region} {
			if sfx != "" {
				p.codeName = strings.TrimSuffix(p.codeName, "-"+sfx)
			}
		}
	}
	return p
}

// sources are the literals a member's templates may name.
func (f *fleetChooser) sources(m *fleetMember, e *felem) []source {
	p := m.place
	s := []source{
		{ref: "values.subnetwork", lit: p.subnet, scope: networkScope("ComputeSubnetwork", "subnetwork")},
		{ref: "values.network", lit: p.network, scope: networkScope("ComputeNetwork", "network")},
		{ref: "values.projectId", lit: p.project},
		{ref: "values.region", lit: p.region},
		{ref: "values.codeName", lit: p.codeName, min: 3},
		{ref: "values.environment", lit: p.env, min: 3, scope: namesScope},
	}
	if f.locals {
		s = append(s, source{ref: "locals.regionShort", lit: p.short, min: 3})
	}
	for _, v := range f.spec.Values {
		if v.Evidence != "varies" || v.Tier != TierKnob {
			continue
		}
		if lit, ok := m.vals[v.Name].(string); ok {
			s = append(s, source{ref: "values." + v.Name, lit: lit, min: 3})
		}
	}
	if e != nil && e.key != "" {
		s = append(s, source{ref: "each.key", lit: e.key, min: 1})
	}
	return s
}

// placementDerivations records a varying placement value every instance
// builds from the others (the subnetwork as <codename>-<region short>).
func (f *fleetChooser) placementDerivations(pl func(*fleetMember) map[string]string) {
	for _, name := range []string{"network", "subnetwork", "projectId"} {
		var vals []string
		var srcs [][]source
		distinct := map[string]bool{}
		for _, m := range f.ms {
			vals = append(vals, pl(m)[name])
			distinct[pl(m)[name]] = true
			var s []source
			for _, x := range f.sources(m, nil) {
				if x.ref != "values."+name && x.ref != "values.network" && x.ref != "values.subnetwork" {
					x.scope = nil
					s = append(s, x)
				}
			}
			srcs = append(srcs, s)
		}
		if len(distinct) < 2 || vals[0] == "" {
			continue
		}
		if t, ok := derive("", "metadata.name", vals, srcs); ok {
			for i := range f.fields {
				if f.fields[i].Path == "values."+name {
					f.fields[i].Template = t
					f.fields[i].Note = "placement: always a value (house rule); every instance builds it as " + t
				}
			}
		}
	}
}

// slotsOf lines up every instance's objects by address and kind.
func (f *fleetChooser) slotsOf() {
	byKey := map[string]*fslot{}
	f.idOf = make([]map[string]*fslot, len(f.ms))
	for i, m := range f.ms {
		f.idOf[i] = map[string]*fslot{}
		ord := map[string]int{}
		for j, o := range m.objs {
			block, raw, key := splitAddress(relAddress(o.Source, m.callKey))
			ok := block + "|" + raw + "|" + o.Kind
			n := ord[ok]
			ord[ok]++
			sk := fmt.Sprintf("%s|%s|%d", block, o.Kind, n)
			s := byKey[sk]
			if s == nil {
				parts := strings.Split(block, ".")
				var nm []string
				for k := 0; k < len(parts); k++ {
					if parts[k] == "module" || parts[k] == "data" || k == len(parts)-2 {
						continue
					}
					nm = append(nm, parts[k])
				}
				tfName := parts[len(parts)-1]
				id := sanitize(lowerFirst(o.Kind) + "-" + strings.Join(nm, "-"))
				if n > 0 {
					id = fmt.Sprintf("%s-%d", id, n+1)
				}
				s = &fslot{id: id, kind: o.Kind, block: block, tfType: o.TFType, tfName: tfName, stateful: holdsData(o), elems: make([][]*felem, len(f.ms))}
				byKey[sk] = s
				f.bySlot[s] = len(f.slots)
				f.slots = append(f.slots, s)
			}
			s.labelled = s.labelled || o.Labelled
			s.elems[i] = append(s.elems[i], &felem{m: i, raw: raw, key: key, res: &m.res[j], obj: o})
			f.idOf[i][m.res[j].ID] = s
		}
	}
	// A count or for_each with the same keys in every instance is not a
	// list: each element is a resource of its own, compared by key.
	var slots []*fslot
	for _, s := range f.slots {
		keys, same := sameKeys(s)
		if !same {
			slots = append(slots, s)
			continue
		}
		for _, k := range keys {
			n := &fslot{fixed: true, kind: s.kind, block: s.block, tfType: s.tfType, tfName: s.tfName, stateful: s.stateful, labelled: s.labelled, elems: make([][]*felem, len(f.ms))}
			for i, es := range s.elems {
				for _, e := range es {
					if e.raw == k {
						n.elems[i] = append(n.elems[i], e)
						n.id = sanitize(s.id + "-" + e.key)
						f.idOf[i][e.res.ID] = n
					}
				}
			}
			slots = append(slots, n)
		}
	}
	f.slots = slots
	ids := map[string]int{}
	for _, s := range f.slots {
		ids[s.id]++
		if ids[s.id] > 1 {
			s.id = fmt.Sprintf("%s-%d", s.id, ids[s.id])
		}
		s.shape = shapeOf(s)
		if s.fixed {
			s.shape = "single"
		}
		for _, es := range s.elems {
			sort.SliceStable(es, func(a, b int) bool { return keyLess(es[a].raw, es[b].raw) })
		}
	}
}

// sameKeys says every instance has the slot with the same instance keys
// (and at least one key a template could not do without).
func sameKeys(s *fslot) ([]string, bool) {
	var keys []string
	for i, es := range s.elems {
		var ks []string
		for _, e := range es {
			ks = append(ks, e.raw)
		}
		sort.Strings(ks)
		if len(ks) == 0 {
			return nil, false
		}
		if i == 0 {
			keys = ks
			continue
		}
		if !reflect.DeepEqual(ks, keys) {
			return nil, false
		}
	}
	if len(keys) == 1 && (keys[0] == "" || keys[0] == "[0]") {
		return nil, false // a single resource already
	}
	return keys, true
}

func shapeOf(s *fslot) string {
	present, oneEach, numeric := 0, true, true
	for _, es := range s.elems {
		if len(es) > 0 {
			present++
		}
		if len(es) > 1 {
			oneEach = false
		}
		for _, e := range es {
			if e.raw != "" && e.raw != "[0]" {
				oneEach = false
			}
			if !digitKeyRE.MatchString(e.raw) {
				numeric = false
			}
		}
	}
	switch {
	case oneEach && present == len(s.elems):
		return "single"
	case oneEach:
		return "toggle"
	case numeric:
		return "list"
	}
	return "map"
}

func keyLess(a, b string) bool {
	if digitKeyRE.MatchString(a) && digitKeyRE.MatchString(b) {
		x, _ := strconv.Atoi(a[1 : len(a)-1])
		y, _ := strconv.Atoi(b[1 : len(b)-1])
		return x < y
	}
	return a < b
}

// leaf paths: maps are walked, everything else (lists, references inside
// the chart) is one leaf.
func leaves(v any, path []string, out map[string][]string) {
	m, ok := v.(map[string]any)
	if !ok || len(m) == 0 || m[targetKey] != nil {
		out[strings.Join(path, "\x1f")] = append([]string(nil), path...)
		return
	}
	for k, x := range m {
		leaves(x, append(path, k), out)
	}
}

func getPath(m map[string]any, path []string) (any, bool) {
	var cur any = m
	for _, k := range path {
		mm, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = mm[k]
		if !ok {
			return nil, false
		}
	}
	return cur, true
}

func putPath(m map[string]any, path []string, v any) {
	for _, k := range path[:len(path)-1] {
		n, ok := m[k].(map[string]any)
		if !ok {
			n = map[string]any{}
			m[k] = n
		}
		m = n
	}
	m[path[len(path)-1]] = v
}

func dropPath(m map[string]any, path []string) {
	for _, k := range path[:len(path)-1] {
		n, ok := m[k].(map[string]any)
		if !ok {
			return
		}
		m = n
	}
	delete(m, path[len(path)-1])
}

func jsonKey(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// identName makes a value name of words: ["versioning", "enabled"] is
// versioningEnabled.
func identName(parts ...string) string {
	var words []string
	for _, p := range parts {
		words = append(words, nonAlnumRE.Split(p, -1)...)
	}
	var b strings.Builder
	for _, w := range words {
		if w == "" {
			continue
		}
		if b.Len() == 0 {
			b.WriteString(strings.ToLower(w[:1]) + w[1:])
			continue
		}
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	s := b.String()
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		s = "v" + strings.ToUpper(s[:min(1, len(s))]) + s[min(1, len(s)):]
	}
	return s
}

func fieldName(path []string) string {
	p := path
	if len(p) > 0 && (p[0] == "spec" || p[0] == "metadata") {
		p = p[1:]
	}
	return identName(p...)
}

// put adds a value as given (chooser.add turns a nil default into "").
func (f *fleetChooser) put(v SpecValue) { f.spec.Values = append(f.spec.Values, v) }

func (f *fleetChooser) freeName(base, stem string) string {
	if f.value(base) == nil {
		return base
	}
	n := identName(stem, base)
	if f.value(n) == nil {
		return n
	}
	for i := 2; ; i++ {
		if c := fmt.Sprintf("%s%d", n, i); f.value(c) == nil {
			return c
		}
	}
}

// resource builds one chart resource from a slot, classifying each field.
func (f *fleetChooser) resource(s *fslot) (SpecRes, error) {
	elems := s.all()
	refE := elems[0]
	obj := deepCopy(refE.res.Object).(map[string]any)
	// Each instance's common labels are its labels value.
	for _, e := range elems {
		if ls, ok := dig(e.res.Object, "metadata", "labels").(map[string]any); ok {
			for k := range f.ms[e.m].place.labels {
				delete(ls, k)
			}
		}
	}
	if ls, ok := dig(obj, "metadata", "labels").(map[string]any); ok {
		for k := range f.ms[refE.m].place.labels {
			delete(ls, k)
		}
	}
	paths := map[string][]string{}
	for _, e := range elems {
		leaves(e.res.Object, nil, paths)
	}
	stem := identName(s.tfName)
	if s.ranged() {
		s.value = f.shapeValue(s, f.freeName(stem, strings.ToLower(s.kind)))
	}
	if s.shape == "toggle" {
		s.value = f.shapeValue(s, f.freeName(identName("enable", s.tfName), strings.ToLower(s.kind)))
	}
	itemFields := map[string]string{}
	itemVals := map[*felem]map[string]any{}
	for _, e := range elems {
		itemVals[e] = map[string]any{}
	}
	skip := map[string]bool{"apiVersion": true, "kind": true,
		"metadata\x1fannotations\x1f" + AnnID: true, "metadata\x1fannotations\x1f" + AnnDeletionPolicy: true}
	for _, pk := range sortedKeys(paths) {
		if skip[pk] {
			continue
		}
		path := paths[pk]
		dotted := strings.Join(path, ".")
		vals := make([]any, len(elems))
		present := make([]bool, len(elems))
		distinct := map[string]bool{}
		allPresent := true
		for i, e := range elems {
			vals[i], present[i] = getPath(e.res.Object, path)
			if present[i] {
				distinct[jsonKey(vals[i])] = true
			} else {
				allPresent = false
			}
		}
		nd := len(distinct)
		if !allPresent {
			nd++
		}
		field := SpecField{Resource: s.id, Path: dotted, Distinct: nd}
		var first any
		for i := range vals {
			if present[i] {
				first = vals[i]
				break
			}
		}
		// A reference inside the chart: wiring.
		if ref, ok := first.(map[string]any); ok && ref[targetKey] != nil {
			var tgt *fslot
			same := allPresent
			for i, e := range elems {
				r, _ := vals[i].(map[string]any)
				t := f.idOf[e.m][str(r[targetKey])]
				if t == nil || tgt != nil && t != tgt {
					same = false
				}
				tgt = t
			}
			if same && tgt != nil && !tgt.ranged() {
				out := map[string]any{}
				for k, v := range ref {
					out[k] = v
				}
				out[targetKey] = tgt.id
				putPath(obj, path, out)
				field.Bucket, field.Note = BucketReference, "wires to "+tgt.id
				f.fields = append(f.fields, field)
				continue
			}
			// Several targets: the name is a field like any other.
			for i := range vals {
				if r, ok := vals[i].(map[string]any); ok {
					vals[i] = r["name"]
				}
			}
			kept := map[string]any{}
			for k, v := range ref {
				if k != targetKey && k != "name" {
					kept[k] = v
				}
			}
			putPath(obj, path, kept)
			path = append(append([]string(nil), path...), "name")
			dotted += ".name"
			field.Path = dotted
		}
		isRef := len(path) >= 2 && path[len(path)-1] == "external" && (strings.HasSuffix(path[len(path)-2], "Ref") || path[len(path)-2] == "resourceRef") ||
			len(path) >= 2 && path[len(path)-1] == "name" && strings.HasSuffix(path[len(path)-2], "Ref")
		allStr := true
		strs := make([]string, len(vals))
		for i := range vals {
			sv, ok := vals[i].(string)
			if !ok || !present[i] {
				allStr = false
			}
			strs[i] = sv
		}
		equal := allPresent && len(distinct) == 1
		// The module's source, when given: what the field is built from.
		hint := f.hint(s, elems, path, vals, present)
		if hint != nil && hint.Kind != ExprReference {
			field.SourceExpr = hint.Path + " = " + hint.Expr
		}
		// A field the source sets from one declared variable is that
		// variable's value, whatever pattern it happens to follow.
		if name := f.declaredValue(hint, dotted); name != "" && !isRef {
			putPath(obj, path, "${values."+name+"}")
			field.Bucket, field.Value, field.Note = BucketVaries, name, "the source sets it from var."+hint.Vars[0]
			if equal {
				field.Bucket = BucketConstant
			}
			f.fields = append(f.fields, field)
			continue
		}
		// Derived: one template over the other values, in every instance.
		if allStr {
			srcs := make([][]source, len(elems))
			for i, e := range elems {
				var each *felem
				if s.ranged() {
					each = e
				}
				srcs[i] = f.sources(f.ms[e.m], each)
			}
			if t, ok := derive(s.kind, dotted, strs, srcs); ok {
				field.Bucket, field.Template = BucketDerived, t
				if equal {
					field.Bucket, field.Note = BucketConstant, "bound to the placement block (house rule)"
				}
				if isRef {
					field.Bucket = BucketReference
				}
				putPath(obj, path, t)
				f.fields = append(f.fields, field)
				continue
			}
		}
		// A cloud-assigned ID: adoption binding.
		if dotted == "spec.resourceID" && !s.ranged() && allStr && digitsAll(strs) {
			ids, _ := f.value("resourceIds").Default.(map[string]any)
			if ids == nil {
				f.put(SpecValue{Name: "resourceIds", Tier: TierAdoption, Type: "object", Default: map[string]any{}, Evidence: "computed",
					Description: "Cloud-assigned IDs of resources this instance adopts, by resource. Leave empty for a new instance: the cloud assigns them."})
				ids = f.value("resourceIds").Default.(map[string]any)
			}
			for i, e := range elems {
				m := f.ms[e.m]
				mids, _ := m.vals["resourceIds"].(map[string]any)
				if mids == nil {
					mids = map[string]any{}
					m.vals["resourceIds"] = mids
				}
				mids[s.id] = strs[i]
				if e == refE {
					ids[s.id] = strs[i]
				}
			}
			putPath(obj, path, "${resourceIds."+s.id+"}")
			field.Bucket, field.Value, field.Note = BucketComputed, "resourceIds", "cloud-assigned: an adoption binding, empty for a new instance"
			f.fields = append(f.fields, field)
			continue
		}
		knob := false
		for _, k := range knobFields[s.kind] {
			if k == dotted {
				knob = true
			}
		}
		if equal {
			field.Bucket = BucketConstant
			if knob && !s.ranged() {
				name := f.freeName(fieldName(path), stem)
				f.put(SpecValue{Name: name, Tier: TierKnob, Type: jsonType(first), Default: first, Evidence: "constant",
					Description: fmt.Sprintf("%s of %s %s (the same in every instance: a suggested value).", strings.TrimPrefix(dotted, "spec."), s.kind, s.id)})
				for _, m := range f.ms {
					m.vals[name] = first
				}
				putPath(obj, path, "${values."+name+"}")
				field.Value, field.Note = name, "a known knob: exposed as a suggested value"
			}
			f.fields = append(f.fields, field)
			continue
		}
		// Varies.
		field.Bucket = BucketVaries
		if !isRef {
			f.undeclared(s, dotted, hint)
		}
		if a, ok := f.opt.Schema.Attr(s.tfType, snake(at(path, 1))); ok && path[0] == "spec" && a.ProviderFills() {
			field.ProviderFills = true
		}
		if isRef {
			field.Bucket = BucketReference
		}
		if s.ranged() {
			fn := fieldName(path)
			itemFields[fn] = jsonTypeOf(vals, present)
			for i, e := range elems {
				if present[i] {
					itemVals[e][fn] = vals[i]
				} else {
					itemVals[e][fn] = nil
				}
			}
			putPath(obj, path, "${each."+fn+"}")
			field.Value = s.value + "." + fn
			f.fields = append(f.fields, field)
			continue
		}
		name := f.freeName(fieldName(path), stem)
		tier, evidence := TierKnob, "varies"
		desc := fmt.Sprintf("%s of %s %s (instances set it differently).", strings.TrimPrefix(dotted, "spec."), s.kind, s.id)
		if isRef {
			tier = TierInput
			desc = fmt.Sprintf("%s of %s %s: a reference out of the chart, wired from an upstream StackInstance's output.", strings.TrimPrefix(dotted, "spec."), s.kind, s.id)
		}
		def := first
		if !allPresent && s.shape == "single" {
			def = nil
		} else if p, ok := getPath(refE.res.Object, path); ok {
			def = p
		}
		ident := false
		for _, ip := range identityPaths {
			if ip == dotted {
				ident = true
			}
		}
		f.put(SpecValue{Name: name, Tier: tier, Type: jsonTypeOf(vals, present), Default: def, Evidence: evidence, Identity: ident, Description: desc})
		for i, e := range elems {
			if present[i] {
				f.ms[e.m].vals[name] = vals[i]
			} else {
				f.ms[e.m].vals[name] = nil
			}
		}
		putPath(obj, path, "${values."+name+"}")
		field.Value = name
		f.fields = append(f.fields, field)
	}

	// Computed by the provider: never in the chart.
	if f.opt.Schema.Knows(s.tfType) {
		seen := map[string]bool{}
		for _, e := range elems {
			for _, a := range f.opt.Schema.ComputedOnly(s.tfType, f.ms[e.m].attrs[e.obj.Source]) {
				seen[a] = true
			}
		}
		for _, a := range sortedKeys(seen) {
			f.fields = append(f.fields, SpecField{Resource: s.id, Path: "terraform." + a, Bucket: BucketComputed, Note: "computed by the provider (schema): dropped"})
		}
	}

	md := obj["metadata"].(map[string]any)
	ann, _ := md["annotations"].(map[string]any)
	if ann == nil {
		ann = map[string]any{}
		md["annotations"] = ann
	}
	ann[AnnID] = s.id
	r := SpecRes{ID: s.id, Kind: s.kind, Stateful: s.stateful, Object: obj, Address: s.block}
	switch s.shape {
	case "list", "map":
		ann[AnnID] = s.id + "-${each.key}"
		r.ForEach = s.value
		ev := "count"
		typ := "array"
		if s.shape == "map" {
			ev, typ = "for_each", "object"
		}
		lists := make([]any, len(f.ms))
		counts := map[string]int{}
		for i, es := range s.elems {
			counts[f.ms[i].inst.Name] = len(es)
			if s.shape == "list" {
				l := []any{}
				for _, e := range es {
					l = append(l, itemVals[e])
				}
				lists[i] = l
			} else {
				mm := map[string]any{}
				for _, e := range es {
					mm[e.key] = itemVals[e]
				}
				lists[i] = mm
			}
			f.ms[i].vals[s.value] = lists[i]
		}
		def := lists[0]
		if s.shape == "map" {
			// Helm merges maps: an instance could not drop a key the
			// default has, so a for_each value starts empty.
			def = map[string]any{}
		}
		f.put(SpecValue{Name: s.value, Tier: TierKnob, Type: typ, Default: def, Evidence: ev, ItemFields: itemFields, Uses: 1,
			Description: fmt.Sprintf("One %s per element (%s in Terraform, which instances set differently): %s.", s.kind, ev, s.block) + f.shapeNote(s.value)})
		f.spec.Fleet.Shapes = append(f.spec.Fleet.Shapes, SpecShape{Resource: s.id, Address: s.block, Shape: s.shape, Value: s.value, Counts: counts})
	case "toggle":
		r.When = s.value
		counts := map[string]int{}
		for i, es := range s.elems {
			counts[f.ms[i].inst.Name] = len(es)
			f.ms[i].vals[s.value] = len(es) > 0
		}
		f.put(SpecValue{Name: s.value, Tier: TierKnob, Type: "boolean", Default: len(s.elems[0]) > 0, Evidence: "toggle", Uses: 1,
			Description: fmt.Sprintf("Whether the chart makes %s %s (some instances have it, some do not: %s).", s.kind, s.id, s.block) + f.shapeNote(s.value)})
		f.spec.Fleet.Shapes = append(f.spec.Fleet.Shapes, SpecShape{Resource: s.id, Address: s.block, Shape: "toggle", Value: s.value, Counts: counts})
	}
	ls, _ := md["labels"].(map[string]any)
	if s.labelled || len(ls) > 0 {
		if ls == nil {
			ls = map[string]any{}
		}
		ls[mergeKey] = "${values.labels}"
		md["labels"] = ls
	}
	f.deletion(&r)
	r.IdentityFields = identityOf(r.Object)
	return r, nil
}

func at(p []string, i int) string {
	if i < len(p) {
		return p[i]
	}
	return ""
}

func digitsAll(ss []string) bool {
	for _, s := range ss {
		if !digitsRE.MatchString(s) {
			return false
		}
	}
	return len(ss) > 0
}

func jsonTypeOf(vals []any, present []bool) string {
	for i, v := range vals {
		if present[i] && v != nil {
			return jsonType(v)
		}
	}
	return "string"
}

// bindNames gives names to every resource rendered once, and wires every
// reference inside the chart to its target's name.
func (f *fleetChooser) bindNames() {
	res := f.spec.Resources
	for i := range res {
		r := &res[i]
		if r.ForEach != "" {
			continue
		}
		md := r.Object["metadata"].(map[string]any)
		n, ok := md["name"].(string)
		if !ok || n == "" {
			continue
		}
		r.NameDefault = n
		md["name"] = "${name." + r.ID + "}"
		if spec, ok := r.Object["spec"].(map[string]any); ok && spec["resourceID"] == n {
			spec["resourceID"] = "${name." + r.ID + "}"
		}
	}
	var fix func(v any)
	fix = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			if id, ok := t[targetKey].(string); ok {
				delete(t, targetKey)
				t["name"] = "${name." + id + "}"
				return
			}
			for _, x := range t {
				fix(x)
			}
		case []any:
			for _, x := range t {
				fix(x)
			}
		}
	}
	for i := range res {
		fix(res[i].Object["spec"])
	}
}

var valueUseRE = regexp.MustCompile(`\$\{(values|name|resourceIds)\.([A-Za-z0-9_-]+)\}`)

// countUses counts each value's bound fields.
func (f *fleetChooser) countUses() {
	uses := map[string]int{}
	var walk func(v any)
	count := func(s string) {
		for _, m := range valueUseRE.FindAllStringSubmatch(s, -1) {
			switch m[1] {
			case "values":
				uses[m[2]]++
			case "name":
				uses["names"]++
			case "resourceIds":
				uses["resourceIds"]++
			}
		}
		if strings.Contains(s, "${locals.regionShort}") {
			uses["region"]++
		}
	}
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for _, x := range t {
				walk(x)
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		case string:
			count(t)
		}
	}
	for _, r := range f.spec.Resources {
		walk(r.Object)
		count(r.NameDefault)
		if r.ForEach != "" {
			uses[r.ForEach]++
		}
		if r.When != "" {
			uses[r.When]++
		}
	}
	for i := range f.spec.Values {
		f.spec.Values[i].Uses = uses[f.spec.Values[i].Name]
	}
}

func usesLocal(spec *ChartSpec, name string) bool {
	b, _ := json.Marshal(spec.Resources)
	return strings.Contains(string(b), "${locals."+name+"}")
}

func (f *fleetChooser) findings() {
	spec := f.spec
	for _, v := range spec.Values {
		if v.Tier == TierPlacement && v.Uses == 0 && v.Name != "labels" {
			spec.Findings = append(spec.Findings, SpecFinding{Reason: fmt.Sprintf("value %s is exposed (standard placement block) but nothing in the states uses it", v.Name)})
		}
	}
	for _, r := range spec.Resources {
		if n := r.NameDefault; n != "" && !strings.Contains(n, "${") {
			spec.Findings = append(spec.Findings, SpecFinding{Resource: r.ID, Reason: fmt.Sprintf("name %q is the same in every instance: two instances in one project would collide unless names.%s overrides it", n, r.ID)})
		}
		if v, ok := dig(r.Object, "metadata", "labels").(map[string]any); ok {
			if _, ok := v["goog-terraform-provisioned"]; ok {
				spec.Findings = append(spec.Findings, SpecFinding{Resource: r.ID, Reason: "keeps Terraform's goog-terraform-provisioned label so adoption changes nothing; drop it in a later version"})
			}
		}
	}
	if f.opt.Schema == nil {
		spec.Findings = append(spec.Findings, SpecFinding{Reason: "no provider schema given (--provider-schema, from `terraform providers schema -json` or `tofu providers schema -json`): computed fields are only what the conversion leaves out, and fields the provider fills are not told apart"})
	}
	if n := len(f.ms); n < f.opt.MinInstances {
		spec.Findings = append(spec.Findings, SpecFinding{Reason: fmt.Sprintf("only %d instance(s) (%d wanted): a field the same in all of them may be a value that has not varied yet; see the questions", n, f.opt.MinInstances)})
	}
}

// questions asks what the evidence cannot settle.
func (f *fleetChooser) questions() {
	n := len(f.ms)
	var constants, derived, fills []SpecQuestionField
	for _, fd := range f.fields {
		if fd.Resource == "" {
			continue
		}
		val := f.refValue(fd)
		switch {
		case settled(fd) || f.covered(fd.Resource):
			// The module's source says what it is built from, or that
			// the module leaves it to the provider.
		case fd.Bucket == BucketConstant && fd.Template == "" && fd.Value == "" && !strings.HasPrefix(fd.Path, "metadata.annotations.") && !strings.HasPrefix(fd.Path, "terraform."):
			constants = append(constants, SpecQuestionField{Resource: fd.Resource, Path: fd.Path, Value: val})
		case fd.Bucket == BucketDerived:
			derived = append(derived, SpecQuestionField{Resource: fd.Resource, Path: fd.Path, Template: fd.Template})
		}
		// With the source, a field it sets was set by the module, and
		// one it does not set was the provider's (a finding says so).
		if fd.ProviderFills && f.src == nil && (fd.Bucket == BucketVaries || fd.Bucket == BucketReference) {
			fills = append(fills, SpecQuestionField{Resource: fd.Resource, Path: fd.Path, Value: val})
		}
	}
	if n < f.opt.MinInstances && len(constants) > 0 {
		f.spec.Questions = append(f.spec.Questions, SpecQuestion{Kind: "constants",
			Text:   fmt.Sprintf("These %d fields are the same in every instance, but %d instance(s) are too few to tell a fixed setting from a value that has not varied yet. Should they stay fixed?", len(constants), n),
			Fields: constants,
			Options: []SpecOption{
				{"keep-fixed", "Keep them fixed in the chart"},
				{"expose", "Expose them as values, with these defaults"},
			},
			Default: "keep-fixed"})
	}
	if n < f.opt.MinInstances && len(derived) > 0 {
		f.spec.Questions = append(f.spec.Questions, SpecQuestion{Kind: "derived",
			Text:   fmt.Sprintf("These %d fields follow a pattern over other values in all %d instance(s), too few to rule out coincidence. Are they built from those values?", len(derived), n),
			Fields: derived,
			Options: []SpecOption{
				{"derived", "Yes: build them from the values, as shown"},
				{"expose", "No: expose each as a value of its own"},
			},
			Default: "derived"})
	}
	if len(fills) > 0 {
		f.spec.Questions = append(f.spec.Questions, SpecQuestion{Kind: "provider-fills",
			Text:   fmt.Sprintf("The provider fills these %d fields when the module leaves them unset, and they differ between instances. Did the module set them, or did the provider choose them?", len(fills)),
			Fields: fills,
			Options: []SpecOption{
				{"keep-values", "The module set them: keep them as values"},
				{"leave-to-provider", "The provider chose them: leave them out of the chart"},
			},
			Default: "keep-values"})
	}
}

// refValue is a field's value in the reference instance.
func (f *fleetChooser) refValue(fd SpecField) any {
	for _, s := range f.slots {
		if s.id != fd.Resource {
			continue
		}
		for _, e := range s.all() {
			if v, ok := getPath(e.res.Object, strings.Split(fd.Path, ".")); ok {
				return v
			}
		}
	}
	return nil
}

// instanceValues are the values that render one instance exactly: its own,
// with every key of a map default it lacks set to null (Helm merges maps).
func instanceValues(spec *ChartSpec, in SpecInstance) map[string]any {
	out := map[string]any{}
	for k, v := range in.Values {
		out[k] = v
	}
	for _, v := range spec.Values {
		dm, ok := v.Default.(map[string]any)
		if !ok {
			continue
		}
		im, _ := out[v.Name].(map[string]any)
		if _, set := out[v.Name]; !set {
			continue
		}
		cp := map[string]any{}
		for k, x := range im {
			cp[k] = x
		}
		for k := range dm {
			if _, ok := cp[k]; !ok {
				cp[k] = nil
			}
		}
		out[v.Name] = cp
	}
	return out
}
