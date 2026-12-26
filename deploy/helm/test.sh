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
render split-ingress --set mode=split --set ingress.enabled=true
render disabled --set mcp.enabled=false
render disabled-split --set mode=split --set mcp.enabled=false
render disabled-ingress --set ingress.enabled=true --set mcp.enabled=false
render derived \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=app.example.com \
  --set ingress.hosts[0].paths[0].path=/ \
  --set ingress.hosts[0].paths[0].pathType=Prefix
render explicit \
  --set mcp.publicURL=https://mcp.example.com/mcp \
  --set mcp.issuer=https://login.example.com \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=app.example.com
render issuer --set all.env.GATEWAY_OIDC_ISSUER=https://idp.example.com
render split-issuer --set mode=split --set services.gateway.env.GATEWAY_OIDC_ISSUER=https://idp.example.com
render env-override --set all.env.MCP_PUBLIC_URL=https://custom.example.com/mcp
render port --set mcp.port=9094 --set ingress.enabled=true
mkdir -p "$out/values"
cat > "$out/values/two-hosts.yaml" <<'YAML'
ingress:
  enabled: true
  hosts:
    - host: assemble.example.com
      paths:
        - path: /mcp
          pathType: Exact
        - path: /
          pathType: Prefix
    - host: files.example.com
      paths:
        - path: /
          pathType: Prefix
YAML
render two-hosts -f "$out/values/two-hosts.yaml"
render service-name --set mode=split --set ingress.enabled=true --set ingress.serviceName=custom-gateway
render artifacts-endpoint --set artifacts.s3.endpoint=https://s3.example.com
render artifacts-limit --set artifacts.limits.maxArtifactBytes=20971520
render artifacts-override --set-string all.env.ARTIFACTS_MAX_ARTIFACT_BYTES=4096 --set-string all.env.GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES=8192
render split-artifacts --set mode=split --set services.artifacts.args[0]=artifacts
mkdir -p "$out/values"
cat > "$out/values/split-artifacts.yaml" <<'YAML'
mode: split
services:
  artifacts:
    args:
      - artifacts
YAML
render split-artifacts-file -f "$out/values/split-artifacts.yaml"
render split-artifacts-port --set mode=split --set services.artifacts.service.port=9090
render split-board-artifacts-override --set mode=split --set-string services.board.env.BOARD_ARTIFACTS_BASE_URL=http://artifacts.example.com:9000
cat > "$out/values/split-no-artifacts.yaml" <<'YAML'
mode: split
services:
  artifacts: null
YAML
render split-no-artifacts -f "$out/values/split-no-artifacts.yaml"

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

def env_map(container):
    names = [e["name"] for e in container.get("env") or []]
    assert len(names) == len(set(names)), names
    out = {}
    for e in container["env"]:
        if "value" in e:
            out[e["name"]] = e["value"]
        else:
            out[e["name"]] = e
    return out

def deployment(items, suffix):
    return next(d for d in items if d["kind"] == "Deployment" and d["metadata"]["name"].endswith(suffix))

def assert_no_mcp(items):
    for d in items:
        kind = d["kind"]
        if kind == "Deployment":
            assert not d["metadata"]["name"].endswith("-mcp"), d["metadata"]["name"]
            for c in d["spec"]["template"]["spec"]["containers"]:
                for e in c.get("env") or []:
                    assert not e["name"].startswith("MCP_"), e["name"]
                for p in c.get("ports") or []:
                    assert p.get("name") != "mcp"
        elif kind == "Service":
            assert not d["metadata"]["name"].endswith("-mcp"), d["metadata"]["name"]
            for p in d["spec"]["ports"]:
                assert p.get("name") != "mcp"
        elif kind == "Ingress":
            for rule in d["spec"]["rules"]:
                for path in rule["http"]["paths"]:
                    assert path["path"] != "/mcp"
                    assert "oauth-protected-resource" not in path["path"]
        elif kind == "Secret":
            assert "MCP_DB_DSN" not in (d.get("stringData") or {})

