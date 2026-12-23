#!/usr/bin/env python3
"""Isolated macOS comparison. Never opens an external socket or modifies network settings."""
import argparse
import asyncio as aio
import contextlib
import datetime
import hashlib
import json
import math
from pathlib import Path
import platform
import random
import re
import shutil
import socket
import statistics
import subprocess
import tempfile
import time

HOST = "127.0.0.1"
OLD_SHA = "0fe3af3a77967ab6720d67c544afc48a06f4f5996757d98debc2a9ffc40c3403"
clock = time.monotonic


def reserve():
    sock = socket.socket()
    sock.bind((HOST, 0))
    return sock


def address(port):
    return f"{HOST}:{port}"


async def echo(reader, writer):
    try:
        while b := await reader.read(65536):
            writer.write(b)
            await writer.drain()
    except ConnectionError:
        pass
    finally:
        writer.close()


class Link:
    """Ordered delivery after simulated loss and retransmission, no kernel packet filtering."""
    def __init__(self, dest):
        self.dest = dest
        self.random = random.Random(20261223)
        self.down = self.slow = False
        self.live = set()
        self.segments = self.losses = 0

    async def flow(self, reader, writer):
        queue = aio.Queue(128)

        async def produce():
            while b := await reader.read(1400 if self.slow else 65536):
                delay = 0
                if self.slow:
                    delay = self.random.uniform(.045, .095)
                    self.segments += 1
                    if self.random.random() < .02:
                        # Drop this synthetic segment, then deliver its replacement.
                        self.losses += 1
                        delay += .150
                await queue.put((clock() + delay, b))
            await queue.put(None)

        async def consume():
            while item := await queue.get():
                due, b = item
                if due > clock():
                    await aio.sleep(due - clock())
                writer.write(b)
                await writer.drain()
            writer.write_eof()

        async with aio.TaskGroup() as group:
            group.create_task(produce())
            group.create_task(consume())

    async def proxy(self, reader, writer):
        peers = [writer]
        self.live.add(writer)
        try:
            if self.down:
                return
            r, w = await aio.open_connection(HOST, self.dest)
            peers.append(w)
            self.live.add(w)
            async with aio.TaskGroup() as group:
                group.create_task(self.flow(reader, w))
                group.create_task(self.flow(r, writer))
        except (OSError, ExceptionGroup):
            pass
        finally:
            for w in peers:
                w.close()
                self.live.discard(w)


async def request(port, size=64):
    begin = clock()
    writer = None
    try:
        async with aio.timeout(6):
            reader, writer = await aio.open_connection(HOST, port)
            payload = b"x" * size
            writer.write(payload)
            await writer.drain()
            if await reader.readexactly(size) == payload:
                return round((clock() - begin) * 1000, 3)
    except (OSError, EOFError, TimeoutError):
        pass
    finally:
        if writer:
            writer.close()
    return None


def resources(procs):
    # macOS ps RSS is KiB. lsof -Ff also returns nonnumeric cwd/txt pseudo descriptors.
    samples = []
    for p in procs:
        pid = str(p.pid)
        cpu, rss = subprocess.check_output(["ps", "-p", pid, "-o", "%cpu=,rss="], text=True).split()
        fds = subprocess.check_output(["lsof", "-nP", "-a", "-p", pid, "-Ff"], text=True)
        samples.append([float(cpu), int(rss), sum(line[1:].isdigit() for line in fds.splitlines() if line.startswith("f"))])
    return samples


def summary(rows):
    valid = sorted(v for v in rows if v is not None)
    return dict(raw_ms=rows, n=len(rows), error_fraction=1-len(valid)/len(rows),
                median_ms=statistics.median(valid) if valid else None,
                p95_ms=valid[math.ceil(.95*len(valid))-1] if valid else None)


