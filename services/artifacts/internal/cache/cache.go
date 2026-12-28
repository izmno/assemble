// Package cache holds rendered HTML pages and PDF text outcomes for one process.
//
// A later shared cache can replace the in-memory LRU without changing
// callers. Keys include artifact id, version, type version, and view.
package cache

const (
	// ViewRendered is the kept HTML page for one artifact version.
	ViewRendered = ""
	// ViewText is the kept PDF plain text or unreadable outcome.
	ViewText = "text"
)

// Key identifies one kept view of an artifact version.
type Key struct {
	ArtifactID  string
	Version     int
	TypeVersion int
	View        string
}

// Cache stores kept views. Get marks a hit as recently read.
type Cache interface {
	Get(key Key) ([]byte, bool)
	Put(key Key, page []byte)
}
