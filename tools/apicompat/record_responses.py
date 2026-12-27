#!/usr/bin/env python3
"""Record real NetBox API responses for the provider's unit tests.

Creates a representative set of objects on a NetBox instance, saves the API's
response for each one, and deletes the objects again. Run it once per NetBox
release to (re-)record internal/compat_unit_tests/testdata/<series>/:

  NETBOX_VERSION=v4.7.7 NETBOX_PORT=8047 docker compose -p nb47 up -d --wait
  python3 tools/apicompat/record_responses.py --url http://localhost:8047 \\
      --out internal/compat_unit_tests/testdata

The objects cover the cases where NetBox releases differ in what they return:
renamed choice labels (interface type), removed fields (front port rear_port),
values that became nullable, generic relations (circuit termination targets and
circuit group members, from 4.2), and custom field values including a select field.

Standard library only. Only point it at a throwaway test instance: it creates
and deletes objects.
"""

import argparse
import json
import os
import random
import string
import sys
import urllib.error
import urllib.request

DEV_TOKEN = "0123456789abcdef0123456789abcdef01234567"  # throwaway test instance token, not a secret

# Host written into recorded URLs, so fixtures don't depend on where NetBox ran.
PLACEHOLDER_HOST = "http://netbox.example"


class NetBox:
    def __init__(self, url, token):
        self.url = url.rstrip("/")
        self.token = token

    def call(self, method, path, body=None):
        data = json.dumps(body).encode() if body is not None else None
        req = urllib.request.Request(self.url + path, data=data, method=method, headers={
            "Authorization": ("Bearer " if self.token.startswith("nbt_") else "Token ") + self.token,  # v2 or v1 token
            "Content-Type": "application/json",
            "Accept": "application/json",
        })
        try:
            with urllib.request.urlopen(req, timeout=60) as resp:
                raw = resp.read()
        except urllib.error.HTTPError as err:
            raise SystemExit(f"{method} {path} failed: {err.code} {err.read().decode(errors='replace')}")
        return json.loads(raw) if raw else None


def series_of(version):
    """'4.5.10-Docker-3.4.2' -> '4.5'"""
    return ".".join(version.split("-")[0].split(".")[:2])


def mac_address_fixtures(nb, create, name, device_id):
    """An interface and a VM interface with a primary MAC address (NetBox 4.2 and later)."""
    ctype = create("/api/virtualization/cluster-types/", {"name": f"{name}-mac", "slug": f"{name}-mac"})
    cluster = create("/api/virtualization/clusters/", {"name": f"{name}-mac", "type": ctype["id"]})
    vm = create("/api/virtualization/virtual-machines/", {"name": f"{name}-mac", "cluster": cluster["id"]})
    fixtures = {}
    for fixture, object_type, path, body in (
        ("interface_mac", "dcim.interface", "/api/dcim/interfaces/",
         {"device": device_id, "name": "mac0", "type": "1000base-t"}),
        ("vm_interface_mac", "virtualization.vminterface", "/api/virtualization/interfaces/",
         {"virtual_machine": vm["id"], "name": "mac0"}),
    ):
        iface = create(path, body)
        mac = create("/api/dcim/mac-addresses/", {
            "mac_address": "00:1b:44:11:3a:b7", "assigned_object_type": object_type, "assigned_object_id": iface["id"]})
        nb.call("PATCH", f"{path}{iface['id']}/", {"primary_mac_address": mac["id"]})
        fixtures[fixture] = f"{path}{iface['id']}/"
        if object_type == "dcim.interface":
            fixtures["mac_address"] = f"/api/dcim/mac-addresses/{mac['id']}/"
    return fixtures


