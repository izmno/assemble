package cache

import (
	"container/list"
	"sync"
)

// LRU keeps pages in memory up to a byte limit. A limit of 0 keeps nothing.
type LRU struct {
	mu    sync.Mutex
	limit int64
	used  int64
	order *list.List
	items map[Key]*list.Element
}

type entry struct {
	key  Key
	page []byte
}

// NewLRU returns a cache that holds at most limit bytes of pages.
func NewLRU(limit int64) *LRU {
	if limit < 0 {
		limit = 0
	}
	return &LRU{
		limit: limit,
		order: list.New(),
		items: map[Key]*list.Element{},
	}
}

// Get returns a copy of the kept page and marks it as recently read.
func (c *LRU) Get(key Key) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	page := el.Value.(*entry).page
	out := make([]byte, len(page))
	copy(out, page)
	return out, true
}

// Put keeps page when it fits. A page larger than the limit is not kept.
// When the new page does not fit, least-recently-read pages are evicted first.
func (c *LRU) Put(key Key, page []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limit == 0 || int64(len(page)) > c.limit {
		return
	}
	if el, ok := c.items[key]; ok {
		c.remove(el)
	}
	for c.used+int64(len(page)) > c.limit {
		back := c.order.Back()
		if back == nil {
			return
		}
		c.remove(back)
	}
	stored := make([]byte, len(page))
	copy(stored, page)
	el := c.order.PushFront(&entry{key: key, page: stored})
	c.items[key] = el
	c.used += int64(len(stored))
}

// Bytes is the total size of kept pages.
func (c *LRU) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.used
}

func (c *LRU) remove(el *list.Element) {
	ent := el.Value.(*entry)
	delete(c.items, ent.key)
	c.order.Remove(el)
	c.used -= int64(len(ent.page))
}
