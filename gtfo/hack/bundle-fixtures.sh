#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
set -euo pipefail

if [[ $# != 1 ]]; then
  echo "usage: $0 NEW_OUTPUT_DIRECTORY" >&2
  exit 2
fi

repo=$(cd "$(dirname "$0")/../.." && pwd)
mkdir "$1"
out=$(cd "$1" && pwd)
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
(cd "$repo/gtfo" && go build -trimpath -o "$scratch/gtfo" ./cmd/gtfo)

while read -r revision slug; do
  name=${slug##*/}
  remote=https://github.com/$slug
  checkout=$scratch/$name
  if [[ -n ${GTFO_SURVEY_CACHE:-} ]]; then
    git clone --quiet --shared --no-checkout "$GTFO_SURVEY_CACHE/$name" "$checkout"
  else
    git init -q "$checkout"
    git -C "$checkout" fetch -q --depth=1 "$remote" "$revision"
  fi
  git -C "$checkout" checkout -q --detach "$revision"
  cp -R "$repo/testdata/gtfo-files/$name/." "$checkout/"
  # Exit 1 means a draft written for review. The public surveys have no
  # checked-in state, including the estate awaiting generated units.
  status=0
  "$scratch/gtfo" bundle --estate "$checkout" --repository "$remote" --out "$out/$name" || status=$?
  if [[ $status != 1 || ! -f $out/$name/manifest.json ]]; then
    echo "expected a draft survey bundle for $name (exit code $status)" >&2
    exit 1
  fi
done <<'ESTATES'
d106b47ad1e22cae3a841cd495eae48e9bbe3a03 gruntwork-io/terragrunt-infrastructure-live-example
753aa3b43fd36a874c33ea67cb042a9fe51ca2e5 gruntwork-io/terragrunt-infrastructure-live-stacks-example
1c414c7b5fcd8b9e5d6f4b18116aefd38325a2ae antonbabenko/terragrunt-reference-architecture
24bb459f3f2389c19b59a387108b20d20433e7e5 MeteorOps/terragrunt-gcp-projects
3f167d397d19c6c8db6df25434c11ee32ca262f1 spolspol/terragrunt-gcp-org-automation
d4d7ead51e5c3409f1a70ad4fb725531a713e146 betarabbit/terraform-terragrunt-azure-example
ESTATES
