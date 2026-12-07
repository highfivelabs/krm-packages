# catalog

Bundt's seed catalog: Packages that teams instantiate as components.
Today it holds the first Google Cloud Packages, Helm charts of Config
Connector objects ported from Cloud Foundation Fabric's Terraform modules,
and the first AWS Packages, Helm charts of AWS Controllers for Kubernetes
(ACK) objects ported from terraform-aws-modules, so a team moving from
those modules keeps its variables, its names and its outputs.

| Path | What |
| --- | --- |
| `docs/design.md` | how a fabric module becomes a Package: values, IAM, references, deletion, scope, kro or Helm, versioning, testing, the pilot's results, questions |
| `docs/gcp-inventory.md` | every fabric module against Config Connector v1.160.0, ranked, and the gaps for config-connector-extensions |
| `docs/aws.md` | the top terraform-aws-modules against ACK, ranked, the gaps for ack-extensions, and how the AWS charts differ from the Google Cloud ones (section 8) |
| `docs/coverage/` | how much of each tracked open-source module the catalog carries: CSVs per module, variable, output and resource type, SVG bars, and the method (`task coverage`) |
| `docs/secrets.md` | secret material (certificates, keys, connection strings) as a reference to a Kubernetes Secret, `{secretName, key}`, that External Secrets Operator puts in the cluster; what takes one, and what could next |
| `docs/migrating-from-terraform.md`, `examples/` | moving a Terraform module call to the catalog: the mapping, `catalogtool convert` (`task convert`), a worked example for each chart with its plan, and adopting resources that already exist |
| `docs/upstream-status.md`, `.github/workflows/upstream-watch.yml` | which tracked modules have a newer release than their pin, and what changed (`task upstream-watch`); a daily workflow keeps one tracking issue; `task upstream-bump` records a release as taken |
| `charts/gcp/<module>/`, `charts/aws/<module>/` | one chart per ported module, with its Bundt Package (`package.yaml`), README and tests |
| `charts/azure/<module>/` | one chart per ported Azure Verified Module, of Azure Service Operator objects (`docs/azure.md`, "8. Charts") |
| `charts/anthropic/workspace/`, `charts/openai/project/`, `docs/native.md` | native charts: the catalog's own, where no open-source module exists, of High Five Labs krm-extensions kinds; `crds/<controller>/` holds the CRDs they validate against |
| `upstream/modules.yaml` | every open-source Terraform module the catalog tracks (91 fabric modules, terraform-google-modules' kubernetes-engine beta-private-cluster, 40 terraform-aws-modules, 37 Azure Verified Modules): repository, path, pinned release and commit, licence, registry and module pages, and the chart that ports it |
| `charts/<cloud>/<chart>/upstream.yaml` | where one chart came from: the module, release, commit, licence and date synced |
| `lib/_kcc.tpl`, `lib/_ack.tpl`, `lib/_aso.tpl`, `lib/_krm.tpl` | helpers every Google Cloud, AWS (ACK), Azure and native chart carries a copy of (`hack/sync-lib.sh`) |
| `lib/hfl-common/` | the provider-neutral library chart every chart, catalog or composed, carries a copy of: the deletion policy (`abandon` or `delete`, per resource and chart-wide, with Bundt's render-time overlay) rendered as each provider's annotation; tested by `hack/test-lib.sh` |
| `upstream/aws-kinds.yaml`, `crds/ack-extensions/` | Terraform AWS resource types mapped to ACK and ack-extensions kinds (read by `task coverage`); the ack-extensions CRDs the AWS charts render |
| `tools/catalogtool` | Config Connector CRDs to kubeconform schemas; Package checks; outputs evaluated against live objects |
| `tools/factory` | the factory generator (`task factory`): a fabric project-factory tree to Bundt Stacks and Instances, one per project (`tools/factory/README.md`) |
| `Taskfile.yml` | the entry points: `task check`, `test`, `test-live`, `test-mock`, `test-mock-aws`, `inventory`, `upstream-check`, `coverage`, `coverage-check`, `coverage-verify`, `convert`, `examples-test`, `upstream-watch`, `upstream-bump`, `tools-test` (`task --list`) |
| `hack/test.sh`, `hack/ack.sh` | render tests (offline, seconds), behind `task test`; `hack/ack.sh` fetches the CRDs of the ACK controllers `UPSTREAM.md` pins |
| `hack/mock-apply.sh`, `hack/mock-apply-aws.sh`, `hack/live-apply.sh` | the fake-cloud (Google Cloud, AWS) and real-project applies (an offload VM, never a laptop), behind `task test-mock`, `task test-mock-aws` and `task test-live` |
| `hack/azure-live.sh` | the Azure charts applied to the Azure sandbox with Azure Service Operator on kind (an offload VM, keyless federation), behind `task test-live-azure` |
| `hack/azure-mock.sh` | each Azure chart's `tests/mock.values.yaml` applied to aso-extensions' fake cloud (fakearm, fakeentra) with stock Azure Service Operator on kind (an offload VM), behind `task test-mock-azure` |
| `hack/inventory/run.sh` | regenerates the inventory's tables, behind `task inventory` |
| `UPSTREAM.md` | the fabric and Config Connector commits everything is pinned to, the tracked modules' licences, and how to move a pin |

```sh
task test                    # all charts; needs task, helm, kubeconform, go, git
task test CHART=gcs          # one chart
task test-update CHART=gcs   # accept a chart's new renders
task check                   # what CI runs: gofmt, vet, Go tests, task test, examples, coverage current, shellcheck, actionlint
```

Charts: `iam-service-account`, `gcs`, `net-vpc`, `net-cloudnat` (a Cloud
NAT and its router), `project` (partial),
`gke-cluster` (partial), a GKE cluster in Standard or Autopilot mode ported
from terraform-google-modules' kubernetes-engine `beta-private-cluster` and
its Autopilot twin, `secret-manager` (partial: global secrets, their
IAM and tag bindings; no versions or regional secrets), and
`cloudsql-instance` (partial: no password-bearing users yet), a Cloud SQL
instance with its replicas, databases and IAM users. On AWS, ported from
terraform-aws-modules to ACK objects: `vpc` (partial: no IPv6, flow logs
or VPN gateway yet), a VPC with its subnets, route tables, gateways,
network ACLs and subnet groups, `security-group` (partial: rules
without per-rule tags), `kms` (partial: no external keys), a key with the module's key
policy, aliases and grants, `s3-bucket` (partial: no lifecycle rules or
replication yet), a bucket with its configurations and policy. On Azure, ported
from Azure Verified Modules to Azure Service Operator objects:
`avm-res-resources-resourcegroup` (partial) and
`avm-res-network-virtualnetwork` (partial: subnets, peerings) and
`avm-res-storage-storageaccount` (partial: the account, containers, queues,
tables and shares) and `avm-res-keyvault-vault` (partial: the vault and its keys;
no secrets yet). Every chart links to
the open-source module it ports
and records the release it was ported from (`upstream.yaml`), so changes
upstream are easy to find and pull in. Every chart takes whole cloud names (`names.<resource>`; a name not
set derives from `name`), an optional `namePrefix`, and `labels` (Kubernetes)
and `tags` (cloud labels) that it puts on every object, so Bundt can supply
names and identity labels from a team's naming convention
(`docs/design.md`, "Names, labels and tags").

## Run CI locally

Every job in `.github/workflows/` is a `task` call; the steps around it
only check out the code and install tools. The same commands run here:

```sh
task ci:tools       # task, helm, kubeconform, actionlint at ci.yml's pins
                    # into ~/.local/hfl-tools; put that first on PATH
                    # (shellcheck: your package manager, as the runner's image)
task ci             # ci.yml's pull-request job (task check) at those pins
task upstream-watch # upstream-watch.yml's daily job, read-only
```

`upstream-watch.yml` then runs `task upstream-watch:issue`, which writes
this repository's tracking issue; run it by hand only to do that.

## The merge gate

`ci.yml`'s `check` job on GitHub is the merge gate: it runs `task check` on
every pull request and on `main`, on GitHub's free runners (the repository
is public; HFL-818). **Merge only when `check` is green on the pull
request's head.**

The same check can also run before a push, on this machine, at `ci.yml`'s
tool pins:

```sh
task ci                              # by hand: HEAD (or SHA=...)
task hooks; export HFL_PREPUSH_GATE=1  # opt in to running it on every push
```

`task ci` (`hack/ci/gate.sh`) checks the commit out into a temporary
worktree and runs `task check` there. It fails unless task and the tools
`ci.yml` pins (`*_VERSION`) are installed at those versions and shellcheck
is installed, and it runs Go at `ci.yml`'s `go-version-file`
(`GOTOOLCHAIN`), so nothing is skipped as "not installed". It uploads the
log to the offload bucket, prints its location (the bucket is private),
and posts the commit status `offload/ci` (success or failure, what ran, in
how long; no link and no environment identifiers, since the repository's
statuses are public) on the commit. The pre-push hook
(`hack/hooks/pre-push`) does nothing unless `HFL_PREPUSH_GATE=1`; with it,
it runs the gate for every branch commit pushed and refuses the push on a
failure, and a commit that already has `offload/ci` success is not run
again.

### Environment identifiers

Project IDs, buckets and service accounts are not in the tree. Scripts read
them from the environment and fail, naming the variable, when one is
missing. Copy `.env.example` to `.env` (git-ignored; `Taskfile.yml` and
`hack/ci/gate.sh` load it) and fill in: `OFFLOAD_PROJECT` and
`OFFLOAD_BUCKET` for `task ci`; `GCP_PROJECT` (or the test estate's
`HFL_GCP_TEST_PROJECT`), `GCP_LIVE_SA` and `OFFLOAD_BUCKET` for
`task test-live`, which passes the project to the VM on the offload
command line.

<!-- coverage:start -->
## Coverage against the open-source modules

How much of the Terraform modules people use today the catalog carries, counted from each module's `variables.tf` and `outputs.tf` at the release pinned in [`upstream/modules.yaml`](upstream/modules.yaml). Method, columns and the full per-module data: [`docs/coverage/`](docs/coverage/README.md).

![All tracked modules](docs/coverage/total.svg)

**177 modules tracked**: 15 ported, 141 partial, 18 blocked, 3 not started. Green is ported, amber partial (some variables refused with a message that names the gap), dark grey blocked (a resource type of the module has no stable kind: none, or only an alpha one), light grey not started.

| Source | Modules | Bar | Variables covered |
| --- | ---: | --- | ---: |
| Google Cloud: Cloud Foundation Fabric and terraform-google-modules | 98 | ![gcp](docs/coverage/gcp.svg) | 1220 of 1478 (82.5%) |
| AWS: terraform-aws-modules | 42 | ![aws](docs/coverage/aws.svg) | 1601 of 2348 (68.2%) |
| Azure: Azure Verified Modules | 37 | ![azure](docs/coverage/azure.svg) | 1066 of 1170 (91.1%) |
| **All** | **177** | | **3887 of 4996 (77.8%)** |

### Google Cloud: Cloud Foundation Fabric and terraform-google-modules

9 ported, 76 partial, 10 blocked, 3 not started.

**Ported and partial**

| Module | Variables covered | Outputs | Resource types with a stable kind | Status |
| --- | --- | ---: | ---: | --- |
| [`project`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/project) ([chart](charts/gcp/project)) | ![project](docs/coverage/bars/gcp-project.svg) 45 of 58 | 14 of 27 | 41 of 49 | partial |
| [`folder`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/folder) ([chart](charts/gcp/folder)) | ![folder](docs/coverage/bars/gcp-folder.svg) 25 of 31 | 5 of 9 | 16 of 24 | partial |
| [`organization`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/organization) ([chart](charts/gcp/organization)) | ![organization](docs/coverage/bars/gcp-organization.svg) 31 of 35 | 14 of 23 | 25 of 35 | partial |
| [`iam-service-account`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/iam-service-account) ([chart](charts/gcp/iam-service-account)) | ![iam-service-account](docs/coverage/bars/gcp-iam-service-account.svg) 24 of 28 | 5 of 6 | 9 of 9 | partial |
| [`net-vpc`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpc) ([chart](charts/gcp/net-vpc)) | ![net-vpc](docs/coverage/bars/gcp-net-vpc.svg) 24 of 29 | 13 of 23 | 12 of 19 | partial |
| [`net-vpc-firewall`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpc-firewall) ([chart](charts/gcp/net-vpc-firewall)) | ![net-vpc-firewall](docs/coverage/bars/gcp-net-vpc-firewall.svg) 7 of 8 | 0 of 2 | 1 of 1 | partial |
| [`net-cloudnat`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-cloudnat) ([chart](charts/gcp/net-cloudnat)) | ![net-cloudnat](docs/coverage/bars/gcp-net-cloudnat.svg) 15 of 16 | 5 of 6 | 2 of 2 | partial |
| [`dns`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dns) ([chart](charts/gcp/dns)) | ![dns](docs/coverage/bars/gcp-dns.svg) 8 of 9 | 4 of 6 | 3 of 3 | partial |
| [`kms`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/kms) ([chart](charts/gcp/kms)) | ![kms](docs/coverage/bars/gcp-kms.svg) 9 of 10 | 4 of 7 | 8 of 8 | partial |
| [`gcs`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/gcs) ([chart](charts/gcp/gcs)) | ![gcs](docs/coverage/bars/gcp-gcs.svg) 30 of 36 | 5 of 7 | 8 of 12 | partial |
| [`artifact-registry`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/artifact-registry) ([chart](charts/gcp/artifact-registry)) | ![artifact-registry](docs/coverage/bars/gcp-artifact-registry.svg) 15 of 17 | 3 of 4 | 4 of 4 | partial |
| [`secret-manager`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/secret-manager) ([chart](charts/gcp/secret-manager)) | ![secret-manager](docs/coverage/bars/gcp-secret-manager.svg) 3 of 4 | 1 of 5 | 6 of 10 | partial |
| [`cloudsql-instance`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloudsql-instance) ([chart](charts/gcp/cloudsql-instance)) | ![cloudsql-instance](docs/coverage/bars/gcp-cloudsql-instance.svg) 32 of 35 | 14 of 17 | 4 of 4 | partial |
| [`gke-cluster-standard`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/gke-cluster-standard) ([chart](charts/gcp/gke-cluster-standard)) | ![gke-cluster-standard](docs/coverage/bars/gcp-gke-cluster-standard.svg) 23 of 25 | 14 of 15 | 2 of 6 | partial |
| [`gke-cluster-autopilot`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/gke-cluster-autopilot) ([chart](charts/gcp/gke-cluster-autopilot)) | ![gke-cluster-autopilot](docs/coverage/bars/gcp-gke-cluster-autopilot.svg) 19 of 21 | 14 of 15 | 2 of 6 | partial |
| [`gke-nodepool`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/gke-nodepool) ([chart](charts/gcp/gke-nodepool)) | ![gke-nodepool](docs/coverage/bars/gcp-gke-nodepool.svg) 20 of 20 | 4 of 4 | 2 of 2 | partial |
| [`pubsub`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/pubsub) ([chart](charts/gcp/pubsub)) | ![pubsub](docs/coverage/bars/gcp-pubsub.svg) 13 of 14 | 3 of 6 | 7 of 7 | partial |
| [`bigquery-dataset`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/bigquery-dataset) ([chart](charts/gcp/bigquery-dataset)) | ![bigquery-dataset](docs/coverage/bars/gcp-bigquery-dataset.svg) 23 of 24 | 7 of 12 | 4 of 7 | partial |
| [`cloud-run-v2`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-run-v2) ([chart](charts/gcp/cloud-run-v2)) | ![cloud-run-v2](docs/coverage/bars/gcp-cloud-run-v2.svg) 20 of 21 | 8 of 12 | 9 of 13 | partial |
| [`billing-account`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/billing-account) ([chart](charts/gcp/billing-account)) | ![billing-account](docs/coverage/bars/gcp-billing-account.svg) 9 of 11 | 2 of 2 | 8 of 10 | partial |
| [`logging-bucket`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/logging-bucket) ([chart](charts/gcp/logging-bucket)) | ![logging-bucket](docs/coverage/bars/gcp-logging-bucket.svg) 10 of 12 | 2 of 2 | 7 of 9 | partial |
| [`net-firewall-policy`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-firewall-policy) ([chart](charts/gcp/net-firewall-policy)) | ![net-firewall-policy](docs/coverage/bars/gcp-net-firewall-policy.svg) 11 of 13 | 1 of 1 | 6 of 11 | partial |
| [`vpc-sc`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/vpc-sc) ([chart](charts/gcp/vpc-sc)) | ![vpc-sc](docs/coverage/bars/gcp-vpc-sc.svg) 10 of 12 | 3 of 6 | 5 of 5 | partial |
| [`net-vpc-peering`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpc-peering) ([chart](charts/gcp/net-vpc-peering)) | ![net-vpc-peering](docs/coverage/bars/gcp-net-vpc-peering.svg) 7 of 7 | 0 of 2 | 1 of 1 | ported |
| [`net-address`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-address) ([chart](charts/gcp/net-address)) | ![net-address](docs/coverage/bars/gcp-net-address.svg) 8 of 9 | 8 of 8 | 4 of 5 | partial |
| [`net-vpn-ha`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpn-ha) ([chart](charts/gcp/net-vpn-ha)) | ![net-vpn-ha](docs/coverage/bars/gcp-net-vpn-ha.svg) 9 of 10 | 7 of 15 | 6 of 7 | partial |
| [`cloud-identity-group`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-identity-group) ([chart](charts/gcp/cloud-identity-group)) | ![cloud-identity-group](docs/coverage/bars/gcp-cloud-identity-group.svg) 6 of 6 | 2 of 2 | 2 of 2 | ported |
| [`dns-response-policy`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dns-response-policy) ([chart](charts/gcp/dns-response-policy)) | ![dns-response-policy](docs/coverage/bars/gcp-dns-response-policy.svg) 8 of 9 | 2 of 3 | 0 of 2 | partial |
| [`certificate-manager`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/certificate-manager) ([chart](charts/gcp/certificate-manager)) | ![certificate-manager](docs/coverage/bars/gcp-certificate-manager.svg) 5 of 5 | 2 of 5 | 4 of 5 | ported |
| [`net-lb-app-ext`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-app-ext) ([chart](charts/gcp/net-lb-app-ext)) | ![net-lb-app-ext](docs/coverage/bars/gcp-net-lb-app-ext.svg) 16 of 17 | 12 of 13 | 12 of 15 | partial |
| [`net-lb-int`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-int) ([chart](charts/gcp/net-lb-int)) | ![net-lb-int](docs/coverage/bars/gcp-net-lb-int.svg) 14 of 15 | 8 of 13 | 6 of 6 | partial |
| [`net-lb-ext`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-ext) ([chart](charts/gcp/net-lb-ext)) | ![net-lb-ext](docs/coverage/bars/gcp-net-lb-ext.svg) 10 of 11 | 7 of 12 | 4 of 4 | partial |
| [`net-lb-app-int`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-app-int) ([chart](charts/gcp/net-lb-app-int)) | ![net-lb-app-int](docs/coverage/bars/gcp-net-lb-app-int.svg) 20 of 22 | 12 of 13 | 12 of 14 | partial |
| [`compute-vm`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/compute-vm) ([chart](charts/gcp/compute-vm)) | ![compute-vm](docs/coverage/bars/gcp-compute-vm.svg) 38 of 43 | 9 of 13 | 11 of 18 | partial |
| [`compute-mig`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/compute-mig) ([chart](charts/gcp/compute-mig)) | ![compute-mig](docs/coverage/bars/gcp-compute-mig.svg) 17 of 21 | 1 of 4 | 3 of 7 | partial |
| [`service-directory`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/service-directory) ([chart](charts/gcp/service-directory)) | ![service-directory](docs/coverage/bars/gcp-service-directory.svg) 8 of 8 | 4 of 7 | 5 of 5 | partial |
| [`cloud-function-v2`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-function-v2) ([chart](charts/gcp/cloud-function-v2)) | ![cloud-function-v2](docs/coverage/bars/gcp-cloud-function-v2.svg) 24 of 25 | 10 of 14 | 6 of 9 | partial |
| [`alloydb`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/alloydb) ([chart](charts/gcp/alloydb)) | ![alloydb](docs/coverage/bars/gcp-alloydb.svg) 32 of 33 | 20 of 30 | 4 of 4 | partial |
| [`spanner-instance`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/spanner-instance) ([chart](charts/gcp/spanner-instance)) | ![spanner-instance](docs/coverage/bars/gcp-spanner-instance.svg) 7 of 7 | 3 of 6 | 6 of 7 | partial |
| [`bigtable-instance`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/bigtable-instance) ([chart](charts/gcp/bigtable-instance)) | ![bigtable-instance](docs/coverage/bars/gcp-bigtable-instance.svg) 11 of 11 | 2 of 4 | 4 of 4 | partial |
| [`net-cloud-armor`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-cloud-armor) ([chart](charts/gcp/net-cloud-armor)) | ![net-cloud-armor](docs/coverage/bars/gcp-net-cloud-armor.svg) 12 of 16 | 3 of 3 | 4 of 7 | partial |
| [`net-swp`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-swp) ([chart](charts/gcp/net-swp)) | ![net-swp](docs/coverage/bars/gcp-net-swp.svg) 14 of 14 | 4 of 4 | 1 of 6 | partial |
| [`net-lb-app-ext-regional`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-app-ext-regional) ([chart](charts/gcp/net-lb-app-ext-regional)) | ![net-lb-app-ext-regional](docs/coverage/bars/gcp-net-lb-app-ext-regional.svg) 18 of 19 | 9 of 10 | 10 of 12 | partial |
| [`net-lb-app-int-cross-region`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-app-int-cross-region) ([chart](charts/gcp/net-lb-app-int-cross-region)) | ![net-lb-app-int-cross-region](docs/coverage/bars/gcp-net-lb-app-int-cross-region.svg) 16 of 18 | 11 of 12 | 10 of 11 | partial |
| [`net-lb-proxy-int`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-proxy-int) ([chart](charts/gcp/net-lb-proxy-int)) | ![net-lb-proxy-int](docs/coverage/bars/gcp-net-lb-proxy-int.svg) 13 of 14 | 9 of 13 | 8 of 10 | partial |
| [`net-lb-proxy-int-cross-region`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-lb-proxy-int-cross-region) ([chart](charts/gcp/net-lb-proxy-int-cross-region)) | ![net-lb-proxy-int-cross-region](docs/coverage/bars/gcp-net-lb-proxy-int-cross-region.svg) 13 of 14 | 10 of 15 | 7 of 8 | partial |
| [`net-vpn-static`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpn-static) ([chart](charts/gcp/net-vpn-static)) | ![net-vpn-static](docs/coverage/bars/gcp-net-vpn-static.svg) 9 of 9 | 6 of 9 | 5 of 5 | partial |
| [`net-vpn-dynamic`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpn-dynamic) ([chart](charts/gcp/net-vpn-dynamic)) | ![net-vpn-dynamic](docs/coverage/bars/gcp-net-vpn-dynamic.svg) 8 of 8 | 8 of 12 | 7 of 8 | partial |
| [`net-vlan-attachment`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vlan-attachment) ([chart](charts/gcp/net-vlan-attachment)) | ![net-vlan-attachment](docs/coverage/bars/gcp-net-vlan-attachment.svg) 14 of 15 | 5 of 9 | 5 of 6 | partial |
| [`net-ipsec-over-interconnect`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-ipsec-over-interconnect) ([chart](charts/gcp/net-ipsec-over-interconnect)) | ![net-ipsec-over-interconnect](docs/coverage/bars/gcp-net-ipsec-over-interconnect.svg) 8 of 8 | 4 of 9 | 6 of 7 | partial |
| [`ncc-spoke-ra`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/ncc-spoke-ra) ([chart](charts/gcp/ncc-spoke-ra)) | ![ncc-spoke-ra](docs/coverage/bars/gcp-ncc-spoke-ra.svg) 8 of 8 | 2 of 5 | 5 of 6 | partial |
| [`gke-hub`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/gke-hub) ([chart](charts/gcp/gke-hub)) | ![gke-hub](docs/coverage/bars/gcp-gke-hub.svg) 7 of 8 | 1 of 1 | 3 of 3 | partial |
| [`binauthz`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/binauthz) ([chart](charts/gcp/binauthz)) | ![binauthz](docs/coverage/bars/gcp-binauthz.svg) 5 of 5 | 3 of 3 | 3 of 4 | ported |
| [`certificate-authority-service`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/certificate-authority-service) ([chart](charts/gcp/certificate-authority-service)) | ![certificate-authority-service](docs/coverage/bars/gcp-certificate-authority-service.svg) 8 of 9 | 5 of 5 | 2 of 4 | partial |
| [`backup-dr`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/backup-dr) ([chart](charts/gcp/backup-dr)) | ![backup-dr](docs/coverage/bars/gcp-backup-dr.svg) 7 of 7 | 4 of 4 | 2 of 3 | partial |
| [`cloud-deploy`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-deploy) ([chart](charts/gcp/cloud-deploy)) | ![cloud-deploy](docs/coverage/bars/gcp-cloud-deploy.svg) 14 of 14 | 4 of 4 | 1 of 8 | partial |
| [`cloud-build-v2-connection`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-build-v2-connection) ([chart](charts/gcp/cloud-build-v2-connection)) | ![cloud-build-v2-connection](docs/coverage/bars/gcp-cloud-build-v2-connection.svg) 12 of 13 | 3 of 5 | 1 of 5 | partial |
| [`source-repository`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/source-repository) ([chart](charts/gcp/source-repository)) | ![source-repository](docs/coverage/bars/gcp-source-repository.svg) 7 of 7 | 3 of 3 | 4 of 4 | partial |
| [`bigquery-connection`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/bigquery-connection) ([chart](charts/gcp/bigquery-connection)) | ![bigquery-connection](docs/coverage/bars/gcp-bigquery-connection.svg) 10 of 12 | 4 of 4 | 1 of 3 | partial |
| [`analytics-hub`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/analytics-hub) ([chart](charts/gcp/analytics-hub)) | ![analytics-hub](docs/coverage/bars/gcp-analytics-hub.svg) 12 of 14 | 2 of 2 | 2 of 5 | partial |
| [`biglake-catalog`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/biglake-catalog) ([chart](charts/gcp/biglake-catalog)) | ![biglake-catalog](docs/coverage/bars/gcp-biglake-catalog.svg) 4 of 4 | 6 of 6 | 1 of 3 | ported |
| [`dataform-repository`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dataform-repository) ([chart](charts/gcp/dataform-repository)) | ![dataform-repository](docs/coverage/bars/gcp-dataform-repository.svg) 8 of 8 | 0 of 0 | 1 of 3 | partial |
| [`dataproc`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dataproc) ([chart](charts/gcp/dataproc)) | ![dataproc](docs/coverage/bars/gcp-dataproc.svg) 9 of 9 | 2 of 2 | 3 of 3 | partial |
| [`datafusion`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/datafusion) ([chart](charts/gcp/datafusion)) | ![datafusion](docs/coverage/bars/gcp-datafusion.svg) 14 of 14 | 5 of 6 | 4 of 4 | partial |
| [`dataplex`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dataplex) ([chart](charts/gcp/dataplex)) | ![dataplex](docs/coverage/bars/gcp-dataplex.svg) 7 of 7 | 4 of 4 | 0 of 5 | ported |
| [`dataplex-datascan`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dataplex-datascan) ([chart](charts/gcp/dataplex-datascan)) | ![dataplex-datascan](docs/coverage/bars/gcp-dataplex-datascan.svg) 16 of 16 | 4 of 4 | 0 of 3 | partial |
| [`dataplex-aspect-types`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/dataplex-aspect-types) ([chart](charts/gcp/dataplex-aspect-types)) | ![dataplex-aspect-types](docs/coverage/bars/gcp-dataplex-aspect-types.svg) 4 of 5 | 4 of 4 | 0 of 3 | partial |
| [`data-catalog-policy-tag`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/data-catalog-policy-tag) ([chart](charts/gcp/data-catalog-policy-tag)) | ![data-catalog-policy-tag](docs/coverage/bars/gcp-data-catalog-policy-tag.svg) 11 of 12 | 2 of 2 | 6 of 6 | partial |
| [`data-catalog-tag`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/data-catalog-tag) ([chart](charts/gcp/data-catalog-tag)) | ![data-catalog-tag](docs/coverage/bars/gcp-data-catalog-tag.svg) 2 of 2 | 1 of 1 | 0 of 1 | partial |
| [`api-gateway`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/api-gateway) ([chart](charts/gcp/api-gateway)) | ![api-gateway](docs/coverage/bars/gcp-api-gateway.svg) 8 of 8 | 10 of 10 | 4 of 9 | ported |
| [`endpoints`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/endpoints) ([chart](charts/gcp/endpoints)) | ![endpoints](docs/coverage/bars/gcp-endpoints.svg) 5 of 5 | 3 of 3 | 0 of 2 | partial |
| [`cloud-function-v1`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-function-v1) ([chart](charts/gcp/cloud-function-v1)) | ![cloud-function-v1](docs/coverage/bars/gcp-cloud-function-v1.svg) 19 of 24 | 7 of 10 | 6 of 7 | partial |
| [`workstation-cluster`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/workstation-cluster) ([chart](charts/gcp/workstation-cluster)) | ![workstation-cluster](docs/coverage/bars/gcp-workstation-cluster.svg) 9 of 12 | 3 of 5 | 3 of 7 | partial |
| [`looker-core`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/looker-core) ([chart](charts/gcp/looker-core)) | ![looker-core](docs/coverage/bars/gcp-looker-core.svg) 15 of 15 | 8 of 11 | 0 of 1 | partial |
| [`geap-agent-gateway`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/geap-agent-gateway) ([chart](charts/gcp/geap-agent-gateway)) | ![geap-agent-gateway](docs/coverage/bars/gcp-geap-agent-gateway.svg) 14 of 15 | 6 of 7 | 0 of 6 | partial |
| [`geap-agent-runtime`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/geap-agent-runtime) ([chart](charts/gcp/geap-agent-runtime)) | ![geap-agent-runtime](docs/coverage/bars/gcp-geap-agent-runtime.svg) 12 of 14 | 2 of 3 | 3 of 5 | partial |
| [`secops-rules`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/secops-rules) ([chart](charts/gcp/secops-rules)) | ![secops-rules](docs/coverage/bars/gcp-secops-rules.svg) 5 of 5 | 0 of 0 | 0 of 3 | partial |
| [`container-registry`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/container-registry) ([chart](charts/gcp/container-registry)) | ![container-registry](docs/coverage/bars/gcp-container-registry.svg) 3 of 3 | 1 of 1 | 2 of 2 | partial |
| [`kubernetes-engine-beta-private-cluster`](https://github.com/terraform-google-modules/terraform-google-kubernetes-engine/tree/v47.0.0/modules/beta-private-cluster) ([chart](charts/gcp/gke-cluster)) | ![kubernetes-engine-beta-private-cluster](docs/coverage/bars/gcp-kubernetes-engine-beta-private-cluster.svg) 137 of 162 | 30 of 36 | 0 of 0 | partial |
| [`network-firewall-rules`](https://github.com/terraform-google-modules/terraform-google-network/tree/v18.3.1/modules/firewall-rules) ([chart](charts/gcp/firewall-rules)) | ![network-firewall-rules](docs/coverage/bars/gcp-network-firewall-rules.svg) 5 of 5 | 2 of 2 | 0 of 0 | ported |
| [`network-network-firewall-policy`](https://github.com/terraform-google-modules/terraform-google-network/tree/v18.3.1/modules/network-firewall-policy) ([chart](charts/gcp/network-firewall-policy)) | ![network-network-firewall-policy](docs/coverage/bars/gcp-network-network-firewall-policy.svg) 6 of 8 | 3 of 3 | 0 of 0 | partial |
| [`network-hierarchical-firewall-policy`](https://github.com/terraform-google-modules/terraform-google-network/tree/v18.3.1/modules/hierarchical-firewall-policy) ([chart](charts/gcp/hierarchical-firewall-policy)) | ![network-hierarchical-firewall-policy](docs/coverage/bars/gcp-network-hierarchical-firewall-policy.svg) 6 of 6 | 3 of 3 | 0 of 0 | partial |
| [`folders`](https://github.com/terraform-google-modules/terraform-google-folders/tree/v5.2.0) ([chart](charts/gcp/folders)) | ![folders](docs/coverage/bars/gcp-folders.svg) 8 of 8 | 7 of 10 | 0 of 0 | ported |
| [`iam-folders-iam`](https://github.com/terraform-google-modules/terraform-google-iam/tree/v8.3.0/modules/folders_iam) ([chart](charts/gcp/folders-iam)) | ![iam-folders-iam](docs/coverage/bars/gcp-iam-folders-iam.svg) 4 of 4 | 3 of 3 | 0 of 0 | partial |
| [`org-policy-v2`](https://github.com/terraform-google-modules/terraform-google-org-policy/tree/v7.4.0/modules/org_policy_v2) ([chart](charts/gcp/org-policy-v2)) | ![org-policy-v2](docs/coverage/bars/gcp-org-policy-v2.svg) 8 of 8 | 3 of 3 | 0 of 0 | partial |

**Blocked: a resource type has no stable kind**

| Module | Variables covered | Outputs | Resource types with a stable kind | Status |
| --- | --- | ---: | ---: | --- |
| [`project-factory`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/project-factory) | ![project-factory](docs/coverage/bars/gcp-project-factory.svg) 0 of 8 | 0 of 16 | 0 of 1 | blocked |
| [`workflows`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/workflows) | ![workflows](docs/coverage/bars/gcp-workflows.svg) 0 of 18 | 0 of 13 | 4 of 6 | blocked |
| [`firestore`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/firestore) | ![firestore](docs/coverage/bars/gcp-firestore.svg) 0 of 7 | 0 of 7 | 2 of 5 | blocked |
| [`managed-kafka`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/managed-kafka) | ![managed-kafka](docs/coverage/bars/gcp-managed-kafka.svg) 0 of 11 | 0 of 4 | 2 of 4 | blocked |
| [`secure-source-manager-instance`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/secure-source-manager-instance) | ![secure-source-manager-instance](docs/coverage/bars/gcp-secure-source-manager-instance.svg) 0 of 11 | 0 of 4 | 2 of 7 | blocked |
| [`data-catalog-tag-template`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/data-catalog-tag-template) | ![data-catalog-tag-template](docs/coverage/bars/gcp-data-catalog-tag-template.svg) 0 of 4 | 0 of 2 | 0 of 3 | blocked |
| [`apigee`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/apigee) | ![apigee](docs/coverage/bars/gcp-apigee.svg) 0 of 8 | 0 of 9 | 9 of 12 | blocked |
| [`gcve-private-cloud`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/gcve-private-cloud) | ![gcve-private-cloud](docs/coverage/bars/gcp-gcve-private-cloud.svg) 0 of 5 | 0 of 5 | 0 of 5 | blocked |
| [`ai-applications`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/ai-applications) | ![ai-applications](docs/coverage/bars/gcp-ai-applications.svg) 0 of 8 | 0 of 8 | 2 of 11 | blocked |
| [`geap-workbench`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/geap-workbench) | ![geap-workbench](docs/coverage/bars/gcp-geap-workbench.svg) 0 of 30 | 0 of 11 | 1 of 3 | blocked |

**Not started**

| Module | Variables covered | Outputs | Resource types with a stable kind | Status |
| --- | --- | ---: | ---: | --- |
| [`net-vpc-factory`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpc-factory) | ![net-vpc-factory](docs/coverage/bars/gcp-net-vpc-factory.svg) 0 of 4 | 0 of 3 | 0 of 0 | not started |
| [`projects-data-source`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/projects-data-source) | ![projects-data-source](docs/coverage/bars/gcp-projects-data-source.svg) 0 of 5 | 0 of 2 | 0 of 0 | not started |
| [`cloud-config-container`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/cloud-config-container) | ![cloud-config-container](docs/coverage/bars/gcp-cloud-config-container.svg) 0 of 0 | 0 of 0 | 0 of 0 | not started |

### AWS: terraform-aws-modules

0 ported, 34 partial, 8 blocked, 0 not started.

**Ported and partial**

| Module | Variables covered | Outputs | Resource types with a stable kind | Status |
| --- | --- | ---: | ---: | --- |
| [`s3-bucket`](https://github.com/terraform-aws-modules/terraform-aws-s3-bucket/tree/v5.17.0) ([chart](charts/aws/s3-bucket)) | ![s3-bucket](docs/coverage/bars/aws-s3-bucket.svg) 55 of 78 | 8 of 21 | 38 of 45 | partial |
| [`vpc`](https://github.com/terraform-aws-modules/terraform-aws-vpc/tree/v6.7.3) ([chart](charts/aws/vpc)) | ![vpc](docs/coverage/bars/aws-vpc.svg) 124 of 236 | 54 of 119 | 24 of 35 | partial |
| [`eks`](https://github.com/terraform-aws-modules/terraform-aws-eks/tree/v21.29.0) ([chart](charts/aws/eks)) | ![eks](docs/coverage/bars/aws-eks.svg) 98 of 108 | 36 of 41 | 26 of 30 | partial |
| [`kms`](https://github.com/terraform-aws-modules/terraform-aws-kms/tree/v4.2.2) ([chart](charts/aws/kms)) | ![kms](docs/coverage/bars/aws-kms.svg) 30 of 41 | 4 of 9 | 3 of 6 | partial |
| [`lambda`](https://github.com/terraform-aws-modules/terraform-aws-lambda/tree/v8.13.0) ([chart](charts/aws/lambda)) | ![lambda](docs/coverage/bars/aws-lambda.svg) 101 of 141 | 9 of 36 | 21 | partial |
| [`security-group`](https://github.com/terraform-aws-modules/terraform-aws-security-group/tree/v6.0.0) ([chart](charts/aws/security-group)) | ![security-group](docs/coverage/bars/aws-security-group.svg) 11 of 14 | 5 of 5 | 4 of 5 | partial |
| [`rds`](https://github.com/terraform-aws-modules/terraform-aws-rds/tree/v7.2.2) ([chart](charts/aws/rds)) | ![rds](docs/coverage/bars/aws-rds.svg) 89 of 111 | 27 of 34 | 7 of 10 | partial |
| [`rds-aurora`](https://github.com/terraform-aws-modules/terraform-aws-rds-aurora/tree/v10.4.2) ([chart](charts/aws/rds-aurora)) | ![rds-aurora](docs/coverage/bars/aws-rds-aurora.svg) 93 of 114 | 25 of 33 | 17 of 21 | partial |
| [`acm`](https://github.com/terraform-aws-modules/terraform-aws-acm/tree/v6.3.1) ([chart](charts/aws/acm)) | ![acm](docs/coverage/bars/aws-acm.svg) 23 of 24 | 7 of 7 | 2 of 3 | partial |
| [`ec2-instance`](https://github.com/terraform-aws-modules/terraform-aws-ec2-instance/tree/v6.4.1) ([chart](charts/aws/ec2-instance)) | ![ec2-instance](docs/coverage/bars/aws-ec2-instance.svg) 56 of 83 | 20 of 30 | 8 of 12 | partial |
| [`sqs`](https://github.com/terraform-aws-modules/terraform-aws-sqs/tree/v5.2.2) ([chart](charts/aws/sqs)) | ![sqs](docs/coverage/bars/aws-sqs.svg) 22 of 42 | 5 of 10 | 4 of 4 | partial |
| [`route53`](https://github.com/terraform-aws-modules/terraform-aws-route53/tree/v6.5.1) ([chart](charts/aws/route53)) | ![route53](docs/coverage/bars/aws-route53.svg) 14 of 22 | 5 of 16 | 9 of 16 | partial |
| [`ecs`](https://github.com/terraform-aws-modules/terraform-aws-ecs/tree/v7.6.1) ([chart](charts/aws/ecs)) | ![ecs](docs/coverage/bars/aws-ecs.svg) 55 of 60 | 6 of 20 | 15 of 18 | partial |
| [`alb`](https://github.com/terraform-aws-modules/terraform-aws-alb/tree/v10.5.1) ([chart](charts/aws/alb)) | ![alb](docs/coverage/bars/aws-alb.svg) 44 of 50 | 10 of 11 | 10 of 14 | partial |
| [`dynamodb-table`](https://github.com/terraform-aws-modules/terraform-aws-dynamodb-table/tree/v5.5.2) ([chart](charts/aws/dynamodb-table)) | ![dynamodb-table](docs/coverage/bars/aws-dynamodb-table.svg) 31 of 39 | 4 of 8 | 4 of 4 | partial |
| [`eventbridge`](https://github.com/terraform-aws-modules/terraform-aws-eventbridge/tree/v4.3.3) ([chart](charts/aws/eventbridge)) | ![eventbridge](docs/coverage/bars/aws-eventbridge.svg) 78 of 83 | 33 of 34 | 13 of 18 | partial |
| [`autoscaling`](https://github.com/terraform-aws-modules/terraform-aws-autoscaling/tree/v9.3.2) ([chart](charts/aws/autoscaling)) | ![autoscaling](docs/coverage/bars/aws-autoscaling.svg) 83 of 96 | 27 of 27 | 6 of 8 | partial |
| [`secrets-manager`](https://github.com/terraform-aws-modules/terraform-aws-secrets-manager/tree/v2.2.0) ([chart](charts/aws/secrets-manager)) | ![secrets-manager](docs/coverage/bars/aws-secrets-manager.svg) 15 of 29 | 5 of 7 | 3 of 4 | partial |
| [`cloudfront`](https://github.com/terraform-aws-modules/terraform-aws-cloudfront/tree/v6.7.1) ([chart](charts/aws/cloudfront)) | ![cloudfront](docs/coverage/bars/aws-cloudfront.svg) 32 of 41 | 7 of 22 | 10 of 13 | partial |
| [`eks-pod-identity`](https://github.com/terraform-aws-modules/terraform-aws-eks-pod-identity/tree/v2.10.0) ([chart](charts/aws/eks-pod-identity)) | ![eks-pod-identity](docs/coverage/bars/aws-eks-pod-identity.svg) 82 of 82 | 7 of 8 | 4 of 4 | partial |
| [`ecr`](https://github.com/terraform-aws-modules/terraform-aws-ecr/tree/v3.2.0) ([chart](charts/aws/ecr)) | ![ecr](docs/coverage/bars/aws-ecr.svg) 27 of 30 | 4 of 4 | 10 of 13 | partial |
| [`sns`](https://github.com/terraform-aws-modules/terraform-aws-sns/tree/v7.2.0) ([chart](charts/aws/sns)) | ![sns](docs/coverage/bars/aws-sns.svg) 27 of 29 | 4 of 6 | 4 of 4 | partial |
| [`elasticache`](https://github.com/terraform-aws-modules/terraform-aws-elasticache/tree/v1.11.2) ([chart](charts/aws/elasticache)) | ![elasticache](docs/coverage/bars/aws-elasticache.svg) 64 of 68 | 17 of 25 | 12 of 13 | partial |
| [`ssm-parameter`](https://github.com/terraform-aws-modules/terraform-aws-ssm-parameter/tree/v2.1.2) ([chart](charts/aws/ssm-parameter)) | ![ssm-parameter](docs/coverage/bars/aws-ssm-parameter.svg) 14 of 16 | 8 of 9 | 1 of 1 | partial |
| [`step-functions`](https://github.com/terraform-aws-modules/terraform-aws-step-functions/tree/v5.1.1) ([chart](charts/aws/step-functions)) | ![step-functions](docs/coverage/bars/aws-step-functions.svg) 40 of 42 | 9 of 10 | 6 of 6 | partial |
| [`efs`](https://github.com/terraform-aws-modules/terraform-aws-efs/tree/v2.2.1) ([chart](charts/aws/efs)) | ![efs](docs/coverage/bars/aws-efs.svg) 31 of 33 | 9 of 9 | 8 of 9 | partial |
| [`vpn-gateway`](https://github.com/terraform-aws-modules/terraform-aws-vpn-gateway/tree/v4.0.0) ([chart](charts/aws/vpn-gateway)) | ![vpn-gateway](docs/coverage/bars/aws-vpn-gateway.svg) 56 of 56 | 3 of 11 | 0 of 5 | partial |
| [`rds-proxy`](https://github.com/terraform-aws-modules/terraform-aws-rds-proxy/tree/v4.4.1) ([chart](charts/aws/rds-proxy)) | ![rds-proxy](docs/coverage/bars/aws-rds-proxy.svg) 35 of 44 | 9 of 19 | 5 of 7 | partial |
| [`transit-gateway`](https://github.com/terraform-aws-modules/terraform-aws-transit-gateway/tree/v3.3.1) ([chart](charts/aws/transit-gateway)) | ![transit-gateway](docs/coverage/bars/aws-transit-gateway.svg) 19 of 29 | 4 of 17 | 4 of 12 | partial |
| [`apigateway-v2`](https://github.com/terraform-aws-modules/terraform-aws-apigateway-v2/tree/v6.1.1) ([chart](charts/aws/apigateway-v2)) | ![apigateway-v2](docs/coverage/bars/aws-apigateway-v2.svg) 39 of 43 | 13 of 22 | 11 of 13 | partial |
| [`notify-slack`](https://github.com/terraform-aws-modules/terraform-aws-notify-slack/tree/v7.5.2) ([chart](charts/aws/notify-slack)) | ![notify-slack](docs/coverage/bars/aws-notify-slack.svg) 47 of 51 | 9 of 11 | 4 of 4 | partial |
| [`network-firewall`](https://github.com/terraform-aws-modules/terraform-aws-network-firewall/tree/v2.3.0) ([chart](charts/aws/network-firewall)) | ![network-firewall](docs/coverage/bars/aws-network-firewall.svg) 29 of 40 | 6 of 9 | 3 of 6 | partial |
| [`iam-role`](https://github.com/terraform-aws-modules/terraform-aws-iam/tree/v6.8.2/modules/iam-role) ([chart](charts/aws/iam-role)) | ![iam-role](docs/coverage/bars/aws-iam-role.svg) 31 of 31 | 7 of 7 | 4 of 4 | partial |
| [`iam-policy`](https://github.com/terraform-aws-modules/terraform-aws-iam/tree/v6.8.2/modules/iam-policy) ([chart](charts/aws/iam-policy)) | ![iam-policy](docs/coverage/bars/aws-iam-policy.svg) 6 of 7 | 4 of 4 | 1 of 1 | partial |

**Blocked: a resource type has no stable kind**

| Module | Variables covered | Outputs | Resource types with a stable kind | Status |
| --- | --- | ---: | ---: | --- |
| [`iam`](https://github.com/terraform-aws-modules/terraform-aws-iam/tree/v6.8.2) | ![iam](docs/coverage/bars/aws-iam.svg) 0 of 0 | 0 of 0 | 11 of 17 | blocked |
| [`cloudwatch`](https://github.com/terraform-aws-modules/terraform-aws-cloudwatch/tree/v6.0.0) | ![cloudwatch](docs/coverage/bars/aws-cloudwatch.svg) 0 of 0 | 0 of 0 | 5 of 11 | blocked |
| [`key-pair`](https://github.com/terraform-aws-modules/terraform-aws-key-pair/tree/v3.0.1) | ![key-pair](docs/coverage/bars/aws-key-pair.svg) 0 of 10 | 0 of 11 | 0 of 1 | blocked |
| [`opensearch`](https://github.com/terraform-aws-modules/terraform-aws-opensearch/tree/v2.11.1) | ![opensearch](docs/coverage/bars/aws-opensearch.svg) 0 of 47 | 0 of 14 | 14 of 16 | blocked |
| [`msk-kafka-cluster`](https://github.com/terraform-aws-modules/terraform-aws-msk-kafka-cluster/tree/v3.3.1) | ![msk-kafka-cluster](docs/coverage/bars/aws-msk-kafka-cluster.svg) 0 of 59 | 0 of 33 | 7 of 14 | blocked |
| [`managed-service-prometheus`](https://github.com/terraform-aws-modules/terraform-aws-managed-service-prometheus/tree/v4.3.1) | ![managed-service-prometheus](docs/coverage/bars/aws-managed-service-prometheus.svg) 0 of 20 | 0 of 3 | 4 of 6 | blocked |
| [`datadog-forwarders`](https://github.com/terraform-aws-modules/terraform-aws-datadog-forwarders/tree/v7.2.1) | ![datadog-forwarders](docs/coverage/bars/aws-datadog-forwarders.svg) 0 of 146 | 0 of 82 | 6 of 9 | blocked |
| [`dms`](https://github.com/terraform-aws-modules/terraform-aws-dms/tree/v2.6.2) | ![dms](docs/coverage/bars/aws-dms.svg) 0 of 53 | 0 of 23 | 3 of 11 | blocked |

### Azure: Azure Verified Modules

6 ported, 31 partial, 0 blocked, 0 not started.

**Ported and partial**

| Module | Variables covered | Outputs | Resource types | Status |
| --- | --- | ---: | ---: | --- |
| [`avm-res-network-virtualnetwork`](https://github.com/Azure/terraform-azurerm-avm-res-network-virtualnetwork/tree/v0.23.0) ([chart](charts/azure/avm-res-network-virtualnetwork)) | ![avm-res-network-virtualnetwork](docs/coverage/bars/azure-avm-res-network-virtualnetwork.svg) 19 of 22 | 5 of 6 | 5 | partial |
| [`avm-res-network-networksecuritygroup`](https://github.com/Azure/terraform-azurerm-avm-res-network-networksecuritygroup/tree/v0.6.0) ([chart](charts/azure/avm-res-network-networksecuritygroup)) | ![avm-res-network-networksecuritygroup](docs/coverage/bars/azure-avm-res-network-networksecuritygroup.svg) 9 of 13 | 3 of 3 | 1 | partial |
| [`avm-res-storage-storageaccount`](https://github.com/Azure/terraform-azurerm-avm-res-storage-storageaccount/tree/v0.11.0) ([chart](charts/azure/avm-res-storage-storageaccount)) | ![avm-res-storage-storageaccount](docs/coverage/bars/azure-avm-res-storage-storageaccount.svg) 57 of 63 | 10 of 11 | 2 | partial |
| [`avm-res-keyvault-vault`](https://github.com/Azure/terraform-azurerm-avm-res-keyvault-vault/tree/v0.13.0) ([chart](charts/azure/avm-res-keyvault-vault)) | ![avm-res-keyvault-vault](docs/coverage/bars/azure-avm-res-keyvault-vault.svg) 29 of 34 | 8 of 8 | 5 | partial |
| [`avm-res-compute-virtualmachine`](https://github.com/Azure/terraform-azurerm-avm-res-compute-virtualmachine/tree/v0.21.0) ([chart](charts/azure/avm-res-compute-virtualmachine)) | ![avm-res-compute-virtualmachine](docs/coverage/bars/azure-avm-res-compute-virtualmachine.svg) 71 of 74 | 9 of 13 | 20 | partial |
| [`avm-res-resources-resourcegroup`](https://github.com/Azure/terraform-azurerm-avm-res-resources-resourcegroup/tree/v0.5.0) ([chart](charts/azure/avm-res-resources-resourcegroup)) | ![avm-res-resources-resourcegroup](docs/coverage/bars/azure-avm-res-resources-resourcegroup.svg) 7 of 10 | 3 of 4 | 2 | partial |
| [`avm-res-managedidentity-userassignedidentity`](https://github.com/Azure/terraform-azurerm-avm-res-managedidentity-userassignedidentity/tree/v0.6.0) ([chart](charts/azure/avm-res-managedidentity-userassignedidentity)) | ![avm-res-managedidentity-userassignedidentity](docs/coverage/bars/azure-avm-res-managedidentity-userassignedidentity.svg) 9 of 9 | 5 of 6 | 4 | ported |
| [`avm-res-operationalinsights-workspace`](https://github.com/Azure/terraform-azurerm-avm-res-operationalinsights-workspace/tree/v0.5.1) ([chart](charts/azure/avm-res-operationalinsights-workspace)) | ![avm-res-operationalinsights-workspace](docs/coverage/bars/azure-avm-res-operationalinsights-workspace.svg) 30 of 31 | 2 of 3 | 20 | partial |
| [`avm-res-network-routetable`](https://github.com/Azure/terraform-azurerm-avm-res-network-routetable/tree/v0.6.0) ([chart](charts/azure/avm-res-network-routetable)) | ![avm-res-network-routetable](docs/coverage/bars/azure-avm-res-network-routetable.svg) 10 of 11 | 3 of 4 | 6 | partial |
| [`avm-res-network-natgateway`](https://github.com/Azure/terraform-azurerm-avm-res-network-natgateway/tree/v0.3.2) ([chart](charts/azure/avm-res-network-natgateway)) | ![avm-res-network-natgateway](docs/coverage/bars/azure-avm-res-network-natgateway.svg) 17 of 18 | 2 of 3 | 4 | partial |
| [`avm-res-network-privatednszone`](https://github.com/Azure/terraform-azurerm-avm-res-network-privatednszone/tree/v0.6.0) ([chart](charts/azure/avm-res-network-privatednszone)) | ![avm-res-network-privatednszone](docs/coverage/bars/azure-avm-res-network-privatednszone.svg) 17 of 19 | 11 of 12 | 12 | partial |
| [`avm-res-network-publicipaddress`](https://github.com/Azure/terraform-azurerm-avm-res-network-publicipaddress/tree/v0.2.1) ([chart](charts/azure/avm-res-network-publicipaddress)) | ![avm-res-network-publicipaddress](docs/coverage/bars/azure-avm-res-network-publicipaddress.svg) 21 of 21 | 4 of 4 | 4 | ported |
| [`avm-res-network-loadbalancer`](https://github.com/Azure/terraform-azurerm-avm-res-network-loadbalancer/tree/v0.5.0) ([chart](charts/azure/avm-res-network-loadbalancer)) | ![avm-res-network-loadbalancer](docs/coverage/bars/azure-avm-res-network-loadbalancer.svg) 22 of 23 | 5 of 7 | 13 | partial |
| [`avm-res-containerregistry-registry`](https://github.com/Azure/terraform-azurerm-avm-res-containerregistry-registry/tree/v0.9.0) ([chart](charts/azure/avm-res-containerregistry-registry)) | ![avm-res-containerregistry-registry](docs/coverage/bars/azure-avm-res-containerregistry-registry.svg) 32 of 35 | 10 of 12 | 10 | partial |
| [`avm-res-network-firewallpolicy`](https://github.com/Azure/terraform-azurerm-avm-res-network-firewallpolicy/tree/v0.3.4) ([chart](charts/azure/avm-res-network-firewallpolicy)) | ![avm-res-network-firewallpolicy](docs/coverage/bars/azure-avm-res-network-firewallpolicy.svg) 21 of 22 | 1 of 2 | 5 | partial |
| [`avm-res-containerservice-managedcluster`](https://github.com/Azure/terraform-azurerm-avm-res-containerservice-managedcluster/tree/v0.9.0) ([chart](charts/azure/avm-res-containerservice-managedcluster)) | ![avm-res-containerservice-managedcluster](docs/coverage/bars/azure-avm-res-containerservice-managedcluster.svg) 66 of 73 | 23 of 26 | 3 | partial |
| [`avm-res-dbforpostgresql-flexibleserver`](https://github.com/Azure/terraform-azurerm-avm-res-dbforpostgresql-flexibleserver/tree/v0.2.3) ([chart](charts/azure/avm-res-dbforpostgresql-flexibleserver)) | ![avm-res-dbforpostgresql-flexibleserver](docs/coverage/bars/azure-avm-res-dbforpostgresql-flexibleserver.svg) 39 of 40 | 6 of 6 | 11 | partial |
| [`avm-res-cognitiveservices-account`](https://github.com/Azure/terraform-azurerm-avm-res-cognitiveservices-account/tree/v0.11.1) ([chart](charts/azure/avm-res-cognitiveservices-account)) | ![avm-res-cognitiveservices-account](docs/coverage/bars/azure-avm-res-cognitiveservices-account.svg) 39 of 41 | 7 of 11 | 9 | partial |
| [`avm-ptn-alz-sub-vending`](https://github.com/Azure/terraform-azure-avm-ptn-alz-sub-vending/tree/v0.3.4) ([chart](charts/azure/avm-ptn-alz-sub-vending)) | ![avm-ptn-alz-sub-vending](docs/coverage/bars/azure-avm-ptn-alz-sub-vending.svg) 28 of 29 | 14 of 14 | 13 | partial |
| [`avm-res-insights-component`](https://github.com/Azure/terraform-azurerm-avm-res-insights-component/tree/v0.5.0) ([chart](charts/azure/avm-res-insights-component)) | ![avm-res-insights-component](docs/coverage/bars/azure-avm-res-insights-component.svg) 21 of 25 | 5 of 6 | 2 | partial |
| [`avm-res-app-containerapp`](https://github.com/Azure/terraform-azurerm-avm-res-app-containerapp/tree/v0.9.0) ([chart](charts/azure/avm-res-app-containerapp)) | ![avm-res-app-containerapp](docs/coverage/bars/azure-avm-res-app-containerapp.svg) 23 of 24 | 12 of 12 | 4 | partial |
| [`avm-res-web-site`](https://github.com/Azure/terraform-azurerm-avm-res-web-site/tree/v0.24.1) ([chart](charts/azure/avm-res-web-site)) | ![avm-res-web-site](docs/coverage/bars/azure-avm-res-web-site.svg) 91 of 99 | 13 of 14 | 3 | partial |
| [`avm-res-network-privateendpoint`](https://github.com/Azure/terraform-azurerm-avm-res-network-privateendpoint/tree/v0.3.1) ([chart](charts/azure/avm-res-network-privateendpoint)) | ![avm-res-network-privateendpoint](docs/coverage/bars/azure-avm-res-network-privateendpoint.svg) 17 of 21 | 5 of 5 | 1 | partial |
| [`avm-res-authorization-roleassignment`](https://github.com/Azure/terraform-azurerm-avm-res-authorization-roleassignment/tree/v0.3.1) ([chart](charts/azure/avm-res-authorization-roleassignment)) | ![avm-res-authorization-roleassignment](docs/coverage/bars/azure-avm-res-authorization-roleassignment.svg) 17 of 31 | 11 of 11 | 3 | partial |
| [`avm-res-network-bastionhost`](https://github.com/Azure/terraform-azurerm-avm-res-network-bastionhost/tree/v0.9.0) ([chart](charts/azure/avm-res-network-bastionhost)) | ![avm-res-network-bastionhost](docs/coverage/bars/azure-avm-res-network-bastionhost.svg) 21 of 21 | 3 of 4 | 4 | ported |
| [`avm-res-sql-server`](https://github.com/Azure/terraform-azurerm-avm-res-sql-server/tree/v0.2.1) ([chart](charts/azure/avm-res-sql-server)) | ![avm-res-sql-server](docs/coverage/bars/azure-avm-res-sql-server.svg) 26 of 28 | 6 of 8 | 10 | partial |
| [`avm-res-network-azurefirewall`](https://github.com/Azure/terraform-azurerm-avm-res-network-azurefirewall/tree/v0.5.0) ([chart](charts/azure/avm-res-network-azurefirewall)) | ![avm-res-network-azurefirewall](docs/coverage/bars/azure-avm-res-network-azurefirewall.svg) 18 of 23 | 2 of 4 | 1 | partial |
| [`avm-res-web-serverfarm`](https://github.com/Azure/terraform-azurerm-avm-res-web-serverfarm/tree/v2.0.8) ([chart](charts/azure/avm-res-web-serverfarm)) | ![avm-res-web-serverfarm](docs/coverage/bars/azure-avm-res-web-serverfarm.svg) 25 of 27 | 2 of 2 | 1 | partial |
| [`avm-ptn-alz`](https://github.com/Azure/terraform-azurerm-avm-ptn-alz/tree/v0.22.0) ([chart](charts/azure/avm-ptn-alz)) | ![avm-ptn-alz](docs/coverage/bars/azure-avm-ptn-alz.svg) 18 of 26 | 7 of 7 | 3 | partial |
| [`avm-res-documentdb-databaseaccount`](https://github.com/Azure/terraform-azurerm-avm-res-documentdb-databaseaccount/tree/v0.12.0) ([chart](charts/azure/avm-res-documentdb-databaseaccount)) | ![avm-res-documentdb-databaseaccount](docs/coverage/bars/azure-avm-res-documentdb-databaseaccount.svg) 38 of 38 | 43 of 47 | 16 | ported |
| [`avm-res-network-dnsresolver`](https://github.com/Azure/terraform-azurerm-avm-res-network-dnsresolver/tree/v0.8.0) ([chart](charts/azure/avm-res-network-dnsresolver)) | ![avm-res-network-dnsresolver](docs/coverage/bars/azure-avm-res-network-dnsresolver.svg) 10 of 10 | 7 of 7 | 8 | ported |
| [`avm-res-cache-redis`](https://github.com/Azure/terraform-azurerm-avm-res-cache-redis/tree/v0.5.0) ([chart](charts/azure/avm-res-cache-redis)) | ![avm-res-cache-redis](docs/coverage/bars/azure-avm-res-cache-redis.svg) 31 of 31 | 4 of 5 | 10 | partial |
| [`avm-res-app-managedenvironment`](https://github.com/Azure/terraform-azurerm-avm-res-app-managedenvironment/tree/v0.6.0) ([chart](charts/azure/avm-res-app-managedenvironment)) | ![avm-res-app-managedenvironment](docs/coverage/bars/azure-avm-res-app-managedenvironment.svg) 67 of 72 | 16 of 18 | 1 | partial |
| [`avm-res-network-applicationgateway`](https://github.com/Azure/terraform-azurerm-avm-res-network-applicationgateway/tree/v0.6.0) ([chart](charts/azure/avm-res-network-applicationgateway)) | ![avm-res-network-applicationgateway](docs/coverage/bars/azure-avm-res-network-applicationgateway.svg) 46 of 50 | 10 of 11 | 4 | partial |
| [`avm-ptn-network-private-link-private-dns-zones`](https://github.com/Azure/terraform-azurerm-avm-ptn-network-private-link-private-dns-zones/tree/v0.23.2) ([chart](charts/azure/avm-ptn-network-private-link-private-dns-zones)) | ![avm-ptn-network-private-link-private-dns-zones](docs/coverage/bars/azure-avm-ptn-network-private-link-private-dns-zones.svg) 18 of 19 | 3 of 3 | 1 | partial |
| [`avm-res-network-ddosprotectionplan`](https://github.com/Azure/terraform-azurerm-avm-res-network-ddosprotectionplan/tree/v0.3.0) ([chart](charts/azure/avm-res-network-ddosprotectionplan)) | ![avm-res-network-ddosprotectionplan](docs/coverage/bars/azure-avm-res-network-ddosprotectionplan.svg) 7 of 7 | 3 of 3 | 3 | ported |
| [`avm-ptn-alz-management`](https://github.com/Azure/terraform-azurerm-avm-ptn-alz-management/tree/v0.10.0) ([chart](charts/azure/avm-ptn-alz-management)) | ![avm-ptn-alz-management](docs/coverage/bars/azure-avm-ptn-alz-management.svg) 29 of 30 | 6 of 8 | 8 | partial |

Every module, variable and output: [`modules.csv`](docs/coverage/modules.csv), [`variables.csv`](docs/coverage/variables.csv), [`outputs.csv`](docs/coverage/outputs.csv), [`resource-types.csv`](docs/coverage/resource-types.csv). `task coverage` regenerates this section and those files; `task coverage-check` fails when they are out of date.
<!-- coverage:end -->

Licensed under Apache-2.0 (`LICENSE`); the charts are derived from Cloud
Foundation Fabric, Copyright Google LLC, Apache-2.0 (`NOTICE`).
