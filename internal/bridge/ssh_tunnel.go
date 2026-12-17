package bridge

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/avast/retry-go"
	"github.com/gofiber/fiber/v2"
	"github.com/limanmys/render-engine/app/models"
	"github.com/limanmys/render-engine/internal/liman"
	"github.com/limanmys/render-engine/pkg/logger"
	"github.com/phayes/freeport"
	"golang.org/x/crypto/ssh"
)

type Tunnel struct {
	auth     []ssh.AuthMethod
	mode     byte // '>' for forward, '<' for reverse
	user     string
	sshHost  string
	sshPort  string
	hostAddr string
	bindAddr string
	dialAddr string
	dialType string
	password string

	SshClient *ssh.Client

	log logger.Zapper

	ctx    context.Context
	cancel context.CancelFunc

	errHandler func()

	Port           int
	LastConnection time.Time
	Started        bool

	sync.Mutex
}

// Start starts binding to remote end and return error if exists any
func (t *Tunnel) Start() {
	wg := sync.WaitGroup{}
	wg.Add(1)
	go t.bindTunnel(t.ctx, &wg)
	wg.Wait()
}

// Stop collapses tunnel
func (t *Tunnel) Stop() {
	t.Started = false
	t.log.Infow("collapsed tunnel", "details", t)
	if t.SshClient != nil {
		t.SshClient.Close()
	}
	t.cancel()
}

// bindTunnel Binds tunnel with our tunnel object
func (t *Tunnel) bindTunnel(ctx context.Context, wg *sync.WaitGroup) {
	startSignal := sync.Once{}
	defer startSignal.Do(wg.Done)

	waitDial := sync.WaitGroup{}
	waitDial.Add(1)
	defer waitDial.Done()

	for {
		var once sync.Once // Only print errors once per session
		func() {
			var cl *ssh.Client
			var err error

			// Attempt to dial the remote SSH server.
			err = retry.Do(
				func() error {
					cl, err = dialSsh(t.sshHost, t.sshPort, &ssh.ClientConfig{
						User:    t.user,
						Auth:    t.auth,
						Timeout: 5 * time.Second,
					})
					if err != nil {
						if strings.Contains(err.Error(), "unable to authenticate") || IsHostKeyError(err) {
							t.log.Errorw("ssh dial error", "details", fmt.Sprintf("%v, %v", t, err))
							t.Stop()
							return retry.Unrecoverable(err)
						}
						return err
					}
					return nil
				},
				retry.Attempts(20),
				retry.Delay(1*time.Second),
			)

			if err != nil {
				once.Do(func() {
					t.log.Errorw("ssh dial error", "details", fmt.Sprintf("%v, %v", t, err))
					t.Stop()
					t.errHandler()
				})
				return
			}
			defer cl.Close()

			waitDial.Add(1)
			t.SshClient = cl

			// Attempt to bind to the inbound socket.
			var ln net.Listener
			switch t.mode {
			case '>':
				ln, err = net.Listen("tcp", t.bindAddr)
			case '<':
				ln, err = cl.Listen("tcp", t.bindAddr)
			}
			if err != nil {
				once.Do(func() {
					t.log.Errorw("bind error", "details", fmt.Sprintf("%v, %v", t, err))
					t.Stop()
					t.errHandler()
				})
				return
			}

			// The socket is binded. Make sure we close it eventually.
			bindCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			go func() {
				cl.Wait()
				cancel()
			}()
			go func() {
				<-bindCtx.Done()
				ln.Close()
			}()

			// Dial once to make sure the connection is established.
			var cn2 net.Conn
			t.Started = false
			err = retry.Do(
				func() error {
					switch t.mode {
					case '>':
						cn2, err = cl.Dial(t.dialType, t.dialAddr)
					case '<':
						cn2, err = net.Dial(t.dialType, t.dialAddr)
					}

					if err != nil {
						if strings.Contains(err.Error(), "open failed") {
							return retry.Unrecoverable(err)
						}
						return err
					}
					cn2.Close()
					return nil
				},
				retry.Attempts(2),
				retry.Delay(1*time.Second),
			)

			if err != nil {
				once.Do(func() {
					t.Started = false
					t.Port = 0
					t.Stop()
					t.log.Errorw("ssh dial error", "details", fmt.Sprintf("%v, %v", t, err))
					t.errHandler()
				})
				return
			}
			// Dial ends

			t.Started = true
			t.log.Infow("binded tunnel", "details", t)
			startSignal.Do(wg.Done)

			defer t.log.Infow("collapsed tunnel", "details", t)
			defer t.errHandler()

			// Accept all incoming connections.
			for {
				cn1, err := ln.Accept()
				if err != nil {
					once.Do(func() {
						t.log.Errorw("accept error", "details", fmt.Sprintf("%v, %v", t, err))
						t.Stop()
						t.errHandler()
					})
					return
				}
				waitDial.Add(1)

				// The inbound connection is established. Make sure we close it eventually.
				go t.dialTunnel(bindCtx, &waitDial, cl, cn1)
			}
		}()

		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
			fmt.Printf("(%v) retrying...\n", t)
		}
	}
}

