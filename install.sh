#!/bin/sh
# 鲸桥 WhaleBridge 安装脚本：把 whale 命令装到你的用户目录，不需要管理员权限。
#
#   curl -fsSL {{HUB}}/install.sh | sh            只安装
#   curl -fsSL {{HUB}}/install.sh | sh -s -- up   安装后接着登录并启动
#
# up 后面还可以跟 whale up 的选项，原样传过去，例如：
#   curl -fsSL {{HUB}}/install.sh | sh -s -- up --name 书房的电脑
#
# 可选环境变量：
#   WHALE_BIN=目录      安装到这个目录，默认 ~/.local/bin
#   WHALE_NO_PATH=1     不改动 shell 配置文件
set -eu

hub='{{HUB}}'

say() { printf '%s\n' "$*"; }
die() {
    printf '安装没有完成：%s\n' "$*" >&2
    exit 1
}

# Everything happens in one function that is called on the last line. A
# download that breaks off halfway is then a script that does nothing, and
# never one that does half.
main() {
    dir=${WHALE_BIN:-"$HOME/.local/bin"}
    after=''
    if [ $# -gt 0 ]; then
        [ "$1" = up ] || die "不认识的参数 $1。安装后只能接着运行 up，例如：sh -s -- up"
        after=up
        shift
    fi
    # What is left of the arguments now belongs to "whale up".

    case $(uname -s) in
        Darwin) os=darwin ;;
        Linux) os=linux ;;
        *) die "这个脚本支持 macOS 和 Linux。Windows 请下载 $hub/dl/whalebridge-windows-amd64.exe" ;;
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

    command -v curl >/dev/null 2>&1 || die "需要 curl"
    if command -v shasum >/dev/null 2>&1; then
        sum() { shasum -a 256 "$1" | cut -d' ' -f1; }
    elif command -v sha256sum >/dev/null 2>&1; then
        sum() { sha256sum "$1" | cut -d' ' -f1; }
    else
        die "需要 shasum 或 sha256sum"
    fi
    case $hub in
        https://*) only='=https' ;;
        *) only='=http,https' ;;
    esac
    fetch() { curl -fL --proto "$only" --retry 3 --retry-delay 2 --connect-timeout 15 "$@"; }

    mkdir -p "$dir" 2>/dev/null || die "不能创建目录 $dir"
    tmp=$(mktemp -d "$dir/.whale-install.XXXXXX" 2>/dev/null) || die "不能写入目录 $dir"
    trap 'rm -rf "$tmp"' EXIT
    trap 'exit 130' INT TERM

    say "正在下载 $file …"
    fetch -sS -o "$tmp/SHA256SUMS" "$hub/dl/SHA256SUMS" || die "没有下载到校验文件，请检查网络后重试"
    fetch -sS -o "$tmp/whale" "$hub/dl/$file" || die "下载中断，请检查网络后重试"
    want=$(awk -v f="$file" '{ n = $2; sub(/^\*/, "", n); sub(/^\.\//, "", n); if (n == f) print $1 }' "$tmp/SHA256SUMS")
    [ -n "$want" ] || die "校验文件里没有 $file"
    [ "$(sum "$tmp/whale")" = "$want" ] || die "文件校验不一致，下载可能不完整，请重试"
    chmod 755 "$tmp/whale"
    "$tmp/whale" version >/dev/null 2>&1 || die "下载的程序不能在这台电脑上运行"
    mv -f "$tmp/whale" "$dir/whale"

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

    # The first argument is how the person can call the program. Any others
    # are the ones that followed "up".
    finish() {
        how=$1
        shift
        if [ "$after" = up ]; then
            rm -rf "$tmp"
            trap - EXIT
            say ""
            if [ -n "$named" ]; then
                exec "$dir/whale" up "$@"
            fi
            exec "$dir/whale" up --hub "$hub" "$@"
        fi
        say ""
        say "下一步，登录并启动："
        if [ "$hub" = 'https://bridge.birditch.net' ]; then
            say "  $how up"
        else
            say "  $how up --hub $hub"
        fi
    }

    case ":$PATH:" in
        *":$dir:"*)
            finish whale "$@"
            exit 0
            ;;
    esac

    # The default directory is put on PATH with one marked block in the shell's
    # own file. "whale uninstall" takes that block out again.
    rc=''
    shell=${SHELL:-}
    if [ -z "${WHALE_NO_PATH:-}" ] && [ "$dir" = "$HOME/.local/bin" ]; then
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
        say "已把 $dir 加入 PATH（写在 $rc 里，卸载时会去掉）。新开的终端里可以直接用 whale。"
    else
        say "$dir 还不在 PATH 里。把下面这一行加进你的 shell 配置文件，再重新打开终端："
        say "  export PATH=\"$dir:\$PATH\""
    fi
    finish "$dir/whale" "$@"
}

main "$@"
