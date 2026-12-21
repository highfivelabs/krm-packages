# Charts composed from a fleet of Terraform states

| Chart | Flavor | Instances | Resources | Values | Questions | Verified |
| --- | --- | --- | --- | --- | --- | --- |

## Blocked

No chart was written for these.

- acme-serverless-tmp: acme-serverless/tmp has .gtfo.yaml decisions awaiting an adapter or proof: pending decisions
- modules-aws-data: no state of any of its units
- modules-organizations: no state of any of its units
- terraform-aws-acm: acme-prod/eu-central-1/acm has .gtfo.yaml decisions awaiting an adapter or proof: objects
- terraform-aws-acm: acme-prod/us-east-1/acm has .gtfo.yaml decisions awaiting an adapter or proof: objects
- terraform-aws-alb: no state of any of its units
- terraform-aws-apigateway-v2: acme-serverless/api-gateway has .gtfo.yaml decisions awaiting an adapter or proof: pinned source checkout
- terraform-aws-ecr-cross-account: no state of any of its units
- terraform-aws-iam-modules-iam-account: no state of any of its units
- terraform-aws-iam-modules-iam-assumable-roles: no state of any of its units
- terraform-aws-lambda: acme-serverless/lambda has .gtfo.yaml decisions awaiting an adapter or proof: pinned source checkout
- terraform-aws-s3-bucket: no state of any of its units
- terraform-aws-security-group: no state of any of its units
- terraform-aws-vpc: no state of any of its units

## Chart notes

- modules-aws-data: no state for unit acme-prod/eu-central-1/aws-data: the chart is not proved against it
- modules-organizations: no state for unit acme-master/global/organizations: the chart is not proved against it
- terraform-aws-alb: no state for unit acme-prod/eu-central-1/alb: the chart is not proved against it
- terraform-aws-ecr-cross-account: no state for unit acme-master/eu-central-1/ecr-repositories/acme-api: the chart is not proved against it
- terraform-aws-ecr-cross-account: no state for unit acme-master/eu-central-1/ecr-repositories/acme-launcher: the chart is not proved against it
- terraform-aws-iam-modules-iam-account: no state for unit acme-master/global/iam-account: the chart is not proved against it
- terraform-aws-iam-modules-iam-account: no state for unit acme-prod/global/iam-account: the chart is not proved against it
- terraform-aws-iam-modules-iam-assumable-roles: no state for unit acme-prod/global/iam-assumable-roles: the chart is not proved against it
- terraform-aws-s3-bucket: no state for unit acme-master/eu-west-1/s3-bucket-artifacts: the chart is not proved against it
- terraform-aws-security-group: no state for unit acme-prod/eu-central-1/alb-security-group: the chart is not proved against it
- terraform-aws-vpc: no state for unit acme-prod/eu-central-1/vpc: the chart is not proved against it

## Blocked stacks

- stack acme-master-eu-west-1: s3-bucket-artifacts: its Package has no chart
- stack acme-master-global: iam-account: its Package has no chart; organizations: its Package has no chart
- stack acme-prod-eu-central-1: acm: its Package has no chart; alb: its Package has no chart; alb-security-group: its Package has no chart; aws-data: its Package has no chart; vpc: its Package has no chart
- stack acme-prod-global: iam-account: its Package has no chart; iam-assumable-roles: its Package has no chart
- stack acme-prod-us-east-1: acm: its Package has no chart
- stack acme-serverless: api-gateway: its Package has no chart; lambda: its Package has no chart; serverless-preview: its Package has no chart
- stack ecr-repositories@imported: api-images: its Package has no chart; launcher-images: its Package has no chart
