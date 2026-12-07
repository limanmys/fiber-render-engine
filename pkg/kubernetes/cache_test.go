package kubernetes

import (
	"fmt"
	"testing"
	"time"
)

func TestClientCacheIsBounded(t *testing.T) {
	c := newClientCache(3, time.Hour)
	for i := 0; i < 10; i++ {
		c.put(fmt.Sprint(i), &Client{})
	}
	if c.len() != 3 {
		t.Fatalf("len = %d, want 3", c.len())
	}
	for _, k := range []string{"7", "8", "9"} {
		if _, ok := c.get(k); !ok {
			t.Fatalf("most recent key %s was evicted", k)
		}
	}
	if _, ok := c.get("0"); ok {
		t.Fatal("oldest key was not evicted")
	}
}

func TestClientCacheEvictsLeastRecentlyUsed(t *testing.T) {
	c := newClientCache(2, time.Hour)
	c.put("a", &Client{})
	c.put("b", &Client{})
	c.get("a") // a is now most recent
	c.put("c", &Client{})
	if _, ok := c.get("b"); ok {
		t.Fatal("least recently used key b was kept")
	}
	if _, ok := c.get("a"); !ok {
		t.Fatal("recently used key a was evicted")
	}
}

func TestClientCacheExpires(t *testing.T) {
	now := time.Unix(0, 0)
	c := newClientCache(10, time.Minute)
	c.now = func() time.Time { return now }
	c.put("a", &Client{})
	now = now.Add(30 * time.Second)
	if _, ok := c.get("a"); !ok {
		t.Fatal("entry expired too early")
	}
	now = now.Add(61 * time.Second)
	if _, ok := c.get("a"); ok {
		t.Fatal("entry did not expire")
	}
	if c.len() != 0 {
		t.Fatalf("len = %d, want 0", c.len())
	}
}

func TestNewClientUsesCacheByHash(t *testing.T) {
	ClearCache()
	cfg := kubeconfig("https://10.0.0.1:6443", "", "    token: abc")
	a, err := NewClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewClient(cfg)
	if a != b {
		t.Fatal("same kubeconfig did not reuse cached client")
	}
	clients.mu.Lock()
	_, rawKey := clients.entries[cfg]
	clients.mu.Unlock()
	if rawKey {
		t.Fatal("raw kubeconfig used as cache key")
	}
}
