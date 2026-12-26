# Architecture Decision Records

This directory records the architecturally significant decisions made for Assemble. Each record states the context, the decision, and its consequences, so that the reasoning outlives the people who made it.

## Conventions

- One file per decision, named `NNNN-short-title.md`, numbered in order.
- A record is immutable once accepted. A later decision that changes it is a new record, and the old one is marked `Superseded by NNNN`.
- Status is one of `Proposed`, `Accepted`, `Deprecated`, or `Superseded by NNNN`.

## Index

| ADR | Title | Status |
| --- | --- | --- |
| [0001](0001-logical-database-schemas-per-service.md) | Logical database schemas per service | Accepted |
| [0002](0002-mcp-server-on-the-official-go-sdk.md) | MCP server on the official Go SDK, with one place for tool definitions | Accepted |
| [0003](0003-oauth-facade-for-mcp-client-registration.md) | An OAuth facade in front of the identity provider, for MCP client registration | Proposed |
