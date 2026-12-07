{{/*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0

Shared helpers for the native charts (docs/native.md): charts the catalog
authors itself, with no open-source Terraform module to port, that render
the kinds of a High Five Labs krm-extensions controller (built on
krm-rest-runtime). The canonical copy is lib/_krm.tpl; every chart under
charts/anthropic and charts/openai carries an identical copy as
templates/_krm.tpl (hack/sync-lib.sh writes them, hack/test.sh checks
them). Names start with "krm." so they never clash with a chart's own.
They follow lib/_kcc.tpl's conventions (docs/design.md): Kubernetes names,
hfl.dev/id, names/namePrefix/labels, refusals by name.
*/}}

{{/*
krm.name: a Kubernetes object name (RFC 1123, at most 63 characters) from
a list of parts joined with "-". Characters other than lower-case letters,
digits and "-" become "-". When that changed anything, or the name would be
longer than 63 characters, the name keeps at most its first 54 characters
and ends with 8 hex characters of the sha256 of the parts as given, so two
different keys never share a name and a name never changes between renders.
  {{ include "krm.name" (list .Release.Name "member" $key) }}
*/}}
{{- define "krm.name" -}}
{{- $raw := join "-" . -}}
{{- $n := regexReplaceAll "[^a-z0-9-]+" (lower $raw) "-" -}}
{{- $n = regexReplaceAll "-+" $n "-" | trimAll "-" -}}
{{- if or (ne $n $raw) (gt (len $n) 63) -}}
{{- $n = printf "%s-%s" (trunc 54 $n | trimSuffix "-") (sha256sum $raw | trunc 8) -}}
{{- end -}}
{{- $n -}}
{{- end -}}

{{/*
krm.metadata: the metadata of one krm-extensions object.
  root        the chart's root context ($)
  name        the object's Kubernetes name
  id          the object's output id (annotation hfl.dev/id), which a
              Package's outputs read as resources.<id> (docs/design.md, "Outputs")
  adoptId     the ID of a resource that already exists, or "": the object
              reads it rather than creating one (krm.hfl.dev/adopt-id)
  annotations further annotations
The chart's labels value is added to every object (Kubernetes labels only:
the controllers send nothing from metadata to the vendor). deletion_policy
ABANDON keeps the vendor's resource when the object is deleted
(krm.hfl.dev/deletion-policy: abandon), rendered by hfl-common as the
chart-wide policy under a per-resource override and Bundt's overlay
(lib/hfl-common/README.md); reconcile_policy observe only reads
it (krm.hfl.dev/reconcile-policy: observe), for adopting resources made by
hand before handing them over (docs/native.md, "Adopting").
*/}}
{{- define "krm.metadata" -}}
name: {{ .name }}
labels:
  app.kubernetes.io/managed-by: {{ .root.Release.Service }}
  app.kubernetes.io/instance: {{ .root.Release.Name | quote }}
  app.kubernetes.io/name: {{ .root.Chart.Name }}
  app.kubernetes.io/version: {{ .root.Chart.Version | quote }}
{{- range $k, $v := (include "krm.labels" .root | fromJson) }}
  {{ $k }}: {{ $v | quote }}
{{- end }}
annotations:
  hfl.dev/id: {{ .id | quote }}
{{- with include "hfl-common.deletionPolicy.annotations" (dict "root" .root "provider" "krm" "id" .id "default" (ternary "abandon" "delete" (not (empty (include "krm.abandon" .root))))) }}
{{- . | nindent 2 }}
{{- end }}
{{- with include "krm.reconcilePolicy" .root }}
  krm.hfl.dev/reconcile-policy: {{ . }}
{{- end }}
{{- with .adoptId }}
  krm.hfl.dev/adopt-id: {{ . | quote }}
{{- end }}
{{- range $k, $v := (.annotations | default dict) }}
  {{ $k }}: {{ $v | quote }}
{{- end }}
{{- end -}}

{{/*
krm.connection: the spec lines that name the Connection an object uses:
the chart's connection value, or nothing for the namespace's "default".
  spec:
  {{- include "krm.connection" $ | nindent 2 }}
*/}}
{{- define "krm.connection" -}}
{{- with .Values.connection -}}
connectionRef:
  name: {{ . | quote }}
{{- end -}}
{{- end -}}

