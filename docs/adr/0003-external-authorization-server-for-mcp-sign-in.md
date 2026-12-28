# 0003. Assemble consumes an authorization server; it does not provide one

- Status: Proposed
- Date: 2026-12-26

## Context

Assemble has two places where identity matters:

- **Web sign-in.** The gateway is an OpenID Connect relying party. It runs the authorization code flow with PKCE against one issuer, and `accounts` identifies a user by the pair (issuer, subject).
- **MCP.** The `mcp` service is an OAuth 2.0 protected resource. It accepts an Assemble API key (`asm_…`) or a bearer JWT from the same kind of issuer, and it publishes RFC 9728 metadata that names the authorization server. Its optional connection records are keyed by the token's `client_id` (or `azp`) claim, and a connection is revoked by comparing the token's `iat` with a stored time.

An MCP client that knows only the server's URL has to obtain a `client_id` before it can sign anyone in. The MCP authorization specification (2025-11-25 and the current draft) gives clients this order: pre-registered credentials, then a Client ID Metadata Document (CIMD), then Dynamic Client Registration (DCR), then asking the user. Claude uses CIMD when the authorization server metadata has `client_id_metadata_document_supported: true` and lists `none` in `token_endpoint_auth_methods_supported`, and otherwise falls back to DCR. The draft specification deprecates DCR from protocol version `2026-07-28` but keeps it for at least a further twelve months.

Support for these mechanisms differs between identity providers. Some have neither, some offer DCR only in a paid tier or behind a bearer token, and CIMD is new. A user of an identity provider without them can still connect an MCP client, but only by entering a pre-registered client ID and secret by hand.

Assemble is open source and is deployed in different ways. One operator may run a full identity provider, another a small one, another only API keys. This decision must not depend on any one of them, nor on the way the maintainers deploy it.

## Decision

1. **Assemble implements no authorization server.** No service in this repository issues access tokens, refresh tokens or ID tokens, registers OAuth clients, or fetches client metadata documents. The gateway remains an OpenID Connect relying party and the `mcp` service remains a protected resource. Which identity provider issues the tokens is configuration, never code.

2. **Assemble states what it needs from the issuer, and checks what it can.** The requirements are listed below and published as `docs/authentication.md`. They are written for any operator and any provider. Assemble refuses tokens that do not meet the ones it can verify. It does not refuse a provider for lacking an optional feature.

3. **There is one issuer for the protected resource.** The authorization server named in the MCP metadata is the issuer that signs the tokens. A provider that publishes its authorization server metadata under a different issuer than its token issuer is out of scope. A deployment that needs one can put a component in front of its provider. That component is not part of Assemble.

4. **The identity of a user stays (issuer, subject).** Moving to a different issuer, or to a different subject scheme, is an operator task. Assemble provides a supported way to do it (see Implementation) instead of relying on direct edits to its tables.

5. **A separate, general-purpose authorization server is not required and not excluded.** The maintainers plan one as an independent project under a permissive licence. Assemble neither depends on it nor mentions it in code or configuration. Any server that meets the requirements works the same.

### What Assemble requires of the issuer

**Always (web sign-in and MCP bearer tokens):**

- OpenID Connect discovery at `<issuer>/.well-known/openid-configuration`, with `jwks_uri`, so the issuer can be configured by one URL.
- JWT access tokens signed with an algorithm in the accepted list. The default is `RS256`, because that is the default of the verification library. The list is configurable (see Implementation).
- Claims in the access token: `iss`, `sub` (stable and unique per user within the issuer, never reused), `exp`, `iat`, and `aud` containing the MCP resource URL or one of the audiences the operator configured (RFC 8707, RFC 9068).
- A client claim, `client_id` (RFC 9068) or `azp`, that identifies the OAuth client and is **different for different MCP clients**. Connection records and per-connection revocation work per client only if it is. A provider that gives every client the same value still works, but all of a user's OAuth connections then share one record.
- Authorization code flow with PKCE `S256`, advertised in `code_challenge_methods_supported`. The `mcp` metadata is useless to a client without it, because clients refuse to continue.

