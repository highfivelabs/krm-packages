# hfl-common

A Helm library chart of the helpers every Bundt chart shares, whatever its
provider (BND-52): the placement block, names and region codes, labels
and annotations, resource references, and the deletion policy.

Every catalog chart carries a copy of `templates/_hfl-common.tpl` as its
own `templates/_hfl-common.tpl`, beside its provider's helpers
(`lib/_kcc.tpl`, `lib/_ack.tpl`, `lib/_aso.tpl`), because a chart is
published alone; `gtfo compose` writes the same copy into every chart
it composes. `hack/sync-lib.sh` makes the copies and `hack/test-lib.sh`
fails when one differs. The library is also a real `type: library` chart,
so a chart can take it as a dependency instead (its test chart does).

## Placement

Every composed chart exposes the same placement block as top-level values,
which Bundt fills from the StackInstance:

```yaml
projectId: acme-prod-1          # the project the resources live in
region: northamerica-northeast1 # zones are the region plus their letter
network: heron-vpc              # the VPC network the chart makes or attaches to
subnetwork: heron-nane1         # likewise, the subnetwork
codeName: heron                 # the stack's short unique name; names start with it
environment: prod               # the Environment's name
labels:                         # on every labelled resource, under its own
  team: payments
```

`placement.schema.json` is the block's one definition: the names, their
order, types, descriptions and checks (a project ID's shape, lowercase
names of up to 63 characters, Kubernetes label keys and string values).
Every value is required; an empty string means the chart does not use it.
A chart's closed `values.schema.json` takes the fragment's properties as
they are: `gtfo compose` writes them from its copy
(`gtfo/internal/gtfo/hflcommon/placement.schema.json`), and
`hack/sync-lib.sh` keeps that copy and the test chart's schema equal to
this one.

Two helpers read the block in a template:

- `hfl-common.placement` (argument: the root context) returns it as a JSON
  object. A missing value, a value of the wrong type, or labels that are
  not a map of strings stop the render, so a chart without the schema
  still cannot render a wrong name.
- `hfl-common.placement.require` (`root`, `name`, `for`) returns one string
  value and stops the render when it is empty, naming what needed it:
  `{{ include "hfl-common.placement.require" (dict "root" $ "name" "codeName" "for" "cluster") }}`.

`hfl-common.placement.names` lists the values in the fragment's order;
`hack/test-lib.sh` checks it against the fragment.

## Names

`hfl-common.name` names one object the chart makes:
`{codeName}-{component}` (`heron-gke`), so two instances in one project
never collide. It is never truncated.

```yaml
metadata:
  name: {{ include "hfl-common.name" (dict "root" $ "id" "bucket" "component" "assets" "apiVersion" "storage.cnrm.cloud.google.com/v1beta1" "kind" "StorageBucket") }}
```

- **Region code, only where it would otherwise collide.** When the
  stack places the chart in more than one region (Bundt sets
  `global.bundt.multiRegion: true`) and the kind's name is unique across
  a project or the world, the region's short code goes in:
  `heron-nane1-assets`. A kind unique per region already (a subnet, a
  regional GKE cluster) keeps `heron-gke`, and so does a name the code
  would push past the kind's limit; there the verify suite's collision
  test is the backstop.
- **Hash, never truncation.** A name longer than the kind's limit keeps
  its start and ends in 8 characters of its SHA-256:
  `heron-orders-analytic-c305e732` for a 30-character service account.
  Two long names stay apart.
- **`names.<id>`** replaces the whole name for one object, for an
  organization's own naming; one longer than the kind allows stops the
  render.

`hfl-common.nameRules` holds each kind's limit and uniqueness scope
(`region`, `project` or `global`); a kind it lacks takes 63 characters
and `project`, which is safe: the region code goes in when it could be
needed. Until the Registry carries both for every kind (BND-53), the table
is the source. Pass `maxLength` for a lower limit (a name other names are
built from).

## Region short codes

`hfl-common.regionShort` gives a region's short code: `us-east4` is
`use4`, `northamerica-northeast1` is `nane1`, `asia-south1` is `ass1`.
Codes are looked up in a table, not computed in the template, so a new
region never changes an existing code, and a region the table lacks stops
the render. Pass `withProvider` for a name or label that spans clouds:
AWS `us-east-1` and Google Cloud `us-east1` are both `use1`, so
`aws-use1` and `gcp-use1`.

`regions.yaml` is the table's source. A hyphenated region (Google Cloud,
AWS) gets its code by rule: continent, direction, number. Azure's regions
(`eastus2` is `eus2`) and AWS's `us-gov-*` and `eusc-*` have codes written
by hand. `bin/catalogtool regions` writes it into the template as
`hfl-common.regionCodes`; then run `hack/sync-lib.sh`. The `tools/regions`
tests fail CI when two regions of one provider share a code or the
template is out of date, and gtfo's `TestRegionShortMatchesLibrary`
checks that composed charts' region codes agree with the table.

