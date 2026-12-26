"""Offline tests for install.ps1. Releases, programs and keys are synthetic.

Needs PowerShell: every one of powershell (5.1) and pwsh (7) that is there is tested. On Windows the
script runs as it is, except for the key and the PATH of the user, which goes to a file. Elsewhere,
where a downloaded file is not executable and there is no registry, those parts are replaced too, and
what is left to test is the logic.
"""
import os
from pathlib import Path
import shutil
import subprocess
import sys
import unittest

sys.path.insert(0, str(Path(__file__).parent))
import test_install

SCRIPT = Path(__file__).resolve().parents[1] / "install.ps1"
SHELLS = [shell for shell in ("powershell", "pwsh") if shutil.which(shell)]
WINDOWS = os.name == "nt"
NAME = "whalebridge-windows-amd64.exe"
STUBS = r"""
function Get-UserPath { if (Test-Path $env:TEST_PATH_FILE) { return [IO.File]::ReadAllText($env:TEST_PATH_FILE) } return '%USERPROFILE%\bin' }
function Set-UserPath([string]$Value) { [IO.File]::WriteAllText($env:TEST_PATH_FILE, $Value) }
function Get-MachineArch { return 'AMD64' }
"""
ELSEWHERE = r"""
function Get-ProgramVersion([string]$Path) {
    /bin/chmod 755 $Path
    $lines = & $Path version 2>$null
    $said = $lines | Select-Object -First 1
    if ($LASTEXITCODE -eq 0 -and $said -cmatch '\AWhaleBridge (\S+)') { return $Matches[1] }
    return $null
}
"""


