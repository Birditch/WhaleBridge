"""Disposable three-node setups: containers with netem, or plain processes."""
from __future__ import annotations

import collections
import contextlib
import hashlib
import ipaddress
import json
import os
from pathlib import Path
import platform
import re
import secrets
import shutil
import socket
import subprocess
import threading
import time
import urllib.request

from . import core
from .core import BenchError, call, say
from .profiles import Net

ROLES = ("access", "relay", "device")
HOST = "127.0.0.1"


class BridgeConfig:
    """Edits the flat YAML written by "init" without a YAML library. Values are
    replaced as JSON, which is valid YAML, everything else stays as generated,
    including keys this script has never heard of."""

    def __init__(self, text):
        self.blocks = collections.OrderedDict()
        key = None
        for line in text.splitlines():
            if m := re.match(r"^([a-z_]+):", line):
                key = m[1]
                self.blocks[key] = [line]
            elif line.strip():
                self.blocks[key].append(line)

    def set(self, key, value):
        self.blocks[key] = [f"{key}: {value if isinstance(value, (str, int)) else json.dumps(value)}"]

    def pins(self):
        """The generated block is "id:" followed by a list of fingerprints."""
        out, name = {}, None
        for line in self.blocks["pins"][1:]:
            if m := re.fullmatch(r"\s+([a-z][a-z0-9_-]*):", line):
                name = m[1]
            elif m := re.fullmatch(r"\s+- ([0-9a-f]{64})", line):
                out.setdefault(name, []).append(m[1])
        return out

    def text(self):
        return "\n".join(line for block in self.blocks.values() for line in block) + "\n"

    def facts(self):
        """Tuning values only: no addresses, identities or fingerprints."""
        hidden = {"role", "server", "listen", "admin", "pins", "routes"}
        return {k: b[0].split(":", 1)[1].strip() for k, b in self.blocks.items() if k not in hidden and len(b) == 1}


class Node:
    """One place where commands run: a container, or this machine."""

    def __init__(self, name, prefix, tool, run_dir):
        self.name, self.prefix, self.tool_path, self.run_dir = name, prefix, tool, run_dir

    def run(self, *argv, **kw):
        return call([*self.prefix, *argv], **kw)

    def tool(self, *args, **kw):
        """Runs wbbench and returns its JSON lines."""
        return core.json_lines(self.run(self.tool_path, *args, **kw).stdout)

    def stream(self, *args):
        return core.Stream([*self.prefix, self.tool_path, *args])

    def ctl(self, *args, **kw):
        rows = self.tool("ctl", "-sock", f"{self.run_dir}/agent.sock", *args, **kw)
        return rows[0] if rows else []

    def read(self, path):
        return self.run("cat", path).stdout


