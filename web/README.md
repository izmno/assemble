# Assemble web

React dashboard for Assemble. It is a static single-page app: the gateway on the same origin owns the cookie session, and this package never stores a token.

## Stack

TypeScript (strict), Vite, React 19, TanStack Router (file-based), TanStack Query, React Hook Form, Zod, shadcn/ui, Tailwind CSS 4, openapi-typescript, openapi-fetch, Vitest, Testing Library, Playwright, Mock Service Worker, and Biome. Packages are installed with pnpm.

TypeScript is pinned to 6.0. `openapi-typescript` 7.13 talks to the TypeScript compiler API and does not run on TypeScript 7 (`ts.factory` is missing). Stay on 6 until that generator supports 7.

## Layout

```
web/
  openapi/gateway.yaml     temporary API contract (see below)
  src/routes               file-based routes
  src/components           shell, pages, and shadcn/ui
  src/lib/api              generated types, fetch client, query hooks
  src/mocks                MSW handlers shared by dev:mock and Vitest
  e2e                      Playwright, mock-mode build
  nginx/default.conf       container server config
```

`src/lib/api/schema.d.ts` and `src/routeTree.gen.ts` are generated. Do not edit them.

## Scripts

| Script              | What it does                                                       |
| ------------------- | ------------------------------------------------------------------ |
| `pnpm dev`          | Dev server. Proxies `/api` and `/auth` to `http://localhost:8080`. |
| `pnpm dev:mock`     | Same server with MSW. No gateway required.                         |
| `pnpm gen`          | Regenerates the API types and the route tree.                      |
| `pnpm check`        | Biome and `tsc`.                                                   |
| `pnpm test`         | Vitest.                                                            |
| `pnpm test:e2e`     | Builds in mock mode and runs Playwright against `vite preview`.    |
| `pnpm build`        | Production static build in `dist/`.                                |
| `pnpm build:mock`   | Static build with MSW enabled.                                     |
| `pnpm preview`      | Serves `dist/` and proxies `/api` and `/auth` to the gateway.      |
| `pnpm preview:mock` | Serves a mock-mode build with no proxy.                            |

`pnpm gen:check` regenerates and fails if the committed generated files drifted.

## Run it

Install once from `web/`:

```sh
pnpm install
pnpm gen
```

Mock mode, no gateway:

```sh
pnpm dev:mock
```

Open the printed URL. You land on the sign-in page. **Sign in** is a normal navigation to `/auth/login?redirect=<path>`. In mock mode the dev server returns the SPA for that URL, MSW records a session in `sessionStorage`, and the app returns you to the path you asked for. The mock user is Ada Lovelace (`ada@assemble.dev`).

Against the gateway:

```sh
pnpm dev
```

The gateway must be listening on `http://localhost:8080`. Sign-in leaves the SPA entirely (`GET /auth/login`), the identity provider sets the session cookie, and the browser comes back to `redirect`.

## API contract

`openapi/gateway.yaml` is a local copy of the gateway contract so the client can be generated before `api/gateway.yaml` exists. After the backend merges, point `pnpm gen` at `../api/gateway.yaml` and delete the copy if the documents match.

The client is `openapi-fetch` wrapped in TanStack Query hooks (`src/lib/api/me.ts`). Every request uses `credentials: "include"` and sends `X-Requested-With: assemble`.

The gateway has to match this behavior:

- `GET /auth/login?redirect=<path>` responds **302** to the identity provider. This is a full-page navigation, not a `fetch`. `redirect` is a relative path (`/settings`, not an absolute URL). Reject anything else and fall back to `/`. After the identity provider returns, the browser loads that path and `GET /api/me` succeeds.
- `POST /auth/logout` responds **204** with an empty body and clears the session cookie. Require header `X-Requested-With: assemble`.
- `GET /api/me` responds **200** with `{ id, email, displayName, avatarUrl, createdAt }` or **401** with the error body below. `id` is a uuid, `avatarUrl` is a string or `null`, `createdAt` is RFC3339.
- `PATCH /api/me` with `{ displayName: string }` responds **200** with the updated user. Require the same CSRF header. **401** when there is no session.
- Every error body is `{ error: { code: string, message: string } }`. The UI shows `message`. A **401** from any request other than the session probe sends the user to the sign-in page.
- The session is a cookie on this origin. The browser does not send or store a bearer token. The cookie name is the gateway's choice.

The settings form rejects an empty display name and names longer than 80 characters before it calls the API. That limit is only in the UI. The gateway's `displayName` is a string; persist the value you accept and return it on the user.

## Tests

Vitest covers the auth guard (401 shows sign-in, 200 shows the shell) and the profile form (save, optimistic name, validation, API error). MSW runs in Node.

Playwright drives a production build compiled with `VITE_MOCK_API=true`: sign-in page, mocked session, edit display name, log out.

```sh
pnpm exec playwright install chromium
pnpm test:e2e
```

## Docker

Build a local image named `assemble-web`. The workflow builds it and does not push it.

From this directory:

```sh
docker build -f ../deploy/docker/web.Dockerfile -t assemble-web .
```

From the repo root:

```sh
docker build -f deploy/docker/web.Dockerfile -t assemble-web web
```

The image builds the static files with Node and pnpm, then nginx serves them on port **8080** (`nginxinc/nginx-unprivileged`). Hashed files under `/assets/` are cached for a year. `index.html` is `Cache-Control: no-cache`. Unknown paths fall back to `index.html`. nginx serves static files; TLS and HSTS are the deployer's concern.

## Theme

Light and dark follow the operating system (`prefers-color-scheme`). There is no manual toggle in this version.
