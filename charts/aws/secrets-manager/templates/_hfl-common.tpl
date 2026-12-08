{{/*
Copyright 2026 High Five Labs
SPDX-License-Identifier: Apache-2.0

hfl-common: the helpers every chart shares, whatever its provider (BND-52).
The canonical copy is lib/hfl-common/templates/_hfl-common.tpl;
hack/sync-lib.sh copies it into every catalog chart (templates/_hfl-common.tpl)
and into gtfo/internal/gtfo, which writes it into every composed
chart. Edit it here, then run hack/sync-lib.sh.

Deletion policy (lib/hfl-common/README.md, "Deletion policy")
=============================================================

One abstract setting decides what deleting an object does to its cloud
resource: "abandon" keeps the resource, "delete" deletes it. The first of
these that is set wins:

  1. Bundt's overlay: global.bundt.deletionPolicy: abandon. Bundt's planner
     sets it at render time, in its own values layer and never in the
     user's values, to abandon every object of a chart during a cutover;
     removing it restores the user's choice. global reaches subcharts too.
     It takes only abandon: the overlay can never force a delete.
  2. The per-resource override: deletionPolicies.<id>, keyed by the
     object's stable key in the chart (its hfl.dev/id).
  3. The chart-wide default: the "default" argument when the caller
     passes one (a catalog chart resolves its deletion_policy value into
     it), else the chart's deletionPolicy value.
  4. The kind default: abandon for a stateful kind (hfl-common.statefulKinds:
     databases, buckets, KMS keys, disks, ...), delete for every other.

An object the chart itself always keeps ("keep" below: a child resource
that cannot be deleted apart from its parent, or a setting) abandons
whatever the values say, and deletionPolicies.<id>: delete for it stops
the render instead of being ignored.

An unknown value stops the render: guessing either way can lose a resource
or leave one behind (krm-rest-runtime's rule for its own annotation).
*/}}

