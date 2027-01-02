#!/usr/bin/env bash
# Check compose artifact settings, then exercise the local S3 server.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root"

python3 -c 'import yaml' 2>/dev/null || pip3 install --user pyyaml

python3 - "$root" <<'PY'
import json
import subprocess
import sys
from pathlib import Path

root = Path(sys.argv[1])

def compose_config(args):
    raw = subprocess.check_output(["docker", "compose", *args, "config", "--format", "json"], cwd=root)
    return json.loads(raw)

def env_of(cfg, service):
    env = cfg["services"][service].get("environment") or {}
    if isinstance(env, list):
        out = {}
        for item in env:
            if isinstance(item, str) and "=" in item:
                k, v = item.split("=", 1)
                out[k] = v
            elif isinstance(item, dict):
                out[item["name"]] = item.get("value")
        return out
    return {k: "" if v is None else str(v) for k, v in env.items()}

nine = {
    "ARTIFACTS_S3_ENDPOINT": "http://s3:9000",
    "ARTIFACTS_S3_BUCKET": "assemble-artifacts",
    "ARTIFACTS_S3_REGION": "us-east-1",
    "ARTIFACTS_S3_ACCESS_KEY": "assemble",
    "ARTIFACTS_S3_SECRET_KEY": "assemble-dev-secret",
    "ARTIFACTS_S3_PATH_STYLE": "true",
    "ARTIFACTS_MAX_ARTIFACT_BYTES": "10485760",
    "ARTIFACTS_MAX_TYPE_BYTES": "1048576",
    "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES": "10485760",
}

one = compose_config([])
assert "s3" in one["services"]
assert "s3-init" in one["services"]
assert one["services"]["s3"]["image"] == "ghcr.io/versity/versitygw:v1.12.0"
assemble = env_of(one, "assemble")
for name, value in nine.items():
    assert assemble.get(name) == value, (name, assemble.get(name), value)
assert assemble.get("ARTIFACTS_DB_DSN")
assert assemble.get("ARTIFACTS_LOG_LEVEL") == "info"
assert "BOARD_ARTIFACTS_BASE_URL" not in assemble

def dep_mcps_04_one_process_compose():
    # DEP-MCPS-04: one-process compose.yaml does not set MCP_STATIONS_BASE_URL.
    assert "MCP_STATIONS_BASE_URL" not in assemble, assemble.get("MCP_STATIONS_BASE_URL")

dep_mcps_04_one_process_compose()

split = compose_config(["-f", "compose.services.yaml"])
assert "s3" in split["services"]
assert "s3-init" in split["services"]
assert split["services"]["s3"]["image"] == "ghcr.io/versity/versitygw:v1.12.0"
gateway = env_of(split, "gateway")
assert gateway.get("GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES") == "10485760"
assert gateway.get("GATEWAY_ARTIFACTS_BASE_URL") == "http://artifacts:8080"
assert "artifacts" in split["services"]
board = env_of(split, "board")
assert board.get("BOARD_ARTIFACTS_BASE_URL") == "http://artifacts:8080"
assert board.get("BOARD_ACCOUNTS_BASE_URL") == "http://accounts:8080"
board_depends = split["services"]["board"].get("depends_on") or {}
assert "accounts" in board_depends, board_depends
assert board_depends["accounts"].get("condition") == "service_healthy", board_depends
assert "artifacts" in board_depends, board_depends
assert board_depends["artifacts"].get("condition") == "service_healthy", board_depends
artifacts = env_of(split, "artifacts")
for name, value in {
    "ARTIFACTS_S3_ENDPOINT": "http://s3:9000",
    "ARTIFACTS_S3_BUCKET": "assemble-artifacts",
    "ARTIFACTS_S3_REGION": "us-east-1",
    "ARTIFACTS_S3_ACCESS_KEY": "assemble",
    "ARTIFACTS_S3_SECRET_KEY": "assemble-dev-secret",
    "ARTIFACTS_S3_PATH_STYLE": "true",
    "ARTIFACTS_MAX_ARTIFACT_BYTES": "10485760",
    "ARTIFACTS_MAX_TYPE_BYTES": "1048576",
    "ARTIFACTS_LOG_LEVEL": "info",
}.items():
    assert artifacts.get(name) == value, (name, artifacts.get(name), value)
assert artifacts.get("ARTIFACTS_DB_DSN")
depends = split["services"]["artifacts"].get("depends_on") or {}
assert "s3-init" in depends, depends
for service in split["services"]:
    if service == "artifacts":
        continue
    env = env_of(split, service)
    bad = [name for name in env if name.startswith("ARTIFACTS_")]
    assert bad == [], (service, bad)

def dep_mcps_01_split_compose_stations_address():
    # DEP-MCPS-01: split Compose sets MCP_STATIONS_BASE_URL on mcp.
    mcp = env_of(split, "mcp")
    assert mcp.get("MCP_STATIONS_BASE_URL") == "http://stations:8080", mcp.get("MCP_STATIONS_BASE_URL")

