#!/usr/bin/env bash
# One entry point for local and CI checks: scripts/check.sh [stage ...], default all.
# Every requested stage runs even after a failure. The exit status is 0 only if all passed.
# Nothing here writes to dist, the Git index or existing Docker images.
set -euo pipefail
cd "$(dirname "$0")/.."

# CI installs exactly these versions with `check.sh tools`.
GOLANGCI_LINT=v2.16.0
GOVULNCHECK=v1.10.0
ACTIONLINT=v1.7.12

usage() {
    cat <<'EOF'
用法 scripts/check.sh [阶段 ...]，不带参数等于 all

  fmt          gofmt
  mod          go mod verify，go.mod 与 go.sum 无漂移
  vet          go vet，以下三项都覆盖 darwin、linux、windows
  lint         golangci-lint，规则见 .golangci.yml
  vuln         govulncheck
  scripts      Python 语法、打包自测、shellcheck、actionlint
  web          门户的网页：lint、类型检查、测试、构建、依赖漏洞，以及程序能否带上构建结果
  deploy       Compose 与 launchd 清单语法
  package      发布文件白名单、敏感内容、版本号一致性
  bench        bench/ 下各子模块的 vet 与 build
  test         单元与集成测试
  race         竞态测试
  build        六个目标平台交叉编译
  integration  从当前源码隔离安装、演示、核对示例配置
  docker       构建上下文隔离，amd64 与 arm64 镜像内容核对，不推送
  postgres     门户的测试在 PostgreSQL 上再跑一遍，含从 0.3 的数据库转换

  all          以上全部
  tools        安装固定版本的 golangci-lint、govulncheck、actionlint
EOF
}
ALL="fmt mod vet lint vuln scripts web deploy package bench test race build integration docker postgres"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export PYTHONPYCACHEPREFIX="$tmp/pycache"
if command -v go >/dev/null; then PATH="$PATH:$(go env GOPATH)/bin"; fi

need() {
    command -v "$1" >/dev/null 2>&1 && return
    echo "缺少 $1。$2" >&2
    exit 1
}
need_go() { need go "请安装 https://go.dev/dl/ 中与 .github/workflows/ci.yml 一致的版本。"; }
need_tool() {
    need "$1" "运行 ./scripts/check.sh tools 安装固定版本，或用系统包管理器安装。"
}

# Tracked and new files matching the pathspecs, NUL separated. Ignored paths, such as local
# reference material, and files deleted in the working tree are left out.
sources() {
    git ls-files -coz --exclude-standard -- "$@" | while IFS= read -r -d '' file; do
        if [ -f "$file" ]; then printf '%s\0' "$file"; fi
    done
}

# A disposable copy of the current sources, so that stages cannot pick up stale files in dist.
copy_tree() {
    mkdir -p "$1"
    sources | tar --null -T - -cf - | tar -xf - -C "$1"
}

# Platform-specific files are invisible elsewhere, so analysis runs once per released system.
each_os() {
    local os failed=0
    for os in darwin linux windows; do
        echo "$os:" >&2
        CGO_ENABLED=0 GOOS=$os GOARCH=amd64 "$@" || failed=1
    done
    return "$failed"
}

stage_fmt() {
    need_go
    local unformatted
    unformatted=$(sources '*.go' | xargs -0 gofmt -l)
    [ -z "$unformatted" ] && return
    printf '请对以下文件运行 gofmt -w：\n%s\n' "$unformatted"
    return 1
}

stage_mod() {
    need_go
    go mod verify
    go mod tidy -diff
}

stage_vet() {
    need_go
    each_os go vet ./...
}

stage_lint() {
    need_tool golangci-lint
    local version
    version=$(golangci-lint version)
    case $version in
        *" $GOLANGCI_LINT "* | *" ${GOLANGCI_LINT#v} "*) ;;
        *) echo "注意：本机 golangci-lint 与 CI 固定的 $GOLANGCI_LINT 不同，结果可能有出入。" ;;
    esac
    local failed=
    each_os golangci-lint run --show-stats=false --output.text.print-issued-lines=false ./... > "$tmp/lint" || failed=yes
    sort -u "$tmp/lint" # most findings are the same on every system
    [ -z "$failed" ]
}

