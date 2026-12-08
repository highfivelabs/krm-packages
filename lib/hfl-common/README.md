# hfl-common

A Helm library chart of the helpers every Bundt chart shares, whatever its
provider (BND-52): the placement block and the deletion policy; names,
labels, common annotations and resource references follow.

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
