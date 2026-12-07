package kubernetes

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"syscall"
	"time"
)

// ErrDestinationNotAllowed is returned when a kubeconfig points to an address
// that belongs to Liman's own services.
var ErrDestinationNotAllowed = errors.New("connections to Liman internal services are not allowed")

// limanInternalPorts are the ports Liman's own services listen on (see nginx.conf,
// system-helper, render engine and core .env defaults). A Kubernetes API server
// running on the same host uses other ports (6443, 16443, 8443...) and stays reachable.
var limanInternalPorts = map[int]struct{}{
	80:   {}, // nginx
	443:  {}, // nginx
	1803: {}, // legacy system helper
	2806: {}, // render engine
	2828: {}, // rdp proxy
	3000: {}, // ui
	3001: {}, // core api (nginx)
	3008: {}, // system helper (root)
	5432: {}, // postgresql
	5454: {}, // legacy render engine
	6001: {}, // reverb websocket
	6080: {}, // vnc proxy
	6379: {}, // redis
	8888: {}, // ssh proxy
}

// portsFromEnv are core .env keys whose values are ports of local services.
var portsFromEnv = []string{"DB_PORT", "REDIS_PORT", "REVERB_PORT"}

// DynamicPortBlocked reports ports that are allocated at runtime on the loopback
// interface (e.g. render engine SSH tunnels). Set by the service layer.
var DynamicPortBlocked func(port int) bool

// isInternalPort reports whether port belongs to a Liman service on this host.
func isInternalPort(port int) bool {
	if _, ok := limanInternalPorts[port]; ok {
		return true
	}
	for _, key := range portsFromEnv {
		if p, err := strconv.Atoi(os.Getenv(key)); err == nil && p == port {
			return true
		}
	}
	if DynamicPortBlocked != nil && DynamicPortBlocked(port) {
		return true
	}
	return false
}

// isLocalAddress reports whether ip reaches this host: loopback, unspecified
// (0.0.0.0 / ::) or one of the host's own interface addresses.
func isLocalAddress(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsUnspecified() {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		// Fail closed: without the interface list we cannot tell, so treat as local.
		return true
	}
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP.Equal(ip) {
			return true
		}
	}
	return false
}

// checkDestination decides whether the client may connect to ip:port.
//   - link-local addresses (169.254.0.0/16, fe80::/10, cloud metadata) are always refused
//   - Liman's internal service ports on this host are refused
//   - everything else, including a Kubernetes API on the same host, is allowed
func checkDestination(ip net.IP, port int) error {
	if ip == nil {
		return ErrDestinationNotAllowed
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return ErrDestinationNotAllowed
	}
	if isLocalAddress(ip) && isInternalPort(port) {
		return ErrDestinationNotAllowed
	}
	return nil
}

// guardedDialer returns a dial function that validates the resolved address
// right before the socket connects. Checking in Control (after DNS resolution)
// prevents bypasses through hostnames or DNS rebinding.
func guardedDialer() func(ctx context.Context, network, address string) (net.Conn, error) {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, portStr, err := net.SplitHostPort(address)
			if err != nil {
				return ErrDestinationNotAllowed
			}
			port, err := strconv.Atoi(portStr)
			if err != nil {
				return ErrDestinationNotAllowed
			}
			if err := checkDestination(net.ParseIP(host), port); err != nil {
				return fmt.Errorf("%w (%s)", err, address)
			}
			return nil
		},
	}
	return dialer.DialContext
}