stage_vuln() {
    need_tool govulncheck
    each_os govulncheck ./...
}

stage_scripts() {
    need python3 "需要 Python 3.11 或更高版本。"
    need shellcheck "macOS 用 brew install shellcheck，Debian 或 Ubuntu 用 apt-get install shellcheck。"
    need_tool actionlint
    sources '*.py' | xargs -0 python3 -m compileall -q
    python3 scripts/test_package.py
    python3 scripts/test_install.py
    python3 scripts/test_install_ps1.py # skips itself where there is no PowerShell
    python3 scripts/test_deploy_hub.py
    sources '*.sh' ':(exclude)bench' | xargs -0 shellcheck
    # Benchmark helpers: defects only, no style hints.
    sources 'bench/*.sh' > "$tmp/helpers"
    if [ -s "$tmp/helpers" ]; then xargs -0 shellcheck -S warning < "$tmp/helpers"; fi
    actionlint
}

# In a copy, like every stage that builds: node_modules, .next and the built pages of the
# working tree are left as they are.
stage_web() {
    need_go
    need npm "需要 Node.js 22.18 或更新，见 web/README.md。"
    local tree=$tmp/web
    copy_tree "$tree"
    (
        cd "$tree"
        export NEXT_TELEMETRY_DISABLED=1
        npm --prefix web ci --no-audit --no-fund
        npm --prefix web run lint
        npm --prefix web run typecheck
        npm --prefix web test
        npm --prefix web run build
        # What ships inside the program: the packages the pages are built from.
        npm --prefix web audit --omit=dev --audit-level=high
        # And whether NOTICE says whose code that is, at the versions this build took.
        python3 scripts/package.py notice internal/webui/dist
        # The program has to take what was built: every page with its policy, every file it asks for.
        WHALE_WEB_REQUIRED=1 go test -count=1 -run 'TestEmbeddedSite$' ./internal/webui
    )
}

stage_deploy() {
    need docker "需要 Docker CLI 与 Compose 插件，本阶段不需要守护进程。"
    docker compose config -q
    docker compose -f deploy/compose.device.yaml config -q
    docker compose -f deploy/compose.hub.yaml config -q
    WB_SUBNET=10.254.9.0/29 docker compose -f compose.yaml -f deploy/compose.subnet.yaml config -q
    python3 -c 'import plistlib, sys; plistlib.load(open(sys.argv[1], "rb"))' deploy/com.whalebridge.device.plist
}

stage_package() {
    need python3 "需要 Python 3.11 或更高版本。"
    python3 scripts/package.py audit
}

