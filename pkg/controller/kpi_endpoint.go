package controller

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const allowedKPIEndpointsEnv = "IDO_ALLOWED_KPI_ENDPOINTS"

// validateKPIEndpoint authorizes the complete URL, including port and path. CR
// authors cannot extend this administrator-controlled list. Private telemetry
// services are supported without permitting arbitrary internal-network access.
func validateKPIEndpoint(endpoint string) error {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return fmt.Errorf("endpoint must be an absolute HTTP(S) URL without credentials, query, or fragment")
	}
	for _, allowed := range strings.Split(os.Getenv(allowedKPIEndpointsEnv), ",") {
		if endpoint == strings.TrimSpace(allowed) {
			return nil
		}
	}
	return fmt.Errorf("endpoint is not approved by the administrator")
}

func newTelemetryClient() *http.Client {
	return &http.Client{
		Timeout: 5 * time.Second,
		// A trusted endpoint must never redirect a request to another service or
		// path. Return the redirect response without making another request.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