class Lab:
    """Common operations. Subclasses provide the nodes client, relay, ops and
    device, where ops observes the relay from outside its resource limits."""

    mode = "?"

    def __init__(self, binaries, tunnels=1, overrides=None):
        self.binaries = {role: Path(binaries[role]).resolve() for role in ROLES}
        for role, path in self.binaries.items():
            if not path.is_file():
                raise BenchError(f"{role} binary not found: {path.name}")
        self.tunnels = tunnels
        self.overrides = overrides or {}
        self.project = "wbbench-" + secrets.token_hex(4)
        self.work = core.WORK / self.project
        self.cleanup = contextlib.ExitStack()
        self.configs = {}
        self.versions = {}
        self.debug = {}
        self.secrets = []
        self.known_crashes = {}
        self.written = {}

    # Lifecycle

    def __enter__(self):
        try:
            self.work.mkdir(parents=True, mode=0o700)
            self.cleanup.callback(shutil.rmtree, self.work, ignore_errors=True)
            self.start()
        except BaseException:
            self.cleanup.close()
            raise
        return self

    def __exit__(self, *exc):
        self.cleanup.close()

    @property
    def device_names(self):
        return ["device"] if self.tunnels == 1 else [f"device{i:02d}" for i in range(1, self.tunnels + 1)]

    def copy_binaries(self, tool):
        """A private copy keeps a run consistent when dist/ is rebuilt meanwhile."""
        bin_dir = self.work / "bin"
        bin_dir.mkdir()
        for role, path in self.binaries.items():
            shutil.copyfile(path, bin_dir / role)
            (bin_dir / role).chmod(0o755)
        shutil.copyfile(tool, bin_dir / "wbbench")
        (bin_dir / "wbbench").chmod(0o755)
        return bin_dir

    def prepare_kit(self, execute, work, bin_dir, ports):
        """Creates one CA for all roles. The settings of each role come from the
        init command of that role's own binary, so a mixed-version lab gives
        every side the defaults it would have in the field."""
        args = lambda directory: ["init", "-dir", directory, "-server", ports["server"], "-listen", ports["listen"], "-admin", ports["admin"],
                                  "-target", ports["target"], "-local", ports["local"][0]]
        execute(f"{bin_dir}/relay", *args(f"{work}/kit"))
        kit = self.work / "kit"
        for role in ROLES:
            usage = execute(f"{bin_dir}/{role}", "run", "-h", check=False)
            self.debug[role] = "-debug" in usage.stdout + usage.stderr
            self.versions[role] = execute(f"{bin_dir}/{role}", "version").stdout.strip()
            execute(f"{bin_dir}/{role}", *args(f"{work}/defaults-{role}"))
            self.configs[role] = BridgeConfig((self.work / f"defaults-{role}" / role / "bridge.yaml").read_text())
            shutil.rmtree(self.work / f"defaults-{role}")
        issued = BridgeConfig((kit / "relay" / "bridge.yaml").read_text())
        self.configs["relay"].blocks["pins"] = issued.blocks["pins"]
        (kit / "devices").mkdir(mode=0o700)
        if self.tunnels == 1:
            (kit / "device").rename(kit / "devices" / "device")
        else:
            pins = {"home": issued.pins()["home"]}
            routes, local = [], []
            for i, name in enumerate(self.device_names):
                out = execute(f"{bin_dir}/device", "issue", "-ca", f"{work}/kit/offline", "-dir", f"{work}/kit/devices/{name}", "-id", name, "-role", "device",
                              "-server", ports["server"], "-route", f"t{i+1:02d}", "-target", ports["target"]).stdout
                pins[name] = re.findall(r"[0-9a-f]{64}", out)
                routes.append({"name": f"t{i+1:02d}", "device": name, "access": ["home"]})
                local.append({"name": f"t{i+1:02d}", "local": ports["local"][i]})
            shutil.rmtree(kit / "device")
            self.configs["relay"].set("pins", pins)
            self.configs["relay"].set("routes", routes)
            self.configs["access"].set("routes", local)
        # The CA key is not needed any more, it exists for seconds only.
        shutil.rmtree(kit / "offline")
        self.secrets.append((kit / "relay" / "admin.token").read_text().strip())
        self.ports = ports
        self.write_configs(self.overrides)
        for role in ("relay", "access"):
            execute(f"{bin_dir}/{role}", "check", "-config", f"{work}/kit/{role}/bridge.yaml")
        execute(f"{bin_dir}/device", "check", "-config", f"{work}/kit/devices/{self.device_names[0]}/bridge.yaml")

    def write_configs(self, overrides):
        """overrides maps a role, or "*" for all roles, to YAML keys."""
        self.active, files = {}, {}
        for role in ROLES:
            c = BridgeConfig(self.configs[role].text())
            for key, value in {**overrides.get("*", {}), **overrides.get(role, {})}.items():
                c.set(key, value)
            self.active[role] = c.facts()
            if role != "device":
                files[f"{role}/bridge.yaml"] = c.text()
                continue
            for i, name in enumerate(self.device_names):
                if self.tunnels > 1:
                    c.set("routes", [{"name": f"t{i+1:02d}", "target": self.ports["target"]}])
                files[f"devices/{name}/bridge.yaml"] = c.text()
        changed = {name: text for name, text in files.items() if text != self.written.get(name)}
        for name, text in changed.items():
            (self.work / "kit" / name).write_text(text)
        self.written |= changed
        if changed:
            self.await_visible(changed)

    def await_visible(self, files):
        """Returns when the processes under test will read the new content."""

    def write_agent(self, node, specs, run_dir):
        path = self.work / "lab"
        path.mkdir(exist_ok=True)
        rows = [dict(name=name, argv=[str(a) for a in argv], auto=auto, log=f"{run_dir}/{name}.log") for name, argv, auto in specs]
        (path / f"{node}.json").write_text(json.dumps(rows))

    def tunnel_command(self, binary, config, role, debug_port, *flags):
        argv = [binary, "run", *flags, "-config", config]
        if self.debug[role]:
            argv[2:2] = ["-debug", f"{HOST}:{debug_port}"]
        return argv

    # Operations

    def restart_tunnel(self, overrides=None):
        """Fresh processes for every measurement: no leftovers in pools, burst
        windows or TLS caches from the previous one."""
        self.client.ctl("destroy", "access")
        self.device.ctl("destroy", "device*")
        self.relay.ctl("destroy", "relay")
        self.forget_paths()
        if overrides is not None:
            self.write_configs(overrides)
        self.relay.ctl("start", "relay")
        self.device.ctl("start", "device*")
        self.client.ctl("start", "access")

    def forget_paths(self):
        """Drops what the kernels have learned about the lines."""

    def diagnose_flags(self):
        return ["-url", f"http://{self.ports['admin']}/diagnose", "-token", self.token_path]

    def ready(self, timeout=60):
        pool = int(self.active["relay"].get("pool", 8))
        warm = int(self.active["access"].get("pool", 8))
        return self.ops.tool("ready", *self.diagnose_flags(), "-spare", pool, "-warm", warm, "-timeout", f"{timeout}s", timeout=timeout + 30)[0]

    def accesses(self):
        return ",".join(self.ports["local"][:self.tunnels])

    @contextlib.contextmanager
    def sampling(self, interval="500ms"):
        """Collects the resource usage of the three processes while the body runs."""
        streams = {}
        try:
            for role, node, name in (("access", self.client, "access"), ("relay", self.ops, "relay"), ("device", self.device, self.device_names[0])):
                extra = ["-cgroup"] if role == "relay" and self.mode == "docker" else []
                if self.debug[role]:
                    extra += ["-debug", f"http://{HOST}:{self.debug_ports[role]}/debug/stats"]
                streams[role] = node.stream("sample", "-sock", f"{node.run_dir}/agent.sock", "-name", name, "-interval", interval, *extra)
            for s in streams.values():
                s.wait(lambda rows: rows, 10)
            yield streams
        finally:
            for s in streams.values():
                s.stop(10)

    def ledger(self, run):
        text = self.device.run(*self.fetch, f"http://{self.ports['control']}/ledger?run={run}").stdout
        return json.loads(text)

    def logs(self):
        """Process output for troubleshooting. The binaries never log secrets."""
        out = {}
        for node, names in ((self.client, ["access"]), (self.relay, ["relay"]), (self.device, self.device_names[:2] + ["target"])):
            for name in names:
                with contextlib.suppress(BenchError):
                    out[name] = node.run("tail", "-n", "12", f"{node.run_dir}/{name}.log").stdout.splitlines()
        return out

    def crashes(self):
        """Exits that no test step asked for, since the previous call."""
        out = {}
        for node in dict.fromkeys((self.client, self.relay, self.device)):
            for p in node.ctl("list"):
                total = p.get("crashes", 0)
                if new := total - self.known_crashes.get(p["name"], 0):
                    out[p["name"]] = {"crashes": new, "code": p.get("code", "")}
                self.known_crashes[p["name"]] = total
        return out

    def noise(self):
        """Competing load right now, see core.noise_between."""
        return {"at": time.monotonic(), "host_load": core.load_average()}

    def facts(self):
        return {"mode": self.mode, "tunnels": self.tunnels,
                "binaries": {role: {"sha256": core.sha256(self.work / "bin" / role), "version": self.versions[role], "debug_stats": self.debug[role]} for role in ROLES},
                "config": self.active, "host": core.host_facts()}


