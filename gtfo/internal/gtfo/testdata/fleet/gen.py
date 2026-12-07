#!/usr/bin/env python3
# Copyright 2026 High Five Labs
# SPDX-License-Identifier: Apache-2.0
"""Writes the fleet fixture: raw format-4 states of one root module
(app-stack), five instances, as `terraform apply` would record them.

Every attribute the provider schema declares is present (null, [] or the
provider's value), so the states have the shape a real apply leaves. The
show -json forms are made from these by the tools themselves (README.md).

    python3 gen.py google-provider-schema.json
"""
import json
import sys

SCHEMA = json.load(open(sys.argv[1]))
TYPES = SCHEMA["provider_schemas"]["registry.terraform.io/hashicorp/google"]["resource_schemas"]

SOURCE = "git::https://git.example.com/platform/app-stack.git"

# name, project, region, region short name, environment, CIDR, versioning,
# ingress rules (for_each), egress routes (count), CI account (count 0/1),
# the module's ref, the tool that wrote it.
FLEET = [
    dict(code="alpha", project="acme-pay-prod", region="us-east4", short="use4", env="prod", cidr="10.4.0.0/20",
         versioning=True, ingress=["https", "ssh"], egress=2, ci=True, ref="v1.4.0", tool="terraform", ula="fd20:a1:1"),
    dict(code="bravo", project="acme-pay-prod", region="us-central1", short="usc1", env="prod", cidr="10.8.0.0/20",
         versioning=False, ingress=["https"], egress=1, ci=False, ref="v1.4.0", tool="opentofu", ula="fd20:b2:2"),
    dict(code="charlie", project="acme-pay-stg", region="europe-west1", short="euw1", env="staging", cidr="10.12.0.0/20",
         versioning=True, ingress=["https", "ssh"], egress=3, ci=True, ref="v1.4.0", tool="terraform", ula="fd20:c3:3"),
    dict(code="delta", project="acme-pay-stg", region="us-east1", short="use1", env="staging", cidr="10.16.0.0/20",
         versioning=True, ingress=["https"], egress=2, ci=False, ref="v1.4.0", tool="opentofu", ula="fd20:d4:4"),
    # The module before ingress rules existed.
    dict(code="echo", project="acme-pay-prod", region="asia-southeast1", short="asse1", env="prod", cidr="10.20.0.0/20",
         versioning=True, ingress=None, egress=1, ci=False, ref="v1.3.0", tool="terraform", ula="fd20:e5:5"),
]

RULES = {
    "https": dict(ports=["443"], source_ranges=["0.0.0.0/0"]),
    "ssh": dict(ports=["22"], source_ranges=["35.235.240.0/20"]),
}
EGRESS = ["10.100.0.0/16", "10.101.0.0/16", "10.102.0.0/16"]
API = "https://www.googleapis.com/compute/v1/"


def blank(t):
    """Every attribute of a type as an apply leaves it unset."""
    b = TYPES[t]["block"]
    out = {}
    for k, a in b.get("attributes", {}).items():
        out[k] = None
        if a.get("type") == "bool" and a.get("optional") and not a.get("computed"):
            out[k] = None
    for k, bt in b.get("block_types", {}).items():
        out[k] = None if bt["nesting_mode"] == "single" else []
    return out


def attrs(t, **kv):
    a = blank(t)
    for k, v in kv.items():
        if k not in a:
            raise SystemExit(f"{t} has no attribute {k}")
        a[k] = v
    return a


def instance(t, attributes, index=None, deps=()):
    i = {"schema_version": TYPES[t]["version"], "attributes": attributes, "sensitive_attributes": [], "private": "bnVsbA=="}
    if index is not None:
        i["index_key"] = index
    if deps:
        i["dependencies"] = list(deps)
    return i


