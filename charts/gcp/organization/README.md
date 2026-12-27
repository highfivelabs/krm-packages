# organization

An existing Google Cloud organization's IAM, custom roles, organization
policies and custom constraints, essential contacts, logging sinks,
exclusions and data access logs, PAM entitlements, tag keys and values,
network tags, tag bindings, hierarchical firewall policy association,
access levels, asset feeds, Workforce Identity Federation pools, the
Cloud Armor policy association, service agents and IAM deny policies,
and, behind `allow_alpha`, user access bindings, the Model Armor floor setting and
Security Health Analytics custom modules, as Config Connector objects. A partial port of Cloud Foundation Fabric's
[`modules/organization`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/f706bc3b6166787df01402f73a96f1de57097477/modules/organization)
at v60.0.0 (`f706bc3b`), Apache-2.0, Copyright Google LLC. Bundt Package
`gcp-organization` (`package.yaml`). Checked against Config Connector
v1.160.0.

The chart never makes an organization (nothing can): everything it renders
goes on the one `organization_id` names. The templates for IAM,
organization policies, logging and PAM are the `folder` chart's, and those
for custom roles and tags the `project` chart's, on the organization
(`organizationRef`, or an IAM `resourceRef` of kind `Organization`).

## Example

```yaml
organization_id: organizations/1122334455
iam_by_principals:
  "group:organization-admins@example.org": [roles/owner]
org_policies:
  compute.skipDefaultNetworkCreation:
    rules: [{enforce: true}]
```

renders an `IAMPartialPolicy` holding `roles/owner` on the organization and
an `OrgPolicyPolicy` enforcing the constraint. `tests/basic.values.yaml` is
the module README's first example in full (`tests/golden/basic.yaml`).

## Values

The module's variables, with the same names, types and defaults.

