# 门户模式对手工模式，以及 `whale connect` 预先保持几条连接

2026-12-24（UTC 18:10 至 18:55）在一个没有网络的容器里测的。结论和解读在[性能对照](../../../performance.md#门户模式对手工模式)，这里是它引用的数字和测法。

这是模拟服务测试：目标是测量工具自带的回显服务，不是任何真实应用；网络是容器自己的回环口，延迟是 `tc netem` 加的。

## 怎么测的

一个容器，用测试台的工具镜像，`--network none`，只有自己的回环口，不向宿主机发布任何端口。两套东西并排跑在里面，目标是同一个 `wbbench target`：

| 名字 | 是什么 |
|---|---|
| `manual` | 手工模式。`whale init` 写出的三份配置，中继、设备端、接入端各一个 `whale run`。三端都是默认的 `pool: 8`、`limit: 256` |
| `portal1` | 门户模式。`whale init -hub` 的中继带门户（SQLite）；一台登录了的设备用 `whale service add tcp … --mode private --pool 8` 接出目标，由 `whale daemon` 提供；另一台登录了的电脑用 `whale connect` 接上它。这里的 `whale connect` 只预先保持 1 条到中继的连接 |
| `portal4` | 同一个门户和设备，`whale connect` 预先保持 4 条（现在的默认值） |
| `portal8` | 同上，`whale connect --pool 8` |

- **被测的程序**：`manual` 和 `portal1` 是提交 `8da8be0` 的构建（Linux arm64，SHA-256 `d48ae2cb3b9ba2d1…`，和 [engine-0.4](../engine-0.4/) 用的是同一个文件）。`portal4`、`portal8` 的 `whale connect` 需要 `--pool`，用的是当时工作区的构建：`d142089` 加上后来提交为 `89b08c6` 的改动。那个文件没有留下来；它和 `89b08c6` 在引擎上没有差别。
- **账号是合成的。** 容器里没有 GitHub 可以登录，所以用一个小程序直接往门户的库里写一个账号和一把 API 密钥，两台“电脑”再用 `WHALE_KEY` 登录。这只是测量的手段，程序在下面。
- **延迟**：`tc qdisc replace dev lo root netem delay 10ms`。回环上每个方向都晚 10 毫秒，所以**每一跳**来回 20 毫秒，连压测工具到本机端口、设备到目标这两跳也是。真实部署里这两跳在本机，几乎不花时间；这里的绝对数字因此比真实网络大，能用的是几套之间的差。
- **顺序**：每一轮里每种负载对每一套各跑一次，谁先跑随轮次轮换。
- 测量期间宿主机上有别的会话在用，1 分钟负载在 3 到 4 之间。

三次测量：

| 名字 | 条件 | 负载 | 套数 | 轮数 |
|---|---|---|---|---|
| `first` | 回环、每跳 20 ms | `short`、`short-c16`、`keys`、`bulk` | `manual`、`portal1` | 各 5 |
| `second` | 回环、每跳 20 ms | `short`、`short-c16`，加延迟时还有 `keys` | 四套 | 各 5 |
| `bulk-repeat` | 回环 | `bulk` | `manual`、`portal1`、`portal4` | 各 10 |

`bulk-repeat` 是为一行数字做的：`first` 里回环上大文件的“稳定段下行”是 237 对 217 MiB/s（p = 0.008），同一次测量的其余几行吞吐都分不出差别。几十行里有一行 p 小并不稀奇，所以把这一格单独重复了 10 轮：221.4 对 221.0 MiB/s（p = 0.97），没有重现。

## 负载

| 名字 | 做什么 |
|---|---|
| `short` | 4 个并发，各自不停地新建连接：发 64 字节，核对回显，关闭。6 秒 |
| `short-c16` | 同上，16 个并发 |
| `keys` | 4 条长连接，每条每 50 毫秒发 1 个字节并等回显，6 秒。`setup_ms` 是建立这 4 条连接各花多久 |
| `bulk` | 一条连接上 256 MiB，先下行后上行。`steady_mib_s` 是去掉开头之后的速率 |

## 文件

| 文件 | 内容 |
|---|---|
| `rounds.json` | 每一轮的原始结果，`wbbench load` 写出来的那一行，一共 210 轮、约 127 万个请求。`entries[]` 的每一项是一次测量里的一种条件、一种负载、一套 |
| `summary.md` | 由 `rounds.json` 算出的各轮中位数、范围、比值和 p |
| `process-memory.txt` | 两套各个进程的常驻内存：起来之后空着的时候，和三次测量都结束之后的峰值。各读了一次 |
| `standby-memory.txt` | 预备连接占多少：另起一个干净的容器，只有门户那一套，`whale connect` 分四批各 10 个，每个保持 1、4、8、16 条，什么都不承载。记的是中继的常驻内存、打开的文件数、一分钟的 CPU 时间，和每个 `whale connect` 的常驻内存。只做了一次，没有重复 |

`standby-memory.txt` 怎么读：中继的常驻内存从没有 `whale connect` 时的约 22.5 MiB，到 40 个 `whale connect`、290 条预备连接加 40 条在线连接时的约 31 MiB；按条数做直线拟合，每条约 30 kB。没人用的一分钟里，中继的 CPU 时间从 70 毫秒到 290 毫秒，折合每条连接每分钟约 0.7 毫秒，花在心跳上。`whale connect` 自己的常驻内存，各批的中位数是 9.3、9.9、10.7、11.8 MiB，每多保持一条约 0.17 MiB。每一批里最后启动的那个进程比别的高 4 到 6 MiB，四批都是这样，原因没有查；上面用的是中位数，不受它影响。

## 复现用的脚本

镜像是测试台的工具镜像 `wbbench-lab`，测试台头一次运行时构建（`docker images wbbench-lab` 看得到）。把 Linux 的 `whale`、`wbbench`（源码在 `bench/wbbench/`，测试台把构建好的放在 `bench/.work/cache/`）和下面的 `seed` 放进一个目录，连同两个脚本挂到容器的 `/opt/wb`。

```sh
docker run -d --name wbab --network none --cap-add NET_ADMIN \
  -v "$PWD/bin:/opt/wb:ro" -v "$PWD/out:/out" <工具镜像> sleep 86400
docker exec wbab /opt/wb/up.sh
docker exec wbab /opt/wb/load.sh plain 5
docker exec wbab tc qdisc replace dev lo root netem delay 10ms
docker exec wbab /opt/wb/load.sh rtt20 5
docker rm -f wbab
```

`up.sh`，在容器里把两套都起来：

```sh
#!/bin/sh
set -e
export PATH=/opt/wb:$PATH HOME=/s
mkdir -p /s && cd /s
wait_port() { n=0; until nc -z 127.0.0.1 "$1" 2>/dev/null; do n=$((n+1)); [ $n -lt 100 ] || { echo "port $1 did not open"; exit 1; }; sleep 0.1; done; }

wbbench target -listen 127.0.0.1:18080 -control 127.0.0.1:18081 >/s/target.log 2>&1 &
wait_port 18080

# portal mode
whale init -hub http://127.0.0.1:19480 -web 127.0.0.1:19480 -dir /s/portal -listen 127.0.0.1:24443 -server 127.0.0.1:24443 -admin 127.0.0.1:19441 >/dev/null
whale run -config /s/portal/relay/bridge.yaml >/s/portal.log 2>&1 &
first=$!
wait_port 19480
kill $first; wait $first 2>/dev/null || true
seed "$(find /s/portal -name hub.db)" >/s/key
whale run -config /s/portal/relay/bridge.yaml >>/s/portal.log 2>&1 &
wait_port 19480; wait_port 24443
export WHALE_KEY="$(cat /s/key)" WHALE_HUB=http://127.0.0.1:19480
WHALE_HOME=/s/dev whale login --name dev --no-service </dev/null >/s/dev-login.log 2>&1
WHALE_HOME=/s/dev whale service add tcp 18080 --name bench --mode private --pool 8 </dev/null >/s/dev-add.log 2>&1
WHALE_HOME=/s/dev whale daemon >/s/dev.log 2>&1 &
WHALE_HOME=/s/acc whale login --name acc --no-service </dev/null >/s/acc-login.log 2>&1
WHALE_HOME=/s/acc whale connect dev/bench --listen 127.0.0.1:17681 --pool 1 >/s/acc.log 2>&1 &
WHALE_HOME=/s/acc whale connect dev/bench --listen 127.0.0.1:17683 >/s/acc4.log 2>&1 &
WHALE_HOME=/s/acc whale connect dev/bench --listen 127.0.0.1:17684 --pool 8 >/s/acc8.log 2>&1 &
wait_port 17681; wait_port 17683; wait_port 17684

# manual mode
whale init -dir /s/manual -listen 127.0.0.1:25443 -server 127.0.0.1:25443 -admin 127.0.0.1:19442 -local 127.0.0.1:17682 -target 127.0.0.1:18080 -route bench >/dev/null
for role in relay device access; do
    whale run -config /s/manual/$role/bridge.yaml >/s/manual-$role.log 2>&1 &
done
wait_port 25443; wait_port 17682
sleep 3
WHALE_HOME=/s/acc whale ping dev/bench -c 1 2>&1 | tail -2
echo up
```

这是按现在的程序写的。实际测的时候 `portal1` 是不认识 `--pool` 的旧构建，它只保持 1 条；`portal4`、`portal8` 是随后用新构建另起的。

`load.sh <名字> <轮数>`，每种负载对每一套各跑一次：

```sh
#!/bin/sh
set -e
export PATH=/opt/wb:$PATH
tag=$1; rounds=$2
loads="short keys short-c16 bulk"
stacks="manual:17682 portal1:17681 portal4:17683 portal8:17684"
count=$(echo $stacks | wc -w)
n=1
while [ $n -le "$rounds" ]; do
    for name in $loads; do
        case $name in
            short)     args="-scenario short -c 4 -duration 6s -min 60 -limit 20s" ;;
            keys)      args="-scenario keys -c 4 -duration 6s -interval 50ms" ;;
            bulk)      args="-scenario bulk -c 1 -duration 6s -size 256" ;;
            short-c16) args="-scenario short -c 16 -duration 6s -min 60 -limit 20s" ;;
        esac
        # Who goes first changes with the round.
        i=0; order=""
        for pair in $stacks $stacks; do
            if [ $i -ge $(( (n - 1) % count )) ] && [ $i -lt $(( (n - 1) % count + count )) ]; then order="$order $pair"; fi
            i=$((i+1))
        done
        for pair in $order; do
            wbbench load -addr "127.0.0.1:${pair#*:}" $args -out "/out/$tag-$name-${pair%%:*}.jsonl" >/dev/null
        done
    done
    echo "round $n done"
    n=$((n+1))
done
```

`seed`，往门户的库里写一个合成账号和一把密钥（门户必须停着）：

```go
package main

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"time"

	_ "modernc.org/sqlite"
)

func main() {
	db, e := sql.Open("sqlite", os.Args[1])
	if e != nil {
		panic(e)
	}
	defer db.Close()
	now := time.Now().Unix()
	if _, e = db.Exec("INSERT INTO wb_users (id, login, name, avatar, created, seen, disabled) VALUES (900002, 'wb04-bench', 'bench', '', ?, ?, 0)", now, now); e != nil {
		panic(e)
	}
	b := make([]byte, 32)
	if _, e = rand.Read(b); e != nil {
		panic(e)
	}
	secret := "wbk_bench001_" + base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(secret))
	if _, e = db.Exec("INSERT INTO wb_keys (id, uid, name, hash, scopes, created, expires, used, used_count) VALUES ('bench001', 900002, 'bench', ?, 'enroll,read', ?, 0, 0, 0)", hex.EncodeToString(sum[:]), now); e != nil {
		panic(e)
	}
	fmt.Println(secret)
}
```

预备连接的那一次，门户一套照 `up.sh` 起来（不要手工模式，也不要那三个 `whale connect`），空等 20 秒，然后每批 10 个 `whale connect dev/bench --listen 127.0.0.1:<端口> --pool <N>`，相隔 0.3 秒启动，最后一个启动 25 秒后读 `/proc/<进程>/status` 的 `VmRSS`、`/proc/<进程>/fd` 的个数；中继的 CPU 时间读 `/proc/<进程>/stat` 的第 14、15 项，前后相隔 60 秒。
