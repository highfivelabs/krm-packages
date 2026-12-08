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

{{- /* BEGIN generated by tools/regions from lib/hfl-common/regions.yaml: run bin/catalogtool regions */ -}}
{{/*
hfl-common.regionCodes: every region's short code, as a JSON object of
provider (gcp, aws, azure) to region to code. Generated: edit
lib/hfl-common/regions.yaml and run bin/catalogtool regions.
*/}}
{{- define "hfl-common.regionCodes" -}}
{{- dict
  "aws" (dict
    "af-south-1" "afs1"
    "ap-east-1" "ape1"
    "ap-east-2" "ape2"
    "ap-northeast-1" "apne1"
    "ap-northeast-2" "apne2"
    "ap-northeast-3" "apne3"
    "ap-south-1" "aps1"
    "ap-south-2" "aps2"
    "ap-southeast-1" "apse1"
    "ap-southeast-2" "apse2"
    "ap-southeast-3" "apse3"
    "ap-southeast-4" "apse4"
    "ap-southeast-5" "apse5"
    "ap-southeast-6" "apse6"
    "ap-southeast-7" "apse7"
    "ca-central-1" "cac1"
    "ca-west-1" "caw1"
    "eu-central-1" "euc1"
    "eu-central-2" "euc2"
    "eu-north-1" "eun1"
    "eu-south-1" "eus1"
    "eu-south-2" "eus2"
    "eu-west-1" "euw1"
    "eu-west-2" "euw2"
    "eu-west-3" "euw3"
    "eusc-de-east-1" "eusdee1"
    "il-central-1" "ilc1"
    "me-central-1" "mec1"
    "me-south-1" "mes1"
    "mx-central-1" "mxc1"
    "sa-east-1" "sae1"
    "us-east-1" "use1"
    "us-east-2" "use2"
    "us-gov-east-1" "usge1"
    "us-gov-west-1" "usgw1"
    "us-west-1" "usw1"
    "us-west-2" "usw2"
  )
  "azure" (dict
    "australiacentral" "auc"
    "australiacentral2" "auc2"
    "australiaeast" "aue"
    "australiasoutheast" "ause"
    "austriaeast" "ate"
    "belgiumcentral" "bec"
    "brazilsouth" "brs"
    "brazilsoutheast" "brse"
    "canadacentral" "cac"
    "canadaeast" "cae"
    "centralindia" "inc"
    "centralus" "cus"
    "centraluseuap" "cuseuap"
    "chilecentral" "clc"
    "denmarkeast" "dke"
    "eastasia" "ea"
    "eastus" "eus"
    "eastus2" "eus2"
    "eastus2euap" "eus2euap"
    "eastusstg" "eusstg"
    "francecentral" "frc"
    "francesouth" "frs"
    "germanynorth" "den"
    "germanywestcentral" "dewc"
    "indiasouthcentral" "insc"
    "indonesiacentral" "idc"
    "israelcentral" "ilc"
    "italynorth" "itn"
    "japaneast" "jpe"
    "japanwest" "jpw"
    "jioindiacentral" "jinc"
    "jioindiawest" "jinw"
    "koreacentral" "krc"
    "koreasouth" "krs"
    "malaysiawest" "myw"
    "mexicocentral" "mxc"
    "newzealandnorth" "nzn"
    "northcentralus" "ncus"
    "northeurope" "neu"
    "norwayeast" "noe"
    "norwaywest" "now"
    "polandcentral" "plc"
    "qatarcentral" "qac"
    "southafricanorth" "zan"
    "southafricawest" "zaw"
    "southcentralus" "scus"
    "southcentralusstg" "scusstg"
    "southeastasia" "sea"
    "southeastasia3" "sea3"
    "southindia" "ins"
    "spaincentral" "esc"
    "swedencentral" "sec"
    "switzerlandnorth" "chn"
    "switzerlandwest" "chw"
    "taiwannorth" "twn"
    "uaecentral" "aec"
    "uaenorth" "aen"
    "uksouth" "uks"
    "ukwest" "ukw"
    "westcentralus" "wcus"
    "westeurope" "weu"
    "westindia" "inw"
    "westus" "wus"
    "westus2" "wus2"
    "westus3" "wus3"
  )
  "gcp" (dict
    "africa-south1" "afs1"
    "asia-east1" "ase1"
    "asia-east2" "ase2"
    "asia-northeast1" "asne1"
    "asia-northeast2" "asne2"
    "asia-northeast3" "asne3"
    "asia-south1" "ass1"
    "asia-south2" "ass2"
    "asia-southeast1" "asse1"
    "asia-southeast2" "asse2"
    "asia-southeast3" "asse3"
    "australia-southeast1" "ause1"
    "australia-southeast2" "ause2"
    "europe-central2" "euc2"
    "europe-north1" "eun1"
    "europe-north2" "eun2"
    "europe-southwest1" "eusw1"
    "europe-west1" "euw1"
    "europe-west10" "euw10"
    "europe-west12" "euw12"
    "europe-west2" "euw2"
    "europe-west3" "euw3"
    "europe-west4" "euw4"
    "europe-west6" "euw6"
    "europe-west8" "euw8"
    "europe-west9" "euw9"
    "me-central1" "mec1"
    "me-central2" "mec2"
    "me-west1" "mew1"
    "northamerica-northeast1" "nane1"
    "northamerica-northeast2" "nane2"
    "northamerica-south1" "nas1"
    "southamerica-east1" "sae1"
    "southamerica-west1" "saw1"
    "us-central1" "usc1"
    "us-east1" "use1"
    "us-east4" "use4"
    "us-east5" "use5"
    "us-south1" "uss1"
    "us-west1" "usw1"
    "us-west2" "usw2"
    "us-west3" "usw3"
    "us-west4" "usw4"
  )
| toJson -}}
{{- end -}}
{{- /* END generated by tools/regions */ -}}

