# 0003. An OAuth facade in front of the identity provider, for MCP client registration

- Status: Proposed
- Date: 2026-12-26

## Context

MCP clients such as claude.ai, Claude Desktop and Claude Code connect to `https://assemble.izmno.be/mcp`. The `mcp` service accepts two credentials: an Assemble API key (`asm_…`) and a bearer JWT from the identity provider (authentik, `https://accounts.izmno.be`). It serves RFC 9728 protected resource metadata that points clients at that provider.

Sign-in with the identity provider does not work for a client that knows only the MCP URL, because such a client must first obtain a `client_id`. The MCP authorization specification gives clients this order (2025-11-25 and the current draft): pre-registered credentials, then a Client ID Metadata Document (CIMD), then Dynamic Client Registration (DCR), then asking the user. Claude uses CIMD only when the authorization server metadata has `client_id_metadata_document_supported: true` **and** lists `none` in `token_endpoint_auth_methods_supported`. Otherwise it falls back to DCR, and it registers a new client on every fresh connection.

authentik 2026.11 supports neither mechanism usefully. It has no CIMD (planned for 2027.2, [authentik#27431](https://github.com/goauthentik/authentik/issues/27431)). Its DCR is an Enterprise feature and needs a bearer token. Today the only OAuth route is a pre-registered client entered by hand in each client (`--client-id` in Claude Code, "Your own OAuth client" in claude.ai), which needs the client secret to be shared with every user. We want both CIMD and DCR to work, so that a user can add Assemble with only its URL, and we do not want to wait for or depend on authentik for either.

The specification also moves in one direction. The draft revision deprecates DCR "as of protocol version `2026-07-28`" and keeps it for at least twelve more months. New clients will use CIMD. Older clients keep needing DCR for some time.

Facts about the existing code that shape the decision:

- **Users are identified by the pair (issuer, subject).** `accounts_users` has a unique key on `(issuer, subject)`, and the `mcp` service resolves a token with `accounts.Lookup(issuer, subject)`. In authentik the issuer is per application (`…/application/o/<slug>/`), so only the existing `assemble` provider yields tokens that map to existing accounts. A second provider would produce different issuers and no matching accounts.
- **The verifier is `go-oidc`** against one issuer, with accepted audiences from `MCP_OIDC_AUDIENCES`. Today the issuer is both the token issuer and the authorization server named in the metadata.
- **Connection records are keyed by the token's client.** `mcp_connections` has a unique key on `(user_id, client_key)`, with the key built from the `client_id` or `azp` claim, and revocation uses `revoked_before` against the token's issue time.
- **The `mcp` service is stateless** (ADR 0002), and so is the gateway apart from the session cookie.

## Decision

Add a small service, `oauth`, that acts as the **authorization server towards MCP clients** and uses authentik **behind it**. authentik keeps authenticating users and keeps issuing, signing and refreshing every token. The service never mints a token.

```text
MCP client ── metadata, /register, /authorize, /token ──► oauth (facade)
                                                            │  sealed state, sealed codes
                                                            └─► authentik (client "assemble")
MCP client ── bearer token issued by authentik ───────────► mcp (resource server)
```

### Placement and shape

1. **A new service, `services/oauth`**, built into the same binary like the others. It runs inside `assemble all` and as its own process (`assemble oauth`), is mounted by the ingress on the Assemble host under `/oauth`, and is stateless. It has no database. ADR 0001 has nothing to apply to it. If it ever needs one, it takes the prefix `oauth_` and its own DSN and migration table.

2. **Issuer and metadata.** The issuer is `https://assemble.izmno.be/oauth`. The service serves RFC 8414 metadata at the path-insertion URL `/.well-known/oauth-authorization-server/oauth`. It does not serve OpenID Connect discovery, because it is not an OpenID provider (it has no `jwks_uri`). The metadata contains:
   - `issuer`, `authorization_endpoint`, `token_endpoint`, `registration_endpoint`;
   - `response_types_supported: ["code"]`, `grant_types_supported: ["authorization_code", "refresh_token"]`;
   - `code_challenge_methods_supported: ["S256"]`;
   - `token_endpoint_auth_methods_supported: ["none"]`;
   - `client_id_metadata_document_supported: true`;
   - `authorization_response_iss_parameter_supported: true`;
   - `scopes_supported` from the configuration.

3. **The `mcp` service's metadata changes in one way.** A new setting, `MCP_OIDC_AUTHORIZATION_SERVER`, is the value advertised in `authorization_servers` of `/.well-known/oauth-protected-resource`. It defaults to `MCP_OIDC_ISSUER`, so nothing changes until it is set. Token verification still uses `MCP_OIDC_ISSUER` (authentik) and `MCP_OIDC_AUDIENCES` (`assemble`). The `resource` value in the metadata stays the exact MCP URL, including the path, as Claude requires.

4. **The upstream client is the existing authentik provider `assemble`.** The service signs users in as that client, with the facade's `https://assemble.izmno.be/oauth/callback` added as a second redirect URI. Tokens therefore keep the issuer, subject and audience that `accounts` and `mcp` already understand. The facade holds that client's secret. It needs the `refresh_token` grant and the `offline_access` scope enabled on the provider.

### Client registration

5. **Order.** The service resolves a `client_id` in this order: a configured static client, then a CIMD URL, then a DCR record. A `client_id` that starts with `https://` is treated as a CIMD URL. DCR `client_id`s never start with `https://` (CIMD draft §9.1).

6. **CIMD, allowlist only.** The service fetches a client's metadata document only for URLs on a configured allowlist of exact URLs. Open acceptance of any HTTPS URL is not offered. An allowlist entry names the URL and the redirect URIs it may use, so that even a changed document cannot widen where codes are sent. The initial entries are the documents Claude publishes, `https://claude.ai/oauth/claude-code-client-metadata` (Claude Code) and `https://claude.ai/oauth/mcp-oauth-client-metadata` (hosted apps). Which URL claude.ai actually sends is confirmed during implementation and the list is corrected to match. The fetch follows draft-ietf-oauth-client-id-metadata-document-03:
   - `client_id` is `https`, has a path other than `/`, no userinfo, no fragment, no dot segments, and is compared by simple string comparison without normalization (§3);
   - the request is a `GET` with `Accept: application/json`; any status other than 200 is an error; redirects are **not** followed (§6, §6.1);
   - at most 5 KB is read, and reaching the limit before the end is an error (§10.11); the whole fetch has a 5-second timeout;
   - connections are refused to special-use addresses (RFC 6890) and the check runs on the address actually dialed, after DNS resolution, so a rebinding answer cannot slip through (§10.7); URLs inside the document are never fetched;
   - the document's `client_id` must equal the URL fetched; `client_secret`, any shared-secret `token_endpoint_auth_method`, `jwks` and `jwks_uri` make the document invalid, because the service accepts public clients only (§4.1, §5);
   - `grant_types` and `response_types` are intersected with what the service supports, and an empty result is `invalid_client` (§6);
   - the document is cached with a minimum of 5 minutes and a maximum of 1 hour, honouring `Cache-Control`; errors and invalid documents are not cached, and a transient failure does not discard a valid cached copy (§6.1, §6.2);
   - `logo_uri` is never displayed or fetched, so no image proxy is needed (§10.9).

7. **DCR, public clients only, stateless.** `POST /oauth/register` (JSON, RFC 7591) accepts `token_endpoint_auth_method: none`, `grant_types` within `authorization_code` and `refresh_token`, `response_types: ["code"]`, a `client_name`, an `application_type`, and `redirect_uris`. Each redirect URI must be an exact entry of the allowlist, or an `http` loopback URI (`localhost`, `127.0.0.1`, `[::1]`) of which the port is ignored when matching. There is no `client_secret` and no RFC 7592 management. The returned `client_id` is a **sealed record** of the registration (rule 12) with a 30-day expiry, so nothing is stored and the many registrations Claude makes need no cleanup. Registration is rate limited per client address.

8. **Redirect URIs** are matched by exact string comparison against the registered or documented values, with one exception: for `http` loopback URIs on `localhost`, `127.0.0.1` and `[::1]` the port is ignored, as RFC 9700 §4.1.3 allows and Claude Code needs.

### Authorization

9. **`GET /oauth/authorize`** rejects the request, without redirecting to the client, when `client_id` or `redirect_uri` is invalid. Otherwise it requires `response_type=code`, `code_challenge` with `code_challenge_method=S256`, and, when present, a `resource` equal to the MCP resource URL (otherwise `invalid_target`). The scope requested upstream is fixed by configuration, and the client's `scope` can only narrow what is shown.

10. **Consent.** Every sign-in shows a consent page before the user is sent to authentik, because the facade uses one fixed upstream client for every dynamic client (MCP authorization, security section: proxies using a static client ID "MUST obtain user consent for each dynamically registered client"). The page shows the client's name **and the host of its `client_id`**, the host of the redirect URI, the resource, and what the access allows. It states plainly that `client_name` is self-asserted. It has Approve and Deny buttons in a form with a CSRF token, and the response has a strict CSP and `frame-ancestors 'none'`. Consent is not remembered in the first version.

11. **Upstream redirect.** After approval, the service redirects to authentik with its own `client_id`, its own callback, the client's `code_challenge` (so authentik verifies PKCE itself), and a sealed `state`. The sealed state holds the client's `client_id`, `redirect_uri`, `state` and `code_challenge`, an expiry of 10 minutes, and a nonce that is also set in a `__Host-` cookie. `/oauth/callback` rejects a callback whose state does not open, has expired, or does not match the cookie.

12. **Sealing.** All values handed to a browser or client that the service must read back are sealed with an AEAD (XChaCha20-Poly1305), with a purpose label as associated data (`state`, `code`, `client`, `refresh`) and an expiry inside. The key is `OAUTH_SEALING_KEY`, 32 random bytes, kept in the `assemble-app` Secret. A key identifier prefix lets a new key be added while the old one still opens values.

13. **The authorization response** carries the facade's own code, `state`, and `iss` set to the facade's issuer (RFC 9207). The code is a sealed envelope around authentik's code and the `client_id` and `redirect_uri` it was issued for, valid for 60 seconds. An error from authentik is passed to the client's redirect URI with the same `iss`.

### Tokens

14. **`POST /oauth/token`** accepts `application/x-www-form-urlencoded`. It accepts only public clients: a request that carries a client secret or assertion is `invalid_client`.
    - For `authorization_code`, it opens the envelope, checks that `client_id` and `redirect_uri` match the ones sealed in it, and sends authentik's code to authentik's token endpoint with the facade's client credentials and the client's `code_verifier`. A `resource`, if present, must equal the MCP resource URL.
    - For `refresh_token`, it opens the refresh envelope, checks the `client_id`, and sends the upstream refresh token to authentik.
    - On success it returns authentik's response with the **access token and ID token unchanged**, and with any refresh token **sealed** into an envelope bound to the `client_id`. On failure it maps authentik's error to a standard OAuth error, using `invalid_grant` for a refresh token that is no longer valid.
    - The upstream call has a timeout of 8 seconds, because Claude gives the token endpoint 10.

15. **Refresh token rotation depends on authentik** and is **verified before this ADR is accepted** (see Open questions). The specification requires rotation for public clients. The facade is stateless and cannot add rotation or reuse detection itself. If authentik does not rotate, the design changes: the service gets a small store (`oauth_` tables) that records the current refresh token per grant and revokes the grant when an old one is replayed.

16. **The `mcp` service verifies the facade's tokens exactly as it verifies authentik's today**, because they are authentik's tokens. Only the audience setting changes: `MCP_OIDC_AUDIENCES=assemble`.

### Edges

17. **CORS** is allowed on the metadata endpoints and on `/oauth/token` and `/oauth/register` only for the origins that browser-based clients need (initially none beyond `https://claude.ai`). `/oauth/authorize` and the consent page allow none.

18. **Logging** never contains codes, tokens, refresh tokens, sealed values, the client secret or `Authorization` headers. It records the client's host, the outcome, and a short error code. Responses from `/authorize`, `/token`, `/register` and the consent page carry `Cache-Control: no-store`.

19. **Egress.** The service needs the identity provider and, for CIMD, the public internet. The Kubernetes network policy and `docs/networking.md` in `izmno-cloud` change with the deployment. The MCP endpoint is called from Anthropic's published outbound ranges (`160.79.104.0/21`, `153.61.208.0/20` at the time of writing), so a WAF in front of the host must not block them or the `/.well-known/` and `/oauth/` paths.

## Alternatives considered

- **The facade issues its own tokens** (a full authorization server: own signing keys, refresh store, per-client audiences and claims; for example `giantswarm/mcp-oauth`, which supports CIMD, DCR, RFC 8707, rotation with reuse detection and a consent page, but has no MySQL store and its built-in logins are Google, GitHub and Dex). This gives per-client tokens and full control of rotation and revocation. It also needs key management and a refresh-token store, and it changes the issuer and subject that `accounts` and `mcp` see, so identities would need a mapping. It is a larger and riskier security surface than this problem needs. We keep it as the fallback if rule 15's check fails or per-client revocation becomes a requirement.
- **Wait for authentik 2027.2 CIMD.** This removes the facade for CIMD but not for DCR or for the clients that still use it. The facade is built to be removable: pointing `MCP_OIDC_AUTHORIZATION_SERVER` back at authentik bypasses it.
- **Pre-registered client only.** Works today with no code, but needs the secret handed to each user, and claude.ai shows "Your own OAuth client". Not suitable for anyone but the owner.
- **A pass-through proxy that creates one authentik provider per client**, through authentik's API. It needs an API token that can create providers, fills authentik with providers, and each provider has its own issuer, which breaks account lookup.
- **`Kumbuka-ai/cimd-proxy`** (Python). Young, one vendor, documented against Keycloak only.
- **API keys only.** Remains supported and is the right choice for scripts, but does not meet the goal.

## Consequences

Positive:

- Claude and any other client that implements CIMD or DCR can connect with only the MCP URL.
- authentik still holds the only signing keys and the only refresh tokens. The facade holds no user data, no tokens and no database, so a restart or a second replica loses nothing.
- `accounts`, `mcp` and the connection records work with the same issuer and subject as before. The only change in `mcp` is one setting.
- The service can be removed by changing one setting once authentik supports the mechanisms.

Negative:

- **Every OAuth client looks like `assemble` to the `mcp` service.** The `azp` claim of all tokens is the upstream client, so the connection record key `(user_id, client_key)` is the same for every OAuth client of a user, and `revoked_before` revokes all of them together. The client's name still comes from the MCP `clientInfo`. Per-client connection records and revocation need per-client tokens, which is the alternative above.
- The facade can bind codes and refresh tokens to a client, but it cannot constrain what authentik issues, so scopes and lifetimes are authentik's.
- We carry a security-sensitive component: it fetches URLs on behalf of users, handles authorization codes and renders a consent page. It needs the checks in the rules above, tests for each of them, and review.
- Dynamic registrations expire after 30 days instead of being listed anywhere, so there is nothing to revoke a single registration. Revoking a client means removing it from the allowlist, or rotating `OAUTH_SEALING_KEY`, which invalidates all of them.
- The specification and the CIMD draft are still moving (CIMD is at draft -03). The service tracks them, and the rules above name the sections they come from.

## Out of scope

- Per-client tokens, per-client revocation and a list of registered clients (see the alternative above).
- Remembered consent.
- OpenID provider features, dynamic client management (RFC 7592), `private_key_jwt` clients and the confidential-client CIMD that Claude can also use.
- Replacing API keys.

## Open questions

These are checked before the status becomes Accepted. The first three decide between this design and the alternative with its own tokens.

1. **Does authentik rotate the refresh token on every use** for the `assemble` provider, and does it return a new one in the same response? (Rule 15.)
2. **What do authentik's access tokens contain?** Is `aud` equal to `assemble`, and is `iss` the issuer `accounts` already stores? Check with a token from a real sign-in.
3. **Does authentik allow a second redirect URI on the `assemble` provider and `offline_access`** without changing the web sign-in, and does it add its own `iss` to the authorization response? (The facade replaces it with its own.)
4. Which `client_id` does claude.ai send, and what does its DCR request contain (`grant_types`, `application_type`, `redirect_uris`)? Anthropic's documentation names `https://claude.ai/oauth/claude-code-client-metadata` for Claude Code and gives `https://claude.ai/api/mcp/auth_callback` as the hosted redirect URI, but does not name the hosted client URL or show the DCR body. Log both during the first real connection.
5. Should consent be remembered for a client and resource (draft §10.12 allows it when scoped to that pair), and for how long?

## Implementation

Not started. The work is split into phases in the project's Notion backlog item "OAuth facade for MCP client registration", which also holds the research this decision rests on:

1. Verify open questions 1 to 3 against authentik.
2. Service skeleton: metadata, consent, `/authorize`, `/callback` and `/token` with a static client, plus the `MCP_OIDC_AUTHORIZATION_SERVER` setting. Claude Code works at this point.
3. CIMD with the allowlist, the fetcher and its tests.
4. DCR with sealed client records.
5. Deployment in `izmno-cloud`: image, ingress, Secret, network policy, `docs/networking.md`, authentik provider settings.
6. Test with the MCP inspector, Claude Code and claude.ai, and record the observed `client_id` and DCR body here.
