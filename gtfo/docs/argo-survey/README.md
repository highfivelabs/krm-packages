# Argo CD and Kargo example repositories and the proposed gtfo mapping

This survey reads nine public repositories that organizations copy when they
set up Argo CD or Kargo, and tests the proposed Argo CD mapping against what
each one contains. It is a source-only read of the pinned commits: no repo was
run, rendered or applied, and no Argo CD API was queried. Where a pattern needs
a live API or a render to resolve, the entry says so. BND-539 feeds the Argo CD off-ramp that writes the same import bundle as the Terraform
path ([BND-495](https://github.com/highfivelabs/krm-packages/pull/320)).

The mapping under test (decided as a proposal by Brandon, 2026-12-15):

| Argo CD / Kargo source | Bundt target |
| --- | --- |
| App-of-apps chart or ApplicationSet | StackTemplate |
| One environment's instance of it | StackInstance |
| Charts and sources an Application points at | Packages |
| Each rendered Application | a Component inside the StackTemplate |
| Destination cluster | Environment, plus a cluster pin or pool |
| Generator output (one element per cluster, directory, list item) | one StackInstance per generated environment |
| Sync waves and hooks | value references, optional `dependsOn` |
| AppProject limits | Policies and team boundaries |
| Handover | adopt the live objects, then delete the Application without cascading |

Stars and license are as the GitHub API reported them on 2026-12-15. "None
detected" means the repository has no license file and GitHub shows no
license, so reuse terms are unstated. Repos are pinned to the commit read.

| Repository | License | Stars · last push | Patterns it shows |
| --- | --- | ---: | --- |
| [argoproj/argocd-example-apps](https://github.com/argoproj/argocd-example-apps/tree/8088f4c0d970abb09e250248cc97e35623447cb5) | None detected | 2,221 · 2026-05-19 | App-of-apps as a Helm chart; list, cluster, git, matrix, merge, pull-request generators; RollingSync; any-namespace team Applications; sync waves and hooks; Helm, Kustomize, Jsonnet and plugin sources |
| [argoproj/argo-cd `applicationset/examples`](https://github.com/argoproj/argo-cd/tree/f9348f1540d1ef63b262e8017a0acc312c9bab33/applicationset/examples) | Apache-2.0 | 24,821 · 2026-12-15 | Matrix of git directories × clusters, list × git, list × list, nested matrix with union; git directory and file discovery; cluster decision resource |
| [akuity/kargo-simple](https://github.com/akuity/kargo-simple/tree/26bae71e564ae534a0c37eaccc700388fdcd2428) | None detected | 14 · 2025-11-20 | Kargo Project, Warehouse, three Stages, one shared PromotionTask; Kustomize `env/<stage>` overlays; no Argo CD |
| [akuity/kargo-advanced](https://github.com/akuity/kargo-advanced/tree/7de9a099297025d5e2033ff44030e244ea180e8f) | None detected | 19 · 2025-02-25 | Eight-Stage fan-out and fan-in with verification; git-directory ApplicationSet per Stage; AppProject; rendered-branch promotion |
| [kostis-codefresh/gitops-environment-promotion](https://github.com/kostis-codefresh/gitops-environment-promotion/tree/f65e4801b6de0d5a3a2d35913fb665fba03d4ce0) | None detected | 335 · 2026-03-05 | Kustomize base + components ("variants") composed into 11 environments; no Argo CD objects |
| [codefresh-contrib/gitops-certification-examples](https://github.com/codefresh-contrib/gitops-certification-examples/tree/b2212aae5034c09173f51607b763dae6b9d498a7) | None detected | 302 · 2025-03-26 | Parent Application over a directory of Applications; Helm chart with per-environment values files; Kustomize base + overlays; Rollouts; sealed secrets |
| [redhat-cop/gitops-standards-repo-template](https://github.com/redhat-cop/gitops-standards-repo-template/tree/d655bfd6c3adde41feff75cafbfb4af23dc5c101) | Apache-2.0 | 38 · 2025-05-29 | Helm chart that emits Applications and AppProjects, inflated by Kustomize; `clusters/` composed from `groups/` and `components/`; root Application per cluster |
| [gnunn-gitops/cluster-config](https://github.com/gnunn-gitops/cluster-config/tree/82a8b34a65dfda17635fda7e826ccf5757e2e721) | None detected | 103 · 2026-01-02 | The same chart pattern at scale; global AppProject with blacklists; git-directory ApplicationSet for tenants; per-cluster overlays |
| [gitops-bridge-dev/gitops-bridge](https://github.com/gitops-bridge-dev/gitops-bridge/tree/cac900a22e6b82fd011f0f5f94dc35a1614cf24d) | Apache-2.0 | 690 · 2024-08-08 | Cluster-generator ApplicationSet driven by annotations that Terraform, Pulumi or eksctl write onto the cluster secret; hub-spoke and distributed variants |

`akuity/kargo` itself (Apache-2.0, 3,858 stars, active 2026-12-15) holds the
Kargo API and docs rather than a blueprint, so it is a schema source for the
Kargo kinds and not a row above.

## What each repository shows and how it maps

### argoproj/argocd-example-apps

- **Shape.** The `apps/` chart takes a `values.yaml` list of 19 entries (15
  sample apps and four any-namespace team entries) and renders one
  Application each from a single `config.spec.source` repo and revision. All
  19 target the in-cluster server. Each Application sets `CreateNamespace`,
  `prune` and `selfHeal` and carries the resources finalizer. Source tools vary
  per entry: Helm release name, Jsonnet, three config-management plugins.
  `applicationset/` holds one file per generator. `sync-waves/` annotates resources
  with waves 1 and 2; `pre-post-sync/` holds hook Jobs, the PreSync one with a
  delete-on-success policy.
- **Mapping.** The `apps` chart is a StackTemplate with 19 Components, one
  Package per distinct source path, and a single StackInstance on an
  Environment for the in-cluster server. The `matrix` and `progressive-sync`
  ApplicationSets (2 × 1 and 3 × 2 elements) give one StackInstance per
  generated element, each with the same Component.
- **Gaps.**
  - The Applications are produced by Helm at sync time, so the live Argo CD
    API shows 19 Applications but not the chart that made them. Recovering the
    template needs the repo, as the brief expects.
  - RollingSync steps (`maxUpdate` of 0 and 10%, reverse deletion order) have
    no value-reference or `dependsOn` equivalent. They are rollout ordering
    between instances.
  - The `app-any-ns-invalid` entry pairs a project with a destination
    namespace it does not permit; an importer sees a live Application that
    Argo CD rejects.
  - Plugin sources (`kasane`, `nix`, `kustomized-helm`) have no Package type
    that records a plugin name.
  - No license is declared.

### argoproj/argo-cd `applicationset/examples`

- **Shape.** Matrix generators combine a git directory scan of
  `cluster-addons/*` with the cluster list, one Application per directory per
  cluster, and name the AppProject from the cluster secret's `environment`
  label. Other examples cover list × git, list × list, and a matrix nested
  with a union. `git-generator-files-discovery` reads per-environment
  `config.json` files from `cluster-config/<team>/<env>/`.
- **Mapping.** A directory × cluster matrix gives one StackTemplate whose
  Components are the directories, and one StackInstance per cluster. The
  `config.json` files are the clearest case of intent that lives only in Git:
  the live API shows the generated Applications and not the file that held
  their parameters.
- **Gaps.**
  - The AppProject name is computed from a cluster label, so the project is a
    function of the Environment. A fixed Policy per Environment cannot
    express that without a lookup.
  - Template fields appear as both `{{name}}` and Go-template `{{.name}}`
    forms; each example exists twice (`-fasttemplate`). An importer must
    handle both syntaxes.
  - The cluster decision resource generator reads a Kubernetes object chosen
    at runtime. A source-only read cannot enumerate its output.

### akuity/kargo-simple

- **Shape.** One Project, one Warehouse subscribing to an image by semver, and
  three Stages (`dev` takes Freight directly; `staging` and `prod` take it
  from the Stage before). One PromotionTask `promote` clones, sets the image
  in `env/<stage>/kustomization.yaml`, commits, and pushes either to the
  branch or through an opened pull request when `openpr` is true. The
  `argocd-update` step is present but commented out.
- **Mapping.** The three overlays are three StackInstances of one template
  (Component: guestbook, Package: `base`). The image tag in each overlay's
  `images` block is the instance's value.
- **Gaps.**
  - Warehouse, Freight and Stage ordering describe how a version moves
    between instances, not what an instance is. Nothing in the mapping holds
    them.
  - The Project carries a sync-wave `-1` annotation so the namespace exists
    before Stages; that wave is Argo CD ordering for a Kargo object.

### akuity/kargo-advanced

- **Shape.** One Warehouse subscribing to an image (semver filter) and the
  repo's `main` branch. Eight Stages: `dev` direct, `staging` after it, two
  A/B Stages after `staging` that run a web-metric AnalysisTemplate with a
  per-Stage argument, `prod` taking Freight from both A/B Stages, then
  `prod-west`, `prod-central` and `prod-east` after `prod`. The PromotionTask
  uses the rendered-branch pattern: it clears `env/<stage>` branch, builds
  the Kustomize overlay into it, pushes, then calls `argocd-update`. One
  ApplicationSet scans `env/*` directories and points each Application at the
  `env/<name>` branch, annotated with the authorized Kargo Stage. One
  AppProject restricts sources to this repo, destinations to `guestbook-*`
  namespaces, and cluster resources to Namespace.
- **Mapping.** The ApplicationSet is the StackTemplate, and its git-directory
  generator yields eight StackInstances. The AppProject becomes a Policy on
  the sources and namespaces those instances may use.
- **Gaps.**
  - Each Application tracks a branch that Kargo writes, so the source
    revision is an output of a pipeline, not an input. Reading the repo at
    `main` finds overlays whose rendered output is on other branches.
  - The `authorized-stage` annotation couples an Application to a Stage.
    After handover that coupling has no meaning in Bundt unless the pipeline
    is also moved.
  - Fan-in (`prod` needs both A/B Stages) and verification via an analysis
    template have no mapping.
  - Destination namespaces are wildcard-matched, not enumerated.

### kostis-codefresh/gitops-environment-promotion

- **Shape.** `base/` plus five variant Components (`prod`, `non-prod`, `eu`,
  `us`, `asia`) composed into 11 `envs/` directories such as `prod-eu` and
  `load-gpu`. Each environment adds three or four patch files (deployment,
  version, settings, and replicas where it has them) and a name prefix. There are no Argo CD objects in the
  tree.
- **Mapping.** One StackTemplate with one Component, eleven StackInstances.
  Which variants an environment composes is its position along two axes
  (stage, region). The patches become per-instance values.
- **Gaps.**
  - Without Applications there is nothing for the live API to report. This
    repo is only useful as the Git half of the brief ("also reads that repo").
  - Kustomize Components compose by overlap: the same field can be patched by
    a variant and by the environment. Mapping to Bundt values needs an
    effective-value render, not a file diff.
  - The README's example patch holds literal credential values, which a
    value import must not carry into a bundle.

### codefresh-contrib/gitops-certification-examples

- **Shape.** `declarative/parent-app` is one Application whose path holds
  three Application manifests (`multiple-apps`), for example `demo-app1`
  targets namespace `demo1` with `CreateNamespace`. `helm-apps/many-envs-chart` is a chart with
  `common-values`, `staging-values` and `prod-values`. `kustomize-apps` has a
  base and two overlays. Also canary and blue-green Rollouts, a sealed-secrets
  controller and encrypted manifests.
- **Mapping.** `parent-app` is the app-of-apps shape without Helm: a
  StackTemplate of three Components, one instance. `many-envs-chart` is one
  Package with two StackInstances that differ by values file.
- **Gaps.**
  - Rollout and analysis kinds are workload objects, so they would be Package
    content, not mapping targets.
  - Sealed secrets mean the Git repo holds ciphertext that only the live
    controller can decrypt. Adopting the live Secret is possible; recovering
    intent from Git is not.
  - No license is declared.

### redhat-cop/gitops-standards-repo-template

- **Shape.** The Helm chart `argocd-app-of-app` emits an Application per entry
  of `applications:` and an AppProject per entry of `projects:`, with defaults
  and per-entry overrides for labels, annotations, finalizers, sync policy,
  retry and ignore-differences. Kustomize inflates the chart from `values.yaml`
  at each of four levels: `components/` (workload bases), `groups/` (`all`,
  `prod`, `non-prod`, `geo-east`, `geo-west`), `clusters/` (five clusters,
  each composing groups), and `.bootstrap/` (one root Application per cluster
  with the cluster name substituted into its path). AppProject roles map OIDC
  groups to Argo CD policies.
- **Mapping.** A cluster directory is a StackInstance on that cluster's
  Environment; the groups it composes define the StackTemplate; each emitted
  Application is a Component. Groups shared across clusters are the template
  boundary.
- **Gaps.**
  - Rendering needs `kustomize build --enable-helm`; the live Applications
    show only the result. The chart, its values and the layering exist only
    in Git.
  - Sync waves are set as annotations on the applications in the example
    values, which is the `dependsOn` question below.
  - AppProject roles bind to group names and policy strings. Bundt Teams can
    take the groups; the policy strings (`applications, sync, <project>/*`)
    have no equivalent.

### gnunn-gitops/cluster-config

- **Shape.** The same chart, with 394 files across `bootstrap/`,
  `clusters/overlays/<cluster>`, `components/` (one directory per operator or
  configuration base) and `tenants/`. `bootstrap/base/values.yaml` defines the
  `cluster-config` AppProject, and the bootstrap overlays (local, remote, a
  hub variant, an `sno` component) change it per cluster type. A
  `global` AppProject blacklists every cluster-scoped kind and a list of
  namespace-scoped kinds: Namespace, ResourceQuota, LimitRange and several
  OpenShift and storage API groups. An ApplicationSet scans `tenants/**/base` and emits
  `tenant-<name>` Applications with `preserveResourcesOnDeletion`. A Kyverno
  policy file is named for preventing Applications in the `default` project. The tenants README
  reads "WIP, changing to new system".
- **Mapping.** Tenants are the clearest StackInstance candidates: one
  directory, one instance, a shared template. The `global` project's
  blacklists become a Policy denying kinds; the Kyverno file is an existing
  rule of the same kind.
- **Gaps.**
  - A project that denies kinds is a platform constraint on what Applications
    may create. The proposal maps AppProject limits to Policies, but this is
    a deny-list over API groups and kinds, which needs a Policy that matches
    on kind, not only on team.
  - `preserveResourcesOnDeletion` is the closest thing in the survey to the
    non-cascading handover step, set by the generator itself.
  - Cluster-specific overlays patch the chart's own values per cluster, so a
    cluster's effective template differs from its neighbors'.
  - No license is declared.

### gitops-bridge-dev/gitops-bridge

- **Shape.** Each `iac/terraform/examples/eks/<case>/` directory has a
  `bootstrap/addons.yaml` and `workloads.yaml`. Both are ApplicationSets over
  the cluster generator: addons exclude the in-cluster entry and take
  `repoURL`, base path, path and revision from annotations on the cluster
  secret (`addons_repo_url`, `addons_repo_path`, and so on), with
  `preserveResourcesOnDeletion` set. The example IaC under `iac/` sets those annotations; Pulumi,
  eksctl and several other tools have directories there too, most holding
  only `.keep`. Multi-cluster examples include `distributed` and `hub-spoke-irsa`.
  Last push was 2024-08-08.
- **Mapping.** One addons StackTemplate, one StackInstance per registered
  cluster. The annotations are the instance's values and are the only link
  between the cloud tool that made the cluster and the GitOps layer.
- **Gaps.**
  - Instance values come from cluster-secret annotations, which the Argo CD
    API returns for a cluster but a Git read never sees.
  - This is the one survey repo where a Terraform state and an Argo CD
    installation describe the same cluster. The Terraform import and this
    importer would both claim it; the bundle needs one owner.
  - The source path is itself an annotation value, so two clusters can use
    different template content from the same ApplicationSet.

## Gaps against the proposed mapping

Ordered by how many of the nine repositories hit each one.

1. **Promotion has no home.** Kargo Warehouses, Freight, Stages with
   fan-out and fan-in, verification, and PromotionTasks are about how a
   version moves between instances. Both Kargo repos, the environment
   promotion repo and `argocd-example-apps` (RollingSync) show ordering or
   gating between environments, and the mapping covers only what an
   environment contains. The Kargo Applications also track branches the
   pipeline writes, so a Git read at `main` does not see the deployed
   content.
2. **Intent that exists only in Git or in a render.** Chart-emitted
   Applications (`argocd-example-apps`, Red Hat template, gnunn), Kustomize
   Components and layering, ApplicationSet files-generator JSON, and cluster
   secret annotations are absent from the Application objects the API
   returns, or present only as their results. The proposal's "API first, then
   Git" order holds, but the Red Hat template, gnunn and the
   environment promotion repo need a Kustomize render (with Helm inflation
   for the first two) to see the effective template. That is an execution step an import may not want to run.
3. **AppProject limits that are not team boundaries.** Kind deny-lists
   (gnunn), group-to-policy roles (Red Hat), wildcard destination namespaces
   (`kargo-advanced`) and a project name computed from a cluster label
   (`argo-cd` matrix) do not reduce to a Policy per team. The brief's
   "Policies and team boundaries" covers who may use what, not what kinds an
   Application may create or a project that varies by cluster.
4. **Ordering inside one sync.** Sync waves and hooks appear in
   `argocd-example-apps`, the Kargo Project (wave -1) and the Red Hat chart's
   per-application waves. They are integers on resources, and the mapping
   treats them as value references and optional `dependsOn`. A wave across
   unrelated Applications does not imply a data dependency, so converting
   every wave to `dependsOn` would invent edges.
5. **Generated Applications carry no generator.** An import from the live API alone
   has to infer a generator's shape from its generated Applications.
   Parameters that vary (the `merge` example's `region` and `tier`) look like
   unrelated Applications.
6. **Licenses.** Six of nine repositories declare no license, including
   Argo's own example repo. Their layouts are described here from the facts
   read, and none of their files are copied into test fixtures.

## Cross-pattern coverage

| Pattern | Seen in |
| --- | --- |
| App-of-apps as a chart | argocd-example-apps, Red Hat template, gnunn |
| App-of-apps as a directory of Applications | gitops-certification-examples |
| ApplicationSet cluster generator | argocd-example-apps, argo-cd, gitops-bridge |
| ApplicationSet git generator (directories) | argocd-example-apps, argo-cd, kargo-advanced, gnunn |
| ApplicationSet git generator (files) | argo-cd |
| ApplicationSet matrix | argocd-example-apps, argo-cd |
| ApplicationSet merge, pull request, RollingSync | argocd-example-apps |
| Kargo Warehouse, Stage, Freight | kargo-simple, kargo-advanced |
| Helm umbrella or per-environment values | argocd-example-apps, gitops-certification-examples, Red Hat template |
| Kustomize overlays | kargo-simple, kargo-advanced, gitops-certification-examples, gitops-environment-promotion |
| Kustomize inflating Helm | Red Hat template, gnunn |
| Multi-cluster layout | Red Hat template, gnunn, gitops-bridge, gitops-environment-promotion |
| Multi-tenant AppProject | Red Hat template, gnunn, kargo-advanced, argocd-example-apps (any-namespace) |

## Next steps

- Pin a fixture per pattern from the Apache-2.0 repositories only
  (`argo-cd` examples, Red Hat template, gitops-bridge), and write the
  expected StackTemplate and StackInstance counts the way the Terragrunt survey
  does, so the gaps above become failing checks.
- Decide whether the importer runs a render for the repositories that need one. This survey cannot settle it.
- Decide where promotion lives before the Kargo work starts. Gap 1 stays open
  until then.