{{/*
Names (lib/hfl-common/README.md, "Names")
=========================================

A name the chart makes is {codeName}-{component} (heron-gke): the stack's
code name first, so two instances in one project never collide. Two
things change it, and it is never truncated:

  - The region's short code goes in ({codeName}-{region}-{component},
    heron-use4-gke) only where the name would otherwise collide: the kind's
    name is unique across a wider scope than the region (a project, or the
    world: service accounts, Cloud SQL instances, buckets, Pub/Sub topics)
    and the stack places this chart in more than one region (Bundt sets
    global.bundt.multiRegion). It stays out where the kind is unique per
    region already (subnets, regional GKE clusters), or where it would push
    the name past the kind's limit; then the verify suite's collision test
    is the backstop.
  - A name longer than the kind's limit keeps its start and ends in a hash
    of the whole name (heron-checkout-asse-1a2b3c4d), so it fits and two
    long names stay apart.

names.<id> replaces the whole name for one object (an organization's own
naming): it is used as it is, and one longer than the kind allows stops the
render.
*/}}

{{/*
hfl-common.nameRules: the length limit and uniqueness scope of a kind's
name, as a JSON object of "<group>/<Kind>" to [limit, scope]; scope is
region (unique within a region or zone), project (within a project, AWS
account or resource group) or global. A kind not listed takes [63,
"project"]. Until the Registry carries both for every kind (BND-53), this
table is the source; each limit is the provider's documented maximum, or a
lower one where the documented one depends on other names.
*/}}
{{- define "hfl-common.nameRules" -}}
{{- dict
  "alloydb.cnrm.cloud.google.com/AlloyDBCluster" (list 63 "region")
  "artifactregistry.cnrm.cloud.google.com/ArtifactRegistryRepository" (list 63 "region")
  "compute.cnrm.cloud.google.com/ComputeAddress" (list 63 "region")
  "compute.cnrm.cloud.google.com/ComputeBackendService" (list 63 "project")
  "compute.cnrm.cloud.google.com/ComputeFirewall" (list 63 "project")
  "compute.cnrm.cloud.google.com/ComputeForwardingRule" (list 63 "region")
  "compute.cnrm.cloud.google.com/ComputeGlobalAddress" (list 63 "project")
  "compute.cnrm.cloud.google.com/ComputeHealthCheck" (list 63 "project")
  "compute.cnrm.cloud.google.com/ComputeInstance" (list 63 "region")
  "compute.cnrm.cloud.google.com/ComputeNetwork" (list 63 "project")
  "compute.cnrm.cloud.google.com/ComputeRouter" (list 63 "region")
  "compute.cnrm.cloud.google.com/ComputeRouterNAT" (list 63 "region")
  "compute.cnrm.cloud.google.com/ComputeSubnetwork" (list 63 "region")
  "container.cnrm.cloud.google.com/ContainerCluster" (list 40 "region")
  "container.cnrm.cloud.google.com/ContainerNodePool" (list 40 "region")
  "dns.cnrm.cloud.google.com/DNSManagedZone" (list 63 "project")
  "iam.cnrm.cloud.google.com/IAMServiceAccount" (list 30 "project")
  "kms.cnrm.cloud.google.com/KMSCryptoKey" (list 63 "region")
  "kms.cnrm.cloud.google.com/KMSKeyRing" (list 63 "region")
  "pubsub.cnrm.cloud.google.com/PubSubSubscription" (list 255 "project")
  "pubsub.cnrm.cloud.google.com/PubSubTopic" (list 255 "project")
  "redis.cnrm.cloud.google.com/RedisInstance" (list 40 "region")
  "run.cnrm.cloud.google.com/RunService" (list 49 "region")
  "secretmanager.cnrm.cloud.google.com/SecretManagerSecret" (list 255 "project")
  "spanner.cnrm.cloud.google.com/SpannerInstance" (list 64 "project")
  "sql.cnrm.cloud.google.com/SQLInstance" (list 63 "project")
  "storage.cnrm.cloud.google.com/StorageBucket" (list 63 "global")
  "dynamodb.services.k8s.aws/Table" (list 255 "region")
  "ecr.services.k8s.aws/Repository" (list 256 "region")
  "eks.services.k8s.aws/Cluster" (list 100 "region")
  "iam.services.k8s.aws/Policy" (list 128 "project")
  "iam.services.k8s.aws/Role" (list 64 "project")
  "lambda.services.k8s.aws/Function" (list 64 "region")
  "rds.services.k8s.aws/DBCluster" (list 63 "region")
  "rds.services.k8s.aws/DBInstance" (list 63 "region")
  "s3.services.k8s.aws/Bucket" (list 63 "global")
  "sns.services.k8s.aws/Topic" (list 256 "region")
  "sqs.services.k8s.aws/Queue" (list 80 "region")
  "keyvault.azure.com/Vault" (list 24 "global")
| toJson -}}
{{- end -}}

