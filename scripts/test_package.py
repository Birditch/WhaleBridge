"""Offline tests for package.py. Every repository, binary, key and image here is synthetic."""
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).parent))
import package

TAG = "v1.2.3"
HEADER, BODY = "-----BEGIN {}PRIVATE KEY-----", "MC4CAQAwBQYDK2VwBCIEI" + "A" * 43
KEY = HEADER.format("") + "\n" + BODY
# When started by a git hook, GIT_DIR would point these commands at the real repository.
ENV = {key: value for key, value in os.environ.items() if not key.startswith("GIT_") and key != "SOURCE_DATE_EPOCH"}
ENV |= {"GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1", "PYTHONUTF8": "1"}
FILES = {
    ".gitignore": "/dist/\n/.release/\n", ".dockerignore": "**\n", "Dockerfile": "FROM scratch\n",
    "README.md": "# 示例\n", "README.en.md": "# Example\n", "docs/en/guide.md": "# Guide\n", "RELEASE.md": "## 鲸桥\n\n说明\n",
    "SETUP.md": "以稳定版本 v1.2.3 为例\ntag=v1.2.3\n导入 whalebridge:1.2.3-arm64\n", "LICENSE": "条款\n", "NOTICE": "声明\n",
    "SECURITY.md": "当前为 v1.2.3\n", ".github/CODEOWNERS": "* @x\n", ".github/ISSUE_TEMPLATE/bug_report.yml": "", "compose.yaml": "image: whalebridge:1.2.3\n",
    "go.mod": "module x\n", "go.sum": "", "cmd/whale/main.go": "package main\n",
    "internal/version/version.go": 'package version\n\nvar Current = "1.2.3"\n',
    "deploy/volume/.keep": "", "deploy/whalebridge@.service": "[Unit]\n",
    "docs/results/ok.json": '{"relay": "127.0.0.1", "subnet": "10.254.9.0/29", "go": "1.27.5"}\n',
    "docs/results/SHA256SUMS": "", "bench/load/main.go": "package main\n", "bench/load/go.mod": "module y\n",
    "bench/load/Dockerfile": "FROM scratch\n", "bench/load/compose.yaml": "", "bench/load/.gitignore": "/raw/\n",
    "packaging/README.md": "", "packaging/nfpm.yaml": "", "packaging/tools.Dockerfile": "", "packaging/copyright": "",
    "packaging/systemd/whalebridge.service": "", "packaging/scripts/postinstall.sh": "", "packaging/windows/whalebridge.wxs": "",
    "packaging/scoop/whalebridge.json": "",
    "scripts/setup.py": "", "scripts/demo.py": "", "scripts/compose_smoke.py": "", "scripts/build.sh": "#!/bin/sh\n",
}


def executable(target):
    """The smallest header that identifies a platform, padded to be unique per target."""
    goos, arch = target.split("-")
    if goos == "linux":
        head = b"\x7fELF" + bytes(14) + {"amd64": b"\x3e\0", "arm64": b"\xb7\0"}[arch]
    elif goos == "darwin":
        head = b"\xcf\xfa\xed\xfe" + {"amd64": b"\x07\0\0\x01", "arm64": b"\x0c\0\0\x01"}[arch]
    else:
        head = b"MZ" + bytes(58) + b"\x40\0\0\0" + b"PE\0\0" + {"amd64": b"\x64\x86", "arm64": b"\x64\xaa"}[arch]
    return head + target.encode() + package.pages_mark("1.2.3")


def write_image(path, arch, tag="whalebridge:1.2.3-{}", files=(), padding=b"", **changes):
    """A docker archive with the layout BuildKit exports. Padding breaks the digest of its layer."""
    blobs = {}

    def put(data):
        digest = hashlib.sha256(data).hexdigest()
        blobs[f"blobs/sha256/{digest}"] = data
        return {"digest": "sha256:" + digest}
    layer = io.BytesIO()
    with tarfile.open(fileobj=layer, mode="w") as content:
        for name, owner, mode, data in (("data/", 65532, 0o755, None), ("data/.keep", 65532, 0o644, b""),
                                        ("whale", 0, 0o555, executable("linux-" + arch)), *files):
            info = tarfile.TarInfo(name)
            info.type = tarfile.DIRTYPE if data is None else tarfile.REGTYPE
            info.uid = info.gid = owner
            info.mode, info.size = mode, len(data or b"")
            content.addfile(info, io.BytesIO(data or b""))
    run = {"User": "65532:65532", "Entrypoint": ["/whale"], "Env": ["PATH=/bin"],
           "Labels": {"org.opencontainers.image.version": "1.2.3"}} | changes
    config = put(json.dumps({"architecture": arch, "os": "linux", "config": run}).encode())
    content = put(layer.getvalue())
    manifest = put(json.dumps({"config": config, "layers": [content]}).encode())
    blobs["blobs/" + content["digest"].replace(":", "/")] += padding
    blobs["index.json"] = json.dumps({"manifests": [manifest]}).encode()
    blobs["manifest.json"] = json.dumps([{"RepoTags": [tag.format(arch)]}]).encode()
    with tarfile.open(path, "w:gz") as archive:
        for name, data in blobs.items():
            info = tarfile.TarInfo(name)
            info.size = len(data)
            archive.addfile(info, io.BytesIO(data))


