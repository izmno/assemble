# Assemble

One image, two ways to run it. `mode: all` (the default) is a single Deployment with args `["all"]`. `mode: split` is one Deployment per key under `services`, each with its own args. The templates range over that map, so another service is a values entry: args, env, and the secret keys it reads.

MySQL is not included. Set `ACCOUNTS_DB_DSN`, `STATIONS_DB_DSN`, `BOARD_DB_DSN`, and `ARTIFACTS_DB_DSN` to databases you already run: one shared database, or one per service. Each service migrates its own schema on startup, in any order.

Object storage is not included. Set `artifacts.s3.endpoint` to an S3-compatible server you already run, for example `https://s3.example.com`. The default endpoint is empty. Bucket, region, path-style addressing, and the global byte limits come from the `artifacts` block. `ARTIFACTS_S3_ACCESS_KEY` and `ARTIFACTS_S3_SECRET_KEY` are Secret keys. The artifacts service refuses to start when the endpoint, bucket, or credentials are missing. An upgrade must add `ARTIFACTS_DB_DSN`, `ARTIFACTS_S3_ACCESS_KEY`, and `ARTIFACTS_S3_SECRET_KEY` to `secrets.stringData` or to the Secret named by `secrets.existingSecret`. The credentials need read, write, and delete of objects and `s3:ListBucket` on that one bucket. They do not need permission to create buckets.

`helm upgrade` needs no new value when the image comes from the same release. An operator who pins `image.tag` should move it to a release whose gateway accepts `GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES` first. An older gateway refuses that variable.

## Database backup before upgrade

Backups are off by default (`backup.enabled: false`). Leave them off and the chart renders the same workloads as before. Turn them on when you already have a MySQL host, a Secret with the dump user, and a PersistentVolumeClaim for the files.

| Value | Default | Role |
| --- | --- | --- |
| `backup.enabled` | `false` | Run a dump Job before each upgrade |
| `backup.host` | empty | MySQL host. Required when backups are on. Example: `mysql.example.com` |
| `backup.port` | `3306` | MySQL port |
| `backup.databases` | `[]` | Database names to dump. Required and non-empty when backups are on |
| `backup.existingSecret` | empty | Secret with keys `username` and `password`. Required when backups are on |
| `backup.existingClaim` | empty | PersistentVolumeClaim that stores the dump files. Required when backups are on |
| `backup.keepDays` | `30` | Delete matching dump files older than this many days |
| `backup.image` | `mysql:8.4` | Image that provides `mysqldump` |

When backups are on, `helm upgrade` (including a config-only upgrade) runs a `pre-upgrade` Job before any workload is changed. Helm and Helm-based controllers such as Flux wait for that Job. The first `helm install` does not run it. The Job reads the username and password from `backup.existingSecret`, dumps `backup.databases` from `backup.host`:`backup.port`, and writes `before-<chartVersion>-<YYYYMMDDTHHMMSSZ>.sql.gz` on the claim named by `backup.existingClaim`. Each attempt, including a retry, gets its own UTC timestamp, so a later file does not replace an earlier one. The dump is written to a temporary name and renamed only after gzip succeeds.

If the Job fails, for example because MySQL is unreachable, the credentials are wrong, or the volume cannot be written, Helm stops the upgrade. The running release stays in place and the database is not migrated by this chart as part of that failed upgrade.

After a successful dump the Job deletes files named `before-*.sql.gz` that are older than `backup.keepDays` days. The three newest matching files are always kept, even when they are older than `keepDays`.

The claim must be writable by the user in `backup.image`. This chart does not create the Secret or the claim.

Example values:

```yaml
backup:
  enabled: true
  host: mysql.example.com
  port: 3306
  databases:
    - assemble
  existingSecret: assemble-backup
  existingClaim: assemble-backups
  keepDays: 30
  image: mysql:8.4
```

### Restore a backup

Restore by hand. Anything written to MySQL after the backup timestamp is lost when you restore that file.

1. Copy the chosen `before-*.sql.gz` file off the claim, or mount the claim where you can read it.
2. Unpack and load it into MySQL. Replace the host, user, and filename:

```bash
gunzip -c before-0.1.0-20260101T000000Z.sql.gz | mysql --host=mysql.example.com --port=3306 --user=backup --password
```

