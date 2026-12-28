# folder

A Google Cloud folder (or an existing one) with its IAM, organization
policies, essential contacts, logging sinks, exclusions and data access
logs, PAM entitlements, tag bindings, hierarchical firewall policy
association and Autokey configuration, as Config Connector objects. A
partial port of Cloud Foundation Fabric's
[`modules/folder`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/f706bc3b6166787df01402f73a96f1de57097477/modules/folder)
at v60.0.0 (`f706bc3b`), Apache-2.0, Copyright Google LLC. Bundt Package
`gcp-folder` (`package.yaml`). Checked against Config Connector v1.160.0.

The templates for IAM, organization policies, logging and PAM are the
`project` chart's, on a `Folder` instead of a `Project`.

## Example

```yaml
parent: folders/1122334455
name: Folder name
iam:
  roles/owner: ["group:organization-admins@example.org"]
```

renders the `Folder` `Folder name` and an `IAMPartialPolicy` holding
`roles/owner` on it (`tests/golden/basic.yaml`): the module README's first
example.

## Values

The module's variables, with the same names, types and defaults.

| Variable | Renders |
| --- | --- |
| `names.folder` | not a fabric variable: the folder's display name in full, used as given (no `namePrefix`), at most 30 characters (`docs/design.md`, "Names, labels and tags") |
| `namePrefix` | not a fabric variable: an optional convenience; when set, every name the chart derives (the display name, sinks, exclusions, entitlements) starts with `<namePrefix>-`; empty changes nothing |
| `labels`, `tags` | Kubernetes labels on every object; unprefixed ones and `tags` reach the resources that take Google Cloud labels |
| `folder_create`, `name`, `parent` | the `Folder`, its display name `name`, under `parent` (`folders/N` or `organizations/N`, fabric's check); `folder_create: false` makes none |
| `id` | the existing folder (`folders/N`) everything else goes on when `folder_create` is false (fabric's check that it is set) |
| `iam`, `iam_bindings`, `iam_bindings_additive`, `iam_by_principals`, `iam_by_principals_additive`, `iam_by_principals_conditional` | the folder's IAM, as the `project` chart's: authoritative roles in one `IAMPartialPolicy`, exact bindings as `IAMBinding`s, additive ones as `IAMPolicyMember`s; conditional bindings by principal merged into bindings by role and condition title, with fabric's checks (`docs/design.md`, "IAM") |
| `contacts` | an `EssentialContactsContact` per email, in English, subscribed to its notification types (fabric's check of the types) |
| `org_policies` | an `OrgPolicyPolicy` per constraint on the folder: rules with allow, deny, enforce, conditions and parameters, `inherit_from_parent`, `reset`; a `dry_run:` key is the policy's dry-run spec |
| `firewall_policy` | a `ComputeFirewallPolicyAssociation`, `name`, of the hierarchical policy `policy` (an ID or `locations/global/firewallPolicies/<id>`) with the folder |
| `autokey_config` | a `KMSAutokeyConfig` on the folder naming the key project |
| `tag_bindings` | a `TagsTagBinding` per entry, of the tag value on the folder |
| `logging_data_access` | an `IAMAuditConfig` per service with its log types and exempted members |
| `logging_exclusions` | a `LoggingLogExclusion` per entry, described `<name> (Terraform-managed).` |
| `logging_sinks` | a `LoggingLogSink` per entry on the folder, config-connector-extensions' kind (`logging.gcp.hfl.dev/v1beta1`; Config Connector's has no `interceptChildren` and no project destination) (`include_children`, default true, `intercept_children` with type `project`, filter, exclusions, `disabled`, BigQuery partitioned tables; type `project` sends to a project, its ID or `projects/<id>`), and, with `iam` (the default), a config-connector-extensions `IAMMember` granting its writer identity (`memberFrom.logSinkRef`) fabric's role on the destination: `roles/storage.objectCreator` on a bucket, `roles/pubsub.publisher` on a topic, `roles/bigquery.dataEditor` on a dataset, `roles/logging.bucketWriter` on a log bucket's project (with fabric's condition on the bucket), `roles/logging.logWriter` on a destination project. `intercept_children` without type `project` and `include_children` stops the render with fabric's message |
| `logging_settings` | the folder's Log Router settings as config-connector-extensions' `LoggingSettings` (`logging.gcp.hfl.dev/v1beta1`; Config Connector has no kind for them), on the new folder's `Folder` object or the existing `id`: `disable_default_sink`, the CMEK key `kms_key_name` (`kmsKeyRef.external`, a key's full name) and `storage_location`; a field left null is not managed. The settings always exist, so the object is always abandoned: deleting it leaves them, as removing fabric's variable does. A `$context` lookup in `kms_key_name` is refused |
| `pam_entitlements` | a `PrivilegedAccessManagerEntitlement` per entry on the folder, as the `project` chart's |
| `deletion_protection` | `false`, the default, is accepted; `true` is refused: Config Connector's `Folder` has no `deletionProtection` (`deletion_policy: ABANDON` keeps the folder when the component is deleted) |
| `context`, `factories_config`, `asset_search` | refused, by design: Bundt replaces `$context` lookups with `${...}` expressions; a chart cannot read the caller's files (their entries go in `org_policies` and `pam_entitlements`); a search is a read at plan time, not a resource |
| `asset_feeds` | one `AssetFeed` of config-connector-extensions (`asset.gcp.hfl.dev/v1beta1`) each on the folder, its ID the key, to the Pub/Sub topic `projects/<project>/topics/<topic>`, with its content type (fabric's check), asset types and names and condition, as the `project` and `organization` charts. `billing_project` is not carried: `AssetFeed` has no field for it, and Config Connector bills the call to the project its controller is configured with |
| `service_agents_config` | with `create_agents` (the default), one `ServiceIdentity` of config-connector-extensions (`serviceusage.gcp.hfl.dev/v1beta1`) per service of `services` that has a folder-level agent in fabric's list (`service-agents.yaml`), on the folder. Fabric makes one per agent; its two OS Config agents share `osconfig.googleapis.com`, so the chart makes one per service. A service with no folder-level agent is skipped, as fabric skips it |
| `assured_workload_config`, `scc_sha_custom_modules` | refused: `AssuredWorkloadsWorkload` and `SecurityCenterManagementSecurityHealthAnalyticsCustomModule` are `v1alpha1` kinds, not ported yet |
| `iam_deny_policies` | an `IAMDenyPolicy` of config-connector-extensions (`iam.gcp.hfl.dev/v1beta1`) per entry on the folder, named by its key: `display_name`, and each rule's description, denied and exception principals and permissions and denial condition; fabric's check that a rule has a denied principal and a denied permission |
| `cloud_armor_policy` | a `ComputeOrganizationSecurityPolicyAssociation` of config-connector-extensions (`compute.gcp.hfl.dev/v1beta1`) of `policy_id` with the folder, named `name` or `folder-<number>`, as the `organization` chart does, with `excluded_projects` (`projects/<number>`). It needs an existing folder (`folder_create: false`, `id`): its `attachmentId` is the folder's number, which a new folder has only after it is made. `excluded_folders` is refused with fabric's message: folders can be excluded only from an organization's association |
| `scc_mute_configs` | refused, a gap: no kind makes a Security Command Center v2 mute config. Config Connector's and config-connector-extensions' `SecurityCenterMuteConfig` (`securitycenter.gcp.hfl.dev/v1beta1`) is the v1 API's, `folders/N/muteConfigs`, a different resource from fabric's `folders/N/locations/global/muteConfigs`; a v2 kind is config-connector-extensions' `docs/design.md` item 42 |
| `allow_alpha` | not a fabric variable. No feature of this chart needs an alpha kind since 0.3.0; the value changes nothing and is kept so components that set it still render |
| `deletion_policy` | not a fabric variable; `ABANDON` keeps the cloud resources |

## Outputs

`id` (`folders/N`: the new folder's, read from its status, else `id`),
`name` (the new folder's display name), `organization_policies_ids` and
`sink_writer_identities`, keyed as fabric keys them, and `service_agents`:
each `ServiceIdentity`'s `status.email`, keyed by its service (fabric
outputs whole agent objects keyed by agent name, with emails it computes
from the folder number; the chart outputs the email the API returns, one
per service). Not outputs: `asset_search_results`, `assured_workload` and
`scc_custom_sha_modules_ids` (their variables are refused), and fabric's
whole object (`folder`; `docs/design.md`, "Outputs").

## From Terraform

A `module "x" { source = ".../modules/folder" ... }` block's arguments
become the values unchanged, but for the refused variables above. To
adopt an existing folder, set `folder_create: false` and its `id`: the
folder itself stays outside the component, and its IAM, policies and
logging come under it (`docs/design.md`, "From Terraform").

## Differences from the module

- The description of a logging bucket sink's writer grant names the
  folder by its display name when the chart makes the folder (fabric
  writes `folders/N`, which is not known before the folder exists).

## Config Connector gaps

Found porting this module, for config-connector-extensions: `Folder` has no
`deletionProtection`; no
kind for `google_scc_v2_folder_mute_config` (config-connector-extensions'
`SecurityCenterMuteConfig` is the v1 API's)
(`docs/coverage/blocked-kinds.md`). config-connector-extensions filled
`google_folder_service_identity` (`ServiceIdentity`, 0.3.0) and
`google_logging_folder_settings` (`LoggingSettings`, 0.5.0).

## Config Connector bugs

- **Fixed: config-connector-extensions' `IAMDenyPolicy` could not be
  deleted once its `Folder` object was gone.** In the fake cloud
  (2026-11-13, run `off-catalog-1113174707-3197`, config-connector-extensions
  `3de8de68`), a deny policy on the chart's new folder became Ready, but
  when every object was deleted at once its delete failed with
  `referenced Folder catalog-folder/mock not found`: the kind resolved its
  `folderRef` again to delete. config-connector-extensions #120 (in
  `c2f0c7d2`, the pin since then) deletes by `status.externalRef`
  instead, and the deny policy is back in `tests/mock.values.yaml`
  (Tests, below).
- **An `OrgPolicyPolicy` on a `Folder` object cannot be deleted once the
  `Folder` object is gone.** In the fake cloud (2026-11-13, run
  `off-catalog-1113154153-13593`, config-connector-extensions `d54a2075`),
  deleting every object at once left the policy stuck with "Update call
  failed: referenced Folder catalog-folder/mock not found": its controller
  resolves `folderRef.name` on delete, and the cloud policy goes with the
  folder anyway. Deleting a component should therefore delete its org
  policies before the folder (or Config Connector should skip the lookup
  on delete). The fake-cloud case leaves org policies out for this reason;
  they are render-tested only.
- **Fixed: a `ServiceIdentity` on a `Folder` object could not be deleted
  once the `Folder` object was gone** (config-connector-extensions
  `81c3f9b5`, run `off-catalog-1116014618-16654`): its delete resolved
  `folderRef.name` ("Update call failed: referenced Folder
  catalog-folder/mock not found"), though Google Cloud has no call to
  delete a service identity. config-connector-extensions #141 (in
  `a65d1edb`, the pin since then) resolves nothing on delete, and the
  service agent is back in `tests/mock.values.yaml` (Tests, below).

## Upstream

Ported from Cloud Foundation Fabric's
[`modules/folder`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/folder)
at v60.0.0 (`f706bc3b`, Apache-2.0). [`upstream.yaml`](upstream.yaml) records
the repository, path, release, commit, licence and the date last synced, and
the module is listed in [`upstream/modules.yaml`](../../../upstream/modules.yaml)
with every other module the catalog tracks. To take a newer release, see
[`UPSTREAM.md`](../../../UPSTREAM.md), "Moving the pins".

## Tests

`task test CHART=folder`: render cases `basic` (fabric's README example),
`full` (every value the chart carries), `existing` (an existing folder),
`names`, `deny` (IAM deny policies) and `mock`, validated against Config Connector v1.160.0's CRD
schemas, and the refusals in `tests/*.fail.yaml`.

Applied to the fake cloud on 2026-11-13 on an offload VM (`task test-mock
MOCK_CHARTS=folder`, run `off-catalog-1113221513-5208`, at
config-connector-extensions `c2f0c7d2`): `tests/mock.values.yaml`, a
folder under an organization with an authoritative role, an additive
member, a logging exclusion and an IAM deny policy: all 5 objects Ready,
the outputs evaluated (`id` the folder's `folders/N`), all deleted, the
deny policy included (an earlier run, `off-catalog-1113174707-3197` at
`3de8de68`, left it undeleted: "Config Connector bugs"). An earlier run
with an org policy evaluated `organization_policies_ids` and left the
policy undeleted (same section). Contacts, PAM, tag bindings, the
firewall policy association and Autokey are render-tested only.

And on 2026-11-15 (0.3.0, run `off-catalog-1116014618-16654`, config-connector-extensions
`81c3f9b5`) with an asset feed and a service agent added: the folder, IAM,
exclusion, deny policy and `AssetFeed` all Ready and deleted, the
`ServiceIdentity` Ready (`service_agents` evaluated) but not deleted
("Config Connector bugs"); the case no longer sets one. The Cloud Armor
association needs a policy the case does not make, and is render-tested
only.

On 2026-11-16 (0.4.0, run `off-catalog-1116031417-15757`, config-connector-extensions
`40da91d3`) with an intercepting sink of type `project` to the mock
project added: the `LoggingLogSink` (`logging.gcp.hfl.dev`) and the
`IAMMember` granting its writer identity `roles/logging.logWriter` on the
project (`memberFrom.logSinkRef`) Ready and deleted, with all 8 objects of
the case. mockgcp makes up a writer identity for every sink and does not
model the interception itself (config-connector-extensions'
`docs/fake-cloud.md`).

On 2026-11-16 (run `off-catalog-1116041737-16616`, config-connector-extensions
`a65d1edb`) with the service agent back: the `ServiceIdentity` on the
`Folder` object Ready (`service_agents` evaluated) and deleted with
everything else at once, all 9 objects of the case.

And on 2026-11-16 (0.5.0, run `off-catalog-1116143047-24863`,
config-connector-extensions `5c223962`) with `logging_settings` added:
every object Ready and the outputs evaluated; all deleted but the
`LoggingSettings`: it resolved `folderRef.name` even to abandon, so
once the `Folder` object was gone it stuck with "referenced Folder
catalog-folder/mock not found".

And on 2026-11-16 (run `off-catalog-1116163033-14891`,
config-connector-extensions `31e1899c`, whose #148 makes a delete or an
abandon resolve no reference, for `LoggingSettings` and every other kind
that records its name) with `logging_settings` back: all 10 objects of the
case Ready, the outputs evaluated, and every object deleted at once, the
`LoggingSettings` included.

Not applied live: live runs are pending KEYLIVE (and the test provisioner's
folder, `docs/design.md`, "The test provisioner").

## Changes

- **0.6.2** (2026-12-27): two aliases of this chart in one release no longer overwrite each other's objects; names are unchanged without an alias (HFL-1922).
- **0.6.0** (2026-12-06): accepts `deletionPolicies` (`abandon` or `delete` by resource, keyed by its `hfl.dev/id`, overriding `deletion_policy` for that resource) and Bundt's overlay (`global.bundt.deletionPolicy: abandon`), which `lib/hfl-common` reads (BND-52). No object changes.
- **0.5.0** (2026-11-16): `logging_settings` renders config-connector-
  extensions' `LoggingSettings` (`logging.gcp.hfl.dev/v1beta1`, at the
  pin `5c223962`) on the folder, always abandoned. `scc_mute_configs`
  stays refused, its reason now naming config-connector-extensions' v1
  API `SecurityCenterMuteConfig`.
- **0.4.0** (2026-11-16): `logging_sinks` as config-connector-extensions'
  `LoggingLogSink` (`logging.gcp.hfl.dev/v1beta1`), taking
  `intercept_children` and type `project`; the writer identity's grant
  as its `IAMMember` (`memberFrom.logSinkRef`), with fabric's role per
  type, a `bigquery` sink's included (config-connector-extensions
  40da91d3, its #137 and #139). The sinks are new objects of another
  kind: an existing component's Config Connector sinks are deleted and
  made again under the same names unless they are abandoned first
  (`cnrm.cloud.google.com/deletion-policy: abandon`) and acquired by the
  new ones. Abandon the old `IAMPolicyMember` sink-writer grants too:
  each binds the same member and role as the `IAMMember` that replaces
  it, so pruning it unabandoned removes that grant until the `IAMMember`
  next reconciles (its resync), and the sink's writes fail meanwhile.
- **0.3.0** (2026-11-15): `asset_feeds` as config-connector-extensions'
  `AssetFeed` (`asset.gcp.hfl.dev/v1beta1`); `service_agents_config` as
  its `ServiceIdentity` (`serviceusage.gcp.hfl.dev/v1beta1`), one per
  service, and the `service_agents` output; `cloud_armor_policy` as its
  `ComputeOrganizationSecurityPolicyAssociation`
  (`compute.gcp.hfl.dev/v1beta1`) without `allow_alpha`, carrying
  `excluded_projects` (`excluded_folders` refused, as fabric refuses it).
  config-connector-extensions 81c3f9b5 (its #134, #136, #138).
- **0.2.0** (2026-11-13): `iam_deny_policies` as config-connector-extensions'
  `IAMDenyPolicy`; `cloud_armor_policy` with `allow_alpha` on an existing
  folder.
- **0.1.0** (2026-11-13): the port: the folder, its IAM, organization
  policies, contacts, logging, PAM entitlements, tag bindings, firewall
  policy association and Autokey configuration.