def write_packages(directory, programs, marker=None):
    """The packages of a release, reduced to what the check reads."""
    for name, program in package.linux_packages("1.2.3").items():
        kind = name.rsplit(".", 1)[1]
        files = {"usr/bin/whale": programs[program], "usr/lib/whalebridge/managed": (marker or kind).encode() + b"\n",
                 "usr/lib/systemd/system/whalebridge.service": b"[Unit]\n"}
        if kind == "deb":
            data = io.BytesIO()
            with tarfile.open(fileobj=data, mode="w:gz") as archive:
                for path, body in files.items():
                    info = tarfile.TarInfo("./" + path)
                    info.size = len(body)
                    archive.addfile(info, io.BytesIO(body))
            built = b"!<arch>\n"
            for member, body in (("debian-binary", b"2.0\n"), ("control.tar.gz", b"odd"), ("data.tar.gz", data.getvalue())):
                built += f"{member:<16}{0:<12}{0:<6}{0:<6}{'100644':<8}{len(body):<10}`\n".encode() + body + b"\n" * (len(body) % 2)
        else:
            payload = b""
            for path, body in {**files, "TRAILER!!!": b""}.items():
                named = ("./" + path if body else path).encode() + b"\0"
                fields = (1, 0o100755, 0, 0, 1, 0, len(body), 0, 0, 0, 0, len(named), 0)
                payload += b"070701" + "".join(f"{value:08x}" for value in fields).encode() + named
                payload += bytes(-len(payload) % 4) + body
                payload += bytes(-len(payload) % 4)
            header = b"\x8e\xad\xe8\x01" + bytes(4)
            built = b"\xed\xab\xee\xdb" + bytes(92)
            built += header + (1).to_bytes(4, "big") + (5).to_bytes(4, "big") + bytes(16 + 5)
            built += bytes(-len(built) % 8) + header + (2).to_bytes(4, "big") + (3).to_bytes(4, "big") + bytes(32 + 3)
            built += package.gzip.compress(payload)
        (directory / name).write_bytes(built)
    for name in package.windows_packages("1.2.3"):
        (directory / name).write_bytes(b"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1" + bytes(504))
    (directory / package.bill_of_materials("1.2.3")).write_text(json.dumps({"bomFormat": "CycloneDX", "components": [
        {"purl": "pkg:golang/golang.org/x/sys@v0.1.0"}, {"purl": "pkg:npm/next@16.0.0"}]}))


class PackageTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve() / "repo"
        self.write(FILES)
        for args in (["init", "-q"], ["add", "-A"], ["commit", "-qm", "fixture"]):
            self.git(*args)
        (self.root / ".release").mkdir()
        (self.root / "dist").mkdir()
        for name, target in package.BINARIES.items():
            (self.root / "dist" / name).write_bytes(executable(target))
        self.sums("dist", package.BINARIES)

    def write(self, files):
        for name, data in files.items():
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(data if isinstance(data, bytes) else data.encode())

    def git(self, *args):
        subprocess.run(["git", "-c", "user.name=test", "-c", "user.email=test@example.invalid", *args],
                       cwd=self.root, env=ENV, check=True, stdout=subprocess.DEVNULL)

    def sums(self, directory, names, prefix=""):
        (self.root / directory / "SHA256SUMS").write_text("".join(
            f"{hashlib.sha256((self.root / directory / name).read_bytes()).hexdigest()}  {prefix}{name}\n"
            for name in sorted(names)))

    def run_script(self, *args, ok=True):
        done = subprocess.run([sys.executable, package.__file__, *args], cwd=self.root, env=ENV,
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT, encoding="utf-8", check=False)
        self.assertEqual(done.returncode == 0, ok, done.stdout)
        self.assertNotIn("Traceback", done.stdout)
        return done.stdout

    def bundle(self):
        self.run_script("bundle", TAG)
        return self.root / ".release" / f"whalebridge-{TAG}.tar.gz"

    def test_bundle_is_complete_and_reproducible(self):
        first = self.bundle().read_bytes()
        with tarfile.open(fileobj=io.BytesIO(first)) as archive:
            self.assertEqual(archive.getnames(), sorted({*FILES, *package.DIST}))
            self.assertEqual({info.mode for info in archive}, {0o644, 0o755})
        self.run_script("bundle", TAG, ok=False)  # never overwrites
        (self.root / ".release" / f"whalebridge-{TAG}.tar.gz").unlink()
        for path in self.root.rglob("*.md"):
            os.utime(path, (1, 1))
            path.chmod(0o600)
        self.assertEqual(self.bundle().read_bytes(), first)

    def test_unexpected_paths_are_all_reported(self):
        denied = ["revtcp-WhaleBridge-1/README.md", "Private/notes.md", ".omc/state.md", "dist/extra.md", ".release/x.md",
                  "kit/relay/ca.md", "docs/offline/a.md", "docs/bridge.yaml", ".env", "deploy/.env.production",
                  "deploy/relay.local.yaml", "docs/identity.key", "docs/ca.crt", "docs/ca.PEM", "deploy/admin.token",
                  "docs/id_ed25519", "state.db", "docs/management.db-wal", "docs/a.sqlite3", "cover.out", "x.test",
                  "bench/load/cpu.prof", "bench/load/raw/report.md", "bench/.work/a/main.go", "bench/load/bridge.yaml",
                  "docs/results/run.log", "scripts/__pycache__/x.pyc", "tool.exe", "backup.tar.gz",
                  "packaging/repo.key", "packaging/windows/whale.exe", "packaging/windows/whalebridge.msi"]
        unlisted = ["bench/load/load", "bench/load/result.json", "docs/results/chart.svg", "docs/results/run.csv",
                    "notes.txt", "scripts/deep/x.py", "packaging/notes.txt", "packaging/scripts/x.py", "packaging/deep/er/x.yaml",
                    "packaging/whalebridge.deb", "other.ps1", "README.fr.md", "SETUP.en.md"]
        bad = [*denied, *unlisted, "docs/with space.md", "docs/说明.md"]
        # DENY must name its reason by itself: it is the safety net for a wider ALLOW.
        self.assertEqual([name for name in denied if "白名单" in (package.path_problem(name) or "白名单")], [])
        self.assertEqual([name for name in unlisted if "白名单" not in (package.path_problem(name) or "")], [])
        self.write(dict.fromkeys(bad, "x"))
        self.git("add", "-f", "-A")
        output = self.run_script("audit", ok=False)
        for name in bad:
            self.assertIn(f"\n  {name}: ", output)
        self.run_script("bundle", TAG, "--allow-dirty", ok=False)

    def test_new_files_are_audited_before_they_are_committed(self):
        self.write({"docs/note.txt": "x"})
        self.assertIn("docs/note.txt", self.run_script("audit", ok=False))

    def test_links_and_submodules_are_rejected(self):
        (self.root / "docs" / "link.md").symlink_to("/etc/hosts")
        self.git("add", "-A")
        self.git("update-index", "--add", "--cacheinfo", "160000," + "1" * 40 + ",bench/sub")
        output = self.run_script("audit", ok=False)
        self.assertIn("docs/link.md: 符号链接或子模块", output)
        self.assertIn("bench/sub: 符号链接或子模块", output)

    def test_unresolved_conflicts_are_rejected(self):
        self.git("checkout", "-qb", "side")
        self.write({"README.md": "a\n"})
        self.git("commit", "-qam", "side")
        self.git("checkout", "-q", "-")
        self.write({"README.md": "b\n"})
        self.git("commit", "-qam", "main")
        with self.assertRaises(subprocess.CalledProcessError):
            self.git("merge", "-q", "side")
        self.assertIn("README.md: 存在未解决的合并冲突", self.run_script("audit", ok=False))

    def test_directory_replaced_by_link_is_rejected(self):
        shutil.move(self.root / "scripts", self.root.parent / "elsewhere")
        (self.root / "scripts").symlink_to(self.root.parent / "elsewhere")
        self.assertIn("scripts/setup.py: 工作区中缺失，或经过符号链接", self.run_script("audit", ok=False))

    def test_private_content_is_rejected(self):
        for name, data in {
            "README.md": KEY, "main.go": f'key := "{HEADER.format("EC ")}\\n" +\n\t"{BODY}\\n"',
            "deploy/x.yaml": f"key: |\n    {HEADER.format('OPENSSH ')}\n    {BODY}\n",
            "docs/h.md": HEADER.format("RSA ") + "\nProc-Type: 4,ENCRYPTED\nDEK-Info: AES-128-CBC," + "0F" * 16 + "\n\n" + BODY,
            "docs/results/h.json": json.dumps({"log": KEY}), "docs/a.md": "ghp_" + "a" * 36, "docs/b.md": "orca://pair?code=" + "A1b2" * 8,
            "docs/c.md": "Authorization: Basic " + "YWRtaW46" * 3, "docs/d.md": b"\xff\xfe", "docs/e.md": "a\0b",
            "docs/f.md": "x" * (package.MAX_SIZE + 1), "docs/g.png": "not a picture", "docs/i.md": "AKIA" + "A1B2" * 4,
            "docs/results/a.json": '{"cwd": "/Users/alice/lab"}', "docs/results/b.txt": "C:\\Users\\alice",
            "docs/results/c.txt": "peer 8.8.8.8.", "docs/results/d.txt": "tailnet 100.101.102.103",
            "docs/results/e.json": "{", "docs/results/f.txt": "-----BEGIN CERTIFICATE-----",
            "docs/results/g.md": "alice@example.com",
            "docs/results/hw.json": '{"host": {"cpu": "Apple M6", "memory_gib": 32.0}}',
            "docs/results/kern.json": '{"kernel": "Linux version 6.8.0-117-generic"}',
        }.items():
            with self.subTest(name=name):
                self.assertIsNone(package.path_problem(name))
                self.assertIsNotNone(package.content_problem(name, data if isinstance(data, bytes) else data.encode()))
        for harmless in ("粘贴 `orca://pair?...` 完整链接", f'assertNotIn("{HEADER.format("")}", output)\n'):
            self.assertIsNone(package.content_problem("docs/a.md", harmless.encode()))
        self.write({"README.md": KEY})
        self.assertIn("README.md: 含有私钥", self.run_script("audit", ok=False))

    def test_variables_are_not_read_together_with_what_follows(self):
        # What the /bin/sh of macOS makes of these in a UTF-8 locale is tested with the real
        # shells in test_install.py. Here: every script is held to the rule.
        for name, text in {
            "install.sh": 'say "正在下载 $version（$file）"\n', "scripts/x.sh": 'echo "缺少 $program，请先构建"\n',
            "packaging/scripts/postinstall.sh": '#!/bin/sh\necho "已安装到 $dir。"\n',
            ".github/workflows/ci.yml": 'run: echo "版本 $VERSION。"\n', "install.ps1": 'Write-Host "$file的版本"\n',
        }.items():
            with self.subTest(name=name):
                self.assertIn("后面紧跟非 ASCII 字符", package.content_problem(name, text.encode()))
        for name, text in {
            "install.sh": 'say "正在下载 ${version}（${file}）；参数 $1。共 $# 个，$version 是版本，$HOME/bin"\n',
            "install.ps1": 'Write-Host "已安装 $target，版本 $number（$file）"\n',  # punctuation is no part of a name there
            "docs/guide.md": 'echo "版本 $version。"\n', "scripts/x.py": 'print("$version。")\n',
        }.items():
            with self.subTest(name=name):
                self.assertIsNone(package.content_problem(name, text.encode()))

    def test_bundle_requires_a_clean_tree(self):
        self.write({"extra.go": "package main\n"})
        self.run_script("audit")
        self.assertIn("未提交", self.run_script("audit", TAG, ok=False))
        self.assertIn("未提交", self.run_script("bundle", TAG, ok=False))
        self.run_script("bundle", TAG, "--allow-dirty")
        with tarfile.open(self.root / ".release" / f"whalebridge-{TAG}.tar.gz") as archive:
            self.assertNotIn("extra.go", archive.getnames())

    def test_binaries_must_match_checksums_and_platform(self):
        path = self.root / "dist" / "whalebridge-linux-amd64"
        original = path.read_bytes()
        path.write_bytes(original + b"x")
        self.assertIn("校验和不符", self.run_script("bundle", TAG, ok=False))
        path.write_bytes(executable("linux-arm64"))
        self.sums("dist", package.BINARIES)
        self.assertIn("文件头不是 linux-amd64", self.run_script("bundle", TAG, ok=False))
        path.unlink()
        path.symlink_to("whalebridge-linux-arm64")
        self.assertIn("不是普通文件", self.run_script("bundle", TAG, ok=False))
        path.unlink()
        path.write_bytes(original)
        self.sums("dist", [name for name in package.BINARIES if "windows" not in name])
        self.assertIn("六个平台", self.run_script("bundle", TAG, ok=False))

    def test_programs_must_carry_the_pages_of_this_version(self):
        path = self.root / "dist" / "whalebridge-darwin-arm64"
        # Compiled before web/ was built: everything else about it is right.
        for pages in (b"", package.pages_mark("1.2.2")):
            with self.subTest(pages=pages):
                path.write_bytes(executable("darwin-arm64").replace(package.pages_mark("1.2.3"), pages))
                self.sums("dist", package.BINARIES)
                self.assertIn("whalebridge-darwin-arm64: 没有带上 1.2.3 的网页", self.run_script("bundle", TAG, ok=False))
        path.write_bytes(executable("darwin-arm64"))
        self.sums("dist", package.BINARIES)
        archive = self.bundle()
        # The finished archive is judged by the version it contains, not by the tree it came from.
        with tarfile.open(archive) as source:
            good = [(info, source.extractfile(info).read()) for info in source]
        crafted = self.root / "crafted.tar.gz"
        for change, expected in ((b'var Current = "1.2.4"', "没有带上 1.2.4 的网页"), (b"var Other = 1", "读不出版本号")):
            with tarfile.open(crafted, "w:gz") as target:
                for info, data in good:
                    if info.name == package.VERSION_FILE:
                        data = data.replace(b'var Current = "1.2.3"', change)
                    info.size = len(data)
                    target.addfile(info, io.BytesIO(data))
            with self.subTest(change=change), self.assertRaises(SystemExit) as caught:
                package.check_bundle(crafted)
            self.assertIn(expected, str(caught.exception))

    def test_materials_list_the_modules_and_what_the_pages_are_built_from(self):
        modules = {"bomFormat": "CycloneDX", "specVersion": "1.6", "serialNumber": "urn:uuid:1", "metadata": {
            "timestamp": "2026-01-01T00:00:00Z", "component": {"bom-ref": "pkg:golang/whalebridge@v0.0.0", "name": "whalebridge", "version": "v0.0.0"}},
            "components": [{"bom-ref": "pkg:golang/golang.org/x/sys@v0.1.0", "purl": "pkg:golang/golang.org/x/sys@v0.1.0"}],
            "dependencies": [{"ref": "pkg:golang/whalebridge@v0.0.0", "dependsOn": ["pkg:golang/golang.org/x/sys@v0.1.0"]}]}
        packages = {"bomFormat": "CycloneDX", "serialNumber": "urn:uuid:2", "metadata": {
            "timestamp": "2026-01-02T00:00:00Z", "component": {"bom-ref": "whalebridge-web@1.2.3", "name": "web", "purl": "pkg:npm/whalebridge-web@1.2.3"}},
            "components": [{"bom-ref": "react@19.0.0", "purl": "pkg:npm/react@19.0.0"}, {"bom-ref": "next@16.0.0", "purl": "pkg:npm/next@16.0.0"}],
            "dependencies": [{"ref": "whalebridge-web@1.2.3", "dependsOn": ["react@19.0.0", "next@16.0.0"]}, {"ref": "next@16.0.0", "dependsOn": ["react@19.0.0"]}]}
        self.write({"modules.json": json.dumps(modules), "packages.json": json.dumps(packages)})
        text = self.run_script("materials", "modules.json", "packages.json", "1.2.3")
        self.assertEqual(text, self.run_script("materials", "modules.json", "packages.json", "1.2.3"))
        made = json.loads(text)
        self.assertNotIn("serialNumber", made)
        self.assertNotIn("timestamp", made["metadata"])
        self.assertEqual(made["metadata"]["component"]["version"], "1.2.3")
        self.assertEqual([part["bom-ref"] for part in made["components"]],
                         ["pkg:golang/golang.org/x/sys@v0.1.0", "next@16.0.0", "react@19.0.0", "whalebridge-web@1.2.3"])
        rows = {row["ref"]: row.get("dependsOn") for row in made["dependencies"]}
        self.assertEqual(rows["pkg:golang/whalebridge@v0.0.0"], ["pkg:golang/golang.org/x/sys@v0.1.0", "whalebridge-web@1.2.3"])
        self.assertEqual(rows["whalebridge-web@1.2.3"], ["next@16.0.0", "react@19.0.0"])
        self.assertEqual(rows["next@16.0.0"], ["react@19.0.0"])
        self.write({"packages.json": "{}"})
        self.assertIn("CycloneDX", self.run_script("materials", "modules.json", "packages.json", "1.2.3", ok=False))

    def test_versions_must_agree(self):
        for tag in ("1.2.3", "v1.2", "v01.2.3", "v1.2.3-rc1", "v1.2.3-rc.0", "v1.2.3-rc.01", "v1.2.3-beta.1", "v1.2.3-rc.1\n",
                    "v1.2.3\n", "latest"):
            with self.subTest(tag=tag):
                self.assertIn("标签必须是", self.run_script("audit", tag, ok=False))
        self.assertIn("标签为 v1.2.4", self.run_script("audit", "v1.2.4", ok=False))
        self.assertIn("标签为 v1.2.4-rc.1", self.run_script("audit", "v1.2.4-rc.1", ok=False))
        self.run_script("audit", TAG)
        self.run_script("audit", TAG + "-rc.1")  # a candidate for the version in the source
        self.write({"compose.yaml": "image: whalebridge:1.2.2\n", "SECURITY.md": "1.2.x，当前为 v1.2.0\n",
                    "SETUP.md": "以稳定版本 v1.1.0 为例\n  tag=v1.2.1\nwhalebridge:1.2.0-arm64\n"})
        output = self.run_script("audit", ok=False)
        for text in ("compose.yaml: 仍引用 1.2.2", "SECURITY.md: 仍引用 1.2.0", "SETUP.md: 仍引用 1.1.0",
                     "SETUP.md: 仍引用 1.2.1", "离线镜像示例仍为 1.2.0"):
            self.assertIn(text, output)
        # The pages are built under the version of their own package, which must be this one.
        # The versions of what they depend on are none of this check's business.
        lock = '{"name": "whalebridge-web",\n  "version": "%s",\n  "packages": {"node_modules/next": {"version": "16.0.0"}}}\n'
        self.write({"compose.yaml": "image: whalebridge:1.2.3\n", "SECURITY.md": "", "SETUP.md": "", "NOTICE": "next 16.0.0\n",
                    "web/package.json": '{"name": "whalebridge-web",\n  "version": "1.2.3"}\n', "web/package-lock.json": lock % "1.2.3"})
        self.run_script("audit")
        self.write({"web/package.json": '{"name": "whalebridge-web",\n  "version": "1.2.2"}\n', "web/package-lock.json": lock % "1.2.1"})
        output = self.run_script("audit", ok=False)
        for text in ("web/package.json: 仍引用 1.2.2", "web/package-lock.json: 仍引用 1.2.1"):
            self.assertIn(text, output)
        self.assertNotIn("16.0.0", output)

    def test_notice_names_what_is_distributed(self):
        notice = ("WhaleBridge\nCopyright 2026 Someone and contributors\n\n"
                  "example.org/a v1.0.0\n  License: MIT\n  Copyright 2020 A\n\n"
                  "example.org/b v0.2.0 (Linux builds)\n  License: MIT\n\n"
                  "next 16.0.0\n  License: MIT\n    React, React DOM and Scheduler 19.0.0-canary-1, MIT\n    core-js 3.1.0, MIT\n\n"
                  "@scope/helper 0.5.0\n  License: Apache-2.0\n  Copyright 2024 Helper contributors.\n")
        module = "module x\n\nrequire example.org/a v1.0.0\n\nrequire (\n\texample.org/b v0.2.0 // indirect\n)\n"
        lock = {"packages": {"": {"name": "whalebridge-web"}, "node_modules/next": {"version": "16.0.0"},
                             "node_modules/@scope/helper": {"version": "0.5.0"}, "node_modules/tool": {"version": "1.0.0"}}}
        react = b'x={rendererPackageName:"react-dom",reconcilerVersion:"19.0.0-canary-1"};'
        polyfills = 'y.push({version:"3.1.0",mode:"global",copyright:"\u00a9 2014-2024 Denis Pushkarev (zloirock.ru)"})'.encode()
        self.write({"NOTICE": notice, "go.mod": module, "web/package-lock.json": json.dumps(lock),
                    "dist/pages/_next/a.js": react, "dist/pages/_next/static/b.js": polyfills})
        self.run_script("audit")
        self.assertIn("都已写明", self.run_script("notice", "dist/pages"))
        for name, change, expected in (
                ("go.mod", ("example.org/a v1.0.0", "example.org/a v1.1.0"), "NOTICE: example.org/a 写的是 v1.0.0，go.mod 里是 v1.1.0"),
                ("go.mod", ("\texample.org/b v0.2.0 // indirect\n", ""), "NOTICE: example.org/b 已不在 go.mod 里"),
                ("go.mod", (")\n", "\texample.org/c v3.0.0\n)\n"), "NOTICE: 没有列出 example.org/c v3.0.0（go.mod）"),
                ("web/package-lock.json", ('"16.0.0"', '"16.0.1"'), "NOTICE: next 写的是 16.0.0，web/package-lock.json 里是 16.0.1"),
                ("web/package-lock.json", ('"node_modules/@scope/helper"', '"node_modules/@scope/other"'),
                 "NOTICE: @scope/helper 已不在 web/package-lock.json 里"),
                ("NOTICE", ("next 16.0.0\n", "Next.js\n"), "NOTICE: 没有列出 next 16.0.0（web/package-lock.json）")):
            with self.subTest(expected=expected):
                path = self.root / name
                before = path.read_text(encoding="utf-8")
                self.assertIn(change[0], before)
                path.write_text(before.replace(*change), encoding="utf-8")
                self.assertIn(expected, self.run_script("audit", ok=False))
                path.write_text(before, encoding="utf-8")
        # What a build of the pages brought along is read from the built files.
        self.write({"dist/pages/_next/a.js": react.replace(b"canary-1", b"canary-2")})
        self.assertIn("NOTICE: 页面里带着 React, React DOM and Scheduler 19.0.0-canary-2，没有写明", self.run_script("notice", "dist/pages", ok=False))
        self.write({"dist/pages/_next/a.js": react, "dist/pages/_next/static/b.js": polyfills.replace(b"3.1.0", b"3.2.0")})
        self.assertIn("NOTICE: 页面里带着 core-js 3.2.0，没有写明", self.run_script("notice", "dist/pages", ok=False))
        # A build in which a version can no longer be told is a failure, not a pass.
        self.write({"dist/pages/_next/static/b.js": b"nothing"})
        self.assertIn("认不出页面里带着的 core-js 是哪一版", self.run_script("notice", "dist/pages", ok=False))

    def test_finished_archive_is_audited_independently(self):
        with tarfile.open(self.bundle()) as archive:
            good = [(info, archive.extractfile(info).read()) for info in archive]
        link = tarfile.TarInfo("docs/link.md")
        link.type, link.linkname = tarfile.SYMTYPE, "/etc/passwd"
        cases = {"identity.key": [(tarfile.TarInfo("kit/relay/identity.key"), b"")],
                 "../evil.go": [(tarfile.TarInfo("../evil.go"), b"")], "/etc/evil.go": [(tarfile.TarInfo("/etc/evil.go"), b"")],
                 "dist/extra": [(tarfile.TarInfo("dist/extra"), b"")], "docs/link.md": [(link, b"")],
                 "重名": [(tarfile.TarInfo("readme.md"), b"")]}
        path = self.root / "crafted.tar.gz"

        def craft(entries):
            with tarfile.open(path, "w:gz") as archive:
                for info, data in entries:
                    info.size = len(data)
                    archive.addfile(info, io.BytesIO(data))
        for expected, extra in cases.items():
            for info, _ in extra:
                info.mtime = good[0][0].mtime
            craft(sorted([*good, *extra], key=lambda entry: entry[0].name))
            with self.subTest(expected), self.assertRaises(SystemExit) as caught:
                package.check_bundle(path)
            self.assertIn(expected, str(caught.exception))
        craft([entry for entry in good if entry[0].name not in ("LICENSE", "SETUP.md")])
        with self.assertRaisesRegex(SystemExit, "LICENSE: 缺失\n  SETUP.md: 缺失"):
            package.check_bundle(path)
        craft(reversed(good))
        with self.assertRaisesRegex(SystemExit, "条目未排序"):
            package.check_bundle(path)
        good[0][0].mode = 0o4755
        craft(good)
        with self.assertRaisesRegex(SystemExit, "权限或属主未归一"):
            package.check_bundle(path)

    def test_image_must_contain_only_the_released_program(self):
        path = self.root / "image.tar.gz"
        digests = {"arm64": hashlib.sha256(executable("linux-arm64")).hexdigest()}
        write_image(path, "arm64")
        package.check_image(path, "1.2.3", digests, "whalebridge:1.2.3-arm64")
        for changes in ({"User": "0:0"}, {"Env": ["TOKEN=x"]}, {"Entrypoint": ["/bin/sh"]}, {"Labels": {}},
                        {"tag": "whalebridge:latest"}, {"files": [("etc/whalebridge/identity.key", 0, 0o600, b"x")]},
                        {"files": [("whale", 0, 0o4755, executable("linux-arm64"))]},
                        {"files": [("whale", 0, 0o555, b"other")]}, {"padding": bytes(512)}):
            write_image(path, "arm64", **changes)
            with self.subTest(changes=changes), self.assertRaises(SystemExit):
                package.check_image(path, "1.2.3", digests, "whalebridge:1.2.3-arm64")
        write_image(path, "arm64")
        with self.assertRaisesRegex(SystemExit, "架构应为"):
            package.check_image(path, "1.2.3", digests | {"amd64": "0" * 64})

    def test_release_directory_is_exact(self):
        self.bundle()
        release = self.root / ".release"
        shutil.copy(self.root / "SETUP.md", release)
        for name in package.BINARIES:
            shutil.copy(self.root / "dist" / name, release)
        for arch in package.ARCHES:
            write_image(release / f"whalebridge-docker-linux-{arch}.tar.gz", arch)
        programs = {name: (release / name).read_bytes() for name in package.BINARIES}
        write_packages(release, programs)
        (release / package.MANIFEST).write_bytes(package.manifest(TAG[1:], programs))
        (release / package.FORMULA).write_text(self.run_script("formula", TAG))
        assets = [path.name for path in release.iterdir()]
        self.sums(".release", assets, "./")
        self.assertIn("20 个发布资产核对通过，清单尚未签名", self.run_script("verify", TAG))
        # The signature arrives last and is not listed: it is checked against the key, not a digest.
        (release / package.SIGNATURE).write_text("A" * 86 + "==\n")
        self.assertIn("20 个发布资产核对通过，清单已签名", self.run_script("verify", TAG))
        (release / package.SIGNATURE).write_text("not a signature\n")
        self.assertIn("不是 Ed25519 签名", self.run_script("verify", TAG, ok=False))
        (release / package.SIGNATURE).unlink()
        (release / package.SUMS_SIGNATURE).write_text("not a signature\n")
        self.assertIn("不是 OpenSSH 签名", self.run_script("verify", TAG, ok=False))
        (release / package.SUMS_SIGNATURE).write_text("-----BEGIN SSH SIGNATURE-----\nU1NIU0lH\n-----END SSH SIGNATURE-----\n")
        self.run_script("verify", TAG)
        # A package that installs anything but the released program is not published.
        for change, expected in (({"whalebridge-linux-amd64": b"x"}, "whalebridge_1.2.3_amd64.deb: 里面的程序"),
                                 ({"whalebridge-linux-arm64": b"x"}, "whalebridge-1.2.3-1.aarch64.rpm: 里面的程序")):
            write_packages(release, programs | change)
            self.sums(".release", assets, "./")
            self.assertIn(expected, self.run_script("verify", TAG, ok=False))
        write_packages(release, programs, marker="msi")
        self.sums(".release", assets, "./")
        self.assertIn("缺少包管理器标记", self.run_script("verify", TAG, ok=False))
        # The bill of materials names both halves of what a program is made of.
        listed = release / package.bill_of_materials("1.2.3")
        for parts, expected in (([{"purl": "pkg:golang/golang.org/x/sys@v0.1.0"}], "没有列出网页的 npm 依赖"),
                                ([{"purl": "pkg:npm/next@16.0.0"}], "没有列出 Go 模块")):
            write_packages(release, programs)
            listed.write_text(json.dumps({"bomFormat": "CycloneDX", "components": parts}))
            self.sums(".release", assets, "./")
            self.assertIn(expected, self.run_script("verify", TAG, ok=False))
        write_packages(release, programs)
        self.sums(".release", assets, "./")
        # A manifest for other programs, or another version, would be refused by every updater.
        for wrong in (package.manifest("1.2.4", programs), package.manifest(TAG[1:], programs | {"whalebridge-linux-amd64": b"x"})):
            (release / package.MANIFEST).write_bytes(wrong)
            self.sums(".release", assets, "./")
            self.assertIn("自动更新会拒绝它", self.run_script("verify", TAG, ok=False))
        (release / package.MANIFEST).write_bytes(package.manifest(TAG[1:], programs))
        (release / package.FORMULA).write_text(self.run_script("formula", TAG).replace("darwin-arm64", "darwin-amd64", 1))
        self.sums(".release", assets, "./")
        self.assertIn("whalebridge.rb: 与发布文件不一致", self.run_script("verify", TAG, ok=False))
        (release / package.FORMULA).write_text(self.run_script("formula", TAG))
        self.sums(".release", assets, "./")
        self.run_script("verify", TAG)
        listing = (release / "SHA256SUMS").read_text()
        (release / "SHA256SUMS").write_text(re.sub(r"(?m)^\w{4}(.*arm64\.tar\.gz)$", r"0000\1", listing))
        self.assertIn("与 SHA256SUMS 不一致", self.run_script("verify", TAG, ok=False))
        self.sums(".release", assets)  # SETUP.md selects "./name"
        self.run_script("verify", TAG, ok=False)
        (release / "whalebridge-linux-amd64").write_bytes(executable("linux-amd64") + b"x")
        self.sums(".release", assets, "./")
        self.assertIn("与安装包内不一致", self.run_script("verify", TAG, ok=False))
        (release / "debug.log").write_text("x")
        self.assertIn("多余 debug.log", self.run_script("verify", TAG, ok=False))

    def test_formula_names_every_platform_and_its_digest(self):
        release = self.root / ".release"
        for name in package.BINARIES:
            shutil.copy(self.root / "dist" / name, release)
        text = self.run_script("formula", TAG)
        for goos in ("darwin", "linux"):
            for arch in package.ARCHES:
                name = f"whalebridge-{goos}-{arch}"
                digest = hashlib.sha256((release / name).read_bytes()).hexdigest()
                self.assertIn(f'/releases/download/{TAG}/{name}"\n      sha256 "{digest}"\n', text)
        self.assertIn('version "1.2.3"', text)
        self.assertIn('bin.install Dir["whalebridge-*"].first => "whale"', text)
        self.assertIn('shell_output("#{bin}/whale version")', text)
        self.assertNotIn("windows", text)
        self.assertNotIn("Orca", text)
        # Homebrew starts the service whether or not anybody has signed in, and starts it again
        # whenever it ends: it has to be the one that waits.
        self.assertIn('run [opt_bin/"whale", "daemon", "--wait"]\n    keep_alive true\n', text)
        for command in ("whale login", "whale service add", "whale stop", "brew services start whalebridge",
                        "whale login --no-service", "whale uninstall"):
            self.assertIn(command, text)

    def test_signers_are_read_from_the_source(self):
        self.write({"internal/agent/update.go": "package agent\n"})
        self.assertIn("internal/agent/update.go 中没有找到", self.run_script("signers", ok=False))
        self.write({"internal/agent/update.go": 'package agent\n\nvar ReleaseKeys = []string{"' + "A" * 43 + '=", "' + "B" * 43 + '="}\n'})
        self.assertEqual(self.run_script("signers"), "A" * 43 + "=\n" + "B" * 43 + "=\n")

    def test_the_key_people_check_with_is_the_one_of_the_program(self):
        line = 'whalebridge-release namespaces="whalebridge-release" ssh-ed25519 {}\n'
        key = "A" * 43 + "="
        self.write({"internal/agent/update.go": f'package agent\n\nvar ReleaseKeys = []string{{"{key}"}}\n',
                    "packaging/allowed_signers": line.format(package.ssh_key(key)), "install.sh": line.format(package.ssh_key(key))})
        self.run_script("audit")
        self.write({"install.sh": line.format(package.ssh_key("B" * 42 + "A="))})
        self.assertIn("install.sh: 发布公钥与 internal/agent/update.go", self.run_script("audit", ok=False))
        self.write({"install.sh": "no key\n"})
        self.assertIn("install.sh: 发布公钥与 internal/agent/update.go", self.run_script("audit", ok=False))
        self.assertEqual(package.ssh_key("W0pNnr7t/dPO/ZMRtpBn9revPPmwTM17Zl053u7vzjU="),
                         "AAAAC3NzaC1lZDI1NTE5AAAAIFtKTZ6+7f3Tzv2TEbaQZ/a3rzz5sEzNe2ZdOd7u7841")

    def test_notes_prefer_the_matching_changelog_section(self):
        self.assertEqual(self.run_script("notes", TAG), FILES["RELEASE.md"])
        for heading in ("## 1.2.3", "## v1.2.3（2026-12-23）", "## [1.2.3] - 2026-12-23"):
            self.write({"CHANGELOG.md": f"# 变更\n\n## 1.2.30\n\n- 不相关\n\n{heading}\n\n### 新增\n\n- 本版\n\n"
                                        "## 1.2.3-rc1\n\n- 预览\n\n[1.2.3]: https://example.invalid\n"})
            with self.subTest(heading=heading):
                self.assertEqual(self.run_script("notes", TAG),
                                 FILES["RELEASE.md"] + "\n## v1.2.3 变更记录\n\n### 新增\n\n- 本版\n")
        self.write({"CHANGELOG.md": "# 变更\n\n## 1.2.2\n\n- 旧版\n"})
        self.assertIn("仅使用 RELEASE.md", self.run_script("notes", TAG))


if __name__ == "__main__":
    unittest.main()
