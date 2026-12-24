#!/bin/sh
# After removal, deb and rpm. The state holds the identity of this computer: only
# "apt-get purge" deletes it. rpm has no such step, so there it always stays.
set -e

if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
fi

if [ "${1:-}" = purge ]; then
    rm -rf /var/lib/whalebridge
    if getent passwd whalebridge >/dev/null; then userdel whalebridge || true; fi
    if getent group whalebridge >/dev/null; then groupdel whalebridge || true; fi
fi
