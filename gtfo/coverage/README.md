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
   nothing is ever applied. Variables with no default get made-up values. A
   mock also fills the arguments an example leaves unset; OpenTofu draws
   those strings from a fixed sequence per resource type, and they are
   dropped.
3. `gtfo` converts the planned resources. A resource converts when the
   converter makes an object for it that carries every configured attribute.
   Providers that make nothing in a cloud (`random`, `null`, `time`, ...) and
   objects inside a cluster are not counted.
4. Each cloud's number, and the overall one, weights each module's converted
   share by its downloads.
5. What does not convert is split by [which kinds
   exist](https://github.com/highfivelabs/krm-registry/blob/main/terraform-kinds.json):
   with a kind it is `gtfo`'s backlog, without one the extension repositories'.

[ceilings.json](ceilings.json) caps every `hashicorp/*` provider at its
newest release from before 2026-12-05; a plan that cannot be held to them
does not run.

[types.json](types.json) lists often used resource types of the AWS, Google,
AzureRM, Kubernetes and GitHub providers; the report says which have a kind.
No registry publishes usage per
type, so the list is chosen by hand and is apart from the number.

## What it does not show

- **Plans, not estates.** An example is what a module's authors show, not
  what a team runs, and a download is not a deployment.
- **Converted is not proven.** An object that fits its schema is not yet one
  a controller adopts without a change; only a live run shows that
  ([../README.md](../README.md)). For types converted by their kind's schema
  rather than a hand-written mapping, the adoption identity is by convention
  and no live run has checked it.
- **A name no plan knows** (built from a `random_pet`, say) is stood in for,
  as every state holds one.
- **Instances of one type share their mocked ID**, so a part (a bucket's
  versioning, a role's policy) can be counted into another bucket or role of
  the same module than the one it names.
- **Examples that do not plan** are counted and left out of the number: a
  mocked value fails a module's own check, or OpenTofu refuses something the
  module does (an `import` block in a child module).
