{{- /*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0
Ported from cloud-foundation-fabric modules/net-vpc/subnets.tf (v60.0.0),
Copyright 2025 Google LLC, Apache-2.0.
*/ -}}
{{- define "netvpc.subnetObjects" -}}
{{- $descriptions := dict
  "regular" "Terraform-managed."
  "proxy_only" "Terraform-managed proxy-only subnet for Regional HTTPS, Internal HTTPS or Cross-Regional HTTPS Internal LB."
  "private_nat" "Terraform-managed private NAT subnet."
  "psc" "Terraform-managed subnet for Private Service Connect (PSC NAT)." }}
{{- $abandon := include "kcc.abandon" . }}
{{- $bases := dict }}
{{- range $key, $s := (include "netvpc.subnets" . | fromJson) }}
{{- include "kcc.unsupported" (list $ (printf "subnet %s ip_collection" $key) $s.ip_collection "ComputeSubnetwork has no ip_collection field") }}
{{- include "kcc.unsupported" (list $ (printf "subnet %s allow_subnet_cidr_routes_overlap" $key) $s.allow_subnet_cidr_routes_overlap "ComputeSubnetwork has no allow_subnet_cidr_routes_overlap field") }}
{{- include "kcc.unsupported" (list $ (printf "subnet %s reserved_internal_range" $key) $s.reserved_internal_range "internal ranges are alpha in v1.160.0 and not ported yet") }}
{{- $ipv6Only := and $s.ipv6 $s.ipv6.ipv6_only }}
{{- if and (not $ipv6Only) (not $s.ip_cidr_range) }}
{{- fail (printf "net-vpc: subnet %s needs ip_cidr_range (or ipv6.ipv6_only)" $key) }}
{{- end }}
{{- $name := include "kcc.name" (list (include "kcc.release" $) "subnet" $s.region $s.name) }}
---
apiVersion: compute.cnrm.cloud.google.com/v1beta1
kind: ComputeSubnetwork
metadata:
  {{- include "kcc.metadata" (dict "root" $ "name" $name "id" (printf "subnet:%s" $key) "project" $.Values.project_id "abandon" $abandon) | nindent 2 }}
spec:
  resourceID: {{ include "kcc.cloudName" (list $ "subnet" $s.name 63 "letter") }}
  region: {{ $s.region }}
  networkRef:
    {{- include "netvpc.networkRef" $ | nindent 4 }}
  {{- if not $ipv6Only }}
  ipCidrRange: {{ $s.ip_cidr_range | quote }}
  {{- end }}
  {{- $d := (kindIs "invalid" $s.description) | ternary (get $descriptions $s._type) $s.description }}
  {{- with $d }}
  description: {{ . | quote }}
  {{- end }}
  {{- if eq $s._type "regular" }}
  privateIpGoogleAccess: {{ (kindIs "invalid" $s.enable_private_access) | ternary true $s.enable_private_access }}
  {{- with $s.ipv6 }}
  stackType: {{ (.ipv6_only | default false) | ternary "IPV6_ONLY" "IPV4_IPV6" }}
  ipv6AccessType: {{ .access_type | default "INTERNAL" }}
  {{- end }}
  {{- with include "netvpc.secondaryRanges" (list $key $s $bases) | fromJson }}
  secondaryIpRange:
    {{- range $rname, $r := . }}
    {{- include "kcc.unsupported" (list $ (printf "subnet %s secondary range %s reserved_internal_range" $key $rname) $r.reserved_internal_range "internal ranges are alpha in v1.160.0 and not ported yet") }}
    - rangeName: {{ $rname }}
      ipCidrRange: {{ $r.ip_cidr_range | quote }}
    {{- end }}
  {{- end }}
  {{- else if eq $s._type "proxy_only" }}
  purpose: {{ ($s.global | default false) | ternary "GLOBAL_MANAGED_PROXY" "REGIONAL_MANAGED_PROXY" }}
  role: {{ ((kindIs "invalid" $s.active) | ternary true $s.active) | ternary "ACTIVE" "BACKUP" }}
  {{- else if eq $s._type "private_nat" }}
  purpose: PRIVATE_NAT
  {{- else if eq $s._type "psc" }}
  purpose: PRIVATE_SERVICE_CONNECT
  {{- end }}
  {{- if and (has $s._type (list "regular" "psc")) $s.flow_logs_config }}
  {{- with $s.flow_logs_config }}
  {{- /* fabric sends null for what flow_logs_config leaves out, and the
  google provider then sends its defaults, which the subnet and the
  Terraform state hold: render them, so an adopted subnet is unchanged. */}}
  logConfig:
    aggregationInterval: {{ .aggregation_interval | default "INTERVAL_5_SEC" }}
    filterExpr: {{ .filter_expression | default "true" | quote }}
    flowSampling: {{ if kindIs "invalid" .flow_sampling }}0.5{{ else }}{{ .flow_sampling }}{{ end }}
    metadata: {{ .metadata | default "INCLUDE_ALL_METADATA" }}
    {{- if and (eq (.metadata | default "") "CUSTOM_METADATA") .metadata_fields }}
    metadataFields: {{ toJson .metadata_fields }}
    {{- end }}
  {{- end }}
  {{- end }}
{{- if ne $s._type "private_nat" }}
{{- include "kcc.iam" (dict "root" $ "base" $name "idPrefix" (printf "subnet:%s:" $key) "resourceRef" (dict "apiVersion" "compute.cnrm.cloud.google.com/v1beta1" "kind" "ComputeSubnetwork" "name" $name) "v" $s) }}
{{- end }}
{{- end }}
{{- end -}}
