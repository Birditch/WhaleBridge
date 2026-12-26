#!/usr/bin/env python3
"""Audit distributable files, assemble the offline bundle and verify release assets.

Deny by default. A tracked file ships only when ALLOW matches its path, DENY does
not, and its content passes content_problem(). Shipping a new kind of file needs a
deliberate edit of these rules. The finished archives are audited a second time,
independently of the working tree that produced them.
"""
import argparse
import base64
import gzip
import hashlib
import io
import ipaddress
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tarfile

SEMVER = r"(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)"
# A tag may also name a release candidate of the version in the source. It becomes a GitHub
# pre-release and goes to no other channel.
RELEASE = rf"{SEMVER}(?:-rc\.[1-9][0-9]{{0,3}})?"
ARCHES = ("amd64", "arm64")
BINARIES = {f"whalebridge-{goos}-{arch}" + (".exe" if goos == "windows" else ""): f"{goos}-{arch}"
            for goos in ("darwin", "linux", "windows") for arch in ARCHES}
DIST = {f"dist/{name}" for name in (*BINARIES, "SHA256SUMS")}
MAX_SIZE = 1 << 20
# What a running program reads to learn of a newer version, and the signature it insists on.
MANIFEST, SIGNATURE = "RELEASE.json", "RELEASE.json.sig"
# The signature of SHA256SUMS, for people: ssh-keygen -Y verify reads it.
SUMS_SIGNATURE = "SHA256SUMS.sig"
FORMULA = "whalebridge.rb"
# The one place the version is written.
VERSION_FILE = "internal/version/version.go"
# Where the public keys that a program accepts updates under are written.
KEYS_FILE = "internal/agent/update.go"
REPOSITORY = "https://github.com/Birditch/WhaleBridge"

DIRS = r"(?:[\w.-]+/)*"
ALLOW = re.compile("|".join(f"(?:{rule})" for rule in (
    rf"(?:(?:cmd|internal)/{DIRS})?[\w-]+\.go",
    r"go\.(?:mod|sum)",
    rf"internal/{DIRS}[\w-]+\.(?:html|md)",  # embedded: the relay's own page and the guide a hub serves
    # The hub's pages: the Next.js application they are built from. What the build leaves in
    # internal/webui/dist is made anew for every release and is not in git, except the one
    # file that keeps the directory there for the compiler.
    r"web/(?:package(?:-lock)?\.json|tsconfig\.json|next\.config\.ts|eslint\.config\.mjs|go\.mod|README\.md)",
    rf"web/(?:src|test|scripts)/{DIRS}[\w.-]+\.(?:tsx?|css|mjs)",
    r"internal/webui/dist/\.keep",
    r"embed\.go|install\.sh",  # the installer a hub hands out, and what embeds it from the root
    r"install\.ps1",
    # README.en.md is the one translation at the root; the translated documents are under docs/en.
    r"(?:README(?:\.en)?|SETUP|RELEASE|CHANGELOG|SECURITY|SUPPORT|CONTRIBUTING|CODE_OF_CONDUCT)\.md|LICENSE|NOTICE",
    r"Dockerfile|compose\.yaml|\.dockerignore|\.gitignore|\.gitattributes|\.golangci\.yml",
    r"\.github/(?:(?:workflows/[\w-]+|ISSUE_TEMPLATE/[\w-]+|dependabot)\.yml|PULL_REQUEST_TEMPLATE\.md|CODEOWNERS)",
    r"deploy/[\w@.-]+\.(?:yaml|conf|service|plist)|deploy/volume/\.keep",
    rf"docs/(?!results/){DIRS}[\w.-]+\.(?:md|svg|png)",
    rf"docs/results/{DIRS}[\w.-]+\.(?:json|txt|md)|docs/results/(?:SHA256SUMS|source\.sha256)",
    r"examples/[\w.-]+\.yaml",
    r"scripts/[\w.-]+\.(?:py|sh|yaml|go)",
    r"packaging/(?:README\.md|nfpm\.yaml|tools\.Dockerfile|copyright|allowed_signers)",
    r"packaging/(?:systemd/[\w@-]+\.service|scripts/[\w-]+\.sh|windows/[\w-]+\.wxs|scoop/[\w-]+\.json)",
    rf"bench/{DIRS}(?:[\w-]+\.(?:go|py|sh|md|yaml)|go\.(?:mod|sum)|Dockerfile|\.dockerignore|\.gitignore)",
)), re.ASCII)