## Labels and annotations

Bundt puts its identity labels (`hfl.dev/team`, `hfl.dev/environment`,
`hfl.dev/stack-template`, `hfl.dev/stack-instance`, `hfl.dev/component`,
spelled `hfl-team` and so on on the clouds) and the Environment's labels on
every object after rendering, so a chart never sets them.

```yaml
metadata:
  {{- with include "hfl-common.labels" (dict "root" $ "own" (dict "tier" "hot")) | fromJson }}
  labels:
    {{- toYaml . | nindent 4 }}
  {{- end }}
  annotations:
    {{- include "hfl-common.annotations" (dict "root" $ "provider" "kcc" "id" "bucket" "apiVersion" "storage.cnrm.cloud.google.com/v1beta1" "kind" "StorageBucket") | nindent 4 }}
```

- `hfl-common.labels` returns the placement block's `labels` with the
  object's own over them. An unprefixed key reaches the cloud, so it and
  its value take the narrowest cloud form, the one Bundt's labels take
  (lowercase letters, digits, `_` and `-`, at most 63, a key starting with
  a letter); a prefixed key stays in Kubernetes. A key of Bundt's, or one
  starting `hfl-`, stops the render.
- `hfl-common.supports` declares which values of a governed Environment
  label the chart supports
  (`(dict "root" $ "key" "data-class" "values" (list "internal" "restricted") "require" true)`),
  and stops the render for any other: an Environment the chart was not
  built for is refused at plan time.
- `hfl-common.annotations` gives `hfl.dev/id`, the project annotation
  (`cnrm.cloud.google.com/project-id`, Config Connector only, from
  `projectId` when it is set) and the deletion policy's annotation, then
  the object's own (`own`); one that would change a key above stops the
  render.

## Resource references

```yaml
spec:
  networkRef: {{ include "hfl-common.ref" (dict "root" $ "id" "network" "component" "vpc" "apiVersion" "compute.cnrm.cloud.google.com/v1beta1" "kind" "ComputeNetwork") }}
  sharedNetworkRef: {{ include "hfl-common.inputRef" (dict "root" $ "input" "networkName" "format" "projects/{projectId}/global/networks/{value}") }}
```

- `hfl-common.ref` refers to an object of the same chart: `{"name": ...}`,
  built with `hfl-common.name` from the same arguments the object's own
  name takes, so the reference follows `names.<id>`, the region code and
  the hash. `withKind` adds `apiVersion` and `kind`, for a field that
  refers to more than one kind.
- `hfl-common.inputRef` refers to something outside the chart through an
  input value, which Bundt fills from an upstream StackInstance's output
  (`${components.db.outputs.host}`) before rendering: `{"external": ...}`,
  the value as it is or inside `format`, where `{value}` is the input and
  `{projectId}`, `{region}` and the other placement values are the
  block's. An empty input, or an empty placement value the format needs,
  stops the render, naming it.

Both return JSON, which YAML reads as it is.

## Publishing and the example charts

The library is published as an OCI chart, `hfl-common` at
`oci://cr.highfivelabs.dev/charts`, by factory's package job
(`factory package library -repo krm-packages -all`) from
a commit on `main`. Its version is `Chart.yaml`'s: a published version
never changes, so any change under `lib/hfl-common/`, its tests,
examples and this README included, needs a higher `version` (semver: a
new helper is minor; a helper that renders differently is major;
otherwise a patch). CI fails a pull request without one. A merged bump is
published by factory's scheduled sweep, with no one starting it.

A chart takes it as a dependency at an exact version and bundles it when
packaged (`helm dependency build`, then `helm package`), so a render
needs no network.

```mermaid
flowchart LR
  OCI["Public OCI registry"] -->|Pinned hfl-common version| Build["helm dependency build"]
  Build --> Package["Chart archive with bundled library"]
  Package --> Render["Offline Helm render"]
```

The library is pulled when the chart is built and bundled for rendering.

```yaml
dependencies:
  - name: hfl-common
    version: 0.2.0
    repository: oci://cr.highfivelabs.dev/charts
```

Helm gives a dependency a key in the chart's values (`hfl-common`, with
`global` copied into it), so a closed `values.schema.json` must allow it.

`examples/` holds three charts built only from these helpers, each over
its own test cases: `gke` (a regional cluster on an existing network, its
node pool and the nodes' service account), `shared-vpc` (a network, a
subnetwork with secondary ranges, a router and NAT) and `platform-project`
(a project under a folder, its APIs, a bucket that holds data, a
service account, for Environments whose governed `data-class` it
supports). `hack/test-lib.sh` builds each against the published library
(`HFL_COMMON_LOCAL=1` uses this checkout's instead, before a version is
published), checks that its schema carries the placement block as
`placement.schema.json` has it, renders each `tests/<case>.values.yaml`
against `tests/golden/`, validates the objects against Config Connector's
CRD schemas, and checks that each `tests/<case>.fail.yaml` is refused.

