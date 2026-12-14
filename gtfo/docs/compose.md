# Composing charts from a Terraform state

`gtfo compose` is the Terraform flavor of the Bundt chart composer
(Linear project "Bundt: Chart Composer", BND-62). The composer has three
ways in. All three produce a ChartSpec, and from there the steps are the
same:

| Input | Ticket | What it starts from |
| --- | --- | --- |
| Intent | BND-61 | an agent's proposal from a stated need |
| Live working set | BND-58 | resources an agent deployed piecemeal in dev |
| Existing chart | BND-59 | a chart plus a change request |
| **Terraform state** | **BND-62** | **what Terraform built, read from its state** |
| **Terraform module source** | **BND-216** | **a module's HCL: beside its states, or alone** |

## Where it sits in the off-ramp

The off-ramp (`gtfo state`) already adopts a Terraform estate with no
change to the cloud. Each module call gets one of two outcomes:

1. **Graduated:** a catalog chart ports the call's module, and its render
   matches the state. The call becomes a component naming that chart.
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
         (gtfo    (refs inside  (stateful,   (placement,                (chart dir)  (lint, zero diff,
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
- **Classify** marks stateful kinds (they abandon unless a value says
  otherwise: hfl-common's kind default), each resource's provider (whose
  deletion-policy annotation hfl-common renders) and its identity fields
  (changing them recreates the resource; the recreate guard, BND-57,
  will read these).
- **Choose values** is deterministic for now:
  - **Placement** (always exposed): `projectId`, `region`, `network`,
    `subnetwork`, `codeName`, `environment`, `labels`, as hfl-common's
    `placement.schema.json` defines them (names, order, descriptions and
    checks, written into `values.schema.json` as they are). Their literals are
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
  - **Adoption:** `deletionPolicy` and `deletionPolicies` (below), and
    `resourceIds` for cloud-assigned IDs (a folder's or a hierarchical
    firewall policy's number). The IDs bind this adoption to these
    resources and are empty for a new instance.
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

## Deletion policy

Every composed chart takes its deletion policy from the provider-neutral
library `lib/hfl-common` (`lib/hfl-common/README.md`), whose copy the
compiler writes as `templates/_hfl-common.tpl`. The ChartSpec names each
resource's `provider` (`kcc`, `ack`, `aso` or `krm`), the import's own
deletion annotation comes out of the object, and the template merges in
what `hfl-common.deletionPolicy.annotationMap` renders. The values:

```yaml
deletionPolicy: abandon      # chart-wide; the import's choice (abandon by default)
deletionPolicies:            # abandon or delete by resource ID
  storagebucket-assets: abandon   # every stateful resource starts here
```

The chart checks `global.bundt.deletionPolicy: abandon` first, then the
resource's entry in `deletionPolicies`, `deletionPolicy`, then the kind
default (stateful kinds abandon, the rest delete; `deletionPolicy: null`
leaves every resource to it). The values schema names the resources an
override can be given for and accepts the global value. Verify compares
whether each object keeps its resource with the state, so the zero-diff
proof covers the deletion policy too. Before this, a stateful kind
abandoned whatever the values said; now the composer writes that as an
`abandon` entry in `deletionPolicies` for each stateful resource, so
`deletionPolicy: delete` still keeps them, and removing an entry lets one
go.

### Cutover documents

The estate composer (`gtfo units`) turns the structure map's confirmed
inventory state names into `hfl.dev/tf-cutover` on each generated
StackInstance. The annotation travels with both the adoption and wiring
documents. Bundt's planner uses it to manage the cutover after chart
rendering. The chart-only command (`gtfo compose`) writes charts and
their proofs. [Confirm a cutover in the structure map](../README.md#confirm-a-terraform-or-opentofu-cutover).

```mermaid
flowchart LR
  A["Structure map<br/>Reviewed grouping and inventory state names"] --> B["gtfo units"]
  B --> C["Proven charts"]
  B --> D["Adoption and wiring StackInstances<br/>hfl.dev/tf-cutover"]
  C --> E["Bundt planner"]
  D --> E
```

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

## Module source: what the module's authors declared

A state holds resolved values. The module's HCL holds the abstraction its
authors meant: the variables (type, default, description, validation),
and what each argument is built from. Given with `--source DIR` (the root
module's directory), compose reads it as evidence beside the states, or
alone when there are none. The source is optional: without it every mode
above works from the states alone, unchanged.

**Reading.** The HCL is parsed with hashicorp/hcl, Terraform's own parser
(`module.go`): variables, locals, outputs, module calls, resources and data
sources, nested and `dynamic` blocks, `count` and `for_each`. Each argument
is classified by what it reads, through locals:

| Kind | Example | Means |
| --- | --- | --- |
| `literal` | `routing_mode = "REGIONAL"` | the module hardcodes it |
| `variable` | `machine_type = var.machine_type` | one variable, whole |
| `interpolated` | `name = "${var.name}-nodes"`, `upper(var.region)` | derived from variables |
| `conditional` | `count = var.create_bucket ? 1 : 0` | chosen by a condition |
| `reference` | `network = google_compute_network.vpc.id` | wiring |

Local child modules (`./`, `../`) are read too; a registry or git module is
not fetched (a finding names the call, and what it makes is evidence from
the states alone). `.tf.json` files are not read yet.

**Each instance's inputs, from its state** (`source.go`). States do not
record a root module's inputs, so they are read back: an argument that is
one variable gives it; a template is matched against the value (a
variable not yet known is a capture, known parts and literals must match,
anything else matches any text) and is used only when the shortest and
longest matches agree, so `"${var.prefix}-${var.env}-db"` against
`a-b-c-db` gives nothing rather than a guess; a conditional count gives its
condition from whether the resource exists; a `toset(var.x)` for_each gives
its keys; the provider block's `project = var.project_id` gives the project
of every resource that leaves it to the provider; and a child module's
variable, once known, is matched against what its caller passes.

**Declared variables against the fleet:**

| The fleet shows | In the chart |
| --- | --- |
| it varies | a value named for it (`machine_type` is `machineType`), with its declared type, default, description and, from a `contains([...], var.x)` validation, its allowed values (`enum`); bound to every field the source sets from it. A variable the codename or another placement value equals in every instance (`name`) is that placement value, its description naming the variable |
| it is the same in every instance | unused flexibility: an optional value (evidence `constant`) with the declared default, and an `unused-flexibility` question: `keep-optional` (applied), `fix`, `require`. Placement variables are never asked about |
| no state shows it | an `unobserved` question: `keep-optional`, `drop` |
| it decides a count or for_each | the list or toggle value is named for it |

A per-call chart reads its call's own module (`module.assets` → the bucket
module's `name`, `location`, `storage_class`, `readers`), from each state's
resources under that call.

**Varies but declared nowhere.** Evaluating the source with an instance's
recovered inputs gives what Terraform would hold. An argument the state
holds differently is `drift`, with the instance, the argument, the state's
value and the source's. The field stays a value, so that instance still
renders with zero diff; reverting it is the customer's later choice (an
open product question on BND-216). A field that varies and that the source
does not set at all (`nodeLocations`, which the provider fills) is a
finding too.

**Derived or coincidence.** With two instances the states cannot tell a
name built from the codename from one that matches it by chance, so fleet
mode asks. The source settles both, however few instances there are: a
field the source builds by interpolation is derived, and keeps the fleet's
template; a field the source sets from one variable is that variable's
value, even when it happens to follow another value's pattern (a network
description equal to the codename in both instances). Each field the
source covers records its argument in `sourceExpr`, and none of them is
asked about: a constant the source hardcodes is fixed, one it leaves to the
provider is the provider's, and a field it sets from a variable is a value.

**The source alone** (no `--state`, no `--fleet`). There is nothing to
prove zero diff against, so compose makes its own instances
(`modcases.go`): a baseline (every default; a placeholder for each
required variable, shaped by its name and type) and one case per variable
that changes only it (a flipped bool, the next allowed value, one more list
element), each passing the module's validations. Each case is evaluated in
process (`modeval.go`): HCL with Terraform's functions, `count`,
`for_each`, `dynamic` blocks and local child modules, with what only the
cloud knows (IDs, self links, emails) filled in as `gtfo synth` fills
it. Each case becomes a synthetic instance, the fleet is composed from
them with the source as evidence, and verify requires the chart to render
every case exactly. `moduleSource.cases` in the ChartSpec records the
inputs. Evaluation knows what the module sets, not the provider's defaults
for what it leaves out; the provider fills those at apply, as it would for
the module. `TestEvaluateMatchesTerraform` checks the evaluation against
Terraform's own plan of the fixture module: the only differences are three
provider defaults.

`testdata/source` (its README) is a module with three instances planned by
Terraform, a drifted copy of one, and a wrapper around a registry module.
`TestComposeFleetWithSource` checks each case above; with two instances,
`TestComposeFleetSourceSettlesDerived` shows the states alone asking
about derived and constant fields and the source settling them;
`TestComposeFleetSourceDrift`, `TestComposeFleetSourceUnreadModule` and
`TestComposeFromSource` cover drift, an unread module and the source alone.
The open product questions are tracked on BND-216.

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
gtfo compose --kcc ~/src/k8s-config-connector --state terraform.tfstate --out charts/ --env prod
tofu show -json > state.json && gtfo compose --kcc ... --state state.json --out charts/   # OpenTofu, encrypted or not
gtfo compose ... --call gke_standard          # one call
gtfo compose ... --single platform            # the whole state as one chart
gtfo compose --kcc ... --fleet fleet.yaml --provider-schema schema.json --out charts/   # a fleet (manifest)
gtfo compose --kcc ... --state a.tfstate --state b.json --state c.tfstate --out charts/  # a fleet (by fingerprint)
gtfo compose --kcc ... --fleet fleet.yaml --source ./app --out charts/    # a fleet, with the module's source as evidence
gtfo compose --kcc ... --source ./app --out charts/                       # the source alone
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
`subnetwork` moves only the subnetwork ref. `TestComposedDeletionPolicy`
checks the deletion policy's precedence, the overlay and the schema's
refusals; `TestVerifyCatchesDeletionPolicy` checks that a changed
deletion default is not proven.
The one-state path is unchanged by fleet mode: its charts are byte-identical.
Fleet mode's tests are under "Fleet mode" above.

## Next

- Fetch registry and git child modules (`terraform init` / `tofu init`, or
  `.terraform/modules`) so they are evidence too (an open product question
  on BND-216), and read `.tf.json`.
- Let an agent propose further values (BND-61). The tier rules accept or
  reject them, and verify still decides.
- Wire `compose` into `gtfo state` as the fallback before freezing.
- Run a composed chart live through the adoption path that `folders`
  proved, for a chart that has no catalog counterpart.
