#!/usr/bin/env python3
"""NAT lab: whether two computers connect directly, and what happens when not.

Three Docker networks stand for the internet and two home networks. A container
between each home network and the "internet" translates addresses with the
kernel's own NAT, the way a home router does. The script starts a relay, a
device and an access side in them, changes how the routers behave, and writes
down what came of it: did the direct connection come about, how long did it
take, which way did the data go, how long does a round trip take.

It uses certificates generated for the run and a service that echoes. Nothing
here reaches a real relay, a real device or anybody's network.

  python3 bench/natlab/run.py                  # every scenario, about 4 minutes
  python3 bench/natlab/run.py cone-cone lan    # only these
  python3 bench/natlab/run.py --keep           # leave the containers for a look
  python3 bench/natlab/run.py --down           # remove what an earlier run left
  python3 bench/natlab/run.py --out r.json --md r.md   # keep the results
"""
from __future__ import annotations

import argparse
import base64
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

HERE = Path(__file__).resolve().parent
REPO = HERE.parent.parent
WORK = REPO / "bench" / ".work" / "natlab"
PROJECT = "wbnatlab"
NETS = {"wan": "203.0.113.0/24", "lan-a": "10.213.1.0/24", "lan-b": "10.213.2.0/24"}
RELAY = "203.0.113.10"
# The relay answers after this long, in each direction it sends: a path
# through it takes two of them longer than one that does not.
RELAY_DELAY_MS = 25
TCP, UDP = "127.0.0.1:17001", "127.0.0.1:17002"
ROUTES = ("lab", "labudp")


class LabError(Exception):
    pass


def say(text):
    print(text, file=sys.stderr, flush=True)


def call(argv, check=True, timeout=120, **kw):
    done = subprocess.run([str(a) for a in argv], capture_output=True, text=True, timeout=timeout, **kw)
    if check and done.returncode:
        raise LabError(f"{' '.join(str(a) for a in argv[:6])} …: {done.stderr.strip() or done.stdout.strip()}")
    return done


def docker(*args, **kw):
    return call(["docker", *args], **kw)


def compose(*args, **kw):
    env = dict(os.environ, NATLAB_PROJECT=PROJECT, NATLAB_IMAGE=image_tag(), NATLAB_WORK=str(WORK))
    return call(["docker", "compose", "-f", HERE / "compose.yaml", *args], env=env, **kw)


def image_tag():
    return "wbnatlab:" + hashlib.sha256((HERE / "Dockerfile").read_bytes()).hexdigest()[:12]


def inside(node, *argv, check=True, timeout=60):
    return docker("exec", f"{PROJECT}-{node}-1", *argv, check=check, timeout=timeout)


def sh(node, script, check=True, timeout=60):
    return inside(node, "sh", "-c", script, check=check, timeout=timeout)


def background(node, script):
    docker("exec", "-d", f"{PROJECT}-{node}-1", "sh", "-c", script)


# --- setting up ---------------------------------------------------------------

