#!/bin/sh
# 鲸桥 WhaleBridge 安装脚本：把 whale 命令装到你的用户目录，不需要管理员权限。
#
# 从 GitHub 安装最新的稳定版本：
#   curl -fsSL https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh | sh
#   curl -fsSL …/install.sh | sh -s -- --version v0.4.0      指定版本
#   curl -fsSL …/install.sh | sh -s -- up                    安装后接着登录并启动
#
# 从一个门户安装它提供的版本：
#   curl -fsSL {{HUB}}/install.sh | sh            只安装
#   curl -fsSL {{HUB}}/install.sh | sh -s -- up   安装后接着登录并启动
#
# up（或 login）后面还可以跟它自己的选项，原样传过去，例如：
#   curl -fsSL {{HUB}}/install.sh | sh -s -- up --name 书房的电脑
#
# 可选环境变量：
#   WHALE_BIN=目录      安装到这个目录，默认 ~/.local/bin
#   WHALE_NO_PATH=1     不改动 shell 配置文件
# 只在从 GitHub 安装时有效：
#   WHALE_VERSION=v0.4.0    指定版本，与 --version 相同
#   WHALE_RELEASES=https://…  从发布页的镜像下载，签名照样核对
#
# What each check proves, and what it does not:
#
#   HTTPS       The bytes came from the server that was asked. Says nothing about
#               whether that server was handed the right files.
#   SHA-256     The program arrived whole. SHA256SUMS comes from the same place as
#               the program, so whoever can replace one can replace both: this is
#               a check of the transfer and not of who made the file.
#   Signature   SHA256SUMS was signed with the project's release key, which is not
#               kept where the downloads are. This does catch files replaced on
#               the release page or on a mirror. The public key is written in this
#               script, so it is worth as much as the script is: both come from
#               the main branch, and whoever can change that can change the key.
#               To be independent of it, compare the key with one obtained some
#               other way (packaging/allowed_signers of a tagged source tree, or
#               the keys inside a program that is already installed).
#   Version     The program says it is the version that was asked for. Together
#               with the signature this catches an old, genuinely signed release
#               being passed off as a new one.
#
# The signature is checked with "ssh-keygen -Y verify". Where that is missing the
# script says so and goes on with SHA-256 alone. A signature that is there and
# wrong, or missing from a version that has to have one, stops the installation.
# A hub serves this script without the signature check: what it installs is
# whatever the hub offers.
#
# Nothing here changes Gatekeeper, SELinux, a firewall or any other protection.
set -eu

hub='{{HUB}}'

releases='https://github.com/Birditch/WhaleBridge/releases'
raw='https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.sh'
# The release key, as in packaging/allowed_signers. scripts/package.py audit
# compares it with the one the program itself was built with.
signers='whalebridge-release namespaces="whalebridge-release" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFtKTZ6+7f3Tzv2TEbaQZ/a3rzz5sEzNe2ZdOd7u7841'
# The first version whose SHA256SUMS is signed, which is also the first with the
# commands of 0.4. It is a candidate: those come out of the same pipeline, and
# are held to their signature like the version they lead up to.
signed_since=0.4.0-rc.1

say() { printf '%s\n' "$*"; }
die() {
    printf '安装没有完成：%s\n' "$*" >&2
    exit 1
}

# older A B: whether version A comes before B. A pre-release comes before the
# version it leads up to.
older() {
    awk -v a="$1" -v b="$2" 'BEGIN {
        split(a, p, "-rc."); split(b, q, "-rc.")
        split(p[1], x, "."); split(q[1], y, ".")
        for (i = 1; i <= 3; i++) if (x[i] + 0 != y[i] + 0) exit !(x[i] + 0 < y[i] + 0)
        m = p[2] == "" ? 1e9 : p[2] + 0
        n = q[2] == "" ? 1e9 : q[2] + 0
        exit !(m < n)
    }'
}