# Containers

def docker(*args, **kw):
    return call(["docker", *args], **kw)


def lab_image():
    """Builds the small tool image once per Dockerfile version."""
    recipe = core.BENCH / "lab" / "Dockerfile"
    tag = "wbbench-lab:" + core.sha256(recipe)[:12]
    if docker("image", "inspect", tag, check=False).returncode:
        say("building lab image (needs a package mirror once)")
        docker("build", "-q", "-t", tag, "-f", recipe, recipe.parent, timeout=600)
    return tag


def used_networks():
    names = docker("network", "ls", "-q").stdout.split()
    text = docker("network", "inspect", *names).stdout if names else "[]"
    out = []
    for n in json.loads(text):
        for c in (n.get("IPAM") or {}).get("Config") or []:
            with contextlib.suppress(ValueError, KeyError):
                out.append(ipaddress.ip_network(c["Subnet"]))
    return out


compose_lock = threading.Lock()


class DockerLab(Lab):
    mode = "docker"
    debug_ports = {"access": 6061, "relay": 6062, "device": 6063}
    token_path = "/etc/whalebridge/admin.token"
    fetch = ("wget", "-q", "-O", "-")

    def __init__(self, binaries, tunnels=1, overrides=None, net=None, relay_cpus="0.7", relay_memory="160m", relay_pids="96"):
        super().__init__(binaries, tunnels, overrides)
        self.net_profile = net or Net("rtt050", "RTT 50 ms", 50)
        self.limits = {"cpus": relay_cpus, "memory": relay_memory, "pids": relay_pids}

    def start(self):
        self.image = lab_image()
        info = json.loads(docker("info", "--format", "{{json .}}").stdout)
        arch = core.ARCH.get(info["Architecture"])
        if not arch:
            raise BenchError("unsupported Docker architecture")
        self.docker_facts = {"server": info["ServerVersion"], "kernel": info["KernelVersion"], "cpus": info["NCPU"], "memory_gib": round(info["MemTotal"] / 2**30, 1), "arch": arch, "cgroup": info.get("CgroupVersion")}
        self.copy_binaries(core.build_tool("linux", arch))

        def execute(program, *args, check=True):
            return docker("run", "--rm", "--network", "none", "-v", f"{self.work}:/work", "-v", f"{self.work}/bin:/opt/wb:ro", self.image, program, *args, check=check)

        self.execute = execute
        self.prepare_kit(execute, "/work", "/opt/wb", {
            "server": "relay:24443", "listen": "0.0.0.0:24443", "admin": f"{HOST}:19441", "target": f"{HOST}:18080", "control": f"{HOST}:18081",
            "local": [f"{HOST}:{17681 + i}" for i in range(max(self.tunnels, 1))]})
        run, etc = "/run/wb", "/etc/whalebridge"
        self.write_agent("client", [("access", self.tunnel_command("/opt/wb/access", f"{etc}/bridge.yaml", "access", 6061), True)], run)
        self.write_agent("relay", [("relay", self.tunnel_command("/opt/wb/relay", f"{etc}/bridge.yaml", "relay", 6062, "-container"), True)], run)
        target = ["/opt/wb/wbbench", "target", "-listen", self.ports["target"], "-control", self.ports["control"], "-ledger", f"{run}/ledger"]
        self.write_agent("device", [("target", target, True)] + [
            (name, self.tunnel_command("/opt/wb/device", f"{etc}/{name}/bridge.yaml", "device", 6063 + i), True) for i, name in enumerate(self.device_names)], run)
        # Two labs of one machine must not pick the same free subnet.
        with compose_lock:
            self.choose_subnets()
            self.env = dict(os.environ, WBBENCH_PROJECT=self.project, WBBENCH_IMAGE=self.image, WBBENCH_WORK=str(self.work),
                            WBBENCH_RELAY_CPUS=self.limits["cpus"], WBBENCH_RELAY_MEMORY=self.limits["memory"], WBBENCH_RELAY_PIDS=self.limits["pids"], **self.addresses)
            self.compose = ["docker", "compose", "-p", self.project, "-f", str(core.BENCH / "lab" / "compose.yaml")]
            self.cleanup.callback(self.remove)
            call([*self.compose, "up", "-d", "--no-build", "--quiet-pull"], env=self.env, timeout=180)
        node = lambda service, name=None: Node(name or service, ["docker", "exec", "-i", f"{self.project}-{service}-1"], "/opt/wb/wbbench", run)
        self.client, self.relay, self.device = node("client"), node("relay"), node("device")
        self.ops = node("relay-ops", "ops")
        for n in (self.client, self.relay, self.device):
            self.await_agent(n)
        self.shape(self.net_profile)

    def await_visible(self, files):
        """The virtual machine behind Docker may remember the old size of a
        shared file for a moment. A configuration that has just grown would then
        lose its last line, or worse, still parse."""
        wanted = {hashlib.sha256(text.encode()).hexdigest() + f"  /work/kit/{name}" for name, text in files.items()}
        end = time.monotonic() + 30
        while not wanted <= set(self.execute("sha256sum", *(row.split("  ")[1] for row in wanted), check=False).stdout.splitlines()):
            if time.monotonic() > end:
                raise BenchError("a changed configuration did not become visible inside Docker")
            time.sleep(.2)

    def choose_subnets(self):
        taken = used_networks()
        chosen = []
        for _ in range(500):
            n = ipaddress.ip_network(f"10.254.{secrets.randbelow(256)}.{8 * secrets.randbelow(32)}/29")
            if not any(n.overlaps(t) for t in taken + chosen):
                chosen.append(n)
            if len(chosen) == 2:
                break
        else:
            raise BenchError("no free /29 inside 10.254.0.0/16")
        cn, jp = chosen
        self.subnets = {"cn": str(cn), "jp": str(jp)}
        self.addresses = {"WBBENCH_CN_SUBNET": str(cn), "WBBENCH_CN_RELAY": str(cn[2]), "WBBENCH_CN_CLIENT": str(cn[3]),
                          "WBBENCH_JP_SUBNET": str(jp), "WBBENCH_JP_RELAY": str(jp[2]), "WBBENCH_JP_DEVICE": str(jp[3])}

    def await_agent(self, node):
        end = time.monotonic() + 20
        while True:
            try:
                return node.ctl("list")
            except BenchError as e:
                if time.monotonic() > end:
                    logs = docker("logs", "--tail", "5", node.prefix[-1], check=False)
                    raise BenchError(f"agent of {node.name} did not start: {e}\n{logs.stdout}{logs.stderr}") from None
                time.sleep(.2)

    def detach(self, node, *args):
        """Starts a helper that outlives this script's connection to Docker."""
        docker("exec", "-d", node.prefix[-1], node.tool_path, *args)

    def remove(self):
        p = call([*self.compose, "down", "-v", "--timeout", "3", "--remove-orphans"], env=self.env, timeout=120, check=False)
        if p.returncode:
            say("cleanup failed, run: python3 bench/cleanup.py", self.project)

    def shape(self, net):
        """Applies one network condition to both ends of both lines. Returns
        what the kernel reports afterwards, which goes into the results."""
        self.net_profile = net
        shown = {}
        for tag, ends, (base, dark) in (("cn", (self.client, self.ops), net.shape()), ("jp", (self.device, self.ops), net.jp_shape())):
            for node in ends:
                text = node.tool("net", "-tag", tag, "-cidr", self.subnets[tag], "-base", base, "-dark", dark)[0]["qdisc"]
                shown[f"{tag}/{'relay' if node is self.ops else node.name}"] = re.sub(r"^qdisc (\w+) \w+: root refcnt \d+ | seed \d+", r"\1 ", text).strip()
        return shown

    def forget_paths(self):
        # Linux remembers congestion window, threshold and round trip time per
        # destination and starts new connections with them. After a lossy cell
        # the next one would begin with a handicap.
        for node in (self.client, self.ops, self.device):
            node.run("ip", "tcp_metrics", "flush")

    def ping(self, count=20, interval=.05):
        """Measured round trips, the proof that netem is active."""
        out = {}
        for tag, node, address in (("cn", self.client, "WBBENCH_CN_RELAY"), ("jp", self.device, "WBBENCH_JP_RELAY")):
            text = node.run("ping", "-n", "-c", count, "-i", interval, "-W", "2", self.addresses[address], check=False, timeout=60).stdout
            times = [float(v) for v in re.findall(r"time=([0-9.]+)", text)]
            out[tag] = {"sent": count, "received": len(times), "min_ms": min(times, default=None), "p50_ms": core.nearest_rank(times, .5), "p95_ms": core.nearest_rank(times, .95), "max_ms": max(times, default=None)}
        return out

    def noise(self):
        """The kernel counts the time in which some task of the whole virtual
        machine was ready to run but had no CPU. It includes this lab's own
        processes and those of every other container."""
        text = self.ops.run("cat", "/proc/pressure/cpu", "/proc/loadavg", check=False).stdout
        some, load = re.search(r"^some .*total=(\d+)", text, re.M), re.search(r"^([0-9.]+) [0-9.]+ [0-9.]+ \d", text, re.M)
        return super().noise() | ({"vm_load": float(load[1]), "cpu_wait_us": int(some[1])} if some and load else {})

    def facts(self):
        limits = {}
        for file in ("cpu.max", "memory.max", "memory.swap.max", "pids.max"):
            limits[file] = self.relay.run("cat", f"/sys/fs/cgroup/{file}", check=False).stdout.strip()
        kernel = self.client.run("sysctl", "-n", "net.ipv4.tcp_congestion_control", "net.ipv4.tcp_rmem", "net.ipv4.tcp_wmem", "net.ipv4.tcp_slow_start_after_idle").stdout.split("\n")
        return super().facts() | {"docker": self.docker_facts, "relay_limits": self.limits | {"cgroup": limits},
                                  "tcp": dict(zip(("congestion_control", "rmem", "wmem", "slow_start_after_idle"), (v.replace("\t", " ") for v in kernel)))}