def assert_mcp_ingress(ingress, service, port=8084):
    for rule in ingress["spec"]["rules"]:
        paths = rule["http"]["paths"]
        got = [p["path"] for p in paths]
        assert got[0] == "/.well-known/oauth-protected-resource", got
        assert "/mcp" in got
        mcp = next(p for p in paths if p["path"] == "/mcp")
        meta = paths[0]
        assert mcp["pathType"] == "Prefix"
        assert meta["pathType"] == "Prefix"
        assert got.index("/mcp") < got.index("/"), got
        for p in (mcp, meta):
            assert p["backend"]["service"]["name"] == service
            assert p["backend"]["service"]["port"]["number"] == port
        root = next(p for p in paths if p["path"] == "/")
        assert root["pathType"] == "Prefix"
        assert sum(1 for p in paths if p["path"] == "/mcp") == 1
        assert sum(1 for p in paths if p["path"] == "/.well-known/oauth-protected-resource") == 1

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
assert "GATEWAY_ARTIFACTS_BASE_URL" not in names
assert "BOARD_ACCOUNTS_BASE_URL" not in names
assert "BOARD_ARTIFACTS_BASE_URL" not in names
assert "GATEWAY_OIDC_ISSUER" in names
assert "ACCOUNTS_DB_DSN" in names
assert "STATIONS_DB_DSN" in names
assert "BOARD_DB_DSN" in names
probes = [container[p]["httpGet"]["path"] for p in ("startupProbe", "livenessProbe", "readinessProbe")]
assert probes == ["/healthz", "/healthz", "/readyz"]
for probe in ("startupProbe", "livenessProbe", "readinessProbe"):
    assert container[probe]["httpGet"]["port"] == "http"
assert dep["spec"]["template"]["spec"]["automountServiceAccountToken"] is False
all_env = env_map(container)
assert all_env["MCP_PUBLIC_URL"] == "https://assemble.example.com/mcp"
assert all_env["MCP_HTTP_ADDR"] == ":8084"
assert all_env["MCP_OIDC_ISSUER"] == "https://auth.example.com"
assert all_env["MCP_LOG_LEVEL"] == "info"
assert "MCP_ACCOUNTS_BASE_URL" not in all_env
assert "MCP_BOARD_BASE_URL" not in all_env
assert all_env["MCP_DB_DSN"]["valueFrom"]["secretKeyRef"]["key"] == "MCP_DB_DSN"
cports = {p["name"]: p["containerPort"] for p in container["ports"]}
assert cports == {"http": 8080, "mcp": 8084}
svc = next(d for d in all_docs if d["kind"] == "Service")
sports = {p["name"]: p for p in svc["spec"]["ports"]}
assert sports["http"]["port"] == 8080
assert sports["http"]["targetPort"] == "http"
assert sports["mcp"]["port"] == 8084
assert sports["mcp"]["targetPort"] == "mcp"
secret = next(d for d in all_docs if d["kind"] == "Secret")
assert secret["stringData"]["MCP_DB_DSN"] == ""

split = docs("split.yaml")
assert kinds(split).count("Deployment") == 6
assert kinds(split).count("Service") == 6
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
assert gw_env["GATEWAY_ARTIFACTS_BASE_URL"].startswith("http://")
assert gw_env["GATEWAY_ARTIFACTS_BASE_URL"].endswith(":8080")
assert "artifacts" in gw_env["GATEWAY_ARTIFACTS_BASE_URL"]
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
assert board_env["BOARD_ARTIFACTS_BASE_URL"].startswith("http://")
assert board_env["BOARD_ARTIFACTS_BASE_URL"].endswith(":8080")
assert "artifacts" in board_env["BOARD_ARTIFACTS_BASE_URL"]
mcp = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-mcp"))
mcp_c = mcp["spec"]["template"]["spec"]["containers"][0]
assert mcp_c["args"] == ["mcp"]
mcp_env = env_map(mcp_c)
assert mcp_env["MCP_PUBLIC_URL"] == "https://assemble.example.com/mcp"
assert mcp_env["MCP_HTTP_ADDR"] == ":8084"
assert mcp_env["MCP_OIDC_ISSUER"] == "https://auth.example.com"
assert mcp_env["MCP_ACCOUNTS_BASE_URL"].startswith("http://")
assert mcp_env["MCP_ACCOUNTS_BASE_URL"].endswith(":8080")
assert "accounts" in mcp_env["MCP_ACCOUNTS_BASE_URL"]
assert mcp_env["MCP_BOARD_BASE_URL"].startswith("http://")
assert mcp_env["MCP_BOARD_BASE_URL"].endswith(":8080")
assert "board" in mcp_env["MCP_BOARD_BASE_URL"]
assert mcp_env["MCP_DB_DSN"]["valueFrom"]["secretKeyRef"]["key"] == "MCP_DB_DSN"
assert mcp_c["ports"][0]["name"] == "http"
assert mcp_c["ports"][0]["containerPort"] == 8084
for probe in ("startupProbe", "livenessProbe", "readinessProbe"):
    assert mcp_c[probe]["httpGet"]["port"] == "http"
