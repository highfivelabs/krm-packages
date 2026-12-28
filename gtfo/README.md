# gtfo

`gtfo` gets an estate off Terraform and OpenTofu. **`--estate DIR`** takes
the directory of a tree of Terragrunt, Terraform or OpenTofu roots, any
subtree from one unit to a whole repository. Until BND-225 it was
`offramp`; the fixtures, their cloud resources and the chart test cases
built from them keep that name.

A prototype of a no-op, day-one import from Terraform into Bundt on Google
Cloud. It starts from a Terraform state, or from a scan of a folder or
organization. It produces Config Connector objects that adopt each resource
as it is, and the Bundt documents that hold them. Where a module call's
module has a catalog chart, the call becomes a StackTemplate component naming that chart, with
the call's arguments as its values unchanged. It does so only after the
chart's render is checked against the state.

The design, the live results and the questions for the builder are in Bundt,
`drafts/tf-offramp/README.md` (branch `tf-offramp`).

| Path | What |
| --- | --- |
| `coverage/` | the benchmark: how much of the most used public Terraform `gtfo` converts, with its backlog and the extensions' ([report](coverage/report.md)) |
| `fixtures/` | four Terraform root modules built only from published modules pinned to exact releases (below); they may move to the `terraform-offramp-demo` repository, so every task takes `FIXTURES` |
| `fixtures-terragrunt/` | a Terragrunt estate: units whose source is an open-source module, and units whose source is the team's own wrapper module (below) |
| `cmd/gtfo`, `internal/gtfo` | the converter, the graduation to charts, `gtfo compose` (charts authored from a state), `gtfo synth`, the Terragrunt reader |
| `schema/` | the ChartSpec schema `gtfo compose` writes (`docs/compose.md`) |
| `hack/scan.sh` | the scan: Cloud Asset Inventory, else the services' own list calls |
| `hack/live.sh` | the live proof of one shape |
| `hack/validate.sh` | `terraform fmt`, `init` and `validate` of every fixture; keeps each fixture's `modules.json` |
| `internal/gtfo/testdata/` | Config Connector's CRDs and service mappings for the kinds the fixtures use; `modules/` (each fixture's `modules.json`), `live/` (states from live runs), `synthetic/` (states from `gtfo synth`) |

## The fixtures: module calls and their charts

Every resource comes from a module call. Calls use terraform-google-modules,
the family in use. They use Cloud Foundation Fabric where the
catalog's existing chart ports Fabric (`net-vpc`, `project`,
`iam-service-account`, `gcs`), so every call has a chart that ports the same
module at the same release.

| Shape | Call | Module and release | Catalog chart | Status |
| --- | --- | --- | --- | --- |
| shared-vpc | `vpc` | fabric `net-vpc` v60.0.0 | `net-vpc` | exists (0.3.1 renders flow log defaults) |
| shared-vpc | `firewall_rules` | tgm `network//modules/firewall-rules` 18.3.1 | `firewall-rules` | built here |
| shared-vpc | `network_firewall_policy` | tgm `network//modules/network-firewall-policy` 18.3.1 | `network-firewall-policy` | built here (rules are a v1alpha1 kind: `allow_alpha`) |
| folders | `root`, `environments`, `teams` | tgm `folders` 5.2.0 | `folders` | built here |
| folders | `auditor` | tgm `iam//modules/folders_iam` 8.3.0 | `folders-iam` | built here |
| folders | `skip_default_network`, `resource_locations`, `require_os_login` | tgm `org-policy//modules/org_policy_v2` 7.4.0 | `org-policy-v2` | built here |
| folders | `hierarchical_firewall` | tgm `network//modules/hierarchical-firewall-policy` 18.3.1 | `hierarchical-firewall-policy` | built here |
| platform-project | `project` | fabric `project` v60.0.0 | `project` | exists; the render lacks fabric's default service agents and their grants (not ported), so the call stays a frozen Package |
| platform-project | `platform_deployer`, `platform_ci`, `checkout` | fabric `iam-service-account` v60.0.0 | `iam-service-account` | exists |
| platform-project | `checkout_assets` | fabric `gcs` v60.0.0 | `gcs` | exists |
| platform-project | `checkout_secrets` | fabric `secret-manager` v60.0.0 | `secret-manager` | exists (global secrets, no versions) |
| gke | `network` | fabric `net-vpc` v60.0.0 | `net-vpc` | exists |
| gke | `gke_standard` (`gke_autopilot` with `autopilot = true`) | tgm `kubernetes-engine//modules/beta-private-cluster` (`beta-autopilot-private-cluster`) 47.0.0 | `gke-cluster` (PR #16; `mode: autopilot`) | exists on its branch; its render sets `datapathProvider` and `initialNodeCount` where the planned state holds neither, so the call stays frozen until a live run settles it |

shared-vpc (on the old organization) and folders (on the new one) have
run live end to end. Since 2026-11-15 the folders and platform-project
shapes run against the new organization's live-tests folder (`GTFO_*`
in `.env`, see `.env.example`):