# DENY wins over ALLOW, so widening ALLOW later cannot let these through.
DENY = tuple((re.compile(rule, re.I), reason) for rule, reason in (
    (r"^(?:revtcp-|private|\.omc)", "本机参考资料或智能体状态"),
    (r"^(?:dist|\.release|state|kit|lab)(?:/|$)", "构建产物或签发目录"),
    (r"^bench/(?:.*/)?(?:\.work|bin|raw|out|results?)/", "基准测试生成物"),
    (r"(?:^|/)(?:offline|__pycache__|node_modules|\.git|\.omc|\.claude|\.pytest_cache|\.ruff_cache)(?:/|$)", "离线 CA、缓存或仓库元数据"),
    (r"(?:^|/)(?:bridge\.yaml|\.env[^/]*|[^/]*\.local\.yaml|id_(?:rsa|dsa|ecdsa|ed25519)[^/]*)$", "部署配置或凭证"),
    (r"\.(?:key|crt|cer|der|pem|csr|p12|pfx|jks|token)$", "密钥、证书或口令"),
    (r"\.(?:db|sqlite)[^/]*$", "数据库"),
    (r"\.(?:test|p?prof|out|cover|trace|log|pid|sock|tmp|bak|orig|rej|swp)$|(?:^|/)\.ds_store$", "测试产物或临时文件"),
    (r"\.(?:exe|dll|so|dylib|a|o|dmg|pkg|msi|zip|tar|tgz|gz|xz|7z|iso)$", "二进制或归档"),
))
SECRETS = tuple((re.compile(rule), reason) for rule, reason in (
    # Needs key material after the header, which tests and documents may mention by itself.
    (r"-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----[\s\S]{0,200}?[A-Za-z0-9+/]{40}", "含有私钥"),
    (r"\b(?:gh[pousr]_[A-Za-z0-9]{36}|github_pat_\w{60})", "含有 GitHub 令牌"),
    (r"\bAKIA[0-9A-Z]{16}\b", "含有云访问密钥"),
    (r"\borca://pair\?[\w%&=+/.-]{16}", "含有 Orca 配对链接"),
    (r"(?i)\bauthorization:\s*(?:basic|bearer)\s+[\w+/=.-]{16}", "含有认证头"),
))
# Published measurements must not identify the machine or network they came from.
TRACES = tuple((re.compile(rule), reason) for rule, reason in (
    (r"(?i)[/\\-]users[/\\-]\w|/home/\w", "未脱敏，含有用户目录"),
    (r"-----BEGIN ", "未脱敏，含有 PEM 内容"),
    (r"[\w.+-]+@[\w-]+\.[a-z]{2,}", "未脱敏，含有邮箱"),
    (r"\bApple M\d+\b", "未脱敏，含有开发机芯片型号"),
    (r"\bDarwin \d+\.\d+", "未脱敏，含有宿主机系统版本"),
    (r"\bLinux version \d+\.\d+", "未脱敏，含有宿主机内核构建指纹"),
    (r'"(?:memory_gib|host_load|vm_load)"', "未脱敏，含有宿主机内存或负载信息"),
))
# A named variable written without braces right in front of a character that is not ASCII. In
# a UTF-8 locale, which is what people have, the /bin/sh of macOS (bash 3.2) takes the first
# byte of that character into the name: the variable comes out empty and the text after it
# broken. PowerShell does the same with a letter, which may be part of a name there.
BARE = re.compile(r"\$[A-Za-z_][A-Za-z0-9_]*(?=[^\x00-\x7f])")
SHELL = re.compile(r"#!.*\b(?:sh|bash|dash|ksh|zsh)\b")
# Every match has to name the version being released.
REFERENCES = {name: re.compile(rule) for name, rule in {
    "compose.yaml": rf"whalebridge:({SEMVER})", "deploy/compose.device.yaml": rf"whalebridge:({SEMVER})",
    "deploy/compose.hub.yaml": rf"whalebridge:({SEMVER})",
    "scripts/compose_smoke.py": rf"whalebridge:({SEMVER})", "scripts/check-deploy.sh": rf"whalebridge:({SEMVER})",
    "SETUP.md": rf"(?:\btag=|稳定版本 )v({SEMVER})", "SECURITY.md": rf"当前为 v({SEMVER})",
    # The pages are built under the name of this version, which is how a program is known to carry them.
    "web/package.json": rf'"name": "whalebridge-web",\s*"version": "({SEMVER})"',
    "web/package-lock.json": rf'"name": "whalebridge-web",\s*"version": "({SEMVER})"',
}.items()}
# The bundle is useless without these: licence terms, manual, demo, compose build, source build.
REQUIRED = DIST | {
    "LICENSE", "NOTICE", "SETUP.md", "README.md", "Dockerfile", ".dockerignore", "compose.yaml", "deploy/volume/.keep",
    "go.mod", "go.sum", "cmd/whale/main.go", VERSION_FILE, "scripts/setup.py", "scripts/demo.py", "scripts/compose_smoke.py",
}


def fail(title, problems):
    raise SystemExit("\n  ".join([title, *problems]))


def sha256(data):
    return hashlib.sha256(data).hexdigest()


def git(*args):
    return os.fsdecode(subprocess.run(["git", *args], stdout=subprocess.PIPE, check=True).stdout)


def path_problem(name):
    if not re.fullmatch(r"[\w@.-]+(?:/[\w@.-]+)*", name, re.ASCII) or {".", ".."} & set(name.split("/")):
        return "路径含有不可移植的字符"
    for rule, reason in DENY:
        if rule.search(name):
            return reason
    if not ALLOW.fullmatch(name):
        return "不在发布白名单，确需分发时在 scripts/package.py 的 ALLOW 登记"
    return None


