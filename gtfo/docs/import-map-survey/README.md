# Terraform import maps before and after shape grouping

The original survey covered five public Terragrunt trees and one private
estate. The baseline is the gallery build at `1234755cef088e04ce88cbf7a50fef2c54eb56cd`
and the rerun is at `2a67d73fd967ecc2a77e4775fea0f18b135c3502`. The new
build includes shape grouping, the cutover composer, and per-directory
`.gtfo.yaml` decisions. Each replay started with a fresh map so gtfo could
infer the grouping from scratch. Repeated Package sets and dependency edges
can share a template. Explicitly different Teams from ownership files keep
matching directories separate. [BND-498](https://github.com/highfivelabs/krm-packages/pull/308) ·
[BND-216](https://github.com/highfivelabs/krm-packages/pull/311) ·
[BND-516](https://github.com/highfivelabs/krm-packages/pull/315)

| Survey tree | Map before | Map after | Templates | Instances | Components | Packages | Pinned data outputs | Findings |
| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [Gruntwork live example](https://github.com/gruntwork-io/terragrunt-infrastructure-live-example/tree/d106b47ad1e22cae3a841cd495eae48e9bbe3a03) | [YAML](before/terragrunt-infrastructure-live-example.yaml) | [YAML](after/terragrunt-infrastructure-live-example.yaml) | 2 → 1 | 2 → 3 | 6 → 6 | 2 → 2 | 0 → 0 | 0 → 0 |
| [Terragrunt reference architecture](https://github.com/antonbabenko/terragrunt-reference-architecture/tree/1c414c7b5fcd8b9e5d6f4b18116aefd38325a2ae) | [YAML](before/terragrunt-reference-architecture.yaml) | [YAML](after/terragrunt-reference-architecture.yaml) | 8 → 7 | 8 → 7 | 18 → 16 | 13 → 13 | 0 → 0 | 0 → 0 |
| [Terragrunt GCP projects](https://github.com/MeteorOps/terragrunt-gcp-projects/tree/24bb459f3f2389c19b59a387108b20d20433e7e5) | [YAML](before/terragrunt-gcp-projects.yaml) | [YAML](after/terragrunt-gcp-projects.yaml) | 1 → 1 | 1 → 1 | 2 → 2 | 2 → 2 | 0 → 0 | 0 → 1 |
| [Terragrunt GCP org automation](https://github.com/spolspol/terragrunt-gcp-org-automation/tree/3f167d397d19c6c8db6df25434c11ee32ca262f1) | [YAML](before/terragrunt-gcp-org-automation.yaml) | [YAML](after/terragrunt-gcp-org-automation.yaml) | 1 → 54 | 1 → 55 | 87 → 87 | 38 → 38 | 3 → 101 | 10 → 10 |
| [Terraform Terragrunt Azure example](https://github.com/betarabbit/terraform-terragrunt-azure-example/tree/d4d7ead51e5c3409f1a70ad4fb725531a713e146) | [YAML](before/terraform-terragrunt-azure-example.yaml) | [YAML](after/terraform-terragrunt-azure-example.yaml) | 1 → 1 | 1 → 1 | 3 → 3 | 3 → 3 | 0 → 0 | 0 → 1 |
| Private estate | Aggregate | Aggregate | 10 → 34 | 10 → 34 | 79 → 79 | 47 → 47 | 3 → 73 | 0 → 0 |

Pinned data outputs exclude order-only dependencies. This is a source-only
comparison. Wiring is proposed from source. Chart equivalence, state ownership,
and adoption still require state evidence.

## What changed by tree

- **Gruntwork live example.** The baseline mixed QA and stage in a single
  non-production instance. The new `asg-alb-service-mysql` template has
  three instances in `qa`, `stage` and `prod`, each with a MySQL and a
  webserver Component. Account and region are instance labels. This matches
  the expected grouping. The pinned upstream source declares no dependency
  between those two units. The [shape regression fixture](../../internal/gtfo/testdata/structure-shapes/README.md)
  adds an explicit edge and checks that it stays within each instance.
- **Reference architecture.** Two local module-library roots disappear as
  Components and continue to supply Packages through their callers. The
  complete `acme-prod/eu-central-1` footprint retains the ALB wires to
  ACM, its security group and VPC. The ACM-only US footprint stays separate
  without a partial-instance finding, `acme-master` spans three singleton
  instances, and `tmp` remains a Component name. The expected blueprint
  suggestion, single foundation grouping and domain name still require a
  decision.
- **GCP projects.** The VPC and app stay in one `rnd-1` instance with the
  app's `network_name` wired to the VPC. The new `mixed-tiers` advisory
  surfaces the reason to review the boundary. A separately reusable network
  and application would need two instances and a pinned crossing until
  it can be replaced with a reference.
- **GCP org automation.** Same-directory units now form smaller instances.
  One repeated shape accounts for two instances. Moving data dependencies
  across these boundaries drops in-instance wires from 110 to 12 and raises
  pinned data outputs from 3 to 101. The ten missing dependency targets
  are already present in the baseline. The split makes boundaries visible
  and leaves substantial wiring and naming review for the operator.
- **Azure example.** The three units stay together. The app still takes its
  subnet from networking, and resource-group ordering remains intact. A
  `mixed-tiers` advisory asks the operator to review the lifecycle split.
  The instance still uses the `imported` Environment stand-in.
- **Private estate.** Directory boundaries lead to 34 instances from 10
  with the original 79 imported unit paths. In-instance data wires drop from
  80 to 10 as data dependencies become pinned across instances. The
  historical checkout reproduces the archived grouping and dependencies.
  Component IDs and Environment inference differ in the reconstruction of
  the old run, so the private baseline uses the archived counts.

## `dependsOn` after BND-528 (BND-543)

The "after" maps are regenerated at the build that follows the 2026-12-15
decisions. A Component's `dependsOn` now holds only an order no value
reference gives, so an edge that a wire of the same Component already names
is gone, and one implied only through another Component stays. The
StackTemplate writes the same list, plus the producer of any wired input that
stays a literal. Entries in the five public maps, per tree:

| Survey tree | `dependsOn` before | `dependsOn` after |
| --- | ---: | ---: |
| Gruntwork live example | 0 | 0 |
| Terragrunt reference architecture | 7 | 2 |
| Terragrunt GCP projects | 1 | 0 |
| Terragrunt GCP org automation | 15 | 4 |
| Terraform Terragrunt Azure example | 3 | 2 |
| Total | 26 | 8 |

Wires, templates, instances and findings are unchanged. The diagram still
draws the remaining edges dashed, as order-only.

## Decision-file replay

The merged BND-516 build produced exactly the same maps and diagrams as the
prior build on all six clean survey trees. Separately, replaying the
[26 committed decision drafts](../../../testdata/gtfo-files) on public
checkouts exercised choices that the source alone cannot express:

- Gruntwork shares the declared `sample-web` template with Components
  named `database` and `web`. GCP projects uses `project-workload` with
  `app` and `network`; its mixed-tier advisory remains.
- The Azure and reference architecture counts stay the same. Drafts supply
  names and settings for selected directories. GCP org automation declares
  extra boundaries and goes from 54 templates and 55 instances to 56 of
  each, with the same 101 pinned data outputs and ten dependency findings.
- The [authored-stack control](https://github.com/gruntwork-io/terragrunt-infrastructure-live-stacks-example/tree/753aa3b43fd36a874c33ea67cb042a9fe51ca2e5)
  contains two authored stacks and zero generated unit roots. The clean
  builds produce no map. With drafts it produces an empty map with a
  `generated-units` finding.

Both clean and decision-file map and diagram outputs reproduced byte for
byte. `gtfo check --diagram` passed for every emitted map on the merged
build, including the GCP org map with unresolved dependencies. The check
verifies that the artifacts reproduce. Dependency and adoption findings
remain for operator review.

## Reproduce the public maps

Build both binaries from the pinned commits. From this repository, use a
scratch directory with a canonical path and unpack both modules at each
revision so the local Go module replacement resolves:

```sh
scratch=$(mktemp -d)
scratch=$(cd "$scratch" && pwd -P)
mkdir -p "$scratch"/{before,after,repos}
for side in before after; do
  case "$side" in
    before) rev=1234755cef088e04ce88cbf7a50fef2c54eb56cd ;;
    after) rev=2a67d73fd967ecc2a77e4775fea0f18b135c3502 ;;
  esac
  git archive "$rev" gtfo tools | tar -x -C "$scratch/$side"
  (cd "$scratch/$side/gtfo" && go build -o "$scratch/gtfo-$side" ./cmd/gtfo)
done
```

Clone the pinned public trees linked in the table into `$scratch/repos`
using their repository names. Use a new output path for each replay.
The example below expects exit 0. GCP org automation exits 1 after writing
its map because it has unresolved dependency findings.

```sh
name=terragrunt-infrastructure-live-example
estate="$scratch/repos/$name"
for side in before after; do
  map="$scratch/$side/$name.yaml"
  "$scratch/gtfo-$side" structure --estate "$estate" --out "$map"
  "$scratch/gtfo-after" structure diagram --estate "$estate" --map "$map"
done
"$scratch/gtfo-after" check --estate "$estate" --map "$scratch/after/$name.yaml" --diagram
```

Compare the generated maps to the committed snapshots. To repeat the
decision-file probe, copy the matching draft directories into separate
public checkouts before running the merged binary. [Operator walkthrough](walkthrough.md)