def scope_fixtures(create, name, octet, site_id):
    """Prefixes and clusters with each kind of scope (NetBox 4.2 and later)."""
    region = create("/api/dcim/regions/", {"name": f"{name}-scope", "slug": f"{name}-scope"})
    ctype = create("/api/virtualization/cluster-types/", {"name": f"{name}-scope", "slug": f"{name}-scope"})
    fixtures = {}
    for label, scope in (("site", ("dcim.site", site_id)), ("region", ("dcim.region", region["id"]))):
        fields = {"scope_type": scope[0], "scope_id": scope[1]}
        block = 1 if label == "site" else 2
        prefix = create("/api/ipam/prefixes/", {"prefix": f"10.251.{octet}.{block * 64}/26", **fields})
        cluster = create("/api/virtualization/clusters/", {"name": f"{name}-{label}", "type": ctype["id"], **fields})
        fixtures[f"prefix_scope_{label}"] = f"/api/ipam/prefixes/{prefix['id']}/"
        fixtures[f"cluster_scope_{label}"] = f"/api/virtualization/clusters/{cluster['id']}/"
    return fixtures


def write_fixtures(nb, target, fixtures):
    os.makedirs(target, exist_ok=True)
    for fixture, path in fixtures.items():
        text = json.dumps(nb.call("GET", path), indent=2, sort_keys=True) + "\n"
        text = text.replace(nb.url, PLACEHOLDER_HOST)
        with open(os.path.join(target, fixture + ".json"), "w") as f:
            f.write(text)


