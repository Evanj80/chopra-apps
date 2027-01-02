#!/usr/bin/env python3
"""Inspect a sanitized, declarative topology file. Never connects to services."""
import argparse
import json
import shutil
import sys
from pathlib import Path

SCHEMA = {
    "schema": int,
    "application": {
        "instances": int, "network": str, "published_ports": list,
        "read_only": bool, "non_root": bool, "drop_all_capabilities": bool,
        "no_new_privileges": bool, "writable_mounts": list,
        "media_mount": bool, "docker_socket": bool,
    },
    "networks": None,
    "dependencies": {
        name: {"network": str, "verified": bool}
        for name in ("plex", "radarr", "sonarr", "overseerr")
    },
    "state": {"durable_local_storage_verified": bool, "backup_verified": bool},
    "ingress": {"enabled": bool, "private_proxy_verified": bool},
}


def validate_shape(value, schema):
    if isinstance(schema, dict):
        if type(value) is not dict or set(value) != set(schema):
            raise ValueError("Unexpected or missing fields in topology")
        for key, child in schema.items():
            validate_shape(value[key], child)
    elif schema is None:
        if type(value) is not dict or not value or not set(value) <= {"isolated", "private"}:
            raise ValueError("Use only isolated or private network aliases")
        for child in value.values():
            validate_shape(child, {"internal": bool})
    elif type(value) is not schema:
        raise ValueError("Invalid topology field type")
    elif schema is list and any(type(item) is not str for item in value):
        raise ValueError("Topology lists must contain strings")


def inspect_topology(data):
    validate_shape(data, SCHEMA)
    app = data["application"]
    networks = data["networks"]
    checks = [
        ("Supported schema", data["schema"] == 1),
        ("Single application instance", app["instances"] == 1),
        ("No published backend ports", not app["published_ports"]),
        ("Read-only root filesystem", app["read_only"]),
        ("Non-root process", app["non_root"]),
        ("All capabilities dropped", app["drop_all_capabilities"]),
        ("Privilege escalation disabled", app["no_new_privileges"]),
        ("Only dedicated state is writable", app["writable_mounts"] == ["state"]),
        ("No media mount", not app["media_mount"]),
        ("No Docker socket", not app["docker_socket"]),
        ("Application network is declared and internal",
         app["network"] in networks and networks[app["network"]]["internal"]),
        ("Durable local state verified", data["state"]["durable_local_storage_verified"]),
        ("State backup verified", data["state"]["backup_verified"]),
        ("Ingress disabled or private proxy verified",
         not data["ingress"]["enabled"] or data["ingress"]["private_proxy_verified"]),
    ]
    for name, dep in data["dependencies"].items():
        checks.append((name + " network matches application", dep["network"] == app["network"]))
        checks.append((name + " capability verified", dep["verified"]))
    return checks


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("manifest", type=Path, help="Sanitized JSON topology manifest")
    args = parser.parse_args()
    try:
        with args.manifest.open(encoding="utf-8") as source:
            data = json.load(source)
        checks = inspect_topology(data)
    except (OSError, ValueError, TypeError):
        print("Cannot read a valid sanitized topology manifest.", file=sys.stderr)
        return 2
    for name, passed in checks:
        print(("PASS " if passed else "REVIEW ") + name)
    for executable in ("docker", "go", "node", "npm"):
        print("LOCAL " + executable + (": available" if shutil.which(executable) else ": absent"))
    print("Declared evidence only. No network calls or live verification performed.")
    return 0 if all(passed for _, passed in checks) else 1


if __name__ == "__main__":
    sys.exit(main())
