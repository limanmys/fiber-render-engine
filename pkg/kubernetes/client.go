package kubernetes

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/clientcmd/api"
)

type Client struct {
	clientset  *kubernetes.Clientset
	config     *rest.Config
	httpClient *http.Client
}

// NewClient returns a Kubernetes client for the given base64 kubeconfig,
// reusing a cached client when the same kubeconfig was used recently.
func NewClient(kubeconfigBase64 string) (*Client, error) {
	key := cacheKey(kubeconfigBase64)
	if client, ok := clients.get(key); ok {
		return client, nil
	}

	client, err := createClientFromBase64Config(kubeconfigBase64)
	if err != nil {
		return nil, err
	}

	clients.put(key, client)
	return client, nil
}

func (kc *Client) GetClientset() *kubernetes.Clientset {
	return kc.clientset
}

func (kc *Client) GetConfig() *rest.Config {
	return kc.config
}

// close releases idle connections held by the client.
func (kc *Client) close() {
	if kc.httpClient != nil {
		kc.httpClient.CloseIdleConnections()
	}
}

func createClientFromBase64Config(kubeconfigBase64 string) (*Client, error) {
	// Decode base64
	kubeconfigData, err := base64.StdEncoding.DecodeString(kubeconfigBase64)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64 kubeconfig: %v", err)
	}

	// Parse kubeconfig directly from data without creating temp files
	config, err := clientcmd.Load(kubeconfigData)
	if err != nil {
		return nil, fmt.Errorf("failed to parse kubeconfig: %v", err)
	}

	// Security: reject kubeconfigs that declare exec credential plugins.
	// The exec field allows running arbitrary commands on the host to obtain
	// credentials. Since kubeconfigs are user-supplied here, honoring exec
	// would permit remote command execution as the render engine user (root).
	if err := validateNoExecPlugins(config); err != nil {
		return nil, err
	}

	// Security: reject every field that makes the client read a local file or
	// route traffic elsewhere. The render engine runs as root, so a path such as
	// tokenFile: /liman/keys/service.key would be read and sent to the cluster.
	if err := validateNoLocalReferences(config); err != nil {
		return nil, err
	}

	// Build config directly from the loaded config
	restConfig, err := buildConfigFromAPIConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to build rest config: %v", err)
	}

	// Security: every connection goes through the guarded dialer, which refuses
	// Liman's internal services and link-local/metadata addresses after DNS
	// resolution. Environment proxies are disabled so the dialer sees the real
	// destination instead of a proxy address.
	restConfig.Dial = guardedDialer()
	restConfig.Proxy = noProxy

	// Security: never follow HTTP redirects. A user-controlled server could
	// otherwise bounce the root-privileged client to internal services.
	httpClient, err := rest.HTTPClientFor(restConfig)
	if err != nil {
		return nil, fmt.Errorf("failed to create http client: %v", err)
	}
	httpClient.CheckRedirect = noRedirect

	// Create clientset
	clientset, err := kubernetes.NewForConfigAndClient(restConfig, httpClient)
	if err != nil {
		return nil, fmt.Errorf("failed to create kubernetes client: %v", err)
	}

	return &Client{
		clientset:  clientset,
		config:     restConfig,
		httpClient: httpClient,
	}, nil
}

func buildConfigFromAPIConfig(config *api.Config) (*rest.Config, error) {
	return clientcmd.NewDefaultClientConfig(*config, &clientcmd.ConfigOverrides{}).ClientConfig()
}

// validateNoExecPlugins ensures that no auth info in the kubeconfig relies on
// an exec credential plugin, which would execute arbitrary commands on the
// host when the client establishes a connection. This is unsafe for
// user-supplied kubeconfigs, so any such declaration is rejected outright.
func validateNoExecPlugins(config *api.Config) error {
	for name, authInfo := range config.AuthInfos {
		if authInfo == nil {
			continue
		}
		if authInfo.Exec != nil {
			return fmt.Errorf("kubeconfig auth info %q uses an exec credential plugin, which is not permitted for security reasons", name)
		}
	}
	return nil
}

// validateNoLocalReferences rejects kubeconfig fields that point to files on the
// host or delegate authentication/transport to something other than inline data.
// Only inline credentials (token, *-data, username/password) are accepted.
func validateNoLocalReferences(config *api.Config) error {
	for name, authInfo := range config.AuthInfos {
		if authInfo == nil {
			continue
		}
		switch {
		case authInfo.TokenFile != "":
			return fmt.Errorf("kubeconfig auth info %q uses tokenFile, use an inline token instead", name)
		case authInfo.ClientCertificate != "":
			return fmt.Errorf("kubeconfig auth info %q uses client-certificate, use client-certificate-data instead", name)
		case authInfo.ClientKey != "":
			return fmt.Errorf("kubeconfig auth info %q uses client-key, use client-key-data instead", name)
		case authInfo.AuthProvider != nil:
			return fmt.Errorf("kubeconfig auth info %q uses an auth-provider, which is not permitted", name)
		}
	}

	for name, cluster := range config.Clusters {
		if cluster == nil {
			continue
		}
		switch {
		case cluster.CertificateAuthority != "":
			return fmt.Errorf("kubeconfig cluster %q uses certificate-authority, use certificate-authority-data instead", name)
		case cluster.ProxyURL != "":
			return fmt.Errorf("kubeconfig cluster %q uses proxy-url, which is not permitted", name)
		}
	}

	return nil
}

func noProxy(_ *http.Request) (*url.URL, error) {
	return nil, nil
}

func noRedirect(_ *http.Request, _ []*http.Request) error {
	return http.ErrUseLastResponse
}

// ClearCache clears the client cache (useful for testing or memory management)
func ClearCache() {
	clients.clear()
}
