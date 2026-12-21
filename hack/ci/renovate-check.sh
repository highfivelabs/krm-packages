#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# The renovate/ci build (factory's renovate-ci) runs this in place of its
# default `task check`. The build image is Go without helm, and the chart
# tests call helm template (HFL-1489), so install the tools ci.yml pins
# (task, helm, kubeconform) first, then run the same check.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
export HFL_TOOLS="${HFL_TOOLS:-$HOME/.local/hfl-tools}"
hack/ci/tools.sh task helm kubeconform
export PATH="$HFL_TOOLS:$PATH"
exec task check
