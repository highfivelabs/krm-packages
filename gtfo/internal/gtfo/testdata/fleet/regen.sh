#!/usr/bin/env bash
# Regenerates the fleet fixture (README.md). TF and TOFU are directories
# where `terraform init` and `tofu init` ran for hashicorp/google 8.12.0.
set -euo pipefail
cd "$(dirname "$0")"
python3 gen.py google-provider-schema.json
(cd "$TF" && terraform show -json "$OLDPWD/charlie.tfstate") > charlie.terraform-1.5.4.show.json
(cd "$TOFU" && tofu show -json "$OLDPWD/delta.tfstate") > delta.opentofu-1.13.11.show.json
rm charlie.tfstate delta.tfstate
