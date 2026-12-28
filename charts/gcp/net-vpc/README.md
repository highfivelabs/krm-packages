# net-vpc

A VPC network with its subnets, routes, peering, Shared VPC, DNS policy
and Private Service Access, as Config Connector objects. A port of Cloud
Foundation Fabric's
[`modules/net-vpc`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/f706bc3b6166787df01402f73a96f1de57097477/modules/net-vpc)
at v60.0.0 (`f706bc3b`), Apache-2.0, Copyright Google LLC. Bundt Package
`gcp-net-vpc` (`package.yaml`). Checked against Config Connector
v1.160.0.

## Example

The fabric README's "Simple VPC":

```yaml
project_id: my-project
name: my-network
subnets:
  - name: production
    region: europe-west1
    ip_cidr_range: 10.0.0.0/24
    secondary_ip_ranges:
      pods: {ip_cidr_range: 172.16.0.0/20}
      services: {ip_cidr_range: 192.168.0.0/24}
  - {name: production, region: europe-west2, ip_cidr_range: 10.0.16.0/24}
```

renders the network, two subnets and the three googleapis routes fabric
creates by default (`tests/golden/basic.yaml`).

### Secondary ranges in equal blocks

To give each cluster on a subnet a pod range of the same size, write one
range, the number of bits to add to its prefix (`newbits`) and a slot number
for each name:

```yaml
project_id: my-project
name: my-network
subnets:
  - name: gke
    region: europe-west1
    ip_cidr_range: 10.0.0.0/24
    secondary_ip_blocks:
      ip_cidr_range: 100.72.0.0/13
      newbits: 4
      slots:
        pods-blue: 1
        pods-green: 2
        pods-red: 3
    secondary_ip_ranges:
      services: {ip_cidr_range: 192.168.0.0/24}
  - name: gke
    region: europe-west2
    ip_cidr_range: 10.0.1.0/24
    secondary_ip_blocks:
      ip_cidr_range: 100.80.0.0/13
      newbits: 4
      slots:
        pods-gold: 1
```

`pods-blue` is `100.72.0.0/17`, `pods-green` `100.72.128.0/17` and
`pods-red` `100.73.0.0/17`, and `pods-gold` in the second region is
`100.80.0.0/17` (`tests/golden/blocks.yaml`).

Slots are numbered in each subnet on its own, so give each region its own
range. Here one `100.64.0.0/10` is cut into a `/13` for each:
`cidrsubnet("100.64.0.0/10", 3, 1)` is `100.72.0.0/13` and
`cidrsubnet("100.64.0.0/10", 3, 2)` is `100.80.0.0/13` (`terraform console`
prints them). Two subnets whose ranges overlap are refused, whatever their
slots.

- Under `subnets` only: the subnet factory's data refuses it.
- A slot is the block's number, from 1. It is written down, so adding or
  removing a name moves no other range. A freed slot can be used again.
- The block in slot N is `cidrsubnet(ip_cidr_range, newbits, N - 1)`, so a
  `/13` with `newbits: 4` makes `/17` blocks, from slot 1
  (`100.72.0.0/17`) to slot 16 (`100.79.128.0/17`). Slot 0 is refused. Bits
  of `ip_cidr_range` after its prefix are ignored.
- The chart's `cidrsubnet` helper (`templates/_cidr.tpl`) takes the
  arguments of Terraform's function of that name, in its order, counts from
  0 as it does, and gives its results. Unlike Terraform's, it is IPv4 only,
  it refuses a negative `newbits` or `netnum`, and it takes them as numbers,
  not strings.
- A name is in `secondary_ip_blocks.slots` or in `secondary_ip_ranges`, not
  both. Two names with the same slot are refused.
- The chart does not check blocks against ranges written by hand. Google
  Cloud refuses an overlap when it applies.
- Not a fabric variable, so `subnet_secondary_ranges` outputs the computed
  ranges like any other.

### Region blocks

One range for nodes and one for pods can cover every region. Each is cut into
2^`newbits` blocks, and a subnet takes its region's block by number:

