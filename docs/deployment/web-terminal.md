# Web terminal (SSH from the dashboard)

**Sidebar → Terminal** opens SSH sessions to monitored servers in the browser:
multiple tabs (several servers, or several shells on one server), automatic
login, adjustable font size and terminal height, full screen, and session
history with replay.

```
Browser (xterm.js) ──WebSocket (wss://api.<domain>)──▶ Platform API ──SSH :22──▶ server
```

The **Platform API** opens the SSH connection, so it must reach every server
on its SSH port. The agent is not involved and gains no new privileges.

## Enable

1. Generate a key once and keep it (it decrypts the stored SSH logins):

   ```bash
   openssl rand -base64 32
   ```

2. Docker Compose: `OP_TERMINAL_ENCRYPTION_KEY=<key>` in `deployments/docker/.env`,
   then `docker compose up -d api`. Other setups: `terminal.encryption_key` in
   `platform.yaml` or `OBSERVEPILOT_API_TERMINAL_ENCRYPTION_KEY`.
3. In the dashboard, open **Terminal**, pick a server and enter its SSH login
   once — later sessions log in automatically:
   - **Host / IP**: an IPv4 / IPv6 address or a DNS name. Addresses the agent
     discovered on that server (LAN, `wg0`, `tun0`…) are offered as one-click
     suggestions.
   - **SSH port**: 22 by default, any port 1–65535.
   - **Username & password**, or **username & private key** (OpenSSH / PEM:
     ed25519, RSA, ECDSA; paste or load from a file; passphrase if encrypted).
   - **Test connection** checks reachability, the SSH handshake and the login
     from the Platform API host, without saving anything.

Without the key the page explains how to enable it and the API answers `503`.

## Private networks and VPNs

ObservePilot does not care how the network is built: the Platform API opens a
plain TCP connection to `host:port`. If the API host can reach that address —
same LAN, site-to-site VPN, WireGuard / OpenVPN / Tailscale, cloud VPC peering —
the terminal works. Private ranges (`10.0.0.0/8`, `172.16.0.0/12`,
`192.168.0.0/16`, `100.64.0.0/10`, `fd00::/8`) are accepted like any other
address.

When the API runs in Docker:

- A VPN running **on the host** (e.g. `wg0`) works without changes: container
  traffic leaves through the host's routing table.
- A VPN running **in another container** is only reachable from containers that
  share its network (`network_mode: "service:vpn"` or the same Docker network).
- Internal DNS names must resolve **inside the API container**; use the IP
  address, or set `dns:` / `extra_hosts:` on the `api` service.
- Quick check from the API host: `nc -vz <ip> <port>`, or use **Test connection**.

Test results tell where it fails: `connect` (no route, firewall, wrong port),
`auth` (reachable, login rejected), `host_key` (pinned key changed),
`validate` (e.g. `10.0.0.5:2222` typed in the host field — the port has its own
field).

## Security model

| Control | Behaviour |
|---|---|
| Who | `infra:operate` (organization **admin** / **owner**); re-checked when the WebSocket attaches |
| Credentials | AES-256-GCM with `terminal.encryption_key`, bound to the server ID; write-only (never returned by the API) |
| Host key | SHA256 fingerprint pinned on first connection; a changed key is refused until an admin resets the pin |
| WebSocket auth | Single-use ticket (32 random bytes, stored hashed, valid 60 s) from `POST /servers/{id}/terminal/sessions`; origin must be in `http.cors_origins` |
| Audit | `terminal.credential.update/delete/test`, `terminal.session.start/end/failed`, `terminal.recording.view` |
| Recording | Session **output** (what the operator saw) as asciicast v2 in `terminal.recordings_dir`; keystrokes that the server does not echo (passwords) are not recorded |
| Limits | `idle_timeout` (default 1 h without input), `max_duration` (12 h), `max_recording_bytes` (256 MiB), `retention_days` (90) |

Recordings are files, not database rows. With several API replicas, mount
`terminal.recordings_dir` on a shared volume, otherwise a recording can only be
replayed through the replica that recorded it.

## Configuration

```yaml
terminal:
  encryption_key: ""        # required to enable
  websocket_url: ""         # browser-reachable API URL; default http.public_url
  record: true
  recordings_dir: /var/lib/observepilot/terminal-recordings
  max_recording_bytes: 268435456
  retention_days: 90
  idle_timeout: 1h          # 0 = never
  max_duration: 12h
  dial_timeout: 15s
```

The dashboard's `/api` proxy cannot carry WebSockets, so the browser connects
to the API URL directly. Caddy and Traefik forward WebSockets without extra
configuration; other proxies need `Upgrade` / `Connection` headers passed
through and a read timeout above 30 s (the API pings every 25 s).

## API

```
GET    /api/v1/terminal/config
GET    /api/v1/terminal/credentials
GET    /api/v1/servers/{id}/terminal/credential
PUT    /api/v1/servers/{id}/terminal/credential     {host, port, username, auth_type: password|key, password | private_key [+ passphrase], reset_host_key}
DELETE /api/v1/servers/{id}/terminal/credential
POST   /api/v1/servers/{id}/terminal/credential/test  same body as PUT (empty secret = stored) → {ok, stage, message, address, host_key_fingerprint, latency_ms}
POST   /api/v1/servers/{id}/terminal/sessions       {cols, rows} → {session_id, ticket, websocket_url}
GET    /api/v1/terminal/sessions/{id}/ws?ticket=    WebSocket: binary frames = terminal bytes; text frames = JSON control
GET    /api/v1/terminal/sessions?server_id=
GET    /api/v1/terminal/sessions/{id}/recording     asciicast v2
```

Control messages: client → `{"type":"resize","cols":120,"rows":40}`;
server → `ready`, `exit` (`code`), `error` (`message`).

## Troubleshooting

| Symptom | Fix |
|---|---|
| "cannot open the terminal WebSocket" | `terminal.websocket_url` / `http.public_url` must be reachable from the browser; the proxy must forward WebSockets |
| "cannot reach host:port from the Platform API host" | No route from the API host / container to that address (VPN down, firewall, wrong port); see *Private networks and VPNs* |
| "SSH authentication failed" | Wrong username, password or key; key-only servers need the key in `~/.ssh/authorized_keys` |
| "SSH host key … changed" | The server was reinstalled or its host key rotated: tick **Reset pinned host key** in the SSH settings (verify first) |
| "stored SSH credential cannot be decrypted" | `terminal.encryption_key` changed: save the SSH login again |
