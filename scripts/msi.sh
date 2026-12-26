#!/usr/bin/env bash
# Build the Windows Installer packages, for x64 and arm64, from the programs in dist.
#   scripts/msi.sh <version> <output directory>
#   DIST=dir            take the programs from there instead of dist
# wixl and msibuild (msitools) do the work. Without them it runs in a container built from
# packaging/tools.Dockerfile. The packages are not signed with a code signing certificate.
#
# wixl cannot say everything Windows Installer can. What is missing is written into the finished
# database with msibuild:
#   - the PATH entry is taken out again on removal: wixl leaves the "-" out of the name
#   - after an upgrade the service, if there is one, is started again
#   - arm64: wixl knows no such architecture. The package is made as a 64-bit one, and the
#     platform is then named in the summary, which is the only place that holds it
set -euo pipefail
version=${1:?用法 scripts/msi.sh 版本 输出目录}
out=${2:?用法 scripts/msi.sh 版本 输出目录}
if ! [[ $version =~ ^(0|[1-9][0-9]*)(\.(0|[1-9][0-9]*)){2}(-rc\.[1-9][0-9]*)?$ ]]; then
    echo "版本必须是 主.次.修订 或 主.次.修订-rc.N，收到 $version" >&2
    exit 2
fi
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$(dirname "$0")/.."
dist=${DIST:-dist}

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM
cp packaging/windows/whalebridge.wxs "$work/"
echo msi > "$work/managed"
for arch in amd64 arm64; do
    program=$dist/whalebridge-windows-$arch.exe
    [ -f "$program" ] || { echo "缺少 ${program}，请先运行 scripts/build.sh" >&2; exit 1; }
    mkdir "$work/$arch"
    cp "$program" "$work/$arch/whale.exe"
done
# Keep the MSI product code stable for each version and architecture.
cat > "$work/build.sh" <<END
version=${version%%-*}
code_x64=$(python3 scripts/channels.py product-code "$version" x64)
code_arm64=$(python3 scripts/channels.py product-code "$version" arm64)
END
cat >> "$work/build.sh" <<'END'
set -euo pipefail
for arch in x64 arm64; do
    from=$arch platform=x64
    if [ $arch = x64 ]; then from=amd64; else platform=Arm64; fi
    code=code_$arch
    file=$arch.msi
    wixl -a x64 -o $file -D Version="$version" -D ProductCode="${!code}" \
        -D Source=$from/whale.exe -D Managed=managed whalebridge.wxs
    # 3170: run a program with a directory as its working directory (34), whatever it returns (64),
    # when the changes are made (1024), as the system (2048).
    msibuild $file \
        -q "UPDATE \`Environment\` SET \`Name\` = '=-*PATH'" \
        -q "INSERT INTO \`CustomAction\` (\`Action\`, \`Type\`, \`Source\`, \`Target\`) VALUES ('StartService', 3170, 'INSTALLDIR', '\"[System64Folder]sc.exe\" start WhaleBridge')" \
        -q "INSERT INTO \`InstallExecuteSequence\` (\`Action\`, \`Condition\`, \`Sequence\`) VALUES ('StartService', 'OLDERFOUND', 5950)"
    # A new package code for every build, as Windows Installer requires.
    msibuild $file -s WhaleBridge Birditch "$platform;1033" "{$(tr a-f A-F < /proc/sys/kernel/random/uuid)}"

    # What was asked for is what the finished file holds.
    msiinfo suminfo $file | grep -qx "Template: $platform;1033"
    msiinfo export $file Environment | grep -qF '=-*PATH'
    msiinfo export $file InstallExecuteSequence | grep -q '^StartService.OLDERFOUND.5950'
    msiinfo export $file Property | tr -d '\r' | grep -qx "ProductCode.{${!code}}"
    mkdir check-$arch
    msiextract -C check-$arch $file > /dev/null
    extracted=$(find check-$arch -name whale.exe)
    [ -n "$extracted" ] && [ "$(printf '%s\n' "$extracted" | wc -l)" -eq 1 ]
    cmp -s "$extracted" "$from/whale.exe"
    [ "$(find check-$arch -type f | wc -l)" = 2 ]
done
END

if command -v wixl >/dev/null && command -v msibuild >/dev/null && [ -r /proc/sys/kernel/random/uuid ]; then
    (cd "$work" && bash build.sh)
else
    command -v docker >/dev/null || { echo "缺少 wixl 或 msibuild（msitools），也没有 Docker 可以代替" >&2; exit 1; }
    echo "本机缺少 msitools，在容器里生成" >&2
    docker build -q -t wbpkg-tools - < packaging/tools.Dockerfile >/dev/null
    tar -C "$work" -cf - . | docker run --rm -i --network none wbpkg-tools bash -euc '
        mkdir /w; cd /w; tar --no-same-owner -xf - 2>/dev/null; bash build.sh >&2; tar -cf - x64.msi arm64.msi' |
        tar -C "$work" -xf -
fi
for arch in x64 arm64; do
    install -m 644 "$work/$arch.msi" "$out/whalebridge-$version-$arch.msi"
    echo "whalebridge-$version-$arch.msi"
done