3. Confirm the databases you dumped are present, then start the application version that matches that dump if you also rolled the release back.

The gateway listens on 8080. With `mcp.enabled` (the default), `mode: all` also listens on `mcp.port` (8084). Liveness and startup probes call `/healthz` on the gateway port. Readiness calls `/readyz` on that same port. The mcp port is not probed: if the mcp listener fails to start, the process exits, and the gateway readiness check fails with it. In `mode: split` the mcp Deployment's probes call those paths on its own port. The process runs as uid 65532 with a read-only root filesystem.

On a published chart, `appVersion` and the default image tag are the release version without the `v` prefix (`1.2.3` for git tag `v1.2.3`). Cut a release with the **release** workflow on `main`.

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
    ARTIFACTS_DB_DSN: assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true
    ARTIFACTS_S3_ACCESS_KEY: replace-me
    ARTIFACTS_S3_SECRET_KEY: replace-me
artifacts:
  s3:
    endpoint: https://s3.example.com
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

`secrets.existingSecret` names a Secret you created. Its keys are the environment variable names above. The chart then does not create a Secret. While `mcp.enabled` is true that Secret must also contain `MCP_DB_DSN`. Empty is fine. That Secret must also contain `ARTIFACTS_DB_DSN`, `ARTIFACTS_S3_ACCESS_KEY`, and `ARTIFACTS_S3_SECRET_KEY`.

