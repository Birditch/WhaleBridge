"""Offline setup tests. Never launch a real Orca or bind a fixed port."""
from pathlib import Path
import runpy
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch

SETUP = Path(__file__).with_name("setup.py")


class SetupTests(unittest.TestCase):
    def test_architecture_selection(self):
        for platform, machine, name in [
            ("Windows","AMD64","windows-amd64.exe"), ("Windows","ARM64","windows-arm64.exe"),
            ("Linux","x86_64","linux-amd64"), ("Linux","aarch64","linux-arm64"),
            ("Darwin","arm64","darwin-arm64"), ("Darwin","x86_64","darwin-amd64"),
        ]:
            with self.subTest(machine=machine), patch.dict(sys.modules), \
                    patch("platform.system",return_value=platform), patch("platform.machine",return_value=machine):
                for module in ("compose_smoke","demo"):
                    sys.modules.pop(module,None)
                self.assertEqual(runpy.run_path(str(SETUP))["BINARY"].name,"whalebridge-"+name)

    def test_issue_install_and_no_overwrite(self):
        with tempfile.TemporaryDirectory() as directory:
            kit=Path(directory)/"kit"
            binary=Path(directory)/"bin"/"whalebridge"
            def setup(*args, success=True):
                r=subprocess.run([sys.executable,SETUP,*args],capture_output=True)
                self.assertEqual(r.returncode==0,success)
                self.assertNotIn(b"PRIVATE KEY",r.stdout+r.stderr)
            init=["init","--dir",kit,"--server","relay.example.invalid:24443","--target","127.0.0.1:18080"]
            setup(*init)
            setup(*init,success=False)
            location=["--config",kit/"access"/"bridge.yaml","--bin",binary]
            setup("install","--role","device",*location,success=False)
            setup("install","--role","access",*location)
            setup("install","--role","access",*location)
            binary.write_bytes(b"keep")
            setup("install","--role","access",*location,success=False)
            self.assertEqual(binary.read_bytes(),b"keep")


if __name__=="__main__":
    unittest.main()
