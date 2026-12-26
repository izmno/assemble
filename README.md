# Assemble

Assemble is a web dashboard for running an AI software factory pipeline as an assembly line of stations, artifacts, and reviews.

One image, `ghcr.io/izmno/assemble`, contains the dashboard and every Go service. The binary is `assemble`. `assemble gateway` and `assemble accounts` run a single service. `assemble all` runs every service in one process, which is the easy way to self-host. The gateway is the only process the browser talks to. It serves `/api`, `/auth`, and the dashboard on the same origin. <!-- pragma: allowlist secret -->

## Layout

| Path | What it is |
| --- | --- |
| `cmd/assemble` | The `assemble` binary. Service list lives in `registry.go`. |
| `api/gateway.yaml` | Public HTTP API. Spec first. The web client is generated from this file. |
| `api/accounts.yaml` | Internal accounts API. The browser does not call it. |
| `api/stations.yaml` | Internal stations API. The browser does not call it. |
| `api/board.yaml` | Internal board API. The browser does not call it. |
| `api/artifacts.yaml` | Internal artifacts API. The browser does not call it. |
| `services/gateway` | OIDC client, session cookie, `/api`, `/auth`, and the embedded UI. |
| `services/accounts` | Users and sessions in MySQL. |
| `services/stations` | The shared assembly line of stations. |
| `services/board` | Board items in the same MySQL database. |
| `services/artifacts` | Artifact metadata in MySQL and objects in S3-compatible storage. |
| `services/mcp` | MCP endpoint for AI assistants, on the official MCP Go SDK. Off unless `MCP_PUBLIC_URL` is set. |
| `pkg/httpsvc` | Shared HTTP server lifecycle. |
| `pkg/inproc` | In-process HTTP transport used by `assemble all`. |
| `pkg/runtime` | Service names and the handler map passed between services. |
| `deploy/docker/Dockerfile` | Multi-stage image: pnpm build, Go binary, distroless. |
| `deploy/helm/assemble` | Helm chart. One Deployment, or one per service. |
| `deploy/oidc/mock.json` | Static user for the local mock provider. |

## Run it

Configuration is environment variables. Nothing in the image is baked in for a particular host.

### Quick start

`assemble all` listens on `GATEWAY_HTTP_ADDR` (default `:8080`), migrates MySQL, and serves the UI and the API. Accounts, the board, and artifacts are not separate ports. The gateway calls accounts, stations, and the board in-process.

