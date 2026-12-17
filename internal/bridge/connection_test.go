package bridge

import (
	"fmt"
	"sync"
	"testing"
	"time"
)

// Run with -race: concurrent pool access must not race on the underlying maps.
func TestPoolsAreSafeForConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		key := fmt.Sprint(i)
		wg.Add(6)
		go func() { defer wg.Done(); Tunnels.Set("race-host", key, "u", &Tunnel{Port: 50000}) }()
		go func() { defer wg.Done(); _, _ = Tunnels.Get("race-host", key, "u") }()
		go func() { defer wg.Done(); _ = Tunnels.HasLocalPort(50000); _ = Tunnels.snapshot() }()
		go func() { defer wg.Done(); Sessions.SetRaw("race-user", "h", key, &Session{}) }()
		go func() { defer wg.Done(); _, _ = Sessions.GetRaw("race-user", "h", key) }()
		go func() { defer wg.Done(); _ = Sessions.snapshot(); Sessions.Delete("race-userh" + key) }()
	}
	wg.Wait()

	for i := 0; i < 50; i++ {
		Tunnels.Delete("race-host:" + fmt.Sprint(i) + ":u")
		Sessions.Delete("race-userh" + fmt.Sprint(i))
	}
}

func TestCachedSessionDropsSessionForChangedAddress(t *testing.T) {
	const user, server = "user-repoint", "server-repoint"
	t.Cleanup(func() { Sessions.Delete(user + server) })

	current := &Session{IpAddr: "10.0.0.1", LastConnection: time.Now()}
	Sessions.Set(user, server, current)
	if got, ok := cachedSession(user, server, "10.0.0.1"); !ok || got != current {
		t.Fatal("cachedSession() did not return the session for the same address")
	}

	if got, ok := cachedSession(user, server, "10.0.0.2"); ok || got != nil {
		t.Fatal("cachedSession() reused a session opened for a different address")
	}
	if _, err := Sessions.Get(user, server); err == nil {
		t.Fatal("stale session for the old address is still cached")
	}
}