{{/*
hfl-common.deletionPolicy: the deletion policy of one object, "abandon" or
"delete" (precedence above).
  root        the chart's root context ($)
  id          the object's stable key in the chart (its hfl.dev/id)
  apiVersion  the object's apiVersion and
  kind        its kind, for the kind default
  default     the chart-wide policy for this object, "abandon" or "delete"
              (any case); "" or null for none. When the key is absent, the
              chart's deletionPolicy value is the chart-wide policy.
  keep        true when the chart always keeps this object (a child the
              provider cannot delete apart from its parent, or a setting):
              it abandons, and an override to delete is refused.
*/}}
{{- define "hfl-common.deletionPolicy" -}}
{{- $root := .root -}}
{{- $chart := $root.Chart.Name -}}
{{- $values := $root.Values -}}
{{- $global := $values.global | default dict -}}
{{- if not (kindIs "map" $global) -}}
{{- fail (printf "%s: global must be a map" $chart) -}}
{{- end -}}
{{- $bundt := get $global "bundt" | default dict -}}
{{- if not (kindIs "map" $bundt) -}}
{{- fail (printf "%s: global.bundt must be a map" $chart) -}}
{{- end -}}
{{- $overlay := get $bundt "deletionPolicy" -}}
{{- $overlay = ternary "" (lower (toString $overlay)) (kindIs "invalid" $overlay) -}}
{{- if not (has $overlay (list "" "abandon")) -}}
{{- fail (printf "%s: global.bundt.deletionPolicy is %q: Bundt's overlay can only be abandon (or unset)" $chart $overlay) -}}
{{- end -}}
{{- $overrides := $values.deletionPolicies | default dict -}}
{{- if not (kindIs "map" $overrides) -}}
{{- fail (printf "%s: deletionPolicies must be a map of resource key to abandon or delete" $chart) -}}
{{- end -}}
{{- $p := "" -}}
{{- $from := "" -}}
{{- $own := get $overrides (toString .id) -}}
{{- if and (not (kindIs "invalid" $own)) (ne (toString $own) "") -}}
{{- $p = $own -}}{{- $from = printf "deletionPolicies.%s" (toString .id) -}}
{{- else if hasKey . "default" -}}
{{- if and (not (kindIs "invalid" .default)) (ne (toString .default) "") -}}
{{- $p = .default -}}{{- $from = "the chart's deletion policy" -}}
{{- end -}}
{{- else if and (not (kindIs "invalid" $values.deletionPolicy)) (ne (toString $values.deletionPolicy) "") -}}
{{- $p = $values.deletionPolicy -}}{{- $from = "deletionPolicy" -}}
{{- end -}}
{{- $p = lower (toString $p) -}}
{{- if and $from (not (has $p (list "abandon" "delete"))) -}}
{{- fail (printf "%s: %s is %q: want abandon or delete" $chart $from $p) -}}
{{- end -}}
{{- $keep := and (hasKey . "keep") (not (empty .keep)) (ne (lower (toString .keep)) "false") -}}
{{- if and $keep (eq (lower (toString $own)) "delete") -}}
{{- fail (printf "%s: deletionPolicies.%s is delete, but the chart always keeps this object (it cannot be deleted apart from its parent): remove the entry" $chart (toString .id)) -}}
{{- end -}}
{{- if or $keep (eq $overlay "abandon") -}}
abandon
{{- else if $p -}}
{{- $p -}}
{{- else -}}
{{- $group := "" -}}
{{- $av := toString (.apiVersion | default "") -}}
{{- if contains "/" $av -}}{{- $group = first (splitList "/" $av) -}}{{- end -}}
{{- if has (printf "%s/%s" $group (toString (.kind | default ""))) (include "hfl-common.statefulKinds" . | fromJsonArray) -}}
abandon
{{- else -}}
delete
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
hfl-common.statefulKinds: the kinds that hold data, as a JSON list of
"<group>/<Kind>": their objects abandon unless an override or a chart-wide
policy says otherwise. Until the Registry tags kinds as stateful (BND-53),
this list is the source; gtfo's Classify (statefulKinds in
gtfo/internal/gtfo/compose.go) must list the same Config Connector
kinds (TestStatefulKindsMatchHelper).
*/}}
{{- define "hfl-common.statefulKinds" -}}
{{- list
  "alloydb.cnrm.cloud.google.com/AlloyDBCluster"
  "alloydb.cnrm.cloud.google.com/AlloyDBInstance"
  "artifactregistry.cnrm.cloud.google.com/ArtifactRegistryRepository"
  "bigquery.cnrm.cloud.google.com/BigQueryDataset"
  "bigquery.cnrm.cloud.google.com/BigQueryTable"
  "bigtable.cnrm.cloud.google.com/BigtableInstance"
  "bigtable.cnrm.cloud.google.com/BigtableTable"
  "compute.cnrm.cloud.google.com/ComputeDisk"
  "compute.cnrm.cloud.google.com/ComputeSnapshot"
  "filestore.cnrm.cloud.google.com/FilestoreInstance"
  "firestore.cnrm.cloud.google.com/FirestoreDatabase"
  "kms.cnrm.cloud.google.com/KMSCryptoKey"
  "kms.cnrm.cloud.google.com/KMSKeyRing"
  "logging.cnrm.cloud.google.com/LoggingLogBucket"
  "redis.cnrm.cloud.google.com/RedisInstance"
  "secretmanager.cnrm.cloud.google.com/SecretManagerSecret"
  "spanner.cnrm.cloud.google.com/SpannerDatabase"
  "spanner.cnrm.cloud.google.com/SpannerInstance"
  "sql.cnrm.cloud.google.com/SQLDatabase"
  "sql.cnrm.cloud.google.com/SQLInstance"
  "storage.cnrm.cloud.google.com/StorageBucket"
  "dynamodb.services.k8s.aws/Table"
  "ec2.aws.hfl.dev/Volume"
  "ecr.services.k8s.aws/Repository"
  "efs.services.k8s.aws/FileSystem"
  "elasticache.services.k8s.aws/CacheCluster"
  "elasticache.services.k8s.aws/ReplicationGroup"
  "elasticache.services.k8s.aws/ServerlessCache"
  "kms.services.k8s.aws/Key"
  "opensearchservice.services.k8s.aws/Domain"
  "rds.services.k8s.aws/DBCluster"
  "rds.services.k8s.aws/DBInstance"
  "s3.services.k8s.aws/Bucket"
  "secretsmanager.services.k8s.aws/Secret"
  "cache.azure.com/Redis"
  "compute.azure.com/Disk"
  "compute.azure.com/Snapshot"
  "containerregistry.azure.com/Registry"
  "dbformysql.azure.com/FlexibleServer"
  "dbformysql.azure.com/FlexibleServersDatabase"
  "dbforpostgresql.azure.com/FlexibleServer"
  "dbforpostgresql.azure.com/FlexibleServersDatabase"
  "documentdb.azure.com/DatabaseAccount"
  "documentdb.azure.com/MongodbDatabase"
  "documentdb.azure.com/SqlDatabase"
  "keyvault.azure.com/Vault"
  "keyvault.azure.com/VaultKey"
  "sql.azure.com/Server"
  "sql.azure.com/ServersDatabase"
  "storage.azure.com/StorageAccount"
  "storage.azure.com/StorageAccountsBlobServicesContainer"
  "storage.azure.com/StorageAccountsFileServicesShare"
| toJson -}}
{{- end -}}

