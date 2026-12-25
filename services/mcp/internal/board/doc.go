// Package board is the mcp service's client for the board API.
//
// It lists waiting work, reads one item, lists and stores items, lists
// projects, lists artifact summaries, and reads the current station's
// conversation. It does not import the gateway's client. Timestamps stay
// the strings the board sent. A message keeps the public gateway fields
// and drops the board's item id and author id.
package board
