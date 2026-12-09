#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# Regenerates gtfo's coverage benchmark (gtfo/coverage/). It plans public
# modules' examples with every provider mocked: no credentials, no cloud,
# nothing applied. COVERAGE_PRINT=1 also prints the report, for a run whose
# files stay on another machine.
set -euo pipefail
cd "$(dirname "$0")/.."

TOFU_VERSION=1.13.11
KCC_REF=v1.160.0
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

case "$(uname -s)-$(uname -m)" in
  Linux-x86_64) arch=amd64 sum=a1a6709a90d0e83a8ad8108df9a1aeec7e9d33127670e5a4ccbe244125a79e44 ;;
  Linux-aarch64) arch=arm64 sum=f161e2190a1b1c743748bc73acb2a0d9f139e01334d10fbf5213ced0cf7484aa ;;
  *) arch='' sum='' ;;
esac
tofu="${TOFU:-}"
if [ -z "$tofu" ] && [ -n "$arch" ]; then
  curl -sSfL -o "$work/tofu.tar.gz" "https://github.com/opentofu/opentofu/releases/download/v${TOFU_VERSION}/tofu_${TOFU_VERSION}_linux_${arch}.tar.gz"
  echo "$sum  $work/tofu.tar.gz" | sha256sum -c -
  tar -xzf "$work/tofu.tar.gz" -C "$work" tofu
  tofu="$work/tofu"
fi

git clone -q --depth 1 --branch "$KCC_REF" https://github.com/GoogleCloudPlatform/k8s-config-connector.git "$work/kcc" 2>/dev/null

# What the committed report measured, before this run writes over it.
before=0
cp coverage/report.json "$work/before.json" 2>/dev/null && before="$(jq -r .headlinePercent "$work/before.json")"
go run ./cmd/coverage --kcc "$work/kcc" --tofu "${tofu:-tofu}" --work "$work/run" --min-planned 60 "$@"
after="$(jq -r .headlinePercent coverage/report.json)"

if [ -n "${COVERAGE_PRINT:-}" ]; then
  echo "=====report.json====="
  gzip -9c coverage/report.json | base64 | tr -d '\n'
  echo
  echo "=====errors====="
  jq -r '.[] | select(.error) | "\(.module) \(.name): \(.error)"' "$work/run/examples.json" | cut -c1-160
fi
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  cat coverage/report.md >>"$GITHUB_STEP_SUMMARY"
fi
# A module that plans fewer of its examples than before is a broken run, and
# would move the number for no change in the converter.
if [ -f "$work/before.json" ]; then
  lost="$(jq -r --slurpfile old "$work/before.json" '
    ($old[0].modules | map({(.module): .examplesPlanned}) | add) as $was
    | .modules[] | select(.examplesPlanned < ($was[.module] // 0))
    | "\(.module): \(.examplesPlanned) examples planned, was \($was[.module])"' coverage/report.json)"
  if [ -n "$lost" ]; then
    echo "$lost" >&2
    exit 1
  fi
fi
# The converter must not lose ground the committed report holds.
if awk -v a="$after" -v b="$before" 'BEGIN { exit !(a < b - 0.5) }'; then
  echo "coverage fell from ${before}% to ${after}%" >&2
  exit 1
fi