stage_bench() {
    need_go
    local mod dir found=
    for mod in bench/go.mod bench/*/go.mod; do
        [ -f "$mod" ] || continue
        found=yes
        dir=${mod%/go.mod}
        echo "$dir"
        (cd "$dir" && go vet ./... && go build -o "$tmp/$dir/" ./...)
    done
    [ -n "$found" ] || echo "没有 bench 子模块，无需检查。"
}

stage_test() {
    need_go
    go test -count=1 -timeout 5m ./...
}

stage_race() {
    need_go
    CGO_ENABLED=1 go test -race -count=1 -timeout 8m ./...
}

stage_build() {
    need_go
    # Whether the six targets compile. The pages are the business of the web stage.
    WHALE_WEB=skip DIST=$tmp/build ./scripts/build.sh
}

stage_integration() {
    need_go
    need python3 "需要 Python 3.11 或更高版本。"
    local tree=$tmp/tree role wb
    copy_tree "$tree"
    (
        cd "$tree"
        python3 scripts/test_setup.py
        python3 scripts/setup.py demo --seconds 1
        wb=dist/whalebridge-$(go env GOHOSTOS)-$(go env GOHOSTARCH)
        "$wb" init -dir kit -target 127.0.0.1:18080
        for role in relay device access; do
            cp "examples/$role.yaml" "kit/$role/example.yaml"
            "$wb" check -config "kit/$role/example.yaml"
        done
    )
}

stage_docker() {
    need_go
    need docker "需要 Docker。"
    local tree=$tmp/image
    copy_tree "$tree"
    (
        cd "$tree"
        WHALE_WEB=skip ./scripts/build.sh linux/amd64 linux/arm64
        # Decoys that must never reach a build context, next to the three files that may.
        mkdir -p kit/relay
        touch .env kit/relay/identity.key dist/backup.tar.gz deploy/volume/management.db
        printf 'FROM scratch\nCOPY . /\n' > "$tmp/context.Dockerfile"
        docker buildx build -q --provenance=false -f "$tmp/context.Dockerfile" --output "type=local,dest=$tmp/context" .
        (cd "$tmp/context" && find . -type f | LC_ALL=C sort) > "$tmp/context.txt"
        printf './%s\n' deploy/volume/.keep dist/whalebridge-linux-amd64 dist/whalebridge-linux-arm64 |
            diff - "$tmp/context.txt" || { echo "构建上下文与 .dockerignore 预期不符" >&2; exit 1; }
        docker buildx build --platform linux/amd64,linux/arm64 --provenance=false --sbom=false \
            --build-arg VERSION="$(python3 scripts/package.py version)" \
            --output "type=oci,dest=$tmp/image.oci.tar" .
        python3 scripts/package.py image "$tmp/image.oci.tar"
    )
}

# The hub's records in PostgreSQL, which is where the official hub keeps them: every test of
# the hub once more, the conversion of a database of 0.3 among them. The instance is made for
# this run and gone after it: data in memory, its port on loopback only.
stage_postgres() {
    need_go
    need docker "需要 Docker。"
    local port=${WBTEST_PG_PORT:-55439} project=wbtest-pg-$$
    # The name is written into the trap now: it runs when the shell of this stage ends, and
    # by then the names of this function are gone.
    # shellcheck disable=SC2064
    trap "docker compose -p $project -f scripts/compose.test-postgres.yaml down >/dev/null 2>&1" EXIT
    docker compose -p "$project" -f scripts/compose.test-postgres.yaml up -d --wait
    WHALEBRIDGE_TEST_POSTGRES="postgres://wbtest@127.0.0.1:$port/wbtest?sslmode=disable" \
        WHALEBRIDGE_TEST_POSTGRES_PASSWORD=wbtest-only go test -count=1 ./internal/integration
}

stage_tools() {
    need_go
    # The Go checksum database pins the content of these versions.
    go install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$GOLANGCI_LINT"
    go install "golang.org/x/vuln/cmd/govulncheck@$GOVULNCHECK"
    go install "github.com/rhysd/actionlint/cmd/actionlint@$ACTIONLINT"
}

[ $# -gt 0 ] || set -- all
for stage in "$@"; do
    case " $ALL all tools " in *" $stage "*) continue ;; esac
    case $stage in -h | --help | help) usage; exit 0 ;; esac
    echo "未知阶段 $stage" >&2
    usage >&2
    exit 2
done
git rev-parse --is-inside-work-tree >/dev/null 2>&1 || { echo "请在 Git 检出中运行。" >&2; exit 1; }

failed=
report=
for stage in "$@"; do
    if [ "$stage" = all ]; then stages=$ALL; else stages=$stage; fi
    for name in $stages; do
        if [ "${GITHUB_ACTIONS:-}" = true ]; then echo "::group::$name"; else printf '\n== %s\n' "$name"; fi
        started=$SECONDS
        # Not inside a condition: that would silently disable set -e in the whole stage.
        set +e
        (set -e; "stage_$name")
        code=$?
        set -e
        if [ "${GITHUB_ACTIONS:-}" = true ]; then echo "::endgroup::"; fi
        if [ "$code" = 0 ]; then
            result=通过
        else
            result=失败
            failed="$failed $name"
            if [ "${GITHUB_ACTIONS:-}" = true ]; then
                echo "::error title=check.sh $name::退出码 ${code}，本地复现 ./scripts/check.sh $name"
            fi
        fi
        report="$report$(printf '%-12s %s %4ds' "$name" "$result" $((SECONDS - started)))"$'\n'
    done
done
printf '\n%s' "$report"
[ -z "$failed" ] || { echo "未通过：$failed" >&2; exit 1; }
