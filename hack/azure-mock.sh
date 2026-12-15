#!/usr/bin/env bash
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
#
# Apply each Azure chart's tests/mock.values.yaml to aso-extensions' fake
# cloud with stock Azure Service Operator, and check every object becomes
# Ready and is deleted (docs/azure.md, "8. Charts", Testing, layer 2). The
# Azure counterpart of hack/mock-apply.sh. Only on an offload VM; `task
# test-mock-azure` runs it:
#
#   ../scripts/offload/offload run -- env ASOX_TARBALL=gs://.../asox-<commit>.tar.gz hack/azure-mock.sh
#
# How (aso-extensions' docs/fake-cloud.md, "Stock ASO against the fake
# cloud"): a kind cluster runs aso-extensions' fake Resource Manager
# (cmd/fakearm, a store of resources by ARM ID) and fake Entra
# (cmd/fakeentra, answering as login.microsoftonline.com through a CoreDNS
# rewrite), both over TLS from a throwaway CA (its tests/operator/fixtures);
# ASO v2.22.0 from its own Helm chart talks to them: Resource Manager at
# https://fakearm.fake-cloud.svc, workload identity (its service account's
# token, which the fake Entra takes as the subject), the CA through
# SSL_CERT_FILE. Beside ASO, aso-extensions' manager (hack/asox-manager.sh)
# reconciles the charts' aso-extensions kinds (a lock, an SOA record ...)
# against the same fakes, as the same client under its own service account.
# Nothing reaches Azure. aso-extensions is read from
# ASOX_TARBALL (a `git archive` of one commit, in Cloud Storage) or
# ASOX_DIR (a checkout). MOCK_CHARTS="avm-res-network-routetable ..."
# applies only those charts. Writes offload-artifacts/azure-mock/.
#
# The fake keeps a resource's body as sent and adds its id, name, type and
# provisioningState, and computes what Azure computes that the charts read
# (an address, a principal ID, a login server, a vault's URI, FQDNs;
# aso-extensions' pkg/fakecloud/arm/computed.go), so every Package's outputs
# must evaluate too. A vault's data plane (<vault>.vault.azure.net) is
# tools/vaultroute inside the cluster (a CoreDNS rewrite; it serves
# fakearm's certificate, which carries the name): a VaultKey reads its key
# there, which vaultroute takes to fakearm (given ASO's tenant, which Key
# Vault's challenge names), and aso-extensions' VaultSecret writes its
# secret there, which vaultroute takes to aso-extensions' fake vault
# (cmd/fakevault, one vault: KV_SECRETS_VAULT, the Key Vault chart's mock
# vault). aso-extensions' Entra kinds
# (a DirectoryRoleAssignment) reach a fake Microsoft Graph (cmd/fakegraph,
# MICROSOFT_GRAPH_ENDPOINT on the manager), whose directory holds the
# principals the mock values name (GRAPH_PRINCIPALS).
set -o errexit -o nounset -o pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}"
ASO_VERSION="$(sed -n 's/^| Azure Service Operator release | `v\([0-9.]*\)`.*/\1/p' UPSTREAM.md)"
CERT_MANAGER_VERSION=v1.15.3
TIMEOUT="${MOCK_TIMEOUT:-300}"
OUT="${ROOT}/offload-artifacts/azure-mock"
WORK="$(mktemp -d)"
CLUSTER=catalog-azure-mock
NS=catalog-mock
ASO_NS=azureserviceoperator-system
# The fake cloud's subscription and tenant: the ones every mock.values.yaml
# names (/subscriptions/0000.../resourceGroups/catalog-rg).
SUB=00000000-0000-0000-0000-000000000000
TENANT=11111111-2222-3333-4444-555555555555
CLIENT=22222222-3333-4444-5555-666666666666
RG="/subscriptions/${SUB}/resourceGroups/catalog-rg"
# The fake Graph directory's users, groups and service principals: the
# object IDs the mock values assign directory roles to
# (avm-res-authorization-roleassignment's mock-user).
GRAPH_PRINCIPALS=0a0a0a0a-0000-4000-8000-000000000001
# The vault whose secrets the fake vault holds: the Key Vault chart's
# tests/mock.values.yaml's (cmd/fakevault serves one vault; its secrets'
# IDs carry this host).
KV_SECRETS_VAULT=catalog-kv-001
mkdir -p "${OUT}"

