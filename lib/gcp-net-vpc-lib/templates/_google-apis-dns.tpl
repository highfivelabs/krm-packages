{{- /*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0
Not fabric's: the private zones that send Google's API names to the private or
restricted addresses (google_apis).
*/ -}}
{{- define "netvpc.googleApiZones" -}}
{{- $v := .Values }}
{{- with $v.google_apis }}
{{- $target := . }}
{{- $apis := include "netvpc.googleApis" $ | fromJson }}
{{- $routes := $v.create_googleapis_routes | default dict }}
{{- /* AAAA records only for a name whose IPv6 route is on. */ -}}
{{- $records := dict }}
{{- $zones := dict }}
{{- range $name := list "private" "restricted" }}
{{- $api := get $apis $name }}
{{- $_ := set $records (printf "A %s.googleapis.com." $name) $api.ipv4 }}
{{- if get $routes (printf "%s-6" $name) }}{{ $_ := set $records (printf "AAAA %s.googleapis.com." $name) (list $api.ipv6) }}{{ end }}
{{- end }}
{{- $_ := set $records "CNAME *.googleapis.com." (list (printf "%s.googleapis.com." $target)) }}
{{- $_ := set $zones "googleapis.com" $records }}
{{- $api := get $apis $target }}
{{- /* A zone's name is its domain with hyphens, so two domains can't share one. */}}
{{- $slugs := dict "googleapis-com" "googleapis.com" "rep-googleapis-com" "rep.googleapis.com" }}
{{- range $domain := concat (list "gcr.io" "pkg.dev") ($v.google_apis_domains | default list) }}
{{- if or (has $domain (list "googleapis.com" "rep.googleapis.com")) (hasKey $zones $domain) }}
{{- fail (printf "net-vpc: google_apis_domains: %s already has a zone" $domain) }}
{{- end }}
{{- with get $slugs (replace "." "-" $domain) }}
{{- fail (printf "net-vpc: google_apis_domains: %s and %s would give their zones one name" . $domain) }}
{{- end }}
{{- $_ := set $slugs (replace "." "-" $domain) $domain }}
{{- $records := dict (printf "A %s." $domain) $api.ipv4 (printf "CNAME *.%s." $domain) (list (printf "%s." $domain)) }}
{{- if get $routes (printf "%s-6" $target) }}{{ $_ := set $records (printf "AAAA %s." $domain) (list $api.ipv6) }}{{ end }}
{{- $_ := set $zones $domain $records }}
{{- end }}
{{- /* rep.googleapis.com is not served by these addresses: forwarded to
Google Public DNS, so the wildcard above does not catch it. */ -}}
{{- if $v.google_apis_public_rep }}{{ $_ := set $zones "rep.googleapis.com" (dict) }}{{ end }}
{{- range $domain, $records := $zones }}
{{- $zone := include "kcc.name" (list (include "kcc.release" $) "dns" $domain) }}
---
apiVersion: dns.cnrm.cloud.google.com/v1beta1
kind: DNSManagedZone
metadata:
  {{- include "kcc.metadata" (dict "root" $ "name" $zone "id" (printf "dns_zone:%s" $domain) "project" $v.project_id "abandon" (include "kcc.abandon" $)) | nindent 2 }}
spec:
  {{- /* From the network's name, namePrefix and names.network included. A zone
  name holds 63 characters: a longer one ends the network's part in its hash. */}}
  {{- $network := include "netvpc.networkName" $ }}
  {{- $suffix := replace "." "-" $domain }}
  {{- $id := printf "%s-%s" $network $suffix }}
  {{- if gt (len $id) 63 }}
  {{- if gt (len $suffix) 52 }}
  {{- fail (printf "net-vpc: google_apis_domains: %s is too long for a zone name (%d characters, at most 52)" $domain (len $suffix)) }}
  {{- end }}
  {{- $id = printf "%s-%s-%s" (trunc (sub 53 (len $suffix) | int) $network | trimSuffix "-") (sha256sum $network | trunc 8) $suffix }}
  {{- end }}
  resourceID: {{ $id }}
  dnsName: {{ printf "%s." $domain | quote }}
  description: {{ printf "Google APIs: %s" $domain | quote }}
  visibility: private
  privateVisibilityConfig:
    networks:
      - networkRef:
          {{- include "netvpc.networkRef" $ | nindent 10 }}
  {{- if eq $domain "rep.googleapis.com" }}
  forwardingConfig:
    targetNameServers:
      - ipv4Address: "8.8.4.4"
      - ipv4Address: "8.8.8.8"
  {{- end }}
{{- range $key, $data := $records }}
{{- $parts := splitList " " $key }}
---
apiVersion: dns.cnrm.cloud.google.com/v1beta1
kind: DNSRecordSet
metadata:
  {{- include "kcc.metadata" (dict "root" $ "name" (include "kcc.name" (list (include "kcc.release" $) "rs" $key)) "id" (printf "dns_record:%s" $key) "project" $v.project_id "abandon" (include "kcc.abandon" $)) | nindent 2 }}
spec:
  name: {{ index $parts 1 | quote }}
  type: {{ index $parts 0 }}
  ttl: 300
  managedZoneRef:
    name: {{ $zone }}
  rrdatas:
    {{- range $data }}
    - {{ . | quote }}
    {{- end }}
{{- end }}
{{- end }}
{{- end }}
{{- end -}}