mcp_svc = next(d for d in split if d["kind"] == "Service" and d["metadata"]["name"].endswith("-mcp"))
assert mcp_svc["spec"]["ports"][0]["port"] == 8084
assert mcp_svc["spec"]["ports"][0]["targetPort"] == "http"

ing = docs("ingress.yaml")
ingress = next(d for d in ing if d["kind"] == "Ingress")
assert ingress["spec"]["ingressClassName"] == "public"
assert ingress["metadata"].get("annotations") in (None, {})
assert ingress["spec"]["rules"][0]["host"] == "assemble.example.com"
assert_mcp_ingress(ingress, "assemble")
root = ingress["spec"]["rules"][0]["http"]["paths"][-1]
assert root["path"] == "/"
assert root["backend"]["service"]["name"] == "assemble"
assert root["backend"]["service"]["port"]["number"] == 8080

sing = next(d for d in docs("split-ingress.yaml") if d["kind"] == "Ingress")
assert_mcp_ingress(sing, "assemble-mcp")
sroot = sing["spec"]["rules"][0]["http"]["paths"][-1]
assert sroot["path"] == "/"
assert sroot["backend"]["service"]["name"] == "assemble-gateway"
assert sroot["backend"]["service"]["port"]["number"] == 8080

assert_no_mcp(docs("disabled.yaml"))
assert kinds(docs("disabled.yaml")).count("Deployment") == 1
assert kinds(docs("disabled.yaml")).count("Service") == 1
disabled_split = docs("disabled-split.yaml")
assert_no_mcp(disabled_split)
assert kinds(disabled_split).count("Deployment") == 5
assert kinds(disabled_split).count("Service") == 5
disabled_ing = next(d for d in docs("disabled-ingress.yaml") if d["kind"] == "Ingress")
assert [p["path"] for p in disabled_ing["spec"]["rules"][0]["http"]["paths"]] == ["/"]
assert disabled_ing["spec"]["rules"][0]["http"]["paths"][0]["backend"]["service"]["name"] == "assemble"
assert disabled_ing["spec"]["rules"][0]["http"]["paths"][0]["backend"]["service"]["port"]["number"] == 8080
assert_no_mcp(docs("disabled-ingress.yaml"))

