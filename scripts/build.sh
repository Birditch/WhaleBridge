#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
export CGO_ENABLED=0
flags="-s -w"
if [ -n "${VERSION:-}" ]; then
    printf '%s\n' "$VERSION" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'
    flags="$flags -X main.version=$VERSION"
fi
build_one() {
    os=$1
    arch=$2
    file="dist/whalebridge-$os-$arch"
    if [ "$os" = windows ]; then file="$file.exe"; fi
    GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="$flags" -o "$file" .
    echo "built $os/$arch"
}
pids=""
for os in linux darwin windows; do
    for arch in arm64 amd64; do
        build_one "$os" "$arch" &
        pids="$pids $!"
    done
done
failed=0
for pid in $pids; do wait "$pid" || failed=1; done
[ "$failed" = 0 ]
cd dist
set -- whalebridge-darwin-amd64 whalebridge-darwin-arm64 \
    whalebridge-linux-amd64 whalebridge-linux-arm64 \
    whalebridge-windows-amd64.exe whalebridge-windows-arm64.exe
if command -v sha256sum >/dev/null; then
    sha256sum "$@" > SHA256SUMS
else
    shasum -a 256 "$@" > SHA256SUMS
fi