- folders: **proved a no-op** (run `ofr-11160002-a4c3`, 2026-11-16, with
  the hierarchical firewall policy and without the organization
  policies): 14 resources applied, `terraform plan` empty, export 6 of 6,
  all five calls graduated to their charts with matching renders, the 14
  objects applied to kind with config-connector-extensions' CRDs and
  manager beside Config Connector's (its `IAMBinding` renders the
  authoritative bindings), preview 13 good and 0 bad with no `GCP_WRITE`
  (preview runs Config Connector's kinds only), 14 of 14 `Ready`
  `UpToDate`, no write in either manager's log, Bundt's server-side dry
  run and `terraform plan` both empty, and no Admin Activity entry by the
  run's account in the adoption window in the organization's, the
  live-tests folder's or the project's log (the run's own folders' logs
  were not readable from the VM, and went with the folders). Google Cloud grants a folder's
  creator `folderAdmin` and `folderEditor` on it, so the new
  organization's domain-restricted sharing (`iam.allowedPolicyMemberDomains`)
  sometimes refuses the create itself for the live-test service account,
  whose project was made in the old organization (the run before
  `ofr-11160002-a4c3` was refused so); the fixtures' own grants
  go to `GTFO_MEMBER`. Its organization policies need
  `orgpolicy.policyAdmin` (`GTFO_ORG_POLICIES=false` leaves them out).
- platform-project: the project is created and linked to billing, then the
  provider's deletion of its default network fails before the project's
  Compute Engine API is usable (the folder's
  `compute.skipDefaultNetworkCreation` policy).

Rerun 2026-11-18, after the grants of tf-infra #25 and #30 (Deny Admin on
the organization, the `live-tests` folder's policy), acting as
`GTFO_LIVE_SA` (`live-tests@` in the testing project) through
`offload run --impersonate`:

- folders (run `ofr-11181651-08f6`, organization policies left out, the
  hierarchical firewall policy in): exit 0, 14 resources applied,
  `terraform plan` empty, 5 calls graduated, Bundt's server-side dry run
  and `terraform plan` after adoption both empty, the abandoned objects
  left every resource, `terraform destroy` clean, nothing named
  `ofr-11181651-08f6` left. **Not the clean no-op of `ofr-11160002-a4c3`**:
  the export refused all 6 folders (`accessNotConfigured`), only 6 of 14
  objects reached `Ready` `UpToDate`, 7 ended `UpdateFailed` and 6
  `DependencyNotReady`. The run's artifacts were not kept, so the exact
  API error was not read; the cause is taken to be that the Cloud
  Resource Manager, Service Usage and Cloud Billing APIs are not enabled
  in `live-tests@`'s home project (the testing project's Terraform lists them;
  `gcloud services list` shows only Compute Engine, IAM, IAM Credentials
  and Logging there), which a Config Connector call made as that account
  is charged to. Until they are, the earlier run stays the no-op proof.
  Its audit-log row (15 `CreateSink` in `${GCP_PROJECT}`) was the
  config-connector-extensions log-sink tests running as the same account
  at the same time, not the off-ramp.
