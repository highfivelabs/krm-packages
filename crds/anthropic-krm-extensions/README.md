# anthropic-krm-extensions CRDs

The CRDs of the anthropic-krm-extensions kinds the `charts/anthropic`
charts render, copied from that repository so the render tests
(`hack/test.sh`) validate them with `kubeconform -strict`
(`docs/native.md`). A chart's `hfl.dev/controller-version` is the release
these match.

| File | Kind | Copied from |
| --- | --- | --- |
| `workspace.anthropic.hfl.dev_workspaces.yaml` | `Workspace` (`workspace.anthropic.hfl.dev/v1alpha1`) | `config/crds/` at `6a5d677` (release 0.1.0, 2026-12-04) |
| `workspace.anthropic.hfl.dev_workspacemembers.yaml` | `WorkspaceMember` (`workspace.anthropic.hfl.dev/v1alpha1`) | `config/crds/` at `6a5d677` (release 0.1.0, 2026-12-04) |
| `workspace.anthropic.hfl.dev_workspaceserviceaccounts.yaml` | `WorkspaceServiceAccount` (`workspace.anthropic.hfl.dev/v1alpha1`) | `config/crds/` at `6a5d677` (release 0.1.0, 2026-12-04) |
| `service.anthropic.hfl.dev_serviceaccounts.yaml` | `ServiceAccount` (`service.anthropic.hfl.dev/v1alpha1`) | `config/crds/` at `6a5d677` (release 0.1.0, 2026-12-04) |
| `spend.anthropic.hfl.dev_spendlimits.yaml` | `SpendLimit` (`spend.anthropic.hfl.dev/v1alpha1`) | `config/crds/` at `edc45d1` (2026-12-07; unchanged by BND-220's regeneration) |
| `federation.anthropic.hfl.dev_federationrules.yaml` | `FederationRule` (`federation.anthropic.hfl.dev/v1alpha1`) | `config/crds/` at `edc45d1` (2026-12-07; unchanged by BND-220's regeneration) |
