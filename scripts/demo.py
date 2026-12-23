#!/usr/bin/env python3
"""One disposable local demo, with a synthetic echo service and no Orca instance."""
import argparse
from contextlib import ExitStack
import json
from pathlib import Path
import platform
import socket
import socketserver
import subprocess
import tempfile
import threading
import time

from compose_smoke import Echo, HOST, free, WB


def demo(seconds):
    with tempfile.TemporaryDirectory(prefix="wb-local-") as tmp, ExitStack() as cleanup:
        kit = Path(tmp) / "kit"
        wb = WB.with_suffix(".exe") if platform.system() == "Windows" else WB
        echo = cleanup.enter_context(socketserver.ThreadingTCPServer((HOST, 0), Echo))
        threading.Thread(target=echo.serve_forever, daemon=True).start()
        cleanup.callback(echo.shutdown)
        relay, admin, local = free(), free(), free()
        subprocess.run([wb, "init", "-dir", kit,
                        "-listen", f"{HOST}:{relay}", "-server", f"{HOST}:{relay}",
                        "-local", f"{HOST}:{local}", "-admin", f"{HOST}:{admin}",
                        "-target", f"{HOST}:{echo.server_address[1]}"], check=True)
        for role in ("relay", "device", "access"):
            path = kit / role / "bridge.yaml"
            proc = subprocess.Popen([wb, "run", "-config", path])

            def finish(p=proc):
                p.terminate()
                p.wait(timeout=30)
            cleanup.callback(finish)
        diag = [wb, "diagnose", "-config", kit / "relay" / "bridge.yaml"]
        for _ in range(50):
            time.sleep(.1)
            res = subprocess.run(diag, capture_output=True, text=True)
            if res.returncode == 0 and json.loads(res.stdout)["Routes"][0]["Ready"]:
                break
        else:
            raise RuntimeError("设备或目标未就绪")
        with socket.create_connection((HOST,local),timeout=4) as c:
            def check():
                c.sendall(b"X")
                if c.recv(1)!=b"X":
                    raise RuntimeError("回显失败")
            check()
            print(f"回显正常。临时管理页面 http://{HOST}:{admin}/", flush=True)
            print(f"用户 admin，密码文件 {kit / 'relay' / 'admin.token'}", flush=True)
            if seconds > 0:
                time.sleep(seconds)
                check()
                print(f"保持同一 TCP 连接空闲 {seconds} 秒后回显成功。",flush=True)
            else:
                print("按 Ctrl+C 退出并销毁本次临时数据。",flush=True)
                while True:
                    time.sleep(60)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--seconds",type=int,default=0)
    try:
        demo(parser.parse_args().seconds)
    except KeyboardInterrupt:
        pass
