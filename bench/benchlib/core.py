"""Paths, processes, statistics and result hygiene."""
from __future__ import annotations

import datetime
import getpass
import gzip
import hashlib
import json
import math
import os
from pathlib import Path
import platform
import re
import signal
import statistics
import subprocess
import sys
import threading
import time

ROOT = Path(__file__).resolve().parents[2]
BENCH = ROOT / "bench"
WORK = BENCH / ".work"
RESULTS = ROOT / "docs" / "results" / "v0.3.0"
# Ports of real services on this machine. The local mode never binds them.
RESERVED_PORTS = {21006, 22006, 24443, 19441, 6768, 17681}
# Largest file scripts/package.py accepts.
PUBLISHABLE = 1 << 20
ARCH = {"amd64": "amd64", "x86_64": "amd64", "arm64": "arm64", "aarch64": "arm64"}


# Set when the run is being abandoned. Waiting threads return early, so that
# their labs are removed within seconds instead of after the whole queue.
stopping = threading.Event()


class BenchError(RuntimeError):
    """An expected failure, printed without a traceback."""


def say(*parts):
    print(time.strftime("%H:%M:%S"), *parts, file=sys.stderr, flush=True)


def call(argv, *, timeout=120, check=True, data=None, env=None, cwd=None):
    """Runs a command and returns its result. Output only appears on failure."""
    argv = [str(a) for a in argv]
    try:
        p = subprocess.run(argv, capture_output=True, timeout=timeout, input=data, env=env, cwd=cwd)
    except subprocess.TimeoutExpired:
        raise BenchError(f"timeout after {timeout}s: {' '.join(argv[:8])}") from None
    p.stdout, p.stderr = p.stdout.decode(errors="replace"), p.stderr.decode(errors="replace")
    if check and p.returncode:
        raise BenchError(f"{' '.join(argv[:12])}\n{p.stdout[-1500:]}{p.stderr[-1500:]}")
    return p


def json_lines(text):
    return [json.loads(row) for row in text.splitlines() if row.startswith("{") or row.startswith("[")]