# follow FILE: where a chain of symbolic links ends. readlink -f is not
# everywhere.
follow() {
    at=$1
    hops=0
    while [ -L "$at" ] && [ "$hops" -lt 20 ]; do
        next=$(readlink "$at")
        case $next in
            /*) at=$next ;;
            *) at=${at%/*}/$next ;;
        esac
        hops=$((hops + 1))
    done
    (cd "${at%/*}" 2>/dev/null && printf '%s/%s\n' "$(pwd -P)" "${at##*/}") || printf '%s\n' "$at"
}

# keeper FILE: the package manager command that updates this program, or
# nothing when no package manager owns it.
keeper() {
    case $1 in
        */Cellar/*)
            keg=${1#*/Cellar/}
            say "brew upgrade ${keg%%/*}"
            ;;
        /usr/bin/whale | /bin/whale)
            case $(cat /usr/lib/whalebridge/managed 2>/dev/null) in
                deb) say "sudo apt-get update && sudo apt-get install --only-upgrade whalebridge" ;;
                rpm) say "sudo dnf upgrade whalebridge" ;;
                ?*) say "系统的包管理器" ;;
            esac
            ;;
    esac
}

# platform: sets os, arch and file, or stops.
platform() {
    case $(uname -s) in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) die "这个脚本支持 macOS 和 Linux。$1" ;;
    esac
    case $(uname -m) in
        arm64 | aarch64) arch=arm64 ;;
        x86_64 | amd64) arch=amd64 ;;
        *) die "不支持的处理器架构 $(uname -m)" ;;
    esac
    # A shell translated by Rosetta reports x86_64 on Apple silicon.
    if [ "$os" = darwin ] && [ "$arch" = amd64 ] && [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
        arch=arm64
    fi
    file="whalebridge-$os-$arch"
}

tools() {
    command -v curl >/dev/null 2>&1 || die "需要 curl"
    if command -v shasum >/dev/null 2>&1; then
        sum() { shasum -a 256 "$1" | cut -d' ' -f1; }
    elif command -v sha256sum >/dev/null 2>&1; then
        sum() { sha256sum "$1" | cut -d' ' -f1; }
    else
        die "需要 shasum 或 sha256sum"
    fi
}

# intact FILE SUMS: the downloaded program has the digest listed for $file.
intact() {
    want=$(awk -v f="$file" '{ n = $2; sub(/^\*/, "", n); sub(/^\.\//, "", n); if (n == f) print $1 }' "$2")
    [ -n "$want" ] || die "校验文件里没有 $file"
    [ "$(sum "$1")" = "$want" ] || die "文件校验不一致，下载可能不完整，请重试"
}

# add_path DIR: puts the default directory on PATH with one marked block in
# the shell's own file, and says what was done. "whale uninstall" takes that
# block out again.
add_path() {
    rc=''
    shell=${SHELL:-}
    if [ -z "${WHALE_NO_PATH:-}" ] && [ "$1" = "$HOME/.local/bin" ]; then
        case ${shell##*/} in
            zsh) rc="${ZDOTDIR:-$HOME}/.zshrc" ;;
            bash)
                if [ "$os" = darwin ]; then
                    # Terminal starts bash as a login shell, which reads the
                    # first of these that exists and no other. A new
                    # .bash_profile would put an existing .profile out of use.
                    rc="$HOME/.bash_profile"
                    for known in .bash_profile .bash_login .profile; do
                        if [ -e "$HOME/$known" ]; then
                            rc="$HOME/$known"
                            break
                        fi
                    done
                else
                    rc="$HOME/.bashrc"
                fi
                ;;
        esac
    fi
    if [ -n "$rc" ] && ! grep -qF '# >>> whale (WhaleBridge) >>>' "$rc" 2>/dev/null; then
        # shellcheck disable=SC2016  # the file gets the variables, not their values
        printf '\n%s\n%s\n%s\n' '# >>> whale (WhaleBridge) >>>' 'export PATH="$HOME/.local/bin:$PATH"' '# <<< whale (WhaleBridge) <<<' >>"$rc" 2>/dev/null || rc=''
    fi
    say ""
    if [ -n "$rc" ]; then
        say "已把 $1 加入 PATH（写在 $rc 里，卸载时会去掉）。新开的终端里可以直接用 whale。"
    else
        say "$1 还不在 PATH 里。把下面这一行加进你的 shell 配置文件，再重新打开终端："
        say "  export PATH=\"$1:\$PATH\""
    fi
}

