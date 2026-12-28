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
name: {{ include "kcc.release" . }}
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
{{- include "netvpc.serviceBlocks" (list . $all) -}}
{{- include "netvpc.privateServices" (list . $all) -}}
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
{{- if not (and $rb.nodes $rb.pods) -}}{{- fail (printf "net-vpc: subnet %s has a region_number, which needs region_blocks.nodes and region_blocks.pods" $key) -}}{{- end -}}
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

{{/* netvpc.ranges SUBNETS: every IPv4 range they name, as JSON {WHAT: CIDR}. */}}
{{- define "netvpc.ranges" -}}
{{- $out := dict -}}
{{- range $key, $s := . -}}
{{- with $s.ip_cidr_range }}{{ $_ := set $out (printf "subnet %s" $key) . }}{{ end -}}
{{- with $s.secondary_ip_blocks }}{{ with .ip_cidr_range }}{{ $_ := set $out (printf "subnet %s secondary_ip_blocks" $key) . }}{{ end }}{{ end -}}
{{- range $name, $r := $s.secondary_ip_ranges -}}
{{- with $r.ip_cidr_range }}{{ $_ := set $out (printf "subnet %s range %s" $key $name) . }}{{ end -}}
{{- end -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{/*
netvpc.serviceBlocks (list ROOT SUBNETS): for each of service_regions, adds
the subnets asked for of the region's /19 of region_blocks.services:
published_services NAT subnets from its first /20, proxy-only subnets from
the /21 after it, and ordinary subnets of a /24 slot each in the last /21.
The smallest sizes are in values.schema.json, each with its source.
*/}}
{{- define "netvpc.serviceBlocks" -}}
{{- $root := index . 0 -}}{{- $all := index . 1 -}}
{{- $v := $root.Values -}}
{{- $numbers := dict -}}
{{- $regions := dict -}}
{{- /* The typed subnets' ranges, which a made one must stay clear of, and the
regions that keep their own active proxy-only subnet of a kind. */ -}}
{{- $typed := include "netvpc.ranges" $all | fromJson -}}
{{- range $c := $v.psa_configs -}}
{{- range $name, $cidr := $c.ranges -}}{{- $_ := set $typed (printf "psa_configs range %s" $name) $cidr -}}{{- end -}}
{{- end -}}
{{- /* One active proxy-only subnet of a purpose in a region:
https://docs.cloud.google.com/load-balancing/docs/proxy-only-subnets */ -}}
{{- $proxied := dict -}}
{{- range $key, $s := $all -}}
{{- if and (eq $s._type "proxy_only") (ne (toJson $s.active) "false") -}}
{{- $kind := printf "%s/%t" $s.region (default false $s.global) -}}
{{- with get $proxied $kind -}}{{- fail (printf "net-vpc: %s and %s are both active proxy-only subnets of one purpose in a region: set active: false on the backup" . $key) -}}{{- end -}}
{{- $_ := set $proxied $kind $key -}}
{{- end -}}
{{- end -}}
{{- range $r := $v.service_regions -}}
{{- $base := ($v.region_blocks | default dict).services -}}
{{- if not $base -}}{{- fail "net-vpc: service_regions needs region_blocks.services" -}}{{- end -}}
{{- $have := atoi (index (splitList "/" (include "cidrsubnet" (list $base 0 0))) 1) -}}
{{- if gt $have 19 -}}{{- fail (printf "net-vpc: region_blocks.services %s holds no /19" $base) -}}{{- end -}}
{{- $blocks := int64 (include "cidrsubnet.pow2" (sub 19 $have)) -}}
{{- $n := toJson $r.region_number -}}
{{- if or (lt (int64 $r.region_number) 1) (gt (int64 $r.region_number) $blocks) -}}
{{- fail (printf "net-vpc: service_regions %s has region_number %s: %s holds blocks 1 to %d" $r.region $n $base $blocks) -}}
{{- end -}}
{{- with get $numbers $n -}}{{- fail (printf "net-vpc: service_regions %s and %s both have region_number %s" . $r.region $n) -}}{{- end -}}
{{- if hasKey $regions $r.region -}}{{- fail (printf "net-vpc: service_regions lists %s twice" $r.region) -}}{{- end -}}
{{- $_ := set $numbers $n $r.region -}}
{{- $_ := set $regions $r.region $n -}}
{{- $block := include "cidrsubnet" (list $base (sub 19 $have) (sub $r.region_number 1)) -}}
{{- $count := $r.published_services -}}
{{- if kindIs "invalid" $count }}{{ $count = 16 }}{{ end -}}
{{- $made := list -}}
{{- $published := include "cidrsubnet" (list $block 1 0) -}}
{{- $nat := int ($r.nat_prefix_length | default 24) -}}
{{- $fit := int (include "cidrsubnet.pow2" (sub $nat 20)) -}}
{{- if gt (int $count) $fit -}}
{{- fail (printf "net-vpc: service_regions %s: a /20 holds %d NAT subnets of /%d, and published_services is %d" $r.region $fit $nat (int $count)) -}}
{{- end -}}
{{- range $i := until (int $count) -}}
{{- $made = append $made (dict "_type" "psc" "name" (printf "%s-nat-%d" $v.name (add $i 1)) "ip_cidr_range" (include "cidrsubnet" (list $published (sub $nat 20) $i))) -}}
{{- end -}}
{{- /* A /26 takes its place in the first /24 of the /21; a larger one its own /23. */ -}}
{{- $proxies := include "cidrsubnet" (list $block 2 2) -}}
{{- range $i, $kind := list "regional" "global" -}}
{{- $p := index ($r.proxy_only | default dict) $kind -}}
{{- if kindIs "map" $p -}}
{{- $len := int ($p.prefix_length | default 26) -}}
{{- $range := include "cidrsubnet" (list $proxies 5 $i) -}}
{{- if lt $len 26 -}}
{{- $range = include "cidrsubnet" (list (include "cidrsubnet" (list $proxies 2 (add $i 1))) (sub $len 23) 0) -}}
{{- end -}}
{{- $active := ne (toJson $p.active) "false" -}}
{{- with and $active (get $proxied (printf "%s/%t" $r.region (eq $kind "global"))) -}}
{{- fail (printf "net-vpc: service_regions %s asks for a %s proxy-only subnet, and %s is already the active one" $r.region $kind .) -}}
{{- end -}}
{{- $made = append $made (dict "_type" "proxy_only" "name" (printf "%s-proxy-%s" $v.name $kind) "global" (eq $kind "global") "active" $active "ip_cidr_range" $range) -}}
{{- end -}}
{{- end -}}
{{- $free := include "cidrsubnet" (list $block 2 3) -}}
{{- range $i, $kind := list "endpoints" "service_connection" "cloud_run" "attachments" -}}
{{- $p := index ($r.subnets | default dict) $kind -}}
{{- if kindIs "map" $p -}}
{{- $len := int ($p.prefix_length | default 24) -}}
{{- $slot := include "cidrsubnet" (list $free 3 $i) -}}
{{- $made = append $made (dict "_type" "regular" "name" (printf "%s-%s" $v.name (replace "_" "-" $kind)) "ip_cidr_range" (include "cidrsubnet" (list $slot (sub $len 24) 0))) -}}
{{- end -}}
{{- end -}}
{{- range $s := $made -}}
{{- $key := printf "%s/%s" $r.region $s.name -}}
{{- if hasKey $all $key -}}{{- fail (printf "net-vpc: subnet %s is made by service_regions: give yours another name" $key) -}}{{- end -}}
{{- range $what, $range := $typed -}}
{{- if include "cidrsubnet.overlap" (list $range $s.ip_cidr_range) -}}
{{- fail (printf "net-vpc: %s (%s) overlaps %s (%s), which service_regions makes" $what $range $key $s.ip_cidr_range) -}}
{{- end -}}
{{- end -}}
{{- $_ := set $s "region" $r.region -}}
{{- $_ := set $all $key $s -}}
{{- end -}}
{{- end -}}
{{- /* A region has one number, for its clusters and its services. */ -}}
{{- range $key, $s := $all -}}
{{- if not (kindIs "invalid" $s.region_number) -}}
{{- $n := toJson $s.region_number -}}
{{- $mine := get $regions $s.region -}}
{{- $theirs := get $numbers $n -}}
{{- if or (and $mine (ne $mine $n)) (and $theirs (ne $theirs $s.region)) -}}
{{- fail (printf "net-vpc: subnet %s has region_number %s, which service_regions gives otherwise: a region has one number" $key $n) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
netvpc.privateServices (list ROOT SUBNETS): the ranges of region_blocks must
not overlap one another, nor private_services_range any of them, a subnet's
ranges or 172.17.0.0/16.
*/}}
{{- define "netvpc.privateServices" -}}
{{- $v := (index . 0).Values -}}
{{- $rb := $v.region_blocks | default dict -}}
{{- $others := dict -}}
{{- range $k := list "nodes" "pods" "services" -}}
{{- with index $rb $k -}}
{{- $name := printf "region_blocks.%s" $k -}}
{{- $new := . -}}
{{- range $other, $range := $others -}}
{{- if include "cidrsubnet.overlap" (list $range $new) -}}{{- fail (printf "net-vpc: %s (%s) and %s (%s) overlap" $other $range $name $new) -}}{{- end -}}
{{- end -}}
{{- $_ := set $others $name $new -}}
{{- end -}}
{{- end -}}
{{- with $v.private_services_range -}}
{{- $private := . -}}
{{- if contains ":" $private -}}{{- fail "net-vpc: private_services_range must be IPv4" -}}{{- end -}}
{{- /* https://docs.cloud.google.com/vpc/docs/configure-private-services-access */ -}}
{{- $_ := set $others "172.17.0.0/16, which Google advises against" "172.17.0.0/16" -}}
{{- range $what, $range := include "netvpc.ranges" (index $ 1) | fromJson -}}
{{- $_ := set $others $what $range -}}
{{- end -}}
{{- range $other, $range := $others -}}
{{- if include "cidrsubnet.overlap" (list $range $private) -}}{{- fail (printf "net-vpc: private_services_range %s overlaps %s (%s)" $private $other $range) -}}{{- end -}}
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
{{- range $other, $base := $bases -}}
{{- if include "cidrsubnet.overlap" (list $base $b.ip_cidr_range) -}}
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
