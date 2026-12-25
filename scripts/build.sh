#!/bin/sh
# Cross-compile the six release targets, or only the os/arch pairs given as arguments.
#   VERSION=x.y.z[-rc.n]  override the version in the source    DIST=dir  write there instead of dist
#   REVISION=id    override the source revision shown by "whale version"
#   WHALE_WEB=build|skip|auto   the pages a hub serves, see below
set -eu
cd "$(dirname "$0")/.."
out=${DIST:-dist}
export CGO_ENABLED=0 LC_ALL=C

flags="-s -w"
# Where the version and the revision are declared.
where=whalebridge/internal/version
# The revision is shown by "whale version": which source a program was built from.
# REVISION names it when building from an exported tree that has no repository.
revision=${REVISION:-}
if [ -z "$revision" ] && revision=$(git rev-parse --short=12 HEAD 2>/dev/null); then
    [ -z "$(git status --porcelain --untracked-files=no 2>/dev/null)" ] || revision="$revision-dirty"
fi
case $revision in *[!0-9A-Za-z._-]*)
    echo "REVISION 只能包含字母、数字、点、下划线和连字符" >&2
    exit 2 ;;
esac
[ -z "$revision" ] || flags="$flags -X $where.Revision=$revision"
if [ -n "${VERSION:-}" ]; then
    case $VERSION in *[!0-9.rc-]*) valid=no ;; *) valid=yes ;; esac
    if [ "$valid" = no ] || ! echo "$VERSION" | grep -Eqx '(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}(-rc\.[1-9][0-9]*)?'; then
        echo "VERSION 必须是 主.次.修订 或 主.次.修订-rc.N" >&2
        exit 2
    fi
    flags="$flags -X $where.Current=$VERSION"
fi

[ $# -gt 0 ] || set -- darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64
for target in "$@"; do
    case $target in
        darwin/amd64 | darwin/arm64 | linux/amd64 | linux/arm64 | windows/amd64 | windows/arm64) ;;
        *) echo "不支持的目标 $target" >&2; exit 2 ;;
    esac
done

# The pages of a hub are a Next.js application in web/. It is built to plain files in
# internal/webui/dist, which the compiler puts into the program. A program compiled without
# them does everything except show pages, and says so where they would be.
#   build  build them now, and fail where that cannot be done. What a release uses.
#   skip   compile with whatever is there, built or not.
#   auto   build them when npm is there, otherwise go on as skip does. The default.
pages=internal/webui/dist/index.html
case ${WHALE_WEB:-auto} in
    build | auto)
        if command -v npm >/dev/null 2>&1; then
            # A lockfile install: the versions that were reviewed, and no others.
            npm --prefix web ci --no-audit --no-fund
            # next.config.ts says the same. Here it holds whatever that file comes to say.
            NEXT_TELEMETRY_DISABLED=1 npm --prefix web run build
        elif [ "${WHALE_WEB:-auto}" = build ]; then
            echo "构建网页需要 Node.js 22.18 或更新（npm）。只编译不带网页的程序：WHALE_WEB=skip" >&2
            exit 1
        fi ;;
    skip) ;;
    *) echo "WHALE_WEB 请填 build、skip 或 auto" >&2; exit 2 ;;
esac
if [ ! -f "$pages" ]; then
    echo "注意：这次编译没有带上门户的网页（$pages 不存在）。命令行、中继和 API 不受影响；" >&2
    echo "      要带上网页，请安装 Node.js 22.18 或更新后重新运行，或在 web/ 里运行 npm ci && npm run build。" >&2
fi

mkdir -p "$out"
# Replace old outputs only after every target has compiled.
stage=$(mktemp -d "$out/.build.XXXXXX")
# Compilers still running after an interrupt would write into the directory being removed.
trap 'wait; rm -rf "$stage"' EXIT
trap 'exit 130' INT TERM
build_one() {
    os=${1%/*}
    arch=${1#*/}
    file="$stage/whalebridge-$os-$arch"
    if [ "$os" = windows ]; then file="$file.exe"; fi
    GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="$flags" -o "$file" ./cmd/whale
    echo "built $os/$arch"
}
pids=""
for target in "$@"; do
    build_one "$target" &
    pids="$pids $!"
done
failed=0
for pid in $pids; do wait "$pid" || failed=1; done
if [ "$failed" != 0 ]; then
    echo "编译失败，$out 中的原有文件未改动" >&2
    exit 1
fi
(
    cd "$stage"
    if command -v sha256sum >/dev/null; then sha256sum -- *; else shasum -a 256 -- *; fi
) > "$out/SHA256SUMS.new"
mv -f "$stage"/whalebridge-* "$out/"
mv -f "$out/SHA256SUMS.new" "$out/SHA256SUMS"