def content_problem(name, data):
    if len(data) > MAX_SIZE:
        return "超过 1 MiB"
    if name.endswith(".png"):
        return None if data.startswith(b"\x89PNG\r\n\x1a\n") else "不是 PNG 图片"
    try:
        text = data.decode()
    except UnicodeDecodeError:
        return "不是 UTF-8 文本"
    if "\0" in text:
        return "含有二进制内容"
    for rule, reason in SECRETS:
        if rule.search(text):
            return reason
    shell = name.endswith(".sh") or name.startswith(".github/workflows/") or SHELL.match(text)
    for found in BARE.finditer(text) if shell or name.endswith(".ps1") else ():
        if shell or text[found.end()].isalpha():
            return f"{found.group()} 后面紧跟非 ASCII 字符，要写成 ${{{found.group()[1:]}}}：否则变量会连同那个字符一起读错"
    if name.startswith("docs/results/"):
        for rule, reason in TRACES:
            if rule.search(text):
                return reason
        for found in re.findall(r"(?<![\d.])\d{1,3}(?:\.\d{1,3}){3}(?!\.?\d)", text):
            try:
                if not ipaddress.ip_address(found).is_private:  # loopback, LAN and example ranges are private
                    return "未脱敏，含有可路由的 IP 地址"
            except ValueError:
                pass
        if name.endswith(".json"):
            try:
                json.loads(text)
            except ValueError:
                return "不是有效 JSON"
    return None


def audit():
    """Return {tracked name: executable}. New, not yet ignored files are checked as well."""
    rows = [row.split("\t", 1) for row in git("ls-files", "-s", "-z").split("\0")[:-1]]
    entries = [(name, *meta.split()) for meta, name in rows]
    entries += [(name, "120000" if Path(name).is_symlink() else "100644", "", "new")
                for name in git("ls-files", "-o", "--exclude-standard", "-z").split("\0")[:-1]]
    root, files, problems = Path.cwd().resolve(), {}, []
    for name, mode, _, stage in entries:
        path = Path(name)
        problem = path_problem(name)
        if mode not in ("100644", "100755"):
            problem = "符号链接或子模块"
        elif stage not in ("0", "new"):
            problem = "存在未解决的合并冲突"
        elif problem is None and (not path.is_file() or path.resolve() != root / name):
            problem = "工作区中缺失，或经过符号链接"
        problem = problem or content_problem(name, path.read_bytes())
        if problem:
            problems.append(f"{name}: {problem}")
        elif stage == "0":
            files[name] = mode == "100755"
    if problems:
        fail("以下文件不得进入发布包", sorted(set(problems)))
    return files


def source_version():
    place = Path(VERSION_FILE)
    found = re.findall(r'(?m)^var Current = "([^"]*)"', place.read_text(encoding="utf-8")) if place.is_file() else []
    if len(found) != 1 or not re.fullmatch(SEMVER, found[0]):
        raise SystemExit(f'{VERSION_FILE} 中需要唯一的 var Current = "主.次.修订"')
    return found[0]


def check_versions(tag):
    """The bundled manual and manifests must install the version they ship with."""
    version = source_version()
    problems = [] if tag is None or tag.split("-")[0] == "v" + version else [f"源码版本为 {version}，标签为 {tag}"]
    for name, rule in REFERENCES.items():
        if Path(name).is_file():
            found = set(rule.findall(Path(name).read_text(encoding="utf-8")))
            problems += [f"{name}: 仍引用 {other}" for other in sorted(found - {version})]
    images = re.findall(rf"whalebridge:({SEMVER})", Path("SETUP.md").read_text(encoding="utf-8"))
    if images and version not in images:
        problems.append(f"SETUP.md: 离线镜像示例仍为 {images[0]}")
    if problems:
        fail(f"版本号不一致，应统一为 {version}", problems)
    return version


# What Next.js carries inside its own package and puts into the pages, and how a version of it
# is told from the files of a build. The lockfile says nothing of these.
CARRIED = {
    "React, React DOM and Scheduler": rb'reconcilerVersion:"([^"]+)"',
    "core-js": rb'version:"([^"]+)",mode:"global",copyright:"[^"]*Denis Pushkarev',
}