| Variable | Renders |
| --- | --- |
| `organization_id` | the organization everything goes on, `organizations/N` (fabric's check); required |
| `names` | not a fabric variable: the chart makes no collision-prone resource of its own, so it takes no key |
| `namePrefix` | not a fabric variable: an optional convenience; when set, the names the chart derives (sinks, exclusions, entitlements, tag keys, the firewall policy association) start with `<namePrefix>-`; custom roles and custom constraints take none (their IDs take no `-`); empty changes nothing |
| `labels` | Kubernetes labels on every object; unprefixed ones reach the resources that take Google Cloud labels |
| `iam`, `iam_bindings`, `iam_bindings_additive`, `iam_by_principals`, `iam_by_principals_additive`, `iam_by_principals_conditional` | the organization's IAM, as the `folder` chart's: authoritative roles in one `IAMPartialPolicy`, exact bindings as `IAMBinding`s, additive ones as `IAMPolicyMember`s; conditional bindings by principal merged into bindings by role and condition title, with fabric's checks (`docs/design.md`, "IAM") |
| `custom_roles` | an `IAMCustomRole` per entry on the organization (the `cnrm.cloud.google.com/organization-id` annotation), its ID the key, titled `Custom role <key>` and described `Terraform-managed.` unless given; fabric's check of the stage |
| `contacts` | an `EssentialContactsContact` per email, in English, subscribed to its notification types (fabric's check of the types) |
| `org_policies` | an `OrgPolicyPolicy` per constraint on the organization: rules with allow, deny, enforce, conditions and parameters, `inherit_from_parent`, `reset`; a `dry_run:` key is the policy's dry-run spec |
| `org_policy_custom_constraints` | an `OrgPolicyCustomConstraint` per entry, named by its key (`custom.<name>`), with its resource and method types, condition, action, display name and description |
| `firewall_policy` | a `ComputeFirewallPolicyAssociation`, `name`, of the hierarchical policy `policy` (an ID or `locations/global/firewallPolicies/<id>`) with the organization |
| `tags` | a map value: fabric's tag key, one `TagsTagKey` on the organization (unless it has an `id`; its short name takes the `namePrefix`) and one `TagsTagValue` per value (unless it has an `id`), each with its IAM as the module-level IAM variables; `allowed_values_regex` and IAM conditions are refused (no such field; tag keys and values take no conditions). A string value: a cloud label on every object (the catalog's `tags`) |
| `network_tags` | the same, as tag keys with purpose `GCE_FIREWALL` on the network (`<project>/<vpc>`, or `ALL`; fabric's check) |
| `tags_config` | `ignore_iam` skips the tag keys' and values' IAM; `force_context_ids` is refused (Bundt replaces `$context` ids) |
| `tag_bindings` | a `TagsTagBinding` per entry, of the tag value on the organization |
| `logging_data_access` | an `IAMAuditConfig` per service with its log types and exempted members |
| `logging_exclusions` | a `LoggingLogExclusion` per entry, described `<name> (Terraform-managed).` |
| `logging_sinks` | a `LoggingLogSink` per entry on the organization, config-connector-extensions' kind (`logging.gcp.hfl.dev/v1beta1`; Config Connector's has no `interceptChildren` and no project destination) (type `logging` by default, `include_children`, default true, `intercept_children` with type `project`, filter, exclusions, `disabled`, BigQuery partitioned tables; type `project` sends to a project, its ID or `projects/<id>`), and, with `iam` (the default), a config-connector-extensions `IAMMember` granting its writer identity (`memberFrom.logSinkRef`) fabric's role on the destination: `roles/storage.objectCreator` on a bucket, `roles/pubsub.publisher` on a topic, `roles/bigquery.dataEditor` on a dataset, `roles/logging.bucketWriter` on a log bucket's project (with fabric's condition on the bucket), `roles/logging.logWriter` on a destination project. `intercept_children` without type `project` and `include_children` stops the render with fabric's message |
| `logging_settings` | the organization's Log Router settings as config-connector-extensions' `LoggingSettings` (`logging.gcp.hfl.dev/v1beta1`; Config Connector has no kind for them): `disable_default_sink`, the CMEK key `kms_key_name` (`kmsKeyRef.external`, a key's full name) and `storage_location`; a field left null is not managed. The settings always exist, so the object is always abandoned: deleting it leaves them, as removing fabric's variable does. A `$context` lookup in `kms_key_name` or `storage_location` is refused |
| `pam_entitlements` | a `PrivilegedAccessManagerEntitlement` per entry on the organization, as the `folder` chart's |
| `access_policy`, `access_levels` | a basic `AccessContextManagerAccessLevel` per entry in the access policy `access_policy` (its number), named by its key (with a `namePrefix`, `<namePrefix>_<key>`, hyphens as underscores), titled by its title or key, with its combining function and conditions: device policy, IP subnetworks, members (users and service accounts, fabric's check), `negate`, regions, required access levels (another level's resource name, or `$access_levels:<key>` for one of this chart's); fabric's checks of the combining function, encryption statuses and management levels. A condition's `vpc_subnets` is refused (`AccessContextManagerAccessLevel` has no `vpcNetworkSources`) |
| `asset_feeds` | an `AssetFeed` of config-connector-extensions (`asset.gcp.hfl.dev/v1beta1`, as the `project` and `folder` charts) per entry on the organization, its ID the key, to the Pub/Sub topic `projects/<project>/topics/<topic>`, with its content type (fabric's check), asset types and names and condition. `billing_project` is not carried ("Differences from the module") |
| `workforce_identity_pools` | an `IAMWorkforcePool` per entry on the organization (location `global`, its ID the key) and an `IAMWorkforcePoolProvider` per provider: attribute condition and mapping (on fabric's `azuread` or `okta` template when named), `disabled`, and an OIDC (issuer, client ID, JWKS, web SSO config) or SAML identity provider, with fabric's checks. Refused: `access_restrictions` (`IAMWorkforcePool` has none); a provider's `detailed_audit_logging: true`, `scim_usage` and `oauth2_client_config` (`IAMWorkforcePoolProvider` has none); `scim_tenant` (no kind); an OIDC `client_secret` (its value would be in the rendered manifest, and `path` names a file on the caller's machine) |
| `allow_alpha` | not a fabric variable: `true` accepts the variables below that need a `v1alpha1` Config Connector kind (`docs/design.md`, "Alpha kinds"); without it they stop the render, naming the kind |
| `iam_deny_policies` | an `IAMDenyPolicy` of config-connector-extensions (`iam.gcp.hfl.dev/v1beta1`, as the `folder` and `project` charts; Config Connector's own is `v1alpha1`) per entry on the organization, its ID the key (it takes the `namePrefix`), with its display name and rules: denied and exception principals and permissions, denial condition; fabric's check that each rule denies a principal and a permission |
| `cloud_armor_policy` | a `ComputeOrganizationSecurityPolicyAssociation` of config-connector-extensions (`compute.gcp.hfl.dev/v1beta1`) of the hierarchical Cloud Armor policy `policy_id` with the organization, named `name` or `organization-<id>`, with `excluded_folders` (`folders/N`) and `excluded_projects` (`projects/<number>`) |
| `service_agents_config` | with `create_agents` (the default), one `ServiceIdentity` of config-connector-extensions (`serviceusage.gcp.hfl.dev/v1beta1`) per service of `services` that has an organization-level agent in fabric's list (`service-agents.yaml`), on the organization. Fabric makes one per agent; several of its agents share a service (`securitycenter.googleapis.com` has four), so the chart makes one per service. A service with no organization-level agent is skipped, as fabric skips it |
| `context_aware_access_bindings` | alpha: an `AccessContextManagerGCPUserAccessBinding` per entry, binding the group `group_key` to its access levels (resource names, or `$access_levels:<key>` for this chart's level in `access_policy`); `scoped_access_settings` is refused (no such field) |
| `model_armor_floor_setting` | alpha: the organization's `ModelArmorFloorSetting` (location `global`), as fabric builds it: enforcement (default true), malicious URI, prompt injection and jailbreak, responsible AI and sensitive data filters, multi-language detection; fabric's checks, and its refusal of `integrated_services` on an organization. The floor setting always exists, so the object is always abandoned: deleting it leaves the setting, as removing fabric's variable does |
| `scc_sha_custom_modules` | alpha: a `SecurityCenterManagementSecurityHealthAnalyticsCustomModule` per entry (location `global`), its display name the key, with its predicate, resource types, description, recommendation, severity and enablement state (default `ENABLED`) |
| `context`, `factories_config`, `asset_search` | refused, by design: Bundt replaces `$context` lookups with `${...}` expressions; a chart cannot read the caller's files (their entries go in `custom_roles`, `org_policies`, `org_policy_custom_constraints`, `pam_entitlements` and `tags`); a search is a read at plan time, not a resource |
| `scc_mute_configs` | refused, a gap: no kind makes a Security Command Center v2 mute config. Config Connector's and config-connector-extensions' `SecurityCenterMuteConfig` (`securitycenter.gcp.hfl.dev/v1beta1`) is the v1 API's, `organizations/N/muteConfigs`, a different resource from fabric's `organizations/N/locations/global/muteConfigs`; a v2 kind is config-connector-extensions' `docs/design.md` item 42 |
| `deletion_policy` | not a fabric variable; `ABANDON` keeps the cloud resources |

## Outputs

`id` and `organization_id` (`organization_id` as given),
`custom_constraint_ids` (`organizations/N/customConstraints/<name>`),
`custom_role_id` (`organizations/N/roles/<id>`),
`organization_policies_ids`, `sink_writer_identities`, and `tag_keys`,
`tag_values`, `network_tag_keys` and `network_tag_values` (each new key's
or value's `tagKeys/N` or `tagValues/N`), `workforce_identity_pool_ids`
and `workforce_identity_provider_names` (`locations/global/workforcePools/...`),
keyed as fabric keys them, and `service_agents`: each `ServiceIdentity`'s
`status.email`, keyed by its service (fabric outputs whole agent objects
keyed by agent name, with emails it computes from the organization number;
the chart outputs the email the API returns, one per service), and `logging_identities`: `kms` and `logging`, the Log
Router's service accounts from the `LoggingSettings`' status, both null
without `logging_settings`, as fabric's. Not
outputs: `asset_search_results`, `scc_mute_configs`
and `scim_tenants` (their variables are refused),
`scc_custom_sha_modules_ids` (Google Cloud assigns a module's ID, and the
alpha kind does not report it), and fabric's whole objects
(`access_levels`, `context_aware_access_bindings`, `custom_roles`,
`logging_sinks`, `workforce_identity_providers`; `docs/design.md`,
"Outputs").

## From Terraform

A `module "x" { source = ".../modules/organization" ... }` block's
arguments become the values unchanged, but for the refused variables
above. The organization itself is never under the component: only what the
chart renders on it.

## Differences from the module

- fabric orders an organization policy after the custom constraints and tag
  keys of the same call (`depends_on`); Config Connector retries a policy
  on a constraint that does not exist yet until it does, so the chart has
  no order to keep.
- An asset feed's `billing_project` is not carried: `AssetFeed` has no
  field for it, and Config Connector bills the Cloud Asset API call to the
  billing project its controller is configured with (with none, a feed on
  an organization may be refused for want of a quota project).

## Config Connector gaps

Found porting this module, for config-connector-extensions:
`TagsTagKey` has no
`allowedValuesRegex`; `AccessContextManagerAccessLevel` has no
`vpcNetworkSources`; `IAMWorkforcePool` has no `accessRestrictions`;
`IAMWorkforcePoolProvider` has no `detailedAuditLogging`, `scimUsage` or
OAuth 2.0 client attributes; `AssetFeed` has no billing project;
`AccessContextManagerGCPUserAccessBinding` has no scoped access
settings; no kinds
for `google_scc_v2_organization_mute_config` (config-connector-extensions'
`SecurityCenterMuteConfig` is the v1 API's) or
`google_iam_workforce_pool_provider_scim_tenant`
(`docs/coverage/blocked-kinds.md`). config-connector-extensions'
`ComputeOrganizationSecurityPolicyAssociation` (with the exclusions) and
`ServiceIdentity` (an organization's) filled two of them (0.4.0), and its
`LoggingSettings` `google_logging_organization_settings` (0.7.0).

## Config Connector bugs

- **An `OrgPolicyPolicy` cannot be deleted once the object its parent
  reference names is gone** (the `folder` chart's README, "Config Connector
  bugs"): its controller resolves the reference on delete. This chart's
  policies name the organization by `organizationRef.external`, which is
  never a Kubernetes object, so they do not hit it; but a policy on a
  custom constraint the same component makes still needs the constraint
  until the policy is gone. No test here depends on the order Config
  Connector deletes objects in.

## Upstream

Ported from Cloud Foundation Fabric's
[`modules/organization`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/organization)
at v60.0.0 (`f706bc3b`, Apache-2.0). [`upstream.yaml`](upstream.yaml) records
the repository, path, release, commit, licence and the date last synced, and
the module is listed in [`upstream/modules.yaml`](../../../upstream/modules.yaml)
with every other module the catalog tracks. To take a newer release, see
[`UPSTREAM.md`](../../../UPSTREAM.md), "Moving the pins".

## Tests

`task test CHART=organization`: render cases `basic`, `iam-bpc`,
`custom-constraints`, `tags`, `logging`, `pam`, `workforce`,
`access-levels` and `alpha` (the module README's
examples, less what the chart refuses), `alpha-defaults` (the alpha parts
with fabric's defaults), `cloud-armor` (the Cloud Armor association and
service agents without `allow_alpha`), `service-agents-off`
(`create_agents: false`), `full` (every value the chart carries), `names`
and `mock`, validated against Config Connector
v1.160.0's CRD schemas, and the refusals in `tests/*.fail.yaml`.
The alpha parts are render-tested only, against their `v1alpha1` schemas.

Applied to the fake cloud on 2026-11-13 on an offload VM (`task test-mock
MOCK_CHARTS=organization`, run `off-catalog-1113170855-30420`, at
config-connector-extensions `d54a2075`): `tests/mock.values.yaml`, on a
fake organization ID, with an authoritative role, an additive member, a
custom role, a custom constraint and an organization policy, a tag key
with a value and a logging exclusion: all 8 objects Ready, the outputs
evaluated (`custom_constraint_ids`, `custom_role_id`,
`organization_policies_ids`, `tag_keys` and `tag_values`), all deleted.
The run before it (`off-catalog-1113165419-19612`) found that an IAM
`resourceRef` to the organization needs its `apiVersion`, now set. Not
applied: contacts (mockgcp's essential contacts take only a project
parent), PAM, the firewall policy association and tag bindings,
render-tested only.

On 2026-11-15 (0.4.0, run `off-catalog-1116014618-16654`, config-connector-extensions
`81c3f9b5`) with an asset feed and a service agent added: all 10 objects
Ready and deleted, `service_agents` evaluated. The Cloud Armor association
needs a policy the case does not make, and is render-tested only.

On 2026-11-16 (0.5.0, run `off-catalog-1116031417-15757`, config-connector-extensions
`40da91d3`) with an intercepting sink of type `project` to the mock
project added: the `LoggingLogSink` (`logging.gcp.hfl.dev`) and the
`IAMMember` granting its writer identity `roles/logging.logWriter` on the
project (`memberFrom.logSinkRef`) Ready and deleted, with all 11 objects of
the case. mockgcp makes up a writer identity for every sink and does not
model the interception itself (config-connector-extensions'
`docs/fake-cloud.md`).

On 2026-11-16 (0.6.0, run `off-catalog-1116041737-16616`, config-connector-extensions
`a65d1edb`) with an IAM deny policy added: config-connector-extensions'
`IAMDenyPolicy` (`iam.gcp.hfl.dev`) on the organization Ready and deleted,
with all 13 objects of the case.

And on 2026-11-16 (0.7.0, run `off-catalog-1116143047-24863`,
config-connector-extensions `5c223962`) with `logging_settings` added
(config-connector-extensions' `LoggingSettings`): all 14 objects Ready,
the outputs evaluated (`logging_identities.kms` the organization's Log
Router service account; mockgcp returns no `loggingServiceAccountId`, so
`logging` was null), all deleted.

Not applied live: live runs are pending KEYLIVE, and a live run needs an
organization the test identity may change (nothing can create one).

## Changes

- **0.8.2** (2026-12-27): two aliases of this chart in one release no longer overwrite each other's objects; names are unchanged without an alias (HFL-1922).
- **0.8.0** (2026-12-06): accepts `deletionPolicies` (`abandon` or `delete` by resource, keyed by its `hfl.dev/id`, overriding `deletion_policy` for that resource) and Bundt's overlay (`global.bundt.deletionPolicy: abandon`), which `lib/hfl-common` reads (BND-52). No object changes.
- **0.7.0** (2026-11-16): `logging_settings` renders config-connector-
  extensions' `LoggingSettings` (`logging.gcp.hfl.dev/v1beta1`, at the
  pin `5c223962`) on the organization, always abandoned, and the
  `logging_identities` output reads its status. `scc_mute_configs` stays
  refused, its reason now naming config-connector-extensions' v1 API
  `SecurityCenterMuteConfig`.
- **0.6.0** (2026-11-16): `iam_deny_policies` render config-connector-
  extensions' `IAMDenyPolicy` (`iam.gcp.hfl.dev/v1beta1`), as the
  `folder` and `project` charts do, and no longer need `allow_alpha`.
  The policies are new objects of another kind under the same names: an
  existing component's alpha `IAMDenyPolicy` objects are deleted, and
  their deny policies with them, unless they are abandoned first
  (`cnrm.cloud.google.com/deletion-policy: abandon`); the new objects
  then acquire the policies by name.
- **0.5.0** (2026-11-16): `logging_sinks` as config-connector-extensions'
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
- **0.4.0** (2026-11-15): `asset_feeds` render config-connector-extensions'
  `AssetFeed` (`asset.gcp.hfl.dev/v1beta1`, its #134);
  `cloud_armor_policy` its `ComputeOrganizationSecurityPolicyAssociation`
  (`compute.gcp.hfl.dev/v1beta1`, its #136) without `allow_alpha`, with
  `excluded_folders` and `excluded_projects`; `service_agents_config` its
  `ServiceIdentity` (`serviceusage.gcp.hfl.dev/v1beta1`, its #138), one
  per service, and the `service_agents` output. config-connector-extensions
  81c3f9b5.
- **0.3.0** (2026-11-13): behind `allow_alpha`, IAM deny policies, the
  Cloud Armor policy association, user access bindings, the Model Armor
  floor setting and Security Health Analytics custom modules;
  `scc_mute_configs` is a gap (Config Connector's mute config is the v1
  API's).
- **0.2.0** (2026-11-13): access levels (`access_policy`,
  `access_levels`), asset feeds and Workforce Identity Federation pools
  and providers; the `workforce_identity_pool_ids` and
  `workforce_identity_provider_names` outputs.
- **0.1.0** (2026-11-13): the port: the organization's IAM, custom roles,
  organization policies and custom constraints, contacts, logging, PAM
  entitlements, tag keys, network tags, tag bindings and firewall policy
  association.