{{/*
hfl-common.regionShort: a region's short code from hfl-common.regionCodes
(us-east4 is use4). A region the table lacks stops the render: a guessed
code could collide.
  root          the chart's root context ($)
  provider      gcp, aws or azure
  region        the region; omitted or "", the placement block's region
  withProvider  true to put the provider in front (gcp-use1), for a name or
                label that spans clouds: AWS us-east-1 and Google Cloud
                us-east1 are both use1
*/}}
{{- define "hfl-common.regionShort" -}}
{{- $chart := .root.Chart.Name -}}
{{- $region := toString (.region | default "") -}}
{{- if eq $region "" -}}
{{- $region = include "hfl-common.placement.require" (dict "root" .root "name" "region" "for" "a region short code") -}}
{{- end -}}
{{- $codes := include "hfl-common.regionCodes" . | fromJson -}}
{{- $p := toString .provider -}}
{{- if not (hasKey $codes $p) -}}
{{- fail (printf "%s: hfl-common.regionShort: provider %q: want %s" $chart $p (keys $codes | sortAlpha | join ", ")) -}}
{{- end -}}
{{- $c := get (get $codes $p) $region -}}
{{- if not $c -}}
{{- fail (printf "%s: region %q is not in hfl-common's %s region table (lib/hfl-common/regions.yaml)" $chart $region $p) -}}
{{- end -}}
{{- if .withProvider -}}{{ $p }}-{{ end -}}{{ $c }}
{{- end -}}

