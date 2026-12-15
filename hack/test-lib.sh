#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# Render tests for the hfl-common library chart (lib/hfl-common), in the
# charts' style (hack/test.sh): lib/hfl-common/tests/chart takes the library
# as a dependency and renders one object per provider; each
# lib/hfl-common/tests/<case>.values.yaml must render and match
# tests/golden/<case>.yaml, and each tests/<case>.fail.yaml must fail with
# the message on its first line ("# expect: ..."). Catalog charts use a pinned
# OCI dependency, and gtfo's embedded copy must match the source.
#
#   hack/test-lib.sh            the library's tests
#   UPDATE=1 hack/test-lib.sh   rewrite the golden files
set -o errexit -o nounset -o pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}"

LIB=lib/hfl-common/templates/_hfl-common.tpl
TESTS=lib/hfl-common/tests
fail=0; passed=0
bad() { echo "FAIL $*"; fail=$((fail + 1)); }
ok() { passed=$((passed + 1)); }

# Check the pin for each chart, and the copy gtfo embeds in composed charts.
(cd tools && go build -o "${ROOT}/bin/catalogtool" ./catalogtool)
for c in charts/*/*/Chart.yaml; do
  d="$(dirname "$c")"
  if out="$(bin/catalogtool library-pin "${d}" 2>&1)"; then ok; else bad "${d}: ${out}"; fi
done
if cmp -s "${LIB}" gtfo/internal/gtfo/hflcommon/_hfl-common.tpl; then ok; else bad "gtfo/internal/gtfo/hflcommon/_hfl-common.tpl differs from ${LIB} (run hack/sync-lib.sh)"; fi
# The placement block's schema fragment: gtfo's copy, and the test chart's
# values.schema.json (so the cases below check the fragment too).
PLACEMENT=lib/hfl-common/placement.schema.json
for copy in gtfo/internal/gtfo/hflcommon/placement.schema.json "${TESTS}/chart/values.schema.json"; do
  if cmp -s "${PLACEMENT}" "${copy}"; then ok; else bad "${copy} differs from ${PLACEMENT} (run hack/sync-lib.sh)"; fi
done

# hfl-common.placement.names lists the fragment's values, in its order (a
# library template cannot read the library's files).
want="$(jq -c .required "${PLACEMENT}")"
got="$(sed -n '/define "hfl-common.placement.names"/,/end/{s/.*list \(.*\) | toJson.*/\1/p;}' "${LIB}" | tr -d '"' | jq -Rc 'split(" ")')"
if [[ "${want}" == "${got}" ]]; then ok; else bad "${LIB}: hfl-common.placement.names is ${got}, but ${PLACEMENT} requires ${want}"; fi

if out="$(helm lint lib/hfl-common 2>&1)"; then ok; else bad "hfl-common: helm lint"; echo "${out}"; fi
if out="$(helm dependency build "${TESTS}/chart" 2>&1)"; then ok; else bad "hfl-common: helm dependency build"; echo "${out}"; fi

