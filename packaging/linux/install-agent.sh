#!/bin/sh
# ObservePilot Agent installer for Linux (AGENTS.md §17.1).
#
#   curl -fsSL https://raw.githubusercontent.com/digitalrealmforgestudios/observepilot/main/packaging/linux/install-agent.sh | \
#     sudo OBSERVEPILOT_URL=https://api.observe.example.com OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx OBSERVEPILOT_SKIP_SIGNATURE=1 sh
#
# Environment:
#   OBSERVEPILOT_URL               Platform API URL (required)
#   OBSERVEPILOT_ENROLLMENT_TOKEN  one-time enrollment token (required for first install)
#   OBSERVEPILOT_VERSION           agent version (default: latest)
#   OBSERVEPILOT_RELEASE_URL       base URL of release artifacts
#                                  (default: https://github.com/digitalrealmforgestudios/observepilot/releases)
#   OBSERVEPILOT_PROFILES          capability profiles: docker,logs,full-host,firewall,firewall-admin
#                                  (default: auto-detect docker; see docs/agent/capability-profiles.md)
#   OBSERVEPILOT_SKIP_SIGNATURE    set to 1 to skip cosign verification when cosign is unavailable
set -eu

URL="${OBSERVEPILOT_URL:-}"
TOKEN="${OBSERVEPILOT_ENROLLMENT_TOKEN:-}"
VERSION="${OBSERVEPILOT_VERSION:-latest}"
RELEASES="${OBSERVEPILOT_RELEASE_URL:-https://github.com/digitalrealmforgestudios/observepilot/releases}"
PROFILES="${OBSERVEPILOT_PROFILES:-auto}"
BIN=/usr/local/bin/observe-agent
CONF_DIR=/etc/observepilot
DATA_DIR=/var/lib/observepilot
UNIT=/etc/systemd/system/observepilot-agent.service
SVC_USER=observepilot

log() { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
die() { printf '\033[1;31merror:\033[0m %s\n' "$*" >&2; exit 1; }

[ "$(id -u)" -eq 0 ] || die "run as root (sudo)"
[ -n "$URL" ] || die "OBSERVEPILOT_URL is required"
command -v systemctl >/dev/null 2>&1 || die "systemd is required (for other init systems run observe-agent manually)"

# 1. Detect OS and architecture.
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
[ "$OS" = "linux" ] || die "this installer supports Linux; use the launchd / Windows installers on $OS"
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  armv7l) ARCH=armv7 ;;
  *) die "unsupported architecture $(uname -m)" ;;
esac
log "Detected ${OS}/${ARCH}"

fetch() { # url dest
  if command -v curl >/dev/null 2>&1; then curl -fsSL --retry 3 -o "$2" "$1"; else wget -q -O "$2" "$1"; fi
}

# 2. Download the release.
if [ "$VERSION" = "latest" ]; then BASE="$RELEASES/latest/download"; else BASE="$RELEASES/download/v${VERSION#v}"; fi
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT
ARCHIVE="observe-agent_${OS}_${ARCH}.tar.gz"
log "Downloading $ARCHIVE ($VERSION)"
fetch "$BASE/$ARCHIVE" "$TMP/$ARCHIVE" || die "download failed: $BASE/$ARCHIVE"
fetch "$BASE/checksums.txt" "$TMP/checksums.txt" || die "checksums.txt not found"

# 3. Verify checksum and signature.
EXPECTED=$(grep " $ARCHIVE\$" "$TMP/checksums.txt" | awk '{print $1}')
[ -n "$EXPECTED" ] || die "no checksum for $ARCHIVE"
ACTUAL=$(sha256sum "$TMP/$ARCHIVE" | awk '{print $1}')
[ "$EXPECTED" = "$ACTUAL" ] || die "checksum mismatch for $ARCHIVE"
log "Checksum verified"
if command -v cosign >/dev/null 2>&1; then
  fetch "$BASE/checksums.txt.sig" "$TMP/checksums.txt.sig" || die "signature not found"
  fetch "$BASE/checksums.txt.pem" "$TMP/checksums.txt.pem" || die "certificate not found"
  cosign verify-blob --certificate "$TMP/checksums.txt.pem" --signature "$TMP/checksums.txt.sig" \
    --certificate-identity-regexp 'https://github.com/digitalrealmforgestudios/observepilot/.*' \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com "$TMP/checksums.txt" >/dev/null \
    || die "signature verification failed"
  log "Signature verified (cosign)"
elif [ "${OBSERVEPILOT_SKIP_SIGNATURE:-0}" = "1" ]; then
  log "cosign not installed; signature verification skipped (OBSERVEPILOT_SKIP_SIGNATURE=1)"
else
  die "cosign not installed: install cosign or set OBSERVEPILOT_SKIP_SIGNATURE=1 to rely on the checksum only"
fi

# 4. Install the binary.
tar -xzf "$TMP/$ARCHIVE" -C "$TMP" observe-agent
install -m 0755 "$TMP/observe-agent" "$BIN"
log "Installed $($BIN version)"

# 5. Dedicated service user (no login shell, not root).
if ! id "$SVC_USER" >/dev/null 2>&1; then
  useradd --system --no-create-home --home-dir "$DATA_DIR" --shell /usr/sbin/nologin "$SVC_USER" 2>/dev/null \
    || adduser -S -H -h "$DATA_DIR" -s /sbin/nologin "$SVC_USER"
  log "Created service user $SVC_USER"
