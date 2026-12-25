#!/usr/bin/env bash
# Assemble and verify every release asset in .release/. This script never publishes.
# Usage: scripts/release.sh vMAJOR.MINOR.PATCH[-rc.N] [--allow-dirty]
set -euo pipefail
cd "$(dirname "$0")/.."
# The Go checksum database pins the content of this version.
CYCLONEDX=v1.12.0
tag=${1:?用法 scripts/release.sh v主.次.修订[-rc.N] [--allow-dirty]}
python3 scripts/package.py audit "$@"
docker buildx version >/dev/null || { echo "需要 Docker 和 buildx 插件。" >&2; exit 1; }
if ! mkdir .release; then
    echo ".release 已存在。请确认内容后自行移走，脚本不会覆盖旧产物。" >&2
    exit 1
fi
tmp=$(mktemp -d)
finish() {
    local status=$?
    rm -rf "$tmp"
    # Remove only what this run has created, so that a failed run can simply be repeated.
    if [ "$status" != 0 ]; then rm -rf .release; fi
}
trap finish EXIT
trap 'exit 130' INT TERM

version=${tag#v}
SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}
export SOURCE_DATE_EPOCH
# A released program always carries the pages, built here from web/ and nowhere else.
WHALE_WEB=build VERSION=$version ./scripts/build.sh
reported=$("dist/whalebridge-$(go env GOHOSTOS)-$(go env GOHOSTARCH)" version)
if [[ $reported != "WhaleBridge $version "* ]]; then
    echo "程序报告的版本不是 ${version}：$reported" >&2
    exit 1
fi

python3 scripts/package.py bundle "$@"
cp SETUP.md .release/
# Copy by name. dist may also hold archives and logs from earlier work.
while read -r _ file; do cp "dist/$file" .release/; done < dist/SHA256SUMS
# What a running program reads to learn of a newer version. It is signed where the key is:
# by the publish job for a release, by the maintainer for the downloads of a hub.
go run scripts/sign-release.go -unsigned -dir .release -version "$version"
python3 scripts/package.py formula "$tag" > "$tmp/whalebridge.rb"
mv "$tmp/whalebridge.rb" .release/

./scripts/packages.sh "$version" .release
./scripts/msi.sh "$version" .release

# What the programs are built from: the Go modules, and the npm packages of the pages that are
# compiled into them. The first generator reads the modules, the second the lockfile of web/,
# which is what build.sh installed from. The version is added when the two are put together:
# a generator would take it from the tags of the repository, which a checkout need not have.
GOBIN=$tmp/bin go install "github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@$CYCLONEDX"
"$tmp/bin/cyclonedx-gomod" mod -type application -json -licenses -std -short-purls -noserial -notimestamp \
    -output "$tmp/modules.json" .
npm --prefix web sbom --sbom-format cyclonedx --package-lock-only --omit dev --omit optional > "$tmp/packages.json"
python3 scripts/package.py materials "$tmp/modules.json" "$tmp/packages.json" "$version" > "$tmp/materials.json"
mv "$tmp/materials.json" ".release/whalebridge-$version.cdx.json"

# 64 is the full length of a SHA-256 commit name, shorter ones are left as they are.
revision=$(git describe --always --dirty --abbrev=64 --exclude='*')
for arch in amd64 arm64; do
    # Export straight to a file: no local image or tag is created or replaced. Fixed times,
    # uncompressed layers and no provenance record make the archive reproducible.
    docker buildx build --platform "linux/$arch" --provenance=false --sbom=false \
        --build-arg VERSION="$version" \
        --build-arg REVISION="$revision" \
        --build-arg SOURCE_DATE_EPOCH="$SOURCE_DATE_EPOCH" \
        --output "type=docker,name=whalebridge:$version-$arch,dest=$tmp/$arch.tar,rewrite-timestamp=true,compression=uncompressed" .
    gzip -9n < "$tmp/$arch.tar" > ".release/whalebridge-docker-linux-$arch.tar.gz"
done

if command -v sha256sum >/dev/null; then hash=(sha256sum); else hash=(shasum -a 256); fi
(cd .release && export LC_ALL=C && "${hash[@]}" ./* > "$tmp/SHA256SUMS")
mv "$tmp/SHA256SUMS" .release/
python3 scripts/package.py verify "$tag"
