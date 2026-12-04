// Package system contains OS-level adapters for the agent: configuration
// loading, credential storage, TLS/HTTP clients and self-monitoring.
package system

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/application/configuration"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/configutil"
)

// EnvPrefix is the environment variable prefix (OBSERVEPILOT_PLATFORM_URL …).
const EnvPrefix = "OBSERVEPILOT"

// LoadConfig loads the agent configuration from file + environment.
func LoadConfig(file string) (*configuration.Config, error) {
	var cfg configuration.Config
	if _, err := configutil.Load(file, EnvPrefix, configuration.Defaults(), &cfg); err != nil {
		return nil, err
	}
	if cfg.Agent.Labels == nil {
		cfg.Agent.Labels = map[string]string{}
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// EnrollmentToken resolves the enrollment token from config, env or file.
func EnrollmentToken(cfg *configuration.Config) func() string {
	return func() string {
		if t := strings.TrimSpace(cfg.Platform.EnrollmentToken); t != "" {
			return t
		}
		if t := strings.TrimSpace(os.Getenv("OBSERVEPILOT_ENROLLMENT_TOKEN")); t != "" {
			return t
		}
		if cfg.Platform.EnrollmentFile != "" {
			if b, err := os.ReadFile(cfg.Platform.EnrollmentFile); err == nil {
				return strings.TrimSpace(string(b))
			}
		}
		return ""
	}
}

// TLSConfig builds the outbound TLS configuration.
func TLSConfig(cfg configuration.TLSConfig) (*tls.Config, error) {
	tc := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.InsecureSkipVerify} //nolint:gosec // opt-in for development
	if cfg.CAFile != "" {
		pem, err := os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, fmt.Errorf("read CA file: %w", err)
		}
		pool, err := x509.SystemCertPool()
		if err != nil || pool == nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("no certificates found in %s", cfg.CAFile)
		}
		tc.RootCAs = pool
	}
	return tc, nil
}

// HTTPClient builds an HTTP client with bounded timeouts.
func HTTPClient(tc *tls.Config, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSClientConfig:       tc,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          10,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
	}
	return &http.Client{Transport: tr, Timeout: 2 * timeout}
}
