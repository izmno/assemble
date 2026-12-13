// Package httpapi is the MCP service HTTP handler.
//
// GET /healthz and GET /readyz are process probes. GET
// /.well-known/oauth-protected-resource and the resource path under it
// publish OAuth protected-resource metadata. /mcp accepts one JSON-RPC
// request: server/discover, tools/list, or tools/call. When connection
// records are configured, a valid request records the assistant. Every
// other path on the public handler is 404 not_found. NewInternal lists
// and ends those records for in-process callers only. The gateway does
// not mount this handler.
package httpapi
