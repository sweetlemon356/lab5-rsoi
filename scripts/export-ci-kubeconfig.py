#!/usr/bin/env python3
"""Export a dedicated namespace-scoped kubeconfig, without logging its contents."""
import base64
import json
import os
from pathlib import Path
import subprocess
import sys

output = Path(sys.argv[1] if len(sys.argv) > 1 else "/tmp/lab5-ci-kubeconfig.b64")

def read(*args):
    return json.loads(subprocess.check_output(["kubectl", *args], text=True))

cluster = read("config", "view", "--raw", "--minify", "--flatten", "-o", "json")["clusters"][0]["cluster"]
secret = read("-n", "test", "get", "secret", "github-deployer-token", "-o", "json")
if not secret.get("data", {}).get("token"):
    sys.exit("ServiceAccount token is not ready yet. Retry shortly.")
token = base64.b64decode(secret["data"]["token"]).decode()
config = {
    "apiVersion": "v1", "kind": "Config",
    "clusters": [{"name": "lab5", "cluster": cluster}],
    "users": [{"name": "github-deployer", "user": {"token": token}}],
    "contexts": [{"name": "lab5", "context": {"cluster": "lab5", "user": "github-deployer", "namespace": "test"}}],
    "current-context": "lab5",
}
# Exclusive creation prevents overwriting files or following an existing symlink.
with os.fdopen(os.open(output, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w") as file:
    file.write(base64.b64encode(json.dumps(config).encode()).decode())
print(f"Saved {output}. Paste its contents into GitHub secret KUBE_CONFIG_DATA; then delete the file.")
