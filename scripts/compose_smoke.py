#!/usr/bin/env python3
"""Runs only a disposable project and generated identities on a local Docker Desktop."""
import base64
import contextlib
import json
import os
from pathlib import Path
import platform
import secrets
import socket
import socketserver
import subprocess
import tempfile
import threading
import time

ROOT = Path(__file__).resolve().parents[1]
ARCH = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}.get(platform.machine().lower())
if not ARCH:
    raise SystemExit("仅支持 amd64 或 arm64 处理器。")
WB = ROOT / "dist" / ("whalebridge-" + platform.system().lower() + "-" + ARCH)
HOST = "127.0.0.1"


class Echo(socketserver.BaseRequestHandler):
    def handle(self):
        while data := self.request.recv(16384):
            self.request.sendall(data)


def free():
    with socket.socket() as s:
        s.bind((HOST, 0))
        return s.getsockname()[1]


def run():
    project = "wbtest" + secrets.token_hex(6)
    cmd = ["docker", "compose", "-p", project, "-f", str(ROOT / "compose.yaml")]
    with tempfile.TemporaryDirectory(prefix="wb-compose-",dir=ROOT/"dist") as tmp, contextlib.ExitStack() as cleanup:
        # Use a tiny project-only subnet even on Desktop installations that
        # have exhausted their default /16 bridge pools. Docker rejects overlaps.
        override = Path(tmp) / "override.yaml"
        subnet=f"10.254.{secrets.randbelow(256)}.{8*secrets.randbelow(32)}/29"
        override.write_text("networks:\n  default:\n    ipam:\n      config:\n        - subnet: "+subnet+"\n")
        cmd.extend(["-f",str(override)])
        target = cleanup.enter_context(socketserver.ThreadingTCPServer((HOST, 0), Echo))
        threading.Thread(target=target.serve_forever,daemon=True).start()
        cleanup.callback(target.shutdown)
        relay, admin, local = free(), free(), free()
        kit = Path(tmp) / "kit"
        subprocess.run([WB,"init","-dir",kit,"-listen","0.0.0.0:24443","-server",f"{HOST}:{relay}",
                        "-target", f"{HOST}:{target.server_address[1]}", "-local", f"{HOST}:{local}"],check=True)
        env = dict(os.environ, WB_RELAY_DIR=str(kit / "relay"), WB_BIND=HOST, WB_PORT=str(relay),
                   WB_ADMIN_PORT=str(admin), WB_IMAGE="whalebridge:0.2.0-amd64" if os.environ.get("DOCKER_DEFAULT_PLATFORM")=="linux/amd64" else "whalebridge:0.2.0")

        def compose(*args):
            return subprocess.check_output([*cmd, *args],env=env,text=True)

        def remove():
            compose("down", "-v", "--timeout", "5")
            print("Disposable test project and volume removed.")

        cleanup.callback(remove)
        try:
            compose("up","-d","--no-build","--wait","--wait-timeout","35")
        except subprocess.CalledProcessError:
            print(compose("logs","--tail","4"))
            raise
        print("Container healthy",compose("exec","-T","relay","/whalebridge","version").strip())
        for role in ("device","access"):
            file = kit / role / "bridge.yaml"
            subprocess.run([WB, "check", "-config", file],check=True)
            if role == "device":
                subprocess.run([WB,"probe","-config",file],check=True)
            proc = subprocess.Popen([WB,"run","-config",file])

            def finish(p=proc):
                p.terminate()
                p.wait(timeout=30)
            cleanup.callback(finish)
        for _ in range(20):
            d = json.loads(compose("exec","-T","relay","/whalebridge","diagnose","-config","/etc/whalebridge/bridge.yaml"))
            if d["Routes"][0]["Ready"]:
                break
            time.sleep(.25)
        else:
            raise RuntimeError("relay not ready")
        with socket.create_connection((HOST,local), timeout=4) as c:
            c.sendall(b"whalebridge")
            c.shutdown(socket.SHUT_WR)
            with c.makefile("rb") as reader:
                if reader.read()!=b"whalebridge":
                    raise RuntimeError("echo mismatch")
        print("mTLS + native endpoints + container relay + half-close echo OK")
        with socket.create_connection((HOST,admin),timeout=4) as c:
            c.sendall(b"GET / HTTP/1.0\r\n\r\n")
            if b"401" not in c.recv(100):
                raise RuntimeError("unexpected admin status")
        print("Unauthenticated host admin denied")
        # Insert one synthetic record using only this fixture's credential.
        password = (kit / "relay" / "admin.token").read_bytes().strip()
        auth = base64.b64encode(b"admin:" + password)
        body = b'{"Key":"route/orca","Alias":"smoke-test","Cap":3}'
        with socket.create_connection((HOST,admin), timeout=4) as c:
            c.sendall(b"POST /rule HTTP/1.0\r\nAuthorization: Basic " + auth +
                      b"\r\nContent-Type: application/json\r\nX-Whale-Admin: edit\r\nContent-Length: " +
                      str(len(body)).encode() + b"\r\n\r\n" + body)
            if b"204" not in c.recv(100):
                raise RuntimeError("test rule could not be saved")
        compose("stop","relay")
        data = kit / "relay" / "data"
        data.mkdir(mode=0o700)
        compose("cp","relay:/data/.",str(data))
        if not (data / "management.db").is_file():
            raise RuntimeError("database missing from backup")
        # Restore just the cold copy into a new loopback-only native relay.
        file = kit / "relay" / "bridge.yaml"
        file.write_text(file.read_text().replace("0.0.0.0:24443",f"{HOST}:{free()}").replace(
            "127.0.0.1:19441",f"{HOST}:{free()}"))
        restored = subprocess.Popen([WB,"run","-config",file])
        try:
            for _ in range(20):
                time.sleep(.1)
                check = subprocess.run([WB,"diagnose","-config",file],capture_output=True,text=True)
                if check.returncode == 0:
                    rule = json.loads(check.stdout)["Rules"]["route/orca"]
                    if rule["Alias"] == "smoke-test" and rule["Cap"] == 3:
                        print("Cold SQLite backup from Compose restored to isolated native relay OK")
                        break
            else:
                raise RuntimeError("backup restore failed")
        finally:
            restored.terminate()
            restored.wait(timeout=30)


if __name__ == "__main__":
    run()