- platform-project (run `ofr-11181736-8aaf`): blocked at `terraform apply`
  before anything was made: 403 `Cloud Billing API has not been used in
  project ${PROJECT_NUMBER}` (the number of `GTFO_LIVE_SA`'s project)
  when the provider checked the billing account. `terraform destroy` ran
  clean, nothing left. The folder's `compute.skipDefaultNetworkCreation`
  policy is in place and is untested until the APIs are on.

gke has not run live yet. The non-live shapes are validated
(`task gtfo-validate`) and converted offline from synthetic states.

## Moving from Terraform

Read [What changes when you move from Terraform](docs/what-changes-when-you-move-from-terraform.md)
before your first import. It covers data sources, updates, field ownership
and how to review gtfo's proposed grouping. Related findings in the
conversion report and structure command output link to the relevant section.

## The converter

```sh
go build -o ../bin/gtfo ./cmd/gtfo

# From a state. --kcc is a Config Connector checkout at the release the
# cluster runs (its config/crds/resources and config/servicemappings).
# --root graduates the root module's calls to catalog charts: it reads the
# module blocks (catalogtool convert), takes each call's source and version
# from .terraform/modules/modules.json when terraform init has run (or
# --modules-json), renders the chart, and compares the render with the
# objects converted from the state.
../bin/gtfo state --kcc ~/src/k8s-config-connector --state terraform.tfstate \
  --root path/to/root-module --tfvars path/to/terraform.tfvars \
  --out out --name shared-vpc --team platform --env prod --target infra

# --crds (repeatable; state, terragrunt and compose) loads
# config-connector-extensions' kinds, for the types Config Connector has no
# kind for: IAP's IAM (IAMMember, IAMBinding), Cloud Build repositories
# (CloudBuildRepository). It defaults to the catalog's vendored copy,
# crds/config-connector-extensions; pass it to use a newer checkout's
# config/crds. A kind found in neither is a gap that says so. Config Connector's own direct
# and DCL kinds, which have no service mapping (IAMCustomRole,
# LoggingLogMetric, LoggingLogBucket, APIQuotaPreference,
# CloudIdentityMembership, IAM on the organization and the billing account),
# are converted from --kcc alone (internal/gtfo/direct.go).
../bin/gtfo state --kcc ~/src/k8s-config-connector \
  --crds ~/src/config-connector-extensions/config/crds \
  --state terraform.tfstate --out out

# A synthetic state for a root module that cannot be applied: Terraform
# plans it offline, repeatedly; only what the cloud assigns is made up.
../bin/gtfo synth --root fixtures/folders --tfvars folders.tfvars --out folders.tfstate

# From a scan: the assets, the names to export, Config Connector's export,
# then the same grouping (no graduation: a scan has no module calls).
hack/scan.sh --scope folders/123 --billing-project my-project >assets.json
../bin/gtfo names --assets assets.json >names.txt
while read -r n; do config-connector export "$n" --iam-format policymember --output "export/$(echo "$n" | md5sum | cut -c1-8).yaml"; done <names.txt
../bin/gtfo krm --krm export --out out-scan

# What one has that the other lacks, field by field.
../bin/gtfo compare out/krm/all.yaml out-scan/krm/all.yaml
```

The output (`--out`) holds:

- `krm/all.yaml`: every object, frozen.
- `krm/adopt.yaml`: what Bundt delivers on the import. That is the chart's
  render for each graduated call and the frozen objects for every other
  call. Every object carries `deletion-policy: abandon` and
  `state-into-spec: absent`.
- `packages/<package>/manifests/`: the frozen Packages.
- `graduation/<component>/`: the values, the render, the state's objects and
  their differences.
- `bundt/prereqs.yaml` (a Team, a Cluster and the Environment),
  `bundt/catalog.yaml` (the Packages and the StackTemplate) and
  `bundt/record.yaml` (the StackInstance), as Bundt's `bundt.hfl.dev/v1beta1` documents. The
  StackInstance carries `adopt: true` and `cloudResources: keep`. A
  graduated call is a StackTemplate component naming the chart's Package,
  with the call's literal arguments as inputs; its per-environment arguments
  are the StackInstance's `spec.components.<c>.inputs`. A frozen Package
  says `source: {stored: true}`: Bundt keeps its files itself, so no registry
  is needed. gtfo ends by printing the two `bnt plan` commands: the first
  for `prereqs.yaml`, and, once the Cluster has joined and runs the providers,
  the import with its files. With `--existing-environment`, for an Environment
  Bundt has already, `prereqs.yaml` is empty and there is only the import; the
  Environment's provider pins have to be there, and `--namespace` names one it
  owns.
- `report.md`: what became what, the "Module calls and catalog charts"
  table, and every finding.

IAM converts as the catalog's charts render it (`docs/design.md`, "IAM"):
`google_<x>_iam_member` becomes an `IAMPolicyMember`;
`google_<x>_iam_binding`, authoritative for its role (and condition),
becomes one `IAMBinding` (config-connector-extensions,
`iam.gcp.hfl.dev/v1beta1`), exact as Terraform's, on the 12 kinds that kind
takes; on any other (a subnet) an `IAMPartialPolicy` with that one binding,
with a note that members added out of band are no longer removed. A
binding with no members is refused (an `IAMBinding` needs one). The
comparison counts each binding as one grant per member and role, so a
chart's `IAMPartialPolicy` and the state's `IAMBinding` for the same grants
match.

### Graduation: the equivalence check

For each call whose module a chart ports:

1. The call's arguments become the chart's values unchanged.
2. The import adds `deletion_policy: ABANDON`. Where the chart names a
   resource by a cloud-assigned ID (a folder's number, a hierarchical
   firewall policy's ID), it also adds `resource_ids` from the state. Where
   the call needs an alpha kind, it adds `allow_alpha: true`.
3. Another call's output (`module.vpc.id`) becomes
   `${components.vpc.outputs.id}`. A function applied to one becomes CEL
   (`trimprefix(module.root.id, "folders/")`). To check the render, the
   expression is evaluated against the producer's chart outputs. Those
   outputs are computed from its render, with each object's status taken
   from the state.
4. The chart is rendered with `helm template` and compared with the
   resource-level conversion, resource by resource, with references
   compared by name.
5. A field the render leaves out does not count as a difference. With
   `state-into-spec: absent`, Config Connector neither sets nor changes it,
   and the report lists it as left to the cloud.
6. Only a call with no differences graduates. Any other call keeps its
   frozen Package and lists why. A graduated call that reads a frozen
   call's output gets the resolved value instead.

`go test ./...` runs this for every fixture (`TestEquivalence`): against the
live shared-vpc state, and against synthetic states for all four shapes.

## AWS: ACK and ack-extensions

A state's `aws` resources convert to AWS Controllers for Kubernetes (ACK)
objects, and to ack-extensions' kinds where ACK has none. Which kind exists
for a type is [krm-registry](https://github.com/highfivelabs/krm-registry)'s
`terraform-kinds.json` to say; `internal/gtfo/aws.go` holds only the shapes
that need code. Each object adopts the resource with ACK's own annotations
(ack-extensions `docs/slot-moves.md`):

- `services.k8s.aws/adoption-policy: adopt` and `adoption-fields` naming
  the kind's identifier (`{"accountID": ...}` for an `Account`, Cloud
  Control's primary identifier as `{"identifier": "a|b"}` for its kinds).
  `adopt`, not `adopt-or-create`: a missing resource is an error, never a
  new account or permission set, and the spec is filled from AWS, so the
  adoption makes no write.
- `services.k8s.aws/deletion-policy: retain` (with `--abandon`, the
  default) in place of Config Connector's `deletion-policy` and
  `state-into-spec`.
- `services.k8s.aws/region` from the resource's `region` (aws provider v6).

What Terraform keeps apart and the kind holds inline is folded:
`aws_ssoadmin_managed_policy_attachment`, `_permission_set_inline_policy`
and `_customer_managed_policy_attachment` are fields of their
`PermissionSet`; one on a permission set outside the state is a gap. A type
with no kind is a gap that says so.

Mapped so far (tf-infra's organization and Identity Center, 2026-11-26):
`aws_organizations_account` (ACK `Account`, plus ack-extensions'
`AccountPlacement` for its OU), `_organizational_unit` (ACK
`OrganizationalUnit`), `_policy` and `_policy_attachment`
(ack-extensions' `Policy`, `PolicyAttachment`), `aws_ssoadmin_permission_set`
and `_account_assignment` (Cloud Control `PermissionSet`, `Assignment`).

The Environment pins the providers the objects need, by Bundt's names
(`providers.md` R10): `google.kcc` for Config Connector's kinds,
`hfl.kcc-extensions`, `aws.ack-<service>`, `hfl.ack-extensions`. Give the
versions with `--provider NAME=VERSION` (repeatable); one left unpinned is
a note in the report, not a guess.

## GitHub: github-krm-extensions

A state's `github` resources (the `integrations/github` provider) convert to
github-krm-extensions' kinds (`internal/gtfo/github.go`). Their spec
fields keep GitHub's own names. Each object carries krm-rest-runtime's
annotations (its README, "Conventions"):

- `krm.hfl.dev/deletion-policy: abandon` (with `--abandon`, the default):
  deleting the object leaves the resource.
- `krm.hfl.dev/adopt-id` on a CRUD kind: the ID `status.id` would hold
  (a `Repository`'s or an `ActionsVariable`'s name, a `BranchProtection`'s
  node ID), so the first reconcile reads the resource instead of making a
  second one. Settings and upsert kinds are read before they are written
  and need none.

Terraform's `github_repository` makes several calls, and each becomes its
own kind:
- `Repository`: its settings. Fields only a create takes (`auto_init`, the
  templates, `has_downloads`) are left out, since an adopted repository is
  never created.
- `RepositoryTopics`: its topics, when it has any.
- `RepositoryVulnerabilityAlerts`: when Terraform turns them on.

`github_branch_default` stays `BranchDefault`. `github_organization_settings`
becomes `OrganizationSettings`, a settings kind that is never deleted.
Settings GitHub has deprecated get a note: the
`*_enabled_for_new_repositories` flags, replaced by code security
configurations. So does `has_discussions`, which the REST API cannot set.
A Pages site is a gap.

The owner is the provider's, and no resource holds it. It comes from a
`github_repository`'s `full_name` in the same state, or from an
organization resource's ID. Without one, a repository-level resource is a
gap. A file's text is written base64-encoded, as the contents API takes
it. `BranchProtection` takes node IDs for actors; an actor Terraform gives
by name (`/octocat`, `org/team`) gets a note. A test checks every object
field by field against the kinds' CRDs (`crds/github-krm-extensions`).

## Azure: ASO and aso-extensions

A state's `azapi` resources (what the Azure Verified Modules use) convert
to Azure Service Operator kinds, and to aso-extensions' where ASO has none
(`internal/gtfo/azure.go`). The versions are the Azure charts' (docs/azure.md).
An azapi resource names its ARM type and sends a body; ASO's spec is that
body with `properties` lifted to the top. The converter also:

- turns ARM IDs into ASO references: an `{id}` object becomes
  `{reference: {armId}}`, and a field named `...Id` or `...ID` holding an
  ARM ID becomes `...Reference: {armId}` (`roleDefinitionId`,
  `apiServerAccessProfile.subnetId`, `hostedSystemProfile.nodeSubnetID`);
- names the parent as the owner: by the object's name when the parent is
  converted too (a role assignment's owner also carries group and kind),
  by ARM ID when it is not. A resource group has no owner: ASO puts it in
  its credential's subscription;
- keeps each Azure name in `azureName` (a role assignment's GUID too, so
  the object adopts the assignment rather than making another).

ASO has no adopt annotation: it adopts an existing resource by name and
owner, and its first reconcile writes the spec back (a PUT of what is
already there). `--azure-reconcile-policy` sets
`serviceoperator.azure.com/reconcile-policy` on every object:

| Policy | ASO | When |
| --- | --- | --- |
| `skip` | reads only: no write, no delete | the first, safe step: check that every object goes Ready with what Azure reports, then switch |
| `detach-on-delete` | manages, and leaves the resource on delete | the default with `--abandon`, as the Azure charts set it |
| `manage` | manages and deletes | the default without `--abandon` |

ASO takes the subscription from its credential, not from the object, so
every object carries `hfl.dev/azure-subscription`. When a state's objects
span subscriptions, a note says that each subscription needs a credential
of its own (`serviceoperator.azure.com/credential-from`).

Mapped: resource groups, user-assigned identities and their federated
credentials, role assignments, virtual networks and subnets, NAT gateways,
public IPs and AKS clusters (ASO); management groups, a subscription's
placement under one (`ManagementGroupsSubscription`) and its tags (`TagSet`)
(aso-extensions); subscription aliases (ASO's `Alias`). The rename of an
existing subscription is a note: a one-time action with no kind, so the name
stays as it is. sub-vending's cancel at destroy is not carried, so deleting
the objects never cancels a subscription. Any other ARM type, and any
`azurerm` resource, is a gap that names `azure.go`.

The fixtures in `testdata/azure` are tf-infra's Azure units: the network,
the AKS cluster, and the tenant layout from avm-ptn-alz and sub-vending
(`testdata/azure/README.md`). The tests check every converted object
against its CRD, field by field (`testdata/aso`: ASO v2.22.0's, one version
each; `crds/aso-extensions`).

## Terraform and OpenTofu states

Every command that takes a state (`state`, `terragrunt`, `compose`) reads
the same forms, from either tool:

| Form | From | Notes |
| --- | --- | --- |
| Raw state, format 4 | Terraform 0.12 and later, every OpenTofu release (`terraform.tfstate`, `state pull`) | the tool is told by the providers' registry host (`registry.opentofu.org` or `registry.terraform.io`) |
| `show -json` (`format_version` 1.x) | `terraform show -json`, `tofu show -json` | the documented, versioned form; carries no per-instance dependencies (a finding says so) |

Refused, each with what to run instead: an OpenTofu-encrypted state
(1.7 and later; `tofu state pull` or `tofu show -json` in the root
decrypts it with its own keys, which the off-ramp never holds), format 3
or older (Terraform 0.11), a format newer than 4, and a `show -json` major
version other than 1. A deposed instance (left by `create_before_destroy`)
is not adopted and is listed. A sensitive value is removed by its exact
path, so the rest of its block still converts (`master_auth` keeps
`client_certificate_config` without `client_key`). The fixtures in
`internal/gtfo/testdata/stateformats/` were written by Terraform
1.17.2 and OpenTofu 1.10.7 (`stateformats_test.go`).

## Argo CD: `gtfo argocd`

`gtfo argocd` reads the Applications and ApplicationSets of a repository and
writes the Bundt documents that take over what they deploy, with no restart:

```sh
bin/gtfo argocd --repo ~/src/deploy --url https://git.example.com/acme/deploy.git \
  --path clusters/live --clusters clusters.yaml --out import
```

It reads commits of repositories checked out here, never a cluster, Argo CD or
a network, so push the commit first: Bundt fetches the same one. It runs
`helm template` and `kubectl kustomize`, with no way to a network, and refuses a
kustomization that would fetch something. It does not convert a source with a
Git submodule, a plugin, a variable of Argo CD's build (`$ARGOCD_...`), a
generator, transformer or validator of a kustomization, or a packed chart whose
schema refers to another file. It leaves a chart's own `values.schema.json`
unchecked: Bundt checks it.

| Argo CD | Bundt |
| --- | --- |
| an app of apps | a StackTemplate, each of its Applications a Component |
| an ApplicationSet (list, cluster, Git and matrix generators) | a StackTemplate, and a StackInstance for each Environment it deploys to |
| any other Application | a StackTemplate with one Component |
| a chart in Git | a `helm` Package at that commit, with the Application's values as inputs and its release name |
| a chart in a registry | the same, by the digest that `--chart` gives |
| a folder or a kustomization that stands alone | a `manifests` or `kustomize` Package at that commit |
| an overlay, a folder with an include, or one the Application changes | a Package whose files Bundt keeps: what it renders to, in `packages/` |
| a destination | an Environment and a Cluster of its name, or those `--environment` gives |

`--clusters` is a YAML list of the clusters Argo CD knows, for the cluster
generator and for destinations given by their address. Each has `name`,
`server`, `labels` and `annotations`; any other field is refused, so never give
it Argo CD's cluster Secrets.

gtfo keeps passwords out of what it writes, as far as it can tell one. An input
whose name or text reads like one is left out and marked confidential, the
report names it, and the Cluster keeps the value that runs. The values of a
Secret and of a password in a ConfigMap are left out of the files Bundt keeps,
and any other object with a password written out is not converted. gtfo goes by
names and patterns, and can miss one: read `bundt/record.yaml` and `packages/`
before you commit or plan them.

`report.md` and `ledger.json` say what became of each document. Sync waves,
`ignoreDifferences`, hooks and AppProjects have no counterpart, and the report
names each. A Git generator's files are found as Argo CD does by default; its
newer globbing, an option of its controller, gives others. An Application or
ApplicationSet that can't be converted is named with the reason, the rest is
written, and the command exits 1.

## Composing charts: `gtfo compose`

Where no catalog chart ports a call's module, `gtfo compose` authors
one from the state instead of freezing it: a ChartSpec, a catalog-shaped
chart with the standard placement values and sizing knobs, and the same
zero-diff proof. Given every state of one root module (`--fleet` with a
manifest, or several `--state`), it derives the chart's values from what
the instances set differently and proves the chart against each one
("Fleet mode"). See `docs/compose.md`.

## Terragrunt estates

`gtfo terragrunt` reads a Terragrunt estate: every `terragrunt.hcl`
under `--estate` that no other unit includes is a unit, a Terraform root
module with its own state.

```sh
../bin/gtfo terragrunt --kcc ~/src/k8s-config-connector --estate live/prod \
  --states pulled-states --out out --name prod --team platform --env prod
```

A unit that `terragrunt stack generate` wrote has a `terragrunt.values.hcl`
beside it; its attributes are `values.*` in the unit and in what it
includes (tf-infra's dependency paths read it). `try` and `can` recover from
a missing attribute as Terraform does. A dependency cycle between Components
(resource-level dependencies that go A1 to B1 to A2) merges them into one,
named for its parts, and keeps every order-only `dependsOn`; a cycle through a
Component that graduates to a catalog chart blocks, with a finding. The
Environment uses `spec.clusters`, the one form Bundt's spec accepts.

**Nothing runs.** Neither Terragrunt nor Terraform: each file is parsed
with HCL and evaluated with the functions that need only the files.

- **Read.** `include` (labelled or not, `expose`, `merge_strategy`
  shallow, deep or no_merge) with the included file evaluated in the
  unit's context, and `locals`. `inputs` merged over the included ones.
  `terraform { source }` (`tfr://`, `git::`, GitHub, the registry, a local
  path with Terragrunt's `//`). `dependency` and `dependencies`.
  `remote_state` and `generate`.
- **Functions.** `find_in_parent_folders`, `read_terragrunt_config`,
  `path_relative_to_include` and `path_relative_from_include`,
  `get_terragrunt_dir`, `get_parent_terragrunt_dir`, `get_repo_root` and
  its two path functions, `read_tfvars_file`, and `get_env`, which reads
  `--getenv NAME=VALUE`, else the default, and notes which. Also
  Terraform's functions that need no run, including `file`,
  `yamldecode` and `jsondecode`.
- **Never guessed.** `run_cmd`, `sops_decrypt_file`, the `get_aws_*`
  functions, `get_platform`, `get_terraform_command`, `timestamp`,
  `uuid`, and a `get_env` with no default and no `--getenv` cannot be
  evaluated from the files. Neither can a function, condition or loop over
  a dependency's output. The input, local or source that needs one is left
  out, and an `unevaluated` finding names the expression and why. A local
  that fails fails only what reads it.
- **Listed, not run.** `generate` blocks (the provider and backend files)
  are listed with their paths. Hooks and `extra_arguments` are noted.
  `mock_outputs` are never used.
- **Where the state is.** `remote_state` gives each unit's state location
  (`gs://<bucket>/<prefix>/default.tfstate` for gcs). gtfo reads
  the state from `--states DIR` (`DIR/<unit path>/terraform.tfstate`, from
  `terragrunt state pull`) or `--state UNIT=FILE`. A unit with no state
  is a `gap` finding that says where its state lives.

**Two cases.** A unit's source is one of two things:

1. **An open-source module the catalog tracks**, such as
   `tfr:///terraform-google-modules/network/google//modules/firewall-rules?version=18.3.1`.
   The module is the unit's root. The unit is converted as one call of
   that module, its inputs the arguments. Like a module call, it graduates
   to the module's chart when the render matches the unit's state. An
   input the chart has no value for is noted: Terraform ignores an input
   the module does not declare, and the chart ports every variable.
2. **The team's own root module**, a wrapper: a local path, or a remote
   source mapped to a checkout with `--source-map URL=DIR`. It may call
   open-source modules (Cloud Foundation Fabric's project module,
   terraform-google-modules' beta-private-cluster). gtfo descends
   into it. Each module call inside is converted and checked against its
   chart, as in a plain root module, with the unit's inputs as the
   wrapper's variables. The calls become components `<unit>-<call>`. The
   wrapper's own resources (no module makes them) stay a frozen Package,
   component `<unit>`, each listed as an `unmapped` finding.

A remote source that is neither is a `gap`: its resources stay one frozen
Package.

**Between units.** The estate is one Template. A `dependency` output
becomes a reference to the producing component's output:
`dependency.vpc.outputs.name` is `${components.vpc.outputs.name}`. For a
wrapper, the reference goes through the wrapper's `output` block to the
call output it passes on. An output a wrapper computes itself has no
component, so it is reported. The reference orders the consumer after the
producer, so gtfo writes `dependsOn` only for an order no reference gives
(BND-528): a `dependency` block whose outputs nothing reads, a
`dependencies` path, a `depends_on`, and the producer of an input that stays
a literal. An edge implied only through another Component stays, so a later
change to the middle Component cannot drop the order unnoticed. Each object's `gtfo.hfl.dev/source` is
`<unit path>:<Terraform address>`, the state the hand-off removes it from.

**The fixtures** (`fixtures-terragrunt/`, tested by `TestTerragruntEquivalence`):

| Unit | Source | Case | Result |
| --- | --- | --- | --- |
| `network/vpc` | fabric `net-vpc` v60.0.0 over `git::` | module | graduates to `net-vpc` |
| `network/firewall-rules` | tgm `firewall-rules` 18.3.1 over `tfr://`; `dependency.vpc.outputs.name` | module | graduates to `firewall-rules`, `network_name: ${components.vpc.outputs.name}` |
| `network/network-firewall-policy` | tgm `network-firewall-policy` 18.3.1 over `git::`; `dependency.vpc.outputs.id` | module | graduates to `network-firewall-policy` |
| `gke/gke-platform` | `modules//gke-platform`, a wrapper of fabric `net-vpc` and tgm `beta-private-cluster` 47.0.0, plus a firewall rule, a service account and a project grant of its own | wrapper | `network` graduates; `cluster` stays frozen (`datapathProvider`, as in `fixtures/gke`); the three own resources are `unmapped` |
| `platform/project` | `fixtures//platform-project`, a wrapper of fabric `project`, `iam-service-account`, `gcs` and `secret-manager` | wrapper | as `fixtures/platform-project`: five calls graduate, `project` stays frozen (`ServiceIdentity`) |

The network units' states are the live shared-vpc run's, split per unit.
The others are synthetic (`internal/gtfo/testdata/terragrunt/README.md`).
`TestTerragruntMatchesRenderJSON` checks the static reading against
`terragrunt render-json`.

## Unit charts: `gtfo units`

`gtfo units --kcc DIR --map import/map.yaml --states DIR --out
charts` writes one chart per Package of the map, from the states of every
unit that runs it and the module those units run, and proves it against each
state. A registry or git module is read from a `--source-map` checkout;
nothing is fetched. Without it the values follow the states alone.

A chart proved on an earlier run is left as it is, and its line says
`proof reused`, when the same gtfo composed it from the same states, objects
and module files and nobody changed the chart since (`charts/proofs/`). So
after a step of an import, only the Packages the step touched are composed.
The ledger is rebuilt from the states each time.

- **Values** follow the module's declared variables. `chartspec.yaml` names
  the value that carries each one, or says why none does (no state shows
  where it goes, so it could not be bound).
- **Secrets** are never read. A sensitive variable has no value and its
  default is not kept. A sensitive argument of a resource becomes a value
  `{secretRef: {name, key}}` through an adapter whose shape the kind's CRD
  confirms (`internal/gtfo/secrets.go`: Config Connector's SQL user and root
  passwords and Secret Manager secret data). Any other blocks the chart.
- **Outputs** are the module's `output` blocks as CEL over the chart's
  resources and values: one attribute of one resource, a variable, or the
  same through a child module. Each is checked against what the states
  recorded: `equal` (the render gives it), `captured` (a status field) or
  `unknown`. One that differs is not declared. Templates, functions, locals,
  loops and sensitive outputs are not declared, each with a finding.

### Wiring and literals

`gtfo units` writes `bundt/<template>.yaml` with one StackTemplate and
its StackInstances. Each StackInstance lays its states' literal values
over the template inputs so the first plan renders every Component.
`bundt/wiring/<template>.yaml` contains the StackInstances without the
literals on the inputs wired in every instance. Plan those after adoption. An input is wired only when it is exactly one dependency output,
the producer's Package declares it, and the producer's state shows the value
the consumer's state holds. Terraform expressions such as a module argument
that reads remote state stay literal until there is a proven binding to a
chart value. `wiring.json` gives each edge as `captured`,
`literal` (with why) or `pinned-external` (it leaves the StackInstance; the
StackInstance is annotated with it). The Environments, Teams and Clusters
the documents name are not written here.

### Confirm a Terraform or OpenTofu cutover

Review the Component boundaries and the inferred dependencies in the
structure map. Use `gtfo structure diagram --map import/map.yaml` to see
the Components and StackInstances together, and edit the map if they
should be grouped differently. After confirming the grouping, add
`tfCutover` to the map before running `gtfo units`. Each key is a path
from a Component's `units` list, relative to the map's `base`. Each
value lists the original state names as inventory records them in
`managedBy`, including any prefix. Use the same format for Terraform and
OpenTofu.

```yaml
tfCutover:
  prod/db: [shop-db-tf]
  prod/network: [shop-net-tf]
```

With Components named `db` and `network`, the generated StackInstance
carries `hfl.dev/tf-cutover: db=shop-db-tf,network=shop-net-tf`.
If the proven network chart includes resources from a second original
state, list both names for its unit. The pair then reads
`network=shop-legacy-tf+shop-net-tf`. This records the ownership of those
resources. The chart still has to pass the unit's render proof.

`gtfo units` copies the same request into the adoption and wiring
documents. A unit without an entry adds no cutover pair. Chart inputs,
deletion defaults and proofs are independent of the requested cutover.

## The structure map and the ledger (BND-469)

`gtfo structure --estate DIR --out import/map.yaml` records the Bundt
structure of the selected roots. It reads local configuration without
running Terragrunt, Terraform or OpenTofu.

- One Component per unit, with the state of that root.
- One Package per module source (never per resource, never per version; the
  module's version is provenance in `source`).
- One StackInstance per directory that repeats a shape. Sibling
  directories with the same Packages and the same internal dependency
  edges share one StackTemplate. Environment directories such as `qa`,
  `stage` and `prod` can match across accounts and regions. The directory
  names its instance and, if it names an environment, its Environment.
  Ancestor directories supply instance labels such as `account` and
  `region`. Package versions and literal inputs can vary across instances.
  Matching directories with different explicit Teams stay separate and get
  an advisory finding. Exact repeats that mix network and application tiers
  share a StackTemplate with one advisory on the template.
- A directory that is a near match with one extra unit gets its own
  StackInstance and an advisory naming the suggested template. Near-match
  suggestions apply to shapes without a mixed-tier advisory. Where no shape
  repeats, live units in the same containing directory form one singleton
  StackInstance. A mixed-tier singleton stays together and gets an advisory.
  A `modules/` directory supplies Packages through units that use its modules.
- A single root imported on its own keeps its own stack. The nearest
  `terragrunt.stack.hcl` keeps the units under its `.terragrunt-stack/`
  directory in one stack, including when the file is at the selected tree's
  root. Existing maps keep their grouping and edits when rerun.
- Terragrunt `dependency` and `dependencies` blocks become wires or order-only
  edges. A `terraform_remote_state` data source becomes a wire when its backend
  location uniquely matches an imported root in the same stack. The producer
  can declare its backend in Terragrunt `remote_state` or a Terraform or
  OpenTofu `backend` block. Matching uses static local, S3, GCS or Azure Storage
  locations in the default workspace. An unresolved, ambiguous or outside read
  is an accepted finding and stays pinned. Every edge records its declaring
  mechanism. References that cross StackInstances stay `pinned-external`.
  Moving a previously wired Component so the wire becomes pinned is a finding
  on the run that changes the map.
- Names come from paths in the tree: Terragrunt's generated
  `.terragrunt-stack` folders name nothing, a name cut at 63 characters ends
  in a hash of the whole name, and a local module written as a path of this
  machine is written relative to the tree.
- Two units of one stack whose names sanitize alike get numbered names
  (`net-a`, `net-a-2`). A merge keeps each merged Component's Package and
  Source under `merged`.

**Team and default Environment** are chosen when the import starts and
recorded in the map for later steps. A directory's `OWNERS` file can name
a `team`, and `CODEOWNERS` can name an explicit GitHub team covering the
unit directory. gtfo uses file ownership when it names the same Team for
every selected unit. Otherwise it checks a `teams/<name>` or `team-<name>`
directory, then a repository name such as `payments-infra`, then uses
`default`.

The default Environment comes from the units when they agree. Terragrunt checks
`values.environment` or `values.env` first, then an `environment`, `env`,
`environment_name` or `env_name` input, then a local of that name. Otherwise
gtfo uses the last segment of the import directory or common unit path that
names an environment, such as `dev`, `qa`, `staging`, `prod` or `sandbox`.
If none does, it uses `imported`. Each inferred instance can record its
own Environment. Its namespace is `<team>-<env>`. The summary identifies
stand-ins for the import's defaults. Before the first apply, set the intended
`team` and `environment` in the map and update the environment on any
already-created stack that should move. Moving the namespace after the
first apply re-adopts every object.

### Directory decisions (BND-516)

A repository with a root `.gtfo.yaml` generates a fresh map from its source and
directory decisions each time. The root declares
`apiVersion: gtfo.highfivelabs.dev/v1` and `kind: Decisions`, and gtfo
refuses a version it does not know. A file under the old name, `.gtfo`, is an
error. Commit the decisions and generated
artifacts together. Each generated chart records the build that wrote it in
its `hfl.dev/gtfo-build` annotation: the release version, a clean Git
revision (`git:<commit>`), or the executable digest (`sha256:<digest>`) when
build metadata identifies neither. Replay with that build. `gtfo check`
compares the bytes, so another build shows as a diff in `Chart.yaml`.

- The root supplies organization defaults such as `team`, `owners` and
  `namePrefix`. A module directory supplies its `package` name, chart name,
  version and optional bindings to its callers. A unit can set its
  `component` name and stable `componentId`.
- A file above units sets a StackTemplate and StackInstance boundary. An
  environment directory can declare its instance there. One file can
  declare multiple instances using `stacks` and a subset for each entry.

```yaml
stacks:
  - template: edge
    instance: qa-edge
    include: [qa/**/edge]
  - template: edge
    instance: prod-edge
    include: [prod/**/edge]
```

Paths and globs are relative to the file. Each match includes its subtree.
A `**` path segment matches any number of directories. A file-level
`include` limits all of its entries. A stack's `components` names exact unit
paths and supplies its subset when the stack has no `include`. Settings
inherit by key with the nearest file taking precedence. A descendant can
narrow an inherited boundary. Distinct instances may claim disjoint
directories. Overlapping selectors, competing claims and widened inherited
boundaries are errors.

`gtfo structure` reports inferred choices as a unified `.gtfo.yaml` patch on
standard output. JSON and YAML output carry it in `decision_patch`.
Review that patch before applying it. The v1 schema accepts draft bindings,
resource rules and evidence references. Packages with those decisions
report which adapters or proofs they need before emitting adoption artifacts.

```sh
gtfo structure --estate . --out import/map.yaml
gtfo structure diagram --estate . --map import/map.yaml
gtfo check --estate . --map import/map.yaml --diagram
gtfo check --estate . --map import/map.yaml --units import/units --kcc "$kcc" --states "$states"
```

Check always replays the map. Use `--diagram` for the Excalidraw and SVG files
beside it, and `--units` for a dedicated output directory previously generated
by `gtfo units`. Pass the same paths, source maps, input captures and versions
used to generate the artifacts. Check compares bytes and reports changed,
missing and extra files without updating them.

When the repository has a [CODEOWNERS file](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/customizing-your-repository/about-code-owners),
each declared StackInstance's `.gtfo.yaml` and its units' Terraform, OpenTofu or
Terragrunt configuration files should have the same nonempty owner set.
Check uses the last matching rule for each path. Missing or different
ownership warns by default. Pass `--strict-codeowners` to fail the check on
these findings.

See the [v1 schema](schema/gtfo.v1.json) and the
[survey design and examples](../docs/design/gtfo-files.md). The
[import map comparison](docs/import-map-survey/README.md) shows how the
grouping changed across the survey and links to a progressive walkthrough.

### Importing a step at a time (BND-488)

In a tree without `.gtfo.yaml` files, the map is the state of a progressive import.
Run `gtfo structure` again with the same
`--out` (or `--map`) and it grows the map instead of writing it over:

```sh
gtfo structure --estate live/dev/vpc --out import/map.yaml  # one unit
gtfo structure --estate live/dev/app --out import/map.yaml  # a second
gtfo structure --estate live/dev     --out import/map.yaml  # combine them
```

- A unit imported on its own gets a stack of its own, marked `lone`. An
  import of a parent directory combines the lone stacks it groups into one
  StackTemplate and StackInstance, and wires them from the dependency blocks.
  Delete a stack's `lone` line to keep it apart. A lone stack you renamed is
  the one the others join, and stays apart if they already have a stack.
  Editing just a lone stack's environment preserves the edited environment
  when it combines, with the parent-derived stack name.
- Unit paths are relative to the map's `base`. A tree starts at the selected
  directory. A lone unit starts at the Git root or, outside Git, at the unit's
  parent so its sibling units and parent can join the same map. To start
  wider, set `--base-dir` when creating the map. `--states` directories
  follow the same paths.
- Stack and Component names, environments, grouping and Packages are kept as
  the map has them, however you edited it. A Component's `id`, and its
  resources' IDs in the diagram, stay when it is renamed or moved. A merge
  records the folded Component's ID, which a later split restores.
- `source`, `dependsOn`, `wires` and `external` come from the units. If you
  edit them, your edit is kept and reported as a finding: change the unit, or
  delete the Component's `derived` line to take gtfo's again.
- A Component you delete is not imported again (`imported` remembers it),
  and is reported until you delete it from that list too. Comments are not
  kept, and are reported.
- A dependency on a unit that is not imported is a finding until you import
  it, or accept that its value stays pinned:
  `- accept: {unit: live/dev/vpc}` under `overrides:`.

A run into an `--out` of `state`, `krm` or `terragrunt` also removes the
manifests an earlier run wrote and this one did not (`.gtfo-files` lists
them), and nothing else. An argument no flag takes is refused.

Each run prints what it added, moved, renamed and split, and exits 1 while a
finding is left unaccepted.

`structure`, `structure diagram`, `units` and `terragrunt` take
`-o text|json|yaml` (also `--output`). `--json` is shorthand for `-o json`.
Structured results include `format_version`. The structure summary reports
`stack_templates` and `stack_instances`. Use `--dry-run` to preview the
destination writes.

### Overrides

The default is written out in full, so an override is a visible difference.
Each entry of `overrides:` is one of:

```yaml
overrides:
- package: {component: dev/vpc, use: {name: net-vpc, version: 1.2.0}}
- merge: {into: vpc, components: [subnets]}
- split: {component: vpc, units: [dev/subnets], into: subnets}
- move: {component: app, to: apps}          # makes the stack if there is none
- rename: {component: app, to: web}         # or {stack: ...}, {package: ...}
- accept: {unit: dev/dns}                   # optionally component: web
```

A Component is named `component` or `stack/component`. When a template
has several instances, address one with `instance@environment/component`
and use `instance@environment` as a move target. Overrides are applied
in order on every run and settle: one already done changes nothing. Removing
one does not undo it, and the next run says so. An override that names
nothing is a finding.

`gtfo ledger --kcc DIR --map import/map.yaml --states DIR [--charts DIR]
--out DIR` writes the estate's ledger: every unit's state, its rows keyed by
unit path and owned by the map's Component, and, with `--charts`, each
object's chart and resource ID. A unit with no state keeps `accounting`
`UNKNOWN`; an object its Package's chart does not hold fails `mapping`. A
destination is keyed by stack, project, kind and name.

### The map as a diagram (BND-472)

```sh
gtfo structure diagram --map import/map.yaml [--estate DIR] [--states DIR]
  [--state UNIT=FILE] [--source-map URL=DIR] [--ledger UNIT=ledger.json]
```

writes `import/map.excalidraw` and `import/map.svg`, offline: each
StackTemplate, its StackInstances and their Environment and labels, its Components (Package,
and `import-only` or `qualified`) and their Terraform resources. Arrows point
from the producer to the consumer: solid for a wired output, dashed for order
only, thick orange for an edge that leaves its StackInstance
(`pinned-external`). Red marks what needs a look: `unmapped` (no kind, or
unaccounted), `split` (one resource, several objects), `shared` (an object two
Components own) and `cycle`.

- The map is the source of truth and the diagram a view of it: the same
  inputs draw the same bytes, so regroup by editing the map and drawing again.
- Resources come, unit by unit, from the best layer given, and each says
  which (`[state]`, `[ledger]`, `[module]`):
  - `--states DIR` (holding `<unit path>/terraform.tfstate`) and
    `--state UNIT=FILE`: the state's instances with their live IDs. A
    sensitive ID is left out.
  - `--ledger`: the instances of its rows. Its flags also mark the resources
    a state lists.
  - `--estate`: the resource blocks of each unit's module, when the unit has
    neither. A remote module is read from a checkout named with
    `--source-map URL=DIR`, and is otherwise named, not read.
- Every box and arrow has a short name a person can say (a Component's name,
  a resource's address, an arrow's `e-1a2b`) and an ID in its Excalidraw
  `customData`, such as `component:dev-gcp@dev/vpc`. `--json` prints the same
  structure.
- A Component's ID is the map's `id`, given at first import: its
  StackTemplate, environment and name then. It stays when the Component is
  renamed or moved. A resource's ID names its unit and address. An arrow's name
  takes more than four digits only when two arrows would share them.
- In Excalidraw each box holds one text bound to it, so a text you change
  says which box it belongs to.
- A Package is `import-only` until the map says otherwise: a `package`
  override may set `use.status: qualified`.

Editing the diagram does not change the map yet.

The ledger (`ledger.json`, written by `gtfo state` and `gtfo ledger`) has a row for every
instance of a state: converted (one row may point at several objects, and
several rows at one), deposed, in-cluster, terraform-only, gap. A composed
chart's objects carry no Terraform address; the row holds the chart and
resource ID. It reports four results apart, and `UNKNOWN` never rolls up
into a pass:

| Result | Says |
| --- | --- |
| `accounting` | every instance has a disposition |
| `mapping` | every state sits in one Component, every destination has one owning Component; one-to-many and many-to-one counted |
| `state_no_op` | the prepared render preserves the state (`UNKNOWN` until compared) |
| `live_no_op` | adoption changed nothing in the cloud (`UNKNOWN` here: it needs a cluster) |

## Tests

- `task gtfo-test`: gofmt, vet and `go test`, including the equivalence
  check of every fixture. It needs helm.
- `task gtfo-validate`: checks the fixtures on an offload VM and keeps
  each fixture's `modules.json`.
- `task gtfo-live SHAPE=shared-vpc`: runs the live proof in the
  live-test project (`GCP_PROJECT`) as `GCP_CCE_LIVE_SA`, adopting
  `krm/adopt.yaml`; the other shapes need the grants the design lists.

Each takes `FIXTURES`, the directory of root modules relative to the
repository (default `gtfo/fixtures`).

## Types with no hand-written mapping

A type that has a KRM kind and no mapping of its own is converted by the
kind's CRD schema (`internal/gtfo/bykind.go`): each configured attribute goes to
the field named for it, and what has no field is reported as a gap. Which kind a
type has comes from krm-registry's `terraform-kinds.json`. Both are embedded;
`hack/kinds.sh` refreshes them.

## Exporting an import bundle

`gtfo bundle` derives a new directory from the estate and its
[.gtfo.yaml decisions](schema/gtfo.v1.json). A bundle has a versioned
ProtoJSON manifest, file roles and SHA-256 digests. It is the file
input for the planned `bnt import` command. See the
[public contract and consumer instructions](../contracts/README.md).

```sh
go run ./cmd/gtfo bundle --estate ./live --out ./import-bundle \
  --kcc ../config-connector --states ./states --diagram
```

Use `--state UNIT=FILE` for individual states, `--source-map URL=DIR`
for local module checkouts, and `--repository HTTPS_URL` to record
the source repository. A source-only run can omit `--kcc` and the
state options. `--out` takes a new directory. Exit 1 means gtfo
wrote a draft bundle for review. Exit 2 means generation failed.

gtfo also writes `./import-bundle.intoto.json`, which records the build that
wrote the bundle ([build provenance](../contracts/README.md#build-provenance)).

The six [survey fixtures](cmd/gtfo/testdata/bundles) use the pinned
public trees and their BND-516 decision overlays. They are source-only
drafts, including the authored-stack estate awaiting generated units.
The CLI tests also build a state-backed synthetic import with a chart,
Package, stack documents and a proof. Replay the surveys into a new
directory with `gtfo/hack/bundle-fixtures.sh NEW_OUT` from the repository
root.