def check_notice(pages=None):
    """NOTICE names what the programs contain, at the versions they are built from.

    An entry is a line of its own with a name and a version, and perhaps a remark in brackets.
    A dependency that changes without its entry would leave the attribution of another version
    in every package. With the directory of built pages, what Next.js brought into them is
    compared as well.
    """
    text = Path("NOTICE").read_text(encoding="utf-8")
    named = dict(re.findall(r"(?m)^(\S+) (v?\d\S*)(?: \([^)\n]*\))?$", text))
    modules = dict(re.findall(r"(?m)^(?:require\s+|\t)(\S+) (v\S+)", Path("go.mod").read_text(encoding="utf-8")))
    wanted = {name: (version, "go.mod") for name, version in modules.items()}
    lock = Path("web/package-lock.json")
    if lock.is_file():
        packages = json.loads(lock.read_text(encoding="utf-8")).get("packages", {})
        # Which packages reach the pages is not in the lockfile. Next.js always does; any
        # other is held to its pinned version once NOTICE names it.
        for name in {"next"} | {name for name, version in named.items() if not version.startswith("v")}:
            wanted[name] = (packages.get("node_modules/" + name, {}).get("version"), "web/package-lock.json")
    problems = []
    for name in sorted(set(named) | set(wanted)):
        if name in wanted:
            version, source = wanted[name]
        else:
            version, source = None, "go.mod" if named[name].startswith("v") else "web/package-lock.json"
        if version is None and name not in named:
            continue
        if version is None:
            problems.append(f"NOTICE: {name} 已不在 {source} 里")
        elif name not in named:
            problems.append(f"NOTICE: 没有列出 {name} {version}（{source}）")
        elif named[name] != version:
            problems.append(f"NOTICE: {name} 写的是 {named[name]}，{source} 里是 {version}")
    if pages is not None:
        built = b"".join(path.read_bytes() for path in sorted(Path(pages).rglob("*.js")))
        for what, rule in CARRIED.items():
            versions = sorted({found.decode() for found in re.findall(rule, built)})
            if not versions:
                problems.append(f"{pages}: 认不出页面里带着的 {what} 是哪一版，请核对 scripts/package.py 的 CARRIED")
            problems += [f"NOTICE: 页面里带着 {what} {version}，没有写明" for version in versions
                         if f"{what} {version}" not in text]
    if problems:
        fail("NOTICE 与实际分发的内容不一致", problems)


def check_signers():
    """The key that people check a download with is one the program itself accepts."""
    places = [Path(name) for name in ("packaging/allowed_signers", "install.sh", "install.ps1")]
    problems = []
    for place in places:
        if place.is_file():
            found = re.findall(r"ssh-ed25519 ([A-Za-z0-9+/]{68})(?![A-Za-z0-9+/=])", place.read_text(encoding="utf-8"))
            if not found or set(found) - {ssh_key(key) for key in signers()}:
                problems.append(f"{place}: 发布公钥与 {KEYS_FILE} 的 ReleaseKeys 不一致")
    if problems:
        fail("发布签名的公钥不一致", problems)


def platform_of(data):
    """Identify a Go executable from its header instead of trusting the file name."""
    if data[:4] == b"\x7fELF":
        return {0x3e: "linux-amd64", 0xb7: "linux-arm64"}.get(int.from_bytes(data[18:20], "little"))
    if data[:4] == b"\xcf\xfa\xed\xfe":
        return {0x1000007: "darwin-amd64", 0x100000c: "darwin-arm64"}.get(int.from_bytes(data[4:8], "little"))
    if data[:2] == b"MZ":
        at = int.from_bytes(data[60:64], "little")
        if data[at:at + 4] == b"PE\0\0":
            return {0x8664: "windows-amd64", 0xaa64: "windows-arm64"}.get(int.from_bytes(data[at + 4:at + 6], "little"))
    return None


def parse_sums(text, prefix=""):
    rows = [re.fullmatch(rf"([0-9a-f]{{64}}) [ *]{re.escape(prefix)}([\w.-]+)", row) for row in text.splitlines()]
    if not all(rows) or len({row[2] for row in rows}) != len(rows):
        raise SystemExit("SHA256SUMS 格式错误")
    return {row[2]: row[1] for row in rows}


def pages_mark(version):
    """A file name that is in a program only when the pages of this version were compiled into it.

    The build of web/ names one directory after the version, and the compiler keeps the names
    of the files it embeds. A program compiled before the pages were built has no such name.
    """
    return f"dist/_next/static/whalebridge-{version}/_buildManifest.js".encode()


def check_binaries(read, version):
    """read(name) returns a file of dist/. Exactly six binaries, matching digests and headers,
    each carrying the pages of this version of the source."""
    sums = parse_sums(read("SHA256SUMS").decode())
    if set(sums) != set(BINARIES):
        raise SystemExit("dist/SHA256SUMS 必须恰好包含六个平台文件")
    for name, target in BINARIES.items():
        data = read(name)
        if sha256(data) != sums[name]:
            raise SystemExit(f"dist/{name}: 校验和不符")
        if platform_of(data) != target:
            raise SystemExit(f"dist/{name}: 文件头不是 {target}")
        if pages_mark(version) not in data:
            raise SystemExit(f"dist/{name}: 没有带上 {version} 的网页。发布的程序由 scripts/release.sh 构建，它会先构建 web/")
    return sums


def releasable(tag, allow_dirty):
    """Return the tracked files if this commit may be released as tag."""
    check_versions(tag)
    check_signers()
    check_notice()
    files = audit()
    if not allow_dirty and git("status", "--porcelain"):
        raise SystemExit("工作区有未提交的改动，发布包必须与提交一致。仅演练时使用 --allow-dirty。")
    return files


