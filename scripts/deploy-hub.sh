#!/bin/sh
# Runs on the hub's own host, as described in docs/operations.md. Puts an uploaded
# build into service: the image the relay and hub run, and the programs the hub
# hands out. Waits until the container is healthy and goes back by itself when it
# is not.
#
#   deploy-hub.sh <directory>   the output of scripts/build.sh and scripts/sign-release.go, or
#                               the assets of a release: the six programs, SHA256SUMS,
#                               RELEASE.json and RELEASE.json.sig, and SHA256SUMS.sig when
#                               it is there. Anything else in it is left alone.
#   deploy-hub.sh --rollback    back to the image and programs from before the last deployment
#
#   WB_HOME   the deployment directory, /opt/whalebridge unless set. It holds compose.yaml,
#             .env (WB_RELAY_DIR; WB_IMAGE is written here), build/ (Dockerfile, .dockerignore,
#             deploy/volume) and relay/ (the configuration directory, owned by 65532).
#             When $WB_HOME/allowed_signers is present, SHA256SUMS.sig is verified against it.
set -eu
home=${WB_HOME:-/opt/whalebridge}
env=$home/.env
shelf=$home/relay/downloads
kept=$home/relay/downloads.previous
name=whalebridge-relay
# What the hub hands out, and all it hands out.
programs="whalebridge-darwin-amd64 whalebridge-darwin-arm64 whalebridge-linux-amd64 whalebridge-linux-arm64 whalebridge-windows-amd64.exe whalebridge-windows-arm64.exe"

if [ ! -f "$env" ] || [ ! -f "$home/compose.yaml" ] || [ ! -d "$home/relay" ]; then
    echo "$home 还不是一个部署目录（缺少 .env、compose.yaml 或 relay/）。首次部署请先按 docs/operations.md 准备" >&2
    exit 1
fi

valid_image() {
    case $1 in
        "" | *[!0-9A-Za-z._:/@-]*) return 1 ;;
    esac
    return 0
}

current() { sed -n 's/^WB_IMAGE=//p' "$env"; }

set_image() {
    valid_image "$1" || { echo "镜像名称不合法：$1" >&2; return 1; }
    tmp=$(mktemp "$home/.env.XXXXXX")
    if ! awk -v img="$1" '
        BEGIN { done = 0 }
        /^WB_IMAGE=/ { print "WB_IMAGE=" img; done = 1; next }
        { print }
        END { if (!done) print "WB_IMAGE=" img }
    ' "$env" > "$tmp"; then
        rm -f "$tmp"
        return 1
    fi
    chmod 600 "$tmp"
    mv -f "$tmp" "$env"
}

# run <image>: point the deployment at an image and wait for it to answer.
run() {
    set_image "$1" || return 1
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
    echo "容器没有恢复正常，状态是 ${state}。最近的日志：" >&2
    docker logs --tail 40 "$name" >&2 || true
    return 1
}