```yaml
project_id: my-project
name: my-network
region_blocks: {nodes: 10.0.0.0/8, pods: 100.64.0.0/10}   # newbits: 3
subnets:
  - name: gke
    region: europe-west1
    region_number: 1
    secondary_ip_blocks:
      newbits: 4
      numbers: [1, 2, 3, 15]        # pods-1, pods-2, pods-3, pods-15
  - name: gke
    region: us-west1
    region_number: 2
    secondary_ip_blocks:
      newbits: 4
      numbers: [1]
  # A ninth region names ranges of its own, so nothing is renumbered.
  - name: gke
    region: asia-south1
    ip_cidr_range: 192.168.0.0/20
    secondary_ip_blocks:
      ip_cidr_range: 172.20.0.0/14
      newbits: 3
      numbers: [1]
```

Region 1's subnet is `10.0.0.0/11` with `pods-1` at `100.64.0.0/17`; region
2's is `10.32.0.0/11` with its own `pods-1` at `100.72.0.0/17`.

- `numbers` makes `pods-<number>` in slot `<number>`.
- `region_number` is written, from 1, never a place in the list, so adding a
  region moves none. Two subnets can't share one.
- An `ip_cidr_range` of the subnet's own, or of its `secondary_ip_blocks`,
  is used instead of the region block. The chart checks pod ranges cut into
  blocks for overlap; it doesn't check node ranges.

`newbits` sets how many regions fit, and so how many `/17` clusters each
region holds with a `/10` for pods. Changing it later moves every block, so
choose it first. Google has more than 32 regions (43 in December 2026).

| `newbits` | Regions | Pods per region | `/17` clusters per region | Nodes per region (`/8`) |
| --- | --- | --- | --- | --- |
| 3 (default) | 8 | `/13` | 16 | `/11` |
| 4 | 16 | `/14` | 8 | `/12` |
| 5 | 32 | `/15` | 4 | `/13` |
| 6 | 64 | `/16` | 2 | `/14` |

### Services blocks

A region that publishes or uses private endpoints, or runs Google's proxy load
balancers, takes a `/19` of `region_blocks.services` by its number. A region
with no clusters needs only this:

```yaml
project_id: my-project
name: my-network
region_blocks: {nodes: 10.0.0.0/8, pods: 100.64.0.0/10, services: 172.24.0.0/13}
service_regions:
  - region: europe-west1
    region_number: 1
    proxy_only: {regional: {}, global: {}}
    subnets: {endpoints: {}, service_connection: {}, cloud_run: {}, attachments: {}}
  - region: europe-west2
    region_number: 2
    published_services: 4
    proxy_only: {regional: {prefix_length: 23}}
private_services_range: 172.16.0.0/16   # off unless set
```

Region 1's block is `172.24.0.0/19` and region 2's `172.24.32.0/19`. A `/13`
has 64 of them, and the number here may be any of the 64, whatever
`region_blocks.newbits` is. A region with clusters uses the same number.

Proxy-only and ordinary subnets are made only when named. In region 1:

| Value | Subnet | Range | Size: default, smallest |
| --- | --- | --- | --- |
| `published_services` (default 16), `nat_prefix_length` | `<name>-nat-1` on, Private Service Connect NAT | `172.24.0.0/24` to `172.24.15.0/24` | `/24`, `/29` |
| `proxy_only.regional` | `<name>-proxy-regional` | `172.24.16.0/26` (a larger one in `172.24.18.0/23`) | `/26`, `/26` |
| `proxy_only.global` | `<name>-proxy-global` | `172.24.16.64/26` (a larger one in `172.24.20.0/23`) | `/26`, `/26` |
| `subnets.endpoints` | `<name>-endpoints`, endpoints you make | `172.24.24.0/24` | `/24`, `/29` |
| `subnets.service_connection` | `<name>-service-connection`, endpoints Google makes by a service connection policy | `172.24.25.0/24` | `/24`, `/29` |
| `subnets.cloud_run` | `<name>-cloud-run`, Direct VPC egress | `172.24.26.0/24` | `/24`, `/26` |
| `subnets.attachments` | `<name>-attachments`, network attachments, internal load balancers, single VMs | `172.24.27.0/24` | `/24`, `/29` |

- **Sizes.** The smallest allowed are Google's, linked in
  `values.schema.json`. Google recommends a `/23` for proxies: go up when a
  region's load balancers carry enough traffic to need it.
  `172.24.16.128/26` and `172.24.16.192/26` are left free for two spares.
