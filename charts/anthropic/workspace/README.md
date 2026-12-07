# workspace

A Claude Platform workspace, its members and the service accounts its
workloads use, as anthropic-krm-extensions objects. A native chart: no
widely used open-source Terraform module manages Anthropic organizations,
so this chart is the catalog's own (`docs/native.md`). It targets
anthropic-krm-extensions 0.1.0 (`hfl.dev/controller-version`).

| Values | Renders |
| --- | --- |
| `name` (or `names.workspace`), `displayColor`, `tags`, `dataResidency`, `externalKeyId` | `Workspace` |
| `members.<key>: {userId, role}` | `WorkspaceMember` per person |
| `serviceAccounts.<key>: {role, description, organizationRole}` | `ServiceAccount` named `<namePrefix>-<key>`, and its `WorkspaceServiceAccount` |
| `serviceAccounts.<key>: {role, id}` | only the `WorkspaceServiceAccount`, for an account kept elsewhere |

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

- **Spend limits and federation rules.** A `SpendLimit` names its
  workspace in `scope.workspace_id`, and a `FederationRule` its service
  account in `target.service_account_id`: nested fields, which `fieldRefs`
  cannot fill yet (krm-rest-runtime fills top-level fields only; BND-220). They are
  added once it can.
- **Group grants.** The Admin API has no kind that grants an RBAC group a
  role on a workspace.
- **Organization-wide settings** (federation issuers, compliance,
  telemetry, webhooks, groups): once per organization, a chart of their
  own.

## Changes

- **0.2.0** (2026-12-07): accepts `deletionPolicies` (`abandon` or `delete` by resource, keyed by its `hfl.dev/id`, overriding `deletion_policy` for that resource) and Bundt's overlay (`global.bundt.forceAbandon`), which `lib/hfl-common` reads (BND-52). No object changes: renders differ only in the chart version.
- **0.1.0**: the first release.