class Stream:
    """A running helper that prints JSON lines. Closing its stdin ends it, which
    also works across "docker exec", where killing the client would not."""

    def __init__(self, argv):
        self.argv = [str(a) for a in argv]
        self.rows = []
        self.changed = threading.Condition()
        self.closed = False
        self.process = subprocess.Popen(self.argv, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        self.errors = b""
        self.threads = [threading.Thread(target=self._read, daemon=True), threading.Thread(target=self._drain, daemon=True)]
        for t in self.threads:
            t.start()

    def _read(self):
        for raw in self.process.stdout:
            try:
                row = json.loads(raw)
            except ValueError:
                continue
            with self.changed:
                self.rows.append(row)
                self.changed.notify_all()
        with self.changed:
            self.closed = True
            self.changed.notify_all()

    def _drain(self):
        self.errors = self.process.stderr.read()[-2000:]

    def snapshot(self):
        with self.changed:
            return list(self.rows)

    def wait(self, condition, timeout):
        """Blocks until condition(rows) is true. Returns whether it became true."""
        end = time.monotonic() + timeout
        with self.changed:
            while not condition(self.rows):
                left = end - time.monotonic()
                if left <= 0 or self.closed or stopping.is_set():
                    return bool(condition(self.rows))
                self.changed.wait(min(left, 1))
        return True

    def stop(self, timeout=30):
        try:
            self.process.stdin.close()
        except OSError:
            pass
        try:
            self.process.wait(timeout)
        except subprocess.TimeoutExpired:
            self.process.kill()
            self.process.wait()
        for t in self.threads:
            t.join(5)
        return self.snapshot()


def cli(main):
    """Entry point of all scripts. The labs are context managers, so they are
    already gone when one of these exceptions arrives here."""
    try:
        main()
    except BenchError as e:
        sys.exit(f"error: {e}")
    except KeyboardInterrupt:
        sys.exit("interrupted, the lab has been removed")


def terminate_cleanly():
    """Turns SIGTERM into a normal exit, so that context managers clean up."""
    def leave(number, _frame):
        raise SystemExit(128 + number)
    signal.signal(signal.SIGTERM, leave)


def utc():
    return datetime.datetime.now(datetime.timezone.utc).isoformat(timespec="seconds")


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        while block := f.read(1 << 20):
            h.update(block)
    return h.hexdigest()


def fingerprint(value):
    """Short ID of everything that has to stay the same within one label."""
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()[:12]


def build_tool(goos, goarch):
    """Compiles wbbench for one platform. Unchanged sources come from Go's cache."""
    out = WORK / "cache" / f"wbbench-{goos}-{goarch}"
    out.parent.mkdir(parents=True, exist_ok=True)
    env = dict(os.environ, CGO_ENABLED="0", GOOS=goos, GOARCH=goarch, GOWORK="off")
    call(["go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, "."], cwd=BENCH / "wbbench", env=env, timeout=300)
    return out


# Statistics

def nearest_rank(values, p):
    """Ascending order, item ceil(p*n), the same rule as wbbench."""
    if not values:
        return None
    rows = sorted(values)
    return rows[min(max(math.ceil(p * len(rows) - 1e-9), 1), len(rows)) - 1]


def spread(values):
    """Median of the rounds with their full range. Three to ten rounds are too
    few for a confidence interval, so the range is shown as it is."""
    rows = [v for v in values if v is not None]
    if not rows:
        return None
    return {"median": round(statistics.median(rows), 3), "min": round(min(rows), 3), "max": round(max(rows), 3),
            "rounds": [None if v is None else round(v, 3) for v in values]}


def slope(points):
    """Least squares over (x, y). Returns slope per x unit, intercept and R²."""
    n = len(points)
    if n < 3:
        return None
    mx, my = sum(p[0] for p in points) / n, sum(p[1] for p in points) / n
    sxx = sum((x - mx) ** 2 for x, _ in points)
    sxy = sum((x - mx) * (y - my) for x, y in points)
    syy = sum((y - my) ** 2 for _, y in points)
    if sxx == 0:
        return None
    k = sxy / sxx
    return {"slope": k, "intercept": my - k * mx, "r2": 1.0 if syy == 0 else sxy * sxy / (sxx * syy), "n": n}


def rank_test(a, b):
    """Two-sided Mann-Whitney U over two groups of rounds: how likely two
    samples of one distribution differ in rank at least this much. Exact where
    no value occurs twice, otherwise the normal approximation with the tie and
    continuity corrections. With three rounds a side it cannot go below 0.1."""
    a, b = ([v for v in rows if v is not None] for rows in (a, b))
    n, m = len(a), len(b)
    if not n or not m:
        return None
    pooled, rank, ties, i = sorted(a + b), {}, 0, 0
    while i < n + m:
        j = i
        while j < n + m and pooled[j] == pooled[i]:
            j += 1
        rank[pooled[i]] = (i + j + 1) / 2
        ties += (j - i) ** 3 - (j - i)
        i = j
    u = sum(rank[v] for v in a) - n * (n + 1) / 2
    if not ties:
        # ways[i][j][k]: orderings of i and j values in which U comes out as k
        ways = [[[1]] * (m + 1)] + [[[1]] + [None] * m for _ in range(n)]
        for i in range(1, n + 1):
            for j in range(1, m + 1):
                ways[i][j] = [(ways[i - 1][j][k - j] if k >= j else 0) + (ways[i][j - 1][k] if k <= i * (j - 1) else 0) for k in range(i * j + 1)]
        row, k = ways[n][m], round(u)
        return {"u": u, "p": min(1.0, 2 * min(sum(row[:k + 1]), sum(row[k:])) / math.comb(n + m, n)), "exact": True}
    sd = math.sqrt(n * m / 12 * (n + m + 1 - ties / ((n + m) * (n + m - 1))))
    z = max(abs(u - n * m / 2) - .5, 0) / sd if sd else 0
    return {"u": u, "p": math.erfc(z / math.sqrt(2)), "exact": False}


# Delivery ledger

def expand(ranges):
    out = set()
    for a, b in ranges or []:
        out.update(range(a, b))
    return out


def reconcile(lanes, ledger_run):
    """Compares the sender's book with what the target application received.

    replayed           IDs the target saw more than once, must be 0
    lost_after_success requests the client counted as good although the target
                       never saw them, must be 0
    delivered_failed   the target got the request but the client saw an error.
                       Allowed: an interrupted request is never repeated by the
                       tunnel, and the application has to find out itself
    """
    out = dict(attempted=0, client_failed=0, delivered=0, replayed=0, lost_after_success=0, delivered_failed=0, partial=0)
    for lane, book in lanes.items():
        seen = (ledger_run or {}).get(lane, {})
        failed = set(book.get("failed") or [])
        missing = expand(seen.get("missing")) | set(range(seen.get("next", 0), book["attempted"]))
        out["attempted"] += book["attempted"]
        out["client_failed"] += len(failed)
        out["delivered"] += seen.get("unique", 0)
        out["replayed"] += seen.get("duplicates", 0)
        out["partial"] += seen.get("partial", 0)
        out["lost_after_success"] += len(missing - failed)
        out["delivered_failed"] += len(failed - missing)
    return out


# Results

def host_facts():
    facts = {"os": f"{platform.system()} {platform.release()}", "arch": platform.machine(), "cpus": os.cpu_count(), "python": platform.python_version()}
    if platform.system() == "Darwin":
        facts["cpu"] = call(["sysctl", "-n", "machdep.cpu.brand_string"], check=False).stdout.strip()
        facts["memory_gib"] = round(int(call(["sysctl", "-n", "hw.memsize"]).stdout) / 2**30, 1)
    return facts


def load_average():
    try:
        return round(os.getloadavg()[0], 2)
    except OSError:
        return None


def noise_between(a, b):
    """Competing load during a measurement, from two Lab.noise() readings."""
    out = {"host_load": max(a["host_load"], b["host_load"])}
    if "vm_load" in a:
        out["vm_load"] = max(a["vm_load"], b["vm_load"])
        out["vm_cpu_wait_pct"] = round((b["cpu_wait_us"] - a["cpu_wait_us"]) / (b["at"] - a["at"]) / 1e4, 1)
    return out


def noise_range(rows):
    """Range over all measurements of one label, for the environment record."""
    out = {}
    for key in ("host_load", "vm_load", "vm_cpu_wait_pct"):
        values = [r["noise"][key] for r in rows if key in r.get("noise", {})]
        if values:
            out[key] = spread(values) | {"rounds": len(values)}
    return out


def write_json(path, value):
    path.parent.mkdir(parents=True, exist_ok=True)
    text = json.dumps(value, ensure_ascii=False, indent=1)
    # Lists of plain values go on one line. Strings cannot be hit by mistake,
    # their line breaks are escaped.
    text = re.sub(r"\[\n\s*([^\[\]{}]*?)\n\s*\]", lambda m: "[" + re.sub(r"\n\s*", " ", m[1]) + "]", text)
    path.write_text(text + "\n")


def write_lines(path, rows, compress=False):
    path.parent.mkdir(parents=True, exist_ok=True)
    text = "".join(json.dumps(r, ensure_ascii=False, separators=(",", ":")) + "\n" for r in rows)
    if compress:
        # A fixed timestamp keeps repeated exports of the same data identical.
        with open(path, "wb") as f, gzip.GzipFile(fileobj=f, mode="wb", mtime=0, filename="") as z:
            z.write(text.encode())
    else:
        path.write_text(text)


def read_lines(path):
    opener = gzip.open if str(path).endswith(".gz") else open
    with opener(path, "rt") as f:
        return [json.loads(row) for row in f if row.strip()]


def write_rows(path, rows):
    """A JSON array with one record per line. Unlike JSON lines it may be
    published: scripts/package.py admits .json and .md results only."""
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("[\n" + ",\n".join(json.dumps(r, ensure_ascii=False, separators=(",", ":")) for r in rows) + "\n]\n")


def read_rows(path):
    return json.loads(path.read_text())


def raw_directory(directory):
    """Where a result keeps its bulky event data. The directory hides itself
    from Git, so that it stays on this machine and out of the release."""
    raw = directory / "raw"
    raw.mkdir(parents=True, exist_ok=True)
    (raw / ".gitignore").write_text("*\n")
    return raw


def assert_clean(directory, secrets=()):
    """Refuses to leave private material in a result directory."""
    words = {str(Path.home()), "/Users/", "/home/", "PRIVATE KEY", "BEGIN CERTIFICATE", platform.node().split(".")[0], *secrets}
    user = getpass.getuser()
    if len(user) > 3:
        words.add(user)
    pin = re.compile(r"(?<![0-9a-f])[0-9a-f]{64}(?![0-9a-f])")
    problems = []
    for path in sorted(Path(directory).rglob("*")):
        if not path.is_file():
            continue
        text = gzip.open(path, "rt").read() if path.suffix == ".gz" else path.read_text(errors="replace")
        for word in words:
            if word and word in text:
                problems.append(f"{path.name}: contains a private string ({word[:4]}…)")
        for hit in pin.findall(text):
            if f'"sha256": "{hit}"' not in text and f'"sha256":"{hit}"' not in text:
                problems.append(f"{path.name}: contains an unexpected 64-digit fingerprint")
                break
    if problems:
        raise BenchError("results are not clean:\n" + "\n".join(problems))
    for path in sorted(Path(directory).rglob("*")):
        if path.is_file() and "raw" not in path.relative_to(directory).parts and (path.suffix not in (".json", ".md") or path.stat().st_size > PUBLISHABLE):
            say(f"note: {path.name} cannot be published, scripts/package.py admits .json and .md up to 1 MiB")


def label_directory(label, parent=RESULTS):
    if not re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]{0,63}", label):
        raise BenchError("label may contain letters, digits, dot, dash and underscore")
    return parent / label