def state(f, n):
    p, code, region = f["project"], f["code"], f["region"]
    host = "registry.opentofu.org" if f["tool"] == "opentofu" else "registry.terraform.io"
    prov = f'provider["{host}/hashicorp/google"]'
    net = f"{code}-vpc"
    net_link = f"{API}projects/{p}/global/networks/{net}"
    sub = f"{code}-{f['short']}"
    res = []

    def resource(t, name, instances):
        res.append({"mode": "managed", "type": t, "name": name, "provider": prov, "instances": instances})

    resource("google_compute_network", "vpc", [instance("google_compute_network", attrs(
        "google_compute_network", name=net, project=p, routing_mode="REGIONAL", mtu=1460,
        auto_create_subnetworks=False, delete_default_routes_on_create=False, description="",
        enable_ula_internal_ipv6=True, internal_ipv6_range=f"{f['ula']}::/48",
        bgp_best_path_selection_mode="LEGACY", bgp_always_compare_med=False, bgp_inter_region_cost="",
        network_firewall_policy_enforcement_order="AFTER_CLASSIC_FIREWALL", gateway_ipv4="",
        id=f"projects/{p}/global/networks/{net}", self_link=net_link,
        numeric_id=str(4000000000000000000 + n), network_id=str(4000000000000000000 + n)))])
    resource("google_compute_subnetwork", "main", [instance("google_compute_subnetwork", attrs(
        "google_compute_subnetwork", name=sub, project=p, region=region, network=net_link,
        ip_cidr_range=f["cidr"], description=f"{code} subnet in {region}", private_ip_google_access=True,
        private_ipv6_google_access="DISABLE_GOOGLE_ACCESS", purpose="PRIVATE", stack_type="IPV4_ONLY",
        gateway_address=f["cidr"].replace(".0/20", ".1"), fingerprint=f"fp{n}ab12cd34=",
        creation_timestamp=f"2026-0{n + 1}-11T09:00:00.000-07:00", subnetwork_id=5000 + n,
        id=f"projects/{p}/regions/{region}/subnetworks/{sub}",
        self_link=f"{API}projects/{p}/regions/{region}/subnetworks/{sub}"),
        deps=["google_compute_network.vpc"])])
    bucket = f"{p}-{code}-{f['short']}-assets"
    labels = {"team": "payments", "env": f["env"]}
    eff = dict(labels, **{"goog-terraform-provisioned": "true"})
    resource("google_storage_bucket", "assets", [instance("google_storage_bucket", attrs(
        "google_storage_bucket", name=bucket, project=p, location="US", storage_class="STANDARD",
        uniform_bucket_level_access=True, public_access_prevention="enforced", force_destroy=False,
        versioning=[{"enabled": f["versioning"]}], labels=labels, effective_labels=eff, terraform_labels=eff,
        rpo="DEFAULT", id=bucket, self_link=f"https://www.googleapis.com/storage/v1/b/{bucket}",
        url=f"gs://{bucket}", project_number=str(800000000000 + n),
        time_created=f"2026-0{n + 1}-11T16:00:00.000Z", updated=f"2026-0{n + 1}-11T16:00:00.000Z"))])
    if f["ingress"] is not None:
        resource("google_compute_firewall", "ingress", [instance("google_compute_firewall", attrs(
            "google_compute_firewall", name=f"{code}-allow-{k}", project=p, network=net_link, direction="INGRESS",
            priority=1000, disabled=False, description="",
            allow=[{"protocol": "tcp", "ports": RULES[k]["ports"]}], source_ranges=RULES[k]["source_ranges"],
            destination_ranges=[], enable_logging=None,
            creation_timestamp=f"2026-0{n + 1}-11T09:05:00.000-07:00", firewall_id=str(6000 + n),
            id=f"projects/{p}/global/firewalls/{code}-allow-{k}",
            self_link=f"{API}projects/{p}/global/firewalls/{code}-allow-{k}"),
            index=k, deps=["google_compute_network.vpc"]) for k in f["ingress"]])
    resource("google_compute_route", "egress", [instance("google_compute_route", attrs(
        "google_compute_route", name=f"{code}-egress-{i}", project=p, network=net_link, dest_range=EGRESS[i],
        next_hop_gateway=f"{API}projects/{p}/global/gateways/default-internet-gateway", priority=900,
        description="", tags=[], next_hop_ip="", next_hop_network="",
        id=f"projects/{p}/global/routes/{code}-egress-{i}",
        self_link=f"{API}projects/{p}/global/routes/{code}-egress-{i}"),
        index=i, deps=["google_compute_network.vpc"]) for i in range(f["egress"])])
    if f["ci"]:
        email = f"{code}-ci@{p}.iam.gserviceaccount.com"
        resource("google_service_account", "ci", [instance("google_service_account", attrs(
            "google_service_account", account_id=f"{code}-ci", project=p,
            display_name=f"CI for {code} in {f['env']}", description="", disabled=False, email=email,
            member=f"serviceAccount:{email}", name=f"projects/{p}/serviceAccounts/{email}",
            unique_id=str(100000000000000000000 + n), id=f"projects/{p}/serviceAccounts/{email}"), index=0)])
    return {"version": 4, "terraform_version": "1.13.11" if f["tool"] == "opentofu" else "1.5.4",
            "serial": 3 + n, "lineage": f"fleet-{code}", "outputs": {}, "resources": res, "check_results": None}


for n, f in enumerate(FLEET):
    with open(f"{f['code']}.tfstate", "w") as fh:
        json.dump(state(f, n), fh, indent=2)
        fh.write("\n")
manifest = ["# The fleet: every state of the app-stack root module, with the module's", "# source and ref.", "instances:"]
for f in FLEET:
    st = f"{f['code']}.tfstate"
    if f["code"] == "charlie":
        st = "charlie.terraform-1.5.4.show.json"
    if f["code"] == "delta":
        st = "delta.opentofu-1.13.11.show.json"
    manifest += [f"  - name: {f['code']}", f"    state: {st}", f"    source: {SOURCE}?ref={f['ref']}", f"    environment: {f['env']}"]
with open("fleet.yaml", "w") as fh:
    fh.write("\n".join(manifest) + "\n")
