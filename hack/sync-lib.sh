#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
# Copy the shared helpers into every chart's templates/ (a chart is
# published alone, so it carries its own copy): lib/_kcc.tpl into the
# Google Cloud charts, lib/_ack.tpl into the AWS charts (ACK) and
# lib/_aso.tpl into the Azure charts (Azure Service Operator), lib/_krm.tpl
# into the native charts (anthropic, openai: docs/native.md). lib/_cidr.tpl
# and lib/_numbered.tpl go only into the charts whose templates, or whose
# file:// libraries' templates, include their helpers. Catalog
# charts declare hfl-common as a locked OCI dependency. The template copy
# in gtfo keeps its generated charts self-contained. The
# placement block's schema fragment (lib/hfl-common/placement.schema.json)
# goes into gtfo, which writes the block into every composed chart, and is
# the library's test chart's values.schema.json.
# hack/test.sh and hack/test-lib.sh fail when a copy differs.
set -o errexit -o nounset -o pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
for c in "${ROOT}"/charts/*/*/Chart.yaml; do
  case "$c" in
    "${ROOT}"/charts/aws/*) cp "${ROOT}/lib/_ack.tpl" "$(dirname "$c")/templates/_ack.tpl" ;;
    "${ROOT}"/charts/azure/*) cp "${ROOT}/lib/_aso.tpl" "$(dirname "$c")/templates/_aso.tpl" ;;
    "${ROOT}"/charts/anthropic/* | "${ROOT}"/charts/openai/*) cp "${ROOT}/lib/_krm.tpl" "$(dirname "$c")/templates/_krm.tpl" ;;
    *) cp "${ROOT}/lib/_kcc.tpl" "$(dirname "$c")/templates/_kcc.tpl" ;;
  esac
  t="$(dirname "$c")/templates"
  # A helper is wanted by the chart's own templates or by those of a file://
  # library it depends on.
  used=("$t")
  while read -r l; do used+=("${ROOT}/lib/${l}/templates"); done < <(sed -n 's|^ *repository: file://.*/lib/\([a-z0-9-]*\)$|\1|p' "$c")
  for helper in _cidr.tpl:cidrsubnet _numbered.tpl:numbered; do
    f="${helper%:*}"
    if grep -rqE --exclude="$f" "include \"${helper#*:}[.\"]" "${used[@]}"; then
      cp "${ROOT}/lib/${f:?}" "${t:?}/${f:?}"
    else
      rm -f "${t:?}/${f:?}"
    fi
  done
done
mkdir -p "${ROOT}/gtfo/internal/gtfo/hflcommon"
cp "${ROOT}/lib/hfl-common/templates/_hfl-common.tpl" "${ROOT}/gtfo/internal/gtfo/hflcommon/_hfl-common.tpl"
cp "${ROOT}/lib/hfl-common/placement.schema.json" "${ROOT}/gtfo/internal/gtfo/hflcommon/placement.schema.json"
cp "${ROOT}/lib/hfl-common/placement.schema.json" "${ROOT}/lib/hfl-common/tests/chart/values.schema.json"
