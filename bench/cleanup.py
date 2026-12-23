#!/usr/bin/env python3
"""Finds and removes what interrupted bench runs left behind. Only resources
that carry a wbbench- Compose project name are ever touched."""
import argparse
from pathlib import Path
import re
import shutil
import subprocess

from benchlib import core
from benchlib.core import call

LABEL = "com.docker.compose.project"
NAME = re.compile(r"wbbench-[0-9a-f]{8}")


def projects():
    """Project name -> {kind: [ids]} for containers, networks and volumes."""
    found = {}
    for kind, listing in (("container", ["ps", "-a"]), ("network", ["network", "ls"]), ("volume", ["volume", "ls"])):
        field = "{{.Name}}" if kind == "volume" else "{{.ID}}"
        text = call(["docker", *listing, "--filter", f"label={LABEL}", "--format", f'{field} {{{{.Label "{LABEL}"}}}}']).stdout
        for row in text.splitlines():
            item, _, project = row.partition(" ")
            if NAME.fullmatch(project):
                found.setdefault(project, {}).setdefault(kind, []).append(item)
    return found


def main():
    p = argparse.ArgumentParser(description="列出并清理中断的压测残留。默认只列出。")
    p.add_argument("project", nargs="*", help="要清理的项目，例如 wbbench-1a2b3c4d")
    p.add_argument("--all", action="store_true", help="清理列出的全部项目，请先确认没有别的压测正在运行")
    p.add_argument("--image", action="store_true", help="同时删除工具镜像 wbbench-lab")
    p.add_argument("--cache", action="store_true", help="同时删除 bench/.work 中的编译缓存")
    a = p.parse_args()
    found = projects()
    # Local mode keeps its sockets in /tmp, their paths have to be short.
    folders = [d for parent in (core.WORK, Path("/tmp")) for d in parent.glob("wbbench-*") if NAME.fullmatch(d.name) and d.is_dir() and not d.is_symlink()]
    leftovers = sorted({d.name for d in folders})
    agents = call(["pgrep", "-fl", r"\.work/wbbench-[0-9a-f]+/bin/"], check=False).stdout.splitlines()
    for name, items in sorted(found.items()):
        print(name, ", ".join(f"{len(v)} {k}" for k, v in items.items()))
    print("work directories:", ", ".join(leftovers) or "none")
    print("local processes:", len(agents))
    wanted = set(found) | set(leftovers) if a.all else {v for v in a.project if NAME.fullmatch(v)}
    for project in sorted(wanted):
        items = found.get(project, {})
        for kind, remove in (("container", ["rm", "-f", "-v"]), ("network", ["network", "rm"]), ("volume", ["volume", "rm"])):
            if items.get(kind):
                call(["docker", *remove, *items[kind]], timeout=120)
        # Local mode: the agent stops its children when it is terminated.
        subprocess.run(["pkill", "-f", rf"\.work/{project}/bin/wbbench agent"], check=False)
        for d in folders:
            if d.name == project:
                shutil.rmtree(d, ignore_errors=True)
        print("removed", project)
    if a.image:
        images = call(["docker", "images", "wbbench-lab", "--format", "{{.Repository}}:{{.Tag}}"]).stdout.split()
        if images:
            call(["docker", "rmi", *images])
        print("removed images:", ", ".join(images) or "none")
    if a.cache:
        shutil.rmtree(core.WORK / "cache", ignore_errors=True)


if __name__ == "__main__":
    core.cli(main)
