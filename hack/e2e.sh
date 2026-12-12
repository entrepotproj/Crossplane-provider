#!/usr/bin/env bash
# End-to-end test against a Kubernetes cluster (in CI, kind). Run from the
# repository root with kubectl pointing at the cluster:
#
#   ENTREPOT_BINARY=./entrepot-server \
#   ENTREPOT_DATABASE_URL=postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable \
#   hack/e2e.sh
#
# It starts an Entrepot server on that (empty) database, installs the CRDs,
# runs the provider against the cluster, applies the examples (cluster-scoped
# and namespaced) and waits until every managed resource is Ready and
# Synced. It then checks the results through Entrepot's API, reverts an
# out-of-band change, deletes everything and checks it is gone.
set -euo pipefail

: "${ENTREPOT_BINARY:?set ENTREPOT_BINARY to an entrepot server binary}"
: "${ENTREPOT_DATABASE_URL:?set ENTREPOT_DATABASE_URL to an empty Postgres database}"
WORK=${WORK:-$(mktemp -d)}
PORT=${PORT:-18080}
URL="http://127.0.0.1:${PORT}"
TOKEN="e2e-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
TIMEOUT=${TIMEOUT:-180s}

manifests=(
  examples/cluster/repositories.yaml
  examples/cluster/ci-access.yaml
  examples/cluster/scanners.yaml
  examples/namespaced/team-repository.yaml
)
files=()
for m in "${manifests[@]}"; do files+=(-f "$m"); done

pids=()
cleanup() {
  status=$?
  if [ "$status" -ne 0 ]; then
    echo "::group::managed resources"
    kubectl get managed -A -o wide || true
    kubectl describe managed -A || true
    echo "::endgroup::"
    echo "::group::provider log (last 300 lines)"
    tail -n 300 "$WORK/provider.log" || true
    echo "::endgroup::"
    echo "::group::server log"
    cat "$WORK/server.log" || true
    echo "::endgroup::"
  fi
  kill "${pids[@]}" 2>/dev/null || true
  exit "$status"
}
trap cleanup EXIT

step() { echo; echo "--- $*"; }
api() { curl -fsS -H "Authorization: Bearer $TOKEN" "$URL/api/v1$1"; }
# eventually CMD...: retry for up to a minute.
eventually() {
  for _ in $(seq 60); do
    if "$@" >/dev/null 2>&1; then return 0; fi
    sleep 1
  done
  "$@"
}

step "Entrepot server at $URL"
mkdir -p "$WORK/data"
cat >"$WORK/config.yaml" <<EOF
server: {addr: "127.0.0.1:${PORT}", baseURL: "${URL}"}
database: {url: "${ENTREPOT_DATABASE_URL}"}
auth: {sessionSecret: "crossplane-e2e-session-secret-0123456789", bootstrapToken: "${TOKEN}"}
storage: {allowedRoots: ["${WORK}/data"], tempDir: "${WORK}"}
scan: {workers: 0}
log: {format: text, level: warn}
EOF
"$ENTREPOT_BINARY" serve -config "$WORK/config.yaml" >"$WORK/server.log" 2>&1 &
pids+=($!)
eventually curl -fsS "$URL/readyz"

step "CRDs and provider"
kubectl apply --server-side -f package/crds >/dev/null
kubectl wait --for=condition=Established --timeout=60s -f package/crds >/dev/null
go build -o "$WORK/provider" ./cmd/provider
# Out of the cluster, so it reaches the server on localhost; no webhooks.
"$WORK/provider" --debug --certs-dir= --poll=10s >"$WORK/provider.log" 2>&1 &
pids+=($!)

step "Credentials and provider configs"
creds=$(printf '{"url": "%s", "token": "%s"}' "$URL" "$TOKEN")
for ns in crossplane-system team-a; do
  kubectl create namespace "$ns" --dry-run=client -o yaml | kubectl apply -f - >/dev/null
  kubectl -n "$ns" create secret generic entrepot-creds --from-literal=credentials="$creds" \
    --dry-run=client -o yaml | kubectl apply -f - >/dev/null
done
kubectl apply -f examples/cluster/providerconfig/providerconfig.yaml \
  -f examples/namespaced/providerconfig/providerconfig.yaml \
  -f examples/namespaced/providerconfig/clusterproviderconfig.yaml

step "Examples become Ready and Synced"
kubectl apply "${files[@]}"
kubectl wait --for=condition=Ready --timeout="$TIMEOUT" "${files[@]}"
kubectl wait --for=condition=Synced --timeout="$TIMEOUT" "${files[@]}"
kubectl get managed -A

step "Entrepot has them"
api /repositories/npm | jq -e '.kind == "group" and .group.members == ["npm-internal", "npmjs"]'
api /repositories/docker-hub | jq -e '.docker.host == "hub.entrepot.example.com" and .anonymousRead'
api /repositories/pypi-team-a | jq -e '.format == "pypi"'
api /service-accounts | jq -e 'map(.username) | index("sa:ci-publisher") and index("sa:team-a-ci")'
api /scanners/clamav | jq -e '.type == "clamav" and .clamav.maxFileSizeMb == 2000 and .clamav.maxSignatureAgeHours == 48'
api /repositories/ghcr | jq -e '.scan.scanners == ["clamav", "metadefender"] and .scan.backgroundScanners == ["metadefender"]'

step "Tokens are written to connection secrets and authenticate"
for secret in crossplane-system/ci-publisher-token team-a/pypi-team-a-token; do
  tok=$(kubectl -n "${secret%/*}" get secret "${secret#*/}" -o jsonpath='{.data.token}' | base64 -d)
  [ -n "$tok" ] || { echo "no token in $secret"; exit 1; }
  curl -fsS -H "Authorization: Bearer $tok" "$URL/api/v1/me" | jq -e '.name | startswith("sa:")'
done

step "Spec changes are applied"
kubectl patch repository.repository.entrepotproj.io npm-internal --type=merge \
  -p '{"spec":{"forProvider":{"description":"Updated by Crossplane"}}}'
eventually sh -c "curl -fsS -H 'Authorization: Bearer $TOKEN' $URL/api/v1/repositories/npm-internal | jq -e '.description == \"Updated by Crossplane\"'"

step "Out-of-band changes are reverted"
# PUT takes the input fields only (not createdAt, stats, ...).
api /repositories/npm-internal |
  jq '{name, format, kind, blobStore, online, anonymousRead, hosted, description: "changed by hand"}' |
  curl -fsS -X PUT -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
    --data @- "$URL/api/v1/repositories/npm-internal" >/dev/null
eventually sh -c "curl -fsS -H 'Authorization: Bearer $TOKEN' $URL/api/v1/repositories/npm-internal | jq -e '.description == \"Updated by Crossplane\"'"

step "Deleting the managed resources deletes them in Entrepot"
kubectl delete --timeout="$TIMEOUT" "${files[@]}"
for r in npm npm-internal npmjs docker-hub pypi-team-a; do
  code=$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $TOKEN" "$URL/api/v1/repositories/$r")
  [ "$code" = 404 ] || { echo "repository $r still exists ($code)"; exit 1; }
done
api /service-accounts | jq -e 'map(.username) | (index("sa:ci-publisher") or index("sa:team-a-ci")) | not'
code=$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $TOKEN" "$URL/api/v1/scanners/clamav")
[ "$code" = 404 ] || { echo "scanner clamav still exists ($code)"; exit 1; }

echo
echo "e2e: passed"
