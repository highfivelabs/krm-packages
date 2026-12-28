# The Google Cloud catalog: design

Draft, 2026-11-09. How Bundt's seed catalog of Packages
for Google Cloud is modelled, and the pilot that tests the model. The goal
is to make the transition from Terraform much simpler for teams,
starting from the foundational layers of Cloud Foundation Fabric.

The AWS charts (`charts/aws`) follow this design with AWS Controllers for
Kubernetes (ACK) in place of Config Connector; `docs/aws.md`, section 8,
says where they differ.

Read with: Bundt's `specs/catalog/packages.md` and `templates.md` (what a
Package and a Template are), `drafts/agreed/README.md` (providers, the
escape hatch), `drafts/delivery/README.md` (hooks, CRDs, the dependency
graph), `drafts/capabilities/README.md`; `docs/gcp-inventory.md` here
(every fabric module against Config Connector).

## Decisions

The decisions of 2026-11-09, applied in the sections below.

1. **Naming and shape.** `gcp-<module>` is the Package name. Follow
   fabric's own module naming closely, and its pattern: one core resource
   per module, with auxiliary and related resources (IAM, attachments)
   around it. The catalog follows the same pattern, which works well for
   composition. So a chart is named for its module, its
   core object is the first thing it renders (`bucket`, `network`,
   `project`, `service_account`), and everything else hangs off it. A new
   catalog entry is a module-shaped thing, not a stack of unrelated
   resources; what spans modules is a Template.
2. **Outputs are selective, as Terraform's are.**
   A Package outputs fabric's declared outputs and nothing more, never a
   whole object. Binding every rendered object as `resources.<id>`,
   whatever its kind, is only the mechanism that lets CEL select them:
   objects of any type are bound, and CEL selects among them.
   The component's values are bound too, as `inputs`.
3. **Alpha kinds only behind an opt-in value per chart** (`allow_alpha`).
   **Beta kinds are on by default.**
4. **Factories**: the generator is accepted in principle, after a closer
   look at what it produces. The worked example is in "Factories, worked".
   **Built** (2026-11-15, RECPF; the builder: "RECPF: as recommended (Build
   the generator the design accepts in principle. Leave project-factory
   blocked until then. Also: yes to config-connector-extensions'
   IAMBinding taking CloudFunctionsFunction, AssetFeed's parent comparison
   fix, and a stable Cloud Armor association; SCC v2 mute config and
   project SHA module kinds at low priority.)"): `catalogtool factory`
   (`task factory`, `tools/factory/README.md`), with the worked example as
   its golden test. The config-connector-extensions parts of the answer
   are that repository's.
   **Confirmed** (2026-11-16, FACTGEN; the builder, on the Open decisions
   page: "FACTGEN: as recommended (Confirm all four: one Instance per project; the inline Stack shape (spec.components list with package and inputs, Instance spec.stack with no version); the folders as their own Instance, whose IDs projects take as literals until Bundt binds outputs across Instances; and the gcp-factory Team owning every generated Stack, so a Team-scoped plan deletes what left the tree. Accept the corrections that follow fabric: the prefix on the project ID, fabric's bucket names, and keep only when deletion_policy is ABANDON.)"): the four choices and the corrections listed under
   "Factories, worked".
5. **Authoritative IAM**: the kind is `IAMBinding` (first built as
   `IAMRoleBinding`) in config-connector-extensions. Non-authoritative IAM
   is preferred, so the additive `IAMPolicyMember` stays the
   default, `IAMPartialPolicy` serves `iam` and `iam_by_principals`, and
   `IAMBinding` is used only for fabric's `iam_bindings`, which are per
   role (K5, 2026-11-10: charts 0.4.0; section "IAM"). It is
   `iam.gcp.hfl.dev/v1beta1`, so the charts render it by default (K12,
   2026-11-10: `IAMBinding` is promoted to `v1beta1` first, then becomes
   the default in 0.4.0).
6. **Live runs**: the service account
   `$GCP_LIVE_SA` is approved
   and made (no keys). Rules in "Testing".
7. **Entry points are `task`** (Taskfile.yml), as in every repo: `task
   test`, `task test-live`, `task inventory`.
8. **Factory findings accepted** (after the worked example): the generator
   moves a project's grant to its own service account to the account's
   side, rewrites entries keyed by principals that are expressions into
   additive bindings, and writes folder IDs as literals for now.
   Cross-Instance references are a gap planned in Bundt.