- **Replacing a proxy-only subnet,** to change its size, is three changes of
  values, one apply each
  ([Google's steps](https://docs.cloud.google.com/load-balancing/docs/proxy-only-subnets)):
  1. Add the spare to `subnets_proxy_only` with `active: false`, and let your
     backends' firewall rules accept its range as well as the old one.
  2. Set the spare `active: true` and the made one
     `proxy_only.regional: {active: false}`, keeping its `prefix_length` if you set
     one. Google moves new connections to
     the spare and drains the old proxies. Its drain timeout is 0 unless set,
     and these values don't set one, so expect connections through the old
     proxies to be cut.
  3. Remove `regional` from `proxy_only`, which deletes the old subnet.

  This has not been tried on a real network.
- **Refused:** a made subnet that overlaps one of yours, two active proxy-only
  subnets of one purpose in a region, and more NAT subnets than the `/20` holds.
- Each published service needs a NAT subnet of its own, and uses one address
  for each consumer endpoint connected to it.
- `172.24.28.0/22` of region 1 is free. For one private endpoint to Google's
  APIs, which is an address outside every subnet, we suggest keeping
  `172.23.255.1`; the chart doesn't make it.

`private_services_range` is one range for the whole network, not for each
region: `/24` at least, and Google recommends a `/16`. It makes the range and
the `servicenetworking.googleapis.com` connection, as `psa_configs` would, so
use one or the other. A range that overlaps a subnet, one of `region_blocks`'
ranges or `172.17.0.0/16` is refused.

### Google API addresses

`google_apis: private` (or `restricted`) makes private zones on the network, so
`*.googleapis.com`, `gcr.io` and `pkg.dev`, `us-central1-docker.pkg.dev` and
the other locations included, resolve to that name's addresses:

```yaml
project_id: my-project
name: my-network
google_apis: restricted
google_apis_domains: [run.app, gke.goog]   # more domains, none by default
google_apis_public_rep: true               # off by default
```

| Name | Addresses |
| --- | --- |
| `private.googleapis.com` | `199.36.153.8` to `.11`, IPv6 `2600:2d00:2:2000::` |
| `restricted.googleapis.com` | `199.36.153.4` to `.7`, IPv6 `2600:2d00:2:1000::` |

- Both names have their own records either way, so a client can be pointed at
  the other one by name. Use `restricted` with VPC Service Controls.
- IPv6 records are made for a name only while its `create_googleapis_routes`
  `-6` route is on.
- The routes to these addresses are `create_googleapis_routes`, on for both
  IPv4 ranges by default.
- Regional endpoints, `<service>.<region>.rep.googleapis.com`, are not served
  by these addresses. `google_apis_public_rep` forwards `rep.googleapis.com`
  to Google Public DNS; the VMs must then reach public addresses.

## Values

The module's variables, with the same names, types and defaults.

| Variable | Renders |
| --- | --- |
| `names.network`, `names.dnsPolicy` | not fabric variables: the cloud name in full, used as given (no `namePrefix`, no `prefix`) and checked against the cloud's limit; a name not set derives from `name` (`docs/design.md`, "Names, labels and tags") |
| `namePrefix` | not a fabric variable: an optional convenience. When set, the derived cloud names this chart gives (the network, subnets, routes, addresses, DNS policy, peerings, attachments) start with `<namePrefix>-`, in front of the module's own `prefix`; never a name set under `names`; empty changes nothing |
| `labels` | Kubernetes labels on every object; an unprefixed key also becomes a Google Cloud label (Config Connector copies it), so it must be a valid one |
| `tags` | cloud labels on every object (Google Cloud labels) |
| `name`, `project_id`, `description`, `auto_create_subnetworks`, `delete_default_routes_on_create`, `mtu`, `routing_mode`, `firewall_policy_enforcement_order`, `ipv6_config` | `ComputeNetwork` |
| `vpc_reuse` | no network: everything else goes on the existing network `name` in `project_id` |
| `subnets`, `subnets_proxy_only`, `subnets_private_nat`, `subnets_psc` | one `ComputeSubnetwork` each, with fabric's purposes, roles and default descriptions; secondary ranges, flow logs (what `flow_logs_config` leaves out is rendered at the google provider's defaults, `INTERVAL_5_SEC`, `0.5`, `INCLUDE_ALL_METADATA`, filter `true`, which is what Terraform records and the subnet holds) and IPv6 |
| subnet `iam`, `iam_bindings`, `iam_bindings_additive` | an `IAMPartialPolicy` and `IAMPolicyMember`s on the subnet; `iam_bindings` stay in the `IAMPartialPolicy`, since `IAMBinding` does not take a subnet |
| `factories_data.subnets` | the subnet factory (below) |
| `routes`, `create_googleapis_routes` | one `ComputeRoute` each, named `<name>-<key>`; next hops `gateway`, `ip`, `instance`, `vpn_tunnel`, `ilb` |
| `peering_config` | a `ComputeNetworkPeering`, and the remote one unless `create_remote_peer: false` |
| `shared_vpc_host`, `shared_vpc_service_projects` | `ComputeSharedVPCHostProject` and a `ComputeSharedVPCServiceProject` per service project |
| `dns_policy` | `DNSPolicy` |
| `psa_configs` | a global `ComputeAddress` per range and a `ServiceNetworkingConnection` per producer |
| `firewall_policy_associations.global` | `ComputeNetworkFirewallPolicyAssociation` |
| `network_attachments` | a config-connector-extensions `ComputeNetworkAttachment` (`compute.gcp.hfl.dev/v1beta1`, as `net-address` renders it; Config Connector's own is `v1alpha1`) per attachment, named by its key, on a subnet of this chart (`REGION/NAME`, given by its URL), with `description` (fabric's default `Terraform-managed.`), the connection preference and the producer accept and reject lists |
| `allow_alpha` | not a fabric variable: accepts the features below that need an alpha Config Connector kind (see "Alpha") |
| `deletion_policy` | not a fabric net-vpc variable; `ABANDON` keeps every cloud resource |

### Factories

fabric reads subnet files from `factories_config.subnets_folder`. A chart
cannot read the caller's files, so the files' contents go under
`factories_data.subnets`, keyed by file name without `.yaml`, each exactly
as fabric reads it (`psc`, `proxy_only`, `private_nat` choose the kind;
the name defaults to the key):

```yaml
factories_data:
  subnets:
    factory-subnet:
      region: europe-west4
      ip_cidr_range: 10.128.0.0/24
```

`factories_config` is accepted and ignored.

### Alpha

Beta kinds are always on. These features need a `v1alpha1` kind, whose
schema may change between Config Connector releases, so each is refused
until the component sets `allow_alpha: true`. They are render-tested
against the kinds' schemas (`tests/alpha.values.yaml`) and have not been
applied to a cloud, real or fake.

| Variable | Renders |
| --- | --- |
| `psa_configs[].export_routes`, `import_routes` | `ComputeNetworkPeeringRoutesConfig` (only for `servicenetworking.googleapis.com`, whose peering name is known) |
| `psa_configs[].peered_domains` | `ServiceNetworkingPeeredDNSDomain` per domain |

Refused when set:

| Variable | Why |
| --- | --- |
| `bgp_config` | `ComputeNetwork` has no BGP fields (field gap) |
| `internal_ranges`, subnet `reserved_internal_range`, `policy_based_routes`, `service_connection_policies` | alpha kinds not ported yet, even with `allow_alpha` |
| subnet `ip_collection`, `allow_subnet_cidr_routes_overlap` | `ComputeSubnetwork` has no such field (field gaps) |
| `firewall_policy_associations` other than `global` | no regional network firewall policy association kind (gap 6) |
| `context` | use Bundt's `${...}` expressions and `valueFrom` |

## Outputs

| Output | From |
| --- | --- |
| `name`, `id`, `self_link`, `project_id` | the network |
| `subnet_ids`, `subnet_self_links`, `subnet_ips`, `subnet_regions`, `subnet_secondary_ranges`, `subnet_ipv6_external_prefixes` | regular subnets, keyed `<region>/<name>` |
| `subnets_proxy_only`, `subnets_psc`, `subnets_private_nat` | self links of those subnets, keyed `<region>/<name>` |

These are fabric's declared outputs, selected (docs/design.md,
"Outputs"). Not outputs: `network_id` and `internal_ipv6_range`
(`ComputeNetwork` does not report them: field gaps), the maps of internal
ranges, service connection policies and network attachments (the first
two are alpha or refused; network attachments' map is not ported yet), and fabric's whole-object outputs
(`network`, `subnets`). Where fabric's output is a map of whole subnet
objects (`subnets_proxy_only`, `subnets_psc`, `subnets_private_nat`) the
output is the self link, the field consumers take. `name` and
`project_id` come from the component's inputs; with `vpc_reuse` the
network's `id` and `self_link` have no value.

## Differences from the module

- Subnet IAM's authoritative variables are `IAMPartialPolicy`
  (`docs/design.md`, "IAM").
- The remote peering and Shared VPC service attachments act in other
  projects: the namespace's Google service account needs roles there.

## Upstream

Ported from Cloud Foundation Fabric's
[`modules/net-vpc`](https://github.com/GoogleCloudPlatform/cloud-foundation-fabric/tree/v60.0.0/modules/net-vpc)
at v60.0.0 (`f706bc3b`, Apache-2.0). [`upstream.yaml`](upstream.yaml) records
the repository, path, release, commit, licence and the date last synced, and
the module is listed in [`upstream/modules.yaml`](../../../upstream/modules.yaml)
with every other module the catalog tracks. To take a newer release, see
[`UPSTREAM.md`](../../../UPSTREAM.md), "Moving the pins".

## Tests

`task test CHART=net-vpc`: the render cases (`attachment` renders a
network attachment without `allow_alpha`) and the refusals.
`tests/mock.values.yaml` is applied to the fake cloud: on 2026-11-13 (run
`off-catalog-1113180647-5902`, config-connector-extensions `3de8de68`)
all 10 objects, the config-connector-extensions network attachment
included, became Ready, the outputs evaluated, and all were deleted.
Config Connector's alpha attachment, which 0.3 rendered, could not be
deleted there.

## Changes

- **0.8.3** (2026-12-27): the routes, private services access and the Google API zones are rendered by `lib/gcp-net-vpc-lib` too. Two `google_apis_domains` that would give their zones one name, and a domain too long for a zone name, are refused at render. No object changes for values that worked before (HFL-1921).
- **0.8.2** (2026-12-27): the network and subnets are rendered by the library chart `lib/gcp-net-vpc-lib`, which `gcp-network` shares; no object changes (HFL-1921).
- **0.8.1** (2026-12-27): two aliases of this chart in one release no longer overwrite each other's objects; names are unchanged without an alias (HFL-1922).
- **0.8.0** (2026-12-27): `google_apis` makes private zones for Google's API names; `region_blocks.services` with `service_regions`, and `private_services_range`; `region_blocks`' ranges can't overlap one another (HFL-1919). Two active proxy-only subnets of one purpose in a region, which Google refuses, are now refused at render. Nothing else changes for values without them.
- **0.7.0** (2026-12-27): `secondary_ip_blocks.numbers`, and `region_blocks` with a subnet's `region_number` (HFL-1919). No change for values without them.
- **0.6.0** (2026-12-27): a subnet takes `secondary_ip_blocks`, secondary ranges as equal blocks of one IPv4 range, computed as Terraform's `cidrsubnet` does (HFL-1919). No change for values without it.
- **0.5.0** (2026-12-06): accepts `deletionPolicies` (`abandon` or `delete` by resource, keyed by its `hfl.dev/id`, overriding `deletion_policy` for that resource) and Bundt's overlay (`global.bundt.deletionPolicy: abandon`), which `lib/hfl-common` reads (BND-52). No object changes.
- **0.4.0** (2026-11-13): `network_attachments` render config-connector-extensions'
  `ComputeNetworkAttachment` (`compute.gcp.hfl.dev/v1beta1`) instead of
  Config Connector's `v1alpha1` one: no `allow_alpha`, and `description`
  is supported. The object changes kind, so an attachment made with 0.3
  is deleted and made again (use `deletion_policy: ABANDON` and adopt it to
  keep it).
- **0.3.0** (2026-11-10): `names` (`names.network`, `names.dnsPolicy`) sets cloud names in full;
  `labels` and `tags` go on every object; `namePrefix` is an optional
  convenience that never touches a name set in full.
- **0.2.0** (2026-11-09): `namePrefix`.
- **0.1.0** (2026-11-09): the pilot port.
