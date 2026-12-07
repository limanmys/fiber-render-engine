package kubernetes

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

const (
	// clientCacheSize bounds how many clients are kept in memory at once.
	clientCacheSize = 32
	// clientCacheTTL is how long an unused client stays cached.
	clientCacheTTL = 10 * time.Minute
)

// clients caches Kubernetes clients by kubeconfig hash. It is bounded in size
// (least recently used entries are evicted) and entries expire when unused,
// so repeatedly sending different kubeconfigs cannot grow memory without limit.
var clients = newClientCache(clientCacheSize, clientCacheTTL)

type cacheEntry struct {
	key      string
	client   *Client
	lastUsed time.Time
}

type clientCache struct {
	mu      sync.Mutex
	size    int
	ttl     time.Duration
	order   *list.List // front = most recently used
	entries map[string]*list.Element
	now     func() time.Time
}

func newClientCache(size int, ttl time.Duration) *clientCache {
	return &clientCache{
		size:    size,
		ttl:     ttl,
		order:   list.New(),
		entries: make(map[string]*list.Element),
		now:     time.Now,
	}
}

// cacheKey hashes the kubeconfig so the raw credentials are not used as map keys.
func cacheKey(kubeconfig string) string {
	sum := sha256.Sum256([]byte(kubeconfig))
	return hex.EncodeToString(sum[:])
}

func (c *clientCache) get(key string) (*Client, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.evictExpired()
	elem, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	entry := elem.Value.(*cacheEntry)
	entry.lastUsed = c.now()
	c.order.MoveToFront(elem)
	return entry.client, true
}

func (c *clientCache) put(key string, client *Client) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.evictExpired()
	if elem, ok := c.entries[key]; ok {
		entry := elem.Value.(*cacheEntry)
		if entry.client != client {
			entry.client.close()
		}
		entry.client = client
		entry.lastUsed = c.now()
		c.order.MoveToFront(elem)
		return
	}

	c.entries[key] = c.order.PushFront(&cacheEntry{key: key, client: client, lastUsed: c.now()})
	for c.order.Len() > c.size {
		c.remove(c.order.Back())
	}
}

func (c *clientCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

func (c *clientCache) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for c.order.Len() > 0 {
		c.remove(c.order.Back())
	}
}

// evictExpired drops entries unused for longer than ttl. Caller holds mu.
func (c *clientCache) evictExpired() {
	cutoff := c.now().Add(-c.ttl)
	for elem := c.order.Back(); elem != nil; {
		entry := elem.Value.(*cacheEntry)
		if entry.lastUsed.After(cutoff) {
			return
		}
		prev := elem.Prev()
		c.remove(elem)
		elem = prev
	}
}

// remove deletes elem and releases its client. Caller holds mu.
func (c *clientCache) remove(elem *list.Element) {
	entry := c.order.Remove(elem).(*cacheEntry)
	delete(c.entries, entry.key)
	entry.client.close()
}
