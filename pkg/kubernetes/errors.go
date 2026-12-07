package kubernetes

import (
	"errors"
	"fmt"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
)

// PublicError converts an error from a Kubernetes API call into a message that
// is safe to return to the user. Raw errors can embed the response body of the
// contacted server, which would turn the endpoint into a read primitive for
// internal services, so only fixed messages are returned.
func PublicError(err error) string {
	if err == nil {
		return ""
	}

	if errors.Is(err, ErrDestinationNotAllowed) {
		return ErrDestinationNotAllowed.Error()
	}

	var statusErr apierrors.APIStatus
	if errors.As(err, &statusErr) {
		switch code := statusErr.Status().Code; code {
		case 401:
			return "unauthorized: check the cluster credentials"
		case 403:
			return "forbidden: the credentials do not have access to this resource"
		case 404:
			return "resource not found"
		default:
			return fmt.Sprintf("kubernetes API server returned status %d", code)
		}
	}

	if strings.Contains(err.Error(), "x509") || strings.Contains(err.Error(), "tls:") {
		return "TLS verification with the Kubernetes API server failed"
	}

	return "cannot reach the Kubernetes API server"
}