// dialTunnel dials connection and waits until context get cancelled
func (t *Tunnel) dialTunnel(ctx context.Context, wg *sync.WaitGroup, client *ssh.Client, cn1 net.Conn) {
	defer wg.Done()

	// The inbound connection is established. Make sure we close it eventually.
	connCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-connCtx.Done()
		// net.Conn explicitly permits concurrent method calls. Closing here is
		// intentional: it unblocks either in-flight io.Copy when the tunnel ends.
		cn1.Close()
	}()

	// Establish the outbound connection.
	var once sync.Once
	var cn2 net.Conn
	var err error

	err = retry.Do(
		func() error {
			switch t.mode {
			case '>':
				cn2, err = client.Dial(t.dialType, t.dialAddr)
			case '<':
				cn2, err = net.Dial(t.dialType, t.dialAddr)
			}

			if err != nil {
				if strings.Contains(err.Error(), "open failed") {
					return retry.Unrecoverable(err)
				}
				return err
			}
			return nil
		},
		retry.Attempts(2),
		retry.Delay(1*time.Second),
	)
	if err != nil {
		once.Do(func() {
			t.Stop()
			t.log.Errorw("ssh dial error", "details", fmt.Sprintf("%v, %v", t, err))
			t.errHandler()
		})
		return
	}

	go func() {
		<-connCtx.Done()
		// See the cn1 closer above. Concurrent Close is part of net.Conn's
		// cancellation contract and does not race with the copy goroutines.
		cn2.Close()
	}()

	// Copy bytes from one connection to the other until one side closes.
	var waitDial sync.WaitGroup
	waitDial.Add(2)
	go func() {
		defer waitDial.Done()
		defer cancel()
		if _, err := io.Copy(cn1, cn2); err != nil {
			once.Do(func() {
				t.Stop()
				t.errHandler()
				t.log.Errorw("connection error", "details", fmt.Sprintf("%v, %v", t, err))
			})
		}
	}()
	go func() {
		defer waitDial.Done()
		defer cancel()
		if _, err := io.Copy(cn2, cn1); err != nil {
			once.Do(func() {
				t.Stop()
				t.errHandler()
				t.log.Errorw("connection error", "details", fmt.Sprintf("%v, %v", t, err))
			})
		}
	}()
	waitDial.Wait()
}

// String returns readable format of tunnel struct
func (t *Tunnel) String() string {
	var left, right string
	mode := "<?>"
	switch t.mode {
	case '>':
		left, mode, right = t.bindAddr, "->", t.dialAddr
	case '<':
		left, mode, right = t.dialAddr, "<-", t.bindAddr
	}
	return fmt.Sprintf("%s@%s | %s %s %s", t.user, t.hostAddr, left, mode, right)
}

func CreateTunnelInternalKey(c *fiber.Ctx) (int, error) {
	server, err := liman.GetServer(&models.Server{ID: c.FormValue("server_id")})
	if err != nil {
		return 0, err
	}

	// The stored (possibly shared) key belongs to this server only. Using it
	// against another host would let a user log in to servers they have no
	// permission for when credentials are reused across machines.
	if !sameHost(c.FormValue("remote_host"), server.IPAddress, net.LookupIP) {
		return 0, logger.FiberError(fiber.StatusForbidden, "remote_host must match the server address when using the stored key")
	}

	credentials, err := liman.GetCredentials(&models.User{
		ID: c.Locals("user_id").(string),
	}, &models.Server{
		ID: c.FormValue("server_id"),
	})
	if err != nil {
		return 0, err
	}

	port, err := CreateTunnel(
		c.FormValue("remote_host"),
		c.FormValue("remote_port"),
		credentials.Username,
		credentials.Key,
		credentials.Port,
		credentials.Type,
	)

	return port, err
}

