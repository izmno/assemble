// Package httpapi is the MCP service HTTP handler.
//
// GET /healthz and GET /readyz are process probes. GET
// /.well-known/oauth-protected-resource and the resource path under it
// publish OAuth protected-resource metadata. /mcp checks the Origin
// header and the caller, then hands the request to the MCP Go SDK's
// stateless Streamable HTTP handler. When connection records are
// configured, a dispatched request records the assistant, including the
// client name and version. Every other path on the public handler is 404
// not_found. NewInternal lists and ends those records for in-process
// callers only. The gateway does not mount this handler.
package httpapi