for t in docker kind kubectl helm go jq; do
  command -v "$t" >/dev/null || { echo "azure-mock: $t is not installed" >&2; exit 2; }
done
cleanup() {
  kind delete cluster --name "${CLUSTER}" >/dev/null 2>&1 || true
  rm -rf "${WORK}"
}
trap cleanup EXIT
# shellcheck source=hack/asox-manager.sh
source "${ROOT}/hack/asox-manager.sh"
asox_fetch "${WORK}"

echo "== the fake cloud: fakearm, fakeentra, fakegraph and fakevault from ${ASOX_TARBALL:-${ASOX_DIR}}"
(cd "${ASOX_DIR}" && CGO_ENABLED=0 go build -o "${WORK}/bin/" ./cmd/fakearm ./cmd/fakeentra ./cmd/fakegraph ./cmd/fakevault \
  && go run ./tests/operator/fixtures --out "${WORK}/fixtures" --tenant "${TENANT}" --client "${CLIENT}")
(cd tools && CGO_ENABLED=0 go build -o "${WORK}/bin/" ./vaultroute)
for b in fakearm fakeentra fakegraph fakevault vaultroute; do
  mkdir -p "${WORK}/img-${b}"
  cp "${WORK}/bin/${b}" "${WORK}/img-${b}/${b}"
  printf 'FROM scratch\nCOPY %s /%s\nENTRYPOINT ["/%s"]\n' "${b}" "${b}" "${b}" >"${WORK}/img-${b}/Dockerfile"
  docker build -q -t "catalog.local/${b}:mock" "${WORK}/img-${b}" >/dev/null
done

kind create cluster --name "${CLUSTER}" --wait 180s
export KUBECONFIG="${WORK}/kubeconfig"
kind get kubeconfig --name "${CLUSTER}" >"${KUBECONFIG}"
asox_build_manager "${WORK}"
for b in fakearm fakeentra fakegraph fakevault vaultroute; do kind load docker-image "catalog.local/${b}:mock" --name "${CLUSTER}" >/dev/null; done

kubectl create namespace fake-cloud >/dev/null
kubectl create namespace "${ASO_NS}" >/dev/null
for b in fakearm fakeentra fakegraph fakevault; do
  kubectl -n fake-cloud create secret tls "${b}-tls" --cert "${WORK}/fixtures/${b}.crt" --key "${WORK}/fixtures/${b}.key" >/dev/null
done
for ns in "${ASO_NS}" fake-cloud; do
  kubectl -n "${ns}" create configmap fake-cloud-ca --from-file=ca.crt="${WORK}/fixtures/ca.crt" >/dev/null
done
# ASO's workload identity token names its service account; the fake Entra
# puts that subject in the token, and fakearm trusts it for this client.
ASO_SUBJECT="system:serviceaccount:${ASO_NS}:azureserviceoperator-default"
# aso-extensions' manager acts as the same client under its own service
# account (its config/manager), so fakearm trusts that subject too.
ASOX_SUBJECT="system:serviceaccount:${ASO_NS}:aso-extensions-manager"
# The fakes serve on 443 in the pod too: ASO's chart installs network
# policies that let its controller reach TCP 443 only, and a policy sees the
# pod's port, not the Service's.
cat >"${WORK}/fake-cloud.yaml" <<EOF
apiVersion: apps/v1
kind: Deployment
metadata: {name: fakearm, namespace: fake-cloud}
spec:
  replicas: 1
  selector: {matchLabels: {app: fakearm}}
  template:
    metadata: {labels: {app: fakearm}}
    spec:
      containers:
      - name: fakearm
        image: catalog.local/fakearm:mock
        imagePullPolicy: Never
        args: [--listen=:443, --audience=https://fakearm.fake-cloud.svc, "--tenant=${TENANT}", "--trust=${CLIENT}=${ASO_SUBJECT}", "--trust=${CLIENT}=${ASOX_SUBJECT}", "--resource=/subscriptions/${SUB},${RG}"]
        ports: [{containerPort: 443}]
        volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: fakearm-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: fakearm, namespace: fake-cloud}