## Deletion policy

One abstract setting says what deleting an object does to its cloud
resource: `abandon` keeps it, `delete` deletes it. A chart exposes:

```yaml
deletionPolicy: abandon        # the chart-wide default
deletionPolicies:              # per resource, by its stable key (hfl.dev/id)
  sqlinstance-orders: abandon
  computenetwork-main: delete
```

For each object the first of these that is set wins:

| Order | Setting | Who sets it |
| --- | --- | --- |
| 1 | `global.bundt.deletionPolicy: abandon` | Bundt's planner, at render time (below) |
| 2 | `deletionPolicies.<id>` | the user, per resource |
| 3 | the chart-wide default | the user: `deletionPolicy` in a composed chart; a catalog chart's `deletion_policy`, resolved by the chart (`DELETE` by default) |
| 4 | the kind default | the library: `abandon` for a stateful kind (`hfl-common.statefulKinds`: databases, buckets, KMS keys, disks, ...), else `delete` |

A chart can mark an object `keep` (the helper's `keep` argument;
`kcc.metadata` and `aso.metadata` take it too). That covers a child its
provider cannot delete apart from its parent, such as a storage
account's blob service, or a setting. Such an object always abandons,
and `deletionPolicies.<id>: delete` for it stops the render instead of
being silently ignored.

An unknown value stops the render: guessing either way can lose a
resource or leave one behind.

`hfl-common.deletionPolicy.annotations` (YAML lines) and
`hfl-common.deletionPolicy.annotationMap` (JSON) render the provider's own
annotation. `delete` renders nothing, since it is every provider's
default; on krm-rest-runtime an explicit `delete` would also lift a
protected kind's deletion protection.

| Provider | `provider` | Annotation for `abandon` | Checked against |
| --- | --- | --- | --- |
| Config Connector (and config-connector-extensions) | `kcc` | `cnrm.cloud.google.com/deletion-policy: abandon` | [Managing and deleting resources](https://cloud.google.com/config-connector/docs/how-to/managing-deleting-resources) |
| ACK (and ack-extensions) | `ack` | `services.k8s.aws/deletion-policy: retain` | [Deletion policy](https://aws-controllers-k8s.github.io/community/docs/user-docs/deletion-policy/) |
| Azure Service Operator (and aso-extensions) | `aso` | `serviceoperator.azure.com/reconcile-policy: detach-on-delete` | [Annotations](https://azure.github.io/azure-service-operator/guide/annotations/) |
| krm-rest-runtime (the `*-krm-extensions`) | `krm` | `krm.hfl.dev/deletion-policy: abandon` | krm-rest-runtime `reconciler/reconciler.go` (`AnnDeletionPolicy`, v0.23.0) |

ASO folds "what the operator may do" and "what deleting does" into one
annotation: an object that needs `skip` (read only) must not also take
this helper's annotation.

```yaml
metadata:
  annotations:
    hfl.dev/id: "bucket"
    {{- with include "hfl-common.deletionPolicy.annotations" (dict "root" $ "provider" "kcc" "id" "bucket" "apiVersion" "storage.cnrm.cloud.google.com/v1beta1" "kind" "StorageBucket") }}
    {{- . | nindent 4 }}
    {{- end }}
```

Pass `"default"` when the chart resolves its own chart-wide policy (the
catalog's `kcc.metadata`, `ack.metadata` and `aso.metadata` pass their
chart's `deletion_policy`); without it the helper reads `deletionPolicy`.

### Bundt's overlay (the hook for the cutover planner)

During a cutover Bundt must be able to abandon every resource of a chart
without touching the user's values, so a cutover that fails halfway can't
lose state. The planner renders with one more values layer of its own:

```yaml
global:
  bundt:
    deletionPolicy: abandon
```

It beats every other setting, reaches subcharts (it is under `global`),
and leaves `deletionPolicy` and `deletionPolicies` as the user wrote them:
the planner restores the user's choice by rendering without the layer.
It uses the same key and word as the chart's own setting, but takes only
`abandon` (or null): `delete` stops the render, so Bundt can never force
a deletion.
A bad user value still stops the render under the overlay, so it can't
surface only once the overlay is removed. Composed charts accept the key
in their values schema, and so do catalog charts' closed schemas (with
`deletionPolicies`) from the minor release that followed this library
(each chart's README, "Changes").

## Tests

`hack/test-lib.sh` (run by `task test`) renders `tests/chart`, which takes
the library as a dependency, has `placement.schema.json` as its values
schema, and renders one object per provider, stateful and not (plus the
placement block for the `placement*` cases), for each
`tests/<case>.values.yaml` against `tests/golden/`, and checks that each
`tests/<case>.fail.yaml` is refused with its message.
Every catalog chart's golden renders are unchanged by the library, and
`gtfo`'s `TestComposedDeletionPolicy` covers the precedence on a
composed chart.
