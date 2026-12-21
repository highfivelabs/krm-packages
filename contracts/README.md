# Bundt import contracts

[Import bundle v1](proto/bundt/importbundle/v1/manifest.proto) is the directory
format that gtfo writes and `bnt import` will read. Its root `manifest.json`
uses ProtoJSON. [ChartSpec v1alpha1](proto/bundt/chartspec/v1alpha1/chart_spec.proto)
defines the ProtoJSON ChartSpec artifacts. The public Go module
`github.com/highfivelabs/krm-packages/contracts` contains both generated
packages and has no repository-local module replacements. Consumers pin a
Git revision of this module.

```mermaid
flowchart LR
    Source["Source tree and .gtfo.yaml decisions"] --> GTFO["gtfo bundle"]
    Evidence["Local state and evidence"] --> GTFO
    GTFO --> Bundle["Bundle v1 directory"]
    GTFO --> Statement["Build provenance statement"]
    Bundle -. planned .-> BNT["bnt import"]
    BNT -. planned .-> Import["Bundt Import and plan"]
```

The bundle is the file boundary between local translation and Bundt's
planning and approval flow.

## Bundle v1

- The manifest's `apiVersion` is `gtfo.highfivelabs.dev/v1` and its `kind`
  is `ImportBundle`. Readers refuse any other. `provenance` gives the source kind, optionally the repository
  and its base Git revision, and, when present, the `apiVersion` of the
  `.gtfo.yaml` files and the decision digest.
  Evidence entries record declared evidence-manifest digests scoped to the
  source root or to a unit. Provenance makes no claim about evidence
  verification or a clean source checkout.
- Each regular file below the bundle root other than `manifest.json` has
  one inventory entry. Paths are case-insensitively unique, relative to
  the bundle root, and use forward slashes. Entries carry a
  `sha256:<lowercase hex>` digest of the exact file bytes and their roles.
  Checks reject unknown versions, fields and roles, missing or extra files,
  digest mismatches, nonregular files and unsafe paths.
- Every bundle contains one map, ledger and wiring report. gtfo writes
  them as `map.yaml`, `ledger.json` and `wiring.json`. These describe the
  structure and translation evidence. The map's unit paths refer to the
  source estate, and the exported map omits the producer's local `base`.
- When available, `chart-specs/` contains ProtoJSON specs, `charts/`
  contains chart trees and Package YAML, and `bundt/` contains
  StackTemplates and initial StackInstances. A stack file can contain
  both roles as a multi-document YAML stream. `bundt/wiring/` holds
  optional follow-up wiring plans. `proofs/` contains offline chart
  proofs. Diagrams and reports are listed when written. Raw states,
  `.gtfo.yaml` files and evidence manifests stay at the source.
- A `BUNDLE_STATUS_DRAFT` can have unresolved findings, missing state,
  incomplete charts or missing generated roots. A
  `BUNDLE_STATUS_READY_FOR_PLANNING` includes all import roles and
  requires the producer's offline chart checks and the ledger's
  accounting and mapping checks to pass. That status allows planning.
  Bundt owns live proof and approval.

## Build provenance

The bundle carries no gtfo version. `gtfo bundle --out DIR` records the build
in `DIR.intoto.json`, beside the directory: an unsigned
[in-toto statement](https://in-toto.io/Statement/v1) with a SLSA provenance
predicate, whose subject is the digest of `manifest.json` and whose
`runDetails.builder.version.gtfo` is the build. Generated charts repeat it in
their `hfl.dev/gtfo-build` annotation. Nothing here publishes bundles to a
registry yet. A publisher signs this statement as the bundle's attestation
and sets the build as an OCI annotation.

## Bundt consumer

Pin the public Go module and call `importbundlev1.Validate(dir)` before
preparing an Import. Use a stable snapshot of the validated bytes for
submission. Gate submission on `BUNDLE_STATUS_READY_FOR_PLANNING`.
Resolve artifacts by role and path from the manifest. Read Package YAML,
the chart trees, and the StackTemplate and initial StackInstance documents
into Bundt's normal validation and planning flow. Decode ChartSpecs as
`chartspecv1alpha1.ChartSpec` with `protojson`. Preserve the map, wiring
report, ledger, proofs and provenance for review. Treat wiring plans as
follow-up changes, after initial adoption. A later import supersedes the
earlier Import through Bundt's usual plan and approval flow.

The public validator checks the transport contract. Bundt still validates
the referenced Packages, stacks, placement and proofs before applying a
plan. Artifact digests establish integrity against the manifest. The
manifest carries no signature.

## Working on the contract

Run `task import-contracts-test` from the repository root. From this
directory, `buf lint proto` checks the schema and `buf generate` regenerates
the Go files with `protoc-gen-go` v1.36.12. The catalog's `task check` runs
the contract tests and validates the six public survey fixtures as part
of `gtfo-test`.
