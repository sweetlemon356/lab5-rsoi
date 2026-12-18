#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

: "${IMAGE_TAG:?Set IMAGE_TAG to the suffix of all four service tags}"
namespace=${NAMESPACE:-test}
export HELM_DRIVER=configmap
kubectl -n "$namespace" get secret reservation-database payment-database loyalty-database dockerhub-pull >/dev/null
kubectl -n "$namespace" get configmap lab5-oidc >/dev/null

# A separate infrastructure step provisions the one database disk.
kubectl -n "$namespace" rollout status statefulset/postgres --timeout=120s
for service in reservation payment loyalty gateway; do
  helm upgrade --install "$service" charts/service -n "$namespace" \
    -f "deploy/values/$service.yaml" --set-string "image.tag=$service-$IMAGE_TAG" \
    --wait --timeout 5m
done
kubectl -n "$namespace" get pods,services,ingress