def record(nb, out_dir, only=""):
    version = nb.call("GET", "/api/status/")["netbox-version"]
    series = series_of(version)
    major, minor = (int(x) for x in series.split("."))
    suffix = "".join(random.choices(string.ascii_lowercase + string.digits, k=6))
    name = f"rec-{suffix}"
    created = []  # (api path, id), deleted in reverse order

    def create(path, body):
        obj = nb.call("POST", path, body)
        created.append((path, obj["id"]))
        return obj

    try:
        tenant = create("/api/tenancy/tenants/", {"name": name, "slug": name})
        site = create("/api/dcim/sites/", {"name": name, "slug": name, "status": "active", "tenant": tenant["id"]})
        mfr = create("/api/dcim/manufacturers/", {"name": name, "slug": name})
        dtype = create("/api/dcim/device-types/", {"model": name, "slug": name, "manufacturer": mfr["id"]})
        role = create("/api/dcim/device-roles/", {"name": name, "slug": name, "color": "ff0000"})
        device = create("/api/dcim/devices/", {"name": name, "site": site["id"], "device_type": dtype["id"],
                                               "role": role["id"], "status": "active"})
        # Wireless interface: NetBox 4.4 renamed the labels of these types.
        wlan = create("/api/dcim/interfaces/", {"device": device["id"], "name": "wlan0", "type": "ieee802.11ac"})
        eth0 = create("/api/dcim/interfaces/", {"device": device["id"], "name": "eth0", "type": "1000base-t"})
        eth1 = create("/api/dcim/interfaces/", {"device": device["id"], "name": "eth1", "type": "1000base-t"})
        cable = create("/api/dcim/cables/", {
            "a_terminations": [{"object_type": "dcim.interface", "object_id": eth0["id"]}],
            "b_terminations": [{"object_type": "dcim.interface", "object_id": eth1["id"]}],
            "status": "connected",
        })
        rear = create("/api/dcim/rear-ports/", {"device": device["id"], "name": "rear1", "type": "8p8c", "positions": 1})
        # NetBox 4.5 replaced rear_port/rear_port_position with rear_ports mappings.
        if (major, minor) >= (4, 5):
            front_body = {"rear_ports": [{"position": 1, "rear_port": rear["id"], "rear_port_position": 1}]}
        else:
            front_body = {"rear_port": rear["id"], "rear_port_position": 1}
        front = create("/api/dcim/front-ports/", {"device": device["id"], "name": "front1", "type": "8p8c", **front_body})
        octet = random.randint(0, 255)
        prefix = create("/api/ipam/prefixes/", {"prefix": f"10.250.{octet}.0/24", "status": "active", "tenant": tenant["id"]})
        ip = create("/api/ipam/ip-addresses/", {"address": f"10.250.{octet}.10/24", "status": "active",
                                                "assigned_object_type": "dcim.interface", "assigned_object_id": eth0["id"]})
        vlan = create("/api/ipam/vlans/", {"vid": random.randint(2, 4094), "name": name, "status": "active"})
        # NetBox 4.3 replaced device/virtual_machine on services with a parent
        # object, and group on contacts with a list of groups.
        ctype = create("/api/virtualization/cluster-types/", {"name": name, "slug": name})
        cluster = create("/api/virtualization/clusters/", {"name": name, "type": ctype["id"]})
        vm = create("/api/virtualization/virtual-machines/", {"name": name, "cluster": cluster["id"]})
        groups = [create("/api/tenancy/contact-groups/", {"name": f"{name}-{i}", "slug": f"{name}-{i}"})["id"] for i in (1, 2)]
        service_body = {"name": name, "protocol": "tcp", "ports": [443]}
        contact_body = {"name": name, "title": "Engineer"}
        since_4_3 = {}
        if (major, minor) >= (4, 3):
            fhrp = create("/api/ipam/fhrp-groups/", {"protocol": "vrrp2", "group_id": random.randint(1, 32767), "name": name})
            device_parent = {"parent_object_type": "dcim.device", "parent_object_id": device["id"]}
            vm_parent = {"parent_object_type": "virtualization.virtualmachine", "parent_object_id": vm["id"]}
            contact_group = {"groups": groups[:1]}
            service_fhrp = create("/api/ipam/services/", {**service_body, "parent_object_type": "ipam.fhrpgroup",
                                                          "parent_object_id": fhrp["id"]})
            contact_two = create("/api/tenancy/contacts/", {**contact_body, "name": name + "-two", "groups": groups})
            since_4_3 = {"service_fhrp_group": f"/api/ipam/services/{service_fhrp['id']}/",
                         "contact_two_groups": f"/api/tenancy/contacts/{contact_two['id']}/"}
        else:
            device_parent = {"device": device["id"]}
            vm_parent = {"virtual_machine": vm["id"]}
            contact_group = {"group": groups[0]}
        service_device = create("/api/ipam/services/", {**service_body, **device_parent})
        service_vm = create("/api/ipam/services/", {**service_body, **vm_parent})
        contact = create("/api/tenancy/contacts/", {**contact_body, **contact_group})
        choice_set = create("/api/extras/custom-field-choice-sets/", {
            "name": name, "extra_choices": [["alpha", "Alpha"], ["bravo", "Bravo"]]})
        cf_select = create("/api/extras/custom-fields/", {
            "name": f"rec_select_{suffix}", "type": "select", "object_types": ["dcim.site"],
            "choice_set": choice_set["id"]})
        cf_text = create("/api/extras/custom-fields/", {
            "name": f"rec_text_{suffix}", "type": "text", "object_types": ["dcim.site"]})
        nb.call("PATCH", f"/api/dcim/sites/{site['id']}/", {"custom_fields": {
            cf_select["name"]: "alpha", cf_text["name"]: "hello"}})

        circuit_fixtures = {}
        # NetBox 4.2 replaced a circuit termination's site and provider_network,
        # and a circuit group assignment's circuit, with generic relations.
        if (major, minor) >= (4, 2):
            provider = create("/api/circuits/providers/", {"name": name, "slug": name})
            network = create("/api/circuits/provider-networks/", {"name": name, "provider": provider["id"]})
            region = create("/api/dcim/regions/", {"name": name, "slug": name})
            ctype = create("/api/circuits/circuit-types/", {"name": name, "slug": name})
            group = create("/api/circuits/circuit-groups/", {"name": name, "slug": name})
            targets = {
                "site": ("dcim.site", site),
                "provider_network": ("circuits.providernetwork", network),
                "region": ("dcim.region", region),
            }
            for target_name, (target_type, target) in targets.items():
                circuit = create("/api/circuits/circuits/", {
                    "cid": f"{name}-{target_name}", "provider": provider["id"], "type": ctype["id"], "status": "active"})
                termination = create("/api/circuits/circuit-terminations/", {
                    "circuit": circuit["id"], "term_side": "A",
                    "termination_type": target_type, "termination_id": target["id"]})
                circuit_fixtures[f"circuit_termination_{target_name}"] = \
                    f"/api/circuits/circuit-terminations/{termination['id']}/"
            vtype = create("/api/circuits/virtual-circuit-types/", {"name": name, "slug": name})
            virtual = create("/api/circuits/virtual-circuits/", {
                "cid": f"{name}-virtual", "provider_network": network["id"], "type": vtype["id"], "status": "active"})
            members = {
                "circuit": ("circuits.circuit", circuit),
                "virtual_circuit": ("circuits.virtualcircuit", virtual),
            }
            for member_name, (member_type, member) in members.items():
                assignment = create("/api/circuits/circuit-group-assignments/", {
                    "group": group["id"], "member_type": member_type, "member_id": member["id"], "priority": "primary"})
                circuit_fixtures[f"circuit_group_assignment_{member_name}"] = \
                    f"/api/circuits/circuit-group-assignments/{assignment['id']}/"

        fixtures = {
            "tenant": f"/api/tenancy/tenants/{tenant['id']}/",
            "site": f"/api/dcim/sites/{site['id']}/",
            "device": f"/api/dcim/devices/{device['id']}/",
            "interface_wireless": f"/api/dcim/interfaces/{wlan['id']}/",
            "interface_cabled": f"/api/dcim/interfaces/{eth0['id']}/",
            "cable": f"/api/dcim/cables/{cable['id']}/",
            "rear_port": f"/api/dcim/rear-ports/{rear['id']}/",
            "front_port": f"/api/dcim/front-ports/{front['id']}/",
            "prefix": f"/api/ipam/prefixes/{prefix['id']}/",
            "ip_address": f"/api/ipam/ip-addresses/{ip['id']}/",
            "vlan": f"/api/ipam/vlans/{vlan['id']}/",
            "service_device": f"/api/ipam/services/{service_device['id']}/",
            "service_virtual_machine": f"/api/ipam/services/{service_vm['id']}/",
            "contact": f"/api/tenancy/contacts/{contact['id']}/",
            **since_4_3,
            "custom_field_select": f"/api/extras/custom-fields/{cf_select['id']}/",
            **circuit_fixtures,
        }
        # NetBox 4.2 made MAC addresses objects.
        if (major, minor) >= (4, 2):
            fixtures.update(mac_address_fixtures(nb, create, name, device["id"]))
            # It also replaced the site of prefixes and clusters with a scope.
            fixtures.update(scope_fixtures(create, name, octet, site["id"]))
        fixtures = {fixture: path for fixture, path in fixtures.items() if fixture.startswith(tuple(only.split(",")))}
        target = os.path.join(out_dir, series)
        write_fixtures(nb, target, fixtures)
        if not only:
            with open(os.path.join(target, "VERSION"), "w") as f:
                f.write(version + "\n")
        print(f"Recorded {len(fixtures)} responses from NetBox {version} into {target}")
    finally:
        for path, obj_id in reversed(created):
            try:
                nb.call("DELETE", f"{path}{obj_id}/")
            except SystemExit as err:
                print(f"warning: cleanup failed: {err}", file=sys.stderr)


def main():
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--url", required=True, help="NetBox base URL, e.g. http://localhost:8047")
    parser.add_argument("--token", default=os.environ.get("NETBOX_API_TOKEN", DEV_TOKEN))
    parser.add_argument("--out", required=True, help="directory holding one sub-directory per NetBox series")
    parser.add_argument("--only", default="", metavar="PREFIXES",
                        help="record only the fixtures whose names start with one of these comma-separated prefixes, and leave VERSION alone")
    args = parser.parse_args()
    record(NetBox(args.url, args.token), args.out, args.only)


if __name__ == "__main__":
    main()