With the values above, MCP is on. Clients use `https://assemble.example.com/mcp` and the issuer `https://auth.example.com`. Change the ingress host or `GATEWAY_OIDC_ISSUER` and those two follow. See [MCP](#mcp).

`GATEWAY_SESSION_SECURE` is `"true"` by default. Set it to `"false"` only when the Service is reached without TLS.

## Split mode

```yaml
mode: split
```

Accounts, stations, the board, artifacts, the gateway, and mcp each get a Deployment and a Service when `mcp.enabled` is true. Set `mcp.enabled` to `false` to skip the mcp Deployment and Service. The gateway's `GATEWAY_ACCOUNTS_BASE_URL`, `GATEWAY_STATIONS_BASE_URL`, `GATEWAY_BOARD_BASE_URL`, and `GATEWAY_ARTIFACTS_BASE_URL` point at those Services unless you set the variables yourself. In `mode: all`, `GATEWAY_ARTIFACTS_BASE_URL` is absent. The board's `BOARD_ACCOUNTS_BASE_URL` points at the accounts Service in the same way. In `mode: split`, the board workload gets `BOARD_ARTIFACTS_BASE_URL` pointing at the artifacts Service unless `services.board.env` sets it. `mode: all` does not set `BOARD_ARTIFACTS_BASE_URL`. The mcp Deployment's `MCP_ACCOUNTS_BASE_URL` and `MCP_BOARD_BASE_URL` point at the accounts and board Services the same way. Ingress sends the MCP paths to the mcp Service and the host's other paths to the gateway.

## Artifacts

| Value | Default | Role |
| --- | --- | --- |
| `artifacts.s3.endpoint` | empty | `ARTIFACTS_S3_ENDPOINT` |
| `artifacts.s3.bucket` | `assemble-artifacts` | `ARTIFACTS_S3_BUCKET` |
| `artifacts.s3.region` | `us-east-1` | `ARTIFACTS_S3_REGION` |
| `artifacts.s3.pathStyle` | `true` | `ARTIFACTS_S3_PATH_STYLE` |
| `artifacts.limits.maxArtifactBytes` | `10485760` | `ARTIFACTS_MAX_ARTIFACT_BYTES`, and `GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES` |
| `artifacts.limits.maxTypeBytes` | `1048576` | `ARTIFACTS_MAX_TYPE_BYTES` |

`mode: all` sets the storage settings, the limits, `ARTIFACTS_LOG_LEVEL`, `ARTIFACTS_DB_DSN`, and the gateway limit on the all-in-one container. The two credentials come from the Secret. `mode: split` sets `GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES` and `GATEWAY_ARTIFACTS_BASE_URL` on the gateway, unless `services.gateway.env` sets the URL. It also sets `BOARD_ARTIFACTS_BASE_URL` on the board, unless `services.board.env` sets the URL. The artifacts container gets the `ARTIFACTS_` variables, including `ARTIFACTS_DB_DSN` from the Secret. A key in `all.env` or `services.<name>.env` replaces the chart value and is rendered once. Limits are decimal digit strings.

Unknown keys, wrong types, and a limit below 1 fail `helm template` and `helm install`.

## MCP

`mcp.enabled` defaults to `true` in `mode: all` and `mode: split`. Set it to `false` to leave the listener off: no `MCP_*` environment, no mcp Service port, and no MCP Ingress path.

| Value | Default | Role |
| --- | --- | --- |
| `mcp.enabled` | `true` | Turn the listener, Service port, and Ingress paths on or off |
| `mcp.port` | `8084` | Container port, Service port, and `MCP_HTTP_ADDR` |
| `mcp.path` | `/mcp` | Ingress path, and the path on the derived public URL |
| `mcp.publicURL` | empty | Full `MCP_PUBLIC_URL`. Empty derives it |
| `mcp.issuer` | empty | `MCP_OIDC_ISSUER`. Empty follows the gateway issuer |
| `mcp.logLevel` | `info` | `MCP_LOG_LEVEL` |

`MCP_PUBLIC_URL` is `mcp.publicURL` when that is set. Otherwise it is `https://` plus the first `ingress.hosts` host plus `mcp.path`. The default host `assemble.example.com` and path `/mcp` produce `https://assemble.example.com/mcp`. Changing that host changes the URL, including when Ingress is disabled and the host list is only the public name you intend to use. Set `mcp.publicURL` when the scheme, host, or path should differ, such as plain HTTP or a host that is not first in the list. The scheme of a derived URL is always `https`.

`MCP_OIDC_ISSUER` is `mcp.issuer` when that is set. Otherwise it is `all.env.GATEWAY_OIDC_ISSUER` in `mode: all`, and `services.gateway.env.GATEWAY_OIDC_ISSUER` in `mode: split`. Both default to `https://auth.example.com`.

`MCP_DB_DSN` is optional. It is a key in `secrets.stringData` and in `secretEnv`, like the other DSNs. Empty leaves connection records off. When `mcp.enabled` is false the key is left out of the Secret and the pod.

`mode: all` sets `MCP_HTTP_ADDR`, `MCP_LOG_LEVEL`, `MCP_PUBLIC_URL`, and `MCP_OIDC_ISSUER` on the all-in-one container, plus `MCP_DB_DSN` from the Secret. It adds a container port and a Service port, both named `mcp`. Accounts and the board are in-process, so `MCP_ACCOUNTS_BASE_URL` and `MCP_BOARD_BASE_URL` are not set. A key you place in `all.env` replaces the chart's value for that variable.

`mode: split` renders the mcp Deployment and Service only when `mcp.enabled` is true. The listen port is `mcp.port` (the container port is named `http`, which is what the probes use). The chart sets `MCP_ACCOUNTS_BASE_URL` and `MCP_BOARD_BASE_URL` to the accounts and board Services. A key in `services.mcp.env` replaces the chart's value.

When `ingress.enabled` and `mcp.enabled` are both true, every host gets two `Prefix` paths before the host's own paths:

- `/.well-known/oauth-protected-resource`, the protected-resource metadata the mcp listener serves
- `mcp.path` (default `/mcp`)

Both go to the mcp Service port. In `mode: all` that is the all-in-one Service. In `mode: split` it is the mcp Service. A host path equal to either of those is dropped so it is not also sent to the gateway. The host's `/` path still goes to the gateway Service, or to `ingress.serviceName` when that is set. The MCP paths do not use `ingress.serviceName`.

A typical `mode: all` install with Ingress sets the host and the gateway issuer. It does not set `MCP_PUBLIC_URL` or `mcp.issuer`:

```yaml
ingress:
  enabled: true
  hosts:
    - host: assemble.example.com
      paths:
        - path: /
          pathType: Prefix
all:
  env:
    GATEWAY_OIDC_ISSUER: https://auth.example.com
```

That pod gets `MCP_PUBLIC_URL=https://assemble.example.com/mcp` and `MCP_OIDC_ISSUER=https://auth.example.com`.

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
