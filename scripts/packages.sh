#!/usr/bin/env bash
# Build the deb and rpm packages, for amd64 and arm64, from the programs in dist.
#   scripts/packages.sh <version> <output directory>
#   DIST=dir            take the programs from there instead of dist
#   SOURCE_DATE_EPOCH   the time recorded in the packages, default the last commit
# The same programs and time give the same bytes. The packages are not signed;
# scripts/repo.sh signs what it puts into a repository.
set -euo pipefail
version=${1:?用法 scripts/packages.sh 版本 输出目录}
out=${2:?用法 scripts/packages.sh 版本 输出目录}
# The Go checksum database pins the content of this version.
NFPM=v2.49.2

if ! [[ $version =~ ^(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}(-rc\.[1-9][0-9]*)?$ ]]; then
    echo "版本必须是 主.次.修订 或 主.次.修订-rc.N，收到 $version" >&2
    exit 2
fi
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")/.."
dist=${DIST:-dist}
SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}
export SOURCE_DATE_EPOCH

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
trap 'exit 130' INT TERM
GOBIN=$stage/bin go install "github.com/goreleaser/nfpm/v2/cmd/nfpm@$NFPM"

for arch in amd64 arm64; do
    program=$dist/whalebridge-linux-$arch
    [ -f "$program" ] || { echo "缺少 ${program}，请先运行 scripts/build.sh" >&2; exit 1; }
    case $arch in amd64) rpmarch=x86_64 ;; arm64) rpmarch=aarch64 ;; esac
    for format in deb rpm; do
        root=$stage/$format-$arch
        mkdir "$root"
        install -m 755 "$program" "$root/whale"
        echo "$format" > "$root/managed"
        # The file names keep the version as it is in the tag: "~", which the version inside the
        # package has for a pre-release, would be changed by GitHub in the name of an asset.
        case $format in
            deb) file=whalebridge_${version}_$arch.deb ;;
            rpm) file=whalebridge-$version-1.$rpmarch.rpm ;;
        esac
        PKG_VERSION=$version PKG_ARCH=$arch PKG_STAGE=$root \
            "$stage/bin/nfpm" package -f packaging/nfpm.yaml -p "$format" -t "$out/$file" >/dev/null
        echo "$file"
    done
done
