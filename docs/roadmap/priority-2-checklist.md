# Checklist Pengerjaan — Prioritas 2

Status: `[x]` selesai · `[ ]` belum. Diperbarui selama pengerjaan.
Roadmap lengkap: [devops-roadmap.md](devops-roadmap.md).

## 2.1 Tracing / APM (setara SigNoz)

### Ingestion
- [x] OTLP receiver di agent (HTTP :4318 + gRPC :4317) untuk traces/metrics/logs aplikasi, masuk persistent queue
- [x] Enrichment resource (host.id, host.name) untuk span dari aplikasi lokal
- [x] Ingestion key per project (buat/list/revoke, disimpan hashed) untuk aplikasi tanpa agent
- [x] Data plane menerima agent credential **atau** ingestion key; atribut tenant selalu ditimpa
- [x] OTel Collector: connector `spanmetrics` (RED + exceptions) dan `servicegraph` → VictoriaMetrics
- [x] Label tenant & batas kardinalitas untuk metrik APM
- [x] Tempo aktif secara default (multi-tenant), compose dev & production diperbarui

### Query API (Platform)
- [x] Tempo client: search TraceQL, trace by ID (protobuf), tags, tag values — tenant via X-Scope-OrgID
- [x] Builder TraceQL terstruktur (aman dari injection) + mode TraceQL mentah dengan injeksi scope project
- [x] Daftar service: ops/s, error rate, p50/p90/p99, Apdex
- [x] Detail service: time series latency/rate/error/Apdex, top operations, DB calls, external calls
- [x] Detail operation (endpoint)
- [x] Service map (node + edge: rate, error, latency)
- [x] Traces explorer: filter service/operation/status/durasi/atribut, daftar span & trace
- [x] Trace detail: span tree, resource, attributes, events, links
- [x] Exceptions: dikelompokkan per service + tipe, contoh trace
- [x] Korelasi trace → logs (trace_id)
- [x] Pengaturan Apdex threshold per service

### Dashboard
- [x] Navigasi APM (Services, Traces, Service Map, Exceptions, Setup)
- [x] Halaman Services
- [x] Halaman detail service (Overview, Operations, Traces, Exceptions)
- [x] Traces explorer (filter panel, list view, histogram durasi, TraceQL)
- [x] Trace detail: **flamegraph**, waterfall/gantt, span detail drawer, logs terkait
- [x] Service map interaktif
- [x] Halaman Exceptions
- [x] Halaman Setup/Get started (endpoint, ingestion key, snippet per bahasa)

### Dokumentasi
- [x] Arsitektur APM & konfigurasi
- [x] Panduan instrumentasi: Go, Node.js, Python, Java, .NET, PHP, Ruby
- [x] Kirim via agent vs ingestion key, Kubernetes, OTel Collector sidecar
- [x] Troubleshooting

## 2.2 Security posture
- [x] Collector security di agent (paket upgradable/security, SSH hardening, failed logins, firewall, reboot required)
- [x] Scan CVE image container via Trivy (opsional, bila terpasang)
- [x] Laporan security dikirim agent → disimpan per server (PostgreSQL)
- [x] Metrik security (findings, failed logins, vulns) untuk alert & tren
- [x] API: ringkasan postur, findings, vulnerabilities, per server
- [x] Dashboard halaman Security + tab Security di detail server
- [x] Default alert rules (brute force SSH, critical CVE)
- [x] Dokumentasi

## 2.3 Custom dashboards
- [x] Model & penyimpanan dashboard + saved queries (PostgreSQL + memory)
- [x] API CRUD dashboard & saved queries
- [x] Label values API untuk variabel
- [x] Import dashboard Grafana (JSON) & export
- [x] Dashboard UI: grid, panel editor, tipe panel (timeseries, stat, gauge, bar, table, logs, traces), variabel
- [x] Dashboard-as-code via CLI (`observe dashboards apply/export/list`)
- [x] Dokumentasi

## 2.4 Log intelligence
- [x] Clustering pola log (API + UI)
- [x] Log-based alert rules (LogQL)
- [x] Metrics dari log (LogQL range query) untuk explorer & dashboard
- [x] Redaksi PII di agent (email, kartu, token, password, JWT; dapat dikonfigurasi)
- [x] Dokumentasi

## 2.5 AI assistant (RCA)
- [x] Integrasi LLM generik via API OpenAI-compatible `/v1` (`OPENAPI_HOST`, `OPENAPI_MODEL`, `OPENAPI_APIKEY`; nonaktif bila belum diisi)
- [x] Tools read-only ber-scope tenant: metrics, logs, traces, inventory, alerts
- [x] RCA untuk alert / incident / trace
- [x] Chat bahasa natural (streaming)
- [x] UI: panel asisten + tombol "Analyze with AI"
- [x] Dokumentasi (termasuk privasi data)

## 2.6 K8s rightsizing / FinOps
- [x] Rekomendasi rightsizing CPU/memory per workload/container
- [x] Deteksi container/workload idle (Docker & Kubernetes)
- [x] Efisiensi node (allocatable vs requested vs used)
- [x] Pengaturan harga & estimasi biaya per cluster/namespace/workload/project
- [x] Dashboard FinOps
- [x] Dokumentasi

## Verifikasi
- [x] `go build ./...`, `go vet`, unit test lolos, `golangci-lint` 0 issues
- [x] Dashboard `tsc` + `next build` lolos
- [ ] Validasi config OTel Collector (`otelcol-contrib validate --config deployments/observability/otel-collector/config.yaml`) — belum dijalankan di lingkungan pengembangan
- [ ] Uji end-to-end dengan stack Docker Compose (Tempo, collector, aplikasi ter-instrumentasi, Trivy, Kubernetes, provider LLM)