# Plain processes

class LocalLab(Lab):
    """Native processes on dynamic loopback ports for quick comparisons. The
    optional delay comes from a userspace proxy, see wbbench/link.go."""

    mode = "local"
    fetch = ("curl", "-sf", "--max-time", "10")

    def __init__(self, binaries, tunnels=1, overrides=None, net=None):
        super().__init__(binaries, tunnels, overrides)
        self.net_profile = net or Net("loopback", "本机回环，无时延", 0, jp_rtt=0)

    def start(self):
        goos, goarch = platform.system().lower(), core.ARCH[platform.machine().lower()]
        bin_dir = self.copy_binaries(core.build_tool(goos, goarch))
        self.held = []
        port = self.reserve
        relay, link = port(), port()
        self.debug_ports = {role: port() for role in ROLES}
        self.link_control = f"{HOST}:{port()}"

        def execute(program, *args, check=True):
            return call([program, *args], check=check)

        self.prepare_kit(execute, self.work, bin_dir, {
            "server": f"{HOST}:{relay}", "listen": f"{HOST}:{relay}", "admin": f"{HOST}:{port()}", "target": f"{HOST}:{port()}", "control": f"{HOST}:{port()}",
            "local": [f"{HOST}:{port()}" for _ in range(self.tunnels)]})
        # The access side talks to the relay through the delay proxy. The name in
        # the relay certificate is the address, so only the port changes.
        self.configs["access"].set("server", f"{HOST}:{link}")
        self.write_configs(self.overrides)
        self.token_path = str(self.work / "kit" / "relay" / "admin.token")
        # Unix socket paths are limited to about 100 bytes on macOS.
        run = Path("/tmp") / self.project
        run.mkdir(mode=0o700)
        self.cleanup.callback(shutil.rmtree, run, ignore_errors=True)
        tool = str(bin_dir / "wbbench")
        net = self.net_profile
        specs = [
            ("target", [tool, "target", "-listen", self.ports["target"], "-control", self.ports["control"], "-ledger", run / "ledger"], True),
            ("link", [tool, "link", "-listen", f"{HOST}:{link}", "-dial", f"{HOST}:{relay}", "-control", self.link_control, "-rtt", f"{net.rtt:g}ms", "-jitter", f"{net.jitter:g}ms"], True),
            ("relay", self.tunnel_command(bin_dir / "relay", self.work / "kit/relay/bridge.yaml", "relay", self.debug_ports["relay"]), True),
            *((name, self.tunnel_command(bin_dir / "device", self.work / f"kit/devices/{name}/bridge.yaml", "device", self.debug_ports["device"] if i == 0 else 0), True) for i, name in enumerate(self.device_names)),
            ("access", self.tunnel_command(bin_dir / "access", self.work / "kit/access/bridge.yaml", "access", self.debug_ports["access"]), True),
        ]
        self.write_agent("local", specs, run)
        for s in self.held:
            s.close()
        self.agent = subprocess.Popen([tool, "agent", "-parent", "-config", self.work / "lab/local.json", "-sock", run / "agent.sock", "-events", run / "events.jsonl"], stdin=subprocess.PIPE)
        self.cleanup.callback(self.finish)
        self.client = self.relay = self.ops = self.device = Node("local", [], tool, str(run))
        end = time.monotonic() + 10
        while not (run / "agent.sock").exists():
            if time.monotonic() > end or self.agent.poll() is not None:
                raise BenchError("local agent did not start")
            time.sleep(.05)

    def reserve(self):
        while True:
            s = socket.socket()
            s.bind((HOST, 0))
            number = s.getsockname()[1]
            if number in core.RESERVED_PORTS:
                s.close()
                continue
            self.held.append(s)
            return number

    def finish(self):
        self.agent.stdin.close()
        try:
            self.agent.wait(15)
        except subprocess.TimeoutExpired:
            self.agent.kill()
            self.agent.wait()

    def detach(self, node, *args):
        p = subprocess.Popen([node.tool_path, *[str(a) for a in args]], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

        def end():
            p.terminate()
            p.wait()
        self.cleanup.callback(end)

    def shape(self, net):
        self.net_profile = net
        request = urllib.request.Request(f"http://{self.link_control}/set?rtt={net.rtt:g}ms&jitter={net.jitter:g}ms&down=false&dark=false", method="POST")
        urllib.request.urlopen(request, timeout=5).close()
        return {"cn/link": f"userspace proxy, rtt {net.rtt:g} ms"}

    def ping(self, count=0, interval=0):
        return {}
