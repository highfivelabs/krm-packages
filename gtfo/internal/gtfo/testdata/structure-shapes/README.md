# Structure shape fixtures

- `gruntwork` follows the account, region, environment, and module sources
  in [Gruntwork's live example at d106b47](https://github.com/gruntwork-io/terragrunt-infrastructure-live-example/tree/d106b47ad1e22cae3a841cd495eae48e9bbe3a03).
  The units resolve module sources through exposed `_envcommon` includes.
  The fixture declares an explicit MySQL endpoint dependency to exercise
  wiring. The upstream checkout does not declare that edge.
- `mixed` uses two distinct Terraform roots, inspired by the network and app
  in [the GCP projects example](https://github.com/MeteorOps/terragrunt-gcp-projects).
  Each root owns both kinds so a lifecycle heuristic cannot split its state.
- `no-pattern` includes a used wrapper and an unused library module. Each live
  root produces a separate StackInstance.
