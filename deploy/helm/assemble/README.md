# Assemble

One image, two ways to run it. `mode: all` (the default) is a single Deployment with args `["all"]`. `mode: split` is one Deployment per key under `services`, each with its own args. The templates range over that map, so another service is a values entry: args, env, and the secret keys it reads.

MySQL is not included. Set `ACCOUNTS_DB_DSN`, `STATIONS_DB_DSN`, and `BOARD_DB_DSN` to databases you already run: one shared database, or one per service. Each service migrates its own schema on startup, in any order.

The container listens on 8080. Liveness and startup probes call `/healthz`. Readiness calls `/readyz`. The process runs as uid 65532 with a read-only root filesystem.

On a published chart, `appVersion` and the default image tag are the release version without the `v` prefix (`1.2.3` for git tag `v1.2.3`).

## Install

```bash
helm install assemble oci://ghcr.io/izmno/charts/assemble --version 1.2.3 # pragma: allowlist secret
```

Minimal values:

```yaml
secrets:
  stringData:
    GATEWAY_OIDC_CLIENT_SECRET: replace-me
    GATEWAY_SESSION_SECRET: replace-with-at-least-32-characters
    ACCOUNTS_DB_DSN: assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true
    STATIONS_DB_DSN: assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true
    BOARD_DB_DSN: assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true
all:
  env:
    GATEWAY_OIDC_ISSUER: https://auth.example.com
    GATEWAY_OIDC_CLIENT_ID: assemble
    GATEWAY_OIDC_REDIRECT_URL: https://assemble.example.com/auth/callback
    GATEWAY_SESSION_SECURE: "true"
ingress:
  enabled: true
  className: ""
  hosts:
    - host: assemble.example.com
      paths:
        - path: /
          pathType: Prefix
```

`secrets.existingSecret` names a Secret you created. Its keys are the environment variable names above. The chart then does not create a Secret.

`GATEWAY_SESSION_SECURE` is `"true"` by default. Set it to `"false"` only when the Service is reached without TLS.

## Split mode

```yaml
mode: split
```

Accounts, stations, the board, and the gateway each get a Deployment and a Service. The gateway's `GATEWAY_ACCOUNTS_BASE_URL`, `GATEWAY_STATIONS_BASE_URL`, and `GATEWAY_BOARD_BASE_URL` point at those Services unless you set the variables yourself. The board's `BOARD_ACCOUNTS_BASE_URL` points at the accounts Service in the same way. Ingress still targets the gateway.

## Adding a service

Under `services`, add a key when `mode` is `split`:

```yaml
services:
  billing:
    args: ["billing"]
    env:
      BILLING_HTTP_ADDR: ":8080"
    secretEnv:
      - BILLING_TOKEN
```

Add `BILLING_TOKEN` to `secrets.stringData` or to the existing Secret. In `all` mode the new process is already inside `assemble all`; add any new variables to `all.env` and `all.secretEnv` instead.
