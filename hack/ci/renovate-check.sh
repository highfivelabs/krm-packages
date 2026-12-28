#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# The renovate/ci build (factory's renovate-ci) runs this in place of its
# default `task check`. The build image is Go without helm or kubectl: the
# chart tests call helm template and gtfo argocd calls kubectl kustomize
# (HFL-1489). Install the tools ci.yml pins (task, helm, kubeconform,
# kubectl) first, then run the same check.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
export HFL_TOOLS="${HFL_TOOLS:-$HOME/.local/hfl-tools}"
hack/ci/tools.sh task helm kubeconform kubectl
export PATH="$HFL_TOOLS:$PATH"
exec task check
