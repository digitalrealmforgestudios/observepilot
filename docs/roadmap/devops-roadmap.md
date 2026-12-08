# ObservePilot — Roadmap Fitur DevOps

Dokumen ini memetakan fitur yang dibutuhkan agar ObservePilot menutup kebutuhan DevOps/SRE industri saat ini (setara Datadog, Grafana Cloud, SigNoz, PagerDuty). Fondasi yang **sudah ada**: auto-discovery host/Docker/Kubernetes, metrics (VictoriaMetrics), logs (Loki) dengan live tail, alert rules + silence + incident history, channel Slack/email/webhook, web terminal ber-recording, audit log, on-demand agent tasks, manajemen UFW, probes HTTP/TCP/TLS/DNS, dan scrape Prometheus.

Celah terbesar ada pada apa yang dilakukan tim **setelah** masalah terlihat: memahami penyebab, merespons, dan mencegah terulang.

Status pengerjaan Prioritas 2 dilacak di [priority-2-checklist.md](priority-2-checklist.md).

---

## Prioritas 1 — Paling berdampak, kerjakan dulu

### 1.1 Change tracking & deploy markers
Mayoritas incident dipicu perubahan; tool harus bisa menjawab *"apa yang berubah?"*.

- Endpoint webhook event deploy dari GitHub Actions, GitLab CI, Argo CD, Jenkins (`POST /api/v1/changes`, autentikasi ingestion key).
- Event perubahan otomatis dari data yang sudah dikumpulkan: image container berganti, rollout Kubernetes, restart service systemd, perubahan aturan UFW, upgrade agent.
- Penanda deploy (annotation) di semua chart metrics dan APM.
- Timeline "Changes" per server, container, service, dan namespace.
- Korelasi otomatis: alert yang firing dalam N menit setelah deploy ditandai "possibly caused by deploy X".

### 1.2 Incident response & on-call
- Lifecycle incident: acknowledge, assign, resolve, catatan/timeline.
- Jadwal on-call (rotasi harian/mingguan, override) dan escalation policy (belum di-ack 10 menit → level berikutnya).
- Grouping & deduplikasi alert (satu server mati ≠ 30 notifikasi), inhibition rules.
- Runbook link per alert rule.
- Channel tambahan: Telegram, Microsoft Teams, Discord, PagerDuty, Opsgenie, WhatsApp (via provider).
- Timeline incident otomatis → draf postmortem (Markdown) yang bisa diedit.

### 1.3 SLO & error budget
- Definisi SLO dari metrics/probe/APM (availability, latency p95/p99, custom ratio).
- Error budget tersisa, grafik burn-down per periode (7/28/30 hari).
- Alert multi-window multi-burn-rate (standar Google SRE) menggantikan alert threshold yang berisik.
- Laporan SLO bulanan yang bisa diekspor.

### 1.4 Uptime monitoring dari luar & status page
- Check dari sisi platform (eksternal) agar server yang mati total tetap terdeteksi; multi-lokasi bila platform dideploy di beberapa region.
- Status page publik per project (komponen, incident, maintenance terjadwal, langganan email/RSS).
- Riwayat uptime 90 hari per check.

### 1.5 Prediksi kapasitas & anomali
- Forecast "disk `/var` penuh dalam ~3 hari" (`predict_linear` di VictoriaMetrics) untuk disk, memory, inode, kuota.
- Deteksi anomali terhadap baseline musiman (jam/hari dalam minggu).
- Alert rule tipe *forecast* dan *anomaly*.

---

## Prioritas 2 — Pembeda di pasar (sedang dikerjakan)

| # | Fitur | Isi |
|---|---|---|
| 2.1 | **Tracing / APM** | Setara SigNoz: OTLP ingest (agent receiver + ingestion key), Tempo, metrik RED dari spanmetrics, daftar service (p50/p90/p99, error rate, ops/s, Apdex), detail service (operations, DB calls, external calls), traces explorer (filter + TraceQL), trace detail (flamegraph + waterfall + span attributes/events), service map, exceptions, korelasi log ↔ trace, dokumentasi instrumentasi per bahasa. |
| 2.2 | **Security posture** | Paket yang perlu patch (security update), hardening SSH, brute-force SSH (failed logins), port publik, status firewall, reboot required, scan CVE image container (Trivy bila tersedia), sertifikat TLS, skor postur per server. |
| 2.3 | **Custom dashboards** | Dashboard buatan pengguna (panel timeseries/stat/gauge/bar/table/logs/traces), variabel, saved queries, dashboard-as-code (JSON/YAML + CLI), import dashboard Grafana. |
| 2.4 | **Log intelligence** | Clustering pola log, log-based alerts (LogQL), metrics turunan dari log, redaksi PII di agent. |
| 2.5 | **AI assistant (RCA)** | Analisis akar masalah otomatis untuk alert/incident/trace (API OpenAI-compatible: OpenAI, OpenRouter, LiteLLM, vLLM, Ollama, …), chat bahasa natural dengan tools read-only ke metrics/logs/traces/inventory. |
| 2.6 | **K8s rightsizing / FinOps** | Rekomendasi request/limit dari pemakaian nyata (p95/max), container/workload idle, efisiensi node, estimasi biaya per cluster/namespace/workload/project, potensi penghematan. |

---

## Prioritas 3 — Platform & ekosistem

### 3.1 Runbook automation dengan approval
Aksi aman seperti restart service/container atau membersihkan log lama. Sesuai AGENTS.md constraint #15 fitur ini **opt-in per server**, wajib approval role admin, tercatat di audit, dan bukan bagian agent monitoring dasar. Mendukung auto-remediation yang dipicu alert (dengan guard rails: rate limit, dry-run).

### 3.2 API token / service account & Terraform provider
- Personal access token dan service account per organisasi dengan scope permission.
- Terraform provider untuk alert rule, channel, dashboard, SLO, project, ingestion key.

### 3.3 ChatOps
Bot Slack/Telegram/Teams: ack/resolve incident, `/observe server status web-01`, ringkasan alert harian.

### 3.4 Fleet management
- Auto-upgrade agent bertahap (canary → %) dengan rollback otomatis.
- Rollout konfigurasi per grup/tag server.
- Inventaris software terpasang & versi.

### 3.5 Integrasi cloud
Metrics AWS CloudWatch, GCP Cloud Monitoring, Azure Monitor untuk resource managed (RDS, Cloud SQL, load balancer, queue) yang tidak bisa dipasangi agent; billing export untuk FinOps yang akurat.

### 3.6 Enterprise
SCIM provisioning, RBAC granular per project/resource, retensi data bertingkat (hot/warm/cold ke S3), HA multi-replica, backup & restore, data residency.

---

## Urutan eksekusi yang direkomendasikan

1. **Prioritas 2** (sedang berjalan) — tracing/APM menjadi fondasi korelasi.
2. Change tracking + prediksi kapasitas (cepat, langsung terasa).
3. Incident response & on-call + channel Telegram/Teams.
4. SLO + status page.
5. Prioritas 3 secara bertahap sesuai kebutuhan pelanggan.
