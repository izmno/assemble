// Package httpapi is the MCP service HTTP handler.
//
// GET /healthz and GET /readyz are process probes. /mcp checks the Origin
// header against the allow-list, then hands the request to the MCP Go SDK's
// stateless Streamable HTTP handler (ADR 0002). Every other path is 404
// not_found. The gateway does not mount this handler.
package httpapi