{{/*
hfl-common.deletionPolicy.annotationMap: the annotations that give one
object its deletion policy on its provider, as a JSON object ({} when the
provider's default already deletes). Arguments: hfl-common.deletionPolicy's,
plus
  provider    kcc (Config Connector, config-connector-extensions), ack (ACK,
              ack-extensions), aso (Azure Service Operator, aso-extensions)
              or krm (krm-rest-runtime: the *-krm-extensions)

"delete" renders nothing: it is each provider's default, and on the
krm-rest-runtime an explicit delete would also lift a protected kind's
deletion protection. Each provider's keep annotation, checked against its
documentation:

  kcc  cnrm.cloud.google.com/deletion-policy: abandon
       https://cloud.google.com/config-connector/docs/how-to/managing-deleting-resources
       ("Keeping resources after deletion"; the default deletes)
  ack  services.k8s.aws/deletion-policy: retain
       https://aws-controllers-k8s.github.io/community/docs/user-docs/deletion-policy/
       (values delete, the default, and retain; the per-object annotation
       wins over the namespace's {service}.services.k8s.aws/deletion-policy
       and the controller's --deletion-policy)
  aso  serviceoperator.azure.com/reconcile-policy: detach-on-delete
       https://azure.github.io/azure-service-operator/guide/annotations/
       (manage, the default, skip, detach-on-delete: "modifications are
       pushed to the backing Azure resource, but if the resource is deleted
       in Kubernetes, it is not deleted in Azure"). ASO folds what the
       operator may do and what deleting does into this one annotation, so
       an object that needs skip must not also take this helper's.
  krm  krm.hfl.dev/deletion-policy: abandon
       krm-rest-runtime reconciler/reconciler.go (AnnDeletionPolicy,
       DeletionPolicyAbandon; v0.23.0)
*/}}
{{- define "hfl-common.deletionPolicy.annotationMap" -}}
{{- $keep := dict
  "kcc" (list "cnrm.cloud.google.com/deletion-policy" "abandon")
  "ack" (list "services.k8s.aws/deletion-policy" "retain")
  "aso" (list "serviceoperator.azure.com/reconcile-policy" "detach-on-delete")
  "krm" (list "krm.hfl.dev/deletion-policy" "abandon") -}}
{{- $a := get $keep (toString .provider) -}}
{{- if not $a -}}
{{- fail (printf "%s: hfl-common: provider %q: want kcc, ack, aso or krm" .root.Chart.Name (toString .provider)) -}}
{{- end -}}
{{- if eq (include "hfl-common.deletionPolicy" .) "abandon" -}}
{{- dict (index $a 0) (index $a 1) | toJson -}}
{{- else -}}
{}
{{- end -}}
{{- end -}}

