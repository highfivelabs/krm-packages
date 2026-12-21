# Measuring per-directory `.gtfo.yaml` decisions

**Recommendation: adjust, then build.** Use a sparse decision file, keyed
rules for repeated objects, and immutable evidence for values Terraform
source cannot supply. Prove deterministic generation on one source-only
import and one state-backed import before replacing today's structure map.

This is the measurement step of BND-516. The drafts cover the six public
trees from the earlier structure survey. [Survey replay](https://github.com/highfivelabs/krm-packages/pull/309)
They include deliberate decisions about target names, grouping, and access
ownership. The file sizes are a lower bound for a real cutover. The public
trees have zero checked-in state snapshots. Every fixture is effectively
`draft`, including examples that have a synthetic render proof.

## Draft format

A `.gtfo.yaml` is YAML. Unknown and duplicate keys are errors.

| Field | Meaning |
| --- | --- |
| `apiVersion`, `kind` | `gtfo.highfivelabs.dev/v1` and `Decisions`. Required at the estate root. `apiVersion` names the input schema. |
| `status` | `draft`, `proved`, or `cut-over`. Proof and cutover require a receipt matching the inputs and artifact digests. |
| `evidence` | Optional `manifest`, `digest`, and `receipt` references. The manifest resolves the scope's state snapshots, input captures, schemas and module lock. No fixture records a real receipt. |
| `stateOwners` | Original inventory state-owner names, scoped to the unit. Required to declare `cut-over`. They project to confirmed `tfCutover` ownership in the import map. |
| `stack` | Optional `template`, `instance`, `environment`, `team`, and `components`. The last maps relative unit paths to Component names and assigns stack membership. Authored stacks use the unit paths from Terragrunt. |
| `component`, `componentId` | Unit-local Component name and optional stable identity. A conflicting stack membership name is an error. Set the identity explicitly to carry it across a directory move. Otherwise derive it from the source unit path. |
| `package` | A module's chosen Bundt Package name, Helm chart name and chart version. Callers inherit this declaration. |
| `bindings` | Map Terraform variables or unit inputs to chart values. The default mode is `direct`. `capturedInput` selects a resolved input. `capturedField` selects a state field by address and field path. `secretRef` selects a supported Secret-reference adapter. `splitObjects` requests a typed block-to-object adapter. |
| `objects` | Exact Terraform instance addresses mapped to one or more object identities. A target has Kubernetes `group`, `kind` and `name`. Its namespace comes from placement unless explicitly given. The provider identity and adoption parameters come from evidence. |
| `rules` | A typed mapping for an address family or nested block. `identityHash` uses the first 12 lowercase hex characters of SHA-256 over the canonical JSON tuple of identity fields, in declared order. |
| `sourcePins` | Immutable Git commit for a floating source request, keyed by lowercase GitHub owner/repo and requested ref, or registry source and constraint. The resolved source lock records the entire transitive closure, including already-pinned dependencies. |
| `pending` | Missing evidence or an adapter requirement, keyed by address, field or scope. A draft can still emit a map and partial views. Each pending entry blocks proof and cutover. |

The closest ancestor supplies the version, draft default and applicable source
pins. Read a module's choices in its own source tree, then apply caller-local
binding and object overrides by key. A state address is scoped to its unit.
An exact object entry wins over a rule for its address family. A nested block
rule still applies to the blocks of that object. Fail on duplicate targets,
overlapping rules or a selector with no match outside a draft.

Plain variable bindings, dependency edges and uniquely mapped identities
follow pinned rules. Derivation reads the source closure, resolved decisions,
pinned CRD schemas and kind mappings, and a frozen evidence set where
required. The same inputs feed every output. Use relative paths and stable
sort keys, with no host paths, clocks or ambient environment in the generated
bytes. `gtfo check` would replay those inputs and report a diff. Each
directory's `CODEOWNERS` approves its decisions.

**Decided (BND-530, Brandon, 2026-12-14):** gtfo's files are versioned the
Kubernetes way, with `apiVersion: gtfo.highfivelabs.dev/v1` and a `kind`, and
carry no gtfo version of their own. The gtfo build is provenance on what it
writes: the `hfl.dev/gtfo-build` annotation on each generated chart, and the
statement beside an import bundle.

### Import bundle alignment

The authoring format follows the planned BND-495 import bundle model of
Packages, StackTemplates, StackInstances, Components, wiring, identities and
proofs. The bundle manifest has its own `apiVersion` and records source provenance
and digests for the map, ChartSpecs, charts,
StackTemplates, StackInstances, wiring, ledger and proofs. Include Package
YAML and diagrams in the artifact list when present. Record decision-file
and evidence-manifest digests as provenance. The ledger ties Terraform
addresses to objects. `bnt import` consumes the bundle.

Keep sensitive values in restricted evidence storage. A committed decision
can point to an evidence slot or a Secret reference. Expose only the safe
projection needed for import. Scope proofs to the resolved decisions, source
closure, state or source cases, schemas and generator. Post-cutover retention
is open. Retiring the Terraform source closes the regeneration window unless
the immutable source closure is retained separately.

## Two directories

The simple Azure resource-group unit inherits the root version and status.
Its module ties `resource_group_name` to the chart's `codeName`. The chosen
Kubernetes name differs from the provider name, whose identity comes from
state.

```yaml
objects:
  azurerm_resource_group.default:
    - {group: resources.azure.com, kind: ResourceGroup, name: daily-rg}
```

See the [unit decisions](../../testdata/gtfo-files/terraform-terragrunt-azure-example/environments/daily/us/resource-group/.gtfo.yaml)
and [module decisions](../../testdata/gtfo-files/terraform-terragrunt-azure-example/modules/resource-group/.gtfo.yaml).
Today's scoped synthetic replay produced a chart and StackInstance using
current default names.

The BigQuery landing unit assembles its dataset ID from a Terragrunt
dependency output. Its module has dynamic access blocks. The design
chooses a dedicated object per access entry with a stable key over the
normalized role and principal.

```yaml
bindings:
  dataset_id: {value: datasetId, mode: capturedInput}
  access: {value: datasetAccess, mode: splitObjects}
objects:
  google_bigquery_dataset.main:
    - {group: bigquery.cnrm.cloud.google.com, kind: BigQueryDataset, name: landing}
rules:
  - address: google_bigquery_dataset.main
    block: access
    identity: [role, principalKind, principal]
    target: {group: bigquery.cnrm.cloud.google.com, kind: BigQueryDatasetAccess}
    name: {prefix: landing-access, from: identityHash}
pending:
  'google_bigquery_dataset.main#access': [state, accessNormalization]
```

The scoped synthetic chart proved with two access entries inline. Splitting
the entries is an ownership choice. The adapter must normalize each
supported principal shape before emitting any split. The same rule can
cover two entries or two hundred. An exact override is still available for
a destination whose name has already been chosen. [BigQuery fixture](../../testdata/gtfo-files/terragrunt-gcp-org-automation/live/non-production/development/platform/dp-dev-01/europe-west2/bigquery/landing-example/.gtfo.yaml)

### What required decisions

| Construct | Survey evidence | Explicit entry |
| --- | --- | --- |
| `count` | Both reference-architecture ACM callers have `aws_acm_certificate.this[0]` when the create flag is enabled. Both turn DNS validation off. | One exact mapping per caller for its chosen certificate name. The zero-count validation resources add no entry. Enabling validation would require the provider's record data. |
| `for_each` | The Azure app's pool names come from the keys `managerpool` and `workerpool`, even though the second input repeats the nested name of the first. The GCP folders module keys folders by `toset(var.names)`. | Two exact Azure mappings for the custom names. A shared transform can use one keyed rule. Default folder names follow the key without an entry. The AKS adapter and real state remain pending. |
| Dynamic blocks | BigQuery's two synthetic access blocks proved as inline fields. The all-variable source replay produced invalid values YAML on the access case. | The draft selects one split rule. A known, lossless inline translation adds no decision. Invalid YAML is a composer gap. |
| Computed expressions | A provider data source supplies the MeteorOps VM's zone. BigQuery reads a project output and transforms it. Azure networking refers to its own VNet name. | Capture the VM state field and the resolved BigQuery input in evidence. Pure expressions over frozen inputs add no entry. |

The two Azure pool overrides occupy four lines and 318 bytes. Each
additional exception of that shape adds a comparable row pair. In the
BigQuery example the block rule occupies five lines and 243 bytes, with
the same entry count regardless of the number of supported principals.
These are costs of the proposed authoring format.

## Measurement method

Built gtfo at `0c1900641818492fb75aedb34e3d189bb2306c7e` with
Config Connector `v1.160.0`, the gtfo commit's default extension CRDs,
and Helm `v4.3.2` for the source and synthetic-state probes.
Clone the public revisions below outside this checkout. From `gtfo/`,
build with `go build -o "$scratch/gtfo" ./cmd/gtfo`.

```sh
gtfo structure --estate "$checkout" --out "$out/map.yaml"
gtfo structure diagram --estate "$checkout" --map "$out/map.yaml"
gtfo units --estate "$checkout" --map "$out/map.yaml" --kcc "$kcc" --out "$out/units"
gtfo compose --source "$module_checkout" --single "$package" --kcc "$kcc" --out "$out/compose/$package"
```

The map replay follows the earlier survey and uses local module sources when
available. For a per-directory diagram, retain just that StackInstance in a
copy of the whole-estate map and run `structure diagram` with the same
estate. Each slice has its own scene headers, so these sizes need not sum to
the whole-estate diagram.

The public inputs produced zero unit charts, values, Package YAML or
StackInstances. `units` requires state before it writes adoption
documents. The authored-stack checkout has two declared stack directories
but no generated roots, so the clean checkout produced no map or diagram.

The source replay calls `compose` once per Package from its local or
detached Git module checkout. It measures the built-in synthetic input
cases and includes complete chart directories written before a failed
proof. gtfo's source evaluator reports unread registry children. The org
map also leaves 11 Terragrunt unit sources unresolved, including the
load-balancer and firewall examples with nested includes. Their directory
rows have no source chart. This
baseline measures current output, including gaps in module and provider
support.

Counts are newline characters and uncompressed bytes (`wc -l -c`),
including headers. Chart includes `Chart.yaml`, ChartSpec, templates, the
chart README and `.helmignore`. Values includes `values.yaml`, its JSON
schema and instance values. Package is `package.yaml`. StackInstance is
the adoption document alone, excluding the StackTemplate and wiring plan.
Diagram includes Excalidraw and SVG. Maps, logs, ledgers and proofs are
outside these totals. Every chart is counted once per repo. The directory
table attributes it to its module directory when local and distinct,
otherwise to its first caller. A dash means no physical file attributed to
that row.

## Repository measurements

Cells show **lines / bytes**. Chart, Values and Package (¹) are produced by the
source-only replay. The StackInstance and diagram columns use the clean public
inputs. The counts of source charts with a passing render are in parentheses.

| Repository | Units | Source charts (pass) | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| [`terragrunt-infrastructure-live-example`](https://github.com/gruntwork-io/terragrunt-infrastructure-live-example/tree/d106b47) | 6 | 1 (0) | 12 / 347 | 1,667 / 70,743 | 237 / 7,430 | 15 / 517 | — | 1,713 / 59,059 |
| [`terragrunt-infrastructure-live-stacks-example`](https://github.com/gruntwork-io/terragrunt-infrastructure-live-stacks-example/tree/753aa3b) | 0 | 2 (2) | 19 / 635 | 3,452 / 137,619 | 558 / 17,465 | 29 / 747 | — | — |
| [`terragrunt-reference-architecture`](https://github.com/antonbabenko/terragrunt-reference-architecture/tree/1c414c7) | 16 | 7 (2) | 18 / 742 | 99,513 / 3,593,680 | 6,423 / 188,024 | 100 / 2,632 | — | 5,900 / 200,773 |
| [`terragrunt-gcp-projects`](https://github.com/MeteorOps/terragrunt-gcp-projects/tree/24bb459) | 2 | 1 (1) | 17 / 698 | 1,531 / 64,098 | 249 / 8,111 | 15 / 491 | — | 928 / 30,968 |
| [`terragrunt-gcp-org-automation`](https://github.com/spolspol/terragrunt-gcp-org-automation/tree/3f167d3) | 87 | 23 (5) | 28 / 1,088 | 176,453 / 8,827,374 | 36,300 / 1,317,150 | 356 / 11,595 | — | 46,366 / 1,920,048 |
| [`terraform-terragrunt-azure-example`](https://github.com/betarabbit/terraform-terragrunt-azure-example/tree/d4d7ead) | 3 | 2 (1) | 30 / 1,340 | 2,991 / 121,230 | 512 / 16,068 | 31 / 960 | — | 1,662 / 56,202 |
| **Total** | 114 | 36 (11) | 124 / 4,850 | 285,607 / 12,814,744 | 44,279 / 1,554,248 | 546 / 16,942 | — | 56,569 / 2,267,050 |

The 26 decision files have a median of 3 lines and 129 bytes. The largest
is 14 lines and 610 bytes. Together they are 4,850 bytes across the six
trees. Current source-only chart, values and Package files total 14,385,934
bytes, before diagrams. ChartSpecs include the generated input cases, and
every chart includes shared helpers. These totals measure review surface.
They give no upper bound on decision-file size as the number of exceptions
grows. Only 11 of 36 source-rendered chart directories passed their render
check. The two separately scoped synthetic state runs put the decisions at
3 and 14 lines and the generated StackInstances at 22 and 24 lines.

Build once the keyed rule covers repeated objects without one row per
address, and the source and state replays can identify the exact evidence
needed. If real imports routinely need individual targets or literal field
copies, measure those cases before expanding the schema. A real state-backed
import with repeated instances is the remaining test of the size claim.

## Scoped synthetic-state measurements

These rerun `units` for one directory at a time with a state written by the
existing `ReadModule` and `Module.Evaluate` APIs. The replay serializes the
evaluated format-4 state and its nonsensitive outputs. Each chart passed its
render proof. The StackInstance count measures the bytes after the YAML
document delimiter in the generated adoption file.

| Unit | .gtfo.yaml | Chart | Values | Package | StackInstance | Diagram |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `environments/daily/us/resource-group` | 3 / 115 | 1,249 / 52,202 | 160 / 5,358 | 15 / 439 | 22 / 513 | 472 / 15,845 |
| `live/non-production/development/platform/dp-dev-01/europe-west2/bigquery/landing-example` | 14 / 571 | 1,599 / 69,708 | 160 / 5,491 | 15 / 438 | 24 / 709 | 512 / 19,270 |

The Azure input was `resource_group_name=example-daily-rg` with
`location=eastus`. BigQuery used `project_id=example-project`,
`dataset_id=example_landing`, and two `access` objects pairing `READER` with
`projectReaders` and `WRITER` with `projectWriters` via `special_group`.
Run `structure --estate` on the single unit, then pass the synthetic
file to `units --state UNIT=FILE`. For BigQuery map the Git source to the
detached v10.1.0 checkout with `--source-map`.

## Directory measurements

Each table includes the discovered unit directories, stack owners and local
module directories that have chart output or a decision file. A missing
`.gtfo.yaml` uses inherited defaults. An unread source or missing state can still
leave decisions open. The authored-stack table lists authored stack parents
and catalog unit paths. Those paths are declared in HCL and lack current
structure-map output.

<details>
<summary>terragrunt-infrastructure-live-example</summary>

| Directory | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram | Source replay |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `.` | 3 / 89 | — | — | — | — | — | — |
| `non-prod/us-east-1/qa` | 3 / 86 | — | — | — | — | 761 / 25,300 | — |
| `non-prod/us-east-1/qa/mysql` | — | — | — | — | — | — | no chart |
| `non-prod/us-east-1/qa/webserver-cluster` | — | 1,667 / 70,743 | 237 / 7,430 | 15 / 517 | — | — | unproved chart |
| `non-prod/us-east-1/stage` | 3 / 86 | — | — | — | — | 761 / 25,645 | — |
| `non-prod/us-east-1/stage/mysql` | — | — | — | — | — | — | no chart |
| `non-prod/us-east-1/stage/webserver-cluster` | — | — | — | — | — | — | shares non-prod/us-east-1/qa/webserver-cluster |
| `prod/us-east-1/prod` | 3 / 86 | — | — | — | — | 761 / 25,436 | — |
| `prod/us-east-1/prod/mysql` | — | — | — | — | — | — | no chart |
| `prod/us-east-1/prod/webserver-cluster` | — | — | — | — | — | — | shares non-prod/us-east-1/qa/webserver-cluster |

</details>

<details>
<summary>terragrunt-infrastructure-live-stacks-example</summary>

| Directory | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram | Source replay |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `.` | 5 / 205 | — | — | — | — | — | — |
| `non-prod/us-east-1/stateful-lambda-service` | 7 / 214 | — | — | — | — | — | — |
| `non-prod/us-east-1/stateful-lambda-service/db` | — | — | — | — | — | — | no chart |
| `non-prod/us-east-1/stateful-lambda-service/roles/lambda-iam-role-to-dynamodb` | — | 1,338 / 53,750 | 214 / 6,738 | 15 / 380 | — | — | synthetic render passed |
| `non-prod/us-east-1/stateful-lambda-service/service` | — | 2,114 / 83,869 | 344 / 10,727 | 14 / 367 | — | — | synthetic render passed |
| `prod/us-east-1/stateful-lambda-service` | 7 / 216 | — | — | — | — | — | — |
| `prod/us-east-1/stateful-lambda-service/db` | — | — | — | — | — | — | no chart |
| `prod/us-east-1/stateful-lambda-service/roles/lambda-iam-role-to-dynamodb` | — | — | — | — | — | — | shares non-prod/us-east-1/stateful-lambda-service/roles/lambda-iam-role-to-dynamodb |
| `prod/us-east-1/stateful-lambda-service/service` | — | — | — | — | — | — | shares non-prod/us-east-1/stateful-lambda-service/service |

</details>

<details>
<summary>terragrunt-reference-architecture</summary>

| Directory | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram | Source replay |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `.` | 6 / 296 | — | — | — | — | — | — |
| `acme-master/eu-central-1/ecr-repositories` | 3 / 110 | — | — | — | — | 761 / 27,107 | — |
| `acme-master/eu-central-1/ecr-repositories/acme-api` | — | — | — | — | — | — | no chart |
| `acme-master/eu-central-1/ecr-repositories/acme-launcher` | — | — | — | — | — | — | no chart |
| `acme-master/eu-west-1` | — | — | — | — | — | 567 / 18,495 | — |
| `acme-master/eu-west-1/s3-bucket-artifacts` | — | 3,548 / 141,386 | 865 / 24,970 | 14 / 346 | — | — | unproved chart |
| `acme-master/global` | — | — | — | — | — | 761 / 24,799 | — |
| `acme-master/global/iam-account` | — | 2,259 / 93,633 | 541 / 17,669 | 14 / 372 | — | — | unproved chart |
| `acme-master/global/organizations` | — | — | — | — | — | — | shares modules/organizations |
| `acme-prod/eu-central-1` | — | — | — | — | — | 1,992 / 66,584 | — |
| `acme-prod/eu-central-1/acm` | 3 / 129 | — | — | — | — | — | no chart |
| `acme-prod/eu-central-1/alb` | — | 3,446 / 123,971 | 690 / 18,250 | 14 / 352 | — | — | unproved chart |
| `acme-prod/eu-central-1/alb-security-group` | — | 39,174 / 915,092 | 169 / 5,776 | 14 / 365 | — | — | synthetic render passed |
| `acme-prod/eu-central-1/aws-data` | — | — | — | — | — | — | no chart |
| `acme-prod/eu-central-1/vpc` | — | — | — | — | — | — | no chart |
| `acme-prod/global` | — | — | — | — | — | 887 / 29,188 | — |
| `acme-prod/global/iam-account` | — | — | — | — | — | — | shares acme-master/global/iam-account |
| `acme-prod/global/iam-assumable-roles` | — | — | — | — | — | — | no chart |
| `acme-prod/us-east-1` | — | — | — | — | — | 567 / 17,891 | — |
| `acme-prod/us-east-1/acm` | 3 / 129 | — | — | — | — | — | no chart |
| `acme-serverless` | — | — | — | — | — | 1,565 / 51,167 | — |
| `acme-serverless/api-gateway` | — | 7,901 / 308,107 | 1,742 / 48,841 | 14 / 344 | — | — | unproved chart |
| `acme-serverless/lambda` | — | 41,746 / 1,949,221 | 2,239 / 66,786 | 14 / 351 | — | — | unproved chart |
| `acme-serverless/tmp` | 3 / 78 | — | — | — | — | — | no chart |
| `modules/aws-data` | — | — | — | — | — | — | no chart |
| `modules/organizations` | — | 1,439 / 62,270 | 177 / 5,732 | 16 / 502 | — | — | synthetic render passed |

</details>

<details>
<summary>terragrunt-gcp-projects</summary>

| Directory | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram | Source replay |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `.` | 6 / 273 | — | — | — | — | — | — |
| `my-project/us-central1/rnd-1` | 4 / 96 | — | — | — | — | 928 / 30,968 | — |
| `my-project/us-central1/rnd-1/my-app` | 7 / 329 | 1,531 / 64,098 | 249 / 8,111 | 15 / 491 | — | — | synthetic render passed |
| `my-project/us-central1/rnd-1/vpc` | — | — | — | — | — | — | no chart |

</details>

<details>
<summary>terragrunt-gcp-org-automation</summary>

| Directory | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram | Source replay |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `.` | 5 / 202 | — | — | — | — | — | — |
| `live/non-production` | — | — | — | — | — | 567 / 18,553 | — |
| `live/non-production/development` | — | — | — | — | — | 887 / 31,102 | — |
| `live/non-production/development/folder` | — | 1,450 / 59,095 | 149 / 4,975 | 14 / 364 | — | — | synthetic render passed |
| `live/non-production/development/folder-iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions` | — | — | — | — | — | 928 / 33,735 | — |
| `live/non-production/development/functions/fn-dev-01` | — | — | — | — | — | 1,248 / 47,702 | — |
| `live/non-production/development/functions/fn-dev-01/artifact-registry` | — | — | — | — | — | 604 / 22,841 | — |
| `live/non-production/development/functions/fn-dev-01/artifact-registry/container-images` | — | 2,403 / 95,375 | 471 / 15,140 | 17 / 635 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/cloud-armor` | — | — | — | — | — | 604 / 22,850 | — |
| `live/non-production/development/functions/fn-dev-01/cloud-armor/cloud-run-lb-policy` | — | 3,416 / 141,333 | 803 / 25,873 | 14 / 385 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/certificate-manager` | — | — | — | — | — | 604 / 22,931 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/certificate-manager/api-lb-cert` | — | 1,639 / 68,684 | 251 / 9,428 | 14 / 424 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/cloud-run` | 3 / 101 | — | — | — | — | 1,205 / 47,552 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/cloud-run/api-service` | — | 5,323 / 205,557 | 1,286 / 40,172 | 24 / 1,064 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/cloud-run/webhook-handler` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/cloud-run/api-service |
| `live/non-production/development/functions/fn-dev-01/europe-west2/cloud-sql` | — | — | — | — | — | 678 / 25,846 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/cloud-sql/postgres-main` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/load-balancer` | — | — | — | — | — | 789 / 30,750 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/load-balancer/cloud-run-services` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking` | 3 / 137 | — | — | — | — | 1,418 / 57,110 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/cloud-nat` | — | 3,902 / 152,061 | 1,175 / 35,636 | 15 / 428 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/cloud-router` | — | 1,877 / 77,153 | 315 / 11,902 | 14 / 370 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/external-ips` | — | — | — | — | — | 835 / 33,031 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/external-ips/cloud-run-lb` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/external-ips/nat-gateway` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/firewall-rules` | — | — | — | — | — | 909 / 36,422 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/firewall-rules/allow-admin-vpn-full` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/firewall-rules/deny-all-ingress` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/networking/private-service-access` | — | 1,490 / 66,072 | 236 / 7,894 | 15 / 578 | — | — | synthetic render passed |
| `live/non-production/development/functions/fn-dev-01/europe-west2/secrets` | — | — | — | — | — | 1,639 / 67,182 | — |
| `live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key` | — | 1,647 / 68,553 | 230 / 8,780 | 13 / 298 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-db-password` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-db-user` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-deployer-key` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-github-ghcr` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/development/functions/fn-dev-01/global/cloud-dns` | — | — | — | — | — | 681 / 26,620 | — |
| `live/non-production/development/functions/fn-dev-01/global/cloud-dns/fn-dev-01-example-io` | — | 2,242 / 84,867 | 443 / 14,087 | 14 / 371 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/development/functions/fn-dev-01/iam-service-accounts` | — | — | — | — | — | 835 / 32,658 | — |
| `live/non-production/development/functions/fn-dev-01/iam-service-accounts/cr-deployer` | — | 1,420 / 58,388 | 240 / 8,232 | 17 / 574 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/iam-service-accounts/cr-runner` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/iam-service-accounts/cr-deployer |
| `live/non-production/development/functions/fn-dev-01/project` | — | 12,311 / 503,797 | 3,162 / 101,202 | 17 / 643 | — | — | unproved chart |
| `live/non-production/development/functions/fn-dev-01/vpc-network` | — | 3,737 / 155,986 | 834 / 27,711 | 16 / 529 | — | — | unproved chart |
| `live/non-production/development/functions/folder` | — | — | — | — | — | — | shares live/non-production/development/folder |
| `live/non-production/development/functions/folder-iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform` | — | — | — | — | — | 928 / 33,595 | — |
| `live/non-production/development/platform/dp-dev-01` | — | — | — | — | — | 1,248 / 47,520 | — |
| `live/non-production/development/platform/dp-dev-01/cloud-armor` | — | — | — | — | — | 604 / 22,627 | — |
| `live/non-production/development/platform/dp-dev-01/cloud-armor/example-policy` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/cloud-armor/cloud-run-lb-policy |
| `live/non-production/development/platform/dp-dev-01/europe-west2/artifact-registry` | — | — | — | — | — | 604 / 22,962 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/artifact-registry/container-images` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/artifact-registry/container-images |
| `live/non-production/development/platform/dp-dev-01/europe-west2/bigquery` | — | — | — | — | — | 604 / 22,810 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/bigquery/landing-example` | 14 / 571 | 3,798 / 140,124 | 916 / 30,714 | 15 / 438 | — | — | unproved chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/buckets` | — | — | — | — | — | 604 / 22,726 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/buckets/compute-logs` | — | 3,934 / 146,889 | 178 / 6,639 | 14 / 384 | — | — | synthetic render passed |
| `live/non-production/development/platform/dp-dev-01/europe-west2/certificate-manager` | — | — | — | — | — | 604 / 22,934 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/certificate-manager/example-cert` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/certificate-manager/api-lb-cert |
| `live/non-production/development/platform/dp-dev-01/europe-west2/cloud-run` | — | — | — | — | — | 715 / 27,042 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/cloud-run/api-service` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/cloud-run/api-service |
| `live/non-production/development/platform/dp-dev-01/europe-west2/cloud-sql` | — | — | — | — | — | 986 / 39,525 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/cloud-sql/postgres-main` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/cloud-sql/sql-server-main` | — | 11,396 / 491,335 | 2,416 / 70,066 | 21 / 949 | — | — | unproved chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute` | — | — | — | — | — | 949 / 38,512 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01` | 3 / 77 | 10,542 / 581,852 | 2,081 / 63,177 | 18 / 683 | — | 986 / 37,267 | unproved chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01/vm` | — | 2,587 / 106,371 | 572 / 16,374 | 13 / 311 | — | — | unproved chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/sql-server-01` | — | — | — | — | — | 718 / 27,602 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/sql-server-01/vm` | — | — | — | — | — | — | shares live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01/vm |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/web-server-01` | — | — | — | — | — | 949 / 37,203 | shares live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01 |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/web-server-01/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/compute/web-server-01/vm` | — | — | — | — | — | — | shares live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01/vm |
| `live/non-production/development/platform/dp-dev-01/europe-west2/gke` | — | — | — | — | — | 715 / 27,157 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/gke/cluster-01` | — | 92,196 / 5,243,347 | 19,146 / 767,227 | 14 / 407 | — | 715 / 27,443 | unproved chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/gke/cluster-01/bootstrap-argocd` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking` | — | — | — | — | — | 1,418 / 57,052 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/cloud-nat` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/networking/cloud-nat |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/cloud-router` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/networking/cloud-router |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/external-ips` | — | — | — | — | — | 604 / 22,881 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/external-ips/nat-gateway` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/firewall-rules` | — | — | — | — | — | 909 / 36,378 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/firewall-rules/allow-admin-vpn-full` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/firewall-rules/deny-all-ingress` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/europe-west2/networking/private-service-access` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/networking/private-service-access |
| `live/non-production/development/platform/dp-dev-01/europe-west2/secrets` | — | — | — | — | — | 835 / 33,327 | — |
| `live/non-production/development/platform/dp-dev-01/europe-west2/secrets/gke-argocd-oauth-client-secret` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/development/platform/dp-dev-01/europe-west2/secrets/gke-github-ghcr` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/development/platform/dp-dev-01/global/cloud-dns` | — | — | — | — | — | 641 / 24,384 | — |
| `live/non-production/development/platform/dp-dev-01/global/cloud-dns/dp-dev-01-example-io` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/global/cloud-dns/fn-dev-01-example-io |
| `live/non-production/development/platform/dp-dev-01/global/cloud-dns/peering` | — | — | — | — | — | 641 / 24,022 | — |
| `live/non-production/development/platform/dp-dev-01/global/cloud-dns/peering/example` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/global/cloud-dns/fn-dev-01-example-io |
| `live/non-production/development/platform/dp-dev-01/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/development/platform/dp-dev-01/iam-workload-identity` | — | — | — | — | — | 641 / 24,557 | — |
| `live/non-production/development/platform/dp-dev-01/iam-workload-identity/cluster-01-example` | — | 2,643 / 113,769 | 435 / 14,852 | 14 / 441 | — | — | unproved chart |
| `live/non-production/development/platform/dp-dev-01/project` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/project |
| `live/non-production/development/platform/dp-dev-01/vpc-network` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/vpc-network |
| `live/non-production/development/platform/folder` | — | — | — | — | — | — | shares live/non-production/development/folder |
| `live/non-production/development/platform/folder-iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/hub` | — | — | — | — | — | 887 / 30,152 | — |
| `live/non-production/hub/dns-hub` | — | — | — | — | — | 928 / 32,283 | — |
| `live/non-production/hub/dns-hub/global/cloud-dns` | — | — | — | — | — | 641 / 22,914 | — |
| `live/non-production/hub/dns-hub/global/cloud-dns/example-zone` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/global/cloud-dns/fn-dev-01-example-io |
| `live/non-production/hub/dns-hub/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/dns-hub/project` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/project |
| `live/non-production/hub/folder` | — | — | — | — | — | — | shares live/non-production/development/folder |
| `live/non-production/hub/folder-iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/network-hub` | — | — | — | — | — | 928 / 32,766 | — |
| `live/non-production/hub/network-hub/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/network-hub/project` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/project |
| `live/non-production/hub/pki-hub` | — | — | — | — | — | 928 / 32,269 | — |
| `live/non-production/hub/pki-hub/europe-west2/buckets` | — | — | — | — | — | 604 / 21,685 | — |
| `live/non-production/hub/pki-hub/europe-west2/buckets/pki-crl` | — | — | — | — | — | — | shares live/non-production/development/platform/dp-dev-01/europe-west2/buckets/compute-logs |
| `live/non-production/hub/pki-hub/europe-west2/certificate-authority-service` | — | — | — | — | — | 641 / 24,096 | — |
| `live/non-production/hub/pki-hub/europe-west2/certificate-authority-service/root-ca` | — | 2,560 / 103,011 | 380 / 15,054 | 14 / 408 | — | — | unproved chart |
| `live/non-production/hub/pki-hub/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/pki-hub/project` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/project |
| `live/non-production/hub/vpn-gateway` | — | — | — | — | — | 1,255 / 45,212 | — |
| `live/non-production/hub/vpn-gateway/europe-west2/buckets` | — | — | — | — | — | 989 / 38,240 | — |
| `live/non-production/hub/vpn-gateway/europe-west2/buckets/vm-backups` | — | — | — | — | — | — | shares live/non-production/development/platform/dp-dev-01/europe-west2/buckets/compute-logs |
| `live/non-production/hub/vpn-gateway/europe-west2/buckets/vm-scripts` | — | — | — | — | — | — | shares live/non-production/development/platform/dp-dev-01/europe-west2/buckets/compute-logs |
| `live/non-production/hub/vpn-gateway/europe-west2/compute` | — | — | — | — | — | 792 / 29,808 | — |
| `live/non-production/hub/vpn-gateway/europe-west2/compute/vpn-server` | — | — | — | — | — | 789 / 29,981 | shares live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01 |
| `live/non-production/hub/vpn-gateway/europe-west2/compute/vpn-server/vm` | — | — | — | — | — | — | shares live/non-production/development/platform/dp-dev-01/europe-west2/compute/linux-server-01/vm |
| `live/non-production/hub/vpn-gateway/europe-west2/networking` | — | — | — | — | — | 641 / 23,776 | — |
| `live/non-production/hub/vpn-gateway/europe-west2/networking/external-ips` | — | — | — | — | — | 678 / 25,418 | — |
| `live/non-production/hub/vpn-gateway/europe-west2/networking/external-ips/vpn-server` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/vpn-gateway/europe-west2/networking/firewall-rules` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/vpn-gateway/europe-west2/networking/internal-ips` | — | — | — | — | — | 641 / 23,999 | — |
| `live/non-production/hub/vpn-gateway/europe-west2/networking/internal-ips/vpn-server` | — | 1,947 / 72,955 | 160 / 5,660 | 14 / 359 | — | — | synthetic render passed |
| `live/non-production/hub/vpn-gateway/global/cloud-dns/peering` | — | — | — | — | — | 678 / 25,016 | — |
| `live/non-production/hub/vpn-gateway/global/cloud-dns/peering/example` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/global/cloud-dns/fn-dev-01-example-io |
| `live/non-production/hub/vpn-gateway/global/networking/vpc-peering` | — | — | — | — | — | 641 / 23,973 | — |
| `live/non-production/hub/vpn-gateway/global/networking/vpc-peering/example` | — | 1,993 / 90,800 | 421 / 16,355 | 15 / 552 | — | — | synthetic render passed |
| `live/non-production/hub/vpn-gateway/iam-bindings` | — | — | — | — | — | — | no chart |
| `live/non-production/hub/vpn-gateway/project` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/project |
| `live/non-production/hub/vpn-gateway/secrets` | — | — | — | — | — | 604 / 21,447 | — |
| `live/non-production/hub/vpn-gateway/secrets/vpn-admin-password` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/europe-west2/secrets/cr-api-key |
| `live/non-production/hub/vpn-gateway/vpc-network` | — | — | — | — | — | — | shares live/non-production/development/functions/fn-dev-01/vpc-network |
| `live/non-production/org-iam-bindings` | — | — | — | — | — | — | no chart |

</details>

<details>
<summary>terraform-terragrunt-azure-example</summary>

| Directory | .gtfo.yaml | Chart¹ | Values¹ | Package¹ | StackInstance | Diagram | Source replay |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| `.` | 3 / 89 | — | — | — | — | — | — |
| `environments/daily/us` | 5 / 151 | — | — | — | — | 1,662 / 56,202 | — |
| `environments/daily/us/app` | 10 / 610 | — | — | — | — | — | no chart |
| `environments/daily/us/networking` | — | — | — | — | — | — | shares modules/networking |
| `environments/daily/us/resource-group` | 3 / 115 | — | — | — | — | — | shares modules/resource-group |
| `modules/app` | 6 / 247 | — | — | — | — | — | no chart |
| `modules/networking` | — | 1,725 / 69,346 | 325 / 10,033 | 16 / 521 | — | — | unproved chart |
| `modules/resource-group` | 3 / 128 | 1,266 / 51,884 | 187 / 6,035 | 15 / 439 | — | — | synthetic render passed |

</details>

## Source replay pins

Top-level public Git sources were resolved as follows. The two authored
stacks share the Gruntwork catalog pin in their root decision file. The
source-only chart probes for these stacks use its three local module
directories directly. Registry child modules remain a source replay gap.

| Source and requested ref | Commit |
| --- | --- |
| `Coalfire-CF/terraform-google-private-service-access@main` | `b42b2037c97f4edef3653ac077d9cbb4a2748c22` |
| `doingcloudright/terraform-aws-ecr-cross-account@1.0.1` | `a253e5445f57965ac8f7a057a07b0ffa3ac6729e` |
| `GoogleCloudPlatform/cloud-foundation-fabric@v47.0.0` | `594643373727b1f479a681688af9739e403ac490` |
| `GoogleCloudPlatform/terraform-google-artifact-registry@v0.8.2` | `fc22a9e34897d1ae74355f5275e5cd221d3c84c2` |
| `GoogleCloudPlatform/terraform-google-cloud-armor@v7.0.0` | `e884264ff2cd678fb9bdad5e7a9616c24f3d3437` |
| `GoogleCloudPlatform/terraform-google-cloud-run@v0.22.0` | `2b2773a1c24e6e76780e730e95cef5dba68ccad0` |
| `GoogleCloudPlatform/terraform-google-secret-manager@v0.8.0` | `dd83eeac485161a5aba7f74bed8c817d274045ad` |
| `gruntwork-io/terragrunt-infrastructure-modules-example@v0.8.0` | `98993eeaa1eaf27e36baf4e2a8d010488cac966d` |
| `meteorops/terraform-gcp-modules@HEAD` | `a1e4b68203791deb94d9494ab9a3fff05bfca4b5` |
| `terraform-aws-modules/terraform-aws-acm@v2.5.0` | `795a6908199a7ec5ebfb3326cef499d18d2a8da9` |
| `terraform-aws-modules/terraform-aws-alb@v5.4.0` | `06706ac43dadf995ffd6572a9337b1f762e9e7d8` |
| `terraform-aws-modules/terraform-aws-apigateway-v2@master` | `95e6a1d56d6d761ec12c89b36b29aad03a421b2f` |
| `terraform-aws-modules/terraform-aws-iam@v2.9.0` | `3b665db2b1494842753eb8f22329bd6fe6f16f93` |
| `terraform-aws-modules/terraform-aws-lambda@master` | `a3aef1392880f02f6b52bbd553c4d12f565541db` |
| `terraform-aws-modules/terraform-aws-s3-bucket@v1.6.0` | `0b4680a22110689b12cbc61cb016a5cad83feecc` |
| `terraform-aws-modules/terraform-aws-security-group@v3.1.0` | `b1bee72217eaff1e37341d1a4c15abf375c73503` |
| `terraform-aws-modules/terraform-aws-vpc@v2.18.0` | `7a99e4421e71754fd7851eb926fe09a61e02652d` |
| `terraform-google-modules/terraform-google-address@v3.2.0` | `c43e202b493aca7254bc0de8dcfed387a4fb8cd3` |
| `terraform-google-modules/terraform-google-bigquery@v10.1.0` | `0733d66315d8f130f998e96337ba5a0843219c5b` |
| `terraform-google-modules/terraform-google-cloud-dns@v6.0.0` | `909822aa136708e0df555b5018a0236d1b1f3149` |
| `terraform-google-modules/terraform-google-cloud-nat@v5.4.0` | `ca846b636474eb9b9d6e4cfb9da1dbe520cb38d1` |
| `terraform-google-modules/terraform-google-cloud-router@v7.1.0` | `7c7d85f2209000b8d68505523bba252b7c64a042` |
| `terraform-google-modules/terraform-google-cloud-storage@v11.0.0` | `e2ef692caba0c263354289f18fb5e826ec853d4c` |
| `terraform-google-modules/terraform-google-folders@v5.0.0` | `5f87b51099083d3a2f62516ff7d533b879dde315` |
| `terraform-google-modules/terraform-google-iam@v8.1.0` | `171c15b911069ef756f26b5ad509d26910eef7d3` |
| `terraform-google-modules/terraform-google-kubernetes-engine@v41.0.2` | `ecbe180197e131bac732b56346c9d4a749ac121b` |
| `terraform-google-modules/terraform-google-network@v12.0.0` | `4514c73877311765a69a92cbdceb8f3ab6b3f772` |
| `terraform-google-modules/terraform-google-project-factory@v18.0.0` | `97a03f2bf4bf1972e12467bc90850e53b6730d8f` |
| `terraform-google-modules/terraform-google-service-accounts@v4.7.0` | `6ea1dc20809536eb072bfc8327c257f1af547daf` |
| `terraform-google-modules/terraform-google-sql-db@v26.2.1` | `3b07de8423f78f735566a5de3cd62322694b6b5d` |
| `terraform-google-modules/terraform-google-vm@v13.2.4` | `b94c1897e79faf284f2a4b0228e95213ed9c07b8` |