def bundle(tag, allow_dirty):
    files = releasable(tag, allow_dirty)

    def read(name):
        path = Path("dist", name)
        if path.is_symlink() or not path.is_file():
            raise SystemExit(f"dist/{name}: 缺失或不是普通文件")
        return path.read_bytes()
    check_binaries(read, source_version())
    files.update({name: not name.endswith("SUMS") for name in DIST})
    epoch = int(os.environ.get("SOURCE_DATE_EPOCH") or git("log", "-1", "--format=%ct"))
    target = Path(".release", f"whalebridge-{tag}.tar.gz")
    if target.exists():
        raise SystemExit(f"{target} 已存在，不覆盖")
    draft = target.with_suffix(".partial")
    # Fixed order, owner, mode and time, and no name or time in the gzip header.
    with draft.open("wb") as raw, gzip.GzipFile("", "wb", 9, raw, 0) as packed, \
            tarfile.open(fileobj=packed, mode="w", format=tarfile.USTAR_FORMAT) as archive:
        for name in sorted(files):
            data = Path(name).read_bytes()
            info = tarfile.TarInfo(name)
            info.size, info.mtime, info.mode = len(data), epoch, 0o755 if files[name] else 0o644
            archive.addfile(info, io.BytesIO(data))
    check_bundle(draft)
    draft.rename(target)
    print(f"{target}: {len(files)} 个文件")


def check_bundle(path):
    """Audit a finished archive without consulting git. Returns its files."""
    files, problems = {}, []
    with tarfile.open(path, "r:gz") as archive:
        members = archive.getmembers()
        for info in members:
            data = archive.extractfile(info).read() if info.isreg() else b""
            if not info.isreg():
                problem = "不是普通文件"
            elif info.mode not in (0o644, 0o755) or info.uid or info.gid or info.uname or info.gname:
                problem = "权限或属主未归一"
            elif info.name in DIST:
                problem = None
            else:
                problem = path_problem(info.name) or content_problem(info.name, data)
            if problem:
                problems.append(f"{info.name}: {problem}")
            files[info.name] = data
    names = [info.name for info in members]
    if names != sorted(names) or len({name.lower() for name in names}) != len(names):
        problems.append("条目未排序或重名")
    if len({info.mtime for info in members}) > 1:
        problems.append("时间戳未归一")
    problems += [f"{name}: 缺失" for name in sorted(REQUIRED - set(names))]
    if problems:
        fail(f"{path} 未通过审计", problems)
    # The version this archive is the source of, read from the archive itself.
    found = re.findall(r'(?m)^var Current = "([^"]*)"', files.get(VERSION_FILE, b"").decode("utf-8", "replace"))
    if len(found) != 1 or not re.fullmatch(SEMVER, found[0]):
        fail(f"{path} 未通过审计", [f"{VERSION_FILE}: 读不出版本号"])
    check_binaries(lambda name: files["dist/" + name], found[0])
    return files


def check_image(path, version, binaries, tag=None):
    """Audit a docker or OCI archive. binaries maps each expected arch to its digest."""
    problems, seen = [], set()
    with tarfile.open(path) as archive:
        def blob(digest):
            data = archive.extractfile("blobs/" + digest.replace(":", "/")).read()
            if "sha256:" + sha256(data) != digest:
                raise SystemExit(f"{path}: 镜像层校验和不符")
            return data

        def manifests(index):
            for item in index["manifests"]:
                body = json.loads(blob(item["digest"]))
                if "manifests" in body:
                    yield from manifests(body)
                elif item.get("platform", {}).get("os") != "unknown":  # skip attestations
                    yield body

        if tag and [item["RepoTags"] for item in json.load(archive.extractfile("manifest.json"))] != [[tag]]:
            problems.append(f"镜像标签应为 {tag}")
        for manifest in manifests(json.load(archive.extractfile("index.json"))):
            config = json.loads(blob(manifest["config"]["digest"]))
            arch, run, files, program = config["architecture"], config["config"], {}, None
            for layer in manifest["layers"]:
                with tarfile.open(fileobj=io.BytesIO(blob(layer["digest"]))) as content:
                    for info in content:
                        kind = "file" if info.isreg() else "dir" if info.isdir() else "other"
                        files[info.name.strip("/")] = (kind, info.uid, info.gid)
                        if info.name.strip("/") == "whale" and info.isreg():
                            program = (info.mode, sha256(content.extractfile(info).read()))
            if files != {"data": ("dir", 65532, 65532), "data/.keep": ("file", 65532, 65532),
                         "whale": ("file", 0, 0)}:
                problems.append(f"{arch}: 镜像应只有 /whale 和属于 65532 的 /data/.keep，实际为 {files}")
            if program != (0o555, binaries.get(arch)):
                problems.append(f"{arch}: 镜像内程序与 dist 不一致")
            if run.get("User") != "65532:65532" or run.get("Entrypoint") != ["/whale"]:
                problems.append(f"{arch}: 运行身份或入口错误")
            if [value for value in run.get("Env", []) if not value.startswith("PATH=")]:
                problems.append(f"{arch}: 镜像不应带有环境变量")
            if run.get("Labels", {}).get("org.opencontainers.image.version") != version:
                problems.append(f"{arch}: 版本标签不是 {version}")
            seen.add(arch)
    if seen != set(binaries):
        problems.append(f"架构应为 {sorted(binaries)}，实际为 {sorted(seen)}")
    if problems:
        fail(f"{path} 未通过审计", problems)


def manifest(version, programs):
    """The update manifest for these programs, byte for byte as scripts/sign-release.go writes it."""
    files = {name: {"sha256": sha256(data), "size": len(data)} for name, data in programs.items()}
    return (json.dumps({"version": version, "files": files}, indent=2, sort_keys=True) + "\n").encode()