def prepare():
    info = json.loads(docker("info", "--format", "{{json .}}").stdout)
    arch = {"aarch64": "arm64", "arm64": "arm64", "x86_64": "amd64", "amd64": "amd64"}.get(info["Architecture"])
    if not arch:
        raise LabError("unsupported Docker architecture " + info["Architecture"])
    if docker("image", "inspect", image_tag(), check=False).returncode:
        say("building the lab image (needs a package mirror once)")
        docker("build", "-q", "-t", image_tag(), "-f", HERE / "Dockerfile", HERE, timeout=600)
    names = docker("network", "ls", "-q").stdout.split()
    for n in json.loads(docker("network", "inspect", *names).stdout if names else "[]"):
        if n["Name"].startswith(PROJECT + "_"):
            continue
        for c in (n.get("IPAM") or {}).get("Config") or []:
            taken = ipaddress.ip_network(c.get("Subnet", "255.255.255.255/32"), strict=False)
            for name, mine in NETS.items():
                if taken.version == 4 and taken.overlaps(ipaddress.ip_network(mine)):
                    raise LabError(f"the Docker network {n['Name']} already uses {taken}, which the lab needs for {name}")
    if WORK.exists():
        shutil.rmtree(WORK)
    for part in ("bin", "kit", "log"):
        (WORK / part).mkdir(parents=True)
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH=arch)
    say("building whale and natpeer for linux/" + arch)
    call(["go", "build", "-trimpath", "-o", WORK / "bin" / "whale", "./cmd/whale"], cwd=REPO, env=env, timeout=600)
    call(["go", "build", "-trimpath", "-o", WORK / "bin" / "natpeer", "."], cwd=HERE, env=env, timeout=600)
    docker("run", "--rm", "--network", "none", "-v", f"{WORK}:/work", "-v", f"{WORK}/bin:/opt/wb:ro", image_tag(),
           "/opt/wb/whale", "init", "-dir", "/work/kit/made", "-route", "lab", "-server", RELAY + ":24443",
           "-listen", "0.0.0.0:24443", "-target", "127.0.0.1:7001", "-local", TCP)
    for role in ("relay", "device", "access"):
        shutil.move(WORK / "kit" / "made" / role, WORK / "kit" / role)
    shutil.rmtree(WORK / "kit" / "made")  # the key of the lab's own authority is not needed again
    add_route("relay", ["    - name: labudp", "      device: japan", "      access:", "        - home"])
    add_route("device", ["    - name: labudp", "      target: 127.0.0.1:7002", "      proto: udp"])
    add_route("access", ["    - name: labudp", "      local: " + UDP, "      proto: udp"])
    commit = call(["git", "rev-parse", "--short=12", "HEAD"], cwd=REPO, check=False).stdout.strip()
    dirty = bool(call(["git", "status", "--porcelain", "--", "cmd", "internal", "go.mod", "go.sum"], cwd=REPO, check=False).stdout.strip())
    return {"docker": info["ServerVersion"], "kernel": info["KernelVersion"], "arch": arch, "commit": commit, "uncommittedChanges": dirty}


def add_route(role, lines):
    """Adds a second route to the flat YAML "init" wrote, where the first ends."""
    path = WORK / "kit" / role / "bridge.yaml"
    text = path.read_text().splitlines()
    start = text.index("routes:")
    end = next(i for i in range(start + 1, len(text) + 1) if i == len(text) or not text[i].startswith(" "))
    path.write_text("\n".join(text[:end] + lines + text[end:]) + "\n")


def configure(role, **keys):
    """Sets or removes top-level keys of a role's configuration."""
    path = WORK / "kit" / role / "bridge.yaml"
    text = [line for line in path.read_text().splitlines() if line.split(":")[0] not in keys]
    text += [f"{k}: {v}" for k, v in keys.items() if v is not None]
    path.write_text("\n".join(text) + "\n")


def up():
    compose("up", "-d", "--wait", timeout=300)
    for node, gateway in (("home", "10.213.1.2"), ("guest", "10.213.1.2"), ("away", "10.213.2.2")):
        sh(node, f"ip route replace default via {gateway}")
    sh("relay", f"tc qdisc replace dev eth0 root netem delay {RELAY_DELAY_MS}ms")


def down():
    compose("down", "-v", "--remove-orphans", check=False, timeout=120)


def router(node, lan, mode):
    """A home router. "cone" keeps one outside port for a socket whoever it
    talks to, which is what most do. "symmetric" takes a new one for every
    destination. "no-udp" lets no datagram through.

    Like a home router it takes nothing from outside for itself. That is more
    than tidiness here: a datagram the kernel accepted for the router, to a
    port nobody has opened yet from inside, is remembered as a connection of
    its own, and the socket that opens that port a moment later is given
    another one, as behind a symmetric NAT."""
    how = {"cone": "MASQUERADE", "symmetric": "MASQUERADE --random-fully", "no-udp": "MASQUERADE"}[mode]
    sh(node, f"""
wan=$(ip -o -4 addr show | awk '$4 ~ /^203\\.0\\.113\\./ {{print $2}}')
iptables -F; iptables -t nat -F; iptables -P FORWARD DROP
iptables -A INPUT -i $wan -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
iptables -A INPUT -i $wan -j DROP
{"iptables -A FORWARD -p udp -j DROP" if mode == "no-udp" else ""}
iptables -A FORWARD -s {lan} -o $wan -d {NETS["wan"]} -j ACCEPT
iptables -A FORWARD -i $wan -d {lan} -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
iptables -t nat -A POSTROUTING -s {lan} -o $wan -j {how}
""")


