#!/usr/bin/env bash
# Turn a directory of deb and rpm packages into one static, signed APT and YUM/DNF repository.
#   scripts/repo.sh <directory with packages> <output directory>
#
#   REPO_BASE_URL          where the output will be served, without a slash at the end
#   REPO_GPG_KEY           the private key, armored, or
#   REPO_GPG_KEY_FILE      a file holding it. Exactly one key.
#   REPO_GPG_PASSPHRASE    its passphrase, when it has one
#   SOURCE_DATE_EPOCH      the time recorded in the metadata, default now
#
# The output holds
#   whalebridge.asc                    the public key, for /etc/apt/keyrings/whalebridge.asc or
#                                      /etc/pki/rpm-gpg/RPM-GPG-KEY-whalebridge
#   whalebridge.list, whalebridge.repo what a computer needs to use the repository
#   apt/   dists/stable/{InRelease,Release,Release.gpg,main/binary-*}, pool/
#   rpm/   {x86_64,aarch64}/repodata/{repomd.xml,repomd.xml.asc,…}, the packages
# It contains exactly the packages it was given. The rpm files are signed copies, because gpgcheck=1
# looks at the package itself; their digests therefore differ from those of the release assets.
#
# Nothing is uploaded. The key is imported into a temporary directory and never written to the output.
# Without the necessary programs it runs in a container built from packaging/tools.Dockerfile.
set -euo pipefail
in=${1:?用法 scripts/repo.sh 软件包目录 输出目录}
out=${2:?用法 scripts/repo.sh 软件包目录 输出目录}
base=${REPO_BASE_URL:-https://REPO_HOST_PLACEHOLDER/whalebridge}
export SOURCE_DATE_EPOCH="${SOURCE_DATE_EPOCH:-$(date +%s)}" LC_ALL=C
self=$(cd "$(dirname "$0")" && pwd)/$(basename "$0")

if ! [[ $base =~ ^https?://[A-Za-z0-9._:/-]+[A-Za-z0-9]$ ]]; then
    echo "REPO_BASE_URL 不是有效的网址，末尾不要带斜杠：$base" >&2
    exit 2
fi
shopt -s nullglob
debs=("$in"/*.deb)
rpms=("$in"/*.rpm)
if [ ${#debs[@]} = 0 ] || [ ${#rpms[@]} = 0 ]; then
    echo "$in 里需要同时有 deb 和 rpm 包" >&2
    exit 1
fi
for file in "${debs[@]}" "${rpms[@]}"; do
    case ${file##*/} in *-rc.*) echo "${file##*/} 是预发布版本，不放进稳定仓库" >&2; exit 1 ;; esac
done
if [ -e "$out" ] && [ -n "$(ls -A "$out")" ]; then
    echo "$out 不是空目录，不覆盖已有的内容" >&2
    exit 1
fi

umask 077
work=$(mktemp -d)
finish() {
    if command -v gpgconf >/dev/null; then GNUPGHOME=$work/gnupg gpgconf --kill all 2>/dev/null || true; fi
    rm -rf "$work"
}
trap finish EXIT
trap 'exit 130' INT TERM
if [ -n "${REPO_GPG_KEY:-}" ]; then
    printf '%s\n' "$REPO_GPG_KEY" > "$work/key"
elif [ -n "${REPO_GPG_KEY_FILE:-}" ]; then
    cat "$REPO_GPG_KEY_FILE" > "$work/key"
else
    echo "需要用 REPO_GPG_KEY 或 REPO_GPG_KEY_FILE 提供仓库签名用的 GPG 私钥" >&2
    exit 1
fi
printf '%s' "${REPO_GPG_PASSPHRASE:-}" > "$work/passphrase"
unset REPO_GPG_KEY REPO_GPG_PASSPHRASE

missing=
for tool in apt-ftparchive createrepo_c gpg gzip rpmsign; do command -v $tool >/dev/null || missing="$missing $tool"; done
if [ -n "$missing" ]; then
    command -v docker >/dev/null || { echo "缺少${missing}，也没有 Docker 可以代替" >&2; exit 1; }
    echo "本机缺少${missing}，在容器里生成" >&2
    docker build -q -t wbpkg-tools - < "$(dirname "$self")/../packaging/tools.Dockerfile" >/dev/null
    # Everything goes through the pipes: no directory is shared, and the key is neither on the
    # command line nor in the environment of the container.
    mkdir "$work/in"
    cp "${debs[@]}" "${rpms[@]}" "$work/in/"
    cp "$self" "$work/repo.sh"
    umask 022
    mkdir -p "$out"
    tar -C "$work" -cf - in key passphrase repo.sh |
        docker run --rm -i --network none -e SOURCE_DATE_EPOCH -e REPO_BASE_URL="$base" wbpkg-tools bash -euc '
            umask 077; mkdir /w; cd /w; tar --no-same-owner -xf - 2>/dev/null; export GPG_TTY=
            REPO_GPG_PASSPHRASE=$(cat passphrase) REPO_GPG_KEY_FILE=key bash repo.sh in out >&2
            tar -C out -cf - .' |
        tar -C "$out" -xpf -
    exit 0
fi

export GNUPGHOME=$work/gnupg
mkdir "$GNUPGHOME"
gpg --batch --quiet --pinentry-mode loopback --passphrase-file "$work/passphrase" --import "$work/key"
key=$(gpg --batch --list-secret-keys --with-colons | awk -F: '$1 == "sec" { n = 1 } $1 == "fpr" && n { print $10; n = 0 }')
if ! [[ $key =~ ^[0-9A-F]{40,64}$ ]]; then
    echo "私钥文件里必须恰好有一把私钥" >&2
    exit 1
fi
unlock=(--pinentry-mode loopback --passphrase-file "$work/passphrase")
sign() { gpg --batch --yes --quiet "${unlock[@]}" --digest-algo SHA256 -u "$key" "$@"; }

umask 022
mkdir -p "$out/apt/pool" "$out/rpm"
out=$(cd "$out" && pwd)
gpg --batch --armor --export "$key" > "$out/whalebridge.asc"

install -m 644 "${debs[@]}" "$out/apt/pool/"
(
    cd "$out/apt"
    for arch in amd64 arm64; do
        dir=dists/stable/main/binary-$arch
        mkdir -p "$dir"
        apt-ftparchive --arch "$arch" packages pool > "$dir/Packages"
        [ -s "$dir/Packages" ] || { echo "没有 $arch 的 deb 包" >&2; exit 1; }
        gzip -9nk "$dir/Packages"
    done
    about=APT::FTPArchive::Release
    apt-ftparchive -o $about::Origin=WhaleBridge -o $about::Label=WhaleBridge -o $about::Suite=stable \
        -o $about::Codename=stable -o $about::Architectures="amd64 arm64" -o $about::Components=main \
        release dists/stable > "$work/Release"
    install -m 644 "$work/Release" dists/stable/Release
    sign --armor --detach-sign -o dists/stable/Release.gpg dists/stable/Release
    sign --clearsign -o dists/stable/InRelease dists/stable/Release
)
for arch in x86_64 aarch64; do
    dir=$out/rpm/$arch
    mkdir "$dir"
    found=("$in"/*."$arch".rpm)
    [ ${#found[@]} != 0 ] || { echo "没有 $arch 的 rpm 包" >&2; exit 1; }
    install -m 644 "${found[@]}" "$dir/"
    rpmsign --define "_gpg_name $key" --define "_gpg_digest_algo sha256" \
        --define "_gpg_sign_cmd_extra_args ${unlock[*]}" --addsign "$dir"/*.rpm > /dev/null
    chmod 644 "$dir"/*.rpm
    # gzip rather than zstd, which older systems cannot read.
    createrepo_c --quiet --general-compress-type=gz --revision "$SOURCE_DATE_EPOCH" --set-timestamp-to-revision "$dir"
    sign --armor --detach-sign -o "$dir/repodata/repomd.xml.asc" "$dir/repodata/repomd.xml"
done

echo "deb [signed-by=/etc/apt/keyrings/whalebridge.asc] $base/apt stable main" > "$out/whalebridge.list"
# The key is a file that was put on the computer once, as with apt. Were it an address in the
# repository, "dnf -y" would accept whatever key the server offers along with its packages.
cat > "$out/whalebridge.repo" <<END
[whalebridge]
name=WhaleBridge
baseurl=$base/rpm/\$basearch
enabled=1
gpgcheck=1
repo_gpgcheck=1
gpgkey=file:///etc/pki/rpm-gpg/RPM-GPG-KEY-whalebridge
END
echo "仓库已生成在 ${out}，签名密钥 ${key}，对应网址 $base"
