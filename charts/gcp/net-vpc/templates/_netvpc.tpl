{{- /*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0
Ported from cloud-foundation-fabric modules/net-vpc (v60.0.0),
Copyright 2025 Google LLC, Apache-2.0.
*/ -}}

{{/* netvpc.networkRef: the network as a typed reference. */}}
{{- define "netvpc.networkRef" -}}
{{- if not (kindIs "invalid" .Values.vpc_reuse) -}}
external: {{ include "netvpc.networkId" . }}
{{- else -}}
name: {{ .Release.Name }}
{{- end -}}
{{- end -}}

{{/* netvpc.networkName: the network's name in Google Cloud: names.network
in full, else name with the namePrefix (at most 63 characters). Routes,
peerings and firewall policy associations without a name of their own
derive theirs from it. */}}
{{- define "netvpc.networkName" -}}
{{- include "kcc.resourceName" (list . "network" "network" .Values.name 63 "letter") -}}
{{- end -}}

{{/* netvpc.networkId: projects/<project>/global/networks/<name>. */}}
{{- define "netvpc.networkId" -}}
{{- if not .Values.project_id -}}
{{- fail "net-vpc: project_id is needed to name the network outside this chart (vpc_reuse, a remote peering, Shared VPC service projects)" -}}
{{- end -}}
{{- printf "projects/%s/global/networks/%s" .Values.project_id (include "netvpc.networkName" .) -}}
{{- end -}}

{{/*
netvpc.subnets: every subnet as JSON, {"<region>/<name>": SUBNET}, from
subnets, subnets_proxy_only, subnets_private_nat, subnets_psc and the
subnet factory's data, each with _type (regular, proxy_only,
private_nat or psc) and fabric's defaults applied, as subnets.tf does.
*/}}
{{- define "netvpc.subnets" -}}
{{- $all := dict -}}
{{- range $type, $list := dict "regular" .Values.subnets "proxy_only" .Values.subnets_proxy_only "private_nat" .Values.subnets_private_nat "psc" .Values.subnets_psc -}}
{{- range $s := $list -}}
{{- $_ := set $all (printf "%s/%s" $s.region $s.name) (merge (dict "_type" $type) $s) -}}
{{- end -}}
{{- end -}}
{{- range $file, $v := ((.Values.factories_data | default dict).subnets | default dict) -}}
{{- $type := "regular" -}}
{{- /* Not fabric's, and the factory's data has no schema to check it. */ -}}
{{- if hasKey $v "secondary_ip_blocks" }}{{ fail (printf "net-vpc: factories_data.subnets.%s: secondary_ip_blocks goes under subnets, not the factory" $file) }}{{ end -}}
{{- if $v.psc }}{{ $type = "psc" }}{{ else if $v.proxy_only }}{{ $type = "proxy_only" }}{{ else if $v.private_nat }}{{ $type = "private_nat" }}{{ end -}}
{{- $s := merge (dict "_type" $type "name" ($v.name | default $file)) (omit $v "psc" "proxy_only" "private_nat") -}}
{{- if not (hasKey $s "enable_private_access") }}{{ $_ := set $s "enable_private_access" true }}{{ end -}}
{{- if not (hasKey $s "active") }}{{ $_ := set $s "active" true }}{{ end -}}
{{- $_ := set $all (printf "%s/%s" $s.region $s.name) $s -}}
{{- end -}}
{{- toJson $all -}}
{{- end -}}

{{/*
netvpc.secondaryRanges (list KEY SUBNET USED): a subnet's secondary ranges as
JSON, {NAME: {ip_cidr_range}}: secondary_ip_ranges as written, plus one block
for each of secondary_ip_blocks.slots. A slot counts from 1, so it is
cidrsubnet's netnum plus one. USED collects the blocks of every
subnet, so that no two names get the same one.
*/}}
{{- define "netvpc.secondaryRanges" -}}
{{- $key := index . 0 -}}{{- $s := index . 1 -}}{{- $used := index . 2 -}}
{{- $all := dict -}}
{{- range $name, $r := $s.secondary_ip_ranges }}{{ $_ := set $all $name $r }}{{ end -}}
{{- with $s.secondary_ip_blocks -}}
{{- $b := . -}}
{{- range $name, $slot := $b.slots -}}
{{- if hasKey $all $name -}}
{{- fail (printf "net-vpc: subnet %s secondary range %s is in both secondary_ip_ranges and secondary_ip_blocks.slots" $key $name) -}}
{{- end -}}
{{- $at := printf "subnet %s secondary range %s" $key $name -}}
{{- if not (regexMatch `^[1-9][0-9]*$` (toJson $slot)) -}}
{{- fail (printf "net-vpc: %s has slot %s: slots are whole numbers and start at 1" $at (toJson $slot)) -}}
{{- end -}}
{{- if (gt (int64 $slot) (int64 (include "cidrsubnet.pow2" $b.newbits))) -}}
{{- fail (printf "net-vpc: %s has slot %s, but newbits %s makes slots 1 to %s" $at (toJson $slot) (toJson $b.newbits) (include "cidrsubnet.pow2" $b.newbits)) -}}
{{- end -}}
{{- $cidr := include "cidrsubnet" (list $b.ip_cidr_range $b.newbits (sub $slot 1)) -}}
{{- with get $used $cidr -}}
{{- fail (printf "net-vpc: %s and %s are both %s: give each its own slot" . $at $cidr) -}}
{{- end -}}
{{- $_ := set $used $cidr $at -}}
{{- $_ := set $all $name (dict "ip_cidr_range" $cidr) -}}
{{- end -}}
{{- end -}}
{{- toJson $all -}}
{{- end -}}
