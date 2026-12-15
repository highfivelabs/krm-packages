#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# Plan each native chart's tests/<case>.values.yaml on its controller's
# in-memory fake of the vendor's API (docs/native.md, "Fake API"): build the
# controller's cmd/mcp at the commit in hack/krm-controllers.txt, render the
# case, and run it through plan_on_fake with delete (catalogtool krm-fake).
# Every object must become Ready and delete cleanly, and the calls must
# match tests/golden/<case>.fake.yaml. Nothing real is reached; no cluster.
#
#   hack/krm-fake.sh                     every native chart
#   hack/krm-fake.sh anthropic/workspace one chart
#   UPDATE=1 hack/krm-fake.sh            rewrite the .fake.yaml golden files
set -o errexit -o nounset -o pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}"
for t in helm go git; do
  command -v "$t" >/dev/null || { echo "krm-fake.sh: $t is not installed" >&2; exit 2; }
done
CACHE="${ROOT}/.cache/krm-fake"
mkdir -p "${CACHE}"
TMP="$(mktemp -d)"
trap 'rm -rf "${TMP}"' EXIT
(cd tools && go build -o "${TMP}/catalogtool" ./catalogtool)

charts=()
if (($#)); then
  for c in "$@"; do charts+=("charts/${c#charts/}"); done
else
  for f in charts/*/*/Chart.yaml; do
    if grep -q '^  hfl.dev/kind: native' "$f"; then charts+=("$(dirname "$f")"); fi
  done
fi

# mcp CONTROLLER: build the controller's cmd/mcp at its pin, once; prints
# the checkout's directory (the binary is bin/mcp in it).
mcp() {
  local name=$1 sha dir
  sha="$(awk -v n="$name" '$1 == n {print $2}' hack/krm-controllers.txt)"
  [[ -n ${sha} ]] || { echo "krm-fake.sh: no pin for ${name} in hack/krm-controllers.txt" >&2; return 1; }
  dir="${CACHE}/${name}-${sha}"
  if [[ ! -x ${dir}/bin/mcp ]]; then
    rm -rf "${dir}"
    git init -q "${dir}"
    git -C "${dir}" fetch -q --depth 1 "https://github.com/highfivelabs/${name}.git" "${sha}"
    git -C "${dir}" checkout -q FETCH_HEAD
    (cd "${dir}" && go build -o bin/mcp ./cmd/mcp)
  fi
  echo "${dir}"
}

failed=0
for chart in "${charts[@]}"; do
  "${TMP}/catalogtool" chart-deps "${chart}"
  name="${chart#charts/}"
  controller="$(sed -n 's/^  hfl.dev\/controller: *//p' "${chart}/Chart.yaml")"
  repo="$(mcp "${controller}")"
  for values in "${chart}"/tests/*.values.yaml; do
    case="$(basename "${values}" .values.yaml)"
    helm template "${case}" "${chart}" --namespace test -f "${values}" >"${TMP}/${case}.yaml"
    if out="$("${TMP}/catalogtool" krm-fake "${repo}/bin/mcp" "${repo}" "${TMP}/${case}.yaml" "${chart}/tests/golden/${case}.fake.yaml" 2>&1)"; then
      echo "ok   ${name}/${case}: ${out}"
    else
      echo "FAIL ${name}/${case}: ${out}"
      failed=1
    fi
  done
done
exit "${failed}"