spec:
  selector: {app: fakearm}
  ports: [{port: 443, targetPort: 443}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: fakeentra, namespace: fake-cloud}
spec:
  replicas: 1
  selector: {matchLabels: {app: fakeentra}}
  template:
    metadata: {labels: {app: fakeentra}}
    spec:
      containers:
      - name: fakeentra
        image: catalog.local/fakeentra:mock
        imagePullPolicy: Never
        args: [--listen=:443]
        ports: [{containerPort: 443}]
        volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: fakeentra-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: fakeentra, namespace: fake-cloud}
spec:
  selector: {app: fakeentra}
  ports: [{port: 443, targetPort: 443}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: fakegraph, namespace: fake-cloud}
spec:
  replicas: 1
  selector: {matchLabels: {app: fakegraph}}
  template:
    metadata: {labels: {app: fakegraph}}
    spec:
      containers:
      - name: fakegraph
        image: catalog.local/fakegraph:mock
        imagePullPolicy: Never
        args: [--listen=:443, --audience=https://fakegraph.fake-cloud.svc, "--trust=${CLIENT}=${ASOX_SUBJECT}", "--principal=${GRAPH_PRINCIPALS}"]
        ports: [{containerPort: 443}]
        volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: fakegraph-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: fakegraph, namespace: fake-cloud}
spec:
  selector: {app: fakegraph}
  ports: [{port: 443, targetPort: 443}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: fakevault, namespace: fake-cloud}
spec:
  replicas: 1
  selector: {matchLabels: {app: fakevault}}
  template:
    metadata: {labels: {app: fakevault}}
    spec:
      containers:
      - name: fakevault
        image: catalog.local/fakevault:mock
        imagePullPolicy: Never
        args: [--listen=:443, "--base-url=https://${KV_SECRETS_VAULT}.vault.azure.net", "--trust=${CLIENT}=${ASO_SUBJECT}", "--trust=${CLIENT}=${ASOX_SUBJECT}"]
        ports: [{containerPort: 443}]
        volumeMounts: [{name: tls, mountPath: /tls, readOnly: true}]
      volumes: [{name: tls, secret: {secretName: fakevault-tls}}]
---
apiVersion: v1
kind: Service
metadata: {name: fakevault, namespace: fake-cloud}
spec:
  selector: {app: fakevault}
  ports: [{port: 443, targetPort: 443}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: vaultroute, namespace: fake-cloud}
spec:
  replicas: 1
  selector: {matchLabels: {app: vaultroute}}
  template:
    metadata: {labels: {app: vaultroute}}
    spec:
      containers:
      - name: vaultroute
        image: catalog.local/vaultroute:mock
        imagePullPolicy: Never
        args: [--listen=:443, --ca=/fake-cloud-ca/ca.crt, --keys=https://fakearm.fake-cloud.svc, --secrets=https://fakevault.fake-cloud.svc]
        ports: [{containerPort: 443}]
        volumeMounts:
        - {name: tls, mountPath: /tls, readOnly: true}
        - {name: fake-cloud-ca, mountPath: /fake-cloud-ca, readOnly: true}
      volumes:
      - {name: tls, secret: {secretName: fakearm-tls}}
      - {name: fake-cloud-ca, configMap: {name: fake-cloud-ca}}
---
apiVersion: v1
kind: Service
metadata: {name: vaultroute, namespace: fake-cloud}
spec:
  selector: {app: vaultroute}
  ports: [{port: 443, targetPort: 443}]
EOF
kubectl apply -f "${WORK}/fake-cloud.yaml" >/dev/null
kubectl -n fake-cloud rollout status deploy/fakearm --timeout=180s
kubectl -n fake-cloud rollout status deploy/fakeentra --timeout=180s
kubectl -n fake-cloud rollout status deploy/fakegraph --timeout=180s
kubectl -n fake-cloud rollout status deploy/fakevault --timeout=180s
kubectl -n fake-cloud rollout status deploy/vaultroute --timeout=180s
# login.microsoftonline.com is the fake Entra inside the cluster, and every
# vault's data plane (<vault>.vault.azure.net: ASO's VaultKey reads keys
# there, aso-extensions' VaultSecret writes secrets) is vaultroute, which
# sends keys to fakearm and the rest to fakevault.
corefile="$(kubectl -n kube-system get configmap coredns -o jsonpath='{.data.Corefile}')"
corefile="$(awk '{print} /^ *ready *$/ {
  print "    rewrite name exact login.microsoftonline.com fakeentra.fake-cloud.svc.cluster.local answer auto"
  print "    rewrite name regex (.+)\\.vault\\.azure\\.net vaultroute.fake-cloud.svc.cluster.local answer auto"}' <<<"${corefile}")"
