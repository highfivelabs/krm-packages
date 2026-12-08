# Native charts

Most of the catalog ports open-source Terraform modules (Cloud Foundation
Fabric, terraform-aws-modules, Azure Verified Modules) to the clouds' own
operators. A **native chart** is one the catalog authors itself, because
no widely used module exists for its provider, and it renders the kinds of
a High Five Labs krm-extensions controller (built on krm-rest-runtime)
rather than a cloud operator's.

| Chart | Central resource | Controller |
| --- | --- | --- |
| `charts/anthropic/workspace` | a Claude Platform workspace | anthropic-krm-extensions 0.1.0 |
| `charts/openai/project` | an OpenAI project | openai-krm-extensions 0.1.0 (first release, not yet published) |

## Why not a port

On 2026-12-07 the Terraform Registry listed one module for the
`openai/openai` provider (`HappyPathway/project`, 0.0.1, 131 downloads, no
licence) and none for `anthropics/anthropic`. The registry's "openai"
modules are Azure OpenAI deployments (`azurerm`), which the Azure charts
cover. On GitHub, the one module set built on Anthropic's provider
(`cauebraz/terraform-anthropic-governance`: workspace, agent-environment
and requirements modules) had no stars and no licence, so nothing can be
ported from it. These charts are designed from the vendors' APIs instead,
with the chart conventions the catalog's composer uses
(`docs/design.md`, "Names, labels and tags"; the composer's
resource-centric charts):

- **One central resource per chart**, with the resources whose lifecycle
  is its own: a workspace's members and service accounts, a project's
  users, groups, service accounts and settings.
- **Typed collections** for the variable parts (`members.<key>`,
  `serviceAccounts.<key>`, `rateLimits.<id>`), each item an object with a
  stable Kubernetes name and `hfl.dev/id` from its key.
- **Organization-wide settings are not here.** Federation issuers,
  compliance and retention defaults, groups and roles are set once per
  organization, with a lifecycle of their own: a chart each
  (`charts/<provider>/organization`), not values on these.

## What differs from a port

- **No `upstream.yaml`.** `Chart.yaml` says `hfl.dev/kind: native`, names
  the controller (`hfl.dev/controller`) and the release the chart targets
  (`hfl.dev/controller-version`). `task upstream-check`
  (`catalogtool upstream check`) holds these.
- **Values are the chart's own**, camelCase; the fields they set are the
  vendor API's. There is no Terraform variable to mirror and nothing to
  refuse, so no `refused` list and no coverage row.
- **Helpers:** `lib/_krm.tpl` (`krm.` names), copied into each chart as
  `templates/_krm.tpl` by `hack/sync-lib.sh`. Objects name one another by
  `spec.fieldRefs` (a field filled from another object's `status.id` once
  it is Ready), so the chart renders no IDs it cannot know.
- **Schemas:** the render tests validate with `kubeconform -strict`
  against the controller's CRDs, copied into `crds/<controller>`
  (each README says from which commit and release).

## Connections

The objects use a Connection (the chart's `connection` value, default the
namespace's `default`) whose Secret holds the vendor's Admin API key:
workspaces, projects and their members are organization resources, which
an ordinary API key cannot manage. Keyless controller credentials
(workload identity federation) are BND-180.

## Fake API

`task test-fake-krm` (in `task check`, so in CI) runs each native chart's
`tests/*.values.yaml` through its controller, against the controller's
in-memory fake of the vendor's API: the `plan_on_fake` tool of the
controller repository's `cmd/mcp` (krm-rest-runtime's
`kindtest.RunManifest`), built at the commit in
`hack/krm-controllers.txt`. No cluster, no VM, no credentials. Every
object must become Ready and then delete cleanly. The calls each case makes
(method, path, query, body) must equal `tests/golden/<case>.fake.yaml`
(`UPDATE=1` rewrites them). The fake answers any body it is sent, so
reviewing that file is what shows a chart sends the right fields.
`krm.hfl.dev/adopt-id` and `reconcile-policy` are dropped first, because
the fake has nothing to adopt or observe; those objects are created
instead. Move a controller's pin with the charts' `hfl.dev/controller-version`.

## Adopting

A workspace or project made by hand before the team adopted Bundt is taken
over, not recreated: set `adoptId` (and an item's own `adoptId`), apply
with `reconcile_policy: observe` until each object's `status.drift` is
empty, then set it back to `manage`. `deletion_policy: ABANDON` keeps the
resources when the component is deleted.

## Not here yet

- **Anthropic spend limits and federation rules.** A `SpendLimit` names
  its workspace in `scope.workspace_id`, a `FederationRule` its service
  account in `target.service_account_id`: nested fields, which `fieldRefs`
  cannot fill yet (krm-rest-runtime fills top-level fields only; BND-220).
- **Live proof** needs an organization with an Admin key for each vendor.
