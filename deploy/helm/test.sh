#!/usr/bin/env bash
# Render the chart in the modes CI cares about, then schema-check the YAML.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
chart="$root/deploy/helm/assemble"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

helm lint "$chart"

render() {
  local name="$1"
  shift
  helm template assemble "$chart" --namespace assemble "$@" > "$out/$name.yaml"
}

render all
render split --set mode=split
render ingress --set ingress.enabled=true --set ingress.className=public
render existing --set secrets.existingSecret=assemble-existing

python3 -c 'import yaml' 2>/dev/null || pip3 install --user pyyaml

python3 - "$out" <<'PY'
import sys
from pathlib import Path

try:
    import yaml
except ImportError:
    sys.exit("PyYAML is required")

out = Path(sys.argv[1])

def docs(name):
    text = (out / name).read_text()
    return [d for d in yaml.safe_load_all(text) if d]

def kinds(items):
    return [d["kind"] for d in items]

all_docs = docs("all.yaml")
assert kinds(all_docs).count("Deployment") == 1, kinds(all_docs)
assert kinds(all_docs).count("Service") == 1
assert "Secret" in kinds(all_docs)
assert "Ingress" not in kinds(all_docs)
dep = next(d for d in all_docs if d["kind"] == "Deployment")
container = dep["spec"]["template"]["spec"]["containers"][0]
assert container["args"] == ["all"]
assert container["securityContext"]["readOnlyRootFilesystem"] is True
assert container["securityContext"]["runAsNonRoot"] is True
assert container["securityContext"]["runAsUser"] == 65532
names = [e["name"] for e in container["env"]]
assert "GATEWAY_ACCOUNTS_BASE_URL" not in names
assert "GATEWAY_STATIONS_BASE_URL" not in names
assert "GATEWAY_BOARD_BASE_URL" not in names
assert "BOARD_ACCOUNTS_BASE_URL" not in names
assert "GATEWAY_OIDC_ISSUER" in names
assert "ACCOUNTS_DB_DSN" in names
assert "STATIONS_DB_DSN" in names
assert "BOARD_DB_DSN" in names
probes = [container[p]["httpGet"]["path"] for p in ("startupProbe", "livenessProbe", "readinessProbe")]
assert probes == ["/healthz", "/healthz", "/readyz"]
assert dep["spec"]["template"]["spec"]["automountServiceAccountToken"] is False

split = docs("split.yaml")
assert kinds(split).count("Deployment") == 5
assert kinds(split).count("Service") == 5
gw = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-gateway"))
gw_env = {e["name"]: e.get("value") for e in gw["spec"]["template"]["spec"]["containers"][0]["env"]}
assert gw_env["GATEWAY_ACCOUNTS_BASE_URL"].startswith("http://")
assert gw_env["GATEWAY_ACCOUNTS_BASE_URL"].endswith(":8080")
assert "accounts" in gw_env["GATEWAY_ACCOUNTS_BASE_URL"]
assert gw_env["GATEWAY_STATIONS_BASE_URL"].startswith("http://")
assert gw_env["GATEWAY_STATIONS_BASE_URL"].endswith(":8080")
assert "stations" in gw_env["GATEWAY_STATIONS_BASE_URL"]
assert gw_env["GATEWAY_BOARD_BASE_URL"].startswith("http://")
assert gw_env["GATEWAY_BOARD_BASE_URL"].endswith(":8080")
assert "board" in gw_env["GATEWAY_BOARD_BASE_URL"]
acc = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-accounts"))
assert acc["spec"]["template"]["spec"]["containers"][0]["args"] == ["accounts"]
st = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-stations"))
assert st["spec"]["template"]["spec"]["containers"][0]["args"] == ["stations"]
board = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-board"))
assert board["spec"]["template"]["spec"]["containers"][0]["args"] == ["board"]
board_env = {e["name"]: e.get("value") for e in board["spec"]["template"]["spec"]["containers"][0]["env"]}
assert board_env["BOARD_ACCOUNTS_BASE_URL"].startswith("http://")
assert board_env["BOARD_ACCOUNTS_BASE_URL"].endswith(":8080")
assert "accounts" in board_env["BOARD_ACCOUNTS_BASE_URL"]
mcp = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-mcp"))
assert mcp["spec"]["template"]["spec"]["containers"][0]["args"] == ["mcp"]

ing = docs("ingress.yaml")
ingress = next(d for d in ing if d["kind"] == "Ingress")
assert ingress["spec"]["ingressClassName"] == "public"
assert ingress["metadata"].get("annotations") in (None, {})
assert ingress["spec"]["rules"][0]["host"] == "assemble.example.com"

ex = docs("existing.yaml")
assert "Secret" not in kinds(ex)
dep = next(d for d in ex if d["kind"] == "Deployment")
ref = next(e for e in dep["spec"]["template"]["spec"]["containers"][0]["env"] if e["name"] == "ACCOUNTS_DB_DSN")
assert ref["valueFrom"]["secretKeyRef"]["name"] == "assemble-existing"
print("helm render checks passed")
PY

if command -v kubeconform >/dev/null 2>&1; then
  for f in "$out"/*.yaml; do
    kubeconform -strict -summary -kubernetes-version 1.31.0 "$f"
  done
else
  echo "kubeconform not installed; skipped schema check" >&2
  exit 1
fi
