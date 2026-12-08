# Assemble

Assemble is a web dashboard for running an AI software factory pipeline as an assembly line of stations, artifacts, and reviews.

This repository is the walking skeleton: a Go gateway, a Go accounts service, and local images for both. The browser UI lives in `web/` and is built separately. The gateway is the only process the browser talks to.

## Layout

| Path | What it is |
| --- | --- |
| `api/gateway.yaml` | Public HTTP API. Spec first. |
| `api/accounts.yaml` | Internal accounts API. The browser does not call it. |
| `services/gateway` | OIDC client, session cookie, `/api` and `/auth`. |
| `services/accounts` | Users and sessions in MySQL. |
| `pkg/httpsvc` | Shared HTTP server lifecycle. |
| `deploy/docker` | Multi-stage distroless images, built locally. |
| `deploy/oidc/mock.json` | Static user for the local mock provider. |

## Auth

The gateway is an OIDC **client**. It is not an identity provider. The issuer URL, client id, client secret, and redirect URL all come from the environment.

`GET /auth/login` starts the authorization code flow with PKCE. The state, nonce, PKCE verifier, and post-login path sit in a short-lived signed cookie (`assemble_oidc`, path `/auth`). The callback verifies the ID token, asks accounts to upsert the user and create a session, and sets `assemble_session`. Tokens never reach the browser.

The session cookie is `HttpOnly`, `Secure` (on by default), and `SameSite=Lax`. Accounts stores the session in MySQL. The first login copies the display name from the IdP. Later logins refresh email, avatar, and last login, and leave the display name alone so `PATCH /api/me` sticks.

### CSRF

`POST /auth/logout` and `PATCH /api/me` require the header `X-Requested-With: assemble`. Combined with `SameSite=Lax`, a cross-site form cannot send the cookie on POST, and a cross-site `fetch` cannot set that header without a CORS preflight. The gateway does not send CORS headers. A missing or wrong header is `403` with `{ "error": { "code": "forbidden", "message": "..." } }`.

Do not add a permissive CORS policy later without keeping this header check, and never reflect an arbitrary `Origin` with credentials.

## Local development

`task dev` builds the images and starts MySQL 8, [navikt/mock-oauth2-server](https://github.com/navikt/mock-oauth2-server) (interactive login off, one static user), accounts, and the gateway.

The mock issuer is `http://oidc.localhost:8090/assemble`. Names under `.localhost` resolve to loopback on the host, which is where curl and the browser follow the authorize redirect. The gateway container reaches that same host via `host-gateway`, so the `iss` claim matches.

```bash
task dev
```

In another terminal, once the gateway is up:

```bash
curl -c /tmp/assemble.cookies -L http://localhost:8080/auth/login
curl -b /tmp/assemble.cookies http://localhost:8080/api/me
```

The mock user is Ada Lovelace (`ada@example.com`). `curl -L` follows the IdP and lands on `/`, which the gateway answers with 404; the session cookie is set on the callback before that. `GET /api/me` then returns the user.

`GATEWAY_SESSION_SECURE` is `false` in compose because the stack is plain HTTP. The default in production is `true`.

Stop it with `task dev:down`.

### Other tasks

| Task | |
| --- | --- |
| `task gen` | Regenerate the oapi-codegen servers and the sqlc query code. |
| `task test` | `go test ./...`, including the OIDC login integration test. |
| `task lint` | `go vet` and golangci-lint. |
| `task build` | Write `bin/gateway` and `bin/accounts`. |

`task gen` runs `scripts/gen.sh` (oapi-codegen v2.9.0 and sqlc v1.31.1). CI fails if the committed generated code is stale. When you add a SQL migration, add its `.up.sql` file to the `schema` list in `sqlc.yaml` as well.

## Configuration

[groundwork](https://github.com/Izmno/groundwork) loads a struct from the environment. Prefixes are `GATEWAY_` and `ACCOUNTS_`. Secret fields also accept a `_FILE` variable (for example `GATEWAY_OIDC_CLIENT_SECRET_FILE`) whose file contents are the value. # pragma: allowlist secret

| Variable | Required | Default |
| --- | --- | --- |
| `GATEWAY_HTTP_ADDR` | | `:8080` |
| `GATEWAY_LOG_LEVEL` | | `info` |
| `GATEWAY_ACCOUNTS_BASE_URL` | yes | |
| `GATEWAY_OIDC_ISSUER` | yes | |
| `GATEWAY_OIDC_CLIENT_ID` | yes | |
| `GATEWAY_OIDC_CLIENT_SECRET` | yes | |
| `GATEWAY_OIDC_REDIRECT_URL` | yes | |
| `GATEWAY_SESSION_SECRET` | yes | at least 32 characters; signs the OIDC cookie |
| `GATEWAY_SESSION_SECURE` | | `true` |
| `GATEWAY_SESSION_COOKIE_NAME` | | `assemble_session` |
| `GATEWAY_SESSION_OIDC_COOKIE` | | `assemble_oidc` |
| `ACCOUNTS_HTTP_ADDR` | | `:8080` |
| `ACCOUNTS_LOG_LEVEL` | | `info` |
| `ACCOUNTS_DB_DSN` | yes | MySQL DSN |
| `ACCOUNTS_SESSION_TTL` | | `168h` |

`parseTime=true` is forced on the application pool. The DSN should name the database, for example `user:pass@tcp(mysql:3306)/assemble`.

Both binaries accept `healthcheck` (exits 0 when `/readyz` is 200). Accounts also accepts `migrate`, which applies the SQL migrations and exits.

## Storage

Migrations are [golang-migrate](https://github.com/golang-migrate/migrate) SQL files under `services/accounts/internal/store/migrations`, embedded in the accounts binary. Up and down files are separate, so sqlc can take only the `.up.sql` files as its schema. Queries are SQL in `query.sql` and generated with sqlc (`database/sql`, no ORM). Accounts migrates on startup. golang-migrate locks, so running migrate again does not corrupt the schema.

Users are keyed by `(issuer, subject)`. Sessions are random UUIDs.

## Images

Build them locally. Nothing is pushed to a registry.

```bash
docker build -f deploy/docker/gateway.Dockerfile -t assemble-gateway:dev .
docker build -f deploy/docker/accounts.Dockerfile -t assemble-accounts:dev .
```

The frontend image, when it exists, is `assemble-web`: an unprivileged nginx serving static files on port 8080. This repository does not build it.

The Go images are multi-stage builds ending in `gcr.io/distroless/base-debian12:nonroot` so they have CA certificates for the HTTPS issuer and run as a non-root user.

Shutdown waits 5 seconds in the draining state before stopping the listener, so a readiness check fails while requests are still served.

## API

`api/gateway.yaml` is the contract the frontend builds against.

- `GET /auth/login?redirect=<path>` → `302` to the IdP. `redirect` must be a relative path; anything else becomes `/`.
- `GET /auth/callback` → sets the session cookie and `302`s to that path. Failures `302` to `/?error=login_failed`.
- `POST /auth/logout` → `204`. Requires `X-Requested-With: assemble`.
- `GET /api/me` → `200` user or `401`.
- `PATCH /api/me` with `{ "displayName": "..." }` → `200` user. Same header.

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

Liveness is `GET /healthz` and readiness is `GET /readyz` on both services. They are not part of the public API.
