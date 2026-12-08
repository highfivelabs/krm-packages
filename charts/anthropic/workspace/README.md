# workspace

A Claude Platform workspace, its members, the service accounts its
workloads use with their keyless federation rules, and its spend limits,
as anthropic-krm-extensions objects. A native chart: no
widely used open-source Terraform module manages Anthropic organizations,
so this chart is the catalog's own (`docs/native.md`). It targets
anthropic-krm-extensions 0.2.0 (`hfl.dev/controller-version`), the first
built on krm-rest-runtime with dotted `fieldRefs` keys (BND-220).

| Values | Renders |
| --- | --- |
| `name` (or `names.workspace`), `displayColor`, `tags`, `dataResidency`, `externalKeyId` | `Workspace` |
| `members.<key>: {userId, role}` | `WorkspaceMember` per person |
| `serviceAccounts.<key>: {role, description, organizationRole}` | `ServiceAccount` named `<namePrefix>-<key>`, and its `WorkspaceServiceAccount` |
| `serviceAccounts.<key>: {role, id}` | only the `WorkspaceServiceAccount`, for an account kept elsewhere |
| `serviceAccounts.<key>.federation.<rule>: {issuerId, match, oauthScope, tokenLifetimeSeconds, description}` | `FederationRule` named `<namePrefix>-<key>-<rule>`, enabled in this workspace, acting as that account |
| `spendLimits.<period>: <amount>` | `SpendLimit` on the workspace for `daily`, `weekly` or `monthly` |

## Keyless access

A workload that has a token from an identity provider (a CI system, a
cloud's workload identity) exchanges it for an access token that acts as
one of the workspace's service accounts, with no API key to store. Each
`federation` rule names the organization's federation issuer (`issuerId`)
and what the token must match: `subjectPrefix` (a `*` at the end matches a
prefix), `audience`, exact `claims`, or a CEL `condition`; at least one.
`oauthScope` is `workspace:inference` unless set. The rule is enabled in
this workspace only, and its target account is filled from the
`ServiceAccount` the chart renders (`fieldRefs` `target.service_account_id`)
or is the `id` of an account kept elsewhere. Issuers are organization-wide
and are not made here.

## Spend limits

`spendLimits: {monthly: 500000}` caps the workspace's spend per period, in
the minor unit of the organization's billing currency (cents for USD: 500000
is $5,000.00). The organization has one limit per scope and period: a limit
that already exists for the workspace and period is taken over. Setting
workspace limits through the API is in an early-access preview at
Anthropic.

The objects use the Connection named by `connection` (default: the
namespace's `default`), whose Secret holds an Admin API key: these are
organization resources.

## Adopting

A workspace made by hand in the Console is taken over without being
recreated: set `adoptId` to its ID (and a service account's `adoptId`),
`reconcile_policy: observe` until `status.drift` is empty, then remove it
to manage. `deletion_policy: ABANDON` keeps the resources if the component
is deleted.

## Not here yet

- **Group grants.** The Admin API has no kind that grants an RBAC group a
  role on a workspace.
- **Organization-wide settings** (federation issuers, compliance,
  telemetry, webhooks, groups): once per organization, a chart of their
  own.

## Changes

- **0.3.0** (2026-12-08): `spendLimits` (`SpendLimit` per period) and `serviceAccounts.<key>.federation` (`FederationRule` per rule), wired to the workspace and account with dotted `fieldRefs` keys. Targets anthropic-krm-extensions 0.2.0 (BND-214, BND-220).
- **0.2.0** (2026-12-07): accepts `deletionPolicies` (`abandon` or `delete` by resource, keyed by its `hfl.dev/id`, overriding `deletion_policy` for that resource) and Bundt's overlay (`global.bundt.deletionPolicy: abandon`), which `lib/hfl-common` reads (BND-52). No object changes.
- **0.1.0**: the first release.