# exchange: swap the programs on offer with the set kept from before.
exchange() {
    [ -d "$kept" ] && [ -d "$shelf" ] || return 0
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
    valid_image "$previous" || { echo "记录的上一个镜像名称不合法：$previous" >&2; return 1; }
    now=$(current)
    if ! run "$previous"; then
        if [ -n "$now" ] && valid_image "$now"; then
            set_image "$now" || true
        fi
        return 1
    fi
    exchange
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
for file in $programs SHA256SUMS; do
    [ -f "$stage/$file" ] || { echo "$stage 里缺少 $file" >&2; exit 1; }
done
# When the host keeps allowed_signers, verify the release signature before trusting a single byte.
if [ -f "$home/allowed_signers" ]; then
    [ -f "$stage/SHA256SUMS.sig" ] || { echo "$stage 里缺少 SHA256SUMS.sig，已配置 $home/allowed_signers 时必须验证签名" >&2; exit 1; }
    command -v ssh-keygen >/dev/null 2>&1 || { echo "已配置 $home/allowed_signers 但系统缺少 ssh-keygen，无法验证签名" >&2; exit 1; }
    ssh-keygen -Y verify -f "$home/allowed_signers" -I whalebridge-release -n whalebridge-release \
        -s "$stage/SHA256SUMS.sig" < "$stage/SHA256SUMS" >/dev/null 2>&1 || {
        echo "SHA256SUMS.sig 签名校验失败，拒绝部署" >&2
        exit 1
    }
fi
# Every file the list names and that is here has to match it. A directory of
# release assets may lack the archives nothing here needs.
(cd "$stage" && sha256sum -c --ignore-missing SHA256SUMS >/dev/null) || { echo "$stage 里的文件和 SHA256SUMS 不一致" >&2; exit 1; }
# scripts/build.sh lists the bare names, a release lists them as ./name.
listed=$(sed -E 's|^[0-9a-f]{64} [ *](\./)?||' "$stage/SHA256SUMS")
for file in $programs; do
    echo "$listed" | grep -q -x -F "$file" || { echo "SHA256SUMS 里没有 $file" >&2; exit 1; }
done
# When RELEASE.json lists per-file hashes, confirm every program matches the manifest too.
if grep -q '"files"' "$stage/RELEASE.json"; then
    for file in $programs; do
        want=$(awk -v f="\"$file\"" '
            index($0, f) { found = 1; next }
            found && /"sha256"/ {
                sub(/.*"sha256"[[:space:]]*:[[:space:]]*"/, "")
                sub(/".*/, "")
                print
                exit
            }
            found && /\}/ { found = 0 }
        ' "$stage/RELEASE.json")
        got=$(sha256sum "$stage/$file" | cut -d' ' -f1)
        if [ -z "$want" ] || [ "$want" != "$got" ]; then
            echo "RELEASE.json 里 $file 的校验和与实际文件不一致" >&2
            exit 1
        fi
    done
fi

case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) echo "不支持的架构 $(uname -m)" >&2; exit 1 ;;
esac
program=$stage/whalebridge-linux-$arch
chmod 0755 "$program"
# "WhaleBridge 0.5.0 (e65beca6e9a4) linux amd64 go1.27.5": the second and third words are read
said=$("$program" version)
version=$(echo "$said" | cut -d' ' -f2)
revision=$(echo "$said" | cut -d' ' -f3 | tr -d '()')
case "$version$revision" in *[!0-9A-Za-z._-]* | "")
    echo "无法识别构建的版本：$said" >&2
    exit 1 ;;
esac
grep -q "\"version\": \"$version\"" "$stage/RELEASE.json" || { echo "签名清单不是 $version 的" >&2; exit 1; }
# A hub without its pages still passes its health check, and shows people nothing. The build
# of the pages names a directory after the version of the source, and a program that was
# compiled with them keeps that name.
pages=dist/_next/static/whalebridge-${version%%-*}/_buildManifest.js
if ! LC_ALL=C grep -a -q -F "$pages" "$program"; then
    echo "这个程序里没有 ${version%%-*} 的网页，换上去以后门户的页面都打不开。请用发布页上的程序，或者用 WHALE_WEB=build ./scripts/build.sh 重新构建" >&2
    exit 1
fi
image=whalebridge:$version-$revision

mkdir -p "$home/build/dist"
install -m 0755 "$program" "$home/build/dist/whalebridge-linux-$arch"
docker build -q --build-arg VERSION="$version" --build-arg REVISION="$revision" -t "$image" "$home/build" >/dev/null
echo "已构建镜像 $image"

previous=$(current)
# Prepare the new download set off to the side, and only swap it in once the new
# container passes its health check so clients never fetch an unverified release.
rm -rf "$shelf.new"
mkdir -m 0755 "$shelf.new"
for file in $programs SHA256SUMS RELEASE.json RELEASE.json.sig; do
    install -m 0644 "$stage/$file" "$shelf.new/"
done
# The signature of SHA256SUMS is for whoever checks a download by hand. A set
# of files made without one is complete all the same.
if [ -f "$stage/SHA256SUMS.sig" ]; then
    install -m 0644 "$stage/SHA256SUMS.sig" "$shelf.new/"
fi
chown -R 65532:65532 "$shelf.new"

if run "$image"; then
    rm -rf "$kept"
    if [ -d "$shelf" ]; then
        mv "$shelf" "$kept"
    fi
    mv "$shelf.new" "$shelf"
    if [ -n "$previous" ]; then
        echo "$previous" > "$home/.previous-image"
    fi
    exit 0
fi
rm -rf "$shelf.new"
if [ -z "$previous" ]; then
    echo "新版本没有起来。这是第一次部署，没有可以换回的版本，请按上面的日志处理" >&2
    exit 1
fi
echo "新版本没有起来，换回 $previous" >&2
if ! run "$previous"; then
    echo "换回也没有成功，门户现在没有在运行，请立即人工处理。" >&2
    # A version does not start on a database that a later one has converted. This script
    # leaves the database alone: what was done to it since is lost by going back.
    if docker logs --tail 80 "$name" 2>&1 | grep -q -F "门户数据库来自更新的版本"; then
        cat >&2 <<EOF
原因：新版本在出问题之前已经把数据库转成了新的格式，上一个版本不认识它。
上一个版本的镜像和下载文件已经换回到位（${previous}），只差数据库。两条路：
  向前修：按更上面的日志查明新版本为什么没有起来，修好之后重新运行本脚本部署它。
  退回去：先备份数据库，再按 docs/operations.md 的回滚一节把 wb_meta 里的 schema 改回去，然后运行
            docker compose --project-directory $home up -d
          新版本期间的改动会丢失，那一节列出了是哪些。
不要运行 deploy-hub.sh --rollback：这次部署没有成功，没有记下可以回到的版本。
EOF
    fi
fi
exit 1