def stop_programs():
    nodes = ("relay", "home", "guest", "away", "pub")
    for node in nodes:
        sh(node, "killall -q whale natpeer; true", check=False)
    for node in nodes:
        # A relay lets what it carries end first. Nothing here is worth the wait.
        for _ in range(20):
            if not sh(node, "pgrep whale; pgrep natpeer", check=False).stdout.strip():
                break
            time.sleep(0.1)
        else:
            sh(node, "killall -q -9 whale natpeer; true", check=False)
            time.sleep(0.2)
        if sh(node, "pgrep whale; pgrep natpeer", check=False).stdout.strip():
            raise LabError("a program of the last scenario is still running on " + node)
        sh(node, "iptables -F", check=False)
    for node in ("nat-a", "nat-b"):
        # What the routers remember of the last scenario would let its
        # datagrams through in this one.
        sh(node, "iptables -F; iptables -t nat -F; iptables -P FORWARD DROP; conntrack -F 2>/dev/null; true", check=False)


def log_of(name):
    path = WORK / "log" / (name + ".log")
    return path.read_text(errors="replace") if path.exists() else ""


def start(node, role, name):
    (WORK / "log" / (name + ".log")).write_text("")
    background(node, f"exec /opt/wb/whale run -config /kit/{role}/bridge.yaml >> /log/{name}.log 2>&1")


def metrics():
    token = (WORK / "kit" / "relay" / "admin.token").read_text().strip()
    basic = base64.b64encode(f"admin:{token}".encode()).decode()
    done = inside("relay", "wget", "-q", "-O", "-", "--header", "Authorization: Basic " + basic, "http://127.0.0.1:19441/metrics", check=False)
    out = {}
    for line in done.stdout.splitlines():
        if line and not line.startswith("#"):
            key, _, value = line.rpartition(" ")
            out[key] = float(value)
    return out


def carried(m):
    return int(m.get('whalebridge_bytes_total{direction="up"}', 0) + m.get('whalebridge_bytes_total{direction="down"}', 0))


def wait_for(what, check, limit):
    end = time.monotonic() + limit
    while time.monotonic() < end:
        if (got := check()) is not None:
            return got
        time.sleep(0.05)
    raise LabError("timed out waiting for " + what)


def ask(node, rounds=30, wait=20, tcp=True, udp=True):
    argv = ["/opt/wb/natpeer", "ask", "-n", str(rounds), "-wait", f"{wait}s"]
    argv += (["-tcp", TCP] if tcp else []) + (["-udp", UDP] if udp else [])
    return json.loads(inside(node, *argv, timeout=wait * 2 + 60).stdout)


def outcome(name, since=0):
    """What the access side has said about each route since a place in its
    log: up, none, or nothing yet."""
    text = log_of(name)[since:]
    out = {}
    for route in ROUTES:
        state = None
        for line in text.splitlines():
            if f" {route} " not in line:
                continue
            if "(direct_up)" in line:
                state = "near" if "同一个网络内" in line else "public"
            elif "(direct_none)" in line:
                state = "none"
            elif "(direct_down)" in line:
                state = None
        out[route] = state
    return out


def settled(name, since=0):
    got = outcome(name, since)
    return got if all(got.values()) else None


def goes_direct(node):
    """Whether what the access side sends now goes past the relay, by
    measuring it: a few round trips on both routes, and the relay carried none
    of them. The log is no witness for this after the first time: a program
    writes the same line about the same route at most once in five seconds, so
    a direct connection that is back within that says nothing."""
    before = carried(metrics())
    said = ask(node, rounds=3, wait=10)
    time.sleep(0.3)
    if said["tcp"]["ok"] and said["udp"]["ok"] and carried(metrics()) == before:
        return said
    return None


# --- scenarios ----------------------------------------------------------------

def begin(a="cone", b="cone", relay_udp=True):
    """Routers as told, a relay, and the device behind router A, ready."""
    stop_programs()
    router("nat-a", NETS["lan-a"], a)
    router("nat-b", NETS["lan-b"], b)
    if not relay_udp:
        sh("relay", "iptables -A INPUT -p udp -j DROP")
    start("relay", "relay", "relay")
    wait_for("the relay to listen", lambda: True if "19441" in sh("relay", "netstat -ltn", check=False).stdout else None, 15)
    background("home", "exec /opt/wb/natpeer echo >> /log/echo.log 2>&1")
    start("home", "device", "device")
    wait_for("the device at the relay", lambda: True if metrics().get('whalebridge_routes{state="ready"}') == len(ROUTES) else None, 30)


