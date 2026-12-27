#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# Write providers/google.kcc/provider.yaml from its facts.yaml and Config
# Connector's CRDs at the release in UPSTREAM.md; with "check", fail when the
# file is not what this would write.
set -o errexit -o nounset -o pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CRDS="$("${ROOT}/hack/kcc.sh")"
VERSION="$(sed -n 's/^| Config Connector release | `v\([0-9.]*\)`.*/\1/p' "${ROOT}/UPSTREAM.md")"
FILE="${ROOT}/providers/google.kcc/provider.yaml"
NEW="$(mktemp)"
trap 'rm -f "${NEW}"' EXIT
(cd "${ROOT}/tools" && go run ./catalogtool provider "${CRDS}" "${ROOT}/providers/google.kcc/facts.yaml" "${VERSION}") > "${NEW}"
if [[ "${1:-}" == "check" ]]; then
  diff -u "${FILE}" "${NEW}" || { echo "provider.sh: providers/google.kcc/provider.yaml is not current: run task provider" >&2; exit 1; }
else
  cp "${NEW}" "${FILE}"
fi