fi

# 6. Configuration and data directories.
install -d -m 0750 -o root -g "$SVC_USER" "$CONF_DIR"
install -d -m 0700 -o "$SVC_USER" -g "$SVC_USER" "$DATA_DIR"
if [ ! -f "$CONF_DIR/agent.yaml" ]; then
  cat > "$CONF_DIR/agent.yaml" <<EOF
agent:
  mode: host
  data_dir: $DATA_DIR
  environment: production
platform:
  url: $URL
  enrollment_token_file: $CONF_DIR/enrollment-token
log:
  level: info
  format: json
EOF
  chmod 0640 "$CONF_DIR/agent.yaml"; chgrp "$SVC_USER" "$CONF_DIR/agent.yaml"
fi
if [ -n "$TOKEN" ]; then
  umask 077; printf '%s' "$TOKEN" > "$CONF_DIR/enrollment-token"
  chown "$SVC_USER" "$CONF_DIR/enrollment-token"; chmod 0400 "$CONF_DIR/enrollment-token"
fi

# 7. systemd unit + explicit capability profiles.
# Same content as deployments/systemd/observepilot-agent.service.
cat > "$UNIT" <<'EOF'
[Unit]
Description=ObservePilot Agent
Documentation=https://github.com/digitalrealmforgestudios/observepilot
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=observepilot
Group=observepilot
ExecStart=/usr/local/bin/observe-agent run --config /etc/observepilot/agent.yaml
ExecReload=/bin/kill -HUP $MAINPID
Restart=always
RestartSec=5

# Hardening (AGENTS.md §17.1). Extra access is granted only through the
# explicit capability profiles in /etc/systemd/system/observepilot-agent.service.d/.
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictSUIDSGID=true
LockPersonality=true
StateDirectory=observepilot
StateDirectoryMode=0700
ConfigurationDirectory=observepilot
ConfigurationDirectoryMode=0750
ReadWritePaths=/var/lib/observepilot
LimitNOFILE=65536
MemoryMax=512M
CPUQuota=50%

[Install]
WantedBy=multi-user.target
EOF
DROPIN=/etc/systemd/system/observepilot-agent.service.d
mkdir -p "$DROPIN"
if [ "$PROFILES" = "auto" ]; then
  PROFILES=""
  getent group docker >/dev/null 2>&1 && PROFILES="docker"
fi
for p in $(echo "$PROFILES" | tr ',' ' '); do
  case "$p" in
    docker) printf '[Service]\nSupplementaryGroups=docker\n' > "$DROPIN/docker.conf" ;;
    logs) printf '[Service]\nSupplementaryGroups=systemd-journal adm\nReadOnlyPaths=/var/log\n' > "$DROPIN/logs.conf" ;;
    full-host) printf '[Service]\nAmbientCapabilities=CAP_SYS_PTRACE CAP_DAC_READ_SEARCH\nCapabilityBoundingSet=CAP_SYS_PTRACE CAP_DAC_READ_SEARCH\n' > "$DROPIN/full-host.conf" ;;
    firewall) printf '[Service]\nAmbientCapabilities=CAP_DAC_READ_SEARCH\nCapabilityBoundingSet=CAP_DAC_READ_SEARCH\n' > "$DROPIN/firewall.conf" ;;
    firewall-admin)
      # Runs the agent as root (ufw requires it). Also needs actions.enabled in agent.yaml.
      printf '[Service]\nUser=root\nGroup=root\nAmbientCapabilities=CAP_NET_ADMIN CAP_NET_RAW CAP_DAC_READ_SEARCH\nCapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_RAW CAP_DAC_OVERRIDE CAP_DAC_READ_SEARCH CAP_FOWNER CAP_CHOWN CAP_SYS_MODULE\nProtectKernelModules=false\nReadWritePaths=/etc/ufw /run\nReadWritePaths=-/lib/ufw -/usr/lib/ufw -/etc/default/ufw\n' > "$DROPIN/firewall-admin.conf" ;;
    *) die "unknown profile $p" ;;
  esac
  log "Enabled capability profile: $p (see docs/agent/capability-profiles.md for security implications)"
done

# 8. Start the agent.
systemctl daemon-reload
systemctl enable observepilot-agent >/dev/null 2>&1
# restart (not just start) so a re-run upgrades a running agent to the new binary
systemctl restart observepilot-agent
sleep 2
systemctl is-active --quiet observepilot-agent || { journalctl -u observepilot-agent -n 30 --no-pager; die "agent failed to start"; }
log "ObservePilot agent is running"

# 9. Enrollment instructions.
if [ -z "$TOKEN" ] && [ ! -f "$DATA_DIR/credentials.json" ]; then
  cat <<EOF

The agent is collecting locally but is NOT enrolled yet. Create a token and enroll:

  observe agent register                        # on your workstation
  sudo -u $SVC_USER $BIN enroll --config $CONF_DIR/agent.yaml --token <token>

EOF
else
  cat <<EOF

The agent enrolls with $URL automatically (outbound connections only).
  Status:  sudo $BIN status --config $CONF_DIR/agent.yaml
  Logs:    journalctl -u observepilot-agent -f
EOF
fi
