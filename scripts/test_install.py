"""Offline tests for install.sh as fetched from GitHub. Releases, programs and keys are synthetic.

The mode in which a hub serves the script is tested with a real hub in hubdist_test.go.
"""
import hashlib
import http.server
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile
import threading
import unittest

SCRIPT = Path(__file__).resolve().parents[1] / "install.sh"
SHELLS = [shell for shell in ("sh", "dash", "bash") if shutil.which(shell)]
OS = {"Darwin": "darwin", "Linux": "linux"}.get(platform.system())
ARCH = {"x86_64": "amd64", "amd64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(platform.machine())
BEGIN, END = "# >>> whale (WhaleBridge) >>>", "# <<< whale (WhaleBridge) <<<"
# The locale people have. It matters: with it, the /bin/sh of macOS (bash 3.2) takes the first
# byte of a character that is not ASCII into the name of a variable written right in front of it
# without braces, and what the script says comes out with the variable missing and the text
# broken. In the C locale it does not, so a test without a locale never sees it.
UTF8 = "en_US.UTF-8" if platform.system() == "Darwin" else "C.UTF-8"


def program(version, extra=""):
    return ("#!/bin/sh\n# WhaleBridge\n" + extra + 'if [ "$1" = version ]; then echo "WhaleBridge ' + version
            + ' (test)"; else printf "<%s>" "$@"; echo; fi\n')


class Releases(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        files, latest = self.server.files, self.server.latest
        if self.path == "/latest":
            self.send_response(302)
            self.send_header("Location", f"/tag/{latest}")
            self.end_headers()
            return
        body = b"page" if self.path == f"/tag/{latest}" else files.get(self.path.removeprefix("/download/"))
        self.send_response(404 if body is None else 200)
        self.end_headers()
        self.wfile.write(body or b"")

    do_HEAD = do_GET

    def log_message(self, *_):
        self.server.asked.append(self.path)


@unittest.skipUnless(OS and ARCH and shutil.which("curl"), "安装脚本只用于 macOS 和 Linux")
class InstallTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.home = self.root / "home"
        self.home.mkdir()
        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Releases)
        self.server.files, self.server.latest, self.server.asked = {}, "v0.4.1", []
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.addCleanup(self.server.server_close)
        self.addCleanup(self.server.shutdown)
        self.key = self.newkey("key")
        text = SCRIPT.read_text(encoding="utf-8")
        pinned = next(line for line in text.splitlines() if line.startswith("signers="))
        public = " ".join((self.root / "key.pub").read_text().split()[:2])
        self.script = text.replace(pinned, f"signers='whalebridge-release namespaces=\"whalebridge-release\" {public}'")
        self.default = self.home / ".local" / "bin" / "whale"

    def newkey(self, name):
        subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", self.root / name], check=True)
        return self.root / name

    def release(self, version, body=None, key=None, sums=None, signed=True):
        name = f"whalebridge-{OS}-{ARCH}"
        body = (program(version) if body is None else body).encode()
        listing = sums or f"{'0' * 64}  ./other\n{hashlib.sha256(body).hexdigest()}  ./{name}\n".encode()
        at = f"v{version}/"
        self.server.files |= {at + name: body, at + "SHA256SUMS": listing}
        self.server.files.pop(at + "SHA256SUMS.sig", None)
        if signed:
            self.server.files[at + "SHA256SUMS.sig"] = subprocess.run(
                ["ssh-keygen", "-q", "-Y", "sign", "-f", key or self.key, "-n", "whalebridge-release"],
                input=listing, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True).stdout

    def run_script(self, *args, ok=True, shell="sh", path="/usr/bin:/bin:/usr/sbin:/sbin", script=None, **env):
        done = subprocess.run([shell, "-s", "--", *args], input=script or self.script, encoding="utf-8", check=False,
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT, cwd=self.root,
                              env={"HOME": str(self.home), "PATH": path, "SHELL": "/bin/zsh", "TMPDIR": str(self.root), "LC_ALL": UTF8,
                                   "WHALE_RELEASES": f"http://127.0.0.1:{self.server.server_port}"} | env)
        self.assertEqual(done.returncode == 0, ok, done.stdout)
        for directory in {self.default.parent, self.root}:  # nothing is left behind
            if directory.is_dir():
                self.assertEqual([p.name for p in directory.iterdir() if p.name.startswith((".whale", "tmp."))], [])
        return done.stdout

    def test_every_shell_installs_upgrades_and_is_idempotent(self):
        self.release("0.4.0")
        self.release("0.4.1")
        for shell in SHELLS:
            with self.subTest(shell):
                self.server.latest = "v0.4.0"
                out = self.run_script(shell=shell)
                for text in ("签名：有效", "SHA-256：一致", f"已安装 {self.default}", "WhaleBridge 0.4.0", "whale uninstall", "whale login"):
                    self.assertIn(text, out)
                self.assertEqual(self.default.stat().st_mode & 0o7777, 0o755)
                self.server.asked.clear()
                self.assertIn("已经是最新", self.run_script(shell=shell))
                self.assertFalse([path for path in self.server.asked if "download" in path])
                self.server.latest = "v0.4.1"
                self.assertIn("WhaleBridge 0.4.1", self.run_script(shell=shell))
                self.assertEqual((self.home / ".zshrc").read_text().count(BEGIN), 1)
                self.assertEqual((self.home / ".zshrc").read_text(), f'\n{BEGIN}\nexport PATH="$HOME/.local/bin:$PATH"\n{END}\n')
                shutil.rmtree(self.home / ".local")
                (self.home / ".zshrc").unlink()

    def test_what_it_says_is_whole_in_every_locale(self):
        name = f"whalebridge-{OS}-{ARCH}"
        self.release("0.4.0")
        self.release("0.4.1")
        for shell in SHELLS:
            for locale in (UTF8, "C"):
                with self.subTest(shell=shell, locale=locale):
                    self.server.latest = "v0.4.0"
                    out = self.run_script(shell=shell, LC_ALL=locale)
                    self.assertIn(f"正在下载鲸桥 0.4.0（{name}）…", out)
                    self.assertIn("已经是最新的稳定版本 0.4.0，没有重新下载。", self.run_script(shell=shell, LC_ALL=locale))
                    self.assertIn(f"已有的安装：{self.default}，版本 0.4.0", self.run_script("--version", "0.4.0", shell=shell, LC_ALL=locale))
                    self.server.latest = "v0.4.1"
                    self.run_script(shell=shell, LC_ALL=locale)
                    self.server.latest = "v0.4.0"
                    self.assertIn("已安装的 0.4.1 比最新的稳定版本 0.4.0 还新，没有改动。确实要换成旧版本，请加 --version v0.4.0。",
                                  self.run_script(shell=shell, LC_ALL=locale))
                    shutil.rmtree(self.home / ".local")
                    (self.home / ".zshrc").unlink()

    def test_versions(self):
        for version in ("0.4.0", "0.4.1", "0.5.0-rc.2"):
            self.release(version)
        self.assertIn("WhaleBridge 0.5.0-rc.2", self.run_script("--version", "v0.5.0-rc.2"))
        self.assertIn("还新，没有改动", self.run_script())
        self.assertIn("WhaleBridge 0.5.0-rc.2", self.default.read_text().replace('echo "', ""))
        self.assertIn("WhaleBridge 0.4.0", self.run_script("--version=0.4.0"))
        self.assertIn("WhaleBridge 0.4.1", self.run_script(WHALE_VERSION="v0.4.1"))
        self.release("0.4.1", program("0.4.1", "# rebuilt\n"))
        self.run_script("--version", "0.4.1")  # asked for by name: installed again
        self.assertIn("rebuilt", self.default.read_text())
        for bad in ("latest", "v1", "v1.2.3/../../x", "v1.2.3-beta", ""):
            self.assertIn("没有完成", self.run_script("--version", bad + " ", ok=False))
        self.assertIn("没有下载到 v9.9.9", self.run_script("--version", "v9.9.9", ok=False))
        self.assertIn("不认识的参数", self.run_script("pair", ok=False))

    def test_a_release_that_cannot_be_trusted_is_refused(self):
        name = f"whalebridge-{OS}-{ARCH}"
        self.release("0.4.0")
        self.run_script("--version", "0.4.0")
        before = self.default.read_bytes()
        cases = {}
        self.release("0.4.1", key=self.newkey("other"))
        cases["签名无效：别的密钥"] = ("发布签名无效", dict(self.server.files))
        self.release("0.4.1")
        self.server.files["v0.4.1/SHA256SUMS"] += b"\n"
        cases["签名无效：文件被改"] = ("发布签名无效", dict(self.server.files))
        self.release("0.4.1", signed=False)
        cases["缺签名"] = ("应当有签名", dict(self.server.files))
        self.release("0.4.1")
        self.server.files[f"v0.4.1/{name}"] += b"#"
        cases["校验和不符"] = ("文件校验不一致", dict(self.server.files))
        self.release("0.4.1", program("0.4.0"))
        cases["旧版本冒充新版本"] = ("不是 0.4.1", dict(self.server.files))
        self.release("0.4.1", "#!/bin/sh\n# WhaleBridge\nexit 3\n")
        cases["不能运行"] = ("不能在这台电脑上运行", dict(self.server.files))
        # Runs beside the old program, and no longer once it has taken its place.
        self.release("0.4.1", program("0.4.1", 'case $0 in */whale) exit 3 ;; esac\n'))
        cases["换上后不能运行"] = ("已经换回原来的 0.4.0", dict(self.server.files))
        for title, (expected, files) in cases.items():
            with self.subTest(title):
                self.server.files = files
                self.assertIn(expected, self.run_script(ok=False))
                self.assertEqual(self.default.read_bytes(), before)

    def test_a_candidate_of_the_first_signed_version_is_held_to_its_signature(self):
        """0.4.0 is the first version that is signed, and its candidates came out of the same pipeline."""
        self.release("0.4.0-rc.1")
        out = self.run_script("--version", "v0.4.0-rc.1")
        for text in ("签名：有效", "SHA-256：一致", "WhaleBridge 0.4.0-rc.1", "whale uninstall", "whale login"):
            self.assertIn(text, out)
        for text in ("还没有签名", "这个版本的用法见"):
            self.assertNotIn(text, out)
        self.default.unlink()
        self.release("0.4.0-rc.1", signed=False)
        self.assertIn("应当有签名", self.run_script("--version", "v0.4.0-rc.1", ok=False))
        self.assertFalse(self.default.exists())

    def test_it_says_when_the_signature_was_not_checked(self):
        self.release("0.2.0", signed=False)
        self.server.latest = "v0.2.0"
        # Unpinned /latest must refuse downgrading below the first signed release.
        self.assertIn("拒绝自动降级安装", self.run_script(ok=False))
        self.assertFalse(self.default.exists())
        # Explicitly asking for an older unsigned version still works with a clear notice.
        out = self.run_script("--version", "v0.2.0", "up")
        self.assertIn("没有核对。v0.2.0 发布时还没有签名", out)
        self.assertIn("还没有 whale up", out)
        self.release("0.4.1")
        self.server.latest = "v0.4.1"
        tools = self.root / "tools"
        tools.mkdir()
        for tool in "sh awk cat chmod cp curl cut dirname grep mkdir mktemp mv readlink rm shasum sha256sum sysctl uname perl".split():
            if at := shutil.which(tool):
                (tools / tool).symlink_to(at)
        self.assertIn("没有 ssh-keygen", self.run_script(path=str(tools)))
        self.default.unlink()
        (tools / "ssh-keygen").write_text('#!/bin/sh\necho "ssh-keygen: unknown option -- Y" >&2\nexit 1\n')
        (tools / "ssh-keygen").chmod(0o755)
        self.assertIn("太旧", self.run_script(path=str(tools)))
        # Any other trouble with it is a refusal.
        self.default.unlink()
        (tools / "ssh-keygen").write_text('#!/bin/sh\necho "cannot say" >&2\nexit 1\n')
        self.assertIn("发布签名无效", self.run_script(path=str(tools), ok=False))
        self.assertFalse(self.default.exists())

    def test_existing_installations(self):
        self.release("0.4.1")
        # Homebrew owns this one.
        keg = self.root / "brew" / "Cellar" / "whalebridge" / "0.4.0" / "bin"
        links = self.root / "brew" / "bin"
        keg.mkdir(parents=True)
        links.mkdir()
        (keg / "whale").write_text(program("0.4.0"))
        (keg / "whale").chmod(0o755)
        (links / "whale").symlink_to("../Cellar/whalebridge/0.4.0/bin/whale")
        path = f"{links}:/usr/bin:/bin"
        self.assertIn("brew upgrade whalebridge", self.run_script(path=path, ok=False))
        self.assertIn("brew upgrade whalebridge", self.run_script(path=path, ok=False, WHALE_BIN=str(links)))
        self.assertIn("0.4.0", (keg / "whale").read_text())
        # One that was put somewhere by hand is upgraded where it is, and its link stays a link.
        own, tools = self.root / "own", self.root / "bin"
        own.mkdir()
        tools.mkdir()
        (own / "whale").write_text(program("0.3.0"))
        (own / "whale").chmod(0o755)
        (tools / "whale").symlink_to(own / "whale")
        out = self.run_script(path=f"{tools}:/usr/bin:/bin")
        self.assertIn("版本 0.3.0", out)
        self.assertIn("0.4.1", (own / "whale").read_text())
        self.assertTrue((tools / "whale").is_symlink())
        self.assertFalse(self.default.exists() or (self.home / ".zshrc").exists())
        # Another program of the same name is neither run nor replaced.
        (own / "whale").write_text(f"#!/bin/sh\ntouch {self.root}/ran\n")
        self.assertIn("另一个同名的程序", self.run_script(path=f"{tools}:/usr/bin:/bin"))
        self.assertIn("不会覆盖它", self.run_script(ok=False, WHALE_BIN=str(own)))
        self.assertFalse((self.root / "ran").exists())

    def test_arguments_after_up_and_login_arrive_as_typed(self):
        self.release("0.4.1")
        self.assertIn("<up><--name><书房 的电脑><>\n", self.run_script("up", "--name", "书房 的电脑", ""))
        self.assertIn("<login><--version>\n", self.run_script("--version", "0.4.1", "login", "--version"))

    @unittest.skipIf(getattr(os, "geteuid", int)() == 0, "root 能写任何目录")
    def test_a_directory_that_cannot_be_written(self):
        self.release("0.4.1")
        locked, tools, log = self.root / "locked", self.root / "bin", self.root / "sudo.log"
        locked.mkdir()
        (locked / "whale").write_text(program("0.4.0"))
        (locked / "whale").chmod(0o755)
        locked.chmod(0o555)
        self.addCleanup(locked.chmod, 0o755)
        tools.mkdir()
        # Stands in for sudo: opens the directory for the one command it is given.
        (tools / "sudo").write_text(f'#!/bin/sh\necho "$*" >> {log}\nchmod 755 {locked}\n"$@"\ns=$?\nchmod 555 {locked}\nexit $s\n')
        (tools / "sudo").chmod(0o755)
        self.assertIn(f"WHALE_BIN={locked}", self.run_script(path=f"{tools}:{locked}:/usr/bin:/bin", ok=False))
        self.assertFalse(log.exists())
        self.assertIn("会用 sudo", self.run_script(path=f"{tools}:{locked}:/usr/bin:/bin", WHALE_BIN=str(locked)))
        self.assertIn("0.4.1", (locked / "whale").read_text())
        self.assertEqual([path.name for path in locked.iterdir()], ["whale"])

    def test_a_download_of_the_script_that_breaks_off_does_nothing(self):
        self.release("0.4.1")
        lines = self.script.splitlines(keepends=True)
        self.assertEqual(lines[-1], 'main "$@"\n')
        for cut in [*range(1, len(lines) - 1, 11), len(lines) - 1]:
            subprocess.run(["sh", "-s"], input="".join(lines[:cut]), encoding="utf-8", check=False, capture_output=True,
                           env={"HOME": str(self.home), "PATH": "/usr/bin:/bin"})
            self.assertEqual(list(self.home.iterdir()), [], cut)

    def test_only_https_or_this_computer(self):
        for bad in ("http://example.invalid", "ftp://127.0.0.1", "http://127.0.0.1.example.invalid"):
            self.assertIn("必须是 https", self.run_script(ok=False, WHALE_RELEASES=bad))


if __name__ == "__main__":
    unittest.main()