# from_hub: install what the hub that served this script offers.
from_hub() {
    dir=${WHALE_BIN:-"$HOME/.local/bin"}
    after=''
    if [ $# -gt 0 ]; then
        case $1 in
            up | login) after=$1 ;;
            *) die "不认识的参数 $1。安装后只能接着运行 up，例如：sh -s -- up" ;;
        esac
        shift
    fi
    # What is left of the arguments now belongs to "whale up".

    platform "Windows 请下载 $hub/dl/whalebridge-windows-amd64.exe"
    tools
    case $hub in
        https://*) only='=https' ;;
        *) only='=http,https' ;;
    esac
    fetch() {
        curl -fL --proto "$only" --proto-redir "$only" --retry 3 --retry-delay 2 --connect-timeout 15 \
            --speed-limit 1024 --speed-time 60 --max-time 1800 "$@"
    }

    mkdir -p "$dir" 2>/dev/null || die "不能创建目录 $dir"
    tmp=$(mktemp -d "$dir/.whale-install.XXXXXX" 2>/dev/null) || die "不能写入目录 $dir"
    kept=''
    # shellcheck disable=SC2329  # called by the trap
    hub_clean() {
        rm -rf "$tmp"
        if [ -n "$kept" ] && [ -e "$kept" ]; then rm -f "$kept"; fi
    }
    trap hub_clean EXIT
    trap 'exit 130' INT TERM

    say "正在下载 $file …"
    fetch -sS -o "$tmp/SHA256SUMS" "$hub/dl/SHA256SUMS" || die "没有下载到校验文件，请检查网络后重试"
    fetch -sS -o "$tmp/whale" "$hub/dl/$file" || die "下载中断，请检查网络后重试"
    intact "$tmp/whale" "$tmp/SHA256SUMS"
    chmod 755 "$tmp/whale"
    "$tmp/whale" version >/dev/null 2>&1 || die "下载的程序不能在这台电脑上运行"
    if [ -f "$dir/whale" ]; then
        kept=$(mktemp "$dir/.whale-old.XXXXXX" 2>/dev/null) || die "不能备份已有的程序，没有改动它"
        cp -p "$dir/whale" "$kept" || die "不能备份已有的程序，没有改动它"
    fi
    mv -f "$tmp/whale" "$dir/whale"
    if ! "$dir/whale" version >/dev/null 2>&1; then
        if [ -n "$kept" ] && [ -e "$kept" ]; then
            mv -f "$kept" "$dir/whale"
            die "新程序装好后不能运行，已经换回原来的版本"
        fi
        rm -f "$dir/whale"
        die "新程序装好后不能运行，已经删除"
    fi
    if [ -n "$kept" ] && [ -e "$kept" ]; then
        rm -f "$kept"
        kept=''
    fi

    say "已安装 $dir/whale"
    say "  $("$dir/whale" version)"

    # The hub this script came from is the one the program signs in to, unless
    # the person names one themselves.
    named=''
    for arg in "$@"; do
        case $arg in
            --hub | --hub=* | -hub | -hub=*) named=yes ;;
        esac
    done
    [ "$hub" != 'https://bridge.birditch.net' ] || named=yes

    case ":$PATH:" in
        *":$dir:"*) how=whale ;;
        *)
            add_path "$dir"
            how="$dir/whale"
            ;;
    esac
    say ""
    if [ -n "$after" ]; then
        rm -rf "$tmp"
        trap - EXIT
        if [ -n "$named" ]; then
            exec "$dir/whale" "$after" "$@"
        fi
        exec "$dir/whale" "$after" --hub "$hub" "$@"
    fi
    say "下一步，登录并启动："
    if [ "$hub" = 'https://bridge.birditch.net' ]; then
        say "  $how up"
    else
        say "  $how up --hub $hub"
    fi
}