@unittest.skipUnless(SHELLS and shutil.which("ssh-keygen"), "需要 PowerShell 和 ssh-keygen")
class PowerShellTests(unittest.TestCase):
    # The server, the keys and the layout of a release are those of the other installer's tests.
    newkey = test_install.InstallTests.newkey

    def setUp(self):
        test_install.InstallTests.setUp(self)
        text = SCRIPT.read_text(encoding="utf-8")
        pinned = next(line for line in text.splitlines() if line.strip().startswith("$signers = "))
        public = " ".join((self.root / "key.pub").read_text().split()[:2])
        text = text.replace(pinned, f"    $signers = 'whalebridge-release namespaces=\"whalebridge-release\" {public}'")
        head, call = text.rstrip("\n").rsplit("\n", 1)
        self.assertEqual(call, "Install-WhaleBridge $Version")
        # 5.1 needs the mark to read a file as UTF-8.
        self.script = self.root / "install.ps1"
        self.script.write_text("\n".join([head, STUBS, "" if WINDOWS else ELSEWHERE, call, ""]), encoding="utf-8-sig")
        self.data = self.root / "local data"
        self.data.mkdir()
        self.default = self.data / "Programs" / "WhaleBridge" / "whale.exe"
        self.path = self.root / "path.txt"

    def program(self, version, early="", late=""):
        """A program that says a version. early and late are what it does before that, beside the old one and in its place."""
        if not WINDOWS:
            return ("#!/bin/sh\n" + early + (f"case $0 in */whale.exe) {late} ;; esac\n" if late else "")
                    + f'echo "WhaleBridge {version} test"\n').encode()
        source = self.root / "program.go"
        fail = "os.Exit(3)" if early else ('if filepath.Base(os.Args[0]) == "whale.exe" { os.Exit(3) }' if late else "")
        source.write_text('package main\nimport ("fmt"; "os"; "path/filepath")\nfunc main() { _ = filepath.Base(os.Args[0]); '
                          + fail + f'; fmt.Println("WhaleBridge {version} test") }}\n')
        subprocess.run(["go", "build", "-o", self.root / "program.exe", source], check=True)
        return (self.root / "program.exe").read_bytes()

    def release(self, version, body=None, key=None, signed=True):
        body = self.program(version) if body is None else body
        listing = f"{'0' * 64}  ./other\n{test_install.hashlib.sha256(body).hexdigest()}  ./{NAME}\n".encode()
        at = f"v{version}/"
        self.server.files |= {at + NAME: body, at + "SHA256SUMS": listing}
        self.server.files.pop(at + "SHA256SUMS.sig", None)
        if signed:
            self.server.files[at + "SHA256SUMS.sig"] = subprocess.run(
                ["ssh-keygen", "-q", "-Y", "sign", "-f", key or self.key, "-n", "whalebridge-release"],
                input=listing, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, check=True).stdout

    def run_script(self, shell, *args, ok=True, **env):
        # ProgramFiles is set inside the shell: Windows gives every new process its own value of it.
        command = ("[Console]::OutputEncoding = [Text.Encoding]::UTF8; $env:ProgramFiles = $env:TEST_PROGRAMS; & $env:TEST_SCRIPT "
                   + " ".join(args))
        bypass = ["-ExecutionPolicy", "Bypass"] if WINDOWS else []  # for this process and the test script only
        done = subprocess.run([shell, "-NoProfile", *bypass, "-Command", command], encoding="utf-8", check=False, cwd=self.root,
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                              env=os.environ | {"LOCALAPPDATA": str(self.data), "TEST_SCRIPT": str(self.script), "NO_COLOR": "1",
                                                "TEST_PATH_FILE": str(self.path), "TEST_PROGRAMS": str(self.root / "programs"),
                                                "WHALE_RELEASES": f"http://127.0.0.1:{self.server.server_port}"} | env)
        self.assertEqual(done.returncode == 0, ok, done.stdout)
        if self.default.parent.is_dir():
            self.assertLessEqual({path.name for path in self.default.parent.iterdir()}, {"whale.exe", "managed"})
        return "".join(done.stdout.replace("|", "").split())  # PowerShell wraps what it reports as an error

    def test_install_upgrade_and_refusals(self):
        for shell in SHELLS:
            with self.subTest(shell):
                self.server.files = {}
                self.server.latest = "v0.4.0"
                self.release("0.4.0")
                out = self.run_script(shell)
                for text in ("签名：有效", "SHA-256：一致", "版本0.4.0", "whale--userlogin", "whale--userdaemon", "没有后台服务", ".msi", "whale--useruninstall"):
                    self.assertIn(text, out)
                self.assertEqual(self.path.read_text(), rf"%USERPROFILE%\bin;{self.default.parent}")
                self.assertIn("已经是最新", self.run_script(shell))
                self.assertEqual(self.path.read_text().count("WhaleBridge"), 1)
                self.server.latest = "v0.4.1"
                before, good = self.default.read_bytes(), self.program("0.4.1")
                name = f"v0.4.1/{NAME}"
                for title, expected, change in (
                    ("别的密钥", "发布签名无效", lambda: self.release("0.4.1", good, key=self.root / "other")),
                    ("缺签名", "没有下载到", lambda: self.release("0.4.1", good, signed=False)),
                    ("清单被改", "发布签名无效", lambda: (self.release("0.4.1", good), self.server.files.update(
                        {"v0.4.1/SHA256SUMS": self.server.files["v0.4.1/SHA256SUMS"] + b"\n"}))),
                    ("程序被改", "文件校验不一致", lambda: (self.release("0.4.1", good), self.server.files.update({name: good + b"#"}))),
                    ("旧版本冒充", "不是0.4.1", lambda: self.release("0.4.1", self.program("0.4.0"))),
                    ("不能运行", "不能在这台电脑上运行", lambda: self.release("0.4.1", self.program("0.4.1", early="exit 3\n"))),
                    ("换上后不能运行", "已经换回原来的版本", lambda: self.release("0.4.1", self.program("0.4.1", late="exit 3"))),
                ):
                    with self.subTest(title):
                        if not (self.root / "other").exists():
                            self.newkey("other")
                        change()
                        self.assertIn(expected, self.run_script(shell, ok=False))
                        self.assertEqual(self.default.read_bytes(), before)
                self.release("0.4.1", good)
                self.assertIn("版本0.4.1", self.run_script(shell))
                self.server.latest = "v0.4.0"
                self.assertIn("还新，没有改动", self.run_script(shell))
                self.assertIn("版本0.4.0", self.run_script(shell, "-Version v0.4.0"))
                self.assertIn("不对，应当像", self.run_script(shell, "-Version '1.2'", ok=False))
                self.release("0.2.0", signed=False)
                self.server.latest = "v0.2.0"
                self.assertIn("拒绝自动降级安装", self.run_script(shell, ok=False))
                self.server.latest = "v0.4.1"
                self.assertIn("发布时还没有签名", self.run_script(shell, WHALE_VERSION="v0.2.0"))
                # A candidate of the first signed version is held to its signature as well.
                self.release("0.4.0-rc.1", self.program("0.4.0-rc.1"))
                out = self.run_script(shell, WHALE_VERSION="v0.4.0-rc.1")
                for text in ("签名：有效", "版本0.4.0-rc.1", "whale--userlogin"):
                    self.assertIn(text, out)
                self.assertNotIn("发布时还没有签名", out)
                self.release("0.4.0-rc.1", self.program("0.4.0-rc.1"), signed=False)
                self.assertIn("没有下载到", self.run_script(shell, ok=False, WHALE_VERSION="v0.4.0-rc.1"))
                self.assertIn("必须是https", self.run_script(shell, ok=False, WHALE_RELEASES="http://example.invalid"))
                (self.default.parent / "managed").write_text("scoop\n")
                self.assertIn("scoopupdatewhalebridge", self.run_script(shell, ok=False))
                shutil.rmtree(self.default.parent)
                msi = self.root / "programs" / "WhaleBridge"
                msi.mkdir(parents=True)
                (msi / "whale.exe").write_bytes(good)
                (msi / "managed").write_text("msi\n")
                self.assertIn("安装新版本的.msi", self.run_script(shell, ok=False))
                self.assertFalse(self.default.exists())
                shutil.rmtree(msi)
                self.path.unlink()

    def test_logic(self):
        script = r"""
$ast = [Management.Automation.Language.Parser]::ParseFile($env:TEST_SCRIPT, [ref]$null, [ref]$null)
$ast.EndBlock.Statements | Where-Object { $_ -is [Management.Automation.Language.FunctionDefinitionAst] } | ForEach-Object { Invoke-Expression $_.Extent.Text }
function Check($Got, $Want) { if ("$Got" -cne "$Want") { throw "expected '$Want', got '$Got'" } }
Check (Get-WhaleArch 'AMD64') 'amd64'
Check (Get-WhaleArch 'ARM64') 'arm64'
try { Get-WhaleArch 'x86'; throw 'accepted' } catch { Check ($_.Exception.Message -match 'x86') 'True' }
foreach ($pair in ('0.2.0','0.4.0'),('0.4.9','0.4.10'),('0.4.0-rc.2','0.4.0'),('0.4.0-rc.2','0.4.0-rc.10'),('0.3.9','0.4.0-rc.1')) {
    Check (Test-Older $pair[0] $pair[1]) 'True'; Check (Test-Older $pair[1] $pair[0]) 'False'; Check (Test-Older $pair[0] $pair[0]) 'False' }
foreach ($good in '0.4.0','1.20.3','0.4.0-rc.1') { Check (Test-WhaleVersion $good) 'True' }
foreach ($bad in '','1.2','01.2.3','1.2.3-beta','1.2.3-rc.0',"1.2.3`n",'1.2.3/..','latest') { Check (Test-WhaleVersion $bad) 'False' }
$h = 'a' * 64
Check (Get-ListedHash "$('b' * 64)  ./x.exe2`r`n$h  ./x.exe`n" 'x.exe') $h
try { Get-ListedHash "$h  ./x.exe2" 'x.exe'; throw 'accepted' } catch { Check ($_.Exception.Message -match 'x\.exe') 'True' }
Check (Add-ToPath '' 'C:\a') 'C:\a'
Check (Add-ToPath 'C:\b;' 'C:\a') 'C:\b;C:\a'
Check (Add-ToPath 'C:\b;c:\A\' 'C:\a') ''
'fine'
"""
        for shell in SHELLS:
            with self.subTest(shell):
                done = subprocess.run([shell, "-NoProfile", "-Command", "-"], input=script + "\n", encoding="utf-8", check=False,
                                      stdout=subprocess.PIPE, stderr=subprocess.STDOUT, env=os.environ | {"TEST_SCRIPT": str(self.script)})
                self.assertIn("fine", done.stdout)


if __name__ == "__main__":
    unittest.main()
