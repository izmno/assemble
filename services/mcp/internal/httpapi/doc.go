// Package httpapi is the MCP service HTTP handler.
//
// GET /healthz and GET /readyz are process probes. /mcp accepts one
// JSON-RPC request: server/discover or tools/list. Every other path is
// 404 not_found. The gateway does not mount this handler.
package httpapi