{{/*
hfl-common.deletionPolicy.annotations: the same annotations as YAML lines
("key: value"), or "" when there are none, for a metadata.annotations
block:
  annotations:
    hfl.dev/id: {{ .id | quote }}
  {{- with include "hfl-common.deletionPolicy.annotations" (dict "root" $ "provider" "kcc" "id" "bucket" "apiVersion" "storage.cnrm.cloud.google.com/v1beta1" "kind" "StorageBucket") }}
    {{- . | nindent 2 }}
  {{- end }}
*/}}
{{- define "hfl-common.deletionPolicy.annotations" -}}
{{- $m := include "hfl-common.deletionPolicy.annotationMap" . | fromJson -}}
{{- range $i, $k := keys $m | sortAlpha -}}
{{- if $i }}{{ "\n" }}{{ end -}}
{{ $k }}: {{ get $m $k }}
{{- end -}}
{{- end -}}

{{/*
Placement (lib/hfl-common/README.md, "Placement")
=================================================

The standard placement block every composed chart exposes as top-level
values, with the same names and shape in every chart: projectId, region,
network, subnetwork, codeName, environment, labels. Its one definition is
lib/hfl-common/placement.schema.json (names, order, types, descriptions,
checks): gtfo compose writes the block into every chart's values.yaml and
values.schema.json from it. An empty string means the chart does not use
the value.
*/}}

{{/*
hfl-common.placement.names: the placement values' names, as a JSON list,
in the schema fragment's order (hack/test-lib.sh checks they match).
*/}}
{{- define "hfl-common.placement.names" -}}
{{- list "projectId" "region" "network" "subnetwork" "codeName" "environment" "labels" | toJson -}}
{{- end -}}

{{/*
hfl-common.placement: the chart's placement block as a JSON object. The
argument is the chart's root context ($). A value the chart's values lack,
a string value that is not a string, or labels that are not a map of
strings stops the render: the schema fragment says the same, but a chart
without it still fails here instead of rendering a wrong name.
*/}}
{{- define "hfl-common.placement" -}}
{{- $chart := .Chart.Name -}}
{{- $out := dict -}}
{{- range $n := include "hfl-common.placement.names" . | fromJsonArray -}}
{{- if not (hasKey $.Values $n) -}}
{{- fail (printf "%s: values have no %s: a chart exposes the whole placement block (hfl-common's placement.schema.json)" $chart $n) -}}
{{- end -}}
{{- $v := get $.Values $n -}}
{{- if eq $n "labels" -}}
{{- $v = $v | default dict -}}
{{- if not (kindIs "map" $v) -}}
{{- fail (printf "%s: labels must be a map of label key to value" $chart) -}}
{{- end -}}
{{- range $k, $lv := $v -}}
{{- if not (kindIs "string" $lv) -}}
{{- fail (printf "%s: labels.%s must be a string" $chart $k) -}}
{{- end -}}
{{- end -}}
{{- else -}}
{{- $v = $v | default "" -}}
{{- if not (kindIs "string" $v) -}}
{{- fail (printf "%s: %s must be a string" $chart $n) -}}
{{- end -}}
{{- end -}}
{{- $_ := set $out $n $v -}}
{{- end -}}
{{- $out | toJson -}}
{{- end -}}

{{/*
hfl-common.placement.require: one placement value, which must not be
empty: "" in the block means the chart does not use the value, so a
template that needs it stops the render instead of making a name like
"-gke".
  root  the chart's root context ($)
  name  the value: projectId, region, network, subnetwork, codeName or
        environment
  for   what needs it, for the message (an object's hfl.dev/id)
*/}}
{{- define "hfl-common.placement.require" -}}
{{- $p := include "hfl-common.placement" .root | fromJson -}}
{{- $n := toString .name -}}
{{- if or (not (hasKey $p $n)) (eq $n "labels") -}}
{{- fail (printf "%s: hfl-common.placement.require: %q is not a placement string value" .root.Chart.Name $n) -}}
{{- end -}}
{{- $v := get $p $n -}}
{{- if eq $v "" -}}
{{- fail (printf "%s: %s is empty, but %s needs it" .root.Chart.Name $n (toString .for)) -}}
{{- end -}}
{{- $v -}}
{{- end -}}