grep -q 'vault' <<<"${corefile}" || { echo "azure-mock: no ready line in the Corefile for the rewrite" >&2; exit 1; }
kubectl -n kube-system create configmap coredns --from-literal=Corefile="${corefile}" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
kubectl -n kube-system rollout restart deploy/coredns >/dev/null
kubectl -n kube-system rollout status deploy/coredns --timeout=120s

echo "== cert-manager ${CERT_MANAGER_VERSION}, Azure Service Operator v${ASO_VERSION} against the fake cloud"
helm install cert-manager cert-manager --repo https://charts.jetstack.io --version "${CERT_MANAGER_VERSION}" \
  --namespace cert-manager --create-namespace --set crds.enabled=true --wait --timeout 10m >/dev/null
helm install aso azure-service-operator --repo https://raw.githubusercontent.com/Azure/azure-service-operator/main/v2/charts \
  --version "v${ASO_VERSION}" --namespace "${ASO_NS}" \
  --set azureSubscriptionID="${SUB}" --set azureTenantID="${TENANT}" --set azureClientID="${CLIENT}" \
  --set useWorkloadIdentityAuth=true \
  --set azureResourceManagerEndpoint=https://fakearm.fake-cloud.svc \
  --set azureResourceManagerAudience=https://fakearm.fake-cloud.svc \
  --set crdPattern="$(asox_crd_pattern 'resources.azure.com/*;network.azure.com/*;storage.azure.com/*;keyvault.azure.com/*;authorization.azure.com/*;insights.azure.com/*;alertsmanagement.azure.com/*;managedidentity.azure.com/*;operationalinsights.azure.com/*;containerregistry.azure.com/*;containerservice.azure.com/*;dbforpostgresql.azure.com/*;cognitiveservices.azure.com/*;app.azure.com/*;cache.azure.com/*;subscription.azure.com/*')" \
  --timeout 10m >/dev/null
# The fake cloud's CA, trusted through SSL_CERT_FILE.
kubectl -n "${ASO_NS}" patch deployment azureserviceoperator-controller-manager --type strategic -p '{
  "spec": {"template": {"spec": {
    "volumes": [{"name": "fake-cloud-ca", "configMap": {"name": "fake-cloud-ca"}}],
    "containers": [{"name": "manager",
      "env": [{"name": "SSL_CERT_FILE", "value": "/fake-cloud-ca/ca.crt"}],
      "volumeMounts": [{"name": "fake-cloud-ca", "mountPath": "/fake-cloud-ca", "readOnly": true}]}]}}}}' >/dev/null
kubectl -n "${ASO_NS}" rollout status deployment azureserviceoperator-controller-manager --timeout 10m
for _ in $(seq 60); do kubectl get crd virtualnetworks.network.azure.com >/dev/null 2>&1 && break; sleep 5; done
kubectl wait --for=condition=Established crd --all --timeout=300s >/dev/null

