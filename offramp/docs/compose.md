# Composing charts from a Terraform state

`offramp compose` is the Terraform flavor of the Bundt chart composer
(Linear project "Bundt: Chart Composer", BND-62). The composer has three
ways in. All three produce a ChartSpec, and from there the steps are the
same:

| Input | Ticket | What it starts from |
| --- | --- | --- |
| Intent | BND-61 | an agent's proposal from a stated need |
| Live working set | BND-58 | resources an agent deployed piecemeal in dev |
| Existing chart | BND-59 | a chart plus a change request |
| **Terraform state** | **BND-62** | **what Terraform built, read from its state** |

## Where it sits in the off-ramp

The off-ramp (`offramp state`) already adopts a Terraform estate with no
change to the cloud. Each module call gets one of two outcomes:

1. **Graduated:** a catalog chart ports the call's module, and its render
   matches the state. The call becomes an Instance of that chart.
2. **Frozen:** otherwise the call becomes a frozen Package. It is
   correct and adoptable, but it is a snapshot, not a chart anyone can
   reuse or change through values.

`compose` replaces the frozen outcome with a third one:

3. **Composed:** a new chart authored from the state, with the standard
   values and the same zero-diff proof. It is a candidate for the team's
   catalog, or for the public catalog when the module is common.

So the order for a call is: graduate if a catalog chart fits, else
compose, and freeze only if composing can't prove zero diff. Teams with
no modules at all (resources straight in the root module) get a chart for
their root module.

## Steps

```
state ─► convert ─► normalize ─► classify ─► choose values ─► ChartSpec ─► compile ─► verify
         (offramp    (refs inside  (stateful,   (placement,                (chart dir)  (lint, zero diff,
          state)      the chart     identity     knobs, adoption)                         collisions)
                      by name)      fields)
```

- **Convert** is the off-ramp's existing state → Config Connector
  conversion, unchanged.
- **Normalize** drops Terraform provenance. A reference to an object
  inside the chart, by name or by its resource ID (`folders/123`),
  becomes a `name:` ref, so a renamed instance stays wired. A
  reference outside the chart stays `external` and is listed as a
  candidate input.
- **Classify** marks stateful kinds (always `abandon`, whatever the
  values say) and each resource's identity fields (changing them
  recreates the resource; the recreate guard, BND-57, will read these).
- **Choose values** is deterministic for now:
  - **Placement** (always exposed): `projectId`, `region`, `network`,
    `subnetwork`, `codeName`, `environment`, `labels`. Their literals are
    replaced in every string at word boundaries, most specific first.
    Network and subnetwork are matched only after `networks/` and
    `subnetworks/` or as a network's own name, because a network and
    its subnet often share a name. Zones become `region` plus their
    letter.
  - **Knobs:** known sizing fields per kind (`knobFields`: machine type,
    disk size and type, node counts, release channel, CIDR range, SQL
    tier, …). The value is named per resource when the chart has more
    than one of that kind (`appsMachineType`).
  - **Override:** `names`, full names by resource ID (see "Names"
    below).
  - **Adoption:** `deletionPolicy`, and `resourceIds` for cloud-assigned
    IDs (a folder's or a hierarchical firewall policy's number). These
    bind this adoption to these resources and are empty for a new
    instance.
- **Compile** writes a catalog-shaped chart: `Chart.yaml` with
  provenance annotations, `values.yaml` in tiers, a closed
  `values.schema.json`, `package.yaml` with CEL outputs, one template per
  resource, a README, and `chartspec.yaml` (helmignored). The chart can
  be regenerated from that spec whenever the compiler improves.
- **Verify:**
  - `helm lint`
  - render with defaults and compare with the state's objects (spec,
    labels and project), with zero differences required
  - the collision test: render three instances (new codename, network and
    subnetwork, no adopted IDs; a new project when the chart makes the
    project) and list any identity they share

A collision is reported, not failed. Some are real and correct: two
instances granting on the same parent folder, or on another call's
subnet, really do share that policy.

## The codename