{{/*
hfl-common.name: the name of one object the chart makes (above).
  root        the chart's root context ($)
  id          the object's stable key in the chart (its hfl.dev/id), for
              names.<id>
  component   the chart's own part of the name (gke, assets); "" for the
              code name alone
  apiVersion  the object's apiVersion and
  kind        its kind, for its limit and scope (hfl-common.nameRules)
  provider    gcp, aws or azure, for the region's code; omitted, read from
              the apiVersion's group
  maxLength   optional: a lower limit than the kind's, where the chart
              builds other names from this one
*/}}
{{- define "hfl-common.name" -}}
{{- $root := .root -}}
{{- $chart := $root.Chart.Name -}}
{{- $id := toString .id -}}
{{- $group := "" -}}
{{- $av := toString (.apiVersion | default "") -}}
{{- if contains "/" $av -}}{{- $group = first (splitList "/" $av) -}}{{- end -}}
{{- $rules := include "hfl-common.nameRules" . | fromJson -}}
{{- $rule := get $rules (printf "%s/%s" $group (toString .kind)) | default (list 63 "project") -}}
{{- $max := int (index $rule 0) -}}
{{- $scope := index $rule 1 -}}
{{- if .maxLength -}}{{- $max = min $max (int .maxLength) -}}{{- end -}}
{{- $own := get ($root.Values.names | default dict) $id -}}
{{- if and $own (ne (toString $own) "") -}}
{{- if gt (len (toString $own)) $max -}}
{{- fail (printf "%s: names.%s is %d characters, but %s names have at most %d characters" $chart $id (len (toString $own)) (toString .kind) $max) -}}
{{- end -}}
{{- toString $own -}}
{{- else -}}
{{- $code := include "hfl-common.placement.require" (dict "root" $root "name" "codeName" "for" $id) -}}
{{- $comp := toString (.component | default "") -}}
{{- if and $comp (not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" $comp)) -}}
{{- fail (printf "%s: hfl-common.name: component %q of %s: want lowercase letters, digits and hyphens" $chart $comp $id) -}}
{{- end -}}
{{- $parts := list $code -}}
{{- $bundt := get ($root.Values.global | default dict) "bundt" | default dict -}}
{{- if and (get $bundt "multiRegion") (ne $scope "region") -}}
{{- $provider := toString (.provider | default "") -}}
{{- if not $provider -}}
{{- if hasSuffix "cloud.google.com" $group -}}{{- $provider = "gcp" -}}
{{- else if or (hasSuffix "services.k8s.aws" $group) (hasSuffix "aws.hfl.dev" $group) -}}{{- $provider = "aws" -}}
{{- else if hasSuffix "azure.com" $group -}}{{- $provider = "azure" -}}
{{- else -}}{{- fail (printf "%s: hfl-common.name: %s: no provider for group %q: pass provider" $chart $id $group) -}}
{{- end -}}
{{- end -}}
{{- $short := include "hfl-common.regionShort" (dict "root" $root "provider" $provider) -}}
{{- $with := concat $parts (list $short) (ternary (list) (list $comp) (eq $comp "")) -}}
{{- if le (len (join "-" $with)) $max -}}
{{- $parts = append $parts $short -}}
{{- end -}}
{{- end -}}
{{- if $comp -}}{{- $parts = append $parts $comp -}}{{- end -}}
{{- $full := join "-" $parts -}}
{{- if le (len $full) $max -}}
{{- $full -}}
{{- else if lt $max 12 -}}
{{- fail (printf "%s: %s: %q is longer than %s names' %d characters, too few to shorten with a hash: set names.%s" $chart $id $full (toString .kind) $max $id) -}}
{{- else -}}
{{- $keep := trimSuffix "-" (trunc (sub $max 9 | int) $full) -}}
{{- printf "%s-%s" $keep (trunc 8 (sha256sum $full)) -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Labels and annotations (lib/hfl-common/README.md, "Labels and annotations")
===========================================================================

Bundt puts its identity labels (hfl.dev/team, hfl.dev/environment,
hfl.dev/stack-template, hfl.dev/stack-instance, hfl.dev/component; on the
clouds hfl-team and the rest) and the Environment's labels on every object
after rendering (Bundt's labels.md R7 to R10), so a chart never sets them.
What the chart sets: the placement block's labels, under each object's own.
*/}}

{{/*
hfl-common.bundtLabelKeys: the label keys only Bundt sets, as a JSON list;
every key starting hfl- is Bundt's too (labels.md R2, R7, R9).
*/}}
{{- define "hfl-common.bundtLabelKeys" -}}
{{- list "hfl.dev/team" "hfl.dev/environment" "hfl.dev/stack-template" "hfl.dev/stack-instance" "hfl.dev/component" | toJson -}}
{{- end -}}

{{/*
hfl-common.labels: one object's labels, as a JSON object: the placement
block's labels, then the object's own, which win on the same key.
  root  the chart's root context ($)
  own   the object's own labels ({} or omitted for none)
An unprefixed key reaches the cloud (Config Connector copies it to Google
Cloud labels, and ACK and ASO charts map labels to tags), so it and its
value take the narrowest cloud form, which Bundt's labels take too: a key
starts with a lowercase letter; keys and values are at most 63 lowercase
letters, digits, "_" and "-". A prefixed key (team.example.com/owner)
stays in Kubernetes and takes Kubernetes' form. A key of Bundt's identity
labels, or one starting hfl-, stops the render: Bundt sets those.
*/}}
{{- define "hfl-common.labels" -}}
{{- $root := .root -}}
{{- $chart := $root.Chart.Name -}}
{{- $placement := get (include "hfl-common.placement" $root | fromJson) "labels" -}}
{{- $own := .own | default dict -}}
{{- if not (kindIs "map" $own) -}}
{{- fail (printf "%s: hfl-common.labels: own must be a map of label key to value" $chart) -}}
{{- end -}}
{{- $bundt := include "hfl-common.bundtLabelKeys" . | fromJsonArray -}}
{{- $cloudKey := "^[a-z]([a-z0-9_-]{0,61}[a-z0-9])?$" -}}
{{- $cloudValue := "^([a-z0-9]([a-z0-9_-]{0,61}[a-z0-9])?)?$" -}}
{{- $k8sKey := "^([a-z0-9]([-a-z0-9]*[a-z0-9])?(\\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*/)?[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$" -}}
{{- $k8sValue := "^([A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?)?$" -}}
{{- $out := dict -}}
{{- range $s := list (list "labels" $placement) (list "the object's labels" $own) -}}
{{- $from := index $s 0 -}}
{{- range $k, $raw := index $s 1 -}}
{{- $v := ternary "" (toString $raw) (kindIs "invalid" $raw) -}}
{{- if or (has $k $bundt) (hasPrefix "hfl-" $k) -}}
{{- fail (printf "%s: %s %s: Bundt sets this label on every object itself" $chart $from $k) -}}
{{- end -}}
{{- if not (contains "/" $k) -}}
{{- if not (and (regexMatch $cloudKey $k) (regexMatch $cloudValue $v)) -}}
{{- fail (printf "%s: %s %s=%q: an unprefixed label reaches the cloud, so a key starts with a lowercase letter, and keys and values are at most 63 lowercase letters, digits, \"_\" or \"-\" (prefix the key, as in team.example.com/owner, to keep it in Kubernetes)" $chart $from $k $v) -}}
{{- end -}}
{{- else if not (and (regexMatch $k8sKey $k) (regexMatch $k8sValue $v) (le (len (splitList "/" $k | first)) 253)) -}}
{{- fail (printf "%s: %s %s=%q is not a valid Kubernetes label" $chart $from $k $v) -}}
{{- end -}}
{{- $_ := set $out $k $v -}}
{{- end -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{/*
hfl-common.supports: declares which values of a governed Environment label
the chart supports, and stops the render for any other. Bundt passes the
Environment's labels in the placement block's labels; the root OU governs
a key with its allowed values (labels.md R6), and a StackTemplate may
support only some of them, so an unsupported Environment is refused at
plan time instead of deploying something it was not built for.
  root     the chart's root context ($)
  key      the governed label (data-class)
  values   the values the chart supports, a list
  require  true when the chart needs the label set; otherwise a missing
           label passes
Renders nothing.
*/}}
{{- define "hfl-common.supports" -}}
{{- $chart := .root.Chart.Name -}}
{{- $labels := get (include "hfl-common.placement" .root | fromJson) "labels" -}}
{{- $key := toString .key -}}
{{- $values := .values | default list -}}
{{- if or (not (kindIs "slice" $values)) (eq (len $values) 0) -}}
{{- fail (printf "%s: hfl-common.supports %s: values must list the values the chart supports" $chart $key) -}}
{{- end -}}
{{- if hasKey $labels $key -}}
{{- $v := toString (get $labels $key) -}}
{{- if not (has $v $values) -}}
{{- fail (printf "%s: the Environment's %s is %q, and this chart supports only %s" $chart $key $v (join ", " $values)) -}}
{{- end -}}
{{- else if .require -}}
{{- fail (printf "%s: the Environment sets no %s, and this chart needs one of %s" $chart $key (join ", " $values)) -}}
{{- end -}}
{{- end -}}

{{/*
hfl-common.annotations: the annotations every object of a composed chart
carries, as YAML lines for a metadata.annotations block:
  hfl.dev/id                        the object's stable key in the chart
  cnrm.cloud.google.com/project-id  for Config Connector (provider kcc),
                                    the placement block's projectId,
                                    unless it is empty or the object is
                                    itself a Project, Folder or
                                    Organization
  the deletion policy's annotation  hfl-common.deletionPolicy.annotations
Arguments: hfl-common.deletionPolicy.annotationMap's (root, provider, id,
apiVersion, kind, and optionally default and keep), plus
  own       the object's own annotations, a map, after these; one that
            sets a key above to another value stops the render
  metadata:
    annotations:
      {{- include "hfl-common.annotations" (dict "root" $ "provider" "kcc" "id" "bucket" "apiVersion" "storage.cnrm.cloud.google.com/v1beta1" "kind" "StorageBucket") | nindent 4 }}
*/}}
{{- define "hfl-common.annotations" -}}
{{- $chart := .root.Chart.Name -}}
{{- $out := dict "hfl.dev/id" (toString .id) -}}
{{- if and (eq (toString .provider) "kcc") (not (has (toString .kind) (list "Project" "Folder" "Organization"))) -}}
{{- $project := get (include "hfl-common.placement" .root | fromJson) "projectId" -}}
{{- if $project -}}{{- $_ := set $out "cnrm.cloud.google.com/project-id" $project -}}{{- end -}}
{{- end -}}
{{- $out = merge $out (include "hfl-common.deletionPolicy.annotationMap" . | fromJson) -}}
{{- range $k, $raw := (.own | default dict) -}}
{{- $v := toString $raw -}}
{{- if and (hasKey $out $k) (ne (get $out $k) $v) -}}
{{- fail (printf "%s: annotation %s of %s is %q, but hfl-common sets it to %q" $chart $k (toString $.id) $v (get $out $k)) -}}
{{- end -}}
{{- $_ := set $out $k $v -}}
{{- end -}}
{{- range $i, $k := keys $out | sortAlpha -}}
{{- if $i }}{{ "\n" }}{{ end -}}
{{ $k }}: {{ get $out $k | quote }}
{{- end -}}
{{- end -}}

{{/*
Resource references (lib/hfl-common/README.md, "Resource references")
=====================================================================

An object refers to another in the same chart by name (Config Connector's
{name: ...}, ACK's and ASO's alike): hfl-common.ref builds that name with
hfl-common.name, so a reference follows names.<id>, the region code and the
hash exactly as the object it names does. An object refers to one outside
the chart through an input value: Bundt resolves an upstream StackInstance's
output (${components.db.outputs.host}) into the value before rendering,
and hfl-common.inputRef turns it into {external: ...}. Both return JSON,
which YAML reads as it is:
  networkRef: {{ include "hfl-common.ref" (dict "root" $ "id" "network" "component" "vpc" "apiVersion" "compute.cnrm.cloud.google.com/v1beta1" "kind" "ComputeNetwork") }}
*/}}

{{/*
hfl-common.ref: a reference to an object of this chart, {"name": ...}.
Arguments: hfl-common.name's for the object referred to (root, id,
component, apiVersion, kind, and optionally provider and maxLength), plus
  withKind  true to add the object's apiVersion and kind ({"apiVersion",
            "kind", "name"}), for a field that refers to more than one kind
            (IAMPolicyMember's resourceRef)
*/}}
{{- define "hfl-common.ref" -}}
{{- $out := dict "name" (include "hfl-common.name" .) -}}
{{- if .withKind -}}
{{- $_ := set $out "apiVersion" (toString .apiVersion) -}}
{{- $_ := set $out "kind" (toString .kind) -}}
{{- end -}}
{{- toJson $out -}}
{{- end -}}

{{/*
hfl-common.inputRef: a reference to something outside the chart,
{"external": ...}, from an input value.
  root    the chart's root context ($)
  input   the value's name (networkName); Bundt fills it from an upstream
          StackInstance's output
  format  optional: the external form around the value, with {value} and
          any placement value in braces ({projectId}, {region}):
          "projects/{projectId}/global/networks/{value}". Without it the
          value is the external reference as it is.
An empty input stops the render, naming it: the reference has nothing to
point at until the upstream StackInstance has the output. So does a
placement value the format uses and the block leaves empty.
*/}}
{{- define "hfl-common.inputRef" -}}
{{- $root := .root -}}
{{- $chart := $root.Chart.Name -}}
{{- $input := toString .input -}}
{{- if not (hasKey $root.Values $input) -}}
{{- fail (printf "%s: hfl-common.inputRef: the chart has no value %s" $chart $input) -}}
{{- end -}}
{{- $v := get $root.Values $input -}}
{{- if or (kindIs "invalid" $v) (eq (toString $v) "") -}}
{{- fail (printf "%s: %s is empty: it refers to something outside the chart (an upstream StackInstance's output), and the reference needs it" $chart $input) -}}
{{- end -}}
{{- if not (kindIs "string" $v) -}}
{{- fail (printf "%s: %s must be a string" $chart $input) -}}
{{- end -}}
{{- $ext := $v -}}
{{- with .format -}}
{{- $ext = replace "{value}" $v (toString .) -}}
{{- range $n := regexFindAll "\\{[A-Za-z]+\\}" $ext -1 -}}
{{- $name := trimSuffix "}" (trimPrefix "{" $n) -}}
{{- $ext = replace $n (include "hfl-common.placement.require" (dict "root" $root "name" $name "for" (printf "the reference from %s" $input))) $ext -}}
{{- end -}}
{{- end -}}
{{- dict "external" $ext | toJson -}}
{{- end -}}