def connect(node, limit=40):
    """Starts the access side, lets a connection through at once, as somebody
    who has just started the program would, and waits until it is known
    whether the two computers reach each other."""
    before = carried(metrics())
    begun = time.monotonic()
    start(node, "access", "access")
    first = ask(node, rounds=0, wait=20, udp=False)["tcp"]
    state = wait_for("the access side to say whether it is direct", lambda: settled("access"), limit)
    took = time.monotonic() - begun
    time.sleep(0.3)
    mid = metrics()
    said = ask(node)
    after = metrics()
    return {
        "direct": state, "settledAfterS": round(took, 1),
        "firstConnectionMs": first.get("firstMs"), "firstConnectionOk": first["ok"],
        "tcp": said["tcp"], "udp": said["udp"],
        "relayCarriedBytes": carried(after) - carried(mid), "relayCarriedBefore": carried(mid) - before,
        "directAtRelay": int(after.get("whalebridge_direct_connections", -1)),
    }


def plain(a, b, node, relay_udp=True):
    def run():
        begin(a, b, relay_udp)
        return connect(node)
    return run


def path_dies():
    """The direct connection is up and in use when the router stops letting
    datagrams through, and later lets them through again."""
    begin()
    out = connect("away")
    background("away", f"exec /opt/wb/natpeer hold -tcp {TCP} -for 90s > /log/hold.json 2>&1")
    wait_for("a connection to be held", lambda: True if '"held"' in log_of_file("hold.json") else None, 10)
    mark = len(log_of("access"))
    cut = time.time()
    sh("nat-b", "iptables -I FORWARD -p udp -j DROP")
    again = ask("away", rounds=10, wait=30)
    out["afterCut"] = {"newConnectionMs": again["tcp"]["firstMs"], "newConnectionOk": again["tcp"]["ok"], "tcpP50Ms": again["tcp"].get("p50Ms"),
                       "udpOk": again["udp"]["ok"], "udpFirstMs": again["udp"].get("firstMs"), "udpP50Ms": again["udp"].get("p50Ms")}
    broken = wait_for("the held connection to end", lambda: last_event("hold.json", "broken"), 60)
    out["afterCut"]["heldConnectionEndedAfterS"] = round(stamp(broken["at"]) - cut, 1)
    wait_for("the access side to notice", lambda: True if "(direct_down)" in log_of("access")[mark:] else None, 60)
    healed = time.monotonic()
    sh("nat-b", "iptables -D FORWARD -p udp -j DROP")
    back = wait_for("the direct connection to return", lambda: goes_direct("away"), 180)
    out["afterHeal"] = {"directAgain": True, "backAfterS": round(time.monotonic() - healed, 1),
                        "tcpP50Ms": back["tcp"].get("p50Ms"), "udpP50Ms": back["udp"].get("p50Ms")}
    return out


def relay_restarts():
    """The relay goes away while a direct connection is in use, and returns."""
    begin()
    out = connect("away")
    background("away", f"exec /opt/wb/natpeer hold -tcp {TCP} -for 90s > /log/hold.json 2>&1")
    wait_for("a connection to be held", lambda: True if '"held"' in log_of_file("hold.json") else None, 10)
    cut = time.time()
    sh("relay", "killall whale")
    broken = wait_for("the held connection to end", lambda: last_event("hold.json", "broken"), 60)
    out["relayStopped"] = {"heldConnectionEndedAfterS": round(stamp(broken["at"]) - cut, 1)}
    wait_for("the relay to be gone", lambda: True if not sh("relay", "pgrep whale", check=False).stdout.strip() else None, 60)
    back = time.monotonic()
    background("relay", "exec /opt/wb/whale run -config /kit/relay/bridge.yaml >> /log/relay.log 2>&1")
    wait_for("the relay to listen", lambda: True if "19441" in sh("relay", "netstat -ltn", check=False).stdout else None, 15)
    first = ask("away", rounds=3, wait=30)
    out["relayBack"] = {"firstConnectionOk": first["tcp"]["ok"] and first["udp"]["ok"], "firstConnectionAfterS": round(time.monotonic() - back, 1)}
    again = wait_for("the direct connection to return", lambda: goes_direct("away"), 120)
    out["relayBack"].update({"directAgain": True, "directAfterS": round(time.monotonic() - back, 1),
                             "tcpP50Ms": again["tcp"].get("p50Ms"), "udpP50Ms": again["udp"].get("p50Ms")})
    return out