echo "== aso-extensions' manager beside ASO, against the same fake cloud"
# Its token as ASO's: a projected service account token for Entra's
# audience where ASO's credential reads it, the fake cloud's CA, and the
# fake Microsoft Graph for its Entra kinds.
asox_install_manager "${CLUSTER}" '{
  "spec": {"template": {"spec": {
    "volumes": [
      {"name": "azure-identity", "projected": {"sources": [{"serviceAccountToken": {"audience": "api://AzureADTokenExchange", "expirationSeconds": 3600, "path": "azure-identity"}}]}},
      {"name": "fake-cloud-ca", "configMap": {"name": "fake-cloud-ca"}}],
    "containers": [{"name": "manager",
      "env": [{"name": "SSL_CERT_FILE", "value": "/fake-cloud-ca/ca.crt"},
        {"name": "MICROSOFT_GRAPH_ENDPOINT", "value": "https://fakegraph.fake-cloud.svc"}],
      "volumeMounts": [
        {"name": "azure-identity", "mountPath": "/var/run/secrets/tokens", "readOnly": true},
        {"name": "fake-cloud-ca", "mountPath": "/fake-cloud-ca", "readOnly": true}]}]}}}}'
kubectl create namespace "${NS}" >/dev/null
(cd tools && go build -o "${ROOT}/bin/catalogtool" ./catalogtool)

