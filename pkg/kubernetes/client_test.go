package kubernetes

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func kubeconfig(server, clusterExtra, userExtra string) string {
	cfg := fmt.Sprintf(`apiVersion: v1
kind: Config
clusters:
- name: c
  cluster:
    server: %s
%s
users:
- name: u
  user:
%s
contexts:
- name: ctx
  context:
    cluster: c
    user: u
current-context: ctx
`, server, clusterExtra, userExtra)
	return base64.StdEncoding.EncodeToString([]byte(cfg))
}

func TestRejectsLocalFileReferences(t *testing.T) {
	ClearCache()
	cases := map[string][2]string{
		"tokenFile":             {"", "    tokenFile: /liman/keys/service.key"},
		"client-certificate":    {"", "    client-certificate: /etc/shadow"},
		"client-key":            {"", "    client-key: /etc/shadow"},
		"auth-provider":         {"", "    auth-provider:\n      name: oidc"},
		"exec":                  {"", "    exec:\n      apiVersion: client.authentication.k8s.io/v1\n      command: id"},
		"certificate-authority": {"    certificate-authority: /etc/shadow", "    token: abc"},
		"proxy-url":             {"    proxy-url: http://127.0.0.1:3008", "    token: abc"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := NewClient(kubeconfig("https://127.0.0.1:6443", c[0], c[1]))
			if err == nil {
				t.Fatalf("NewClient() accepted kubeconfig with %s", name)
			}
		})
	}
}

func TestAcceptsInlineCredentials(t *testing.T) {
	ClearCache()
	if _, err := NewClient(kubeconfig("http://127.0.0.1:6443", "", "    token: abc")); err != nil {
		t.Fatalf("NewClient() inline token error = %v", err)
	}
	if _, err := NewClient(kubeconfig("https://127.0.0.1:6443", "    insecure-skip-tls-verify: true", "    username: a\n    password: b")); err != nil {
		t.Fatalf("NewClient() basic auth error = %v", err)
	}
}

func TestDoesNotFollowRedirects(t *testing.T) {
	ClearCache()
	var internalHits atomic.Int32
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		internalHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"kind":"NamespaceList","apiVersion":"v1","items":[]}`))
	}))
	defer internal.Close()

	attacker := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL+"/extensionRun?command=id", http.StatusFound)
	}))
	defer attacker.Close()

	client, err := NewClient(kubeconfig(attacker.URL, "", "    token: abc"))
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}

	_, _ = client.GetClientset().CoreV1().Namespaces().List(context.Background(), metav1.ListOptions{})
	if n := internalHits.Load(); n != 0 {
		t.Fatalf("redirect was followed: internal server received %d request(s)", n)
	}
}

func TestTokenFileContentNeverSent(t *testing.T) {
	ClearCache()
	secretPath := filepath.Join(t.TempDir(), "service.key")
	if err := os.WriteFile(secretPath, []byte("super-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	var leaked atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Authorization"), "super-secret") {
			leaked.Store(true)
		}
	}))
	defer srv.Close()

	client, err := NewClient(kubeconfig(srv.URL, "", "    tokenFile: "+secretPath))
	if err == nil {
		_, _ = client.GetClientset().CoreV1().Namespaces().List(context.Background(), metav1.ListOptions{})
	}
	if leaked.Load() {
		t.Fatal("tokenFile content was sent to the server")
	}
	if err == nil {
		t.Fatal("NewClient() accepted tokenFile")
	}
}