# signature: checks $tmp/SHA256SUMS against the release key. Returns when it
# is right or could not be checked, having said which, and stops when it is
# wrong or missing.
signature() {
    if older "$version" "$signed_since"; then
        say "签名：没有核对。$tag 发布时还没有签名，只核对了 SHA-256。"
        return
    fi
    fetch -sS -o "$tmp/SHA256SUMS.sig" "$releases/download/$tag/SHA256SUMS.sig" ||
        die "没有下载到签名文件 SHA256SUMS.sig。$tag 应当有签名，没有就不安装。请检查网络后重试"
    if ! command -v ssh-keygen >/dev/null 2>&1; then
        say "签名：没有核对，因为这台电脑上没有 ssh-keygen。只核对了 SHA-256，它只能说明下载完整。"
        return
    fi
    # An old ssh-keygen names the option it does not know. Any other answer
    # counts as support, so that a surprise ends in a refusal below.
    case $(ssh-keygen -Y verify </dev/null 2>&1 || true) in
        *"option -- "*)
            say "签名：没有核对，因为这台电脑上的 ssh-keygen 太旧，不支持 -Y verify。只核对了 SHA-256，它只能说明下载完整。"
            return
            ;;
    esac
    printf '%s\n' "$signers" >"$tmp/allowed_signers"
    ssh-keygen -Y verify -f "$tmp/allowed_signers" -I whalebridge-release -n whalebridge-release \
        -s "$tmp/SHA256SUMS.sig" <"$tmp/SHA256SUMS" >"$tmp/verdict" 2>&1 ||
        die "发布签名无效，文件可能被替换过，没有安装。ssh-keygen 的回答：$(cat "$tmp/verdict")"
    say "签名：有效，SHA256SUMS 由鲸桥的发布密钥签署。"
}