summary="${OUT}/summary.md"
{
  echo "# Azure fake-cloud apply, $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo
  echo "Catalog commit $(git rev-parse --short HEAD 2>/dev/null || echo unknown); aso-extensions ${ASOX_TARBALL:-${ASOX_DIR}}; Azure Service Operator v${ASO_VERSION} and aso-extensions' manager on kind against fakearm, fakeentra, fakegraph and fakevault (behind vaultroute)."
  echo
  echo "| Chart | Object | Ready | Deleted | Message |"
  echo "| --- | --- | --- | --- | --- |"
} >"${summary}"
total=0; failed=0
# The resource group chart last: its mock is the group every other mock is
# in (catalog-rg), and deleting it takes the group from the fake.
dirs=()
for d in charts/azure/*/; do [[ "${d}" == */avm-res-resources-resourcegroup/ ]] || dirs+=("${d}"); done
dirs+=(charts/azure/avm-res-resources-resourcegroup/)
# Each chart's tests/mock.values.yaml, then any tests/mock-<case>.values.yaml
# (a second shape of the chart, as an aso-extensions kind in place of ASO's
# where a field needs the newer API version), each a case of its own.
for dir in "${dirs[@]}"; do
 chart0="$(basename "${dir}")"
 if [[ -n "${MOCK_CHARTS:-}" && " ${MOCK_CHARTS} " != *" ${chart0} "* ]]; then continue; fi
 for mockv in "${dir}"tests/mock.values.yaml "${dir}"tests/mock-*.values.yaml; do
  [[ -f "${mockv}" ]] || continue
  case_="$(basename "${mockv}" .values.yaml)"
  chart="${chart0}"; [[ "${case_}" == mock ]] || chart="${chart0}/${case_#mock-}"
  echo "== ${chart}"
  mkdir -p "${OUT}/${chart}"
  bin/catalogtool chart-deps "${dir}"
  helm template mock "${dir}" --namespace "${NS}" -f "${mockv}" >"${OUT}/${chart}/rendered.yaml"
  # The Secrets the case references ("# secret: NAME KIND" lines), made now
  # from generated material (docs/secrets.md); never in the repository.
  hack/test-secret.sh "${NS}" "${mockv}"
  kubectl apply --server-side -n "${NS}" -f "${OUT}/${chart}/rendered.yaml" >"${OUT}/${chart}/apply.log"
  mapfile -t objects < <(kubectl get -n "${NS}" -f "${OUT}/${chart}/rendered.yaml" -o json \
    | jq -r '(if .items then .items else [.] end)[] | "\(.kind | ascii_downcase).\(.apiVersion | split("/") | .[1]).\(.apiVersion | split("/") | .[0])/\(.metadata.name)"')
  declare -A ready=()
  deadline=$(( $(date +%s) + TIMEOUT ))
  for o in "${objects[@]}"; do
    left=$(( deadline - $(date +%s) )); (( left < 5 )) && left=5
    if kubectl wait -n "${NS}" --for=condition=Ready "${o}" --timeout="${left}s" >/dev/null 2>&1; then ready["$o"]=yes; else ready["$o"]=no; fi
  done
  kubectl get -n "${NS}" -f "${OUT}/${chart}/rendered.yaml" -o json \
    | jq 'if .items then . else {apiVersion: "v1", kind: "List", items: [.]} end' >"${OUT}/${chart}/live.json"
  if bin/catalogtool outputs "${dir}/package.yaml" "${OUT}/${chart}/live.json" "${dir}/values.yaml" "${mockv}" >"${OUT}/${chart}/outputs.json" 2>"${OUT}/${chart}/outputs.err"; then
    outputs=evaluated
  else
    outputs="not evaluated: $(tr '\n|' '  ' <"${OUT}/${chart}/outputs.err" | cut -c1-120)"
    failed=$((failed + 1))
  fi
  # --ignore-not-found: deleting an owner lets Kubernetes collect the
  # children ASO gave it as owner references, which can go before
  # kubectl reaches them in the file (the fake cloud deletes fast).
  kubectl delete -n "${NS}" -f "${OUT}/${chart}/rendered.yaml" --wait=false --ignore-not-found >/dev/null
  deadline=$(( $(date +%s) + TIMEOUT ))
  while (( $(date +%s) < deadline )); do
    left=0
    for o in "${objects[@]}"; do kubectl get -n "${NS}" "${o}" >/dev/null 2>&1 && left=$((left + 1)); done
    (( left == 0 )) && break
    sleep 5
  done
  hack/test-secret.sh --delete "${NS}" "${mockv}"
  for o in "${objects[@]}"; do
    total=$((total + 1))
    msg="$(jq -r --arg n "${o#*/}" '.items[] | select(.metadata.name == $n) | (.status.conditions // [])[] | select(.type=="Ready") | .message' "${OUT}/${chart}/live.json" | tr '\n|' '  ' | cut -c1-160)"
    if kubectl get -n "${NS}" "${o}" >/dev/null 2>&1; then deleted=no; else deleted=yes; fi
    [[ "${ready[$o]}" == yes && "${deleted}" == yes ]] || failed=$((failed + 1))
    echo "| ${chart} | ${o%%.*}/${o#*/} | ${ready[$o]} | ${deleted} | ${msg} |" >>"${summary}"
    echo "   ${o}: ready=${ready[$o]} deleted=${deleted} ${msg}"
  done
  echo "| ${chart} | outputs | | | ${outputs} |" >>"${summary}"
  echo "-- outputs: ${outputs}"
  unset ready
 done
done
kubectl -n "${ASO_NS}" logs deployment/azureserviceoperator-controller-manager --tail=-1 >"${OUT}/aso.log" 2>&1 || true
asox_manager_logs "${OUT}/asox-manager.log"
kubectl -n fake-cloud logs deployment/fakearm --tail=-1 >"${OUT}/fakearm.log" 2>&1 || true
kubectl -n fake-cloud logs deployment/fakeentra --tail=-1 >"${OUT}/fakeentra.log" 2>&1 || true
kubectl -n fake-cloud logs deployment/fakegraph --tail=-1 >"${OUT}/fakegraph.log" 2>&1 || true
kubectl -n fake-cloud logs deployment/fakevault --tail=-1 >"${OUT}/fakevault.log" 2>&1 || true
kubectl -n fake-cloud logs deployment/vaultroute --tail=-1 >"${OUT}/vaultroute.log" 2>&1 || true
{
  echo
  echo "${total} objects; ${failed} failures (an object not Ready or not deleted, or a chart's outputs not evaluated)."
} >>"${summary}"
cat "${summary}"
[[ ${total} -gt 0 && ${failed} -eq 0 ]]
