#!/usr/bin/env python3
"""Fill the manifests for WinGet and Scoop from the files of one release. Never submits anything.

    scripts/channels.py winget v0.4.0 .release [-o dist/channels]
    scripts/channels.py scoop v0.4.0 .release [-o dist/channels]
    scripts/channels.py product-code 0.4.0 x64

The templates are in packaging/winget and packaging/scoop. Digests are computed from the
files themselves and must agree with the SHA256SUMS beside them.
"""
import argparse
import json
from pathlib import Path
import re
import uuid

import package

PACKAGING = Path(__file__).resolve().parents[1] / "packaging"
NAMESPACE = uuid.uuid5(uuid.NAMESPACE_URL, package.REPOSITORY)


def product_code(version, arch):
    """The Windows Installer product code: one for each release and architecture, always the same."""
    return f"{uuid.uuid5(NAMESPACE, f'msi/{version}/{arch}')}".upper()


def fill(text, tag, directory):
    version = tag[1:]
    sums = package.parse_sums((directory / "SHA256SUMS").read_text(encoding="utf-8"), "./")

    def digest(found):
        name = found[1]
        actual = package.sha256((directory / name).read_bytes())
        if sums.get(name) != actual:
            raise SystemExit(f"{name}: 与 SHA256SUMS 不一致")
        return actual
    for mark, value in (("VERSION", version), ("TAG", tag), ("URL", f"{package.REPOSITORY}/releases/download/{tag}")):
        text = text.replace("{{" + mark + "}}", value)
    text = re.sub(r"\{\{SHA256:([\w.-]+)\}\}", digest, text)
    text = re.sub(r"\{\{PRODUCT_CODE:(\w+)\}\}", lambda found: "{" + product_code(version, found[1]) + "}", text)
    if "{{" in text:
        raise SystemExit("模板里有不认识的标记")
    return text


def generate(channel, tag, directory, output):
    """Write the manifests and return their paths."""
    if channel == "winget":
        # The layout of microsoft/winget-pkgs.
        target = output / "manifests" / "b" / "Birditch" / "WhaleBridge" / tag[1:]
        files = {target / path.name: fill(path.read_text(encoding="utf-8"), tag, directory)
                 for path in sorted((PACKAGING / "winget").glob("*.yaml"))}
    else:
        text = fill((PACKAGING / "scoop" / "whalebridge.json").read_text(encoding="utf-8"), tag, directory)
        json.loads(text)
        files = {output / "bucket" / "whalebridge.json": text}
    for path, text in files.items():
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(text, encoding="utf-8", newline="\n")
    return list(files)


def main():
    parser = argparse.ArgumentParser(description="按发布文件生成 WinGet 与 Scoop 清单，不提交")
    sub = parser.add_subparsers(dest="action", required=True)
    for name in ("winget", "scoop"):
        command = sub.add_parser(name)
        command.add_argument("tag")
        command.add_argument("directory", type=Path, help="发布资产所在目录")
        command.add_argument("-o", "--output", type=Path, default=Path("dist/channels"))
    command = sub.add_parser("product-code")
    command.add_argument("version")
    command.add_argument("arch", choices=("x64", "arm64"))
    args = parser.parse_args()
    if args.action == "product-code":
        print(product_code(args.version, args.arch))
        return
    if not re.fullmatch("v" + package.SEMVER, args.tag):
        raise SystemExit(f"这些渠道只收稳定版本 v主.次.修订，收到 {args.tag!r}")
    for path in generate(args.action, args.tag, args.directory, args.output):
        print(path)


if __name__ == "__main__":
    try:
        main()
    except OSError as err:
        raise SystemExit(f"生成清单失败：{err}") from None