async def run(binary, old, idle, rate, pool):
    with tempfile.TemporaryDirectory(prefix="whalebridge-lab-") as tmp, contextlib.ExitStack() as cleanup:
        root = Path(tmp)
        sockets = [cleanup.enter_context(reserve()) for _ in range(5)]
        target, upstream, relay, local, admin = [s.getsockname()[1] for s in sockets]
        link = Link(relay)
        for i, handler in [(0, echo), (1, link.proxy)]:
            server = await aio.start_server(handler, sock=sockets[i])
            cleanup.callback(server.close)
        args = dict(cwd=root, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        if old:
            if hashlib.sha256(binary.read_bytes()).hexdigest() != OLD_SHA:
                raise ValueError("Unexpected baseline build")
            binary = Path(shutil.copyfile(binary, root / "legacy"))
            binary.chmod(0o700)
            subprocess.run([binary, "init", "--hosts", HOST], check=True, **args)
            cmds = [["server","--listen",address(relay),"--expose",address(local),
                     "--heartbeat","1s","--heartbeat-timeout","2s","--max-conns","256"],
                    ["client","--server",address(upstream),"--target",address(target),
                     "--pool",str(pool),"--max-conns","256","--retry-min","500ms","--retry-max","30s"]]
        else:
            subprocess.run([binary, "init", "-server",address(upstream), "-listen",address(relay),
                            "-target",address(target), "-local",address(local), "-admin",address(admin)],check=True,**args)
            cmds = []
            for role in ("relay","device","access"):
                file = root / "kit" / role / "bridge.yaml"
                config = file.read_text().replace("heartbeat: 15s","heartbeat: 1s").replace("pong: 6s","pong: 2s")
                config = re.sub(r"(?m)^pool: [0-9]+$",f"pool: {pool}",config)
                if rate is not None:
                    config = re.sub(r"(?m)^rate: [0-9]+$",f"rate: {rate}",config)
                if role == "access":
                    config = config.replace(address(upstream),address(relay))
                file.write_text(config)
                cmds.append(["run","-config",file])
        for sock in sockets[2:]:
            sock.close()
        procs = []

        def stop():
            for p in procs:
                if p.poll() is None:
                    p.terminate()
            for p in procs:
                try:
                    p.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    p.kill()
                    p.wait()
        cleanup.callback(stop)
        for cmd in cmds:
            procs.append(subprocess.Popen([binary,*cmd],**args))
        result = dict(product="revtcp orca-relay-1" if old else subprocess.check_output([binary,"version"],text=True).strip(),
                      binary_sha256=hashlib.sha256(binary.read_bytes()).hexdigest(),
                      at=datetime.datetime.now(datetime.timezone.utc).isoformat(),
                      os=platform.system(),arch=platform.machine(),pool=pool,rate=None if old else int(re.search(r"(?m)^rate: ([0-9]+)$",config)[1]),samples={})
        if not old:
            generated = (root / "kit" / "device" / "bridge.yaml").read_text()
            burst = re.search(r"(?m)^burst_pool: ([0-9]+)$",generated)
            result["burst_pool"] = int(burst[1]) if burst else 0
        started = clock()

        async def ready():
            start = clock()
            failures = 0
            while clock()-start < 35:
                if any(p.poll() is not None for p in procs):
                    raise RuntimeError("test process exited")
                if await request(local) is not None:
                    return dict(elapsed_ms=round((clock()-start)*1000,3), failed_probes=failures)
                failures += 1
                await aio.sleep(.08)
            raise TimeoutError("echo did not recover")

        result["startup"] = await ready()
        await aio.sleep(.5)
        result["serial"] = summary([await request(local) for _ in range(60)])
        result["parallel"] = summary(await aio.gather(*(request(local) for _ in range(24))))
        result["samples"]["rest"] = await aio.to_thread(resources, procs)
        reader, writer = await aio.open_connection(HOST, local)
        async def bulk():
            block = b"a" * 65536
            begin = clock()
            for _ in range(512):
                writer.write(block)
                await writer.drain()
                if await reader.readexactly(len(block)) != block:
                    raise ValueError("data mismatch")
            return round(32/(clock()-begin),3)
        async with aio.timeout(30):
            transfer = aio.create_task(bulk())
            await aio.sleep(.025)
            sampling = aio.create_task(aio.to_thread(resources, procs))
            result["mixed"] = summary(await aio.gather(*(request(local) for _ in range(20))))
            result["MiB_per_s"] = await transfer
            result["samples"]["bulk"] = await sampling
        result["idle_seconds"] = idle
        await aio.sleep(idle)
        writer.write(b"still")
        await writer.drain()
        result["idle_echo_ok"] = (await aio.wait_for(reader.readexactly(5), 5)) == b"still"
        writer.close()
        link.slow = True
        result["loss_jitter"] = summary(await aio.gather(*(request(local) for _ in range(24))))
        result["segments"] = link.segments
        result["losses"] = link.losses
        result["samples"]["wan"] = await aio.to_thread(resources, procs)
        link.slow = False
        link.down = True
        for w in list(link.live):
            w.transport.abort()
        await aio.sleep(1.5)
        result["outage_seconds"] = 1.5
        link.down = False
        result["recovery"] = await ready()
        result["after"] = summary([await request(local) for _ in range(20)])
        result["duration_s"] = round(clock()-started,3)
        return result


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("binary",type=Path)
    parser.add_argument("--legacy",action="store_true")
    parser.add_argument("--idle",type=int,default=60)
    parser.add_argument("--rate",type=int)
    parser.add_argument("--pool",type=int,default=8)
    a = parser.parse_args()
    print(json.dumps(aio.run(run(a.binary.resolve(),a.legacy,a.idle,a.rate,a.pool)),indent=2))
