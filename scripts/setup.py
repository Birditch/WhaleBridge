#!/usr/bin/env python3
"""AI/operator setup helper. No production auto-discovery or access to Orca state."""
import argparse
import hashlib
import os
from pathlib import Path
import platform
import shutil
import subprocess
import sys

from compose_smoke import ROOT, WB
from demo import demo

BINARY = WB.with_suffix(".exe") if platform.system() == "Windows" else WB


def native():
    checks = ROOT / "dist" / "SHA256SUMS"
    if not BINARY.exists():
        if checks.exists():
            raise SystemExit("发布包缺少当前平台文件，请重新校验下载。")
        BINARY.parent.mkdir(exist_ok=True)
        subprocess.run(["go","build","-trimpath","-o",BINARY,"./cmd/whale"],cwd=ROOT,check=True)
    if checks.exists():
        expected = {}
        for row in checks.read_text(encoding="utf-8").splitlines():
            parts = row.split(None, 1)
            if len(parts) == 2:
                expected[parts[1].lstrip("*").removeprefix("./")] = parts[0]
        if expected.get(BINARY.name) != hashlib.sha256(BINARY.read_bytes()).hexdigest():
            raise SystemExit("校验和错误，停止安装。")
    subprocess.run([BINARY, "version"],check=True)


def orca_check():
    cli = os.getenv("ORCA_CLI_COMMAND")
    if not cli:
        cli = "orca-dev" if os.getenv("ORCA_DEV_REPO_ROOT") else (
            "orca-ide" if platform.system() == "Linux" else "orca")
    if not shutil.which(cli):
        raise SystemExit("未找到 Orca CLI，请检查当前机器角色。")
    # Only public CLI help is inspected. Never collect a running user's pairings.
    env = dict(os.environ)
    for key in ("ORCA_PAIRING_CODE", "ORCA_ENVIRONMENT"):
        env.pop(key, None)
    def help_text(*args):
        res = subprocess.run([cli, *args],env=env,stdout=subprocess.PIPE,
                             stderr=subprocess.DEVNULL,timeout=20,encoding="utf-8",errors="replace")
        return res.stdout if res.returncode == 0 else ""
    help_text("skills","get","orca-cli")
    commands = [(["serve","--help"],"--pairing-address"),
                (["pair","--help"],"--address"),
                (["environment","add","--help"],"--pairing-code")]
    ok = True
    for args, flag in commands:
        supported = flag in help_text(*args)
        print(" ".join(args),flag,"已发现" if supported else "未核实")
        ok &= supported
    if not ok:
        raise SystemExit("当前 Orca 命令与手册不匹配，保留已有配对。")
    print("只检查了命令帮助，未启动 Orca 或创建配对。")


def main():
    parser=argparse.ArgumentParser()
    sub=parser.add_subparsers(dest="action",required=True)
    sub.add_parser("preflight")
    sub.add_parser("orca-check")
    dry=sub.add_parser("demo")
    dry.add_argument("--seconds",type=int,default=3)
    init=sub.add_parser("init")
    init.add_argument("--dir",type=Path,required=True)
    init.add_argument("--server",required=True)
    init.add_argument("--target",required=True)
    init.add_argument("--local",default="127.0.0.1:17681")
    for command in ("verify","run","install"):
        role=sub.add_parser(command)
        role.add_argument("--role",required=True,choices=("relay","access","device"))
        role.add_argument("--config",required=True,type=Path)
        if command=="install":
            role.add_argument("--bin",type=Path,required=True)
    args=parser.parse_args()
    if args.action=="orca-check":
        orca_check()
        return
    native()
    if args.action=="preflight":
        print("平台和程序已确认。未读取部署配置。")
        return
    if args.action=="demo":
        if args.seconds<=0:
            raise SystemExit("--seconds 必须为正数")
        demo(args.seconds)
        return
    if args.action=="init":
        subprocess.run([BINARY,"init","-dir",args.dir,"-server",args.server,
                        "-listen","0.0.0.0:24443","-target",args.target,
                        "-local",args.local],check=True)
        for role in ("relay","device","access"):
            subprocess.run([BINARY,"check","-config",args.dir/role/"bridge.yaml"],check=True)
        print("签发完成，按 SETUP.md 分发对应目录，offline 保持离线。")
        return
    cfg=args.config.resolve()
    check=subprocess.run([BINARY,"check","-config",cfg],capture_output=True,encoding="utf-8",check=True)
    if ("角色 "+args.role+"，") not in check.stdout:
        raise SystemExit("配置与预期角色不匹配。")
    if args.action=="verify":
        cmd={"relay":"health","device":"probe","access":"doctor"}[args.role]
        subprocess.run([BINARY,cmd,"-config",cfg],check=True)
    elif args.action=="install":
        dest=args.bin.expanduser()
        dest.parent.mkdir(parents=True,exist_ok=True)
        if dest.exists() and dest.is_file() and dest.read_bytes()==BINARY.read_bytes():
            print("已安装相同版本。")
            return
        try:
            with dest.open("xb") as output, BINARY.open("rb") as src:
                shutil.copyfileobj(src,output)
        except FileExistsError:
            raise SystemExit(f"{dest} 已存在且内容不同，未覆盖。") from None
        dest.chmod(0o755)
        print("已安装，不改变系统启动项。")
    else:
        os.execv(BINARY,[str(BINARY),"run","-config",str(cfg)])


if __name__=="__main__":
    try:
        main()
    except subprocess.CalledProcessError as err:
        sys.exit(f"子命令失败，退出码 {err.returncode}。请按 SETUP.md 检查当前阶段。")
