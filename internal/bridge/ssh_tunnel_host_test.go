package bridge

import (
	"errors"
	"net"
	"testing"
)

func TestSameHost(t *testing.T) {
	dns := map[string][]net.IP{
		"dc01.liman.local":  {net.ParseIP("10.0.0.5")},
		"other.liman.local": {net.ParseIP("10.0.0.9")},
	}
	lookup := func(host string) ([]net.IP, error) {
		if ips, ok := dns[host]; ok {
			return ips, nil
		}
		return nil, errors.New("not found")
	}

	cases := []struct {
		a, b string
		want bool
	}{
		{"10.0.0.5", "10.0.0.5", true},
		{" 10.0.0.5 ", "10.0.0.5", true},
		{"[::1]", "::1", true},
		{"DC01.liman.local.", "dc01.liman.local", true},
		{"10.0.0.5", "dc01.liman.local", true}, // IP vs hostname of the server
		{"dc01.liman.local", "10.0.0.5", true},
		{"10.0.0.9", "10.0.0.5", false}, // another managed server
		{"other.liman.local", "dc01.liman.local", false},
		{"attacker.example", "10.0.0.5", false}, // unresolvable
		{"", "10.0.0.5", false},
	}
	for _, c := range cases {
		if got := sameHost(c.a, c.b, lookup); got != c.want {
			t.Errorf("sameHost(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}