9. **A test provisioner** is the pattern for live tests that need real
   folders, projects, policies or identities ("Testing", "The test
   provisioner"). The privileged principal it needs waits on a test
   folder, and the builder creates it.
10. **Whole names, labels and tags** (2026-11-09 and 2026-11-10): a
    required prefix is too prescriptive. Every chart takes
    `names.<resource>` (a collision-prone cloud name in full), defaults a
    name not set from one base `name`, keeps `namePrefix` as an optional
    convenience, and takes `labels` (Kubernetes) and `tags` (cloud labels or
    tags), which it applies to every resource. Bundt supplies names and
    identity labels from team naming conventions; charts accept them and
    compute none ("Names, labels and tags").
11. **Ids and outputs** (2026-11-09 and 2026-11-10): every object carries
    an `hfl.dev/id`, and two objects of one kind must have distinct ids or
    Bundt's plan blocks; outputs are bare CEL, never `${...}` ("Outputs").
12. **A Template version is only recorded rows** (2026-11-10, K7), not an
    OCI parent artifact ("Versioning and the OCI layout").
13. **Container Registry maps to Artifact Registry** (the builder,
    2026-11-13: "Container Registry: map to Artifact Registry";
    config-connector-extensions `docs/design.md`, decision 30). Google's
    Container Registry is shut down, so no kind is built for
    `google_container_registry`. The inventory maps it to Config
    Connector's `ArtifactRegistryRepository` (`hack/inventory/manual.py`),
    and the `container-registry` chart ports fabric's module as the
    `DOCKER` repository with gcr.io domain support that Google defines for
    the module's `location`: empty is `gcr.io` in `us`, `US` `us.gcr.io` in
    `us`, `EU` `eu.gcr.io` in `europe`, `ASIA` `asia.gcr.io` in `asia`.
    The repository's IAM replaces the bucket's, and the `id` output is the
    repository's resource name, not a bucket
    (`charts/gcp/container-registry/README.md`).
    Cloud Storage roles in `iam` (CRREG-1, answered by the builder
    2026-11-15: "I think as recommended for CRREG-1"; on the page:
    "gcr.io repositories are legacy and worth supporting for orgs that
    still use them but not otherwise, we should warn against using this.
    feel free to merge PRs related im taking the recommended path").
    The recommendation taken: "Translate with the table below, and log a
    note for each converted role so tfvars convert one to one. Keep
    refusing any other storage role. Also accept that the id output is now
    the repository's resource name, not the bucket name." So the chart
    (0.2.0) translates `roles/storage.objectViewer` and
    `roles/storage.legacyBucketReader` to `roles/artifactregistry.reader`,
    `roles/storage.legacyBucketWriter` to `roles/artifactregistry.writer`,
    and `roles/storage.legacyBucketOwner` and `roles/storage.admin` to
    `roles/artifactregistry.repoAdmin`, merging members of roles that
    translate to one role into one binding. Each converted role gives a
    note that gcr.io repositories are legacy and new setups should use a
    native Artifact Registry repository with Artifact Registry roles; the
    chart's README carries the same deprecation line. Any other
    `roles/storage.*` role is still refused.
14. **A Looker instance's OAuth client secret comes from a Kubernetes
    Secret** (the builder, 2026-11-15, RECLOOK: "RECLOOK: as recommended
    (Yes. Add a secretKeyRef for oauthConfig.clientSecret, then the chart
    takes client_secret from a Kubernetes Secret, as bigquery-connection
    does.)"). config-connector-extensions' `LookerInstance` takes
    `oauthConfig.clientSecret` as Config Connector's secret shape, `value`
    or `valueFrom.secretKeyRef` (its decision 33), and the `looker-core`
    chart takes `oauth_config.client_secret` as `{secretName, key}`
    (`docs/secrets.md`), rendered as the `valueFrom.secretKeyRef`; the
    secret itself, a string, stops the render
    (`charts/gcp/looker-core/README.md`).
15. **config-connector-extensions' promoted and new kinds replace alpha
    kinds and refusals** (2026-11-15), following the builder's answers of
    that day to config-connector-extensions' questions: EXTQ6-1 ("Yes:
    promote field-gap kinds under the same rule. The catalog's charts
    refuse alpha kinds whatever gap a kind fills."), CCEQ ("build the
    service-agents config under decision 18") and RECPF ("yes to
    config-connector-extensions' IAMBinding taking CloudFunctionsFunction,
    AssetFeed's parent comparison fix, and a stable Cloud Armor
    association"). At its pin `81c3f9b5` (its decisions 34 to 36): every
    kind of it that is `v1beta1` renders as `v1beta1` with no
    `allow_alpha` (`IAMMember`, `ComputeRouterRoutePolicy`,
    `ComputeRegionNetworkEndpoint`, the three regional network firewall
    policy kinds; a chart left with no alpha kind keeps `allow_alpha` as a
    value that changes nothing, so components that set it still render);
    `asset_feeds` in `project`, `folder` and `organization` render its
    `AssetFeed` (`asset.gcp.hfl.dev/v1beta1`), so a project feed names the
    project by its `Project` object or ID and no longer needs
    `project_reuse.attributes.number`; `cloud_armor_policy` in `project`,
    `folder` and `organization` renders its
    `ComputeOrganizationSecurityPolicyAssociation`
    (`compute.gcp.hfl.dev/v1beta1`) with fabric's exclusions (a folder's
    `excluded_folders` and any project exclusion stay refused, as fabric
    refuses them); `service_agents_config` in `folder` and `organization`
    renders one `ServiceIdentity` (`serviceusage.gcp.hfl.dev/v1beta1`) per
    service, and `service_agents` outputs each one's `status.email`; and
    `cloud-function-v1`'s `iam` is one `IAMBinding` per role on the
    function, exact as fabric's binding.
16. **Folder and organization log sinks are config-connector-extensions'
    `LoggingLogSink`, granted with its `IAMMember`** (the builder,
    2026-11-15, CCEQ, answering config-connector-extensions' section 10
    question 7: "Q7: our own LoggingLogSink (v1beta1); no Folder kind
    (deletion-policy abandon or Bundt's guard); our own OrgPolicyPolicy
    only if the catalog can't order deletes; build the service-agents
    config under decision 18."). The `folder` and `organization` charts
    render `logging_sinks` as `logging.gcp.hfl.dev/v1beta1`
    `LoggingLogSink` (config-connector-extensions #137), which has
    `interceptChildren` and a project destination: `intercept_children`
    and type `project` are no longer refused (fabric's own check, that
    `intercept_children` needs type `project` and `include_children`,
    stops the render). Config Connector's `IAMPolicyMember.memberFrom.logSinkRef`
    resolves only Config Connector's `LoggingLogSink`, so the writer
    identity is granted with config-connector-extensions' `IAMMember`
    (`iam.gcp.hfl.dev/v1beta1`) and its `memberFrom.logSinkRef`
    (config-connector-extensions #139), which waits for the sink's
    `status.writerIdentity`. The roles are fabric's per type:
    `storage.objectCreator` on a bucket, `pubsub.publisher` on a topic,
    `bigquery.dataEditor` on a dataset (no longer refused: `IAMMember`
    takes a `BigQueryDataset`), `logging.bucketWriter` on a log bucket's
    project under fabric's condition, and `logging.logWriter` on a
    destination project. The `project` chart keeps Config Connector's
    sink (it needs neither field).

## Summary

1. **One Helm chart per fabric module, one Package per chart.** The chart
   renders Config Connector objects. Its values are the module's
   Terraform variables (same names, types, defaults and validations, in
   `values.schema.json`), so a module block becomes a values file one to
   one. Its Package's outputs are the module's declared outputs and
   nothing more, selected by CEL from the live objects and the values.
2. **Nothing is dropped silently.** A variable Config Connector cannot
   express stays in the schema and stops the render with a message naming
   the gap.
3. **Helm by default; kro only for wiring that must happen at runtime
   inside one Package and that no Config Connector reference can carry.**
   None of the 91 modules needs it today (section "kro or Helm").
4. **IAM**: additive variables become `IAMPolicyMember`, authoritative
   ones `IAMPartialPolicy`, never `IAMPolicy`. Role-authoritative IAM is
   the largest gap, 43 modules (gap 1 in the inventory); the kind that
   closes it is config-connector-extensions' `IAMBinding`
   (`v1beta1`), which renders `iam_bindings` by default from 0.4.0.
5. **References**: Config Connector references inside a chart, Bundt's
   `valueFrom` between charts.
6. **Deletion**: Config Connector's default (delete), as Bundt decided;
   `deletion_policy: ABANDON` keeps the resources.
7. **Organization and folder Packages run only where the platform team's
   identity does**, never in a team's namespace.
8. **Alpha kinds are opt-in per chart** (`allow_alpha`); beta kinds are
   on.
9. **Tests in three layers**: render (every change, offline), a fake cloud
   (an offload VM), a real project (pilot only, cleaned up).

The pilot ports iam-service-account, gcs, net-vpc and the core of
project, and proves render, the fake cloud and (for three of the four) a
real project ("Pilot").

## A Package per module

### The chart

`charts/gcp/<module>/`:

| File | Holds |
| --- | --- |
| `Chart.yaml` | name (the fabric module's), version (the chart's own semver), `appVersion: fabric-v60.0.0`, the source module and commit as `sources` and `hfl.dev/source*` annotations, `hfl.dev/config-connector` (the release it is checked against) |
| `values.yaml` | every Terraform variable of the module, with its default |
| `values.schema.json` | the variables' types, enums and required fields, and the module's `validation` blocks where JSON Schema can say them; `additionalProperties: false`, so a misspelt value is refused |
| `templates/*.yaml` | one file per fabric `.tf` file it ports, each naming its source file |
| `templates/_kcc.tpl` | the shared helpers (a copy of `lib/_kcc.tpl`) |
| `package.yaml` | the Bundt Package document: name, version, `engine: helm`, `providers: [kcc]`, outputs |
| `README.md` | what is ported, what is refused and why, outputs, and how to come from Terraform |
| `tests/` | render cases (`*.values.yaml` with golden files), refusals (`*.fail.yaml`), and the fake-cloud case (`mock.values.yaml`) |

### Values mirror the Terraform variables

Same names (snake_case, as Terraform has them, not Helm's camelCase), same
defaults, same validations. A team's `module "x" { ... }` arguments become
the component's inputs with no renaming, and a converter (HCL to YAML) is
all a migration needs. Defaults that reach the cloud stay fabric's, even
odd ones (`display_name: Terraform-managed.`), because a resource adopted
from Terraform must not change on its first apply ("From Terraform").

Validations that JSON Schema cannot express (across fields, on computed
names) are template checks that fail with fabric's message:
`iam-service-account` checks the account ID is 6 to 30 characters, `gcs`
that autoclass needs `STANDARD`, `net-vpc` that a subnet has a range.
Validation happens when Bundt renders, at plan time, so a bad value is a
blocking finding on the plan (packages.md R16), never a failed apply.

### What Config Connector cannot express is refused, by name

Each module variable with no Config Connector field or kind is still in
the schema, defaulting to empty, and `kcc.unsupported` stops the render
when it is set:

```text
gcs: rpo is not supported: StorageBucket has no rpo field (Config
Connector PR #13713) (docs/gcp-inventory.md, "Gaps")
```

So a team learns at plan time, on the plan, that one setting does not
carry over, rather than finding it missing in the cloud. When a Config
Connector release (or a config-connector-extensions kind) closes the gap,
the chart's next minor version maps it.

Three kinds of refusal, each saying which it is: a gap (no kind or field;
listed in the inventory), alpha (a `v1alpha1` kind; see "Alpha kinds"),
and "not ported yet" (Config Connector has it; the pilot did not map it).

### Alpha kinds

Beta (`v1beta1`) kinds are always on. A feature that needs a `v1alpha1`
kind, whose schema Config Connector may change between releases, is
refused until the component sets the chart's `allow_alpha: true`:

```text
net-vpc: network_attachments needs the alpha Config Connector kind
ComputeNetworkAttachment: set allow_alpha: true to accept that its schema
may change (docs/design.md, "Alpha kinds")
```

`allow_alpha` is a value of the chart, so a Template or an Instance sets
it per component, a Stack for a whole team's use, and a Policy (L3) can
forbid it per Environment. A chart has the value once it ports an alpha
kind: `net-vpc` (network attachments, PSA route exchange, peered DNS
domains) and `gcs` (managed folders) have it. config-connector-extensions'
own `v1alpha1` kinds count as alpha too, and its `v1beta1` kinds as beta:
`IAMBinding` is `iam.gcp.hfl.dev/v1beta1`, so it needs no `allow_alpha`,
and its CRD is copied in `crds/config-connector-extensions` for the
render tests. An alpha feature is render-tested against the kind's
schema and not applied to a cloud until a fake-cloud or live case covers
it, which each chart's README says. An alpha kind not ported yet is
refused even with `allow_alpha`.

### Names

- **Kubernetes names** come from the component's name, which Bundt passes
  as the release name (packages.md R13), plus the item's key:
  `<component>-subnet-europe-west1-production`. When the key holds
  characters a name cannot (`roles/logging.logWriter`), or the name would
  pass 63 characters, it ends with 8 hex characters of the key's sha256,
  so two keys never collide and a name never changes between renders.
- **Cloud names** are in `spec.resourceID`: the name set under
  `names.<resource>` in full, else fabric's (`<prefix>-<name>`), with the
  optional `namePrefix` in front (below).
- Kubernetes names are an interface: renaming an object deletes the old
  one and its cloud resource ("Versioning").

### Names, labels and tags

The rule, 2026-11-09 and 2026-11-10: a required prefix is too
prescriptive. Teams name things their own way (an environment short name,
a region code, a team acronym), so **every chart takes whole names, and
Bundt supplies them** from the team's naming convention, one level up
(Bundt's `drafts/naming`: named CEL expressions on a Team, overridable by
an Environment, used by Templates as `${naming.<name>}`). The chart accepts
names and identity labels; it computes none.

Every chart takes these values. None is a Terraform variable, and the
coverage counts none as one (`docs/coverage`, "adds ..." in the notes).

| Value | What it does |
| --- | --- |
| `names.<resource>` | sets one collision-prone cloud name in full: `names.bucket` and `names.topic` (gcs), `names.serviceAccount` (iam-service-account), `names.network` and `names.dnsPolicy` (net-vpc), `names.project` (project). A name set here is used as given: no `namePrefix`, no module `prefix`. Its length (and, where the cloud wants it, a leading letter) is checked; another key is refused |
| `name` | the base name. A name not set under `names` derives from it as fabric derives it (`<prefix>-<name>`) |
| `namePrefix` | an optional convenience: `<namePrefix>-` in front of every derived name, never one set under `names`. Empty (the default) changes nothing |
| `labels` | Kubernetes labels on every object. A prefixed key (`hfl.dev/team`) stays in Kubernetes; an unprefixed one also becomes a Google Cloud label, because Config Connector copies unprefixed `metadata.labels` to the resource, so it must also be a valid Google Cloud label |
| `tags` | cloud labels or tags on every resource. On Google Cloud these are labels, which Config Connector carries only as unprefixed `metadata.labels`, so each must be a valid Google Cloud label. (ACK would render AWS tags, ASO Azure tags) |

`kcc.resourceName` (in `lib/_kcc.tpl`) picks `names.<key>` or the derived
name; `kcc.names` refuses a key the chart does not have; `kcc.labels` merges
`tags`, `labels` and an object's own labels, refusing an invalid label, one
of the chart's `app.kubernetes.io/*` keys, or a key set twice with
different values.

**Example.** A Template whose Team defines `naming.prefix` as
`${team.shortName}-${environment.shortName}-${target.regionCode}`:

```yaml
inputs:
  name: assets
  names:
    bucket: ${naming.prefix}-assets       # shop-dev-euw1-assets
  labels:
    hfl.dev/team: ${team.name}             # stays in Kubernetes
  tags:
    team: ${team.name}                     # a label on the bucket
```

Bundt also stamps its identity labels and tags (team, environment, stack,
instance, component, plan digest) on every resource, through these values
or a post-render step (Bundt's `drafts/naming`, answer 2). Grouping, cost
and search use the labels, never parsed names.

**Which names.** Each name the chart gives a singular cloud resource has a
`names` key. Repeated sub-resources (subnets, routes, network attachments,
PSA ranges) are named in their own entries, as fabric's are; those names
are whole names already, with `namePrefix` in front when it is set. A
name derived from another (a route or peering without a name of its own,
`<network>-<key>`) derives from the network's name as set. A name that
*refers to* something this chart does not name is never changed:
`encryption_key`, `log_bucket`, a peer network's self link, a Shared VPC
host project. A name this chart computes for something it does not create
(`bucket_create: false`, `vpc_reuse`, `project_reuse`) is computed the same
way, so `names.bucket` names the existing bucket.

**namePrefix, the convenience.** `prefix` keeps fabric's meaning and
`namePrefix` goes outermost: `<namePrefix>-<prefix>-<name>`. With
`namePrefix: shop-dev`, `prefix: test`, `name: data` the bucket is
`shop-dev-test-data`; with `namePrefix` empty it is `test-data`, fabric's.
The converter maps a Terraform `prefix` to `prefix`, never to `namePrefix`.
Kinds with no name of their own, or whose name the cloud fixes (IAM
bindings, `Service`, `OrgPolicyPolicy`, notifications, liens), are listed
with their reason in the chart's `tests/name-prefix.yaml`, and `task test`
checks every other object's cloud name carries the prefix (or a name the
case sets under `names`), and that an empty prefix changes nothing
(`catalogtool nameprefix`).

**Limits.** A name set in full is always checked; a derived name is
checked when a `namePrefix` is set (without one, the render is the
Terraform module's). Limits used: bucket 63, project ID 30, service account
ID 30, network, subnet, route, address, policy, peering, attachment 63,
Pub/Sub topic 255. Bundt checks rendered names against the clouds' rules at
plan time too (a blocking finding), so the chart's check is the early copy.

### Project, labels, scope

- `project_id` set: every object carries
  `cnrm.cloud.google.com/project-id`. Unset: Config Connector takes the
  namespace's annotation, which Bundt's kcc `namespaceSetup` Package sets
  from the Environment's `spec.cloud.gcp.project`. Templates should leave
  it unset or write `${environment.cloud.gcp.project}`.
- The chart's `labels` and `tags` go on every object's `metadata.labels`
  (fabric's `labels`, which fabric puts on the core resource, are the
  chart's `labels`). Config Connector copies unprefixed labels to the cloud
  resource and skips prefixed ones, so Bundt's `hfl.dev/*` and ApplySet
  labels never reach the cloud.
- Every object carries `hfl.dev/id` (below) and two standard labels,
  `app.kubernetes.io/name` (the chart) and `app.kubernetes.io/instance`
  (the release). Not `managed-by`: Bundt applies the objects, not Helm, and
  the ApplySet labels already say what manages them. Not `version`: the
  chart's version is in its Package and Chart.yaml, and a label carrying it
  would change every object on every release.

### Outputs

A Package's outputs are CEL over its rendered resources' live status
(packages.md R8). The charts assume this binding, confirmed on 2026-11-09 (Bundt's `drafts/cel`, answers 1 to 3), and the
pilot evaluates it (`tools/catalogtool outputs`):

- each rendered object is bound by its id as `resources.<id>` (or
  `resources["subnet:europe-west1/apps"]` when the id is not a CEL
  identifier), **whatever its kind**: CEL selects what an output needs from
  them. Its id is its `hfl.dev/id` annotation; Bundt gives an object without
  one a default id from its kind (`SQLDatabase` → `sqlDatabase`), which only
  works for the only object of its kind, and **blocks a plan with two
  objects of one kind without distinct ids**. No output reads another by
  name, since names follow team conventions;
- **every object the catalog renders carries an explicit `hfl.dev/id`**,
  distinct across the whole render (stricter than Bundt needs, so no chart
  leans on the default). Objects made in a loop put the loop's key in the
  id: `subnet:<region>/<name>`, `route:<key>`, `iam-additive-<key>`,
  `grant-<kind>|<key>`. `task test` renders every case and fails on an
  object without an id or two objects with one (`catalogtool ids`);
- **outputs are bare CEL**, as every expression field is: `${...}` marks an
  expression inside a text value (a component's inputs), never an output.
  `catalogtool check` refuses an output wrapped in `${...}` ("outputs are
  bare CEL; remove ${ }");
- the component's values, the chart's defaults under the component's
  inputs, are bound as `inputs`;
- the CEL environment is the standard library plus `strings`, `lists` and
  two-variable comprehensions (`transformMapEntry`), which map outputs
  such as net-vpc's `subnet_ids` need.

**Outputs are selective, as Terraform's are** (decision 2). A Package
outputs fabric's declared outputs, for what the chart ports, and nothing
more; it never outputs a whole object, and an output is never added
because an object has the field. What another component's input takes is
an ID, a self link, an email, a URL. Where fabric's declared output is a
map of whole objects, the chart outputs the one field consumers take, and
says so (net-vpc's `subnets_proxy_only`, `subnets_psc` and
`subnets_private_nat` are self links). Outputs that are whole Terraform
objects (`gcs.bucket`, `iam-service-account.service_account`,
`net-vpc.network` and `subnets`) are not outputs.

| fabric output | Package output |
| --- | --- |
| `iam-service-account.email` | `resources.service_account.status.email` |
| `gcs.url` | `inputs.bucket_create ? resources.bucket.status.url : 'gs://' + <bucket name from inputs>` |
| `gcs.name`, `project.project_id`, `net-vpc.name` | computed from `inputs`, as fabric computes them |
| `net-vpc.subnet_ids` | `resources.transformMapEntry(k, v, v.kind == 'ComputeSubnetwork' && !has(v.spec.purpose), {k.substring(7): 'projects/' + … + v.spec.resourceID})` |
| `project.number` | `resources.project.status.number` |

Differences from Terraform:

- Fabric computes some outputs from inputs, so dependents need not wait
  (`email` is known before the account exists). Binding `inputs` gives the
  same for the outputs that are plain functions of inputs (a bucket's name,
  a project's ID); the rest are read from live objects, so a dependent
  waits until the producer is ready, which Bundt does anyway ("Dependents
  wait until ready", drafts/delivery).
- An output of an object the chart did not make (`bucket_create: false`,
  `vpc_reuse`) has no value unless inputs give it.
- A few outputs have no source: `net-vpc.network_id` and
  `net-vpc.internal_ipv6_range` (ComputeNetwork does not report them; field
  gaps).

## Chart authoring checklist

Every new chart, in the order of `docs/design.md`'s sections:

1. Values: every module variable with its name, type and default; the
   additions (`names`, `namePrefix`, `labels`, `tags`, and `allow_alpha`,
   `deletion_policy` where they apply) in `values.yaml` and
   `values.schema.json`.
2. **Names.** Every cloud name the chart gives a singular resource is built
   with `kcc.resourceName` under a `names` key (listed once with
   `kcc.names`), an item's own name with `kcc.cloudName`, a name derived
   from one that already is with `kcc.fit`; each with the cloud's length
   limit and `"letter"` where it must start with one. The Package's
   `name`/`id` outputs computed from inputs use `names.<key>` when it is
   set, else the derived name with the `namePrefix`. `tests/names.values.yaml`
   sets every `names` key, `labels` and `tags`.
   `tests/name-prefix.yaml` lists the kinds that have no name that can
   collide, each with the reason (and, for a chart that gives no cloud
   name at all, `noCloudNames` with the reason, as org-policy-v2's; and,
   for a kind whose `resourceID` the cloud assigns, `nameFields` naming
   the spec field that holds its given name, as
   hierarchical-firewall-policy's `shortName`; and, for a kind whose
   cloud name cannot hold a hyphen, `compactNames` with the reason, so the
   prefix is checked at the start of the name without one, as an Azure
   storage account's);
   `tests/name-prefix-limit.fail.yaml` and
   `name-prefix-pattern.fail.yaml` show the refusals. `task test` fails a
   chart without them, and any rendered object whose cloud name lacks the
   prefix (`catalogtool nameprefix`).
3. Refusals: every variable the chart cannot carry stays in the values and
   is refused with `kcc.unsupported`, and is listed under `refused` in
   `upstream.yaml` (`task coverage-verify`).
4. `upstream.yaml` and the `Chart.yaml` annotations name the module and the
   release (`task upstream-check`).
5. Render cases with golden files, refusal cases, a fake-cloud case.

## Submodules and factories

**Repeated sub-resources** (`for_each` over subnets, routes, bindings) are
`range` over the same maps and lists, keyed as fabric keys them
(`<region>/<name>`), so keys and outputs line up.

**A module's factory** reads YAML files from a folder named in
`factories_config` (net-vpc's subnets, project's org policies, firewall
rules). A chart cannot read the caller's files: Bundt renders from inputs
alone. The files become data under `factories_data`, one entry per file,
each exactly the file's content:

```yaml
factories_data:
  subnets:
    factory-subnet:            # was subnets/factory-subnet.yaml
      region: europe-west4
      ip_cidr_range: 10.128.0.0/24
```

The chart applies fabric's factory defaults (a subnet's name defaults to
its file name, private Google access to true). net-vpc does this in the
pilot. A converter turns the folder into this map; teams keep their files
and their format.

**Composite factories**, `project-factory` and `net-vpc-factory`, create
whole hierarchies (folders, then projects, each with service accounts,
buckets, budgets) from a tree of YAML files. They are not one chart. A
Bundt Template has no loops (templates.md A11: generating structure is a
Package's job), and one chart creating fifty projects is one component,
one plan line and one blast radius. A generator that reads the factory's
YAML tree and writes Bundt documents, one Instance per project, is
accepted in principle, after a look at what it produces:
"Factories, worked" below is a real factory file, the documents the
generator writes from it, and how an edit becomes a plan. The generator
is built (2026-11-15, RECPF): `catalogtool factory`, `tools/factory`.
It covers `project-factory`; `net-vpc-factory` is next (the example works
only the project factory).

**Not Packages**: `cloud-config-container` (cloud-init text for VMs, a
helper not a resource) and `projects-data-source` (a read). The
`__experimental_deprecated` modules are left out.

## Factories, worked

**Confirmed** (2026-11-16, FACTGEN, the builder: "as recommended"; the
words are in "Decisions", 4): one Instance per project; the inline Stack
shape (`spec.components`, a list of `package` and `inputs`; the Instance's
`spec.stack` with no version); the folders as their own Instance, whose
IDs projects take as literals until Bundt binds outputs across Instances;
and the `gcp-factory` Team owning every generated Stack, so a Team-scoped
plan deletes what left the tree. The corrections that follow fabric are
accepted too (the end of this section): the prefix on the project ID,
fabric's bucket names, and `keep` only when `deletion_policy` is
`ABANDON`.

**Input.** A real fabric project factory file: `data/projects/dev-ta-app0-be.yaml`
from `modules/project-factory/README.md` at v60.0.0 (`f706bc3b`), with
lines removed and none changed, and the factory's `defaults` and `context`
beside it (the factory's own variables, here with one value each):

```yaml
# data/projects/dev-ta-app0-be.yaml (fabric's example, lines removed)
billing_account: 012345-67890A-BCDEF0
labels:
 app: app-0
 team: team-a
parent: $folder_ids:team-a/app-0
iam_by_principals:
  $iam_principals:service_accounts/dev-ta-app0-be/app-0-be:
    - roles/storage.objectViewer
service_accounts:
  app-0-be:
    display_name: "Backend instances."
    # assign roles on this project projects
    iam_self_roles:
      - roles/logging.logWriter
      - roles/monitoring.metricWriter
    # assign roles on this service account
    iam:
      roles/iam.serviceAccountUser:
        - $iam_principals:service_accounts/_self_/app-0-fe
  app-0-fe:
    display_name: "Frontend instances."
    iam_self_roles:
      - roles/logging.logWriter
      - roles/monitoring.metricWriter
buckets:
  app-0-bucket-a:
    location: europe-west8
    iam:
      roles/storage.objectViewer:
        - $iam_principals:service_agents/_self_/compute
  app-0-bucket-b:
    location: europe-west8
    logging_config:
      log_bucket: $storage_buckets:log-bucket
      log_object_prefix: log-prefix
services:
  - compute.googleapis.com
  - container.googleapis.com
  - storage.googleapis.com
```

```yaml
# factory.yaml: the factory's other inputs (the generator's config, one file)
defaults:
  prefix: hfl                        # fabric: project and bucket names start with it
  deletion_policy: ABANDON           # Bundt: cloudResources keep on the project and its buckets
context:                             # fabric's `context` variable, as is
  folder_ids: {default: organizations/1234567890}
  storage_buckets: {log-bucket: hfl-central-logs}
folders: data/folders                # data/folders/team-a/app-0/.config.yaml makes the folder
projects: data/projects
```

**The generator** reads the tree and writes documents. What each element
becomes:

| fabric factory element | Bundt |
| --- | --- |
| a `projects/<file>.yaml` | a Stack `<file>` of the platform team and one Instance of it, in the platform Environment; the Stack lists its components inline (the escape hatch, drafts/agreed), since a Template cannot loop over a file's service accounts and buckets |
| the file's project keys (`parent`, `billing_account`, `labels`, `services`, `iam*`, `org_policies`, `contacts`, ...) | the inputs of the component `project` (`gcp-project`) |
| `service_accounts.<n>` | a component `sa-<n>` (`gcp-iam-service-account`); `iam_self_roles` becomes `iam_project_roles` on the project's ID |
| `buckets.<n>` | a component `bucket-<n>` (`gcp-gcs`), with the factory's `prefix` and fabric's name, `<project name>-<n>` |
| `$iam_principals:service_accounts/<this project>/<sa>`, `.../_self_/<sa>` | `"${components.sa-<sa>.outputs.iam_email}"`: an expression on a component of the same Instance, which also orders them |
| `$iam_principals:service_agents/_self_/<agent>` | `"serviceAccount:service-${components.project.outputs.number}@<agent domain>"`, the domain from fabric's `service-agents.yaml` |
| `$folder_ids:`, `$project_ids:` of something this factory makes | a literal written by the generator, read from the Instance that made it (the folders go first, in their own Instance); Bundt expressions cannot read another Instance's outputs |
| any other `$context:` lookup | the literal from the factory's `context` |
| a project's `iam*` entry whose principal is one of its own service accounts | moved to that account's `iam_project_roles`: the account's component needs the project's ID, so the project's component cannot also need the account's email, a cycle Bundt blocks |
| `iam_by_principals` (a map keyed by principal) with another principal that is an expression | rewritten as `iam_bindings_additive` entries with the principal as a value: a map's keys are never evaluated (templates.md A23), so a key cannot hold `${...}` |
| a project's `deletion_policy` and the factory's defaults for it | `cloudResources: keep` on the Instance's `project` and bucket components (instances.md R36), else Bundt's default, delete |
| the file's path and Git commit | the annotation `hfl.dev/factory` on the Stack and the Instance |

**Output**: for that one file, two documents (the generator's golden
file, `tools/factory/testdata/worked/out/dev-ta-app0-be.yaml`; the
folders' are `folders.yaml` beside it). The Stack:

```yaml
apiVersion: hfl.dev/v1
kind: Stack
metadata:
  name: dev-ta-app0-be
  scope: gcp-factory
  annotations:
    hfl.dev/factory: "data/projects/dev-ta-app0-be.yaml@4f2a9c1"
spec:
  components:
    - name: project
      package:
        name: gcp-project
        version: "0.10.0"
      inputs:
        name: dev-ta-app0-be
        prefix: hfl
        parent: folders/3456789012
        billing_account: 012345-67890A-BCDEF0
        labels:
          app: app-0
          team: team-a
        services:
          - compute.googleapis.com
          - container.googleapis.com
          - storage.googleapis.com
    - name: sa-app-0-be
      package:
        name: gcp-iam-service-account
        version: "0.4.0"
      inputs:
        project_id: "${components.project.outputs.project_id}"
        name: app-0-be
        display_name: Backend instances.
        iam_project_roles:
          hfl-dev-ta-app0-be:
            - roles/logging.logWriter
            - roles/monitoring.metricWriter
            - roles/storage.objectViewer
        iam:
          roles/iam.serviceAccountUser:
            - "${components.sa-app-0-fe.outputs.iam_email}"
    - name: sa-app-0-fe
      package:
        name: gcp-iam-service-account
        version: "0.4.0"
      inputs:
        project_id: "${components.project.outputs.project_id}"
        name: app-0-fe
        display_name: Frontend instances.
        iam_project_roles:
          hfl-dev-ta-app0-be:
            - roles/logging.logWriter
            - roles/monitoring.metricWriter
    - name: bucket-app-0-bucket-a
      package:
        name: gcp-gcs
        version: "0.4.0"
      inputs:
        project_id: "${components.project.outputs.project_id}"
        prefix: hfl
        name: dev-ta-app0-be-app-0-bucket-a
        location: europe-west8
        iam:
          roles/storage.objectViewer:
            - "serviceAccount:service-${components.project.outputs.number}@compute-system.iam.gserviceaccount.com"
    - name: bucket-app-0-bucket-b
      package:
        name: gcp-gcs
        version: "0.4.0"
      inputs:
        project_id: "${components.project.outputs.project_id}"
        prefix: hfl
        name: dev-ta-app0-be-app-0-bucket-b
        location: europe-west8
        logging_config:
          log_bucket: hfl-central-logs
          log_object_prefix: log-prefix
```

and the Instance:

```yaml
apiVersion: hfl.dev/v1
kind: Instance
metadata:
  name: dev-ta-app0-be
  scope: gcp-factory/gcp-org
  annotations:
    hfl.dev/factory: "data/projects/dev-ta-app0-be.yaml@4f2a9c1"
spec:
  stack: dev-ta-app0-be
  components:
    project:
      cloudResources: keep
    bucket-app-0-bucket-a:
      cloudResources: keep
    bucket-app-0-bucket-b:
      cloudResources: keep
```

That file makes a project, two service accounts and two buckets: five live
components, `dev-ta-app0-be-project`, `-sa-app-0-be`, `-sa-app-0-fe`,
`-bucket-app-0-bucket-a` and `-bucket-b`. Bundt orders them by the
expressions: `project` first, then (ready) the others, the service accounts
and buckets side by side except `sa-app-0-be` after `sa-app-0-fe`.

**How an edit becomes a plan.** The factory repository holds the tree.
CI runs the generator on every change to it and submits **one plan scoped
to the platform team's factory Team** (plans.md R28: a plan with a scope
deletes what the scope holds and the plan does not), so a file that
disappears is deleted. That needs a Team of its own, `gcp-factory`, which
holds nothing a person made by hand. Reviewers read the plan beside the
pull request; approving it applies it.

1. **Add `run.googleapis.com` to `services`.** The generator rewrites one
   Stack; the plan has one change, an `update` of `dev-ta-app0-be-project`
   (`inputs.services` gains an entry), whose rendered diff shows one new
   `Service` object, and a `no change` for every other live component of
   every project. Nothing else moves.
2. **Remove `app-0-bucket-b`.** The Stack no longer lists it: one `delete`
   of `dev-ta-app0-be-bucket-app-0-bucket-b`. With `cloudResources: keep`
   on it, the object leaves Bundt and the bucket stays in Google Cloud
   (Terraform's equivalent is `terraform state rm`). Without `keep` the
   bucket is deleted, and a bucket with objects makes the delete fail
   rather than lose them (`force_destroy` is false).
3. **Rename the service account `app-0-fe` to `app-0-front`.** Components
   are named for their keys, so the plan shows a `delete` and a `create`:
   the account is replaced and every binding naming the old one is gone
   until the new one is ready. This is Terraform's behaviour without a
   `moved` block; the generator cannot tell a rename from a delete and an
   add, and the plan says what it will do.
4. **Delete the file.** The Stack and Instance are absent: `delete` of the
   Instance and its five live components. The project and the buckets
   stay (`keep`); the service accounts go.
5. **A new project file** is a `create` of one Stack and one Instance and
   five components, ordered as above.
6. **Move a project to another folder** (`parent`): one `update` of
   `project`, whose diff is the `Project`'s `folderRef`; Config Connector
   moves the project.

What this shows and what it does not:

- It needs from Bundt: an inline Stack (L2, the escape hatch), outputs
  readable as `${components.<name>.outputs.<o>}` inside an Instance (the
  spec has them), `cloudResources: keep` per component (the spec has it),
  and a Team-scoped plan (the spec has it).
- The three findings of the example are accepted: a project's
  grant to its own service account moves to the account's side (the cycle
  otherwise); a principal that is an expression cannot be a map key, so
  those entries become additive bindings; and folder IDs are literal
  values for now.
- **Cross-Instance references are a known gap, with the fix planned in
  Bundt**: contracts, exports and bindings (L3 or
  sooner, `asks/parked.md` and `drafts/capabilities`, "Central services").
  When an Instance can export an output and another bind to it, the
  folders Instance exports `team-a/app-0`'s ID and the project reads it;
  the generator's literal folder IDs, and its two-pass order, go away.
- It needed a decision from the builder: whether one Instance per project is
  the unit (a project is what a team asks for, reviews and deletes), and
  whether the folders may be an Instance of their own, whose outputs the
  generator copies into projects as literals until then. Both confirmed
  (2026-11-16, FACTGEN).
- The generator itself is small: a YAML reader, the table above, and a
  document writer. fabric's context lookups are its only hard part, and
  they are a table.
- Gaps it meets in the pilot charts: none for this file. A file using
  `shared_vpc_service_config.service_agent_iam`, `pam_entitlements`, a
  `kms` block or `tags` meets a refusal naming the gap, as a module block
  would.

**Built** (2026-11-15, RECPF): `catalogtool factory` (`task factory`,
`tools/factory/README.md`) writes the documents above from the tree, and
the example is its golden test (`tools/factory/testdata/worked`, in `task
tools-test`). Building it corrected the example where it differed from
fabric or from its own table, so a team moving off fabric keeps its names
(the corrections confirmed 2026-11-16, FACTGEN):

- fabric's `prefix` names the project too (`projects-defaults.tf`), so
  the project component takes `prefix: hfl`, its ID is
  `hfl-dev-ta-app0-be`, and the accounts' `iam_project_roles` are on that
  ID (the example had the bare name);
- fabric names a bucket `<project name>-<key>` (`projects-buckets.tf`),
  so `dev-ta-app0-be-app-0-bucket-a` with the prefix (the example had the
  key alone);
- the example kept the project and buckets without a `deletion_policy`,
  against its own table: the config now sets `deletion_policy: ABANDON` in
  `defaults`, which is what `keep` stands for;
- the Stacks are the `gcp-factory` Team's and the Instances are in its
  Environment `gcp-org` (the example said `platform`), since "How an edit
  becomes a plan" scopes the plan to that Team; both are flags;
- the example's `0.1.0` versions are the charts' current ones.

The generator reads the folders too (`folders.yaml`, a Stack and Instance
`folders`, nested folders by expression) and takes their IDs for the
projects from a file of the folders Instance's outputs (`-folder-ids`),
with `-folders-only` as the first pass. It refuses by name what the
composed charts refuse, the modules it does not map yet (`kms`,
`pubsub_topics`, `datasets`, `log_buckets`, budgets, `automation`, project
templates, a project's `factories_config`, the DNS threat detector) and
whatever would make a cycle; one refusal writes nothing.
`net-vpc-factory` is next: the same approach, its files becoming `net-vpc`
and `net-vpc-firewall` components, not worked here yet.

## IAM

| fabric variable | Config Connector | Semantics |
| --- | --- | --- |
| `iam` `{ROLE: [MEMBERS]}`, `iam_by_principals` `{PRINCIPAL: [ROLES]}` (merged, as fabric merges them) | one `IAMPartialPolicy` per resource, a binding per role | fabric: authoritative per role, members added out of band are removed. Here: the listed members are kept; others are left alone; deleting the component removes only the listed members |
| `iam_bindings` `{KEY: {role, members, condition}}` | one `IAMBinding` each (config-connector-extensions, `iam.gcp.hfl.dev/v1beta1`); on a resource `IAMBinding` does not take (a subnet), bindings of the `IAMPartialPolicy` | with `IAMBinding`, exact, as fabric's: the role's (and condition's) members on the resource are the listed ones, others are removed |
| `iam_bindings_additive` `{KEY: {member, role, condition}}`, `iam_by_principals_additive` | one `IAMPolicyMember` each | the same: additive |
| roles granted *to* a service account elsewhere (`iam_project_roles`, `iam_storage_bindings`, ...) | one `IAMPolicyMember` each, `memberFrom.serviceAccountRef` naming the chart's account | the same; the member is resolved by Config Connector, no email crosses the plan |
| a log sink's writer identity granted on its destination (`.*_sinks_binding`) | `IAMPolicyMember` `memberFrom.logSinkRef` for Config Connector's sink (`project` chart); config-connector-extensions' `IAMMember` `memberFrom.logSinkRef` for its own (`folder`, `organization`; decision 16) | additive |
| IAM on a resource IAMPolicyMember cannot reference (regional secrets, managed folders, log views, 32 types) | none | a gap (inventory, gap 2) |

- **Never `IAMPolicy`.** It owns the whole policy: on a project it would
  remove every grant made elsewhere (Bundt's fixed L2 check refuses it on
  a project), on a bucket the legacy owner and reader bindings. It also
  must not be mixed with the other two kinds on one resource.
- **The authoritative gap.** `IAMPartialPolicy` is the closest kind, and
  differs in one way that matters for security: a member someone adds by
  hand to a role the chart manages stays. Gap 1 is closed by `IAMBinding`
  in config-connector-extensions (one role, with its condition, on one
  resource, its members exactly; first built as `IAMRoleBinding`), which
  makes fabric's `iam_bindings` exact. Non-authoritative IAM is
  preferred, so the default stays additive (`IAMPolicyMember`),
  `iam` and `iam_by_principals` stay `IAMPartialPolicy` (an `IAMMember` is
  additive, an `IAMBinding` is per role), and `IAMBinding` serves
  `iam_bindings` only, from charts 0.4.0 (K5, 2026-11-10).
- **`IAMBinding` is the default for `iam_bindings`.** The kind is
  `v1beta1` (config-connector-extensions' decision 24, K12),
  so decision 3 puts it on by default, with no `allow_alpha`. Each entry is
  one `IAMBinding`; the role leaves the `IAMPartialPolicy`, which Bundt
  updates in the same apply. A values file that set `iam_bindings` now
  renders different objects, and members added out of band to those roles
  are removed; by the semver rule below that is a major version, and
  0.4.0 carries it (K12; the charts are before 1.0 and none has
  been released). `IAMBinding` takes 12 resource kinds (Project, Folder,
  Organization, IAMServiceAccount, StorageBucket, SecretManagerSecret,
  ArtifactRegistryRepository, RunService, PubSubTopic, PubSubSubscription,
  KMSKeyRing, KMSCryptoKey); on any other (net-vpc's subnets) the bindings
  stay in the `IAMPartialPolicy`. The fake-cloud pin (`CCE_COMMIT`) has
  the kind since 2026-11-12, so a fake-cloud case can apply it. A chart
  README says which kind it uses.
- **Principals from other components** come through Bundt:
  `members: ["serviceAccount:${components.runtime.outputs.email}"]`, or
  the `iam_email` output through `valueFrom`. fabric's `$iam_principals:`
  context lookups become these expressions.
- **Conditions** are supported on both kinds and carried as fabric writes
  them.

## References between resources

| Where | How | Why |
| --- | --- | --- |
| inside a chart | Config Connector references by name: `networkRef: {name: <component>}`, `memberFrom.serviceAccountRef` | Config Connector resolves them at runtime and waits for the referenced object; nothing crosses the plan |
| between charts (components) | Bundt `valueFrom` / `${components.<c>.outputs.<o>}` into an input, which the chart renders as `xRef: {external: "<id or self link>"}` | the output is the producer's public contract, not its object names; Bundt sees the edge and orders the components (dependency graph); it works across namespaces and Targets |
| to something outside Bundt | the input takes fabric's form (ID, self link, email) and renders `external` | as Terraform did |

A chart never refers to another component's Kubernetes object by name:
that would tie it to the other chart's internals (a rename in a minor
version breaks it), keep both in one namespace, and hide the dependency
from Bundt's graph. The outputs each chart exposes are therefore the
forms other charts' inputs take: IDs, self links, emails.

Example: a Template `landing-zone-project` with `project`
(`gcp-project`), `vpc` (`gcp-net-vpc`, `project_id: {valueFrom:
{component: project, output: project_id}}`) and `logs` (`gcp-gcs`, the
same). Bundt applies `project` first, waits until it is ready, then the
other two side by side.

## Deletion

Bundt's rule (asks/L2-answers.md Q1): deleting an Instance deletes its
cloud resources, and keeping them is the opt-in. Config Connector's
default is the same.

- Every chart takes `deletion_policy` (fabric's variable where the module
  has one, added where it does not): `DELETE` (default) renders nothing;
  `ABANDON` annotates the chart's cloud resources
  `cnrm.cloud.google.com/deletion-policy: abandon`. As in fabric, it
  applies to the resources, not to IAM grants on them, which are removed.
- `PREVENT` (fabric, Terraform 6) has no Config Connector equivalent and
  is refused. Its uses: a project lien (`lien_reason`, ported), a
  resource's own deletion protection where the API has one (Cloud SQL's
  `deletion_protection`, a value in those charts), and, for the rest, an
  L3 Bundt Policy that blocks a plan deleting a kind or a labelled object.
- The cloud's own guards stay: a bucket with objects is not deleted
  unless `force_destroy` (the `force-destroy` annotation); KMS keys are
  never destroyed, only their versions; services stay enabled on delete
  (`disable_on_destroy: false`, fabric's default, as an annotation).
- The annotation itself is rendered by the provider-neutral library
  `lib/hfl-common` (`hfl-common.deletionPolicy.annotations`), which every
  chart carries: `kcc.metadata`, `ack.metadata` and `aso.metadata` hand it
  the chart's `deletion_policy` as the chart-wide policy, so the renders
  are unchanged. The library also reads a per-resource override,
  `deletionPolicies.<hfl.dev/id>`, and Bundt's render-time overlay,
  `global.bundt.deletionPolicy: abandon`, which beat the chart-wide policy
  (`lib/hfl-common/README.md`); a catalog chart's closed values schema
  accepts them from its next minor release.
- Bundt prunes a deleted component's objects together. The fake-cloud run
  deletes every object of a chart at once, IAM with the resource it is
  on, and checks all are gone ("Pilot").

## Organization, folders and Config Connector's scope

Config Connector objects live in namespaces, and in namespaced mode each
namespace's controller acts as one Google service account
(`ConfigConnectorContext`). That account's roles bound what a component
in the namespace can do, and the target of each object comes from the
`project-id`, `folder-id` or `organization-id` annotation (on the object,
else the namespace).

- **Team namespaces** get a project-scoped account: their Environments
  name a project (`spec.cloud.gcp.project`), Bundt's kcc `namespaceSetup`
  binds the account. Project-level charts (gcs, net-vpc in a team's own
  project, iam-service-account) run there.
- **Organization and folder charts** (organization, folder,
  billing-account, vpc-sc, org-level logging, project creation) need
  organization or folder roles. They run only in a platform namespace
  whose account has them, in an Environment the platform team owns.
- Bundt can enforce this with capabilities (drafts/capabilities): the
  Package `requires` `hfl.dev/gcp-scope: organization`, and only the
  platform Environment's Target provides it; a plan placing it elsewhere
  is blocked. At L3 a Policy can make the same rule per team.
- **A new project** made in the platform namespace is then a team's
  Environment: the project chart outputs its ID, and a follow-up plan
  creates the Environment naming it, the way a cluster Package yields a
  Target (drafts/agreed, "Self-service clusters").
- Cross-project objects are allowed when the account may: net-vpc's Shared
  VPC service attachment acts on the host project, so the host's charts
  run where the account has the host project.

## kro or Helm

Whether kro is needed or wanted is open, and worth considering.
kro (kubernetes-sigs/kro, v0.9.4, pre-1.0, `v1alpha1` API) turns a
ResourceGraphDefinition into a new CRD; its controller expands each
instance of that CRD into resources at runtime, wiring them with CEL
(`${bucket.status.url}`), with `readyWhen`, `includeWhen`, `forEach`
collections, and a status projected onto the instance.

What kro offers, measured against what Bundt already does:

| kro strength | In Bundt with Helm |
| --- | --- |
| **Runtime CEL wiring between resources** of one graph | Config Connector references already wire resources at runtime inside a chart (`networkRef`, `memberFrom`), and Bundt's `${components...}` wires between components after apply. What remains: a *string* field that needs another object's live value with no reference field. The pilot found three: a service account's tag binding (its unique ID), grants to a new project's service agents (its number), a bucket key from a KMS key handle |
| **Status aggregated into one object** | A Package's outputs are CEL over the live objects, kept in the Instance's status (packages.md R8) |
| **Readiness of the whole** (`readyWhen`) | Bundt reads each object's `Ready`; dependents wait until ready |
| **A cluster API** (`kubectl get landingzones`) | Not needed: Bundt is the API |
| **Continuous re-derivation** when a live value changes | Deliberately absent: what is approved is what the cluster gets |

What Helm keeps that kro would cost:

1. **The plan shows every object.** Bundt renders a Helm chart at plan
   time; the approver, and Policies at L3, see each Config Connector
   object and its diff. A kro Package's plan holds the RGD and an
   instance; the objects are made later, in the cluster, from values
   nobody approved as objects. For cloud resources, where a changed field
   can replace a database, that is the review that matters.
2. **No controller and no CRD per Package.** kro is one more provider on
   every Target. Each RGD creates a cluster-scoped CRD, so every Package
   version is a CRD change under Bundt's one-owner rule
   (drafts/delivery D5): two teams on one cluster cannot run two versions
   of a Package unless each version is its own kind.
3. **Offline tests.** `helm template` plus kubeconform checks every
   render against Config Connector's schemas with no cluster; kro's
   expansion needs its controller.
4. **Porting effort.** Fabric modules are full of merges, defaults,
   lookups and `dynamic` blocks. Go templates with Sprig take them almost
   line by line (the pilot); kro's CEL has no equivalent of many Sprig
   functions, and optional fields inside a resource need CEL's optional
   syntax throughout.
5. **Ubiquity.** Helm is what teams and Bundt (hooks, CRDs, L2.2)
   already use; kro is pre-1.0.

**Verdict.** Helm is the default engine for the whole catalog. Use kro for
a Package only when all three hold: (a) a field must take another
object's live value, (b) no Config Connector reference can carry it, and
(c) splitting the Package into two components wired by `valueFrom` would
leave the user with something worse than one Package. None of the 91
modules meets all three today: each runtime value found can be a
reference field (gap 8, proposed for config-connector-extensions, which
fixes Helm, kro and plain Config Connector users at once) or a split
component. Revisit at L2.4, when Bundt's kro engine arrives, with a
concrete Package that meets the test.

## Versioning and the OCI layout

- **One chart per module**, pushed with `helm push` to
  `<registry>/catalog/gcp/<module>` (the chart's name is the module's);
  the Package `gcp-<module>` names it by digest
  (`spec.source: {oci, digest}`, packages.md R11), with
  `spec.version` equal to the chart's version. The prefix keeps Google
  Cloud's `kms` apart from AWS's.
- **Shared Helm library (BND-52).** Catalog charts pin `hfl-common` by
  exact version in `Chart.yaml` and `Chart.lock`. The closed values
  schemas allow Helm's `hfl-common` dependency key so Helm can propagate
  `global`. Run `task tools`, then
  `bin/catalogtool chart-deps charts/<cloud>/<chart>` before rendering a
  source checkout or running `helm package`. The command builds local
  subcharts before bundling them into their wrapper. The packaged chart
  includes the library and renders offline.
- **Deletion policy during a cutover.** Catalog charts keep their existing
  default of deleting cloud resources. Composed charts write explicit
  `abandon` entries for each stateful resource. The Bundt planner uses the
  ephemeral `global.bundt.deletionPolicy: abandon` values layer for charts
  that support the hfl-common contract. It uses provider-specific
  post-render annotations for other charts.
- **Semver, the chart's own**, not fabric's:
  - major: a values file that worked no longer renders the same objects
    (a value renamed, removed or retyped), a cloud resource would be
    replaced (its `resourceID` or an immutable field changes), or a
    Kubernetes object is renamed (Bundt prunes the old name: with
    `DELETE`, the cloud resource goes);
  - minor: new values (a gap closed), new outputs, new optional objects;
  - patch: fixes that change no object a released version renders.
- **Tracking fabric**: `appVersion: fabric-vX.Y.Z` and the source
  annotations name the port's origin; `UPSTREAM.md` holds the pins. A new
  fabric release is diffed per module (`git diff old..new --
  modules/<m>`) and ported change by change; a release that touches no
  ported module needs no chart release. Fabric releases every two to six
  weeks, a major version each time it breaks an interface (v56 to v60 in
  2026-05 to 2026-11); a
  scheduled job could open the diff as a task.
- **Tracking Config Connector**: `hfl.dev/config-connector` names the
  release the chart is validated against. The Package should `require`
  Config Connector at that version or later (capabilities: the outpost
  reports installed API groups and versions), and Bundt's provider
  compatibility check (drafts/agreed) runs the render against the
  Target's CRD schemas, as `hack/test.sh` does against v1.160.0's.
- Templates (a landing zone, a project baseline) pin Package versions, as
  every Template does. **A Template version is only rows Bundt records**
  (2026-11-10, K7): the Template document at that version and
  the Package versions it pins. It is not an OCI artifact: nothing is
  pushed for a Template, and there is no parent artifact that refers to
  its charts. Charts are the catalog's only OCI artifacts.

```mermaid
flowchart LR
  OCI["Public OCI library"] -->|Pinned hfl-common| Builder["Catalog chart build"]
  Sources["Catalog chart source"] --> Builder
  Builder --> Archive["Chart archive with hfl-common"]
  Archive --> Renderer["Bundt's offline renderer"]
```

Catalog builds bundle the library before releasing a chart.

**Network libraries (HFL-1921).** `net-vpc` (network and subnets),
`net-cloudnat` and `net-vpc-firewall` render through library charts in
`lib/` that `gcp-network` depends on too. Helm passes a parent's values to a
dependency as written, so a parent can't work them out; it can work them out
and call a library's template. The libraries are one for each chart, so a
change to one bumps only the charts that use it. They are `file://`
dependencies, bundled when a chart is packaged. A library reads values its
caller gives: it has no `values.yaml`.

## From Terraform

What a team does to move a fabric module to a Bundt component:

1. Convert the module block's arguments to the component's inputs
   (HCL to YAML; same names). Replace `$context:` lookups and references
   to other modules' outputs with `${...}` expressions or `valueFrom`.
2. Plan. Refusals name anything that does not carry over.
3. Adopt instead of recreate: Config Connector acquires an existing
   resource whose `resourceID` matches, so the chart, given the same
   names, takes over the bucket or network in place. Set
   `deletion_policy: ABANDON` for the first apply, then
   `terraform state rm` the module, then remove `ABANDON`.
4. Check the plan's diff is empty of changes to cloud fields; the defaults
   are fabric's for this reason.

Authoritative IAM is the one place behaviour changes (members added by
hand are no longer removed), until gap 1 is closed.

## Testing

Three layers. Only the first runs on a laptop. The entry points are
tasks (`task --list`).

1. **Render**, `task test`, every change: chart dependencies are pulled
   at their locked versions and provider helper copies match; `helm lint`; the Package document matches the chart and
   every output is bare CEL that compiles; each test case renders to its
   golden file, and every object in it has an `hfl.dev/id` no other object
   shares (`catalogtool ids`); every render validates with `kubeconform -strict` against JSON
   schemas made from Config Connector v1.160.0's CRDs, every object closed
   (`additionalProperties: false`), so a misspelt or missing field fails;
   each `*.fail.yaml` is refused with its expected message.
2. **Fake cloud**, `task test-mock` (`hack/mock-apply.sh`), on an offload
   VM: the config-connector-extensions fake cloud (a kind cluster with
   Config Connector's CRDs; Config Connector's own manager on the host,
   every Google API answered by mockgcp). Each chart's `mock.values.yaml`
   is applied server-side; every object must become Ready; the Package's
   outputs are evaluated against the live objects and the values; every
   object is deleted at once and must be gone. Limits: mockgcp's coverage
   (no liens, no Shared VPC, no subnet IAM), no Config Connector webhooks
   (so the project annotation is explicit), no deletion defender (the
   script does its part), and Config Connector at
   config-connector-extensions' pin (ahead of v1.160.0). Alpha features
   are not in the fake-cloud cases.
   The AWS charts have the same layer, `task test-mock-aws`
   (`hack/mock-apply-aws.sh`): ACK's pinned controllers and ack-extensions
   on kind against AWS Emulator, then moto for a chart that fails there
   (`docs/aws.md`, "Charts").
3. **Live**, `task test-live` (`hack/live-apply.sh`), pilot only, after the
   fake cloud passes: an offload VM acting as
   `$GCP_LIVE_SA` (no keys;
   approved 2026-11-09). The rules, enforced by the
   script: project `$GCP_PROJECT` only, and every `gcloud` call passes
   `--project`; tiny resources (a service account, a bucket, a network with
   one /28 subnet and a route; no VMs, no databases, nothing billed while
   idle); every name starts with a run ID (`cat-<month day hour
   minute>-<4 hex>`) and every object that takes labels carries
   `catalog-run`; the test deletes what it makes and then checks Google
   Cloud no longer has it; a sweeper runs before and after (this run's
   resources, then any `cat-` leftover more than two hours old); at the end
   it lists what is left in the project, and the VM deletes itself. The
   `project` chart's live run waits for a test folder that does not exist
   yet, and for the provisioner below.

### The test provisioner

Some charts cannot be tested with tiny resources in one fixed project:
`project`, `folder`, `organization`, `billing-account`, `vpc-sc`, Shared
VPC attachment, anything with an organization policy or a service agent.
They need a real folder, projects with billing, policies at folder scope,
identities. The pattern is approved (2026-11-09): an outer provisioner
that creates and manages everything a given test needs is acceptable, and
a privileged principal for it can be created.

An **outer provisioner** creates everything one test needs, owns it for the
test, and tears it down. The chart under test never creates its own
surroundings, and never runs with the privilege needed to.

- **Two principals.** The provisioner runs as a privileged principal,
  `catalog-provisioner`, whose roles are confined to the test folder
  (folder admin, project creator, billing user on the test billing
  account, org-policy admin at folder scope), never organization-level
  IAM. The chart runs as the low-privilege `catalog-live-tests`, which the
  provisioner grants roles on what it created, and only that. Neither
  principal exists beyond what is already made: the builder creates the
  provisioner's principal when the test folder exists, and nothing here
  creates a principal or touches organization IAM.
- **A test declares its needs** in `tests/live.needs.yaml`, a description,
  not a script:

  ```yaml
  # charts/gcp/project/tests/live.needs.yaml
  needs:
    folder: {}                              # a folder made for this run under the test folder
    projects:
      host: {services: [compute.googleapis.com]}
      service: {}                           # created with the test billing account, under the run's folder
    org_policies:
      folder: {compute.skipDefaultNetworkCreation: {enforce: true}}
    service_accounts: [runner]              # in the first project
  values: live.values.yaml                  # may read ${needs.folder.id}, ${needs.projects.host.id}, ${needs.service_accounts.runner.email}
  ```

- **The provisioner** (`hack/live-provision.sh up|down RUN`) reads it,
  creates each thing with the run ID in its name and `catalog-run` in its
  labels, writes `needs.json` (the IDs) to the run's folder in the offload
  bucket, and on `down` deletes everything labelled with the run, then
  sweeps older leftovers, as the live script's sweeper does. It is the only
  code that creates folders, projects or policies; a chart's test that
  needs one without declaring it fails. Later it can itself be a Bundt
  Template of catalog Packages (`gcp-folder`, `gcp-project`, ...), applied
  by the privileged principal, so the catalog is tested with itself.
- **Invoked from `task test-live`**, which already runs the render tests
  and the fake cloud first. A chart with a `live.needs.yaml` gets, in
  order, `provision up`, the chart's live apply as `catalog-live-tests`,
  and `provision down`, which always runs:

  ```yaml
  # Taskfile.yml (sketch)
  test-live:
    deps: [test, cce-snapshot]
    cmds:
      - for: {var: CHARTS_WITH_NEEDS}
        task: live-with-needs
        vars: {CHART: "{{.ITEM}}"}
      - task: live-simple          # charts that need nothing, as today
  live-with-needs:
    vars: {RUN: "cat-{{now | date \"010215 04\"}}-{{randAlphaNum 4 | lower}}"}
    cmds:
      - '{{.OFFLOAD}} run --sa {{.PROVISIONER_SA}} -- hack/live-provision.sh up {{.RUN}} charts/gcp/{{.CHART}}'
      - defer: '{{.OFFLOAD}} run --sa {{.PROVISIONER_SA}} -- hack/live-provision.sh down {{.RUN}}'
      - '{{.OFFLOAD}} run --sa {{.LIVE_SA}} -- env RUN={{.RUN}} NEEDS=gs://.../{{.RUN}}/needs.json hack/live-apply.sh {{.CHART}}'
  ```

  The two offload VMs are separate because a VM acts as one service
  account; the provisioner's VM does not run while the chart's does, and
  `defer` runs the teardown even when the chart's run fails.
- **Limits** the provisioner keeps: the test folder is the only parent;
  the test billing account carries a budget alert; resources are the
  cheapest that exercise the chart (a project costs nothing idle); a run
  that dies leaves labelled objects that the next run's sweeper removes;
  and `offload ls` plus a list of the test folder's contents are checked
  at the end of every run, as for the current live run.

Not covered yet: upgrades between chart versions (comparing two versions'
renders for replaced resources and renamed objects, which is the major
version test above), and Bundt itself (its kro, hooks and outputs land in
later levels).

## Pilot

Four charts (`UPSTREAM.md`, "What is ported"):

| Chart | Fabric module (size) | Ported | Refused (gap, alpha, not ported) |
| --- | --- | --- | --- |
| `iam-service-account` | M | all of it | reuse, tag bindings, context |
| `gcs` | L | all but the gaps; managed folders behind `allow_alpha` | object retention, hierarchical namespace, rpo, objects, managed folder IAM, KMS autokeys |
| `net-vpc` | L | network, every subnet kind, the subnet factory, subnet IAM, routes, googleapis routes, peering, Shared VPC host, DNS policy, PSA, the global firewall policy association; network attachments, PSA route exchange and peered DNS domains behind `allow_alpha` | BGP fields, internal ranges, policy-based routes, service connection policies (alpha, not ported yet), regional firewall policy associations |
| `project` | XL | the project (or a reused one), services, IAM, organization policies (with dry run), lien, essential contacts, Shared VPC service attachment and network users | about two thirds of the module (logging, tags, quotas, alerts, ...) not ported yet; metadata, default network tier, default service accounts (gaps) |

## Pilot results

**Render** (`task test`, 2026-11-09, laptop): 66 of 66 checks pass: 16
render cases match their golden files and validate with `kubeconform
-strict` against Config Connector v1.160.0's CRD schemas, 22 refusals stop
with their expected messages, and the four Package documents match their
charts with every output compiling.

**Fake cloud** (`task test-mock`, offload VM `off-catalog-1109174031-31255`,
catalog `132034d`, config-connector-extensions `1de95478`, Config
Connector at its pin `672414b8` against mockgcp, 2026-11-09): **28 of 28
objects Ready, every chart's outputs evaluated against the live objects and
the values, and all 28 deleted together**, as Bundt prunes a component.
The alpha features are in it.

| Chart | Objects Ready and deleted | Outputs evaluated |
| --- | --- | --- |
| `gcs` | 7 of 7: bucket, its IAM (partial policy and member), topic, topic IAM, notification, a managed folder (alpha) | `name`, `id`, `url`, `notification`, `topic` |
| `iam-service-account` | 4 of 4: account, IAM on it, an additive member, a role granted on the project | `email`, `iam_email`, `id`, `name`, `unique_id` |
| `net-vpc` | 10 of 10: network, three subnets (regular, proxy-only, factory), four routes, DNS policy, a network attachment (alpha) | network and subnet maps |
| `project` | 7 of 7: project, two services, IAM (partial policy and member), an organization policy, an essential contact | `project_id`, `id`, `name`, `number`, `services`, `organization_policies_ids` |

**Live** (`task test-live`, offload VM `off-catalog-1109174031-14417` as
`catalog-live-tests`, run `cat-11091741-509b`, project `$GCP_PROJECT`,
catalog `132034d`, 2026-11-09): **10 of 10 objects Ready, deleted from the
cluster and gone from Google Cloud, outputs evaluated against the real
objects, 0 failures; the sweeper found nothing before, swept nothing
after, and the project held no `cat-` resource at the end** (checked
again by hand: no service account, bucket, network, route or subnet, and
no offload VM of this work left).

| Chart | Objects, all Ready and gone | Made in Google Cloud |
| --- | --- | --- |
| `iam-service-account` | 2: account, IAM on it | a service account |
| `gcs` | 2: bucket, IAM on it | a bucket (`force_destroy`, public access prevention enforced) |
| `net-vpc` | 6: network, a /28 subnet, a route by IP and the three googleapis routes | a network, a subnet, four routes |

`project` was not run live: it needs the test folder and the provisioner
("The test provisioner"). Alpha features were not run live.

**What the runs revealed**, all fixed:

- The first live run (`off-catalog-1109161315-10988`, catalog `694c1d0`)
  applied nothing: the manager stopped at start because the cluster lacked
  Config Connector's core CRDs (`core.cnrm.cloud.google.com`). Every
  object waited ten minutes for Ready and none was made, so the sweeper
  and the project check were trivially clean. `hack/live-apply.sh` now
  installs them and stops at once if the manager is not running.
- First fake-cloud run: IAM on an external project failed without the
  reference's `apiVersion` ("failed to load ServiceMapping for
  GroupVersionKind /, Kind=Project"); every external IAM reference now
  names it.
- Nothing deleted in the fake cloud: it runs Config Connector's manager but
  not its deletion defender, a pod of its own in a real install, so
  `hack/mock-apply.sh` and `hack/live-apply.sh` do the defender's part.
  Reported to config-connector-extensions, with its `up.sh` applying
  `config/crds/kustomization.yaml` (moved aside in the scratch copy).
- The managed folder (alpha) panicked without `spec.projectRef` (its
  identity code has no project annotation fallback), takes the bucket by
  the name it has in Google Cloud, and cannot be updated or deleted if its
  ID has a `/` in it or on the end: one-level names only, a field gap.
- mockgcp has no subnet IAM, liens or Shared VPC; those are covered by
  render tests only.

## Questions

Answered on 2026-11-09 (see "Decisions"): the Package
names (`gcp-<module>`), selective outputs and the `resources` and `inputs`
binding, alpha kinds opt-in per chart, the factory generator in principle,
the name `IAMRoleBinding` (since renamed `IAMBinding`), and the live account. All four
below are answered now (each says when and where); none is open:

1. **kro.** Answered (K6, 2026-11-10, the builder: "confirmed"; the
   2026-11-10 Open decisions page): Helm as the default engine, kro only
   by the test in "kro or Helm", and the runtime-value gaps closed as
   reference fields in config-connector-extensions instead.
2. **Where org-level Packages run.** Answered (K4, 2026-11-10, the
   builder: "confirmed"; the 2026-11-10 Open decisions page): a
   capability (`hfl.dev/gcp-scope`) that only the platform team's
   Environment provides ("Organization, folders and Config Connector's
   scope").
3. **The factory generator** (after the builder has seen "Factories,
   worked"). Answered: the four shape questions below were confirmed
   (K3q, 2026-11-10, the builder: "confirmed on all of these though i want
   to undertsand the factory generator better. factory files are a bit of
   an edge case though we shoudl have solid ways to handle them"), and the
   generator was built on 2026-11-15 (RECPF, decision 4 in "Decisions").
   Each of the four, as built, and the generator's corrections were
   confirmed one by one on 2026-11-16 (FACTGEN, the builder: "as
   recommended"; decision 4 has the words):
   - one Instance per project, of an inline Stack, as the unit.
     Recommended yes: a project is what a team asks for, reviews and
     deletes.
   - an inline Stack's shape, and how an Instance names it (it has no
     Template version). Bundt's L2 escape hatch decides it; the example
     assumes `spec.components` as a Template has it.
   - folders in an Instance of their own whose outputs the generator
     copies into projects as literals. Accepted for now; Bundt's planned
     contracts, exports and bindings remove it.
   - a Team of its own for the factory, so a Team-scoped plan can delete
     what vanished from the tree. Recommended yes.
4. **`IAMBinding` in the charts.** Answered (K5, 2026-11-10): `iam_bindings`
   switch to it in each chart's next minor version (0.4.0), and `iam` and
   `iam_by_principals` stay on `IAMPartialPolicy`. Answered (K12,
   2026-11-10): `IAMBinding` was promoted to `v1beta1` first, and 0.4.0
   renders it by default, without `allow_alpha`.
