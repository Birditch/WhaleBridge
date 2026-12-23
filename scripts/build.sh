#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p dist
export CGO_ENABLED=0
build_one() {
    os=$1
    arch=$2
    file="dist/whalebridge-$os-$arch"
    if [ "$os" = windows ]; then file="$file.exe"; fi
    GOOS="$os" GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$file" .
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
if command -v sha256sum >/dev/null; then
    sha256sum whalebridge-* > SHA256SUMS
else
    shasum -a 256 whalebridge-* > SHA256SUMS
fi
