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
{{- include "netvpc.regionBlocks" (list . $all) -}}
{{- toJson $all -}}
{{- end -}}

{{/*
netvpc.regionBlocks (list ROOT SUBNETS): gives each subnet with a
region_number its region's block of region_blocks.nodes (its ip_cidr_range)
and of region_blocks.pods (what its secondary_ip_blocks are cut from), unless
it names its own.
*/}}
{{- define "netvpc.regionBlocks" -}}
{{- $rb := (index . 0).Values.region_blocks -}}
{{- $taken := dict -}}
{{- range $key, $s := index . 1 -}}
{{- if not (kindIs "invalid" $s.region_number) -}}
{{- if not $rb -}}{{- fail (printf "net-vpc: subnet %s has a region_number but region_blocks is not set" $key) -}}{{- end -}}
{{- $bits := $rb.newbits -}}
{{- if kindIs "invalid" $bits }}{{ $bits = 3 }}{{ end -}}
{{- $last := int64 (include "cidrsubnet.pow2" $bits) -}}
{{- $n := toJson $s.region_number -}}
{{- if not (and (regexMatch `^[1-9][0-9]*$` $n) (le (int64 $s.region_number) $last)) -}}
{{- fail (printf "net-vpc: subnet %s has region_number %s: with newbits %s it is a whole number from 1 to %d" $key $n (toJson $bits) $last) -}}
{{- end -}}
{{- with get $taken $n -}}{{- fail (printf "net-vpc: subnets %s and %s both have region_number %s" . $key $n) -}}{{- end -}}
{{- $_ := set $taken $n $key -}}
{{- $netnum := sub $s.region_number 1 -}}
{{- if not $s.ip_cidr_range -}}
{{- $_ := set $s "ip_cidr_range" (include "cidrsubnet" (list $rb.nodes $bits $netnum)) -}}
{{- end -}}
{{- with $s.secondary_ip_blocks -}}
{{- if not .ip_cidr_range -}}
{{- $_ := set . "ip_cidr_range" (include "cidrsubnet" (list $rb.pods $bits $netnum)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
netvpc.secondaryRanges (list KEY SUBNET BASES): a subnet's secondary ranges as
JSON, {NAME: {ip_cidr_range}}: secondary_ip_ranges as written, plus one block
for each of secondary_ip_blocks.slots. BASES collects the range each subnet's
blocks are cut from; no two may overlap, as when regions that number their
clusters alike share one. A slot counts from 1, so it is
cidrsubnet's netnum plus one. */}}
{{- define "netvpc.secondaryRanges" -}}
{{- $key := index . 0 -}}{{- $s := index . 1 -}}{{- $bases := index . 2 -}}
{{- $all := dict -}}
{{- $used := dict -}}
{{- range $name, $r := $s.secondary_ip_ranges }}{{ $_ := set $all $name $r }}{{ end -}}
{{- with $s.secondary_ip_blocks -}}
{{- $b := . -}}
{{- if not $b.ip_cidr_range -}}
{{- fail (printf "net-vpc: subnet %s secondary_ip_blocks needs ip_cidr_range, or the subnet a region_number" $key) -}}
{{- end -}}
{{- /* Refuses a range that is no IPv4 one before it is compared. */ -}}
{{- $_ := include "cidrsubnet" (list $b.ip_cidr_range 0 0) -}}
{{- $new := splitList "/" $b.ip_cidr_range -}}
{{- range $other, $base := $bases -}}
{{- /* Two ranges overlap when they agree up to the shorter prefix. */ -}}
{{- $old := splitList "/" $base -}}
{{- $len := min (atoi (index $new 1)) (atoi (index $old 1)) -}}
{{- if eq (include "cidrsubnet" (list (printf "%s/%d" (index $new 0) $len) 0 0)) (include "cidrsubnet" (list (printf "%s/%d" (index $old 0) $len) 0 0)) -}}
{{- fail (printf "net-vpc: secondary_ip_blocks of subnets %s (%s) and %s (%s) overlap: cut each its own range" $other $base $key $b.ip_cidr_range) -}}
{{- end -}}
{{- end -}}
{{- $_ := set $bases $key $b.ip_cidr_range -}}
{{- $slots := dict -}}
{{- range $name, $slot := $b.slots }}{{ $_ := set $slots $name $slot }}{{ end -}}
{{- range $number := $b.numbers -}}
{{- $name := printf "pods-%s" (toJson $number) -}}
{{- if hasKey $slots $name -}}{{- fail (printf "net-vpc: subnet %s lists the pod range %s twice" $key $name) -}}{{- end -}}
{{- $_ := set $slots $name $number -}}
{{- end -}}
{{- if not $slots -}}
{{- fail (printf "net-vpc: subnet %s secondary_ip_blocks makes no range: give it slots or numbers" $key) -}}
{{- end -}}
{{- range $name, $slot := $slots -}}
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