{{/*
krm.labels: the chart's labels value, checked, as JSON. Every key and value
must be a valid Kubernetes label; the standard app.kubernetes.io keys the
chart sets itself are refused.
*/}}
{{- define "krm.labels" -}}
{{- $chart := .Chart.Name -}}
{{- $out := dict -}}
{{- $k8sKey := "^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*/)?[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$" -}}
{{- $k8sValue := "^([A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?)?$" -}}
{{- $standard := list "app.kubernetes.io/managed-by" "app.kubernetes.io/instance" "app.kubernetes.io/name" "app.kubernetes.io/version" -}}
{{- range $k, $raw := (.Values.labels | default dict) -}}
{{- $v := toString $raw -}}
{{- if kindIs "invalid" $raw }}{{ $v = "" }}{{ end -}}
{{- if has $k $standard -}}
{{- fail (printf "%s: labels %s: the chart sets this label itself" $chart $k) -}}
{{- end -}}
{{- if not (and (regexMatch $k8sKey $k) (regexMatch $k8sValue $v) (le (len (splitList "/" $k | first)) 253)) -}}
{{- fail (printf "%s: labels %s=%q is not a valid Kubernetes label (labels stay in Kubernetes)" $chart $k $v) -}}
{{- end -}}
{{- $_ := set $out $k $v -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{/*
krm.abandon: "true" when the chart's deletion_policy is ABANDON, else "".
DELETE is the controllers' default: deleting the object deletes the
vendor's resource (a protected kind's only with an explicit delete
policy). PREVENT has no controller equivalent and is refused.
*/}}
{{- define "krm.abandon" -}}
{{- $p := upper (toString (.Values.deletion_policy | default "DELETE")) -}}
{{- if eq $p "PREVENT" -}}
{{- fail (printf "%s: deletion_policy PREVENT has no controller equivalent; use ABANDON or a Bundt policy (docs/design.md, \"Deletion\")" .Chart.Name) -}}
{{- end -}}
{{- if eq $p "ABANDON" -}}true{{- end -}}
{{- end -}}

{{/*
krm.reconcilePolicy: the chart's reconcile_policy, "observe" or "" (manage,
the default).
*/}}
{{- define "krm.reconcilePolicy" -}}
{{- $p := toString (.Values.reconcile_policy | default "manage") -}}
{{- if eq $p "observe" -}}observe{{- end -}}
{{- end -}}

{{/*
krm.ref: a fieldRefs entry naming another object this chart renders: the
spec field it fills, the kind and the object's Kubernetes name. fieldPath
defaults to status.id (the vendor's ID, once that object is Ready).
  fieldRefs:
  {{- include "krm.ref" (list "workspaceId" "Workspace" $wsName) | nindent 4 }}
*/}}
{{- define "krm.ref" -}}
{{- $field := index . 0 -}}{{- $kind := index . 1 -}}{{- $name := index . 2 -}}
{{ $field }}:
  kind: {{ $kind }}
  name: {{ $name }}
{{- end -}}

{{/*
krm.names: stop the render when the chart's names value sets a key the
chart does not have. Every chart lists its names once, in the template of
its core resource.
  {{ include "krm.names" (list $ (list "workspace")) }}
*/}}
{{- define "krm.names" -}}
{{- $root := index . 0 -}}{{- $known := index . 1 -}}
{{- range $k, $_ := ($root.Values.names | default dict) -}}
{{- if not (has $k $known) -}}
{{- fail (printf "%s: names.%s is not a name this chart gives; it takes names.%s" $root.Chart.Name $k (join ", names." $known)) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
krm.resourceName: the vendor-side name of one resource the chart names
(docs/design.md, "Names, labels and tags").
  - names.<key> set: that name, in full: no namePrefix is added. Bundt
    supplies these from a team's naming convention. Its length is checked.
  - otherwise the derived name with the optional namePrefix in front
    (krm.cloudName).
  {{ include "krm.resourceName" (list $ "workspace" "workspace" $derived 40) }}
*/}}
{{- define "krm.resourceName" -}}
{{- $root := index . 0 -}}{{- $key := index . 1 -}}{{- $what := index . 2 -}}{{- $derived := index . 3 -}}{{- $max := index . 4 -}}
{{- $set := index ($root.Values.names | default dict) $key -}}
{{- if $set -}}
{{- if not (kindIs "string" $set) -}}
{{- fail (printf "%s: names.%s must be a string" $root.Chart.Name $key) -}}
{{- end -}}
{{- if and (gt (int $max) 0) (gt (len $set) (int $max)) -}}
{{- fail (printf "%s: names.%s %q is %d characters, more than the %d allowed for a %s name" $root.Chart.Name $key $set (len $set) (int $max) $what) -}}
{{- end -}}
{{- $set -}}
{{- else -}}
{{- include "krm.cloudName" (list $root $what $derived $max) -}}
{{- end -}}
{{- end -}}

{{/*
krm.namePrefix: the optional uniqueness prefix, "<namePrefix>-", or "" when
the chart's namePrefix value is empty (the default: nothing changes).
*/}}
{{- define "krm.namePrefix" -}}
{{- $p := .Values.namePrefix | default "" -}}
{{- if $p -}}
{{- if not (kindIs "string" $p) -}}
{{- fail (printf "%s: namePrefix must be a string" .Chart.Name) -}}
{{- end -}}
{{- if not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" $p) -}}
{{- fail (printf "%s: namePrefix %q must be a DNS label: lower-case letters, digits and hyphens, not starting or ending with a hyphen (an Instance's name is one)" .Chart.Name $p) -}}
{{- end -}}
{{- printf "%s-" $p -}}
{{- end -}}
{{- end -}}

{{/*
krm.cloudName: a name this chart gives a vendor resource, with the
namePrefix on it and its length checked (max 0: the vendor publishes no
limit, and none is checked).
  {{ include "krm.cloudName" (list $ "service account" $key 255) }}
*/}}
{{- define "krm.cloudName" -}}
{{- $root := index . 0 -}}{{- $what := index . 1 -}}{{- $name := index . 2 -}}{{- $max := index . 3 -}}
{{- $pre := include "krm.namePrefix" $root -}}
{{- $full := printf "%s%s" $pre $name -}}
{{- if and (gt (int $max) 0) (gt (len $full) (int $max)) -}}
{{- if $pre -}}
{{- fail (printf "%s: %s name %q is %d characters, more than the %d allowed; namePrefix %q is %d of them (with its hyphen): shorten the namePrefix or the name" $root.Chart.Name $what $full (len $full) (int $max) $root.Values.namePrefix (len $pre)) -}}
{{- else -}}
{{- fail (printf "%s: %s name %q is %d characters, more than the %d allowed" $root.Chart.Name $what $full (len $full) (int $max)) -}}
{{- end -}}
{{- end -}}
{{- $full -}}
{{- end -}}