# from_github: install a published release.
from_github() {
    tag=${WHALE_VERSION:-}
    after=''
    while [ $# -gt 0 ]; do
        case $1 in
            --version)
                [ $# -gt 1 ] || die "--version 后面要写版本，例如 --version v0.4.0"
                tag=$2
                shift 2
                ;;
            --version=*)
                tag=${1#*=}
                shift
                ;;
            up | login)
                after=$1
                shift
                break
                ;;
            *) die "不认识的参数 $1。可以用 --version v主.次.修订，或者安装后接着运行 up 或 login" ;;
        esac
    done
    # What is left of the arguments now belongs to "whale up" or "whale login".

    platform "Windows 请在 PowerShell 里运行：irm ${raw%.sh}.ps1 | iex。其他系统请从源码构建：https://github.com/Birditch/WhaleBridge"
    tools
    releases=${WHALE_RELEASES:-$releases}
    releases=${releases%/}
    case $releases in
        https://*) only='=https' ;;
        http://127.0.0.1:* | http://localhost:*) only='=http' ;; # this computer itself
        *) die "WHALE_RELEASES 必须是 https:// 地址" ;;
    esac
    fetch() {
        curl -fL --proto "$only" --proto-redir "$only" --retry 3 --retry-delay 2 --connect-timeout 15 \
            --speed-limit 1024 --speed-time 60 --max-time 1800 "$@"
    }

    # What is there already. The file is looked at, not run, until it is known
    # to be this program: other software has a command of this name too.
    found=''
    have=''
    on_path=$(command -v whale 2>/dev/null || true)
    for known in "$on_path" "$HOME/.local/bin/whale" /usr/bin/whale; do
        case $known in /*) ;; *) continue ;; esac
        [ -f "$known" ] || continue
        if grep -q WhaleBridge "$known" 2>/dev/null; then
            found=$(follow "$known")
            break
        fi
        say "注意：$known 是另一个同名的程序，不会动它。"
    done
    if [ -n "${WHALE_BIN:-}" ]; then
        dir=${WHALE_BIN%/}
        target=$dir/whale
        by=$(keeper "$(follow "$target")")
        [ -z "$by" ] || die "$target 由包管理器安装，不会覆盖它。请这样更新：$by"
        if [ -n "$found" ] && [ "$found" != "$(follow "$target")" ]; then
            say "注意：已经有一份装在 ${found}，装完以后运行的是 PATH 里靠前的那一份。"
        fi
    elif [ -n "$found" ]; then
        by=$(keeper "$found")
        [ -z "$by" ] || die "鲸桥已由包管理器安装在 ${found}，不会覆盖它。请这样更新：$by"
        target=$found
        dir=${target%/*}
        [ -w "$dir" ] || die "已经装在 ${target}，但你不能写这个目录。要更新它，请明确指定目录，需要时会用 sudo：curl -fsSL $raw | WHALE_BIN=$dir sh"
    else
        dir=$HOME/.local/bin
        target=$dir/whale
    fi
    [ ! -d "$target" ] || die "$target 是一个目录"
    if [ -f "$target" ]; then
        if grep -q WhaleBridge "$target" 2>/dev/null; then
            have=$("$target" version 2>/dev/null | awk '$1 == "WhaleBridge" { print $2; exit }' || true)
            say "已有的安装：${target}，版本 ${have:-不明}"
        else
            die "$target 是另一个同名的程序，不会覆盖它。请用 WHALE_BIN 指定别的目录"
        fi
    fi

    # sudo is used in one case: the person named a directory that needs it.
    as=''
    near=$dir
    while [ ! -d "$near" ]; do near=$(dirname "$near"); done
    if [ ! -w "$near" ]; then
        if [ -z "${WHALE_BIN:-}" ] || ! command -v sudo >/dev/null 2>&1; then die "不能写入目录 $dir"; fi
        as=sudo
        say "写入 $dir 需要管理员权限，接下来放置文件时会用 sudo。"
    fi

    tmp=$(mktemp -d 2>/dev/null) || die "不能创建临时目录"
    fresh=''
    kept=''
    # shellcheck disable=SC2329  # called by the trap
    clean() {
        rm -rf "$tmp"
        if [ -n "$fresh" ] && [ -e "$fresh" ]; then $as rm -f "$fresh"; fi
        if [ -n "$kept" ] && [ -e "$kept" ]; then $as rm -f "$kept"; fi
    }
    trap clean EXIT
    trap 'exit 130' INT TERM

    asked=$tag
    if [ -z "$tag" ]; then
        # The page of the latest release answers with a redirect that names it.
        # Pre-releases are never the latest. This needs no API and has no quota.
        at=$(fetch -sS -o /dev/null -w '%{url_effective}' "$releases/latest") || die "没有查到最新版本，请检查网络后重试"
        tag=${at##*/}
    fi
    tag=v${tag#v}
    version=${tag#v}
    printf '%s\n' "$version" | grep -Eqx '(0|[1-9][0-9]{0,5})(\.(0|[1-9][0-9]{0,5})){2}(-rc\.[1-9][0-9]{0,3})?' ||
        die "版本 $tag 不对，应当像 v0.4.0"
    if [ -z "$asked" ] && older "$version" "$signed_since"; then
        die "最新版本 $tag 早于首个签名版本 v${signed_since}，拒绝自动降级安装。如确需安装旧版本，请明确指定 --version $tag"
    fi

    skip=''
    if [ -z "$asked" ] && [ -n "$have" ]; then
        if [ "$have" = "$version" ]; then
            say "已经是最新的稳定版本 ${version}，没有重新下载。"
            skip=yes
        elif older "$version" "$have"; then
            say "已安装的 $have 比最新的稳定版本 $version 还新，没有改动。确实要换成旧版本，请加 --version ${tag}。"
            skip=yes
        fi
    fi
    if [ -z "$skip" ]; then
        say "正在下载鲸桥 ${version}（${file}）…"
        fetch -sS -o "$tmp/SHA256SUMS" "$releases/download/$tag/SHA256SUMS" || die "没有下载到 $tag 的校验文件。请确认有这个版本，并检查网络后重试"
        signature
        fetch -sS -o "$tmp/whale" "$releases/download/$tag/$file" || die "下载中断，请检查网络后重试"
        intact "$tmp/whale" "$tmp/SHA256SUMS"
        say "SHA-256：一致。"

        # Written beside the old program and tried there, then renamed over it:
        # at every moment there is one whole program under the name.
        $as mkdir -p "$dir" || die "不能创建目录 $dir"
        fresh=$($as mktemp "$dir/.whale-new.XXXXXX") || die "不能写入目录 $dir"
        $as cp "$tmp/whale" "$fresh" || die "不能写入目录 $dir"
        $as chmod 755 "$fresh"
        says=$("$fresh" version 2>/dev/null) || die "下载的程序不能在这台电脑上运行，没有改动已有的安装"
        [ "$(printf '%s\n' "$says" | awk '{ print $1, $2; exit }')" = "WhaleBridge $version" ] ||
            die "下载的程序说自己是「${says}」，不是 ${version}，没有安装"
        if [ -f "$target" ]; then
            kept=$($as mktemp "$dir/.whale-old.XXXXXX") || die "不能备份已有的程序，没有改动它"
            $as cp -p "$target" "$kept" || die "不能备份已有的程序，没有改动它"
        fi
        $as mv -f "$fresh" "$target" || die "不能写入 $target"
        fresh=''
        if ! "$target" version >/dev/null 2>&1; then
            if [ -n "$kept" ] && [ -e "$kept" ]; then
                $as mv -f "$kept" "$target"
                kept=''
                die "新程序装好后不能运行，已经换回原来的 ${have:-版本}"
            fi
            $as rm -f "$target"
            die "新程序装好后不能运行，已经删除"
        fi
        say "已安装 $target"
        say "  $("$target" version)"
    fi

    how=whale
    case ":$PATH:" in
        *":$dir:"*) ;;
        *)
            # Reached through a link in a directory that is on PATH.
            if [ -z "$on_path" ] || [ "$(follow "$on_path")" != "$target" ]; then
                add_path "$dir"
                how=$target
            fi
            ;;
    esac
    [ -n "$skip" ] && version=$have
    say ""
    if older "$version" "$signed_since"; then
        [ -z "$after" ] || say "$version 还没有 whale $after 这个命令，没有运行它。"
        say "这个版本的用法见 https://github.com/Birditch/WhaleBridge/tree/v$version"
        say "卸载：删除 $target"
        return
    fi
    if [ "$os" = linux ] && [ -z "$have" ]; then
        if command -v apt-get >/dev/null 2>&1; then
            say "也可以用系统包安装：发布页上有 .deb，适合给服务器装成系统服务。两种方式选一种。"
        elif command -v dnf >/dev/null 2>&1; then
            say "也可以用系统包安装：发布页上有 .rpm，适合给服务器装成系统服务。两种方式选一种。"
        fi
    fi
    say "卸载：$how uninstall"
    if [ -n "$after" ]; then
        clean
        trap - EXIT
        exec "$target" "$after" "$@"
    fi
    say "下一步，登录并启动：$how login"
}

# Everything happens in functions called on the last line. A download that
# breaks off halfway is then a script that does nothing, and never one that
# does half.
main() {
    [ -n "${HOME:-}" ] || die "没有设置 HOME"
    # A hub writes its own address in place of the marker when it serves this.
    case $hub in
        http://* | https://*) from_hub "$@" ;;
        *) from_github "$@" ;;
    esac
}

main "$@"
