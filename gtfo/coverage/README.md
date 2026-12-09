# How much Terraform `gtfo` converts

The benchmark's result is [report.md](report.md) ([report.json](report.json)
for machines). Regenerate it with `task gtfo-coverage` (on an offload VM) or
`gtfo/hack/coverage.sh` (Linux with Go, `git` and `jq`; it fetches OpenTofu
and Config Connector at their pins). The `coverage` workflow runs it weekly
and on changes to the converter, and fails when the number falls.

## Method

1. [corpus.json](corpus.json) pins the most downloaded modules of
   `terraform-aws-modules`, `terraform-google-modules` and the Azure
   Verified Modules, with the public registry's download counts on the
   snapshot date.
2. Every directory under each module's `examples/` is planned with OpenTofu's
   test command and **every provider mocked**: no credentials, no cloud, and
   nothing is ever applied. Variables with no default get made-up values.
3. `gtfo` converts the planned resources. A resource converts when the
   converter neither reports a gap nor refuses it. Providers that make
   nothing in a cloud (`random`, `null`, `time`, ...) and objects inside a
   cluster are not counted.
4. The headline weights each module's converted share by its downloads.

[ceilings.json](ceilings.json) caps every `hashicorp/*` provider at its
newest release from before 2026-12-05; a plan that cannot be held to them
does not run.

[types.json](types.json) lists often used resource types of the AWS, Google,
AzureRM, Kubernetes and GitHub providers. No registry publishes usage per
type, so the list is chosen by hand and reported apart from the number.

## What it does not show

- **Plans, not estates.** An example is what a module's authors show, not
  what a team runs, and a download is not a deployment.
- **Mapped is not proven.** A resource that converts has a kind and an
  object; that the controller then changes nothing is shown only by a live
  run ([../README.md](../README.md)).
- **Fields left out.** An attribute a kind has no field for is not counted
  as a gap.
- **Examples that do not plan** are counted and left out of the number: a
  mocked value fails a module's own check, or OpenTofu refuses something the
  module does (an `import` block in a child module).
