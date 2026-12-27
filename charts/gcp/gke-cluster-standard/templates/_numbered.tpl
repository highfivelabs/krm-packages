{{- /*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0
Numbered clusters and their pod ranges: cluster <name>-3 uses range pods-3.
Canonical copy: lib/_numbered.tpl; hack/sync-lib.sh puts it into the charts
that use it.

numbered.number (root): the chart's cluster_number, 1 to 99, or "" when unset.
*/ -}}
{{- define "numbered.number" -}}
{{- $n := .Values.cluster_number -}}
{{- if not (kindIs "invalid" $n) -}}
{{- if not (regexMatch `^[1-9][0-9]?$` (toJson $n)) -}}
{{- fail (printf "%s: cluster_number is %s: it is a whole number from 1 to 99" .Chart.Name (toJson $n)) -}}
{{- end -}}
{{- toJson $n -}}
{{- end -}}
{{- end -}}

{{/*
numbered.name (dict "base" "number" "region" "max"): <base>[-<region>]-<number>,
at most max characters. The region (a short code, or "") and the number stay
whole. A base too long for them with a two-digit number is cut and ends in 8
characters of its SHA-256, so every number of one base shares it and two long
bases that start alike stay apart.
*/}}
{{- define "numbered.name" -}}
{{- $base := .base -}}
{{- $tail := ternary (printf "-%s" .region) "" (ne .region "") -}}
{{- $room := int (sub .max (add 3 (len $tail))) -}}
{{- if gt (len $base) $room -}}
{{- $keep := regexReplaceAll "-+$" (trunc (int (sub $room 9)) $base) "" -}}
{{- $base = printf "%s-%s" $keep (trunc 8 (sha256sum $base)) -}}
{{- end -}}
{{- printf "%s%s-%s" $base $tail .number -}}
{{- end -}}

{{/*
numbered.clusterName (dict "root" "location"): names.cluster in full, else
with cluster_number the numbered name, else name with the namePrefix, as
before. A numbered name is at most 36 characters: the firewall rules made from
a cluster's name keep that many.
*/}}
{{- define "numbered.clusterName" -}}
{{- $root := .root -}}{{- $v := $root.Values -}}
{{- $number := include "numbered.number" $root -}}
{{- if and $v.name_with_region (not $number) -}}
{{- fail (printf "%s: name_with_region needs cluster_number" $root.Chart.Name) -}}
{{- end -}}
{{- if or (not $number) (($v.names | default dict).cluster) -}}
{{- include "kcc.resourceName" (list $root "cluster" "cluster" $v.name 40 "letter") -}}
{{- else -}}
{{- $region := "" -}}
{{- if $v.name_with_region -}}
{{- $region = include "hfl-common.regionShort" (dict "root" $root "region" (regexReplaceAll "-[a-z]$" (toString .location) "") "provider" "gcp") -}}
{{- end -}}
{{- $base := printf "%s%s" (include "kcc.namePrefix" $root) $v.name -}}
{{- if not (regexMatch `^[a-z]([-a-z0-9]*[a-z0-9])?$` $base) -}}
{{- fail (printf "%s: cluster name %q must start with a lower-case letter, hold lower-case letters, digits and hyphens, and not end in a hyphen" $root.Chart.Name $base) -}}
{{- end -}}
{{- include "numbered.name" (dict "base" $base "number" $number "region" $region "max" 36) -}}
{{- end -}}
{{- end -}}

{{/*
numbered.podRange (dict "root" "given" "field"): the cluster's own pod range:
pods-<cluster_number>, else the name given in the value called field.
*/}}
{{- define "numbered.podRange" -}}
{{- $number := include "numbered.number" .root -}}
{{- if not $number -}}
{{- .given | default "" -}}
{{- else -}}
{{- $own := printf "pods-%s" $number -}}
{{- if and .given (ne .given $own) -}}
{{- fail (printf "%s: cluster_number %s uses the pod range %s, but %s is %q: leave it unset" .root.Chart.Name $number $own .field .given) -}}
{{- end -}}
{{- $own -}}
{{- end -}}
{{- end -}}

{{/* numbered.unique (dict "root" "names"): refuses a pod range listed twice. */}}
{{- define "numbered.unique" -}}
{{- $seen := dict -}}
{{- $chart := .root.Chart.Name -}}
{{- range .names -}}
{{- if . -}}
{{- if hasKey $seen . -}}{{- fail (printf "%s: the pod range %s is listed twice" $chart .) -}}{{- end -}}
{{- $_ := set $seen . true -}}
{{- end -}}
{{- end -}}
{{- end -}}
