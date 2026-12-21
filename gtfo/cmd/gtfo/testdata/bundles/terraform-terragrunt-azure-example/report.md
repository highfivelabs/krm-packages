# Charts composed from a fleet of Terraform states

| Chart | Flavor | Instances | Resources | Values | Questions | Verified |
| --- | --- | --- | --- | --- | --- | --- |

## Blocked

No chart was written for these.

- azure-aks-app: environments/daily/us/app has .gtfo.yaml decisions awaiting an adapter or proof: bindings, objects, pending decisions
- azure-resource-group: environments/daily/us/resource-group has .gtfo.yaml decisions awaiting an adapter or proof: bindings, objects
- networking: no state of any of its units

## Chart notes

- networking: no state for unit environments/daily/us/networking: the chart is not proved against it

## Blocked stacks

- stack daily-us@daily: app: its Package has no chart; network: its Package has no chart; resource-group: its Package has no chart