The codename (the `codeName` value, formerly "moniker") is the most
common name prefix (at a `-`) across what the
chart makes, after stripping a leading project ID. If there is no shared
prefix, it is the name of the first resource (the module's main one).
Names that the converter built around a cloud-assigned ID
(`n100000000765`) don't vote. `--code-name` overrides it. Bundt mints
short codenames (8 characters or fewer) for new instances; an imported
codename that is longer is flagged.

## Names: convention by default, an escape hatch always

The codename convention keeps instances in one project from colliding,
but a chart a customer brings, or one composed from an import, often
follows the organization's own naming instead, and a generic chart is
rarely expressive enough for every organization. So every name is
overridable:

```yaml
names:
  containercluster-ofr-test-std: acme-prod-gke   # by resource ID
```

A resource's `metadata.name` (and a `resourceID` equal to it) holds
`${name.<id>}` in the ChartSpec, defaulting to `nameDefault`, the name
the conventions gave. Every reference to it inside the chart holds the
same binding, so overriding one name rewires its dependents: the node
pools' `clusterRef` follows the cluster, a folder's grants follow the
folder. The values schema lists the resource IDs a name can be given for,
so a typo is refused. With no override, names render exactly as before
and the zero-diff proof is unchanged. Names Bundt cannot vary (fixed by
default) are listed as findings, with the override that would fix them.

## Fleet mode: the interface from many states

One state tells what exists, not what is configurable. Given every
Terraform or OpenTofu state of one root module (BND-216), compose compares
them and exposes only what really varies. The steps are the same, with a
fleet's evidence in Choose values:

```
states ─► convert each ─► group into flavors ─► normalize each ─► line up by address ─► bucket every field ─► ChartSpec ─► compile ─► verify every instance
```

**Flavors.** Instances group by the module's source and ref when they are
known: from the fleet manifest, from a `terragrunt.hcl` beside the state
(`terraform.source` as a literal), or, for a module call, from the
`.terraform/modules/modules.json` an initialized root keeps. Otherwise they
group by their set of resource blocks (instance keys left out). Each flavor
gets its own chart. Drift is a flavor of its own with a finding: the same
source at another ref ("version drift"), or, by fingerprint, a set of
resources a few blocks off a larger flavor's (with a `drift` question: drift
to fix, or an optional part of the module?).

**Buckets.** After Normalize, each field of each resource is compared at the
same address across the flavor's instances:

| Bucket | When | In the chart |
| --- | --- | --- |
| constant | the same in every instance | fixed; a known knob (`knobFields`) is exposed as a suggested value with that default |
| varies | instances set it differently | a value (`knob` tier); its default is the reference instance's (the first by name) |
| derived | one template over other values reproduces it in every instance | the template, not a value |
| computed | the provider schema marks it computed only (ids, self links, fingerprints, timestamps); or a cloud-assigned ID | dropped (cloud-assigned IDs stay the `resourceIds` adoption binding) |
| reference | a reference | wiring: a `name:` ref inside the chart, a template over placement, or an `input` value for a reference out of it |

Derivation tries the placement values, the region's short name
(`${locals.regionShort}`: `us-east4` is `use4`, `europe-west1` is `euw1`,
AWS's `ap-southeast-2` is `apse2`; the chart carries the same helper in
`_helpers.tpl`), the element's key (`${each.key}`), and values already
exposed. Each instance proposes a template by putting its literals back
(longest first, at word boundaries; network and subnetwork names only as a
whole name or after `networks/`), and a template is kept only if it renders
every instance's field exactly. So `name = <codename>-<region short name>`
becomes `${values.codeName}-${locals.regionShort}`, and a bucket named
`acme-pay-prod-alpha-use4-assets` becomes
`${values.projectId}-${values.codeName}-${locals.regionShort}-assets`.

**House rules still win.** The placement block (`projectId`, `region`,
`network`, `subnetwork`, `codeName`, `environment`, `labels`) is always
exposed, even when it never varies, and a constant field that is a
placement literal is bound to it. When a placement value is itself built
from others in every instance (a subnetwork named `<codename>-<region
short>`), the field list records the template, and the value stays.

**Count and for_each.** A resource block whose instances differ between
instances becomes a list value (count: an array; for_each: a map by key),
rendered with `range`; fields that differ between elements are the
elements' fields (each `ingress` element holds `allow` and `sourceRanges`). A resource some instances
have and others lack (count 0 or 1) becomes a toggle (`enableCi`). A count
or for_each with the same keys everywhere stays one resource per key.
Helm merges maps, so a for_each value defaults to empty; each instance's
values give its own.

**Questions.** With fewer instances than `--min-instances` (default 3),
a field the same in all of them may just not have varied yet. The
ChartSpec then carries machine-readable questions (`questions`, and
`<out>/fleet.json` for the whole fleet), each with its fields, options and
a default, for the customer or the agent loop (BND-61):

