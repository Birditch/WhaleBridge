"""Offline tests for scripts/deploy-hub.sh, in a deployment directory made up for each test.

Docker is a stand-in that writes down what it was asked and answers the way the test says, so
nothing here builds an image, starts a container or touches a real deployment. The programs are
stand-ins too: scripts that say which version they are.
"""
import hashlib
import os
from pathlib import Path
import platform
import shutil
import subprocess
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parent / "deploy-hub.sh"
ARCH = {"x86_64": "amd64", "amd64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(platform.machine())
PROGRAMS = ("whalebridge-darwin-amd64 whalebridge-darwin-arm64 whalebridge-linux-amd64 whalebridge-linux-arm64 "
            "whalebridge-windows-amd64.exe whalebridge-windows-arm64.exe").split()
REFUSAL = "门户数据库来自更新的版本，请使用对应版本的程序"

# What the stand-in for docker answers is read from files the test writes: which images come up
# healthy, and what the container of an image has logged.
DOCKER = r"""#!/bin/sh
echo "docker $*" >> "$FAKE/asked"
image=$(sed -n 's/^WB_IMAGE=//p' "$WB_HOME/.env")
case $1 in
    build) exit 0 ;;
    compose) exit 0 ;;
    inspect)
        if grep -q -x -F "$image" "$FAKE/healthy" 2>/dev/null; then echo healthy; else echo unhealthy; fi ;;
    logs)
        cat "$FAKE/logs-$(echo "$image" | tr ':/' '__')" 2>/dev/null || echo "(no logs)" ;;
esac
exit 0
"""


def program(version, pages=True):
    """A stand-in for a released program: it says its version, and holds the name the pages of
    that version are built under when it was built with them."""
    mark = f"# dist/_next/static/whalebridge-{version}/_buildManifest.js\n" if pages else ""
    return f'#!/bin/sh\n{mark}echo "WhaleBridge {version} (abcdef123456) linux {ARCH} go1.27.5"\n'


@unittest.skipUnless(ARCH and shutil.which("sha256sum"), "部署脚本只在 Linux 主机上用，需要 sha256sum")
class DeployTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.home, self.fake, tools = self.root / "home", self.root / "fake", self.root / "tools"
        for folder in (self.home / "relay", self.home / "build", self.fake, tools):
            folder.mkdir(parents=True)
        (self.home / ".env").write_text("WB_RELAY_DIR=./relay\n", encoding="utf-8")
        (self.home / "compose.yaml").write_text("services: {}\n", encoding="utf-8")
        # Stand-ins for what needs a real host: docker, the owner the container runs as, and
        # the waiting between two looks at the container.
        for name, text in (("docker", DOCKER), ("chown", "#!/bin/sh\nexit 0\n"), ("sleep", "#!/bin/sh\nexit 0\n")):
            (tools / name).write_text(text, encoding="utf-8")
            (tools / name).chmod(0o755)
        self.env = os.environ | {"WB_HOME": str(self.home), "FAKE": str(self.fake), "PATH": f"{tools}{os.pathsep}{os.environ['PATH']}"}

    def stage(self, version, pages=True, signed=True, prefix=""):
        """What a build leaves behind. The assets of a release list the names as ./name."""
        folder = self.root / f"stage-{version}"
        folder.mkdir()
        lines = []
        for name in PROGRAMS:
            (folder / name).write_text(program(version, pages), encoding="utf-8")
            lines.append(f"{hashlib.sha256((folder / name).read_bytes()).hexdigest()}  {prefix}{name}\n")
        (folder / "SHA256SUMS").write_text("".join(lines), encoding="utf-8")
        (folder / "RELEASE.json").write_text(f'{{\n  "version": "{version}"\n}}\n', encoding="utf-8")
        (folder / "RELEASE.json.sig").write_text("signature\n", encoding="utf-8")
        if signed:
            (folder / "SHA256SUMS.sig").write_text(f"signature of {version}\n", encoding="utf-8")
        return folder

    def deploy(self, *args):
        done = subprocess.run(["sh", SCRIPT, *map(str, args)], env=self.env, capture_output=True, text=True)
        return done.returncode, done.stdout + done.stderr

    def healthy(self, *images):
        (self.fake / "healthy").write_text("".join(f"{image}\n" for image in images), encoding="utf-8")

    def image(self):
        for line in (self.home / ".env").read_text(encoding="utf-8").splitlines():
            if line.startswith("WB_IMAGE="):
                return line.removeprefix("WB_IMAGE=")
        return ""

    def offered(self):
        """The version of the programs the hub hands out right now."""
        return (self.home / "relay" / "downloads" / "RELEASE.json").read_text(encoding="utf-8").split('"')[3]

    def checkable(self):
        """The signature of SHA256SUMS the hub hands out, None when it has none."""
        file = self.home / "relay" / "downloads" / "SHA256SUMS.sig"
        return file.read_text(encoding="utf-8").strip() if file.exists() else None

    def asked(self, what):
        log = self.fake / "asked"
        return [line for line in (log.read_text(encoding="utf-8").splitlines() if log.exists() else []) if line.startswith("docker " + what)]

    def test_a_build_goes_into_service_and_can_be_taken_back(self):
        one, two = "whalebridge:1.0.0-abcdef123456", "whalebridge:1.1.0-abcdef123456"
        self.healthy(one, two)
        # A set of files made without the signature of SHA256SUMS is whole too.
        code, said = self.deploy(self.stage("1.0.0", signed=False))
        self.assertEqual((code, self.image(), self.offered(), self.checkable()), (0, one, "1.0.0", None), said)
        self.assertFalse((self.home / ".previous-image").exists(), "第一次部署没有可以回到的版本")
        self.assertEqual(self.deploy("--rollback")[0], 1)
        code, said = self.deploy(self.stage("1.1.0"))
        self.assertEqual((code, self.image(), self.offered(), self.checkable()), (0, two, "1.1.0", "signature of 1.1.0"), said)
        self.assertEqual((self.home / ".previous-image").read_text().strip(), one)
        # Back, and back again: the image and the programs on offer go together,
        # and so does the signature, which is never left over from another set.
        code, said = self.deploy("--rollback")
        self.assertEqual((code, self.image(), self.offered(), self.checkable()), (0, one, "1.0.0", None), said)
        code, said = self.deploy("--rollback")
        self.assertEqual((code, self.image(), self.offered(), self.checkable()), (0, two, "1.1.0", "signature of 1.1.0"), said)

    def test_the_assets_of_a_release_go_into_service(self):
        image = "whalebridge:1.0.0-abcdef123456"
        self.healthy(image)
        code, said = self.deploy(self.stage("1.0.0", prefix="./"))
        self.assertEqual((code, self.image(), self.offered()), (0, image, "1.0.0"), said)

    def test_what_is_not_a_whole_build_is_turned_down_before_anything_changes(self):
        self.healthy("whalebridge:1.0.0-abcdef123456")
        self.assertEqual(self.deploy(self.stage("1.0.0"))[0], 0)
        before = (self.image(), self.offered())
        cases = []
        bare = self.stage("1.1.0", pages=False)
        cases.append(("没有 1.1.0 的网页", bare))
        other = self.stage("1.2.0")
        (other / "RELEASE.json").write_text('{\n  "version": "9.9.9"\n}\n', encoding="utf-8")
        cases.append(("签名清单不是 1.2.0 的", other))
        changed = self.stage("1.3.0")
        with (changed / PROGRAMS[0]).open("a", encoding="utf-8") as file:
            file.write("# changed after the list was made\n")
        cases.append(("和 SHA256SUMS 不一致", changed))
        short = self.stage("1.4.0")
        (short / PROGRAMS[-1]).unlink()
        cases.append((f"缺少 {PROGRAMS[-1]}", short))
        # A program that is there and not in the list has not been checked by anybody.
        for version, prefix in (("1.5.0", ""), ("1.6.0", "./")):
            unlisted = self.stage(version, prefix=prefix)
            sums = unlisted / "SHA256SUMS"
            lines = sums.read_text(encoding="utf-8").splitlines(keepends=True)
            sums.write_text("".join(lines[1:]), encoding="utf-8")
            cases.append((f"SHA256SUMS 里没有 {PROGRAMS[0]}", unlisted))
        for why, folder in cases:
            (self.fake / "asked").unlink(missing_ok=True)
            code, said = self.deploy(folder)
            self.assertEqual(code, 1, said)
            self.assertIn(why, said)
            self.assertEqual(self.asked(""), [], f"{why}：不应当叫到 docker")
            self.assertEqual((self.image(), self.offered()), before, why)
        self.assertEqual(self.deploy()[0], 2)
        self.assertEqual(self.deploy(self.root / "nowhere")[0], 2)

    def test_a_version_that_does_not_come_up_gives_way_to_the_one_before(self):
        one = "whalebridge:1.0.0-abcdef123456"
        self.healthy(one)
        self.assertEqual(self.deploy(self.stage("1.0.0"))[0], 0)
        code, said = self.deploy(self.stage("1.1.0"))
        self.assertEqual((code, self.image(), self.offered()), (1, one, "1.0.0"), said)
        self.assertIn(f"新版本没有起来，换回 {one}", said)
        self.assertIn(f"已在运行：{one}", said)
        self.assertNotIn("换回也没有成功", said)
        self.assertFalse((self.home / ".previous-image").exists(), "没有成功的部署不留下可以回到的版本")
        # The first deployment has nothing to give way to, and says so.
        shutil.rmtree(self.home / "relay" / "downloads")
        (self.home / ".env").write_text("WB_RELAY_DIR=./relay\n", encoding="utf-8")
        self.healthy()
        code, said = self.deploy(self.root / "stage-1.1.0")
        self.assertEqual(code, 1, said)
        self.assertIn("这是第一次部署，没有可以换回的版本", said)

    def test_going_back_on_a_converted_database_is_explained(self):
        one = "whalebridge:1.0.0-abcdef123456"
        self.healthy(one)
        self.assertEqual(self.deploy(self.stage("1.0.0"))[0], 0)
        # The new version converts the database and then fails. The one before no longer
        # starts on it either, and says why in its log.
        self.healthy()
        (self.fake / "logs-whalebridge_1.0.0-abcdef123456").write_text(f"2026/12/24 10:00:00 {REFUSAL}\n", encoding="utf-8")
        code, said = self.deploy(self.stage("1.1.0"))
        self.assertEqual((code, self.image(), self.offered()), (1, one, "1.0.0"), said)
        for line in ("换回也没有成功，门户现在没有在运行", "已经把数据库转成了新的格式", f"已经换回到位（{one}）", "向前修", "退回去",
                     "docs/operations.md", f"docker compose --project-directory {self.home} up -d", "不要运行 deploy-hub.sh --rollback"):
            self.assertIn(line, said)
        # Nothing was done to the database, and the script does not pretend it could go back.
        self.assertFalse((self.home / ".previous-image").exists())
        self.assertEqual(self.deploy("--rollback")[0], 1)
        # Failing for another reason, it does not put the blame on the database.
        (self.fake / "logs-whalebridge_1.0.0-abcdef123456").write_text("listen tcp :443: bind: address already in use\n", encoding="utf-8")
        code, said = self.deploy(self.stage("1.2.0"))
        self.assertEqual(code, 1, said)
        self.assertIn("换回也没有成功", said)
        self.assertNotIn("数据库", said)

    def test_failed_rollback_leaves_current_env_and_downloads_intact(self):
        one, two = "whalebridge:1.0.0-abcdef123456", "whalebridge:1.1.0-abcdef123456"
        self.healthy(one, two)
        self.assertEqual(self.deploy(self.stage("1.0.0"))[0], 0)
        self.assertEqual(self.deploy(self.stage("1.1.0"))[0], 0)
        # Previous image fails to come up on rollback: downloads and .env must remain on 1.1.0.
        self.healthy(two)
        code, said = self.deploy("--rollback")
        self.assertEqual(code, 1, said)
        self.assertEqual((self.image(), self.offered()), (two, "1.1.0"))
        # Invalid image name in .previous-image is refused cleanly.
        (self.home / ".previous-image").write_text("bad|image;rm\n", encoding="utf-8")
        code, said = self.deploy("--rollback")
        self.assertEqual(code, 1, said)
        self.assertIn("不合法", said)

    @unittest.skipUnless(shutil.which("ssh-keygen"), "需要 ssh-keygen 验证签名")
    def test_allowed_signers_and_manifest_hashes_are_enforced(self):
        key = self.root / "relkey"
        subprocess.run(["ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-f", key], check=True)
        pub = " ".join((self.root / "relkey.pub").read_text(encoding="utf-8").split()[:2])
        (self.home / "allowed_signers").write_text(
            f'whalebridge-release namespaces="whalebridge-release" {pub}\n', encoding="utf-8"
        )
        folder = self.stage("2.0.0", signed=False)
        image = "whalebridge:2.0.0-abcdef123456"
        self.healthy(image)
        # Missing signature is rejected when allowed_signers is configured.
        code, said = self.deploy(folder)
        self.assertEqual(code, 1, said)
        self.assertIn("缺少 SHA256SUMS.sig", said)
        # Tampered signature is rejected.
        (folder / "SHA256SUMS.sig").write_text("not a sig\n", encoding="utf-8")
        code, said = self.deploy(folder)
        self.assertEqual(code, 1, said)
        self.assertIn("签名校验失败", said)
        # Valid signature + valid RELEASE.json per-file hashes succeed.
        sig = subprocess.run(
            ["ssh-keygen", "-q", "-Y", "sign", "-f", key, "-n", "whalebridge-release"],
            input=(folder / "SHA256SUMS").read_bytes(),
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
            check=True,
        ).stdout
        (folder / "SHA256SUMS.sig").write_bytes(sig)
        entries = ",\n".join(
            f'    "{n}": {{\n      "sha256": "{hashlib.sha256((folder / n).read_bytes()).hexdigest()}",\n      "size": {(folder / n).stat().st_size}\n    }}'
            for n in PROGRAMS
        )
        (folder / "RELEASE.json").write_text(f'{{\n  "version": "2.0.0",\n  "files": {{\n{entries}\n  }}\n}}\n', encoding="utf-8")
        code, said = self.deploy(folder)
        self.assertEqual((code, self.image(), self.offered()), (0, image, "2.0.0"), said)
        # Mismatched file hash inside RELEASE.json is rejected.
        bad = self.stage("2.1.0", signed=False)
        (bad / "SHA256SUMS.sig").write_bytes(
            subprocess.run(
                ["ssh-keygen", "-q", "-Y", "sign", "-f", key, "-n", "whalebridge-release"],
                input=(bad / "SHA256SUMS").read_bytes(),
                stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL,
                check=True,
            ).stdout
        )
        (bad / "RELEASE.json").write_text(
            f'{{\n  "version": "2.1.0",\n  "files": {{\n    "{PROGRAMS[0]}": {{\n      "sha256": "{"0" * 64}",\n      "size": 1\n    }}\n  }}\n}}\n',
            encoding="utf-8",
        )
        code, said = self.deploy(bad)
        self.assertEqual(code, 1, said)
        self.assertIn("RELEASE.json 里", said)


if __name__ == "__main__":
    unittest.main()