derived = docs("derived.yaml")
derived_env = env_map(next(d for d in derived if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert derived_env["MCP_PUBLIC_URL"] == "https://app.example.com/mcp"
derived_ing = next(d for d in derived if d["kind"] == "Ingress")
assert derived_ing["spec"]["rules"][0]["host"] == "app.example.com"
assert_mcp_ingress(derived_ing, "assemble")

explicit = docs("explicit.yaml")
explicit_env = env_map(next(d for d in explicit if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert explicit_env["MCP_PUBLIC_URL"] == "https://mcp.example.com/mcp"
assert explicit_env["MCP_OIDC_ISSUER"] == "https://login.example.com"

issuer = docs("issuer.yaml")
issuer_env = env_map(next(d for d in issuer if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert issuer_env["GATEWAY_OIDC_ISSUER"] == "https://idp.example.com"
assert issuer_env["MCP_OIDC_ISSUER"] == "https://idp.example.com"

split_issuer = env_map(deployment(docs("split-issuer.yaml"), "-mcp")["spec"]["template"]["spec"]["containers"][0])
assert split_issuer["MCP_OIDC_ISSUER"] == "https://idp.example.com"

override = env_map(next(d for d in docs("env-override.yaml") if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert override["MCP_PUBLIC_URL"] == "https://custom.example.com/mcp"

port_docs = docs("port.yaml")
port_c = next(d for d in port_docs if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0]
assert env_map(port_c)["MCP_HTTP_ADDR"] == ":9094"
assert {p["name"]: p["containerPort"] for p in port_c["ports"]}["mcp"] == 9094
assert next(p["port"] for p in next(d for d in port_docs if d["kind"] == "Service")["spec"]["ports"] if p["name"] == "mcp") == 9094
assert_mcp_ingress(next(d for d in port_docs if d["kind"] == "Ingress"), "assemble", port=9094)

two = next(d for d in docs("two-hosts.yaml") if d["kind"] == "Ingress")
assert [r["host"] for r in two["spec"]["rules"]] == ["assemble.example.com", "files.example.com"]
assert_mcp_ingress(two, "assemble")
assert [p["path"] for p in two["spec"]["rules"][0]["http"]["paths"]] == [
    "/.well-known/oauth-protected-resource",
    "/mcp",
    "/",
]

named = next(d for d in docs("service-name.yaml") if d["kind"] == "Ingress")
assert_mcp_ingress(named, "assemble-mcp")
named_root = named["spec"]["rules"][0]["http"]["paths"][-1]
assert named_root["path"] == "/"
assert named_root["backend"]["service"]["name"] == "custom-gateway"
assert named_root["backend"]["service"]["port"]["number"] == 8080

ex = docs("existing.yaml")
assert "Secret" not in kinds(ex)
dep = next(d for d in ex if d["kind"] == "Deployment")
ref = next(e for e in dep["spec"]["template"]["spec"]["containers"][0]["env"] if e["name"] == "ACCOUNTS_DB_DSN")
assert ref["valueFrom"]["secretKeyRef"]["name"] == "assemble-existing"
mcp_ref = next(e for e in dep["spec"]["template"]["spec"]["containers"][0]["env"] if e["name"] == "MCP_DB_DSN")
assert mcp_ref["valueFrom"]["secretKeyRef"]["name"] == "assemble-existing"
assert mcp_ref["valueFrom"]["secretKeyRef"]["key"] == "MCP_DB_DSN"

plain_all = [
    "ARTIFACTS_S3_ENDPOINT",
    "ARTIFACTS_S3_BUCKET",
    "ARTIFACTS_S3_REGION",
    "ARTIFACTS_S3_PATH_STYLE",
    "ARTIFACTS_MAX_ARTIFACT_BYTES",
    "ARTIFACTS_MAX_TYPE_BYTES",
    "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES",
]
cred_keys = ["ARTIFACTS_S3_ACCESS_KEY", "ARTIFACTS_S3_SECRET_KEY"]
baseline_all = [
    "ACCOUNTS_LOG_LEVEL", "ACCOUNTS_SESSION_TTL", "GATEWAY_HTTP_ADDR", "GATEWAY_LOG_LEVEL",
    "GATEWAY_OIDC_CLIENT_ID", "GATEWAY_OIDC_ISSUER", "GATEWAY_OIDC_REDIRECT_URL",
    "GATEWAY_SESSION_SECURE", "STATIONS_LOG_LEVEL", "MCP_HTTP_ADDR", "MCP_LOG_LEVEL",
    "MCP_PUBLIC_URL", "MCP_OIDC_ISSUER", "GATEWAY_OIDC_CLIENT_SECRET", "GATEWAY_SESSION_SECRET",
    "ACCOUNTS_DB_DSN", "STATIONS_DB_DSN", "BOARD_DB_DSN", "MCP_DB_DSN",
    "ARTIFACTS_DB_DSN", "ARTIFACTS_LOG_LEVEL",
]
baseline_gateway = [
    "GATEWAY_HTTP_ADDR", "GATEWAY_LOG_LEVEL", "GATEWAY_OIDC_CLIENT_ID", "GATEWAY_OIDC_ISSUER",
    "GATEWAY_OIDC_REDIRECT_URL", "GATEWAY_SESSION_SECURE", "GATEWAY_ACCOUNTS_BASE_URL",
    "GATEWAY_STATIONS_BASE_URL", "GATEWAY_BOARD_BASE_URL", "GATEWAY_OIDC_CLIENT_SECRET",
    "GATEWAY_SESSION_SECRET",
]

def assert_plain(env, name, value):
    assert env[name] == value, (name, env.get(name), value)
    assert isinstance(env[name], str), (name, type(env[name]), env[name])

def assert_cred(env, name, secret, optional=True):
    ref = env[name]["valueFrom"]["secretKeyRef"]
    assert ref["name"] == secret, ref
    assert ref["key"] == name, ref
    if optional:
        assert ref.get("optional") is True, ref
    else:
        assert "optional" not in ref, ref
    assert "value" not in env[name]

def assert_digits(value):
    assert isinstance(value, str) and value.isdigit(), value
    assert "e+" not in value.lower() and "." not in value

all_env = env_map(next(d for d in docs("all.yaml") if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
for name in baseline_all:
    assert name in all_env, name
assert_plain(all_env, "ARTIFACTS_S3_ENDPOINT", "")
assert_plain(all_env, "ARTIFACTS_S3_BUCKET", "assemble-artifacts")
assert_plain(all_env, "ARTIFACTS_S3_REGION", "us-east-1")
assert_plain(all_env, "ARTIFACTS_S3_PATH_STYLE", "true")
assert_plain(all_env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "10485760")
assert_plain(all_env, "ARTIFACTS_MAX_TYPE_BYTES", "1048576")
assert_plain(all_env, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES", "10485760")
assert_digits(all_env["ARTIFACTS_MAX_ARTIFACT_BYTES"])
assert_digits(all_env["ARTIFACTS_MAX_TYPE_BYTES"])
assert_digits(all_env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"])
assert all_env["ARTIFACTS_MAX_ARTIFACT_BYTES"] == all_env["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"]
for key in cred_keys:
    assert_cred(all_env, key, "assemble")
    assert all_env[key]["valueFrom"]["secretKeyRef"].get("optional") is True
secret = next(d for d in docs("all.yaml") if d["kind"] == "Secret")
assert secret["stringData"]["ARTIFACTS_S3_ACCESS_KEY"] == ""
assert secret["stringData"]["ARTIFACTS_S3_SECRET_KEY"] == ""
for key in ["GATEWAY_OIDC_CLIENT_SECRET", "GATEWAY_SESSION_SECRET", "ACCOUNTS_DB_DSN", "STATIONS_DB_DSN", "BOARD_DB_DSN", "MCP_DB_DSN", "ARTIFACTS_DB_DSN"]:
    assert key in secret["stringData"]
    ref = all_env[key]["valueFrom"]["secretKeyRef"]
    assert "optional" not in ref, (key, ref)

endpoint_env = env_map(next(d for d in docs("artifacts-endpoint.yaml") if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert_plain(endpoint_env, "ARTIFACTS_S3_ENDPOINT", "https://s3.example.com")
assert_plain(endpoint_env, "ARTIFACTS_S3_BUCKET", "assemble-artifacts")
assert_plain(endpoint_env, "ARTIFACTS_S3_REGION", "us-east-1")
assert_plain(endpoint_env, "ARTIFACTS_S3_PATH_STYLE", "true")
assert_plain(endpoint_env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "10485760")
assert_plain(endpoint_env, "ARTIFACTS_MAX_TYPE_BYTES", "1048576")
assert_plain(endpoint_env, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES", "10485760")

limit_env = env_map(next(d for d in docs("artifacts-limit.yaml") if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert_plain(limit_env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "20971520")
assert_plain(limit_env, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES", "20971520")
assert_digits(limit_env["ARTIFACTS_MAX_ARTIFACT_BYTES"])

override_env = env_map(next(d for d in docs("artifacts-override.yaml") if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0])
assert_plain(override_env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "4096")
assert_plain(override_env, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES", "8192")
assert [e["name"] for e in next(d for d in docs("artifacts-override.yaml") if d["kind"] == "Deployment")["spec"]["template"]["spec"]["containers"][0]["env"]].count("ARTIFACTS_MAX_ARTIFACT_BYTES") == 1

split = docs("split.yaml")
gw = next(d for d in split if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-gateway"))
gw_map = env_map(gw["spec"]["template"]["spec"]["containers"][0])
assert_plain(gw_map, "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES", "10485760")
assert_digits(gw_map["GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES"])
for name in baseline_gateway:
    assert name in gw_map, name
for d in split:
    if d["kind"] != "Deployment":
        continue
    env = env_map(d["spec"]["template"]["spec"]["containers"][0])
    artifacts_names = [n for n in env if n.startswith("ARTIFACTS_")]
    if d["metadata"]["name"].endswith("-artifacts"):
        assert "ARTIFACTS_DB_DSN" in env
        assert env["ARTIFACTS_DB_DSN"]["valueFrom"]["secretKeyRef"]["key"] == "ARTIFACTS_DB_DSN"
        assert "GATEWAY_ARTIFACTS_BASE_URL" not in env
        assert "BOARD_ARTIFACTS_BASE_URL" not in env
    elif d["metadata"]["name"].endswith("-gateway"):
        assert artifacts_names == [], artifacts_names
        assert env["GATEWAY_ARTIFACTS_BASE_URL"].startswith("http://")
        assert "artifacts" in env["GATEWAY_ARTIFACTS_BASE_URL"]
        assert "BOARD_ARTIFACTS_BASE_URL" not in env
    else:
        assert artifacts_names == [], (d["metadata"]["name"], artifacts_names)
        assert "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES" not in env
        assert "GATEWAY_ARTIFACTS_BASE_URL" not in env
        if d["metadata"]["name"].endswith("-board"):
            assert env["BOARD_ARTIFACTS_BASE_URL"].startswith("http://")
            assert "artifacts" in env["BOARD_ARTIFACTS_BASE_URL"]
        else:
            assert "BOARD_ARTIFACTS_BASE_URL" not in env

port_board = env_map(deployment(docs("split-artifacts-port.yaml"), "-board")["spec"]["template"]["spec"]["containers"][0])
assert port_board["BOARD_ARTIFACTS_BASE_URL"].startswith("http://")
assert port_board["BOARD_ARTIFACTS_BASE_URL"].endswith(":9090")
assert "artifacts" in port_board["BOARD_ARTIFACTS_BASE_URL"]
port_gw = env_map(deployment(docs("split-artifacts-port.yaml"), "-gateway")["spec"]["template"]["spec"]["containers"][0])
assert port_gw["GATEWAY_ARTIFACTS_BASE_URL"].endswith(":9090")

override_board_dep = deployment(docs("split-board-artifacts-override.yaml"), "-board")
override_board = env_map(override_board_dep["spec"]["template"]["spec"]["containers"][0])
assert override_board["BOARD_ARTIFACTS_BASE_URL"] == "http://artifacts.example.com:9000"
assert [e["name"] for e in override_board_dep["spec"]["template"]["spec"]["containers"][0]["env"]].count("BOARD_ARTIFACTS_BASE_URL") == 1

no_art = docs("split-no-artifacts.yaml")
assert not any(d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-artifacts") for d in no_art)
no_art_board = env_map(deployment(no_art, "-board")["spec"]["template"]["spec"]["containers"][0])
assert "BOARD_ARTIFACTS_BASE_URL" not in no_art_board
assert no_art_board["BOARD_ACCOUNTS_BASE_URL"].startswith("http://")

for render_name in ("split-artifacts.yaml", "split-artifacts-file.yaml"):
    art = next(d for d in docs(render_name) if d["kind"] == "Deployment" and d["metadata"]["name"].endswith("-artifacts"))
    art_env = env_map(art["spec"]["template"]["spec"]["containers"][0])
    for name in [
        "ARTIFACTS_S3_ENDPOINT", "ARTIFACTS_S3_BUCKET", "ARTIFACTS_S3_REGION", "ARTIFACTS_S3_PATH_STYLE",
        "ARTIFACTS_MAX_ARTIFACT_BYTES", "ARTIFACTS_MAX_TYPE_BYTES",
    ]:
        assert name in art_env, (render_name, name)
        assert isinstance(art_env[name], str)
    assert_plain(art_env, "ARTIFACTS_S3_ENDPOINT", "")
    assert_plain(art_env, "ARTIFACTS_MAX_ARTIFACT_BYTES", "10485760")
    assert_plain(art_env, "ARTIFACTS_MAX_TYPE_BYTES", "1048576")
    assert_digits(art_env["ARTIFACTS_MAX_ARTIFACT_BYTES"])
    for key in cred_keys:
        assert_cred(art_env, key, "assemble")
    assert "GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES" not in art_env
    assert "ARTIFACTS_DB_DSN" in art_env
    assert art_env["ARTIFACTS_DB_DSN"]["valueFrom"]["secretKeyRef"]["key"] == "ARTIFACTS_DB_DSN"
    assert sum(1 for n in art_env if n.startswith("ARTIFACTS_")) == 11

ex = docs("existing.yaml")
dep = next(d for d in ex if d["kind"] == "Deployment")
ex_env = env_map(dep["spec"]["template"]["spec"]["containers"][0])
for key in cred_keys:
    assert_cred(ex_env, key, "assemble-existing")
for key in ["GATEWAY_OIDC_CLIENT_SECRET", "GATEWAY_SESSION_SECRET", "ACCOUNTS_DB_DSN", "STATIONS_DB_DSN", "BOARD_DB_DSN", "MCP_DB_DSN", "ARTIFACTS_DB_DSN"]:
    ref = ex_env[key]["valueFrom"]["secretKeyRef"]
    assert ref["name"] == "assemble-existing"
    assert "optional" not in ref, (key, ref)
    assert "value" not in ex_env[key]
for container_env in (all_env, endpoint_env, ex_env):
    dumped = str(container_env)
    assert "assemble-dev-secret" not in dumped

print("helm render checks passed")
PY

fail_render() {
  local label="$1"
  local needle="$2"
  shift 2
  local err
  if err="$(helm template assemble "$chart" --namespace assemble "$@" 2>&1)"; then
    echo "helm template succeeded for $label" >&2
    exit 1
  fi
  printf '%s\n' "$err" | grep -F -q "$needle" || {
    echo "helm template error for $label did not name $needle:" >&2
    printf '%s\n' "$err" >&2
    exit 1
  }
  if helm install assemble "$chart" --namespace assemble --dry-run=client >/dev/null 2>&1; then
    if err="$(helm install assemble "$chart" --namespace assemble --dry-run=client "$@" 2>&1)"; then
      echo "helm install succeeded for $label" >&2
      exit 1
    fi
    printf '%s\n' "$err" | grep -F -q "$needle" || {
      echo "helm install error for $label did not name $needle:" >&2
      printf '%s\n' "$err" >&2
      exit 1
    }
  fi
  if err="$(helm lint "$chart" "$@" 2>&1)"; then
    echo "helm lint succeeded for $label" >&2
    exit 1
  fi
  printf '%s\n' "$err" | grep -F -q "$needle" || {
    echo "helm lint error for $label did not name $needle:" >&2
    printf '%s\n' "$err" >&2
    exit 1
  }
}

fail_render maxTypeBytes-zero maxTypeBytes --set artifacts.limits.maxTypeBytes=0
fail_render maxArtifactBytes-zero maxArtifactBytes --set artifacts.limits.maxArtifactBytes=0
fail_render maxTypeBytes-text maxTypeBytes --set-string artifacts.limits.maxTypeBytes=1048576
fail_render unknown-artifacts-key unknown --set artifacts.unknown=1
fail_render unknown-s3-key endpointTypo --set artifacts.s3.endpointTypo=http://s3.example.com
fail_render pathStyle-text pathStyle --set-string artifacts.s3.pathStyle=true

if command -v kubeconform >/dev/null 2>&1; then
  for f in "$out"/*.yaml; do
    kubeconform -strict -summary -kubernetes-version 1.31.0 "$f"
  done
else
  echo "kubeconform not installed; skipped schema check" >&2
  exit 1
fi
