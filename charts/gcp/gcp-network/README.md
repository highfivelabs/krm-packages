# gcp-network

One Google Cloud network as one package, as Config Connector objects: the
VPC, a subnet for each cluster with its node and pod ranges, Cloud NAT in
each region with clusters, proxy-only subnets where asked, and ingress rules for Google's
health checks and the network's own proxies. Bundt Package `gcp-network`
(`package.yaml`). Checked against Config Connector v1.160.0.

It is not a module port, so it has no `upstream.yaml`: `Chart.yaml` marks it
`hfl.dev/kind: wrapper`.

## Example

```yaml
project_id: my-project
name: prd-us1
regions:
  - {region: us-central1, region_number: 1, clusters: [1]}
```

renders:

| Object | Cloud name | Range |
| --- | --- | --- |
| Network | `prd-us1` | |
| Subnet `us-central1/prd-us1-1` | `prd-us1-1` | nodes `10.0.0.0/22`, `pods-1` `100.64.0.0/17` |
| Router and NAT in `us-central1` | `prd-us1-nat`, `prd-us1` | |
| Firewall rule | `prd-us1-health-checks` | from Google's health check ranges |
| Firewall rule | `prd-us1-passthrough-health-checks` | from `136.124.104.0/22`, `136.124.108.0/22` |

Another region is one more line under `regions`. Another cluster is one more
number in a region's `clusters`.

## Regions

- `region_number` picks the region's block of each range in `region_blocks`.
  It is written, from 1, so adding a region moves none. With `newbits: 3`
  (the default) there are 8.
- `clusters` numbers the region's GKE clusters, from 1. Number N takes a
  subnet of its own, `<name>-N`: the Nth `/node_prefix_length` (22) of the
  region's node block for nodes, and the Nth `/pod_prefix_length` (17) of its
  pod block as the secondary range `pods-N`. A `/13` pod block holds 16
  clusters, a `/12` (`newbits: 2`) 32. A cluster chart takes the subnet and
  `pods-N` ([`gke-cluster`](../gke-cluster/README.md)).
- `proxy_only: {regional: {}, global: {}}` asks for Google's proxy-only
  subnets, a `/26` each from the region's `/19` of `region_blocks.services`.
  [Google recommends a `/23`](https://docs.cloud.google.com/load-balancing/docs/proxy-only-subnets):
  `prefix_length: 23`, when load balancers there may need more than a few
  proxies. A region may have them and no clusters.

`net-vpc`'s [region blocks](../net-vpc/README.md#region-blocks) give a region
one subnet for all its clusters' nodes; this chart gives each cluster its
own. Changing `region_blocks`, `node_prefix_length` or `pod_prefix_length`
later moves ranges, and Google can't change them in place.

## Replacing a proxy-only subnet

Google can't change a subnet's range, so don't change `prefix_length` once
the subnet exists. Replace it through a spare instead, in three changes of
values, one apply each
([Google's steps](https://docs.cloud.google.com/load-balancing/docs/proxy-only-subnets)).
To make region 1's regional `/26` a `/24`:

1. Add the spare:

   ```yaml
   subnets_proxy_only:
     - {name: prd-us1-proxy-regional-2, region: us-central1, ip_cidr_range: 172.24.22.0/24, active: false}
   ```

2. Swap the roles: the spare `active: true`, and in its region
   `proxy_only: {regional: {active: false}}`, keeping its `prefix_length` if
   you set one: without it the old subnet's range changes. Google moves new connections to
   the spare. Its drain timeout is 0 unless set, and these values don't set
   one, so expect connections through the old proxies to be cut.
3. Remove `regional` from `proxy_only`, which deletes the old subnet. The
   spare stays listed in `subnets_proxy_only`.

The proxies' firewall rule follows each step. `172.24.22.0/23` is free in
region 1; in region N, add `(N - 1) * 32` to the third number, carrying each
256 into the second. These steps have not been tried on a real network.

## Firewall

| `firewall.` | From | Ports | Default |
| --- | --- | --- | --- |
| `health_checks` | `35.191.0.0/16`, `130.211.0.0/22`, `209.85.152.0/22`, `209.85.204.0/22` | every TCP | on |
| `passthrough_health_checks` | `136.124.104.0/22`, `136.124.108.0/22` | every TCP | on |
| `proxies` | the network's proxy-only subnets | every TCP | on, when there is one |
| `iap_ssh` | `35.235.240.0/20` | TCP 22 | off |

The ranges are Google's: for
[health checks and load balancers](https://docs.cloud.google.com/load-balancing/docs/firewall-rules),
`passthrough_health_checks` being the global external passthrough Network Load
Balancer's alone, and for
[SSH through IAP](https://docs.cloud.google.com/iap/docs/using-tcp-forwarding).
They are the IPv4 ranges: the network's subnets are IPv4 only, so Google's
IPv6 ranges are left out.

Turn one off with `enabled: false`, or narrow it with `ports` and
`source_ranges` (the proxies' sources are the chart's). An empty
`source_ranges` and a `/0` are refused, since such a rule admits every
address, and so are empty `iap_ssh.ports`, which would be every port.
Everything else coming in stays blocked by Google's own rule. GKE makes the
rules its clusters need.

## Not here yet

Routes, private services access, private DNS for Google's APIs, and the rest
of a region's services block (published services and endpoints).
[`net-vpc`](../net-vpc/README.md) has them today.

## How it is built

The chart turns these values into the values of three small charts and calls
their libraries (`lib/gcp-net-vpc-lib`, `lib/gcp-net-cloudnat-lib`,
`lib/gcp-net-vpc-firewall-lib`), which `net-vpc`, `net-cloudnat` and
`net-vpc-firewall` call too. A small chart's own options aren't taken here:
use that chart for them.

Before rendering from a source checkout, build the dependencies:

```sh
task tools
bin/catalogtool chart-deps charts/gcp/gcp-network
```
