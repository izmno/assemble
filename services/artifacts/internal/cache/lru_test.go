package cache

import "testing"

func TestLRUKeepsAndEvicts(t *testing.T) {
	c := NewLRU(10)
	a := Key{ArtifactID: "a", Version: 1, TypeVersion: 1}
	b := Key{ArtifactID: "b", Version: 1, TypeVersion: 1}
	c.Put(a, []byte("12345"))
	c.Put(b, []byte("67890"))
	if _, ok := c.Get(a); !ok {
		t.Fatal("a missing")
	}
	c.Put(Key{ArtifactID: "c", Version: 1, TypeVersion: 1}, []byte("abcde"))
	if _, ok := c.Get(b); ok {
		t.Fatal("b should be evicted")
	}
	if _, ok := c.Get(a); !ok {
		t.Fatal("a should stay")
	}
	if c.Bytes() > 10 {
		t.Fatalf("bytes %d", c.Bytes())
	}
}

func TestLRUZeroAndOversized(t *testing.T) {
	zero := NewLRU(0)
	key := Key{ArtifactID: "a", Version: 1, TypeVersion: 1}
	zero.Put(key, []byte("page"))
	if _, ok := zero.Get(key); ok {
		t.Fatal("zero kept a page")
	}
	small := NewLRU(3)
	small.Put(key, []byte("page"))
	if _, ok := small.Get(key); ok {
		t.Fatal("oversized page kept")
	}
}

func TestLRUKeysStayApart(t *testing.T) {
	c := NewLRU(100)
	a := Key{ArtifactID: "a", Version: 1, TypeVersion: 1}
	b := Key{ArtifactID: "a", Version: 1, TypeVersion: 2}
	text := Key{ArtifactID: "a", Version: 1, TypeVersion: 1, View: ViewText}
	c.Put(a, []byte("one"))
	c.Put(b, []byte("two"))
	c.Put(text, []byte("plain"))
	got, ok := c.Get(a)
	if !ok || string(got) != "one" {
		t.Fatalf("a %q %v", got, ok)
	}
	got, ok = c.Get(b)
	if !ok || string(got) != "two" {
		t.Fatalf("b %q %v", got, ok)
	}
	got, ok = c.Get(text)
	if !ok || string(got) != "plain" {
		t.Fatalf("text %q %v", got, ok)
	}
}
