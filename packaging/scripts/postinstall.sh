#!/bin/sh
# After installation and upgrade, deb and rpm. Neither enables nor starts the
# service, and does not restart a running one: the program notices that its file
# has changed and restarts by itself.
set -e

case ${1:-} in
    abort-*) exit 0 ;; # dpkg: going back to the version that was there
esac

getent group whalebridge >/dev/null || groupadd --system whalebridge
getent passwd whalebridge >/dev/null ||
    useradd --system --gid whalebridge --home-dir /var/lib/whalebridge --no-create-home \
        --shell /usr/sbin/nologin --comment WhaleBridge whalebridge

if [ -d /run/systemd/system ]; then
    systemctl daemon-reload || true
fi

# dpkg passes the old version, empty the first time. rpm passes how many are installed.
if { [ "${1:-}" = configure ] && [ -z "${2:-}" ]; } || [ "${1:-}" = 1 ]; then
    echo "鲸桥已安装，服务尚未启用。登录并启动：sudo whale --system login"
fi
