// Package control implements the agent's adapters to the platform control
// plane: the REST client (enrollment, heartbeat, config, inventory) and the
// gRPC control stream client. All connections are outbound-only.
package control

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	appcontrol "github.com/digitalrealmforgestudios/observepilot/internal/agent/application/control"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// HTTPClient implements application/control.PlatformClient over HTTPS REST.
type HTTPClient struct {
	baseURL   string
	client    *http.Client
	userAgent string
}

// NewHTTPClient creates the REST client.
func NewHTTPClient(baseURL string, client *http.Client, userAgent string) *HTTPClient {
	return &HTTPClient{baseURL: strings.TrimRight(baseURL, "/"), client: client, userAgent: userAgent}
}

var _ appcontrol.PlatformClient = (*HTTPClient)(nil)

// APIError is a non-2xx response from the platform.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("platform returned %d %s: %s", e.Status, e.Code, e.Message)
}

// Enroll implements PlatformClient.
func (c *HTTPClient) Enroll(ctx context.Context, req contract.EnrollRequest) (contract.EnrollResponse, error) {
	var out contract.EnrollResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/agent/enroll", nil, req, &out)
	return out, err
}

// Heartbeat implements PlatformClient.
func (c *HTTPClient) Heartbeat(ctx context.Context, creds appcontrol.Credentials, req contract.HeartbeatRequest) (contract.HeartbeatResponse, error) {
	var out contract.HeartbeatResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/agent/heartbeat", &creds, req, &out)
	return out, err
}

// FetchConfig implements PlatformClient.
func (c *HTTPClient) FetchConfig(ctx context.Context, creds appcontrol.Credentials) (contract.RemoteConfig, error) {
	var out contract.RemoteConfig
	err := c.do(ctx, http.MethodGet, "/api/v1/agent/config", &creds, nil, &out)
	return out, err
}

// PublishInventory implements PlatformClient.
func (c *HTTPClient) PublishInventory(ctx context.Context, creds appcontrol.Credentials, rep contract.InventoryReport) (contract.InventoryAck, error) {
	var out contract.InventoryAck
	err := c.do(ctx, http.MethodPost, "/api/v1/agent/inventory", &creds, rep, &out)
	return out, err
}

// PublishSecurity sends the security posture report of the server.
func (c *HTTPClient) PublishSecurity(ctx context.Context, creds appcontrol.Credentials, rep contract.SecurityReport) error {
	return c.do(ctx, http.MethodPost, "/api/v1/agent/security", &creds, rep, nil)
}

// RotateCredential implements PlatformClient.
func (c *HTTPClient) RotateCredential(ctx context.Context, creds appcontrol.Credentials) (contract.RotateCredentialResponse, error) {
	var out contract.RotateCredentialResponse
	err := c.do(ctx, http.MethodPost, "/api/v1/agent/credential/rotate", &creds, struct{}{}, &out)
	return out, err
}

// UpgradeInfo implements PlatformClient.
func (c *HTTPClient) UpgradeInfo(ctx context.Context, creds appcontrol.Credentials) (*contract.UpgradeInfo, error) {
	var out contract.UpgradeInfo
	err := c.do(ctx, http.MethodGet, "/api/v1/agent/upgrade", &creds, nil, &out)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusNoContent {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if out.Version == "" {
		return nil, nil
	}
	return &out, nil
}

func (c *HTTPClient) do(ctx context.Context, method, path string, creds *appcontrol.Credentials, in, out any) error {
	base := c.baseURL
	if creds != nil && creds.PlatformURL != "" {
		base = strings.TrimRight(creds.PlatformURL, "/")
	}
	var body io.Reader
	gz := false
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		if len(raw) > 32*1024 { // compress large inventory reports
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			_, _ = zw.Write(raw)
			_ = zw.Close()
			raw = buf.Bytes()
			gz = true
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
		if gz {
			req.Header.Set("Content-Encoding", "gzip")
		}
	}
	if creds != nil {
		req.Header.Set(contract.HeaderAuthorization, "Bearer "+creds.Credential)
		req.Header.Set(contract.HeaderAgentID, creds.AgentID)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode == http.StatusNoContent {
		return &APIError{Status: resp.StatusCode}
	}
	if resp.StatusCode >= 300 {
		var e contract.ErrorResponse
		_ = json.Unmarshal(data, &e)
		apiErr := &APIError{Status: resp.StatusCode, Code: e.Error, Message: e.Message}
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return fmt.Errorf("%w: %v", appcontrol.ErrUnauthorized, apiErr)
		}
		return apiErr
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}
