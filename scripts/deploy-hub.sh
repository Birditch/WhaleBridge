#!/bin/sh
# Runs on the hub's own host, as described in docs/operations.md. Puts an uploaded
# build into service: the image the relay and hub run, and the programs the hub
# hands out. Waits until the container is healthy and goes back by itself when it
# is not.
#
#   deploy-hub.sh <directory>   the output of scripts/build.sh and scripts/sign-release.go
#                               (programs, SHA256SUMS, RELEASE.json, RELEASE.json.sig)
#   deploy-hub.sh --rollback    back to the image and programs from before the last deployment
#
#   WB_HOME   the deployment directory, /opt/whalebridge unless set. It holds compose.yaml,
#             .env (WB_IMAGE, WB_RELAY_DIR), build/ (Dockerfile, .dockerignore, deploy/volume)
#             and relay/ (the configuration directory, owned by 65532).
set -eu
home=${WB_HOME:-/opt/whalebridge}
env=$home/.env
shelf=$home/relay/downloads
kept=$home/relay/downloads.previous
name=whalebridge-relay

current() { sed -n 's/^WB_IMAGE=//p' "$env"; }

# run <image>: point the deployment at an image and wait for it to answer.
run() {
    tmp=$(mktemp "$home/.env.XXXXXX")
    sed "s|^WB_IMAGE=.*|WB_IMAGE=$1|" "$env" > "$tmp"
    chmod 600 "$tmp"
    mv -f "$tmp" "$env"
    docker compose --project-directory "$home" up -d --remove-orphans
    n=0
    state=starting
    while [ "$n" -lt 40 ]; do
        state=$(docker inspect -f '{{.State.Health.Status}}' "$name" 2>/dev/null || echo missing)
        if [ "$state" = healthy ]; then
            echo "已在运行：$1"
            return 0
        fi
        n=$((n + 1))
        sleep 3
    done
    echo "容器没有恢复正常，状态是 $state。最近的日志：" >&2
    docker logs --tail 40 "$name" >&2 || true
    return 1
}

# exchange: swap the programs on offer with the set kept from before.
exchange() {
    [ -d "$kept" ] || return 0
    mv "$shelf" "$shelf.swap"
    mv "$kept" "$shelf"
    mv "$shelf.swap" "$kept"
}

back() {
    previous=$(cat "$home/.previous-image" 2>/dev/null || true)
    if [ -z "$previous" ]; then
        echo "没有记录上一个镜像，无法回滚" >&2
        return 1
    fi
    now=$(current)
    exchange
    run "$previous" || return 1
    echo "$now" > "$home/.previous-image"
}

if [ "${1:-}" = --rollback ]; then
    back
    exit
fi

stage=${1:-}
if [ -z "$stage" ] || [ ! -f "$stage/RELEASE.json" ] || [ ! -f "$stage/RELEASE.json.sig" ]; then
    echo "用法：deploy-hub.sh <构建目录> | --rollback（目录里要有程序、SHA256SUMS 和签名清单）" >&2
    exit 2
fi
stage=$(cd "$stage" && pwd)
(cd "$stage" && sha256sum -c SHA256SUMS >/dev/null) || { echo "$stage 里的文件和 SHA256SUMS 不一致" >&2; exit 1; }

case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) echo "不支持的架构 $(uname -m)" >&2; exit 1 ;;
esac
program=$stage/whalebridge-linux-$arch
chmod 0755 "$program"
# "WhaleBridge 0.3.0 (fba547dc2380) linux amd64 go1.27.5"
said=$("$program" version)
version=$(echo "$said" | cut -d' ' -f2)
revision=$(echo "$said" | cut -d' ' -f3 | tr -d '()')
case "$version$revision" in *[!0-9A-Za-z._-]* | "")
    echo "无法识别构建的版本：$said" >&2
    exit 1 ;;
esac
grep -q "\"version\": \"$version\"" "$stage/RELEASE.json" || { echo "签名清单不是 $version 的" >&2; exit 1; }
image=whalebridge:$version-$revision

mkdir -p "$home/build/dist"
install -m 0755 "$program" "$home/build/dist/whalebridge-linux-$arch"
docker build -q --build-arg VERSION="$version" --build-arg REVISION="$revision" -t "$image" "$home/build" >/dev/null
echo "已构建镜像 $image"

previous=$(current)
# The programs on offer change together with the image: the set from before is
# kept whole, and the new one is filled in beside it before it takes its place.
rm -rf "$kept" "$shelf.new"
mkdir -m 0755 "$shelf.new"
for file in "$stage"/whalebridge-* "$stage/SHA256SUMS" "$stage/RELEASE.json" "$stage/RELEASE.json.sig"; do
    install -m 0644 "$file" "$shelf.new/"
done
chown -R 65532:65532 "$shelf.new"
mv "$shelf" "$kept"
mv "$shelf.new" "$shelf"

if run "$image"; then
    echo "$previous" > "$home/.previous-image"
    exit 0
fi
echo "新版本没有起来，换回 $previous" >&2
exchange
run "$previous" || echo "换回也没有成功，请立即人工处理" >&2
exit 1
