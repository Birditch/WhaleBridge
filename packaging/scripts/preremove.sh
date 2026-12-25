#!/bin/sh
# Before removal, deb and rpm. An upgrade leaves the running service alone.
set -e

case ${1:-} in
    remove | deconfigure | 0) ;; # dpkg, dpkg, rpm
    *) exit 0 ;;
esac

if [ -d /run/systemd/system ]; then
    systemctl disable --now whalebridge.service || true
elif command -v systemctl >/dev/null; then
    systemctl disable whalebridge.service || true
fi
