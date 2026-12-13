# 0002. MCP server on the official Go SDK, with one place for tool definitions

- Status: Accepted
- Date: 2026-12-13

## Context

The `mcp` service (`services/mcp`) is the endpoint that AI assistants connect to. Its first version (#8) implements the protocol by hand in `services/mcp/internal/httpapi/handler.go`. It parses one JSON-RPC object per POST, answers `server/discover` and `tools/list` with fixed values, and returns `-32601` for everything else. It supports only protocol version `2026-07-28`. No decision chose a hand-written implementation. It was the smallest thing that answered two methods.

That approach does not scale to a real server:

- **Conformance.** The MCP specification is large and changes several times a year (lifecycle, version negotiation, `_meta` fields, the `Mcp-*` HTTP headers, streaming, cancellation, progress, pagination, error codes). The hand-written `server/discover` result already differs from what the SDK produces: it has no `supportedVersions`, no `resultType`, and no `serverInfo` in `_meta`. Every new spec version would have to be re-implemented and re-verified here.
- **Tools.** The server exists to expose tools, and none exist yet. Each tool needs a name, a description, an input schema, an output schema, annotations, input validation and error reporting. Without a fixed structure, these end up scattered across handler code and drift apart.
- **Documentation quality.** A model chooses and calls a tool using only what the server tells it: the tool's name, its description, its parameter schemas and descriptions, and the errors it returns. This text is the server's real interface. Its quality decides whether the server is useful, much more than the transport code does. Yet nothing in the code today treats it as an artifact that is reviewed, tested or versioned.

The official SDK, [`github.com/modelcontextprotocol/go-sdk`](https://github.com/modelcontextprotocol/go-sdk), is maintained with the specification. Since v1.7.0 it supports `2026-07-28` alongside the older versions (`2025-11-25`, `2025-06-18`, `2025-03-26`, `2024-11-05`). The latest release is v1.9.1 (2026-12-07). It answers `server/discover` itself, infers and validates JSON Schemas from Go types (`mcp.AddTool[In, Out]`, using `github.com/google/jsonschema-go`), and provides a Streamable HTTP handler (`mcp.NewStreamableHTTPHandler`).

The SDK's Streamable HTTP handler runs either with sessions or stateless (`StreamableHTTPOptions.Stateless`). **It accepts protocol `2026-07-28` only when stateless.** A handler with sessions rejects `2026-07-28` requests with `-32022` (unsupported protocol version). A stateless handler serves both the old and the new versions. For a client on an older version it builds a temporary session for each request, so that client's `initialize` handshake still works. A stateless handler never issues an `Mcp-Session-Id`, answers `GET` and `DELETE` with 405, and cannot send anything to the client except as part of the response to that client's current request.

## Decision

### Protocol and transport

1. **The SDK is the only MCP implementation.** The `mcp` service builds its server with `mcp.NewServer` and serves it with `mcp.NewStreamableHTTPHandler`. No code in this repository parses or produces MCP JSON-RPC messages, negotiates versions, or handles `Mcp-*` headers by hand. When the SDK lacks something, we contribute it upstream or wait for it. We do not fork the protocol locally. The SDK version is pinned in `go.mod` and upgraded on purpose, with the golden file (rule 14) showing any change in what clients see.

2. **One server value per process.** `mcp.NewServer` is called once at startup with `mcp.Implementation{Name: "assemble", Version: <build version>}`, and every tool is registered on it before the listener opens. The `getServer` function passed to the HTTP handler returns that same value for every request. Tools do not differ per request. If a later need arises (for example, tools that depend on the caller's permissions), a new ADR covers it.

3. **Stateless only, no sessions.** The service mounts one SDK handler, built with `Stateless: true`, at `/mcp`. It serves `2026-07-28` and every older version the SDK supports. It keeps no state between requests, issues no `Mcp-Session-Id`, and answers `GET` and `DELETE` with 405. Any replica can serve any request, so no sticky routing is needed and a restart loses nothing.

4. **Tools work within a single request.** A tool handler gets everything it needs from the request it is answering. Handlers MUST NOT send requests to the client (sampling, elicitation, roots) and MUST NOT rely on messages that arrive outside a response (`notifications/tools/list_changed`, log messages, resource updates). A stateless handler cannot deliver either. The tool list is fixed for the life of the process (rule 2), so nothing needs to announce a change to it.

5. **The service keeps its edge concerns.** The existing outer layer stays outside the SDK handler and is unchanged in behavior:
   - the `MCP_PUBLIC_URL` switch,
   - `/healthz` and `/readyz`,
   - request logging and panic recovery,
   - the `Origin` allow-list (`MCP_PUBLIC_URL` plus `MCP_ALLOWED_ORIGINS`).

   The SDK's own protections stay on: DNS-rebinding protection is not disabled, and `MaxRequestBodyBytes` replaces the hand-written 1 MiB limit.

### Where tools are defined

6. **Tools live in one package.** Every tool is defined in `services/mcp/internal/tools`. Nothing outside it calls `mcp.AddTool` or `Server.AddTool`. The package exports one function that registers every tool on a server, given the dependencies the tools need. The list of tools in that function is the complete inventory of what the server exposes.

7. **Each tool is three files with the same base name**, its MCP tool name, kept next to each other in the package:

   ```text
   services/mcp/internal/tools/
     tools.go                          registration: the list of all tools
     tools_test.go                     conformance tests (rule 13)
     testdata/tools_list.golden.json   what clients see (rule 14)
     list_board_items.go               input type, output type, annotations, handler
     list_board_items.md               the description, written for the model
     list_board_items.examples.json    example calls
   ```

   - **`<name>.go`** declares the tool's `Input` and `Output` Go types, its `mcp.ToolAnnotations`, and its handler. The input and output JSON Schemas are inferred from these types by the SDK. Parameter descriptions are written in `jsonschema` struct tags on the fields. Where a tag cannot express a constraint (enums, ranges, formats), the schema is adjusted in this file after inference, through `jsonschema.ForOptions.TypeSchemas` or by editing the inferred schema. A schema is never written out by hand as a separate document.
   - **`<name>.md`** holds the tool description. It is embedded with `//go:embed` and sent unchanged, except for the generated examples section (below). It is a Markdown file, not a Go string, so that it is reviewed as prose, has no escaping, and shows up in diffs as text.
   - **`<name>.examples.json`** is a JSON array of example calls. Each one has a short `title` that says what the call achieves, an `input` object, and optionally a `note` explaining a choice in the input. The examples are rendered into the end of the description, after an `Examples` heading, because the description is the only field every client reliably shows the model. They are also set as the input schema's `examples` keyword.

   The name, description, schemas, annotations and examples of a tool therefore have exactly one source each, and all of them are in one directory under one name.

8. **Handlers adapt and do nothing more.** A handler translates the tool input into a call to the owning service and translates the answer into the tool output. It uses that service's API, as ADR 0001 requires, and never another service's store. Business rules stay in the services, so that the MCP server and the HTTP API cannot disagree.

### How tools are documented

The model sees a tool only through its name, description, schemas, annotations and errors. These rules apply to all of them.

9. **Names.** Tool names are `snake_case`, `verb_noun`, and use the domain's own nouns (for example `list_board_items`, `get_station`, `create_board_item`). Use one verb for one kind of action across all tools: `list` returns many, `get` returns one by id, `create`, `update`, `delete`. A tool name and its input field names are a public interface. Renaming or removing one is a breaking change. Adding an optional input field is not.

10. **Descriptions** (`<name>.md`) are written for a model that knows nothing about Assemble. In this order:
    1. **First sentence:** what the tool does, in domain terms. Some clients show only the first line, so it must stand alone.
    2. **When to use it**, and when to use another tool instead, by name. This is the most common reason a model picks the wrong tool.
    3. **Inputs that need more than their field descriptions:** how fields interact, and which tool returns the ids a field expects.
    4. **What it returns**, and how to use the result in a next call.
    5. **Side effects and limits:** what it changes, whether repeating it is safe, page sizes, and what the caller must be allowed to do.

    Descriptions are short and specific. They do not describe implementation, repeat the schema, or address a human reader. Every description is sent in every `tools/list` and costs context on every conversation. Rule 13 enforces a length budget (initially 2,000 characters, examples included). A tool that needs more is probably two tools.

11. **Parameters.** Every input property has a description in its `jsonschema` tag. The description states the format (UUID, RFC 3339 timestamp), unit, default, and where the value comes from ("the `id` of an item returned by `list_board_items`"). A closed set of values is an `enum` in the schema, not a list in prose. Whether a field is required follows from the Go type (`omitempty` means optional) and is never only stated in text. Output properties are described the same way, because the model reads the output schema too.

12. **Examples and errors are documentation.**
    - Every tool has at least one example, and each example is a realistic call, not a placeholder. A tool with optional inputs shows them used in at least one example.
    - Errors the model can act on (unknown id, invalid combination of inputs, not permitted, not found) are returned as tool errors (`IsError` results). Their message says what was wrong and what to do next, for example "No station with id … exists. Call `list_stations` to find valid ids." Protocol errors are left to the SDK.
    - Annotations (`ReadOnlyHint`, `DestructiveHint`, `IdempotentHint`, `OpenWorldHint`) are set explicitly on every tool and match the side effects stated in the description.

### How tool definitions are checked

13. **Conformance tests** in `tools_test.go` fail the build when:
    - a registered tool has no `.md` file or no `.examples.json` file, or a `.md` or `.examples.json` file has no registered tool;
    - a tool name is not `snake_case`, or two tools share a name;
    - an input or output property, at any depth, has no description;
    - an example does not validate against the tool's input schema, or a tool has no examples;
    - a description, examples included, exceeds the length budget;
    - a tool has no annotations, or leaves any of the four hints unset.

14. **The golden file.** A test lists the tools through an in-memory SDK client and compares the full `tools/list` result to `testdata/tools_list.golden.json`. It is regenerated with `go test ./services/mcp/... -update`. Any change to what a model sees (a reworded description, a new field, an SDK upgrade that changes a schema) appears as a diff of this file in review. Reviewers read that diff as a change to the server's public interface. Human-facing documentation (the README) links to this file instead of copying tool descriptions.

### Out of scope

- How MCP clients authenticate, and how a tool learns who is calling. That needs its own ADR before any tool reads or writes user data.
- Which tools to expose.
- Resources and prompts. If they are added, they follow the same pattern: one package, the description in Markdown, a golden file.

## Consequences

Positive:

- Protocol conformance, version negotiation and new spec versions come from the SDK. The service's own code is reduced to edge concerns and tools.
- Clients on both the old and the new protocol versions are served by one handler. The server keeps no state, so any replica answers any request, a restart loses nothing, and no sticky routing or session timeout needs to be configured.
- Each tool is in one place under one name. Its description, schemas, examples and annotations cannot drift apart, and adding a tool means adding three files and one line in the registration list.
- The text the model sees is reviewed as prose, checked by tests, and visible as a diff whenever it changes, by our edit or by an SDK upgrade.

Negative:

- The service depends on the SDK's release pace and choices. A behavior we disagree with must be fixed upstream.
- Without sessions, the server cannot send anything that is not part of a response (rule 4). That rules out sampling and elicitation in tools, notifying clients that the tool list changed, and sending logs outside a call. Each needs a new ADR if it becomes necessary.
- The tests check that documentation exists and is well formed, not that it is good. Whether a model picks the right tool for a task can only be measured by evaluating it against a model. That is not part of this decision, and description changes rely on review until it is.

## Implementation

The code conforms as of #23:

- **Protocol and transport (rules 1–5).** `github.com/modelcontextprotocol/go-sdk` v1.9.1 serves `/mcp` through one `StreamableHTTPHandler` with `Stateless: true`, built in `services/mcp/internal/httpapi`. The hand-written JSON-RPC handling is gone. The probes, request logging, panic recovery, `Origin` allow-list and `MCP_PUBLIC_URL` switch are unchanged. The SDK enforces the 1 MiB body limit.
- **Where tools are defined (rules 6–8).** `services/mcp/internal/tools` builds the one server (`NewServer`) and holds the registration list. A tool is a `def[In, Out]` literal in `<name>.go` that embeds `<name>.md` and `<name>.examples.json`. The SDK's `ReadOnlyHint` and `IdempotentHint` are plain bools, so definitions state the four hints through a `yes`/`no` type whose zero value means unset. Startup fails when an example does not match its tool's input schema.
- **Checks (rules 13–14).** `tools_test.go` applies the conformance checks to every registered tool and compares `tools/list` with `testdata/tools_list.golden.json`. A test-only `echo_text` tool shows that each check fails when it should.

- **Tools.** The first tools, `list_work` and `get_item`, followed in #55 and conform. They came after OAuth bearer checks (#27) and API keys (#29) were added on the listener. `whoami` (#27) is the one exception: it is registered after the list in `all`, with a description in a Go string, schemas written by hand and no annotations or examples, so the conformance tests and the golden file do not cover it. Bringing it in line, or recording why it stays outside, is open.