// sameHost reports whether a and b refer to the same machine: equal after
// normalization, or resolving to at least one common IP address.
func sameHost(a, b string, lookup func(string) ([]net.IP, error)) bool {
	na, nb := normalizeSshHost(a), normalizeSshHost(b)
	if na == "" || nb == "" {
		return false
	}
	if na == nb {
		return true
	}

	resolve := func(host string) []net.IP {
		if ip := net.ParseIP(host); ip != nil {
			return []net.IP{ip}
		}
		ips, err := lookup(host)
		if err != nil {
			return nil
		}
		return ips
	}

	for _, ipA := range resolve(na) {
		for _, ipB := range resolve(nb) {
			if ipA.Equal(ipB) {
				return true
			}
		}
	}
	return false
}

// CreateTunnel starts a new tunnel instance and sets it into TunnelPool
func CreateTunnel(remoteHost, remotePort, username, password, sshPort, connType string) (int, error) {
	// Creating a tunnel cannot exceed 25 seconds
	ch := make(chan int)
	time.AfterFunc(25*time.Second, func() {
		ch <- 1
	})

	// Check if a tunnel exists with this remoteHost, remotePort and username
	t, err := Tunnels.Get(remoteHost, remotePort, username)

	// Check if existing tunnel started, if not wait until starts (max: 25sec)
	if err == nil {
		if subtle.ConstantTimeCompare([]byte(t.password), []byte(password)) != 1 {
			return 0, errors.New("password mismatch")
		}

	startedLoop:
		for {
			if t.Started {
				break
			}

			select {
			case <-ch:
				break startedLoop
			case <-t.ctx.Done():
				break startedLoop
			default:
				time.Sleep(10 * time.Millisecond)
				continue
			}
		}

		t.LastConnection = time.Now()
		return t.Port, nil
	}

	// This part from now creates a new tunnel
	port, err := freeport.GetFreePort()
	if err != nil {
		logger.Sugar().Errorw(err.Error())
		return 0, errors.New("couldnt find a free port")
	}

	dial := net.JoinHostPort("127.0.0.1", remotePort)
	dialType := "tcp"

	if _, err := strconv.Atoi(remotePort); err != nil {
		dial = remotePort
		dialType = "unix"
	}

	ctx, cancel := context.WithCancel(context.Background())

	sshTunnel := &Tunnel{
		user:     username,
		sshHost:  remoteHost,
		sshPort:  sshPort,
		mode:     '>',
		hostAddr: net.JoinHostPort(remoteHost, sshPort),
		dialAddr: dial,
		dialType: dialType,
		bindAddr: net.JoinHostPort("127.0.0.1", fmt.Sprintf("%d", port)),
		log:      logger.Sugar(),
		errHandler: func() {
			Tunnels.Delete(remoteHost + ":" + remotePort + ":" + username)
		},
		password:       password,
		Port:           port,
		LastConnection: time.Now(),
		Started:        false,
		ctx:            ctx,
		cancel:         cancel,
	}

	if connType == "ssh" {
		sshTunnel.auth = []ssh.AuthMethod{
			ssh.RetryableAuthMethod(ssh.Password(password), 3),
		}
	}

	if connType == "ssh_certificate" {
		key, err := ssh.ParsePrivateKey([]byte(password))
		if err != nil {
			return 0, errors.New("an error occured while parsing ssh key")
		}

		sshTunnel.auth = []ssh.AuthMethod{
			ssh.RetryableAuthMethod(ssh.PublicKeys(key), 3),
		}
	}

	Tunnels.Set(remoteHost, remotePort, username, sshTunnel)
	go sshTunnel.Start()

loop:
	for {
		if sshTunnel.Started {
			break
		}

		select {
		case <-ch:
			break loop
		case <-sshTunnel.ctx.Done():
			break loop
		default:
			time.Sleep(10 * time.Millisecond)
			continue
		}
	}

	if !sshTunnel.Started {
		cancel()
		return 0, errors.New("cannot start tunnel")
	}

	return sshTunnel.Port, nil
}
