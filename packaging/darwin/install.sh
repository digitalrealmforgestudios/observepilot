#!/bin/sh
# ObservePilot Agent installer for macOS (launchd).
#   sudo OBSERVEPILOT_URL=https://observe.example.com OBSERVEPILOT_ENROLLMENT_TOKEN=ope_xxx sh install.sh
set -eu
URL="${OBSERVEPILOT_URL:?OBSERVEPILOT_URL is required}"
TOKEN="${OBSERVEPILOT_ENROLLMENT_TOKEN:-}"
VERSION="${OBSERVEPILOT_VERSION:-latest}"
RELEASES="${OBSERVEPILOT_RELEASE_URL:-https://github.com/digitalrealmforgestudios/observepilot/releases}"
[ "$(id -u)" -eq 0 ] || { echo "run with sudo" >&2; exit 1; }

case "$(uname -m)" in x86_64) ARCH=amd64 ;; arm64) ARCH=arm64 ;; *) echo "unsupported arch" >&2; exit 1 ;; esac
if [ "$VERSION" = "latest" ]; then BASE="$RELEASES/latest/download"; else BASE="$RELEASES/download/v${VERSION#v}"; fi
TMP=$(mktemp -d); trap 'rm -rf "$TMP"' EXIT
ARCHIVE="observe-agent_darwin_${ARCH}.tar.gz"
curl -fsSL -o "$TMP/$ARCHIVE" "$BASE/$ARCHIVE"
curl -fsSL -o "$TMP/checksums.txt" "$BASE/checksums.txt"
EXPECTED=$(grep " $ARCHIVE\$" "$TMP/checksums.txt" | awk '{print $1}')
ACTUAL=$(shasum -a 256 "$TMP/$ARCHIVE" | awk '{print $1}')
[ -n "$EXPECTED" ] && [ "$EXPECTED" = "$ACTUAL" ] || { echo "checksum mismatch" >&2; exit 1; }

tar -xzf "$TMP/$ARCHIVE" -C "$TMP" observe-agent
install -m 0755 "$TMP/observe-agent" /usr/local/bin/observe-agent
install -d -m 0750 /usr/local/etc/observepilot /usr/local/var/log
install -d -m 0700 "/Library/Application Support/ObservePilot"
if [ ! -f /usr/local/etc/observepilot/agent.yaml ]; then
  cat > /usr/local/etc/observepilot/agent.yaml <<EOF
agent:
  mode: host
  data_dir: "/Library/Application Support/ObservePilot"
platform:
  url: $URL
  enrollment_token_file: /usr/local/etc/observepilot/enrollment-token
EOF
fi
if [ -n "$TOKEN" ]; then (umask 077; printf '%s' "$TOKEN" > /usr/local/etc/observepilot/enrollment-token); fi

PLIST=/Library/LaunchDaemons/com.observepilot.agent.plist
curl -fsSL -o "$PLIST" "$URL/releases/com.observepilot.agent.plist" 2>/dev/null || \
  /usr/local/bin/observe-agent service install --config /usr/local/etc/observepilot/agent.yaml
[ -f "$PLIST" ] && { chown root:wheel "$PLIST"; chmod 0644 "$PLIST"; launchctl bootstrap system "$PLIST" 2>/dev/null || launchctl load -w "$PLIST"; }
echo "ObservePilot agent installed. Status: sudo observe-agent status --config /usr/local/etc/observepilot/agent.yaml"
