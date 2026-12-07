package kubernetes

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestCheckDestination(t *testing.T) {
	t.Setenv("DB_PORT", "15432")
	DynamicPortBlocked = func(p int) bool { return p == 40123 }
	defer func() { DynamicPortBlocked = nil }()

	cases := []struct {
		ip      string
		port    int
		blocked bool
	}{
		{"127.0.0.1", 3008, true},        // system helper
		{"127.0.0.1", 2806, true},        // render engine
		{"127.0.0.1", 5432, true},        // postgres
		{"127.0.0.1", 6379, true},        // redis
		{"127.0.0.1", 443, true},         // nginx
		{"127.0.0.2", 3008, true},        // whole loopback range
		{"::1", 2806, true},              // ipv6 loopback
		{"0.0.0.0", 3008, true},          // unspecified == this host
		{"::ffff:127.0.0.1", 3008, true}, // ipv4-mapped loopback
		{"127.0.0.1", 15432, true},       // port from env
		{"127.0.0.1", 40123, true},       // runtime tunnel port
		{"169.254.169.254", 80, true},    // cloud metadata
		{"169.254.10.10", 6443, true},    // link-local, any port
		{"fe80::1", 6443, true},          // ipv6 link-local
		{"127.0.0.1", 6443, false},       // k8s on the same host
		{"127.0.0.1", 16443, false},      // microk8s
		{"127.0.0.1", 8443, false},       // minikube
		{"10.20.30.40", 3008, false},     // remote host, any port
		{"192.168.1.10", 443, false},     // remote cluster on 443
	}
	for _, c := range cases {
		err := checkDestination(net.ParseIP(c.ip), c.port)
		if got := err != nil; got != c.blocked {
			t.Errorf("checkDestination(%s, %d) blocked = %v, want %v", c.ip, c.port, got, c.blocked)
		}
	}
}

func TestBlocksOwnInterfaceAddresses(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Skip(err)
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP.IsLoopback() || ipNet.IP.IsLinkLocalUnicast() {
			continue
		}
		if checkDestination(ipNet.IP, 3008) == nil {
			t.Errorf("host address %s:3008 was allowed", ipNet.IP)
		}
		if checkDestination(ipNet.IP, 6443) != nil {
			t.Errorf("host address %s:6443 was blocked", ipNet.IP)
		}
	}
}

// internalServer starts a server that records hits and registers its port as internal.
func internalServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("internal-secret"))
	}))
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	DynamicPortBlocked = func(p int) bool { return p == port }
	t.Cleanup(func() { DynamicPortBlocked = nil; srv.Close() })
	return srv, &hits
}

func TestClientRefusesInternalService(t *testing.T) {
	ClearCache()
	srv, hits := internalServer(t)
	u, _ := url.Parse(srv.URL)

	for _, server := range []string{srv.URL, "http://localhost:" + u.Port()} {
		client, err := NewClient(kubeconfig(server+"/extensionRun", "", "    token: abc"))
		if err != nil {
			t.Fatalf("NewClient(%s) error = %v", server, err)
		}
		_, err = client.GetClientset().CoreV1().Namespaces().List(context.Background(), metav1.ListOptions{})
		if !errors.Is(err, ErrDestinationNotAllowed) {
			t.Fatalf("List via %s error = %v, want ErrDestinationNotAllowed", server, err)
		}
		if PublicError(err) != ErrDestinationNotAllowed.Error() {
			t.Fatalf("PublicError = %q", PublicError(err))
		}
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("internal service received %d request(s)", n)
	}
}

func TestClientIgnoresEnvironmentProxy(t *testing.T) {
	ClearCache()
	// A proxy would hide the real destination from the guarded dialer. Go caches
	// proxy environment variables per process, so assert on the config directly:
	// a nil Proxy would fall back to http.ProxyFromEnvironment.
	client, err := NewClient(kubeconfig("http://liman-test-cluster.invalid:6443", "", "    token: abc"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := client.GetConfig()
	if cfg.Proxy == nil {
		t.Fatal("rest config uses environment proxies")
	}
	req, _ := http.NewRequest("GET", "http://liman-test-cluster.invalid:6443/api", nil)
	if u, err := cfg.Proxy(req); err != nil || u != nil {
		t.Fatalf("Proxy() = %v, %v; want no proxy", u, err)
	}
	if cfg.Dial == nil {
		t.Fatal("rest config does not use the guarded dialer")
	}
}

func TestPublicErrorHidesResponseBody(t *testing.T) {
	ClearCache()
	for _, code := range []int{400, 401, 403, 404, 500, 502} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			_, _ = w.Write([]byte("internal-body-marker"))
		}))
		client, err := NewClient(kubeconfig(srv.URL, "", "    token: abc"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.GetClientset().CoreV1().Namespaces().List(context.Background(), metav1.ListOptions{})
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: expected error", code)
		}
		if msg := PublicError(err); strings.Contains(msg, "internal-body-marker") {
			t.Fatalf("status %d: PublicError leaked body: %q", code, msg)
		}
	}
}