def dep_mcps_06_compose_other_settings():
    # DEP-MCPS-06: other services, ports, and stations exposure stay as they were.
    for service in split["services"]:
        if service == "mcp":
            continue
        env = env_of(split, service)
        assert "MCP_STATIONS_BASE_URL" not in env, (service, env.get("MCP_STATIONS_BASE_URL"))
    mcp = env_of(split, "mcp")
    assert mcp.get("MCP_HTTP_ADDR") == ":8080"
    assert mcp.get("MCP_LOG_LEVEL") == "info"
    assert mcp.get("MCP_PUBLIC_URL") == "http://localhost:8084"
    assert "MCP_ACCOUNTS_BASE_URL" not in mcp
    assert "MCP_BOARD_BASE_URL" not in mcp
    stations_ports = split["services"]["stations"].get("ports") or []
    published = []
    for item in stations_ports:
        if isinstance(item, dict):
            published.append(str(item.get("published") or item.get("target") or ""))
        else:
            published.append(str(item))
    assert any("8082" in p for p in published), stations_ports
    mcp_ports = split["services"]["mcp"].get("ports") or []
    mcp_published = []
    for item in mcp_ports:
        if isinstance(item, dict):
            mcp_published.append(str(item.get("published") or ""))
        else:
            mcp_published.append(str(item))
    assert any("8084" in p for p in mcp_published), mcp_ports

dep_mcps_01_split_compose_stations_address()
dep_mcps_06_compose_other_settings()

print("compose config checks passed")
PY

project="assemble-s3-test-$$"
cleanup() {
  docker compose -p "$project" down -v --remove-orphans >/dev/null 2>&1 || true
  docker compose -p "$project" -f compose.services.yaml down -v --remove-orphans >/dev/null 2>&1 || true
}
trap cleanup EXIT

wait_s3_init() {
  local deadline=$((SECONDS + 90))
  local cid status
  while (( SECONDS < deadline )); do
    cid="$(docker compose -p "$project" "$@" ps -aq s3-init || true)"
    if [[ -n "$cid" ]]; then
      status="$(docker inspect -f '{{.State.Status}} {{.State.ExitCode}}' "$cid")"
      if [[ "$status" == "exited 0" ]]; then
        return 0
      fi
      if [[ "$status" == exited\ * && "$status" != "exited 0" ]]; then
        echo "s3-init failed: $status" >&2
        docker compose -p "$project" "$@" logs s3 s3-init >&2 || true
        return 1
      fi
    fi
    sleep 1
  done
  echo "s3-init did not exit 0" >&2
  docker compose -p "$project" "$@" logs s3 s3-init >&2 || true
  return 1
}

s3_roundtrip() {
  local network
  network="$(docker compose -p "$project" "$@" ps -q s3 | xargs -r docker inspect -f '{{range $k, $v := .NetworkSettings.Networks}}{{$k}}{{end}}')"
  docker run --rm -i --network "$network" python:3.12-alpine python3 - <<'PY'
import datetime
import hashlib
import hmac
import http.client
import urllib.parse

host = "s3:9000"
bucket = "assemble-artifacts"
key = "k"
body = b"hello"
access = "assemble"
secret = "assemble-dev-secret"
region = "us-east-1"

def sign(method, path, payload, query=""):
    now = datetime.datetime.now(datetime.UTC)
    amz_date = now.strftime("%Y%m%dT%H%M%SZ")
    date_stamp = now.strftime("%Y%m%d")
    payload_hash = hashlib.sha256(payload).hexdigest()
    canonical_headers = f"host:{host}\nx-amz-content-sha256:{payload_hash}\nx-amz-date:{amz_date}\n"
    signed_headers = "host;x-amz-content-sha256;x-amz-date"
    canonical = "\n".join([method, path, query, canonical_headers, signed_headers, payload_hash])
    scope = f"{date_stamp}/{region}/s3/aws4_request"
    string_to_sign = "\n".join(["AWS4-HMAC-SHA256", amz_date, scope, hashlib.sha256(canonical.encode()).hexdigest()])

    def _sign(key, msg):
        return hmac.new(key, msg.encode(), hashlib.sha256).digest()

    k_date = _sign(("AWS4" + secret).encode(), date_stamp)
    k_region = hmac.new(k_date, region.encode(), hashlib.sha256).digest()
    k_service = hmac.new(k_region, b"s3", hashlib.sha256).digest()
    k_signing = hmac.new(k_service, b"aws4_request", hashlib.sha256).digest()
    signature = hmac.new(k_signing, string_to_sign.encode(), hashlib.sha256).hexdigest()
    auth = f"AWS4-HMAC-SHA256 Credential={access}/{scope}, SignedHeaders={signed_headers}, Signature={signature}"
    return {
        "Host": host,
        "X-Amz-Date": amz_date,
        "X-Amz-Content-Sha256": payload_hash,
        "Authorization": auth,
    }

path = "/" + bucket + "/" + urllib.parse.quote(key)
conn = http.client.HTTPConnection("s3", 9000, timeout=10)
headers = sign("PUT", path, body)
headers["Content-Length"] = str(len(body))
conn.request("PUT", path, body=body, headers=headers)
resp = conn.getresponse()
resp.read()
assert resp.status == 200, resp.status
conn.close()

conn = http.client.HTTPConnection("s3", 9000, timeout=10)
headers = sign("GET", path, b"")
conn.request("GET", path, headers=headers)
resp = conn.getresponse()
got = resp.read()
assert resp.status == 200, resp.status
assert got == body, got
conn.close()
print("s3 roundtrip 200")
PY
}

run_stack() {
  local label="$1"
  shift
  docker compose -p "$project" "$@" up -d s3 s3-init
  wait_s3_init "$@"
  s3_roundtrip "$@"
  docker compose -p "$project" "$@" up s3-init
  wait_s3_init "$@"
  s3_roundtrip "$@"
  echo "$label compose s3 checks passed"
  docker compose -p "$project" "$@" down -v --remove-orphans >/dev/null
}

run_stack one
run_stack split -f compose.services.yaml