def turned_off(role):
    def run():
        configure(role, direct="off")
        try:
            begin()
            before = carried(metrics())
            start("away", "access", "access")
            said = ask("away", wait=30)
            time.sleep(2)
            after = metrics()
            return {"direct": outcome("access"), "tcp": said["tcp"], "udp": said["udp"], "relayCarriedBytes": carried(after) - before,
                    "directAtRelay": int(after.get("whalebridge_direct_connections", -1))}
        finally:
            configure(role, direct=None)
    return run


def log_of_file(name):
    path = WORK / "log" / name
    return path.read_text(errors="replace") if path.exists() else ""


def last_event(name, event):
    for line in log_of_file(name).splitlines():
        try:
            got = json.loads(line)
        except ValueError:
            continue
        if got.get("event") == event:
            return got
    return None


def stamp(text):
    # RFC 3339 with nanoseconds, which fromisoformat does not take everywhere.
    head, _, frac = text.rstrip("Z").partition(".")
    return time.mktime(time.strptime(head, "%Y-%m-%dT%H:%M:%S")) - time.timezone + float("0." + (frac or "0"))


SCENARIOS = {
    "cone-cone": ("两台电脑各在一个普通家用路由器后面", plain("cone", "cone", "away")),
    "lan": ("两台电脑在同一个局域网里", plain("cone", "cone", "guest")),
    "public-cone": ("一台有公网地址，一台在普通路由器后面", plain("cone", "cone", "pub")),
    "public-symmetric": ("一台有公网地址，一台在对称型 NAT 后面", plain("symmetric", "cone", "pub")),
    "symmetric-cone": ("被连接的电脑在对称型 NAT 后面，另一台在普通路由器后面", plain("symmetric", "cone", "away")),
    "cone-symmetric": ("发起连接的电脑在对称型 NAT 后面，另一台在普通路由器后面", plain("cone", "symmetric", "away")),
    "symmetric-symmetric": ("两台电脑都在对称型 NAT 后面", plain("symmetric", "symmetric", "away")),
    "no-udp": ("发起连接的电脑所在的网络不放行 UDP", plain("cone", "no-udp", "away")),
    "relay-no-udp": ("中继的 UDP 端口没有开放，两台电脑在不同的网络", plain("cone", "cone", "away", relay_udp=False)),
    "relay-no-udp-lan": ("中继的 UDP 端口没有开放，两台电脑在同一个局域网", plain("cone", "cone", "guest", relay_udp=False)),
    "device-off": ("被连接的电脑设置了 direct: off", turned_off("device")),
    "relay-off": ("中继设置了 direct: off", turned_off("relay")),
    "path-dies": ("直连用到一半，路由器不再放行 UDP，之后又恢复", path_dies),
    "relay-restarts": ("直连用到一半，中继重启", relay_restarts),
}


# --- writing it down ----------------------------------------------------------

def ms(value):
    if value is None:
        return "—"
    return f"{value:.0f} ms" if value >= 10 else f"{value:.1f} ms"


