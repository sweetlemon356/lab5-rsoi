import sys

import yaml


def require(condition, message):
    if not condition:
        raise SystemExit(f"{service}: {message}")


service = sys.argv[1]
ports = {"gateway": 8080, "reservation": 8070, "payment": 8060, "loyalty": 8050}
port = ports[service]
is_gateway = service == "gateway"

documents = list(yaml.safe_load_all(sys.stdin))
expected_kinds = {"Deployment", "Service", "Ingress"} if is_gateway else {"Deployment", "Service"}
objects = {item["kind"]: item for item in documents}
require(len(documents) == len(expected_kinds) and objects.keys() == expected_kinds,
        f"expected exactly {', '.join(sorted(expected_kinds))}")
for item in documents:
    require(item["metadata"]["name"] == service, f"unexpected {item['kind']} name")

deployment = objects["Deployment"]["spec"]
network_service = objects["Service"]["spec"]
pod = deployment["template"]
selector = deployment["selector"]["matchLabels"]
require(selector.get("app.kubernetes.io/instance") == service, "selector must identify the release")
require(network_service["selector"] == selector, "Service and Deployment selectors differ")
for item in [*documents, pod]:
    labels = item["metadata"]["labels"]
    require(all(labels.get(key) == value for key, value in selector.items()),
            "labels do not match the selectors")

require(deployment["replicas"] == 1, "expected one replica")
require(network_service["type"] == "ClusterIP", "Service must be ClusterIP")
require(not (network_service.get("externalIPs") or network_service.get("loadBalancerIP")),
        "Service must not publish external IPs")
[service_port] = network_service["ports"]
require("nodePort" not in service_port, "Service must not have a NodePort")
require(service_port["port"] == service_port["targetPort"] == port, "incorrect Service ports")

[container] = pod["spec"]["containers"]
[container_port] = container["ports"]
require(container_port["containerPort"] == port and "hostPort" not in container_port,
        "incorrect container port or unexpected hostPort")
require(not pod["spec"].get("hostNetwork"), "Pod must not use host networking")
require(pod["spec"].get("imagePullSecrets") == [{"name": "dockerhub-pull"}],
        "expected the shared Docker Hub pull Secret")
require("command" not in container and "args" not in container, "preserve the image entrypoint")
require(container["resources"] == {
    "requests": {"cpu": "100m", "memory": "64Mi"},
    "limits": {"cpu": "500m", "memory": "256Mi"},
}, "unexpected resource settings")

expected_env = {"HTTP_ADDR": f":{port}"}
oidc_config = {"configMapRef": {"name": "lab5-oidc"}}
expected_env_from = [oidc_config, {"secretRef": {"name": f"{service}-database"}}]
binary = "/service"
if is_gateway:
    expected_env = {"GATEWAY_ADDR": f":{port}"}
    for backend in ("reservation", "payment", "loyalty"):
        expected_env[f"{backend.upper()}_URL"] = f"http://{backend}:{ports[backend]}"
    expected_env_from = [oidc_config, {"secretRef": {"name": "gateway-oidc-worker", "optional": True}}]
    binary = "/gateway"

env = container["env"]
require(len(env) == len(expected_env) and {e["name"]: e["value"] for e in env} == expected_env,
        "incorrect environment variables")
require(container.get("envFrom", []) == expected_env_from, "incorrect ConfigMap or Secret reference")
require(container["readinessProbe"]["exec"]["command"] == [binary, "-healthcheck"],
        "incorrect readiness command")

if is_gateway:
    ingress = objects["Ingress"]["spec"]
    require(ingress["ingressClassName"] == "traefik", "Gateway must use Traefik")
    require(ingress["rules"] == [{
        "http": {"paths": [{
            "path": "/",
            "pathType": "Prefix",
            "backend": {"service": {"name": service, "port": {"number": port}}},
        }]},
    }], "expected a hostless / route to Gateway")

print(f"{service}: Deployment, Service, selectors, ports, env and ingress OK")