def signers():
    """The public keys a released program accepts under an update manifest."""
    place = Path(KEYS_FILE)
    found = re.findall(r"(?m)^var ReleaseKeys = \[\]string\{([^}]*)\}", place.read_text(encoding="utf-8")) if place.is_file() else []
    keys = re.findall(r'"([A-Za-z0-9+/]{43}=)"', found[0]) if len(found) == 1 else []
    if not keys:
        raise SystemExit(f"{KEYS_FILE} 中没有找到发布签名的公钥 ReleaseKeys")
    return keys


def ssh_key(key):
    """A raw Ed25519 public key in base64, as OpenSSH writes the same key."""
    kind, raw = b"ssh-ed25519", base64.b64decode(key)
    return base64.b64encode(len(kind).to_bytes(4, "big") + kind + len(raw).to_bytes(4, "big") + raw).decode()


def formula(tag, programs):
    """A Homebrew formula that installs the released program as `whale`."""
    def source(goos, arch):
        name = f"whalebridge-{goos}-{arch}"
        return (f'      url "{REPOSITORY}/releases/download/{tag}/{name}"\n'
                f'      sha256 "{sha256(programs[name])}"\n')
    systems = "".join(
        f"  on_{system} do\n    on_arm do\n{source(goos, 'arm64')}    end\n"
        f"    on_intel do\n{source(goos, 'amd64')}    end\n  end\n\n"
        for system, goos in (("macos", "darwin"), ("linux", "linux")))
    return f"""# 由 scripts/package.py formula 按 {tag} 的发布文件生成，不要手工修改。
class Whalebridge < Formula
  desc "Relay and tunnel to the services on your own computers"
  homepage "{REPOSITORY}"
  version "{tag[1:]}"
  license "Apache-2.0"

{systems}  def install
    bin.install Dir["whalebridge-*"].first => "whale"
  end

  service do
    run [opt_bin/"whale", "daemon", "--wait"]
    keep_alive true
    log_path var/"log/whalebridge.log"
    error_log_path var/"log/whalebridge.log"
  end

  def caveats
    <<~EOS
      第一次使用，先登录这台电脑，它会在后台保持连接：
        whale login
      然后把一个服务接出去，例如本机的 SSH 或 3000 端口上的网页：
        whale service add ssh
        whale service add web 3000

      whale login 会自己装好后台服务，通常不需要别的。想改由 Homebrew 管理，
      两种方式只用一种：
        whale stop                        已经登录过的话，先停掉 whale 自己装的
        brew services start whalebridge
        whale login --no-service          还没有登录的话；先后顺序不要紧
      Homebrew 启动的服务在登录之前只是等着，不会反复重启。

      卸载前请先运行 whale uninstall，它会停掉后台服务、
      在门户注销这台电脑并删除本机的登记；然后再 brew uninstall whalebridge。
    EOS
  end

  test do
    assert_match "WhaleBridge #{{version}}", shell_output("#{{bin}}/whale version")
  end
end
"""


def linux_packages(version):
    """{package file: the program it installs}"""
    return {f"whalebridge_{version}_{arch}.deb": f"whalebridge-linux-{arch}" for arch in ARCHES} | {
        f"whalebridge-{version}-1.{name}.rpm": f"whalebridge-linux-{arch}"
        for arch, name in (("amd64", "x86_64"), ("arm64", "aarch64"))}


def windows_packages(version):
    return [f"whalebridge-{version}-{arch}.msi" for arch in ("x64", "arm64")]


def bill_of_materials(version):
    return f"whalebridge-{version}.cdx.json"


def materials(modules, packages, version):
    """One CycloneDX document for a released program: the Go modules it is compiled from, as
    cyclonedx-gomod lists them, and the npm packages its pages are built from, as npm lists
    them from the lockfile. Nothing in it depends on when or where it was made."""
    bom, web = (json.loads(Path(name).read_text(encoding="utf-8")) for name in (modules, packages))
    if bom.get("bomFormat") != "CycloneDX" or web.get("bomFormat") != "CycloneDX":
        raise SystemExit("两份输入都必须是 CycloneDX 物料清单")
    bom.pop("serialNumber", None)
    bom["metadata"].pop("timestamp", None)
    bom["metadata"]["component"]["version"] = version
    app = web["metadata"]["component"]
    listed = {part.get("bom-ref") for part in bom.get("components", [])}
    added = [part for part in (app, *web.get("components", [])) if part.get("bom-ref") not in listed]
    bom["components"] = bom.get("components", []) + sorted(added, key=lambda part: part["bom-ref"])
    rows = {row["ref"]: row for row in bom.get("dependencies", [])}
    for row in web.get("dependencies", []):
        rows.setdefault(row["ref"], {"ref": row["ref"], "dependsOn": sorted(row.get("dependsOn", []))})
    main = rows.setdefault(bom["metadata"]["component"]["bom-ref"], {"ref": bom["metadata"]["component"]["bom-ref"]})
    main["dependsOn"] = sorted({*main.get("dependsOn", []), app["bom-ref"]})
    bom["dependencies"] = [rows[ref] for ref in sorted(rows)]
    return json.dumps(bom, ensure_ascii=False, indent=2) + "\n"


