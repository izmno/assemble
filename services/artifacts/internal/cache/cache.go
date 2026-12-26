// Package cache holds rendered HTML pages for one process.
//
// A later shared cache can replace the in-memory LRU without changing
// callers. Keys include artifact id, version, and type version.
package cache

// Key identifies one kept page.
type Key struct {
	ArtifactID  string
	Version     int
	TypeVersion int
}

// Cache stores kept pages. Get marks a hit as recently read.
type Cache interface {
	Get(key Key) ([]byte, bool)
	Put(key Key, page []byte)
}
