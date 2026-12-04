#!/bin/sh
# deb/rpm pre-install: dedicated non-root service user.
set -e
if ! id observepilot >/dev/null 2>&1; then
  useradd --system --no-create-home --home-dir /var/lib/observepilot --shell /usr/sbin/nologin observepilot
fi
install -d -m 0700 -o observepilot -g observepilot /var/lib/observepilot
