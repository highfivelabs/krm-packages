# openai-krm-extensions CRDs

The CRDs of the openai-krm-extensions kinds the `charts/openai` charts
render, copied from that repository so the render tests (`hack/test.sh`)
validate them with `kubeconform -strict` (`docs/native.md`). A chart's
`hfl.dev/controller-version` is the release these match: 0.1.0, the first,
is built from `11d8129` and not yet published.

| File | Kind | Copied from |
| --- | --- | --- |
| `project.openai.hfl.dev_projectdataretentions.yaml` | `ProjectDataRetention` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectgroups.yaml` | `ProjectGroup` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projecthostedtoolpermissionses.yaml` | `ProjectHostedToolPermissions` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectmodelpermissionses.yaml` | `ProjectModelPermissions` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectratelimits.yaml` | `ProjectRateLimit` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projects.yaml` | `Project` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectserviceaccounts.yaml` | `ProjectServiceAccount` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectspendalerts.yaml` | `ProjectSpendAlert` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectspendlimits.yaml` | `ProjectSpendLimit` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
| `project.openai.hfl.dev_projectusers.yaml` | `ProjectUser` (`project.openai.hfl.dev/v1alpha1`) | `config/crds/` at `11d8129` (2026-12-07) |
