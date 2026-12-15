# Usage-ranked canary kinds

[kinds.csv](kinds.csv) ranks the first 40 eligible kinds per cloud for
BND-513 step 5 and BND-522 point 5. It contains **40 AWS, 6 Azure and 40 GCP
kinds**. The only Azure survey tree exposes six managed resource types, and
the migration gallery adds GCP examples. The smaller Azure sample limits
its ranking. [terraform-types.csv](terraform-types.csv) keeps the counts
and mapping evidence for every observed type, including mapping gaps.

## What was counted

- **Survey.** The five public [Terragrunt survey trees](../design/gtfo-files.md)
  contribute one module call per readable unit in the rerun maps. The maps
  and import gallery figures from BND-503 are two views of the same estates.
  Each unit is counted once across those views. The survey maps describe
  units and module sources. This generator counts the resource blocks in
  the public modules those sources resolve to. The survey inventories
  103 of 114 mapped units. Eleven GCP org automation units have unresolved
  source modules. The authored-stack control yielded no importable roots.
- **Gallery.** The checked-in [migration examples](../../examples) contribute
  one observation per declared resource block in each module call at its
  pinned revision. The extra environment render of a single example adds
  zero observations. The examples exercise selected modules and can
  overrepresent the kinds those modules use.

Local child calls are expanded once per call. Terraform `count`,
`for_each`, and conditions are left unevaluated. The count is of declarations,
including optional declarations, and skips data sources, non-cloud
types, and nested remote module calls without source checkouts. It is a
usage proxy from public source, with zero state or tenant inventory. Add
the `tf-infra` estate later from the private side using aggregated counts.

Types rank by survey plus gallery count with ties broken by Terraform
type. Mappings use gtfo's embedded registry and the reviewed overrides in
[mappings.csv](mappings.csv). The overrides resolve base kinds versus
companion kinds and record conversions such as Config Connector IAM and
ASO AKS that the registry misses. Types mapped to a field contribute to
the parent kind. Ambiguous types stay visible with all registry candidates.
For example, `aws_security_group_rule` can represent either an ingress or
egress kind, and type-level counts cannot distinguish them. Kind ties are
broken by API group and kind. Rows marked `excluded` in
[estimates.csv](estimates.csv) explain lifecycle gaps that prevent a
repeatable create-to-delete check.

## Estimates and schedule

USD and elapsed-minute ranges are planning estimates for **one** minimal
live create, one change, a direct cloud API read to verify the changed
value, and cloud-confirmed deletion. An immutable association can be
replaced and both sides read back. The timing includes estimated controller
and cloud operation waits. It is unmeasured. Charges are incremental
on-demand rates for low traffic in representative US regions, before
credits, including billed minimums and newly created compute, addresses
or storage where applicable. Existing test fixtures, controller hosting,
egress beyond the check, and retained backups are outside the estimate.
A zero charge means the specified object and operation have no expected
incremental fee.

| Cadence | Planning rule |
| --- | --- |
| `continuous` | Safe on a standing test fixture, usually at most $0.01 and 10 minutes for the full lifecycle |
| `weekly` | Useful recurring coverage for slower, billable or dependency-heavy checks |
| `upgrade-only` | High-impact, long-running or materially more expensive checks, including AKS, run on a controller or shard upgrade |

The AWS VPC endpoint estimate assumes one interface endpoint in one zone
for up to two billed hours. The SQL estimates assume small single-zone
databases. The AKS estimates include one Linux node and its disk, with
the cluster estimate also including the Standard tier control plane.
See [AWS VPC pricing](https://aws.amazon.com/vpc/pricing/),
[AWS RDS pricing](https://aws.amazon.com/rds/pricing/),
[Google Cloud SQL pricing](https://cloud.google.com/sql/pricing),
[AlloyDB pricing](https://cloud.google.com/alloydb/pricing), and
[Azure AKS pricing](https://azure.microsoft.com/en-us/pricing/details/kubernetes-service/).

## Regenerate

From the repo root, rerank the committed observations and check for drift.

```sh
cd gtfo
for report in terraform-types.csv kinds.csv; do
  go run ./cmd/canary -report "$report" > "$report.tmp" &&
    mv "$report.tmp" "../docs/canary/$report" || exit 1
done
go test ./cmd/canary
```

[sources.csv](sources.csv) locks the public module inputs and the number of
map units or example calls that use each module. After a survey replay or
gallery update, refresh those rows from the new units or calls. To rebuild
[observations.csv](observations.csv) from the lock, run this from `gtfo/`
with a fresh cache. It downloads public GitHub archives at the listed
commits and reads Terraform source. It runs no Terraform or cloud API calls.

```sh
cache=$(mktemp -d)
tail -n +2 ../docs/canary/sources.csv | cut -d, -f3,4 | sort -u |
  while IFS=, read -r repo commit; do
    dest="$cache/$repo/$commit"
    mkdir -p "$dest"
    curl -fsSL "https://codeload.github.com/$repo/tar.gz/$commit" -o "$dest/source.tgz" &&
      tar -xzf "$dest/source.tgz" --strip-components=1 -C "$dest" || exit 1
    rm "$dest/source.tgz"
  done
go run ./cmd/canary -report observations.csv -checkouts "$cache" > "$cache/observations.csv" &&
  mv "$cache/observations.csv" ../docs/canary/observations.csv
```
