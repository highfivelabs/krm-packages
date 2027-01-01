#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# Which cloud kinds hold data or give access (bundt providers.md R25): fetch the
# CRDs of the releases in providers/holding/releases.txt and write what
# `catalogtool holding` makes of them and providers/holding/overrides.txt: the
# descriptors in providers/ and the two files Bundt copies. With "check", fail
# when a committed file is not what this would write.
set -o errexit -o nounset -o pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RELEASES="${ROOT}/providers/holding/releases.txt"
CACHE="${HOLDING_CACHE:-${ROOT}/.cache/holding}"

# The two releases that UPSTREAM.md pins for the charts are the ones judged here.
for row in "google.kcc|Config Connector release" "azure.aso|Azure Service Operator release"; do
  want="$(sed -n "s/^| ${row#*|} | \`\(v[0-9.]*\)\`.*/\1/p" "${ROOT}/UPSTREAM.md")"
  got="$(awk -v p="${row%%|*}" '$1 == p {print $3}' "${RELEASES}")"
  [[ "${want}" == "${got}" ]] || { echo "holding.sh: UPSTREAM.md pins ${want} for ${row%%|*}, releases.txt judges ${got}" >&2; exit 1; }
done

fetch() { # fetch <provider> <repo> <ref> <commit>
  local provider=$1 repo=$2 ref=$3 commit=$4 path out
  out="${CACHE}/crds/${provider}/${repo##*/}@${commit#-}${ref}"
  [[ -f "${out}/.done" ]] && return 0
  mkdir -p "${out}"
  if [[ "${provider}" == azure.aso ]]; then
    curl -fsSL -o "${out}/crds.yaml" \
      "https://github.com/${repo}/releases/download/${ref}/azureserviceoperator_customresourcedefinitions_${ref}.yaml"
  else
    case "${repo##*/}" in
      k8s-config-connector) path="config/crds/resources" ;;
      *-controller) path="helm/crds" ;;
      ack-extensions) path="config/crds/bases cloudcontrol/config/crds" ;;
      *) path="config/crds" ;;
    esac
    git init -q "${out}/.git-src"
    git -C "${out}/.git-src" remote add origin "https://github.com/${repo}.git"
    # shellcheck disable=SC2086 # one word per directory
    git -C "${out}/.git-src" sparse-checkout set ${path}
    git -C "${out}/.git-src" fetch -q --depth 1 --filter=blob:none origin "${commit}"
    git -C "${out}/.git-src" checkout -q FETCH_HEAD
    local p
    for p in ${path}; do cp "${out}/.git-src/${p}"/*.yaml "${out}/"; done
  fi
  touch "${out}/.done"
}
export -f fetch
export CACHE
grep -v '^#' "${RELEASES}" | xargs -P 8 -n 4 bash -c 'set -e; fetch "$@"' fetch

(cd "${ROOT}/tools" && go run ./catalogtool holding "${ROOT}" "${CACHE}/crds" "${1:-write}")