def deb_files(data):
    """The regular files a deb installs."""
    if not data.startswith(b"!<arch>\n"):
        raise SystemExit("不是 deb 包")
    at = 8
    while at + 60 <= len(data):
        name, size = data[at:at + 16].decode("ascii").strip().rstrip("/"), int(data[at + 48:at + 58])
        if name.startswith("data.tar"):
            with tarfile.open(fileobj=io.BytesIO(data[at + 60:at + 60 + size])) as archive:
                return {info.name.removeprefix("."): archive.extractfile(info).read() for info in archive if info.isreg()}
        at += 60 + size + size % 2
    raise SystemExit("deb 包里没有数据")


def rpm_files(data):
    """The regular files an rpm with a gzip payload installs."""
    if not data.startswith(b"\xed\xab\xee\xdb"):
        raise SystemExit("不是 rpm 包")
    at = 96
    for padded in (True, False):  # the signature header, then the header
        entries, size = (int.from_bytes(data[at + start:at + start + 4], "big") for start in (8, 12))
        at += 16 + 16 * entries + size
        if padded:
            at = (at + 7) & ~7
    payload, files, at = gzip.decompress(data[at:]), {}, 0
    while True:  # cpio, "newc" format
        field = [int(payload[at + 6 + 8 * index:at + 14 + 8 * index], 16) for index in range(13)]
        name = payload[at + 110:at + 110 + field[11] - 1].decode()
        body = (at + 110 + field[11] + 3) & ~3
        if name == "TRAILER!!!":
            return files
        if field[1] & 0o170000 == 0o100000:
            files[name.removeprefix(".")] = payload[body:body + field[6]]
        at = (body + field[6] + 3) & ~3


