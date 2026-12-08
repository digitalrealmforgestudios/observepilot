package security

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

// The image vulnerability scan uses Trivy when it is installed on the host
// (AGENTS.md §7: reuse existing tools). Images of running containers are
// scanned at most once per ScanInterval (results are cached by image ID).

type trivyReport struct {
	Results []struct {
		Target          string `json:"Target"`
		Vulnerabilities []struct {
			VulnerabilityID  string `json:"VulnerabilityID"`
			PkgName          string `json:"PkgName"`
			InstalledVersion string `json:"InstalledVersion"`
			FixedVersion     string `json:"FixedVersion"`
			Severity         string `json:"Severity"`
			Title            string `json:"Title"`
			PrimaryURL       string `json:"PrimaryURL"`
			CVSS             map[string]struct {
				V3Score float64 `json:"V3Score"`
			} `json:"CVSS"`
		} `json:"Vulnerabilities"`
	} `json:"Results"`
}

var sevRank = map[string]int{contract.SeverityCritical: 4, contract.SeverityHigh: 3, contract.SeverityMedium: 2, contract.SeverityLow: 1}

// parseTrivy converts a Trivy JSON report into an image scan.
func parseTrivy(image string, b []byte, maxTop int) (contract.ImageVulnScan, error) {
	var tr trivyReport
	if err := json.Unmarshal(b, &tr); err != nil {
		return contract.ImageVulnScan{}, fmt.Errorf("invalid trivy output: %w", err)
	}
	scan := contract.ImageVulnScan{Image: image, ScannedAt: time.Now().UTC()}
	seen := map[string]bool{}
	var all []contract.Vulnerability
	for _, r := range tr.Results {
		for _, v := range r.Vulnerabilities {
			key := v.VulnerabilityID + "|" + v.PkgName + "|" + v.InstalledVersion
			if seen[key] {
				continue
			}
			seen[key] = true
			sev := strings.ToLower(v.Severity)
			switch sev {
			case contract.SeverityCritical:
				scan.Critical++
			case contract.SeverityHigh:
				scan.High++
			case contract.SeverityMedium:
				scan.Medium++
			case contract.SeverityLow:
				scan.Low++
			default:
				scan.Unknown++
				sev = "unknown"
			}
			cvss := 0.0
			for _, c := range v.CVSS {
				if c.V3Score > cvss {
					cvss = c.V3Score
				}
			}
			all = append(all, contract.Vulnerability{ID: v.VulnerabilityID, Package: v.PkgName, Installed: v.InstalledVersion, Fixed: v.FixedVersion,
				Severity: sev, Title: v.Title, CVSS: cvss, URL: v.PrimaryURL})
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if sevRank[all[i].Severity] != sevRank[all[j].Severity] {
			return sevRank[all[i].Severity] > sevRank[all[j].Severity]
		}
		if (all[i].Fixed != "") != (all[j].Fixed != "") {
			return all[i].Fixed != "" // fixable first
		}
		return all[i].CVSS > all[j].CVSS
	})
	if len(all) > maxTop {
		all = all[:maxTop]
	}
	scan.Top = all
	return scan, nil
}

// imageScanner runs Trivy on the images of running Docker containers.
type imageScanner struct {
	trivyPath    string
	dockerSocket string
	maxImages    int
	interval     time.Duration
	timeout      time.Duration

	mu    sync.Mutex
	cache map[string]contract.ImageVulnScan // image ID → scan
}

type runningImage struct {
	Image   string
	ImageID string
}

// runningImages lists images of running containers through the Docker
// Engine API (unix socket; never exposed over the network).
func (s *imageScanner) runningImages(ctx context.Context) ([]runningImage, error) {
	sock := s.dockerSocket
	if sock == "" {
		sock = hostPath("/var/run/docker.sock")
	}
	client := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://docker/containers/json", nil)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var cs []struct {
		Image   string `json:"Image"`
		ImageID string `json:"ImageID"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cs); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []runningImage
	for _, c := range cs {
		if c.ImageID == "" || seen[c.ImageID] {
			continue
		}
		seen[c.ImageID] = true
		out = append(out, runningImage{Image: c.Image, ImageID: c.ImageID})
	}
	return out, nil
}

// scan returns the scans of running images, refreshing stale ones.
func (s *imageScanner) scan(ctx context.Context) (contract.VulnerabilityReport, []string) {
	rep := contract.VulnerabilityReport{Scanner: "trivy", Enabled: true}
	var errs []string
	path := s.trivyPath
	if path == "" {
		p, err := exec.LookPath("trivy")
		if err != nil {
			return contract.VulnerabilityReport{Enabled: false}, nil
		}
		path = p
	}
	imgs, err := s.runningImages(ctx)
	if err != nil {
		return rep, []string{"vulnerability scan: cannot list Docker containers: " + err.Error()}
	}
	scanned := 0
	for _, img := range imgs {
		s.mu.Lock()
		cached, ok := s.cache[img.ImageID]
		s.mu.Unlock()
		if ok && time.Since(cached.ScannedAt) < s.interval {
			rep.Images = append(rep.Images, cached)
			continue
		}
		if scanned >= s.maxImages {
			if ok {
				rep.Images = append(rep.Images, cached)
			}
			continue // the rest is scanned in the next runs
		}
		scanned++
		cctx, cancel := context.WithTimeout(ctx, s.timeout)
		cmd := exec.CommandContext(cctx, path, "image", "--quiet", "--format", "json", "--scanners", "vuln", "--timeout", s.timeout.String(), img.Image)
		out, err := cmd.Output()
		cancel()
		var res contract.ImageVulnScan
		if err != nil {
			res = contract.ImageVulnScan{Image: img.Image, ImageID: img.ImageID, Error: strings.TrimSpace(firstLine(err.Error())), ScannedAt: time.Now().UTC()}
			errs = append(errs, fmt.Sprintf("trivy %s: %v", img.Image, err))
		} else if res, err = parseTrivy(img.Image, out, 25); err != nil {
			res = contract.ImageVulnScan{Image: img.Image, ImageID: img.ImageID, Error: err.Error(), ScannedAt: time.Now().UTC()}
		}
		res.ImageID = img.ImageID
		s.mu.Lock()
		s.cache[img.ImageID] = res
		s.mu.Unlock()
		rep.Images = append(rep.Images, res)
	}
	for _, img := range rep.Images {
		if img.ScannedAt.After(rep.ScannedAt) {
			rep.ScannedAt = img.ScannedAt
		}
	}
	sort.Slice(rep.Images, func(i, j int) bool {
		a, b := rep.Images[i], rep.Images[j]
		if a.Critical != b.Critical {
			return a.Critical > b.Critical
		}
		return a.High > b.High
	})
	return rep, errs
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
