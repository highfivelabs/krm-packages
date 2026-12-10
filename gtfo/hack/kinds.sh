#!/usr/bin/env bash
# Refreshes what gtfo embeds about kinds: krm-registry's terraform-kinds.json
# and the schemas of the CRDs of the kinds it names, at the pins it records.
# Everything fetched is public. Needs Go, git, curl and jq.
#
#   gtfo/hack/kinds.sh [krm-registry ref]
set -euo pipefail
cd "$(dirname "$0")/.."
ref="${1:-main}"
org=https://github.com/highfivelabs
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
data=internal/gtfo/data

curl -fsSL "https://raw.githubusercontent.com/highfivelabs/krm-registry/$ref/terraform-kinds.json" >"$work/kinds.json"
gzip -9 -n -c "$work/kinds.json" >"$data/terraform-kinds.json.gz"

# at repo-url commit dir...: a sparse checkout of the directories.
at() {
  local url="$1" commit="$2" into
  into="$work/src/$(basename "$1" .git)"
  shift 2
  git init -q "$into"
  git -C "$into" remote add origin "$url"
  git -C "$into" sparse-checkout set "$@"
  git -C "$into" fetch -q --depth 1 --filter=blob:none origin "$commit" || return 1
  git -C "$into" checkout -q FETCH_HEAD
}
for repo in $(jq -r '.pins | keys[]' "$work/kinds.json"); do
  commit="$(jq -r --arg r "$repo" '.pins[$r]' "$work/kinds.json")"
  case "$repo" in
    k8s-config-connector) at https://github.com/GoogleCloudPlatform/k8s-config-connector.git "$commit" config/crds ;;
    ack-extensions) at "$org/$repo.git" "$commit" config/crds cloudcontrol/config/crds docs/coverage ;;
    aso-extensions) at "$org/$repo.git" "$commit" config/crds docs/coverage ;;
    *) at "$org/$repo.git" "$commit" config/crds ;;
  esac
done
# ACK's controllers and ASO, at the releases the coverage reports measure.
# sources.yaml lists each controller's commit, then its release, then its repo.
awk '$1 == "-" && $2 == "commit:" { c = $3 } $1 == "release:" { r = $2 }
  $1 == "repo:" && $2 ~ /-controller$/ { print $2, c, r }' \
  "$work/src/ack-extensions/docs/coverage/sources.yaml" |
  while read -r repo commit release; do
    url="https://github.com/aws-controllers-k8s/$repo.git"
    # A pinned commit its repository no longer holds: the release it was.
    at "$url" "$commit" helm/crds pkg/resource </dev/null 2>/dev/null ||
      { rm -rf "$work/src/$repo" && at "$url" "refs/tags/$release" helm/crds pkg/resource </dev/null; }
  done
aso="$(awk '$1 == "nearestRelease:" { print $2; exit }' "$work/src/aso-extensions/docs/coverage/sources.yaml")"
mkdir -p "$work/src/aso"
curl -fsSL "https://github.com/Azure/azure-service-operator/releases/download/$aso/azureserviceoperator_customresourcedefinitions_$aso.yaml" >"$work/src/aso/crds.yaml"

go run ./cmd/kindschemas -out "$data/schemas.json.gz" "$work/src"
ls -l "$data"