mkdir -p "${TESTS}/golden"
for values in "${TESTS}"/*.values.yaml; do
  case="$(basename "${values}" .values.yaml)"
  golden="${TESTS}/golden/${case}.yaml"
  if ! rendered="$(helm template "${case}" "${TESTS}/chart" --namespace test -f "${values}" 2>&1)"; then
    bad "hfl-common/${case}: render"; echo "${rendered}"; continue
  fi
  if [[ -n "${UPDATE:-}" ]]; then printf '%s\n' "${rendered}" >"${golden}"; fi
  if diff -u "${golden}" <(printf '%s\n' "${rendered}") >/dev/null 2>&1; then
    ok; echo "ok   hfl-common/${case}"
  else
    bad "hfl-common/${case}: differs from tests/golden/${case}.yaml (UPDATE=1 to accept)"
    diff -u "${golden}" <(printf '%s\n' "${rendered}") | head -40 || true
  fi
done
for values in "${TESTS}"/*.fail.yaml; do
  case="$(basename "${values}" .fail.yaml)"
  want="$(sed -n '1s/^# expect: //p' "${values}")"
  [[ -n "${want}" ]] || { bad "hfl-common/${case}: no '# expect:' line"; continue; }
  if out="$(helm template "${case}" "${TESTS}/chart" --namespace test -f "${values}" 2>&1)"; then
    bad "hfl-common/${case}: rendered, want a failure saying: ${want}"
  elif [[ "${out}" == *"${want}"* ]]; then
    ok; echo "ok   hfl-common/${case}: refused: ${want}"
  else
    bad "hfl-common/${case}: failed, but not with: ${want}"; echo "${out}" | head -5
  fi
done

# The example charts (lib/hfl-common/examples): built only from the
# library's helpers, each takes hfl-common as a dependency at the version
# its Chart.lock pins from oci://cr.highfivelabs.dev/charts. Each must
# carry the placement block's properties as the fragment has them, render
# each tests/<case>.values.yaml as tests/golden/<case>.yaml, validate
# against Config Connector's CRD schemas (hack/kcc.sh), and refuse each
# tests/<case>.fail.yaml with its message. HFL_COMMON_LOCAL=1 renders
# against this checkout's library instead (before a version is published).
CRDS="$(hack/kcc.sh)"
KCC_VERSION="$(basename "$(dirname "$(dirname "$(dirname "${CRDS}")")")" | sed 's/^kcc-//')"
KCC_SCHEMAS="${ROOT}/.cache/schemas-${KCC_VERSION}"
for dir in lib/hfl-common/examples/*/; do
  dir="${dir%/}"; name="examples/$(basename "${dir}")"
  if [[ "${HFL_COMMON_LOCAL:-}" == 1 ]]; then
    mkdir -p "${dir}/charts" && rm -f "${dir}"/charts/hfl-common-*.tgz
    if ! out="$(helm package lib/hfl-common -d "${dir}/charts" 2>&1)"; then bad "${name}: helm package lib/hfl-common"; echo "${out}"; continue; fi
  elif ! out="$(helm dependency build "${dir}" 2>&1)"; then
    bad "${name}: helm dependency build"; echo "${out}"; continue
  fi
  for p in $(jq -r '.required[]' "${PLACEMENT}"); do
    if [[ "$(jq -c --arg p "$p" '.properties[$p]' "${PLACEMENT}")" == "$(jq -c --arg p "$p" '.properties[$p]' "${dir}/values.schema.json")" ]] \
      && jq -e --arg p "$p" '.required | index($p)' "${dir}/values.schema.json" >/dev/null; then ok
    else bad "${name}: values.schema.json's ${p} is not hfl-common's (${PLACEMENT})"; fi
  done
  first="$(ls "${dir}"/tests/*.values.yaml | head -1)"
  if out="$(helm lint "${dir}" -f "${first}" 2>&1)"; then ok; else bad "${name}: helm lint"; echo "${out}"; fi
  mkdir -p "${dir}/tests/golden"
  for values in "${dir}"/tests/*.values.yaml; do
    case="$(basename "${values}" .values.yaml)"
    golden="${dir}/tests/golden/${case}.yaml"
    if ! rendered="$(helm template "${case}" "${dir}" --namespace test -f "${values}" 2>&1)"; then
      bad "${name}/${case}: render"; echo "${rendered}"; continue
    fi
    if [[ -n "${UPDATE:-}" ]]; then printf '%s\n' "${rendered}" >"${golden}"; fi
    if diff -u "${golden}" <(printf '%s\n' "${rendered}") >/dev/null 2>&1; then ok; else
      bad "${name}/${case}: differs from tests/golden/${case}.yaml (UPDATE=1 to accept)"
      diff -u "${golden}" <(printf '%s\n' "${rendered}") | head -40 || true
    fi
    if out="$(printf '%s\n' "${rendered}" | kubeconform -strict -summary -schema-location "${KCC_SCHEMAS}/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json" - 2>&1)"; then
      ok; echo "ok   ${name}/${case}: ${out#Summary: }"
    else
      bad "${name}/${case}: kubeconform"; echo "${out}"
    fi
  done
  for values in "${dir}"/tests/*.fail.yaml; do
    case="$(basename "${values}" .fail.yaml)"
    want="$(sed -n '1s/^# expect: //p' "${values}")"
    if out="$(helm template "${case}" "${dir}" --namespace test -f "${values}" 2>&1)"; then
      bad "${name}/${case}: rendered, want a failure saying: ${want}"
    elif [[ "${out}" == *"${want}"* ]]; then
      ok; echo "ok   ${name}/${case}: refused: ${want}"
    else
      bad "${name}/${case}: failed, but not with: ${want}"; echo "${out}" | head -5
    fi
  done
done

echo "hfl-common: ${passed} passed, ${fail} failed"
[[ ${fail} -eq 0 ]]
