#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
variant=${1:-${VARIANT:-v2}}
deployment=${2:-${DEPLOYMENT_NAME:-loyalty}}
namespace=${3:-${NAMESPACE:-test}}
newman=${NEWMAN_BIN:-newman}
# Classroom v1 strips custom environment variables from the test subprocess.
# CI writes this non-secret URL before invoking the action.
if [[ -z ${BASE_URL:-} && -f .tools/test-base-url ]]; then
  BASE_URL=$(<.tools/test-base-url)
fi
: "${BASE_URL:?Set BASE_URL to the public Ingress URL}"
[[ $variant == v2 ]] || { echo 'This project implements v2.' >&2; exit 1; }
work=$(mktemp -d)
original=$(kubectl -n "$namespace" get deployment "$deployment" -o jsonpath='{.spec.replicas}')
restore=false
cleanup() {
  result=$?
  trap - EXIT
  if $restore; then
    kubectl -n "$namespace" scale deployment "$deployment" --replicas="$original" || true
    kubectl -n "$namespace" rollout status deployment/"$deployment" --timeout=180s || true
  fi
  rm -rf "$work"
  exit "$result"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
cp "tests/postman/environment.json" "$work/environment.json"
run_folder() {
  "$newman" run "tests/postman/collection.json" --folder "$1" \
    --environment "$work/environment.json" --export-environment "$work/next.json" \
    --env-var "baseUrl=$BASE_URL" --delay-request 100 --bail
  mv "$work/next.json" "$work/environment.json"
}
stop_service() {
  restore=true
  kubectl -n "$namespace" scale deployment "$deployment" --replicas=0
  # Wait for terminating pods: scaling alone returns before endpoints disappear.
  kubectl -n "$namespace" wait --for=delete pod -l "app.kubernetes.io/instance=$deployment" --timeout=120s
}
start_service() {
  kubectl -n "$namespace" scale deployment "$deployment" --replicas="$original"
  kubectl -n "$namespace" rollout status deployment/"$deployment" --timeout=180s
}
[[ $original -gt 0 ]] || { echo 'Deployment must initially have at least one replica.' >&2; exit 1; }
run_folder success
stop_service
run_folder step1
start_service
run_folder step2
stop_service
run_folder step3
start_service
run_folder step4
