package bridge

import (
	"errors"
	"strings"
	"sync"
	"time"
)

type Pool struct {
	Connections map[string]*Session
	sync.Mutex
}
type TunnelPool struct {
	Connections map[string]*Tunnel
	sync.Mutex
}

var (
	Sessions Pool       = Pool{Connections: make(map[string]*Session)}
	Tunnels  TunnelPool = TunnelPool{Connections: make(map[string]*Tunnel)}
)

// Get connection from pool
func (p *Pool) Get(userID, serverID string) (*Session, error) {
	p.Lock()
	defer p.Unlock()
	if conn, ok := p.Connections[userID+serverID]; ok {
		return conn, nil
	} else {
		return nil, errors.New("connection does not exist")
	}
}

// Set connection on pool
func (p *Pool) Set(userID, serverID string, session *Session) {
	p.Lock()
	defer p.Unlock()
	p.Connections[userID+serverID] = session
}

// GetRaw connection object from pool
func (p *Pool) GetRaw(userID, remoteHost, username string) (*Session, error) {
	p.Lock()
	defer p.Unlock()
	if conn, ok := p.Connections[userID+remoteHost+username]; ok {
		conn.LastConnection = time.Now()
		return conn, nil
	} else {
		return nil, errors.New("connection does not exist")
	}
}

// SetRaw connection object on pool
func (p *Pool) SetRaw(userID, remoteHost, username string, session *Session) {
	p.Lock()
	defer p.Unlock()
	p.Connections[userID+remoteHost+username] = session
}

// snapshot returns a copy of the pool so it can be iterated without holding
// the lock while other goroutines add or remove connections.
func (p *Pool) snapshot() map[string]*Session {
	p.Lock()
	defer p.Unlock()
	copied := make(map[string]*Session, len(p.Connections))
	for key, session := range p.Connections {
		copied[key] = session
	}
	return copied
}

// Delete connection object from pool
func (p *Pool) Delete(key string) {
	p.Lock()
	defer p.Unlock()
	delete(p.Connections, key)
}

// Get Tunnel connection from pool
func (t *TunnelPool) Get(remoteHost, remotePort, username string) (*Tunnel, error) {
	t.Lock()
	defer t.Unlock()
	if tunnel, ok := t.Connections[remoteHost+":"+remotePort+":"+username]; ok {
		tunnel.LastConnection = time.Now()
		return tunnel, nil
	} else {
		return nil, errors.New("tunnel does not exist")
	}
}

// Set Tunnel connection to pool
func (t *TunnelPool) Set(remoteHost, remotePort, username string, tunnel *Tunnel) {
	t.Lock()
	defer t.Unlock()
	t.Connections[remoteHost+":"+remotePort+":"+username] = tunnel
}

// snapshot returns a copy of the tunnel pool for lock-free iteration.
func (t *TunnelPool) snapshot() map[string]*Tunnel {
	t.Lock()
	defer t.Unlock()
	copied := make(map[string]*Tunnel, len(t.Connections))
	for key, tunnel := range t.Connections {
		copied[key] = tunnel
	}
	return copied
}

// Delete Tunnel connection from pool
func (t *TunnelPool) Delete(key string) {
	t.Lock()
	defer t.Unlock()
	t.Connections[key] = nil
	delete(t.Connections, key)
}

// VerifyAuth verifies key when connecting
func VerifyAuth(username, password, ipAddress, port, keyType string) bool {
	if keyType == "ssh" {
		return VerifySSH(username, password, ipAddress, port)
	} else if keyType == "ssh_certificate" {
		return VerifySSHCertificate(username, password, ipAddress, port)
	} else if strings.Contains(keyType, "winrm") {
		secure := true
		if strings.Contains(keyType, "insecure") {
			secure = false
		}

		return VerifyWinRm(username, password, ipAddress, port, secure)
	}
	return true
}

// HasLocalPort reports whether a tunnel is listening on the given local port.
func (t *TunnelPool) HasLocalPort(port int) bool {
	t.Lock()
	defer t.Unlock()
	for _, tunnel := range t.Connections {
		if tunnel != nil && tunnel.Port == port {
			return true
		}
	}
	return false
}
