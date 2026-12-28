# gcp-net-vpc-lib

The rendering of the [`net-vpc`](../../charts/gcp/net-vpc/README.md) chart, as a
Helm library chart, so that `gcp-network` renders the same objects from one
place: netvpc.network, subnetObjects, routeObjects, privateServiceAccess and
googleApiZones: the network, its subnets, routes, private services access and
the private DNS zones for Google's APIs.

A caller passes a context whose `Values` has the chart's own values, with its
`Release` and `Chart`. A library has no `values.yaml`, so the caller gives
every value the templates read. The shared helpers the templates call are
the caller's: its own `templates/_kcc.tpl` (and `_cidr.tpl`,
`hack/sync-lib.sh` copies them) and its `hfl-common` dependency.

Charts depend on it by `file://`, so it is bundled into them: no chart waits
for a release of it, though a release of `lib/` publishes it with the rest.
Bump `version` with any change, and the charts' pins with it.
