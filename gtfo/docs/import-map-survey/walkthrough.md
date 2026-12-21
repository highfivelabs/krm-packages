# Operator walkthrough for a progressive import

Drive the import with your own agent. Give it the map, the CLI output and
the source for each step. Ask it to explain the proposed boundaries and
show the evidence for each wire before you approve a change. Record any
decision you had to revisit, advice you corrected, and the expected CLI
or agent behavior. The survey exercised static discovery. This exercise
uses synthetic state to reach chart proofs and the combined adoption
documents.

## Prepare a disposable estate

Run from the repository root with Bash, jq and the Go toolchain. The demo uses
two GCS buckets and runs locally without Terraform or a cloud account.

```bash
repo=$(pwd -P)
demo=$(mktemp -d)
demo=$(cd "$demo" && pwd -P)
(cd "$repo/gtfo" && go build -o "$demo/gtfo" ./cmd/gtfo)
kcc="$repo/gtfo/internal/gtfo/testdata/kcc"
cd "$demo"

for unit in source mirror; do
  mkdir -p "estate/live/dev/$unit" "estate/modules/$unit" "states/live/dev/$unit"
  cat > "estate/live/dev/$unit/terragrunt.hcl" <<HCL
terraform { source = "../../../modules/$unit" }
HCL
  cat > "estate/modules/$unit/main.tf" <<HCL
variable "location" {
  type    = string
  default = "US"
}
resource "google_storage_bucket" "bucket" {
  name     = "demo-$unit"
  project  = "demo-p"
  location = var.location
}
output "location" { value = google_storage_bucket.bucket.location }
HCL
  cat > "states/live/dev/$unit/terraform.tfstate" <<JSON
{
  "version": 4,
  "terraform_version": "1.9.0",
  "outputs": {"location": {"value": "US", "type": "string", "sensitive": false}},
  "resources": [{
    "mode": "managed",
    "type": "google_storage_bucket",
    "name": "bucket",
    "provider": "provider[\"registry.terraform.io/hashicorp/google\"]",
    "instances": [{"attributes": {"name": "demo-$unit", "project": "demo-p", "location": "US"}}]
  }]
}
JSON
done
cat >> estate/live/dev/mirror/terragrunt.hcl <<'HCL'
dependency "source" { config_path = "../source" }
inputs = { location = dependency.source.outputs.location }
HCL
```

## Drive one unit, a second unit, and a combined stack

1. Start with the producer. Inspect the generated map, the chart proof,
   and the Team and Environment. Decide which Team owns the Components
   and what namespace follows from that choice. The demo starts in
   `default-dev`. Review the Package name and the deletion policy for the
   bucket. Confirm persistent data should be retained on deletion.

   ```sh
   ./gtfo structure --estate estate/live/dev/source --base-dir "$demo/estate" --out import/map.yaml
   ./gtfo units --estate estate --map import/map.yaml --states states --kcc "$kcc" --out charts
   ```

2. Add the consumer to the same map. Expect two singleton StackInstances,
   the source chart proof to be reused, and the consumer's `location` to be
   pinned while the dependency crosses the instance boundary. Decide
   whether the two units really share an owner and lifecycle. The exercise
   assumes they do.

   ```sh
   ./gtfo structure --estate estate/live/dev/mirror --out import/map.yaml
   ./gtfo units --estate estate --map import/map.yaml --states states --kcc "$kcc" --out charts
   ```

3. Select their parent. Both chart proofs should be reused. Review the one
   StackTemplate and StackInstance and the captured `location` wire in
   `charts/wiring.json`. The adoption document at `charts/bundt/live-dev.yaml`
   carries the captured literal for the first plan. The later wiring document
   is in `charts/bundt/wiring/live-dev.yaml`. Discuss which dependencies
   could stay live and which data-source results would need to remain pinned
   or use a channel in a real import.

   ```sh
   ./gtfo structure --estate estate/live/dev --out import/map.yaml
   ./gtfo units --estate estate --map import/map.yaml --states states --kcc "$kcc" --out charts
   ./gtfo structure diagram --estate estate --map import/map.yaml
   ```

4. Review the proposed `.gtfo.yaml` patch before accepting any inferred boundaries.
   Apply the accepted decisions in the estate and generate into a fresh
   output directory. The check replays the configuration and compares the
   map, diagram and chart artifacts.

   ```sh
   ./gtfo structure --estate estate/live/dev --map import/map.yaml --dry-run --output json > proposed.json
   jq -r '.decision_patch' proposed.json > decisions.patch
   cat decisions.patch
   # Apply after reviewing the patch.
   (cd estate && git apply --check ../decisions.patch && git apply ../decisions.patch)
   ./gtfo structure --estate estate/live/dev --base-dir "$demo/estate" --out reviewed/map.yaml
   ./gtfo units --estate estate --map reviewed/map.yaml --states states --kcc "$kcc" --out reviewed/units
   ./gtfo structure diagram --estate estate --map reviewed/map.yaml --states states
   ./gtfo check --estate estate/live/dev --base-dir "$demo/estate" --map reviewed/map.yaml \
     --diagram --units reviewed/units --states states --kcc "$kcc"
   ```

For a real cutover, confirm the original state-owner names against inventory,
the import identities, and the retention settings. Review the adoption plan
before switching to the wiring plan. This demo ends with local artifacts and
a deterministic check.

For each finding, capture the step, proposed choice, operator decision, and
evidence. A repeatable mismatch should include a minimal source tree or
state shape, the expected structure, and the actual result. File findings
from the operator session separately from the dry-run comparison.

[Import map comparison](README.md) ·
[gtfo CLI guide](../../README.md)