| Kind | Asked when | Options (default first) |
| --- | --- | --- |
| `constants` | fewer instances than the threshold | `keep-fixed`, `expose` |
| `derived` | fewer instances than the threshold | `derived`, `expose` |
| `provider-fills` | a field the provider fills when unset (optional and computed in the schema) differs | `keep-values`, `leave-to-provider` |
| `drift` | a fingerprint flavor is a few resources off a larger one | `drift`, `optional` |

**Verify** lints the chart, renders every instance from its own values
(`instances/<name>.yaml`, written beside the chart) and requires zero
difference from that instance's state, then runs the collision test.

The fleet manifest:

```yaml
instances:
  - name: alpha
    state: alpha.tfstate                  # relative to the manifest
    source: git::https://git.example.com/platform/app-stack.git?ref=v1.4.0
    environment: prod                     # optional
    codeName: alpha                       # optional: else derived
```

`TestFleetInterface` composes the fixture in `testdata/fleet` (five states
of one module: Terraform and OpenTofu, raw and `show -json`, two refs) and
requires the derived interface to match it exactly: three values that
vary, a suggested knob, a for_each map, a count list and a toggle, every
derived template, the computed fields, and zero diff for every instance.
`TestFleetFingerprintDrift` drops the manifest and checks the flavors,
drift findings and questions. `TestFleetAllStateForms` composes one state
in all five forms the tools write and finds nothing that varies.

## Terraform and OpenTofu

Composing works the same from either tool's state, raw or `show -json`
(the README's "Terraform and OpenTofu states"). The ChartSpec's source
records `tool` (`terraform` or `opentofu`), `form` (`state` or
`show-json`) and the tool version that last wrote the state, and the
chart carries them as `hfl.dev/source-tool`, `hfl.dev/source-form` and
`hfl.dev/source-tool-version`. `TestComposeFromOpenTofu` composes the gke
charts from OpenTofu 1.10.7's `show -json` and proves them with zero diff.

## ChartSpec

`schema/chartspec.v1alpha1.json` is the first concrete draft of BND-51.
A bound field holds `${values.<name>}`: as the whole string it takes the
value with its type, and inside a longer string it interpolates. A labels
map may hold `"$merge": "${values.labels}"`. A cloud-assigned ID holds
`${resourceIds.<resource id>}`. A fleet chart's strings may also hold
`${locals.regionShort}`, and a resource with `forEach` holds `${each.key}`
and `${each.<field>}`; `when` names the toggle a resource renders under,
and `fleet` and `questions` carry the evidence. When the composer service exists, the
spec and compiler move there and this command calls it.

## Usage

```sh
offramp compose --kcc ~/src/k8s-config-connector --state terraform.tfstate --out charts/ --env prod
tofu show -json > state.json && offramp compose --kcc ... --state state.json --out charts/   # OpenTofu, encrypted or not
offramp compose ... --call gke_standard          # one call
offramp compose ... --single platform            # the whole state as one chart
offramp compose --kcc ... --fleet fleet.yaml --provider-schema schema.json --out charts/   # a fleet (manifest)
offramp compose --kcc ... --state a.tfstate --state b.json --state c.tfstate --out charts/  # a fleet (by fingerprint)
```

`schema.json` is `terraform providers schema -json` (or `tofu providers
schema -json`) from the root module; without it nothing is classified
computed beyond what the conversion leaves out, and a finding says so.
`--min-instances` sets the question threshold.

The command exits 1 when any chart is not proven. `<out>/report.md`
summarizes the run, and each chart's `verify.md` gives its detail. A fleet
run also writes `<out>/fleet.json`: every chart's flavor, instances,
findings and questions.

## Proved so far

`go test ./...` (`TestComposeFixtures`) composes every call of the four
synthetic fixture states and the live shared-vpc state: 22 charts, all
with zero diff. `TestVerifyCatchesDifference` checks that the check
fails on a changed default. `TestPlacementWiring` checks that overriding
`subnetwork` moves only the subnetwork ref. The one-state path is
unchanged by fleet mode: its charts are byte-identical. Fleet mode's tests
are under "Fleet mode" above.

## Next

- Read the root module's HCL, when it is given, so a module's own
  variables shape the values (the state alone cannot tell a hard-coded
  value from a variable).
- Let an agent propose further values (BND-61). The tier rules accept or
  reject them, and verify still decides.
- Wire `compose` into `offramp state` as the fallback before freezing.
- Run a composed chart live through the adoption path that `folders`
  proved, for a chart that has no catalog counterpart.