**For an MCP client that is given only the URL** (the provider needs one of these, or the operator pre-registers a client per user):

- CIMD: `client_id_metadata_document_supported: true` and `none` in `token_endpoint_auth_methods_supported`, or
- DCR (RFC 7591) with a `registration_endpoint` that accepts public clients.

**Recommended:**

- Refresh tokens that rotate on use for public clients, and `offline_access` (the specification requires rotation for public clients).
- A consent step that shows which client is asking, for clients the provider did not know in advance. The specification requires it when a provider uses one fixed upstream client for dynamic clients.
- RFC 9207 `iss` in authorization responses.

Everything else about the provider (user storage, login methods, MFA, federation, admin interfaces) is its own business.

## Alternatives considered

- **Build an authorization server into Assemble** (for example a service next to `accounts`). It would make URL-only sign-in work without extra software. It would also put key management, a refresh-token store, a registration endpoint and a fetcher of client-supplied URLs into a product that is about something else, and every operator would inherit them. The authorization server problem is the same for every application, so it is better solved once, outside.
- **A pass-through component in Assemble that adds CIMD or DCR in front of the operator's provider and relays the provider's tokens.** It makes Assemble depend on the behavior of one provider's tokens, refresh handling and issuer layout. It needs maintenance whenever that provider changes, and it stops being necessary when the provider adds the feature.
- **Accept only API keys and pre-registered clients.** Remains supported and is the right choice for scripts. It does not meet the goal of connecting a client with only the URL.
- **Wait until identity providers add CIMD.** Compatible with this decision. Any provider that adds it starts to work with no change here.

## Consequences

Positive:

- Assemble stays small and independent of how people sign in. Operators choose any provider that meets the requirements, or none, and change it by configuration.
- The security-sensitive parts of an authorization server (token issuing, client registration, consent, fetching client metadata) are not part of this code base.
- Because the requirements are explicit, an operator or a provider's maintainers can check a provider against them before deploying.

Negative:

- URL-only sign-in for MCP clients depends on the operator's provider. An operator without a suitable one has to pre-register clients by hand or use API keys, and the documentation has to make that path easy.
- Assemble cannot make a provider more capable than it is. Some behaviors, such as per-client connection records, depend on how the provider fills `client_id` or `azp`.
- Changing issuers means migrating users (decision 4). That work is ours.

## Out of scope

- How users sign in at the provider, and how they manage their login methods.
- Implementing any provider. That includes the general-purpose project mentioned in decision 5.
- Replacing API keys.

## Open questions

1. Is a configurable list of accepted signing algorithms enough (for example `RS256`, `ES256`, `EdDSA`), or should the verifier accept whatever the provider's discovery document advertises?
2. How should the issuer migration (decision 4) match old and new identities: by an explicit mapping file, by a verified email claim, or by both?
3. Is a `check` command, which fetches a provider's metadata and reports which requirements it meets, enough for operators, or should the same checks also run at startup as warnings?

## Implementation

Not started. The expected changes are small:

- Write `docs/authentication.md`: the requirements above, how the web and MCP flows use them, how to connect Claude and other clients with a pre-registered client when the provider has no CIMD or DCR, and a checklist for provider authors.
- Make the accepted signing algorithms of the `mcp` verifier configurable (`MCP_OIDC_SIGNING_ALGS`), and add the same for the gateway if its library needs it. Default unchanged.
- Add `assemble check-issuer <url>`, which reads the discovery document and reports each requirement as met, missing or unknown. It does not need credentials.
- Add an accounts command that moves users from one issuer to another using an explicit mapping, with a dry run.
- Extend the `oidctest` issuer and the tests so that the verifier is covered for: a missing or wrong `aud`, a missing client claim, `azp` as the fallback, a missing `iat`, and an algorithm outside the list.
- Add the local mock provider to the documentation as the example of a provider that lacks CIMD and DCR.