def check_packages(version, read):
    """The packages install the released program and say who updates it. scripts/msi.sh checks its own."""
    problems = []
    for name, program in linux_packages(version).items():
        kind = name.rsplit(".", 1)[1]
        files = (deb_files if kind == "deb" else rpm_files)(read(name))
        if files.get("/usr/bin/whale") != read(program):
            problems.append(f"{name}: 里面的程序与 {program} 不一致")
        if files.get("/usr/lib/whalebridge/managed") != f"{kind}\n".encode():
            problems.append(f"{name}: 缺少包管理器标记")
        if "/usr/lib/systemd/system/whalebridge.service" not in files:
            problems.append(f"{name}: 缺少 systemd 服务")
    for name in windows_packages(version):
        if not read(name).startswith(b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1"):
            problems.append(f"{name}: 不是 Windows Installer 包")
    listed = json.loads(read(bill_of_materials(version)))
    if listed.get("bomFormat") != "CycloneDX" or not listed.get("components"):
        problems.append(f"{bill_of_materials(version)}: 不是 CycloneDX 物料清单")
    else:
        kinds = {str(part.get("purl", "")).split("/")[0] for part in listed["components"]}
        # The program is Go, and the pages inside it are built from npm packages: both are in it.
        problems += [f"{bill_of_materials(version)}: 没有列出{what}" for kind, what in
                     (("pkg:golang", " Go 模块"), ("pkg:npm", "网页的 npm 依赖")) if kind not in kinds]
    if problems:
        fail("安装包未通过核对", problems)


def verify(tag, directory):
    """Check the complete set of release assets, exactly as they will be uploaded."""
    package = f"whalebridge-{tag}.tar.gz"
    images = {arch: f"whalebridge-docker-linux-{arch}.tar.gz" for arch in ARCHES}
    expected = {"SETUP.md", MANIFEST, FORMULA, package, *BINARIES, *images.values(),
                *linux_packages(tag[1:]), *windows_packages(tag[1:]), bill_of_materials(tag[1:])}
    # The signatures are added where the key is, after everything else has been checked.
    present = {path.name for path in directory.iterdir()} - {SIGNATURE, SUMS_SIGNATURE}
    if present != expected | {"SHA256SUMS"}:
        fail("发布资产清单不符", [f"多余 {name}" for name in sorted(present - expected - {"SHA256SUMS"})]
             + [f"缺少 {name}" for name in sorted((expected | {"SHA256SUMS"}) - present)])
    if any(path.is_symlink() or not path.is_file() for path in directory.iterdir()):
        raise SystemExit("发布资产必须是普通文件")
    # SETUP.md selects its line with awk by the leading "./".
    sums = parse_sums((directory / "SHA256SUMS").read_text(), "./")
    data = {name: (directory / name).read_bytes() for name in expected}
    if sums != {name: sha256(body) for name, body in data.items()}:
        raise SystemExit("发布资产与 SHA256SUMS 不一致")
    files = check_bundle(directory / package)
    for name, source in {"SETUP.md": "SETUP.md", **{name: "dist/" + name for name in BINARIES}}.items():
        if files[source] != data[name]:
            raise SystemExit(f"{name}: 单独下载的文件与安装包内不一致")
    programs = {name: data[name] for name in BINARIES}
    if data[MANIFEST] != manifest(tag[1:], programs):
        raise SystemExit(f"{MANIFEST}: 与六个程序文件或版本号不一致，自动更新会拒绝它")
    if data[FORMULA] != formula(tag, programs).encode():
        raise SystemExit(f"{FORMULA}: 与发布文件不一致")
    signature = directory / SIGNATURE
    if signature.exists() and not re.fullmatch(r"[A-Za-z0-9+/]{86}==\n", signature.read_text()):
        raise SystemExit(f"{SIGNATURE}: 不是 Ed25519 签名的 base64 文本")
    signature = directory / SUMS_SIGNATURE
    if signature.exists() and not re.fullmatch(
            r"-----BEGIN SSH SIGNATURE-----\n(?:[A-Za-z0-9+/=]{1,70}\n)+-----END SSH SIGNATURE-----\n", signature.read_text()):
        raise SystemExit(f"{SUMS_SIGNATURE}: 不是 OpenSSH 签名")
    check_packages(tag[1:], data.__getitem__)
    for arch, name in images.items():
        check_image(directory / name, tag[1:], {arch: sums[f"whalebridge-linux-{arch}"]}, f"whalebridge:{tag[1:]}-{arch}")
    signed = "，清单已签名" if (directory / SIGNATURE).exists() else "，清单尚未签名"
    print(f"{directory}: {len(present)} 个发布资产核对通过{signed}")


def notes(tag):
    """RELEASE.md, plus the matching CHANGELOG.md section once such a file exists."""
    text = Path("RELEASE.md").read_text(encoding="utf-8").strip()
    changelog = Path("CHANGELOG.md")
    if changelog.is_file():
        found = re.search(rf"(?ms)^## +\[?v?{re.escape(tag[1:])}(?![\w.]|-\w).*?$(.*?)(?=^## |^\[[^\]]+\]: |\Z)",
                          changelog.read_text(encoding="utf-8"))
        if found and found[1].strip():
            text += f"\n\n## {tag} 变更记录\n\n{found[1].strip()}"
        else:
            print(f"CHANGELOG.md 没有 {tag} 的内容，仅使用 RELEASE.md", file=sys.stderr)
    print(text)


def main():
    parser = argparse.ArgumentParser(description="审计、打包和核对发布资产")
    sub = parser.add_subparsers(dest="action", required=True)
    commands = {name: sub.add_parser(name, help=text) for name, text in {
        "version": "输出源码版本号",
        "audit": "检查文件白名单、内容和版本引用；给出标签时还要求工作区干净",
        "bundle": "生成 .release 下的完整安装包",
        "image": "审计镜像归档，与 dist 中的程序比对",
        "verify": "核对整个发布目录",
        "notes": "输出发布说明",
        "signers": "输出程序内置的发布签名公钥，每行一个",
        "formula": "按发布目录里的程序生成 Homebrew 公式",
        "materials": "把 Go 模块和网页依赖的两份 CycloneDX 清单合成一份，输出到标准输出",
        "notice": "核对 NOTICE 与依赖的版本一致；给出构建好的网页目录时，连同页面里带着的第三方代码一起核对",
    }.items()}
    commands["notice"].add_argument("pages", type=Path, nargs="?")
    for name in ("modules", "packages", "version"):
        commands["materials"].add_argument(name)
    commands["audit"].add_argument("tag", nargs="?")
    for name in ("audit", "bundle"):
        commands[name].add_argument("--allow-dirty", action="store_true", help="仅供演练")
    commands["image"].add_argument("archive", type=Path)
    for name in ("bundle", "verify", "notes", "formula"):
        commands[name].add_argument("tag")
    for name in ("verify", "formula"):
        commands[name].add_argument("directory", type=Path, nargs="?", default=Path(".release"))
    args = parser.parse_args()
    if getattr(args, "tag", None) is not None and not re.fullmatch("v" + RELEASE, args.tag):
        raise SystemExit(f"标签必须是 v主.次.修订 或 v主.次.修订-rc.N，收到 {args.tag!r}")
    if args.action == "version":
        print(source_version())
    elif args.action == "audit":
        files = releasable(args.tag, args.allow_dirty or args.tag is None)
        print(f"{len(files)} 个已跟踪文件符合发布规则，版本引用统一为 {source_version()}")
    elif args.action == "bundle":
        bundle(args.tag, args.allow_dirty)
    elif args.action == "image":
        check_image(args.archive, source_version(),
                    {arch: sha256(Path(f"dist/whalebridge-linux-{arch}").read_bytes()) for arch in ARCHES})
        print(f"{args.archive}: 镜像内容、身份、标签与架构核对通过")
    elif args.action == "verify":
        verify(args.tag, args.directory)
    elif args.action == "signers":
        print("\n".join(signers()))
    elif args.action == "formula":
        sys.stdout.write(formula(args.tag, {name: (args.directory / name).read_bytes() for name in BINARIES}))
    elif args.action == "materials":
        sys.stdout.write(materials(args.modules, args.packages, args.version))
    elif args.action == "notice":
        check_notice(args.pages)
        print("NOTICE 与依赖的版本一致" + ("，页面里带着的第三方代码都已写明" if args.pages else ""))
    else:
        notes(args.tag)


if __name__ == "__main__":
    try:
        main()
    except (OSError, subprocess.CalledProcessError, tarfile.TarError) as err:
        raise SystemExit(f"打包检查失败：{err}") from None
