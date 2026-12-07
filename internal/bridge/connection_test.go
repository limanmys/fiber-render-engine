package bridge

import (
	"fmt"
	"sync"
	"testing"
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