def markdown(results):
    """The results as the tables of docs/results/direct/README.md."""
    host = results.get("host", {})
    lines = [
        f"<!-- python3 bench/natlab/run.py --out … --md …；whale {host.get('commit', '?')}"
        f"{'（有未提交的改动）' if host.get('uncommittedChanges') else ''}，Docker {host.get('docker', '?')}，"
        f"内核 {host.get('kernel', '?')}，{host.get('arch', '?')} -->",
        "",
        "| 场景 | 直连 | 多久有结论 | 第一个连接 | TCP 往返 | UDP 往返 | 这些往返里经中继的字节 |",
        "|---|---|---|---|---|---|---|",
    ]
    how = {"near": "直连，同一个网络内", "public": "直连，跨公网", "none": "打不通，经中继", None: "不直连，经中继"}
    for name, got in results["scenarios"].items():
        if "error" in got:
            lines.append(f"| {got['title']}<br>`{name}` | **没有跑完**：{got['error']} | | | | | |")
            continue
        states = set((got.get("direct") or {}).values())
        state = how.get(states.pop(), "?") if len(states) == 1 else "两条路由结果不一样"
        took = f"{got['settledAfterS']} s" if got.get("settledAfterS") is not None else "—"
        lines.append(f"| {got['title']}<br>`{name}` | {state} | {took} | {ms(got.get('firstConnectionMs'))} | "
                     f"{ms(got['tcp'].get('p50Ms'))} | {ms(got['udp'].get('p50Ms'))} | {got.get('relayCarriedBytes', '—')} |")
    cut, heal = (results["scenarios"].get("path-dies") or {}).get("afterCut"), (results["scenarios"].get("path-dies") or {}).get("afterHeal")
    if cut and heal:
        lines += [
            "",
            "直连用到一半，路由器不再放行 UDP（`path-dies`）：",
            "",
            "| 量的是什么 | 结果 |",
            "|---|---|",
            f"| 切断之后新开一条 TCP 连接，多久能用 | {ms(cut.get('newConnectionMs'))}，经中继 |",
            f"| 切断之后 UDP 第一个回应多久回来 | {ms(cut.get('udpFirstMs'))}，之后经中继，往返 {ms(cut.get('udpP50Ms'))} |",
            f"| 切断时正开着的那条 TCP 连接多久断开 | {cut.get('heldConnectionEndedAfterS')} s |",
            f"| 路由器恢复放行之后多久回到直连 | {heal.get('backAfterS')} s |",
        ]
    stopped, back = (results["scenarios"].get("relay-restarts") or {}).get("relayStopped"), (results["scenarios"].get("relay-restarts") or {}).get("relayBack")
    if stopped and back:
        lines += [
            "",
            "直连用到一半，中继重启（`relay-restarts`）：",
            "",
            "| 量的是什么 | 结果 |",
            "|---|---|",
            f"| 中继停下时正开着的那条 TCP 连接多久断开 | {stopped.get('heldConnectionEndedAfterS')} s |",
            f"| 中继回来之后多久能连（经中继） | {back.get('firstConnectionAfterS')} s 以内 |",
            f"| 中继回来之后多久回到直连 | {back.get('directAfterS')} s 以内 |",
        ]
    return "\n".join(lines) + "\n"


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("scenarios", nargs="*", help="which to run, default all: " + " ".join(SCENARIOS))
    p.add_argument("--keep", action="store_true", help="leave the containers running afterwards")
    p.add_argument("--down", action="store_true", help="remove the lab's containers and networks, and do nothing else")
    p.add_argument("--out", help="write the results to this JSON file")
    p.add_argument("--md", help="write the results as Markdown tables to this file")
    p.add_argument("--render", metavar="JSON", help="run nothing: read results written with --out and print them as Markdown tables")
    args = p.parse_args()
    if args.down:
        down()
        return 0
    if args.render:
        print(markdown(json.loads(Path(args.render).read_text())), end="")
        return 0
    unknown = [s for s in args.scenarios if s not in SCENARIOS]
    if unknown:
        p.error("unknown scenario: " + " ".join(unknown))
    results = {"relayDelayMs": RELAY_DELAY_MS, "scenarios": {}}
    failed = False
    try:
        results["host"] = prepare()
        down()
        up()
        for name in args.scenarios or SCENARIOS:
            title, run = SCENARIOS[name]
            say(f"{name}: {title}")
            try:
                got = run()
            except (LabError, subprocess.TimeoutExpired, KeyError) as e:
                got, failed = {"error": str(e)}, True
                say("  failed: " + str(e))
            got["title"] = title
            results["scenarios"][name] = got
            say("  " + json.dumps({k: v for k, v in got.items() if k != "title"}, ensure_ascii=False))
    finally:
        if not args.keep:
            stop_programs()
            down()
    text = json.dumps(results, ensure_ascii=False, indent=1) + "\n"
    if args.out:
        Path(args.out).write_text(text)
    if args.md:
        Path(args.md).write_text(markdown(results))
    print(text, end="")
    return 1 if failed else 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except LabError as e:
        say("natlab: " + str(e))
        sys.exit(1)
