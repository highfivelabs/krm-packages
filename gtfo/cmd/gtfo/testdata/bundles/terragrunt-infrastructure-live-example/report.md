# Charts composed from a fleet of Terraform states

| Chart | Flavor | Instances | Resources | Values | Questions | Verified |
| --- | --- | --- | --- | --- | --- | --- |

## Blocked

No chart was written for these.

- terragrunt-infrastructure-modules-example-modules-asg-al-df2a91: no state of any of its units
- terragrunt-infrastructure-modules-example-modules-mysql: no state of any of its units

## Chart notes

- terragrunt-infrastructure-modules-example-modules-asg-al-df2a91: no state for unit non-prod/us-east-1/qa/webserver-cluster: the chart is not proved against it
- terragrunt-infrastructure-modules-example-modules-asg-al-df2a91: no state for unit non-prod/us-east-1/stage/webserver-cluster: the chart is not proved against it
- terragrunt-infrastructure-modules-example-modules-asg-al-df2a91: no state for unit prod/us-east-1/prod/webserver-cluster: the chart is not proved against it
- terragrunt-infrastructure-modules-example-modules-mysql: no state for unit non-prod/us-east-1/qa/mysql: the chart is not proved against it
- terragrunt-infrastructure-modules-example-modules-mysql: no state for unit non-prod/us-east-1/stage/mysql: the chart is not proved against it
- terragrunt-infrastructure-modules-example-modules-mysql: no state for unit prod/us-east-1/prod/mysql: the chart is not proved against it

## Blocked stacks

- stack prod@prod: database: its Package has no chart; web: its Package has no chart
- stack qa@qa: database: its Package has no chart; web: its Package has no chart
- stack stage@stage: database: its Package has no chart; web: its Package has no chart
