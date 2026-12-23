#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
tag=${1:?provide vMAJOR.MINOR.PATCH}
[[ $tag =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || { echo "Invalid version tag" >&2; exit 2; }
export VERSION=${tag#v}
mkdir .release
./scripts/build.sh
if command -v sha256sum >/dev/null; then hash=(sha256sum); else hash=(shasum -a 256); fi
(cd dist && "${hash[@]}" -c SHA256SUMS)
cp SETUP.md .release/
# Whitelist artifacts. Never package the working directory, deployment keys or local backup.
while read -r _ file; do cp "dist/$file" .release/; done < dist/SHA256SUMS
python3 scripts/package.py "$tag"
for arch in amd64 arm64; do
    image="whalebridge:$VERSION-$arch"
    docker build --platform "linux/$arch" --tag "$image" .
    docker image inspect --format '{{.Architecture}} {{.Config.User}}' "$image" | grep -Fx "$arch 65532:65532"
    docker save "$image" | gzip -n > ".release/whalebridge-docker-linux-$arch.tar.gz"
done
cd .release
"${hash[@]}" ./* > SHA256SUMS
"${hash[@]}" -c SHA256SUMS
