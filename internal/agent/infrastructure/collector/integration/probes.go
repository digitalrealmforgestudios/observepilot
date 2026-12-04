package integration

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/agent/domain/telemetry"
)

// Probes never treat an open port as proof of health (AGENTS.md §4.3); each
// probe reports success, latency and the failure reason explicitly.

func probeRes(kind, name, target string) map[string]string {
	return map[string]string{"observepilot.resource.type": "probe", "probe.kind": kind, "probe.name": name, "probe.target": target, "service.name": "probe"}
}

// HTTPProbe checks HTTP(S) endpoint availability, status and latency.
type HTTPProbe struct {
	ID, URL, Method, Contains string
	Expect                    []int
	Timeout                   time.Duration
	Insecure                  bool
	Sink                      telemetry.Sink
	Status                    *Status
}

// Name implements MetricCollector.
func (p *HTTPProbe) Name() string { return "probe:http:" + p.ID }

// Collect implements MetricCollector.
func (p *HTTPProbe) Collect(ctx context.Context) error {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	method := p.Method
	if method == "" {
		method = http.MethodGet
	}
	client := &http.Client{Timeout: timeout, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: p.Insecure, MinVersion: tls.VersionTLS12}}} //nolint:gosec // opt-in per probe
	req, err := http.NewRequestWithContext(ctx, method, p.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "observepilot-probe")
	start := time.Now()
	resp, err := client.Do(req)
	latency := time.Since(start)
	b := telemetry.NewBuilder(probeRes("http", p.ID, p.URL), start)
	success, code := 0.0, 0
	var probeErr error
	if err != nil {
		probeErr = err
	} else {
		code = resp.StatusCode
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		ok := code >= 200 && code < 400
		if len(p.Expect) > 0 {
			ok = false
			for _, e := range p.Expect {
				if e == code {
					ok = true
				}
			}
		}
		if ok && p.Contains != "" && !strings.Contains(string(body), p.Contains) {
			ok = false
			probeErr = fmt.Errorf("response does not contain %q", p.Contains)
		}
		if ok {
			success = 1
		} else if probeErr == nil {
			probeErr = fmt.Errorf("unexpected status %d", code)
		}
		if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
			b.Gauge("probe.tls.cert_expiry", "s", time.Until(resp.TLS.PeerCertificates[0].NotAfter).Seconds(), nil)
		}
	}
	b.Gauge("probe.success", "1", success, nil)
	b.Gauge("probe.duration", "s", latency.Seconds(), nil)
	b.Gauge("probe.http.status_code", "1", float64(code), nil)
	p.Sink.EmitMetrics(ctx, b.Metrics()...)
	p.Status.Record("probe-http", p.ID, probeErr)
	return nil // a failing probe is data, not a collector failure
}

// TCPProbe checks TCP connectivity.
type TCPProbe struct {
	ID, Address string
	Timeout     time.Duration
	Sink        telemetry.Sink
	Status      *Status
}

// Name implements MetricCollector.
func (p *TCPProbe) Name() string { return "probe:tcp:" + p.ID }

// Collect implements MetricCollector.
func (p *TCPProbe) Collect(ctx context.Context) error {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	start := time.Now()
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", p.Address)
	latency := time.Since(start)
	success := 0.0
	if err == nil {
		success = 1
		_ = conn.Close()
	}
	b := telemetry.NewBuilder(probeRes("tcp", p.ID, p.Address), start)
	b.Gauge("probe.success", "1", success, nil)
	b.Gauge("probe.duration", "s", latency.Seconds(), nil)
	p.Sink.EmitMetrics(ctx, b.Metrics()...)
	p.Status.Record("probe-tcp", p.ID, err)
	return nil
}

// TLSProbe checks certificate validity and expiry.
type TLSProbe struct {
	ID, Address, ServerName string
	Timeout                 time.Duration
	Sink                    telemetry.Sink
	Status                  *Status
}

// Name implements MetricCollector.
func (p *TLSProbe) Name() string { return "probe:tls:" + p.ID }

// Collect implements MetricCollector.
func (p *TLSProbe) Collect(ctx context.Context) error {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	sn := p.ServerName
	if sn == "" {
		sn, _, _ = net.SplitHostPort(p.Address)
	}
	start := time.Now()
	d := &tls.Dialer{NetDialer: &net.Dialer{Timeout: timeout}, Config: &tls.Config{ServerName: sn, MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", p.Address)
	b := telemetry.NewBuilder(probeRes("tls", p.ID, p.Address), start)
	valid := 0.0
	if err == nil {
		valid = 1
		tc := conn.(*tls.Conn)
		certs := tc.ConnectionState().PeerCertificates
		if len(certs) > 0 {
			leaf := certs[0]
			b.Gauge("probe.tls.cert_expiry", "s", time.Until(leaf.NotAfter).Seconds(), telemetry.Attrs("issuer", leaf.Issuer.CommonName, "subject", leaf.Subject.CommonName))
			b.Gauge("probe.tls.cert_not_after", "s", float64(leaf.NotAfter.Unix()), nil)
		}
		_ = conn.Close()
	} else {
		// Distinguish certificate problems from connectivity problems.
		var certErr *tls.CertificateVerificationError
		if errors.As(err, &certErr) && len(certErr.UnverifiedCertificates) > 0 {
			b.Gauge("probe.tls.cert_expiry", "s", time.Until(certErr.UnverifiedCertificates[0].NotAfter).Seconds(), nil)
		}
	}
	b.Gauge("probe.tls.valid", "1", valid, nil)
	b.Gauge("probe.success", "1", valid, nil)
	b.Gauge("probe.duration", "s", time.Since(start).Seconds(), nil)
	p.Sink.EmitMetrics(ctx, b.Metrics()...)
	p.Status.Record("probe-tls", p.ID, err)
	return nil
}

// DNSProbe checks name resolution and latency.
type DNSProbe struct {
	ID, Host, Server, Type string
	Timeout                time.Duration
	Sink                   telemetry.Sink
	Status                 *Status
}

// Name implements MetricCollector.
func (p *DNSProbe) Name() string { return "probe:dns:" + p.ID }

// Collect implements MetricCollector.
func (p *DNSProbe) Collect(ctx context.Context) error {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	r := net.DefaultResolver
	if p.Server != "" {
		r = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: timeout}
			return d.DialContext(ctx, network, p.Server)
		}}
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	var n int
	var err error
	switch strings.ToUpper(p.Type) {
	case "MX":
		var mx []*net.MX
		mx, err = r.LookupMX(cctx, p.Host)
		n = len(mx)
	case "TXT":
		var txt []string
		txt, err = r.LookupTXT(cctx, p.Host)
		n = len(txt)
	case "CNAME":
		var c string
		c, err = r.LookupCNAME(cctx, p.Host)
		if c != "" {
			n = 1
		}
	default:
		var ips []net.IPAddr
		ips, err = r.LookupIPAddr(cctx, p.Host)
		n = len(ips)
	}
	success := 0.0
	if err == nil && n > 0 {
		success = 1
	}
	b := telemetry.NewBuilder(probeRes("dns", p.ID, p.Host), start)
	b.Gauge("probe.success", "1", success, nil)
	b.Gauge("probe.duration", "s", time.Since(start).Seconds(), nil)
	b.Gauge("probe.dns.answers", "{record}", float64(n), nil)
	p.Sink.EmitMetrics(ctx, b.Metrics()...)
	p.Status.Record("probe-dns", p.ID, err)
	return nil
}
