#!/usr/bin/env python3
"""Bootstrap database Secrets without replacing previously issued passwords."""

import base64
import json
import secrets
import subprocess
import sys

namespace = sys.argv[1] if len(sys.argv) > 1 else "test"
services = ("reservation", "payment", "loyalty")


def kubectl(*args, **kwargs):
    return subprocess.run(["kubectl", "-n", namespace, *args], check=True, text=True, **kwargs)


def get(kind, name):
    result = kubectl("get", kind, name, "--ignore-not-found", "-o", "json", capture_output=True)
    return json.loads(result.stdout) if result.stdout else None


def create(name, data):
    body = {
        "apiVersion": "v1",
        "kind": "Secret",
        "metadata": {"name": name, "namespace": namespace},
        "type": "Opaque",
        "stringData": data,
    }
    kubectl("create", "-f", "-", input=json.dumps(body))


def password():
    return secrets.token_urlsafe(32)


credentials = get("secret", "postgres-credentials")
existing = {service: get("secret", service + "-database") for service in services}
if credentials is None:
    if any(existing.values()) or get("pvc", "data-postgres-0"):
        sys.exit("Restore postgres-credentials before reusing existing database data or Secrets.")
    create("postgres-credentials", {
        "POSTGRES_USER": "postgres",
        "POSTGRES_DB": "postgres",
        "POSTGRES_PASSWORD": password(),
        **{service.upper() + "_PASSWORD": password() for service in services},
    })
    credentials = get("secret", "postgres-credentials")

for service in services:
    value = base64.b64decode(credentials["data"][service.upper() + "_PASSWORD"]).decode()
    url = f"postgres://{service}_service:{value}@postgres:5432/{service}?sslmode=disable"
    current = existing[service]
    if current is None:
        create(service + "-database", {"DATABASE_URL": url})
    elif base64.b64decode(current["data"].get("DATABASE_URL", "")).decode() != url:
        sys.exit(f"{service}-database does not match postgres-credentials.")