`compose.yaml` is that stack plus MySQL 8, a local S3-compatible server, and [navikt/mock-oauth2-server](https://github.com/navikt/mock-oauth2-server) (interactive login off, one static user). The mock issuer is `http://oidc.localhost:8090/assemble`. Names under `.localhost` resolve to loopback on the host, which is where curl and the browser follow the authorize redirect. The app container reaches that same host via `host-gateway`, so the `iss` claim matches. The S3 API is `http://s3:9000` on the compose network. `s3-init` creates bucket `assemble-artifacts` if it is missing.

```bash
task dev
```

Then open `http://localhost:8080`. The mock user is Ada Lovelace (`ada@example.com`). Sign-in is a normal navigation to `/auth/login`.

The same image, without compose:

```bash
docker build -f deploy/docker/Dockerfile -t ghcr.io/izmno/assemble:dev . # pragma: allowlist secret
docker run --rm -p 8080:8080 \
  -e GATEWAY_HTTP_ADDR=:8080 \
  -e GATEWAY_OIDC_ISSUER=https://auth.example.com \
  -e GATEWAY_OIDC_CLIENT_ID=assemble \
  -e GATEWAY_OIDC_CLIENT_SECRET=replace-me \
  -e GATEWAY_OIDC_REDIRECT_URL=https://assemble.example.com/auth/callback \
  -e GATEWAY_SESSION_SECRET=replace-with-at-least-32-characters \
  -e ACCOUNTS_DB_DSN='assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true' \
  -e STATIONS_DB_DSN='assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true' \
  -e BOARD_DB_DSN='assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true' \
  -e ARTIFACTS_DB_DSN='assemble:assemble@tcp(mysql.example.com:3306)/assemble?parseTime=true' \
  -e ARTIFACTS_S3_ENDPOINT=https://s3.example.com \
  -e ARTIFACTS_S3_BUCKET=assemble-artifacts \
  -e ARTIFACTS_S3_ACCESS_KEY=replace-me \
  -e ARTIFACTS_S3_SECRET_KEY=replace-me \
  ghcr.io/izmno/assemble:dev all # pragma: allowlist secret
```

`GATEWAY_SESSION_SECURE` is `false` in compose because the stack is plain HTTP. The default is `true`. TLS is the deployer's concern.

From the host, once the gateway is up:

```bash
curl -c /tmp/assemble.cookies -L http://localhost:8080/auth/login
curl -b /tmp/assemble.cookies http://localhost:8080/api/me
```

`curl -L` follows the IdP and lands on `/`, which is the dashboard. The session cookie is set on the callback before that. `GET /api/me` then returns the user.

Stop compose with `task dev:down`.

### Services in separate processes

`compose.services.yaml` runs the same image once per service. Accounts, stations, the board, and artifacts listen on their own ports. The gateway uses `GATEWAY_ACCOUNTS_BASE_URL`, `GATEWAY_STATIONS_BASE_URL`, `GATEWAY_BOARD_BASE_URL`, and `GATEWAY_ARTIFACTS_BASE_URL`. The board calls accounts for creator names through `BOARD_ACCOUNTS_BASE_URL`. Each service can have a database of its own or share one; see [Storage](#storage).

```bash
docker compose -f compose.services.yaml up --build
```

```yaml
services:
  accounts:
    image: ghcr.io/izmno/assemble:dev # pragma: allowlist secret
    command: ["accounts"]
    environment:
      ACCOUNTS_HTTP_ADDR: ":8080"
      ACCOUNTS_DB_DSN: "assemble:assemble@tcp(mysql:3306)/assemble?parseTime=true"
    healthcheck:
      test: ["CMD", "/assemble", "accounts", "healthcheck"]
  stations:
    image: ghcr.io/izmno/assemble:dev # pragma: allowlist secret
    command: ["stations"]
    environment:
      STATIONS_HTTP_ADDR: ":8080"
      STATIONS_DB_DSN: "assemble:assemble@tcp(mysql:3306)/assemble?parseTime=true"
    healthcheck:
      test: ["CMD", "/assemble", "stations", "healthcheck"]
  board:
    image: ghcr.io/izmno/assemble:dev # pragma: allowlist secret
    command: ["board"]
    environment:
      BOARD_HTTP_ADDR: ":8080"
      BOARD_DB_DSN: "assemble:assemble@tcp(mysql:3306)/assemble?parseTime=true"
      BOARD_ACCOUNTS_BASE_URL: http://accounts:8080
    healthcheck:
      test: ["CMD", "/assemble", "board", "healthcheck"]
  mcp:
    image: ghcr.io/izmno/assemble:dev # pragma: allowlist secret
    command: ["mcp"]
    environment:
      MCP_HTTP_ADDR: ":8080"
      MCP_PUBLIC_URL: http://localhost:8084
    healthcheck:
      test: ["CMD", "/assemble", "mcp", "healthcheck"]
  gateway:
    image: ghcr.io/izmno/assemble:dev # pragma: allowlist secret
    command: ["gateway"]
    environment:
      GATEWAY_HTTP_ADDR: ":8080"
      GATEWAY_ACCOUNTS_BASE_URL: http://accounts:8080
      GATEWAY_STATIONS_BASE_URL: http://stations:8080
      GATEWAY_BOARD_BASE_URL: http://board:8080
      GATEWAY_OIDC_ISSUER: https://auth.example.com
      GATEWAY_OIDC_CLIENT_ID: assemble
      GATEWAY_OIDC_CLIENT_SECRET: replace-me
      GATEWAY_OIDC_REDIRECT_URL: https://assemble.example.com/auth/callback
      GATEWAY_SESSION_SECRET: replace-with-at-least-32-characters
    healthcheck:
      test: ["CMD", "/assemble", "gateway", "healthcheck"]
```

`assemble all` does not publish the accounts, stations, or board ports. Use the separate command when something outside the process must call an internal API.

### Commands

| Command | |
| --- | --- |
| `assemble all` | Every service in one process. This is the image's default command. |
| `assemble gateway` | Gateway only. Requires `GATEWAY_ACCOUNTS_BASE_URL`, `GATEWAY_STATIONS_BASE_URL`, `GATEWAY_BOARD_BASE_URL`, and `GATEWAY_ARTIFACTS_BASE_URL`. |
| `assemble gateway healthcheck` | Exit 0 when the gateway `/readyz` is 200. |
| `assemble accounts` | Accounts only. |
| `assemble accounts migrate` | Apply SQL migrations and exit. |
| `assemble accounts healthcheck` | Exit 0 when the accounts `/readyz` is 200. |
| `assemble stations` | Stations only. |
| `assemble stations migrate` | Apply the stations SQL migrations and exit. |
| `assemble stations healthcheck` | Exit 0 when the stations `/readyz` is 200. |
| `assemble board` | Board only. Requires `BOARD_ACCOUNTS_BASE_URL`. |
| `assemble board migrate` | Apply the board SQL migrations and exit. |
| `assemble board healthcheck` | Exit 0 when the board `/readyz` is 200. |
| `assemble artifacts` | Artifacts only. |
| `assemble artifacts migrate` | Record the artifacts migration history and exit. |
| `assemble artifacts healthcheck` | Exit 0 when the artifacts `/readyz` is 200. |
| `assemble mcp` | MCP endpoint. Exits 1 when `MCP_PUBLIC_URL` is unset. |
| `assemble mcp healthcheck` | Exit 0 when the mcp `/readyz` is 200. |
| `assemble healthcheck` | Probe the public gateway listener. Use this on the all-in-one container. |

`serve` is the default when a service command has no extra argument. The image has no shell. Healthchecks call `/assemble` directly.

The UI is part of the gateway, including when the gateway runs on its own. `go build` embeds the placeholder in `services/gateway/internal/webui/assets`. The image build replaces that directory with `web/dist`. For UI work, run `pnpm dev` in `web/`; it proxies `/api` and `/auth` to `http://localhost:8080`.

### Other tasks

| Task | |
| --- | --- |
| `task gen` | Regenerate the oapi-codegen servers and the sqlc query code. |
| `task test` | `go test ./...`, including the OIDC login integration test. |
| `task lint` | `go vet` and golangci-lint. |
| `task build` | Write `bin/assemble`. |
| `task image` | Build `ghcr.io/izmno/assemble:dev`. <!-- pragma: allowlist secret --> |

`task gen` runs `scripts/gen.sh` (oapi-codegen v2.9.0 and sqlc v1.31.1). CI fails if the committed generated code is stale. When you add a SQL migration, add its `.up.sql` file to the `schema` list in `sqlc.yaml` as well.

`web/` has its own checks. `pnpm gen` reads `api/gateway.yaml`.

## Auth

The gateway is an OIDC **client**. It is not an identity provider. The issuer URL, client id, client secret, and redirect URL all come from the environment.

`GET /auth/login` starts the authorization code flow with PKCE. The state, nonce, PKCE verifier, and post-login path sit in a short-lived signed cookie (`assemble_oidc`, path `/auth`). The callback verifies the ID token, asks accounts to upsert the user and create a session, and sets `assemble_session`. Tokens never reach the browser.

The session cookie is `HttpOnly`, `Secure` (on by default), and `SameSite=Lax`. Accounts stores the session in MySQL. The first login copies the display name from the IdP. Later logins refresh email, avatar, and last login, and leave the display name alone so `PATCH /api/me` sticks.

### API keys

`/api/*` also accepts `Authorization: Bearer asm_...` in place of the session cookie. The gateway checks the key with the accounts service and treats the owner as the signed-in user. A Bearer request is judged by that key alone: a cookie on the same request is not read, and a rejected key is not retried as a session. Any other `Authorization` scheme is ignored and the request is handled as a cookie call.

A blank, oversized, or rejected key is `401` with `{"error":{"code":"unauthenticated","message":"invalid API key"}}` and `WWW-Authenticate: Bearer`. The body does not say why, and no cookie is set or cleared. If accounts cannot be reached, or it returns anything other than success or a refusal, the gateway responds `500` with `{"error":{"code":"internal","message":"internal error"}}`.

Proxies in front of the gateway must forward `Authorization`. Keys are not accepted on `/auth/login`, `/auth/callback`, or `/auth/logout`.

The key-management routes under `/api/me/api-keys` need the browser session. An API key there gets `403` with `{"error":{"code":"session_required","message":"this action requires a browser session"}}`. A leaked key cannot list, create, or delete keys.

```bash
curl -H "Authorization: Bearer asm_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" https://example.com/api/me
```

### CSRF

Cookie callers send `X-Requested-With: assemble` on `POST /auth/logout`, `PATCH /api/me`, `POST /api/me/api-keys`, `DELETE /api/me/api-keys/{keyId}`, `POST /api/stations`, `PUT /api/stations/{stationId}/config`, `POST /api/artifact-types`, `POST /api/artifacts`, `POST /api/items`, `POST /api/items/{itemId}/artifacts`, `POST /api/items/{itemId}/artifacts/{version}/inspection`, `POST /api/items/{itemId}/messages`, and `POST /api/items/{itemId}/review`. API key callers are exempt: they may omit the header, and a wrong value is ignored. Combined with `SameSite=Lax`, a cross-site form cannot send the cookie on POST, and a cross-site `fetch` cannot set that header without a CORS preflight. The gateway does not send CORS headers. A missing or wrong header on a cookie call is `403` with `{ "error": { "code": "forbidden", "message": "..." } }`.

Do not add a permissive CORS policy later without keeping this header check, and never reflect an arbitrary `Origin` with credentials.

## Configuration

[groundwork](https://github.com/Izmno/groundwork) loads a struct from the environment. Prefixes are `GATEWAY_`, `ACCOUNTS_`, `STATIONS_`, `BOARD_`, `ARTIFACTS_`, and `MCP_`. Secret fields also accept a `_FILE` variable (for example `GATEWAY_OIDC_CLIENT_SECRET_FILE`) whose file contents are the value. # pragma: allowlist secret

| Variable | Required | Default |
| --- | --- | --- |
| `GATEWAY_HTTP_ADDR` | | `:8080` |
| `GATEWAY_LOG_LEVEL` | | `info` |
| `GATEWAY_ACCOUNTS_BASE_URL` | gateway only | ignored by `assemble all` |
| `GATEWAY_STATIONS_BASE_URL` | gateway only | ignored by `assemble all` |
| `GATEWAY_BOARD_BASE_URL` | gateway only | ignored by `assemble all` |
| `GATEWAY_ARTIFACTS_BASE_URL` | gateway only | ignored by `assemble all` |
| `GATEWAY_ARTIFACTS_MAX_ARTIFACT_BYTES` | | `10485760` |
| `ARTIFACTS_HTTP_ADDR` | | `:8080` (used by `assemble artifacts`, ignored by `assemble all`) |
| `ARTIFACTS_LOG_LEVEL` | | `info` |
| `ARTIFACTS_DB_DSN` | yes | MySQL DSN. A database of its own or a shared one |
| `ARTIFACTS_S3_ENDPOINT` | yes | Absolute `http` or `https` URL. Compose sets `http://s3:9000` |
| `ARTIFACTS_S3_BUCKET` | yes | Bucket that already exists. The service does not create it |
| `ARTIFACTS_S3_REGION` | | `us-east-1` |
| `ARTIFACTS_S3_ACCESS_KEY` | yes | Compose uses the local development key `assemble` |
| `ARTIFACTS_S3_SECRET_KEY` | yes | Compose uses a local development secret |
| `ARTIFACTS_S3_PATH_STYLE` | | `true` or `false` |
| `ARTIFACTS_MAX_ARTIFACT_BYTES` | | `10485760` |
| `ARTIFACTS_MAX_TYPE_BYTES` | | `1048576` |
| `GATEWAY_OIDC_ISSUER` | yes | |
| `GATEWAY_OIDC_CLIENT_ID` | yes | |
| `GATEWAY_OIDC_CLIENT_SECRET` | yes | |
| `GATEWAY_OIDC_REDIRECT_URL` | yes | |
| `GATEWAY_SESSION_SECRET` | yes | at least 32 characters; signs the OIDC cookie |
| `GATEWAY_SESSION_SECURE` | | `true` |
| `GATEWAY_SESSION_COOKIE_NAME` | | `assemble_session` |
| `GATEWAY_SESSION_OIDC_COOKIE` | | `assemble_oidc` |
| `ACCOUNTS_HTTP_ADDR` | | `:8080` (used by `assemble accounts`, ignored by `assemble all`) |
| `ACCOUNTS_LOG_LEVEL` | | `info` |
| `ACCOUNTS_DB_DSN` | yes | MySQL DSN |
| `ACCOUNTS_SESSION_TTL` | | `168h` |
| `STATIONS_HTTP_ADDR` | | `:8080` (used by `assemble stations`, ignored by `assemble all`) |
| `STATIONS_LOG_LEVEL` | | `info` |
| `STATIONS_DB_DSN` | yes | MySQL DSN. A database of its own or a shared one |
| `BOARD_HTTP_ADDR` | | `:8080` (used by `assemble board`, ignored by `assemble all`) |
| `BOARD_LOG_LEVEL` | | `info` |
| `BOARD_DB_DSN` | yes | MySQL DSN. A database of its own or a shared one |
| `BOARD_ACCOUNTS_BASE_URL` | board only | ignored by `assemble all` |
| `MCP_HTTP_ADDR` | | `:8084` (used by `assemble mcp`, and not ignored by `assemble all`) |
| `MCP_LOG_LEVEL` | | `info` |
| `MCP_PUBLIC_URL` | | Empty disables the listener |
| `MCP_ALLOWED_ORIGINS` | | Comma-separated `http` or `https` origins. The public URL's origin is always allowed |
| `MCP_BOARD_BASE_URL` | | Board base URL. Required for `assemble mcp` when sign-in is configured; `assemble all` calls the board in-process and ignores it |

`parseTime=true` is forced on the application pool. The DSN should name the database, for example `user:pass@tcp(mysql:3306)/assemble`.

In `assemble all`, each service still reads its own prefix. Log levels stay independent. The gateway does not open a connection to accounts, stations, the board, or artifacts: it calls those HTTP handlers inside the process, through the same clients it uses for remote services. `GATEWAY_ACCOUNTS_BASE_URL`, `GATEWAY_STATIONS_BASE_URL`, `GATEWAY_BOARD_BASE_URL`, and `GATEWAY_ARTIFACTS_BASE_URL` are not read. The board calls accounts the same way and does not read `BOARD_ACCOUNTS_BASE_URL`.

The gateway does not serve `/mcp`. The mcp listener is a second port, `MCP_HTTP_ADDR` (default `:8084`). `assemble all` binds that port only when `MCP_PUBLIC_URL` is set. The Helm chart turns the listener on by default in `mode: all` and `mode: split`. It sets `MCP_PUBLIC_URL` to `https://` plus the first `ingress.hosts` host plus `mcp.path` (default `https://assemble.example.com/mcp`) unless `mcp.publicURL` is set, sets `MCP_OIDC_ISSUER` from `mcp.issuer` or the gateway issuer, publishes Service port `mcp.port`, and routes `mcp.path` and `/.well-known/oauth-protected-resource` on the Ingress to that port. `mode: all` calls accounts and the board in-process. `mode: split` sets `MCP_ACCOUNTS_BASE_URL` and `MCP_BOARD_BASE_URL` to the accounts and board Services. Set `mcp.enabled` to `false` to leave `MCP_PUBLIC_URL` unset and render no MCP Service port or Ingress path. `MCP_DB_DSN` is optional; empty leaves connection records off.

The mcp service runs on the official [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk), statelessly. The MCP server reports `ASSEMBLE_VERSION` as its server version, or the build version when it is unset or blank. It accepts protocol `2026-07-28` and the older versions the SDK supports. It issues no session id and answers `GET` and `DELETE` on `/mcp` with 405, so any replica serves any request. OAuth bearer checks and Assemble API keys run before the SDK handler. Tools `whoami`, `list_work`, `get_item`, `claim_work`, `release_work`, `submit_artifact`, `submit_inspection`, `post_message`, and `review_item` are defined in `services/mcp/internal/tools`. `testdata/tools_list.golden.json` there is exactly what a client sees; regenerate it with `go test ./services/mcp/... -update`. `list_work` and `get_item` read the board. `claim_work`, `release_work`, `submit_artifact`, `submit_inspection`, `post_message`, and `review_item` act on the board as the signed-in user. `submit_artifact` hands in the next artifact version at the item's current station. A builder can claim an Inbox item, and submitting its first version places the item at the first station. A line with no stations is `no_stations`. `submit_inspection` records an inspection of one artifact version. `post_message` posts as the signed-in user. Omit `as`, or set it to `agent`, and the role is the caller's active claim, else builder. Set `as` to `person` and the role is human. `review_item` approves, requests changes, or sends back an item awaiting review, as the signed-in user. `assemble all` uses the in-process board handler. `assemble mcp` uses `MCP_BOARD_BASE_URL` when sign-in is configured. Without a board, `list_work`, `get_item`, `claim_work`, `release_work`, `submit_artifact`, `submit_inspection`, `post_message`, and `review_item` report that the board is unavailable and the process still starts when sign-in is off.

The SDK rejects a request with 403 when it reaches the listener on a loopback address with a Host header that is not localhost, to prevent DNS rebinding. A reverse proxy on the same host that forwards to `127.0.0.1` must send the upstream address as Host, not the public name.

## Storage

Each service owns a logical schema ([ADR 0001](docs/adr/0001-logical-database-schemas-per-service.md)). The same build runs with one database per service or with every service in one database: point the DSNs at the same database or at different ones.

Artifact objects live in the bucket named by `ARTIFACTS_S3_BUCKET`. The credentials need read, write, and delete of objects and `s3:ListBucket` on that one bucket. They do not need permission to create buckets. `s3-init` in compose creates `assemble-artifacts` before the app starts.

An upgrade from a release that did not run the artifacts service must set `ARTIFACTS_DB_DSN` and the `ARTIFACTS_S3_*` settings, including `ARTIFACTS_S3_ACCESS_KEY` and `ARTIFACTS_S3_SECRET_KEY`. `assemble all` refuses to start without them.

| Service | Prefix | Tables | Migration history |
| --- | --- | --- | --- |
| accounts | `accounts_` | `accounts_users`, `accounts_sessions` | `accounts_schema_migrations` |
| stations | `stations_` | `stations_stations`, `stations_station_configs`, `stations_line_lock` | `stations_schema_migrations` |
| board | `board_` | `board_items` | `board_schema_migrations` |
| artifacts | `artifacts_` | none yet | `artifacts_schema_migrations` |

Every table, and every index and constraint a migration names, carries its service's prefix, so schemas cannot collide in a shared database. No service reads another service's tables, and no foreign key crosses services. The board stores the creator's accounts user id on each item and reads the display name from the accounts API when it returns items, so the name is the creator's current one. A creator that accounts no longer knows is shown with an empty name.

Migrations are [golang-migrate](https://github.com/golang-migrate/migrate) SQL files under each service's `internal/store/migrations`, embedded in the binary. Up and down files are separate, so sqlc can take only the `.up.sql` files as its schema. Queries are SQL in `query.sql` and generated with sqlc (`database/sql`, no ORM). Accounts, stations, and the board each migrate on startup, in any order, and golang-migrate locks, so running migrate again does not corrupt the schema. `tests/schemas_test.go` checks that one shared database and separate databases end up with the same schema.

Databases created before ADR 0001 upgrade in place on startup: the renames keep every row, accounts moves its history from `schema_migrations` to `accounts_schema_migrations`, and the board drops its foreign key to `users`. Moving a service to a database of its own after that is a copy of its prefixed tables, migration history included, and a DSN change.

Users are keyed by `(issuer, subject)`. Sessions are random UUIDs.

## Image

Published to `ghcr.io/izmno/assemble` (the name is lowercase). <!-- pragma: allowlist secret -->

The image carries `ASSEMBLE_VERSION`: the release tag, `main-` plus the first 12 characters of the commit, or `dev`.

| Push | Tags |
| --- | --- |
| `main` | `edge`, `main`, and the full git commit SHA |
| tag `v*` | `vX.Y.Z`, `X.Y.Z`, `X.Y`, `X`, and `latest` |

Pull requests build the image and run the compose login flow. They do not push.

## Release

Run the **release** workflow from the Actions tab on `main`. Pass a SemVer version (`0.1.7` or `v0.1.7`). The workflow creates annotated tag `vX.Y.Z`, publishes the image and Helm chart, then creates the GitHub Release. Leave notes empty to generate them from GitHub.

```bash
docker pull ghcr.io/izmno/assemble:edge # pragma: allowlist secret
```

The image is multi-arch (`linux/amd64`, `linux/arm64`). It ends in `gcr.io/distroless/base-debian12:nonroot`, so it has CA certificates for the HTTPS issuer and runs as a non-root user. There is no separate web server image. The dashboard is compiled into the binary.

Hashed files under `/assets/` are cached for a year (`public, max-age=31536000, immutable`). `index.html` and the SPA fallback use `Cache-Control: no-cache`. A missing hashed file is a 404, not the shell. `/api` and `/auth` stay on the API router, including unknown paths under those prefixes.

Shutdown waits 5 seconds in the draining state before stopping the listener, so a readiness check fails while requests are still served.

## Helm

The chart is `deploy/helm/assemble`. It does not install MySQL. You bring the database and set `ACCOUNTS_DB_DSN`, `STATIONS_DB_DSN`, `BOARD_DB_DSN`, and `ARTIFACTS_DB_DSN`. They can name one shared database or one database each. It does not install object storage either. Set `artifacts.s3.endpoint` to an S3-compatible server such as `https://s3.example.com`, and put `ARTIFACTS_S3_ACCESS_KEY` and `ARTIFACTS_S3_SECRET_KEY` in the Secret. An existing Secret used through `secrets.existingSecret` must also contain `ARTIFACTS_DB_DSN`, `ARTIFACTS_S3_ACCESS_KEY`, and `ARTIFACTS_S3_SECRET_KEY`.

`mode: all` is the default: one Deployment with args `["all"]`. `mode: split` is one Deployment per key under `services`. Published charts set `appVersion` and the default image tag to the release version without the `v` (`1.2.3` when the git tag is `v1.2.3`).

```bash
helm install assemble oci://ghcr.io/izmno/charts/assemble --version 1.2.3 # pragma: allowlist secret
```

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

`secrets.existingSecret` uses a Secret you already created. Keys are the environment variable names. `ingress.annotations` is empty unless you set some. `ingress.className` is omitted when empty. The pod runs as uid 65532 with a read-only root filesystem. Startup and liveness probes call `/healthz`. Readiness calls `/readyz`.

The **release** workflow, or a `v*` tag push, publishes the chart to `oci://ghcr.io/izmno/charts/assemble`. # pragma: allowlist secret
Pull requests lint and render the chart. Pushes to `main` do not publish it.

## Adding a service

The binary and the image pick services up from `cmd/assemble/registry.go`. No Dockerfile change.

1. Create `services/<name>` with the same shape as `services/accounts`: a config struct loaded by groundwork under the prefix `<NAME>_`, plus `Run`, `Mount`, and `Healthcheck`.
2. `Run` is the standalone process. It should listen on its own HTTP address when it has an API.
3. `Mount(ctx, app, deps) (http.Handler, error)` registers groundwork services (database pools, background workers) on the shared app and returns the HTTP handler other services call. Return nil when nothing calls it in-process. Do not listen in `Mount` unless this service is the public edge. The gateway listens in `assemble all`. The mcp service listens only when `MCP_PUBLIC_URL` is set, on `MCP_HTTP_ADDR`, which `assemble all` does not ignore. Internal APIs stay off the public port.
4. Append the service to `serviceList`. Order is startup order. A service may call handlers registered by earlier entries: `deps.Handler(name)` with `pkg/inproc` and `inproc.BaseURL`. Keep the remote base URL for `Run`, so a compose file can still run one container per service.
5. Add `api/<name>.yaml` and an oapi-codegen config when the service has an HTTP API. `task gen` should regenerate it.
6. For `mode: split`, add `services.<name>` in `deploy/helm/assemble/values.yaml` with `args`, `env`, and `secretEnv`. The deployment template already ranges that map. For `mode: all`, add any new variables to `all.env` and `all.secretEnv`.

`assemble <name>` and `assemble all` both start working from that registry entry. Put the new environment variables in the compose files and in the table above.

## API

`api/gateway.yaml` is the contract the frontend builds against.

- `GET /auth/login?redirect=<path>` → `302` to the IdP. `redirect` must be a relative path; anything else becomes `/`.
- `GET /auth/callback` → sets the session cookie and `302`s to that path. Failures `302` to `/?error=login_failed`.
- `POST /auth/logout` → `204`. Requires `X-Requested-With: assemble`.
- `GET /api/me` → `200` user or `401`.
- `GET /api/version` → `200` `{ "version": "..." }`. Cookie session or API key. `401` unauthenticated.
- A refused API key is `401` with message `invalid API key`.
- `PATCH /api/me` with `{ "displayName": "..." }` → `200` user. Same header.
- `GET /api/me/api-keys` → `200` `{ "apiKeys": [...] }`, newest first, or `401`. Needs a browser session.
- `POST /api/me/api-keys` with `{ "name": "ci-bot" }` → `201`. The secret is returned once and the response sends `Cache-Control: no-store`. Requires `X-Requested-With: assemble`. `400` `invalid_request`, `401`, `403`, `409` `limit_reached`.
- `DELETE /api/me/api-keys/{keyId}` → `204`. Same header. `401`, `403`, `404` `not_found`. An API key on these three routes is `403` `session_required`.
- `GET /api/me/mcp-sessions` → `200` `{ "sessions": [...] }`, newest activity first. Cookie session or API key. `clientVersion` is null when unknown. `status` is `active` when last activity was 5 minutes ago or less, otherwise `idle`. None is `{"sessions":[]}`. `401` when unauthenticated. `500` `internal`.
- `DELETE /api/me/mcp-sessions/{sessionId}` → `204`. Cookie callers send `X-Requested-With: assemble`. Ending a session makes that tool's next request get `401` and it must be approved again. For a session made with an API key, ending it stops that key working on `/mcp` for good (the key still works on `/api`; create a new key to connect again). `401`, `403`, `404` `not_found`, `500` `internal`.
- The routes list data only when mcp runs in the same process with connection records on (`MCP_PUBLIC_URL` and `MCP_DB_DSN` set); otherwise the list is empty.
- `GET /api/artifact-types` → `200` `{ "types": [...] }` in the artifacts service order, or `401`. `503` `unavailable` when the artifacts service cannot be reached.
- `POST /api/artifact-types` with `{ "name", "kind", "maxBytes"? }` → `201` type. Cookie callers send `X-Requested-With: assemble`. An API key is accepted without that header. `400` `invalid_request`, `unsupported_kind`, or `limit_above_global`. `401`, `403`, `409` `name_taken`, `503` `unavailable`.
- `GET /api/artifact-types/{typeId}` → `200` type, or `401`, `404` `not_found`, `503` `unavailable`.
- `GET /api/stations` → `200` `{ "stations": [...] }` ordered by position, or `401`.
- `GET /api/line/summary?days=<1 to 30>` → `200` `{ "inbox": { "waiting": N }, "stations": [...], "sendBacks": [...] }`. `days` defaults to 7. Cookie session or API key. `inbox.waiting` is the number of non-rejected Inbox items with no active claim; when the line has no stations, every non-rejected Inbox item is waiting. `stations` follows the line and includes stations with no items, with a count for each status. Rejected items are omitted from each station's counts. Each station also has a `working` list of active claims, ordered by item number, with `itemId`, `itemNumber`, `by` (display name, or empty when the account is gone), `role`, and `expiresAt`. A claimed Inbox item appears in the first station's `working` list. `sendBacks` counts work sent back between stations in that window. `400` `invalid_request` when days is not an integer from 1 to 30. `401` when unauthenticated.
- `GET /api/line/send-backs?fromStationId=<id>&toStationId=<id>&days=<1 to 30>` → `200` `{ "sendBacks": [...] }`. `days` defaults to 7. Cookie session or API key. One entry per send-back in that window from `fromStationId` to `toStationId`, newest first, with the item's current title and status. An item sent back twice is listed twice. An empty arc or unknown station ids return an empty list. `400` `invalid_request` when a station id is missing or `days` is not an integer from 1 to 30. `401` when unauthenticated.
- `POST /api/stations` with `{ "name", "artifact", "position"? }` → `201` station. Same CSRF header. `400` `invalid_request`, `409` `name_taken`.
- `GET /api/stations/{stationId}/config` → `200` configuration, or the default (`revision` 0, `updatedAt` null) when that station has never been saved. `401` or `404` `not_found`.
- `PUT /api/stations/{stationId}/config` replaces the whole configuration when `revision` matches. Same CSRF header. `200` with `revision` increased by one. `400` `invalid_request`, `404` `not_found`, `409` `revision_conflict` (nothing is changed). `updatedAt` in the body is ignored.
- `GET /api/work?role=<builder|inspector>&stationId=<station id>` → `200` `{ "work": [...] }`, oldest status change first, at most 200. `stationId` is optional. Cookie session or API key. Each entry has the item, station, instructions, current artifact or null, feedback, and `claim`. `work` and `feedback` are arrays. A builder list with no station, or with the first station, includes Inbox items in progress, reported at the first station after that station's items. `400` `invalid_request`, `401`, `500`.
- `POST /api/work/{itemId}/claim` with `{ "role": "builder" | "inspector" }` → `200` `{ "claim": { "by", "role", "expiresAt" } }`. The lease is 30 minutes. Claiming the same role again renews it. A builder may claim an Inbox item; the claim is for the first station and the item stays in the Inbox. Cookie callers send `X-Requested-With: assemble`. `400` `invalid_request`, `401`, `403`, `404` `not_found`, `409` `already_claimed`, `409` `not_claimable`, `409` `no_stations`, `500`. `no_stations` means the line has no stations.
- `DELETE /api/work/{itemId}/claim` → `204` when the claim was released or there was nothing to release. Cookie callers send `X-Requested-With: assemble`. `401`, `403`, `404` `not_found`, `409` `already_claimed`, `500`.
- `GET /api/items` → `200` `{ "items": [...] }`, newest first, at most 200, or `401`. Every item includes `claim`, an active claim or null.
- `POST /api/items` with `{ "title", "description", "source", "stationId"? }` → `201` item, including `claim`. `description`, `source`, and `stationId` may be omitted. Without `stationId` the item is in the Inbox. A station on the line starts the item there; any other station id is `400` `invalid_request`. Cookie callers send `X-Requested-With: assemble`. An API key is accepted without that header. `401` without credentials.
- `GET /api/items/{itemId}` → `200` item, the same fields as one entry of `GET /api/items`, including `claim`. `401`. An unknown item is `404` `not_found`.
- `GET /api/items/{itemId}/send-backs` → `200` `{ "sendBacks": [...] }`, newest first. Cookie session or API key. No `X-Requested-With` header. Each entry has `fromStationId` (the station where the send-back was decided), `targetStationId` (the station the item returned to), and `at` (RFC 3339 UTC). An item sent back several times is listed once per send-back. None is `{"sendBacks":[]}`. An unknown item is `404` `not_found`. `400` `invalid_request` when the item id is invalid. `401` when unauthenticated. `500` `internal`.
- `GET /api/items/{itemId}/artifacts` → `200` `{ "artifacts": [...] }`, newest first, at most 500, from every station, without content. `401`. An unknown item is `404` `not_found`. An item with no versions returns an empty list.
- `GET /api/items/{itemId}/artifacts/{version}?stationId=<station id>` → `200` artifact with content and inspections. Any status is returned. `400` `invalid_request` for a bad version or stationId. `401`. `404` `not_found` with message `item not found` or `artifact not found`.
- `POST /api/items/{itemId}/artifacts` with `{ "content", "type"?, "note"? }` → `201` artifact. `type` and `note` may be omitted. An Inbox item in progress is accepted: version 1 is stored at the first station and the item moves there. Cookie callers send `X-Requested-With: assemble`. `400` `invalid_request`, `401`, `403`, `404` `not_found`, `409` `not_accepting_artifact`, `409` `no_stations`. `no_stations` means the line has no stations. `not_accepting_artifact` is an item whose status is not in progress or changes requested, or an Inbox item that is not in progress.
- `POST /api/items/{itemId}/artifacts/{version}/inspection` with `{ "verdict", "kind"?, "findings"?, "summary"? }` → `200` artifact. Cookie callers send `X-Requested-With: assemble` and record kind `human`. An API key records kind `agent` unless `kind` is `human` or `agent`. `400` `invalid_request`, `401`, `403`, `404` `not_found`, `409` `not_inspectable`, `409` `already_claimed`.
- `GET /api/items/{itemId}/messages` → `200` `{ "messages": [...] }`, oldest first. `stationId` is optional: omitted reads the item's current station (the Inbox when it has none), `inbox` reads the Inbox, and a station id reads that station. `400` `invalid_request`, `401`, `404` `not_found` with message `item not found`.
- `POST /api/items/{itemId}/messages` with `{ "kind", "role"?, "body", "replyTo"? }` → `201` message. Cookie callers send `X-Requested-With: assemble` and post as human. API key callers may send role `builder` or `inspector`. `400` `invalid_request`, `401`, `403`, `404` `not_found`.
- `POST /api/items/{itemId}/review` with `{ "decision", "targetStationId"?, "comment"? }` → `200` item. `decision` is `approve`, `request_changes`, or `send_back`. Cookie callers send `X-Requested-With: assemble`. Cookie session or API key. `400` `invalid_request`, `401`, `403`, `404` `not_found`, `409` `not_reviewable`, `409` `open_questions`, `409` `inspection_blocking`, `409` `send_back_not_allowed`.
- `GET /api/events` → `200` `text/event-stream`. Cookie session or API key. No `X-Requested-With` header. The stream starts with `retry: 3000`. A board entry is `id: <seq>` and `event: item.changed` or `event: message.created`, with data `{"itemId","stationId","at"}`. `stationId` is null for the Inbox. `at` is RFC 3339 UTC. `event: station.changed` has data `{"stationId","at"}` and no id. `event: resync` has data `{}` and no id, and means refetch everything. A `: ping` comment is sent after 25 seconds without a write. The optional `Last-Event-ID` header is the last board sequence the client has seen; when it is still available the stream replays newer board entries and then continues live, and otherwise sends one resync and continues live. A station change reaches streams on the gateway process that handled that write. `401` when unauthenticated, with message `invalid API key` when the key is refused.

```json
{
  "id": "4f1c0b4e-6c2a-4f0a-9d1e-2b7a6c8d9e10",
  "email": "ada@example.com",
  "displayName": "Ada Lovelace",
  "avatarUrl": null,
  "createdAt": "2026-12-08T12:00:00Z"
}
```

Errors are `{ "error": { "code": "unauthenticated", "message": "..." } }`.

Liveness is `GET /healthz` and readiness is `GET /readyz` on each service. They are not part of the public API. The gateway's readiness also checks accounts, stations, and the board, including in `assemble all`. The artifacts service answers `/healthz` while the process is running and `/readyz` when MySQL and the bucket both answer.
