#!/usr/bin/env python3
"""Create the offline distribution from tracked source and the six build outputs."""
import hashlib
from pathlib import Path
import re
import subprocess
import sys
import tarfile

tag = sys.argv[1]
if not re.fullmatch(r"v[0-9]+\.[0-9]+\.[0-9]+", tag):
    raise SystemExit("invalid tag")
files = subprocess.check_output(["git", "ls-files", "-z"]).decode().split("\0")[:-1]
for name in files:
    path = Path(name)
    if (path.is_symlink() or path.suffix.lower() in {".key",".crt",".db",".token",".pem",".dmg"}
            or path.name in {"bridge.yaml",".env"} or path.parts[0].startswith(("revtcp-","Private",".omc"))):
        raise SystemExit("Unexpected private or linked file in release")
checksums = Path("dist/SHA256SUMS")
items = [line.split() for line in checksums.read_text().splitlines()]
assert len(items) == 6
for digest, name in items:
    if not re.fullmatch(r"whalebridge-(?:darwin|linux|windows)-(?:amd64|arm64)(?:\.exe)?", name):
        raise SystemExit("Unexpected binary name")
    file = Path("dist") / name
    if file.is_symlink() or hashlib.sha256(file.read_bytes()).hexdigest() != digest:
        raise SystemExit("Binary checksum mismatch")
    files.append(str(file))
files.append(str(checksums))
bundle = Path(".release") / f"whalebridge-{tag}.tar.gz"
with tarfile.open(bundle, "x:gz") as archive:
    for name in files:
        info = archive.gettarinfo(name)
        info.uid = info.gid = 0
        info.uname = info.gname = ""
        info.mode = 0o755 if info.mode & 0o100 else 0o644
        with open(name,"rb") as src:
            archive.addfile(info,src)
with tarfile.open(bundle) as archive:
    if archive.getnames() != files:
        raise SystemExit("Unexpected archive contents")
print(f"{bundle}: {len(files)} files")
