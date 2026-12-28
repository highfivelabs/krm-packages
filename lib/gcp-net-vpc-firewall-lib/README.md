# gcp-net-vpc-firewall-lib

The rendering of the [`net-vpc-firewall`](../../charts/gcp/net-vpc-firewall/README.md) chart, as a
Helm library chart, so that `gcp-network` renders the same objects from one
place: firewall.rules and firewall.defaultRules: VPC firewall rules.

A caller passes a context whose `Values` has the chart's own values, with its
`Release` and `Chart`. A library has no `values.yaml`, so the caller gives
every value the templates read. The shared helpers the templates call are
the caller's: its own `templates/_kcc.tpl` (and `_cidr.tpl`,
`hack/sync-lib.sh` copies them) and its `hfl-common` dependency.

Charts depend on it by `file://`, so it is bundled into them: no chart waits
for a release of it, though a release of `lib/` publishes it with the rest.
Bump `version` with any change, and the charts' pins with it.
