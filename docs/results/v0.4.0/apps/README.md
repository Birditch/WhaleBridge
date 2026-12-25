# 真实应用的兼容测试

2026-12-24，提交 `92f9bb1` 的构建（Linux arm64，SHA-256 `147872409eb05ddd…`）。

这是**真实应用**的测试，和别处的模拟服务测试分开记。经鲸桥走的是 Debian 13 自带的 OpenSSH、rsync、nginx、PostgreSQL 和它们自己的客户端，没有替身程序；命令照[使用指南](../../../guide.md#接出服务)上写的来。

## 范围，先说清楚

验证了的只有这些：`ssh`、`web`、`tcp` 三个模板，`private` 访问方式，访问的一头用 `whale connect --stdio` 和 `whale connect --listen`。

**没有验证的：**

- `login`、`link`、`public` 三种访问方式下的任何真实应用。它们要网页域名、证书和浏览器，这里都没有。
- 真实的网络。一个容器，没有网卡，所有进程在同一个回环口上：没有延迟、丢包、NAT 和防火墙。
- 真实的账号。容器里登录不了 GitHub，账号和 API 密钥是直接写进门户的库里的，两台“电脑”用 `WHALE_KEY` 登录。
- macOS 和 Windows 上的应用：系统自带的“远程登录”、屏幕共享、远程桌面。
- Orca、NAS 的管理页、RDP、VNC、gRPC，以及这里没有列出的其他应用。
- 应用的其他版本和发行版。下面的版本是什么就是什么。

## 环境

一个 `--network none` 的容器，镜像是 `debian:stable-slim` 加上那几个软件包。里面有：

| 角色 | 是什么 |
|---|---|
| 门户和中继 | `whale init -hub` 的一套，SQLite |
| 设备 `dev` | `whale login`、`whale daemon`，接出三个服务：`whale service add ssh`、`whale service add web 8080 --mode private`、`whale service add tcp 5432 --name db` |
| 访问的一头 `acc` | 另一个状态目录，`whale login`；`ssh` 的配置里写 `ProxyCommand whale connect dev/ssh --stdio` |
| 应用 | `sshd`（只收密钥登录）、nginx（一个静态目录）、PostgreSQL（SCRAM 口令登录），都只听回环 |

| 软件 | 版本 |
|---|---|
| WhaleBridge | 0.4.0，提交 `92f9bb1` |
| OpenSSH | 10.0p2（Debian 7+deb13u4），客户端和服务端 |
| rsync | 3.5.0 |
| nginx | 1.26.3 |
| PostgreSQL | 17.12，服务端、`psql`、`pgbench`、`pg_dump` |
| curl | 8.14.1 |

## 结果

23 项，全部通过。脚本先后跑了四遍：头两遍没有通过的检查都是脚本自己写错（见[脚本的三处错](#脚本的三处错)），后两遍 23 项全过。下表是最后一遍的数字；它和前一遍的差别只是测试账号的主目录换了个位置。

| 应用 | 做了什么 | 结果 |
|---|---|---|
| OpenSSH | 执行一条命令 | 通过。服务端看到的来源是 `127.0.0.1`，也就是设备上的 `whale` |
| | 第二次连接，主机密钥已在 `known_hosts` 里 | 通过 |
| | 分配终端（`ssh -tt`） | 通过 |
| | `scp` 上传 64 MiB，核对 SHA-256 | 通过，0.3 秒 |
| | `scp` 下载 64 MiB，核对 SHA-256 | 通过 |
| | `sftp` 列目录 | 通过 |
| | `rsync -a -e ssh` 300 个文件，逐个核对校验和 | 通过 |
| | `ssh -L` 转发一个端口到设备上的 nginx | 通过，HTTP 200 |
| | 同时开 8 个会话 | 8 个都通过 |
| | 一个会话空着 75 秒再输出 | 通过 |
| nginx | `GET /` | 200 |
| | 下载 32 MiB，核对 SHA-256 | 通过 |
| | 取一段字节（`Range`） | 通过 |
| | 一条保持着的连接上连发三个请求 | 通过，只建了一次连接 |
| | 不存在的路径 | 应用自己的 404 原样传回 |
| PostgreSQL | `psql` 用口令登录，执行查询 | 通过 |
| | 口令写错 | 数据库自己的拒绝原样传回 |
| | `pgbench -i -s 2` 建 20 万行 | 通过 |
| | `pgbench` 8 个客户端 15 秒 | 没有失败的事务 |
| | `pg_dump` 经隧道导出，和直连导出逐字节比 | 相同，24,733,500 字节 |
| 设备上的 `whale` 被 `kill -9` | 紧接着 `ssh` | 24.0 秒后以鲸桥自己的话结束：“没能接上 dev/ssh：被连接的电脑没有连上中继” |
| 设备上的 `whale` 重新起来 | `ssh` | 通过 |
| | `psql`，用的还是原来那个没有重启的 `whale connect` | 通过 |

`pgbench` 的那一项经隧道是每秒 3,008 个事务，同一条命令直连数据库是 7,628 个（前一遍是 3,014 对 7,619）。这不是性能测量：只跑了一次，所有进程挤在同一个容器的同一个回环口上，隧道的三个进程和数据库抢同样的 CPU。它只说明经隧道的数据库连接在持续的并发读写下没有出错。

## 设备不在的时候，`ssh` 等多久

单独量了一次 `whale connect dev/ssh --stdio`，标准输入像 `ssh` 那样一直开着：

| 情形 | 结果 |
|---|---|
| 设备上的 `whale` 刚被杀掉 | 24.0 秒后退出，退出码 1，标准输出没有写出一个字节，标准错误是“没能接上 dev/ssh：被连接的电脑没有连上中继” |
| 设备离线 40 秒之后 | 立刻退出，同样的退出码和话 |
| 这时直接 `ssh dev`，不设 `ConnectTimeout` | 立刻结束，先是上面那句，然后是 `ssh` 自己的 `Connection closed by UNKNOWN port 65535` |

头一种情形里的 24 秒是两段各约 12 秒：设备刚离线的 30 秒内，中继让新请求等它回来，等不到才放弃；`whale connect` 随后为了说出原因再探测一次，又等了一段。它不会一直挂着，但设备刚掉线时 `ssh` 要等这么久才报错，这是现在的行为，记在这里。

补记（2026-12-25）：上面量的是当时的程序。之后改成连接还在等的时候就去问原因，不再等第二段，所以头一种情形现在等一段，说的话和退出码不变。这一点由自动化测试核对（把中继的等待设成 2 秒，命令在 2 秒多一点结束，改之前是 4 秒），上表的 24.0 秒没有用真实的 `ssh` 重量。

## 复现

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o bin/whale ./cmd/whale
# bin/ 里还要有下面的 apps.sh，和 ../portal-vs-manual/README.md 里的 seed（往门户的库里写合成账号）
docker build -t wbapps:local .
docker run --rm --network none -v "$PWD/bin:/opt/wb:ro" wbapps:local /opt/wb/apps.sh
```

`Dockerfile`：

```dockerfile
# Real applications for the compatibility run: OpenSSH, rsync, nginx and PostgreSQL as Debian ships them.
FROM debian:stable-slim
RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      openssh-server openssh-client rsync curl nginx-light postgresql postgresql-contrib netcat-openbsd procps ca-certificates \
 && rm -rf /var/lib/apt/lists/* && mkdir -p /run/sshd
```

`apps.sh`：

```sh
#!/bin/bash
# Real applications through WhaleBridge, inside one container without a network.
# Prints one line per check: PASS or FAIL, the name, a detail.
set -u
PG=$(ls -d /usr/lib/postgresql/*/bin | head -1)
export PATH=/opt/wb:$PG:$PATH HOME=/s
mkdir -p /s && cd /s
pass=0; fail=0
# Nothing here should take long. A check that hangs is a finding, not a reason to wait for ever.
( sleep 420; echo "FAIL  watchdog: the run took more than 420 s"; kill -9 $$ ) &
ok()  { echo "PASS  $1${2:+  | $2}"; pass=$((pass+1)); }
bad() { echo "FAIL  $1${2:+  | $2}"; fail=$((fail+1)); }
wait_port() { n=0; until nc -z 127.0.0.1 "$1" 2>/dev/null; do n=$((n+1)); [ $n -lt 150 ] || { echo "port $1 did not open"; exit 1; }; sleep 0.1; done; }
sum() { sha256sum "$1" | cut -d' ' -f1; }

echo "== versions"
whale version
ssh -V 2>&1
rsync --version | head -1
nginx -v 2>&1
postgres --version
curl --version | head -1

echo "== hub and relay"
whale init -hub http://127.0.0.1:29480 -web 127.0.0.1:29480 -dir /s/portal -listen 127.0.0.1:29443 -server 127.0.0.1:29443 -admin 127.0.0.1:29441 >/dev/null
whale run -config /s/portal/relay/bridge.yaml >/s/portal.log 2>&1 &
first=$!
wait_port 29480
kill $first; wait $first 2>/dev/null
seed "$(find /s/portal -name hub.db)" >/s/key
whale run -config /s/portal/relay/bridge.yaml >>/s/portal.log 2>&1 &
wait_port 29480; wait_port 29443
export WHALE_KEY="$(cat /s/key)" WHALE_HUB=http://127.0.0.1:29480

echo "== the applications"
useradd -m -d /srv/tester -s /bin/bash tester
mkdir -p /srv/tester/.ssh /s/acc-ssh
ssh-keygen -q -t ed25519 -N '' -f /s/acc-ssh/id
cp /s/acc-ssh/id.pub /srv/tester/.ssh/authorized_keys
chown -R tester:tester /srv/tester/.ssh && chmod 700 /srv/tester/.ssh && chmod 600 /srv/tester/.ssh/authorized_keys
ssh-keygen -A >/dev/null
/usr/sbin/sshd -o ListenAddress=127.0.0.1 -o PasswordAuthentication=no -E /s/sshd.log
wait_port 22

mkdir -p /srv/www && head -c 33554432 /dev/urandom > /srv/www/big.bin && echo '<h1>whalebridge app test</h1>' > /srv/www/index.html
cat > /s/nginx.conf <<'NEND'
worker_processes 1; pid /s/nginx.pid; error_log /s/nginx-error.log;
events { worker_connections 256; }
http { access_log /s/nginx-access.log; server { listen 127.0.0.1:8080; root /srv/www; } }
NEND
nginx -c /s/nginx.conf
wait_port 8080

install -d -o postgres -g postgres /s/pg
su postgres -c "$PG/initdb -D /s/pg -A scram-sha-256 --pwfile=<(echo app-test-only)" >/s/initdb.log 2>&1 || { tail -5 /s/initdb.log; exit 1; }
su postgres -c "$PG/pg_ctl -D /s/pg -o '-c listen_addresses=127.0.0.1 -p 5432' -l /s/pg/server.log -w start" >/dev/null || { tail -5 /s/pg/server.log; exit 1; }
wait_port 5432

echo "== the device"
WHALE_HOME=/s/dev whale login --name dev --no-service </dev/null >/s/dev-login.log 2>&1 || { cat /s/dev-login.log; exit 1; }
WHALE_HOME=/s/dev whale daemon >/s/dev.log 2>&1 &
daemon=$!
sleep 2
# The commands of docs/guide.md, as they are written there.
WHALE_HOME=/s/dev whale service add ssh </dev/null 2>&1 | tail -2
WHALE_HOME=/s/dev whale service add web 8080 --mode private </dev/null 2>&1 | tail -2
WHALE_HOME=/s/dev whale service add tcp 5432 --name db </dev/null 2>&1 | tail -2
WHALE_HOME=/s/acc whale login --name acc --no-service </dev/null >/s/acc-login.log 2>&1 || { cat /s/acc-login.log; exit 1; }
WHALE_HOME=/s/dev whale service list 2>&1 | tail -6

# The way docs/guide.md writes it, with the directory of the second machine in front.
cat > /s/acc-ssh/config <<'CEND'
Host dev
    User tester
    IdentityFile /s/acc-ssh/id
    UserKnownHostsFile /s/acc-ssh/known_hosts
    StrictHostKeyChecking accept-new
    BatchMode yes
    ProxyCommand env WHALE_HOME=/s/acc /opt/wb/whale connect dev/ssh --stdio
CEND
SSH="ssh -F /s/acc-ssh/config"

echo "== OpenSSH"
out=$($SSH dev 'echo "$(whoami)@$SSH_CONNECTION"' 2>/s/first-ssh.err); case $out in tester@127.0.0.1*) ok "ssh: a command" "$out";; *) bad "ssh: a command" "$out $(cat /s/first-ssh.err)";; esac
out=$($SSH dev 'echo again' 2>&1); [ "$out" = again ] && ok "ssh: host key recognised the second time" || bad "ssh: second connection" "$out"
out=$($SSH -tt dev 'test -t 0 && stty size && echo tty-ok' 2>&1 </dev/null | tr -d '\r'); echo "$out" | grep -qx tty-ok && ok "ssh: a terminal (-tt)" || bad "ssh: a terminal" "$out"
head -c 67108864 /dev/urandom > /s/up.bin
t0=$(date +%s.%N); out=$(scp -q -F /s/acc-ssh/config /s/up.bin dev:/srv/tester/up.bin 2>&1); rc=$?; t1=$(date +%s.%N)
[ $rc = 0 ] && [ "$(sum /s/up.bin)" = "$(sum /srv/tester/up.bin)" ] && ok "scp: 64 MiB up, same SHA-256" "$(echo "$t1 $t0" | awk '{printf "%.1f s", $1-$2}')" || bad "scp up" "$out"
out=$(scp -q -F /s/acc-ssh/config dev:/srv/tester/up.bin /s/down.bin 2>&1); [ $? = 0 ] && [ "$(sum /s/up.bin)" = "$(sum /s/down.bin)" ] && ok "scp: 64 MiB down, same SHA-256" || bad "scp down" "$out"
out=$(echo 'ls -l up.bin' | sftp -q -F /s/acc-ssh/config dev 2>&1); echo "$out" | grep -q 'up.bin' && ok "sftp: listing" || bad "sftp" "$out"
mkdir -p /s/tree && for i in $(seq 1 300); do head -c $((i * 37)) /dev/urandom > /s/tree/f$i; done
out=$(rsync -a -e "$SSH" /s/tree/ dev:/srv/tester/tree/ 2>&1); rc=$?
a=$(cd /s/tree && sha256sum f* | sha256sum); b=$(cd /srv/tester/tree && sha256sum f* | sha256sum)
[ $rc = 0 ] && [ "$a" = "$b" ] && ok "rsync over ssh: 300 files, same checksums" || bad "rsync" "$out"
$SSH -f -N -L 127.0.0.1:18088:127.0.0.1:8080 dev 2>/s/forward.log; sleep 1
out=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18088/); [ "$out" = 200 ] && ok "ssh -L: a forwarded port reaches nginx" || bad "ssh -L" "$out $(cat /s/forward.log)"
pkill -f 'ssh -F /s/acc-ssh/config -f -N' 2>/dev/null
pids=""; for i in 1 2 3 4 5 6 7 8; do $SSH dev "echo $i" >/s/par.$i 2>&1 & pids="$pids $!"; done; wait $pids
n=0; for i in 1 2 3 4 5 6 7 8; do [ "$(cat /s/par.$i)" = "$i" ] && n=$((n+1)); done
[ $n = 8 ] && ok "ssh: 8 sessions at once" || bad "ssh: 8 at once" "$n of 8"
# A session that sits idle, then is used again.
out=$($SSH dev 'sleep 75; echo still-here' 2>&1); [ "$out" = still-here ] && ok "ssh: quiet for 75 s, then answers" || bad "ssh: idle session" "$out"

echo "== nginx through a local port"
WHALE_HOME=/s/acc whale connect dev/web --listen 127.0.0.1:18080 >/s/acc-web.log 2>&1 &
wait_port 18080
out=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/); [ "$out" = 200 ] && ok "http: GET /" || bad "http GET" "$out"
curl -s -o /s/big.bin http://127.0.0.1:18080/big.bin; [ "$(sum /s/big.bin)" = "$(sum /srv/www/big.bin)" ] && ok "http: 32 MiB download, same SHA-256" || bad "http download"
out=$(curl -s -r 1000-1999 http://127.0.0.1:18080/big.bin | sha256sum | cut -d' ' -f1); want=$(tail -c +1001 /srv/www/big.bin | head -c 1000 | sha256sum | cut -d' ' -f1)
[ "$out" = "$want" ] && ok "http: a byte range" || bad "http range"
out=$(curl -s -o /dev/null -o /dev/null -o /dev/null -w '%{http_code}/%{num_connects} ' http://127.0.0.1:18080/ http://127.0.0.1:18080/index.html http://127.0.0.1:18080/)
case $out in "200/1 200/0 200/0 ") ok "http: three requests on one kept-alive connection" "$out";; *) bad "http keep-alive" "$out";; esac
out=$(curl -s -o /dev/null -w '%{http_code}' http://127.0.0.1:18080/nothing-here); [ "$out" = 404 ] && ok "http: the application's own 404 comes through" || bad "http 404" "$out"

echo "== PostgreSQL through a local port"
WHALE_HOME=/s/acc whale connect dev/db --listen 127.0.0.1:15432 >/s/acc-db.log 2>&1 &
wait_port 15432
export PGPASSWORD=app-test-only
out=$(psql -h 127.0.0.1 -p 15432 -U postgres -Atc 'select 6*7' 2>&1); [ "$out" = 42 ] && ok "psql: a query, password login (SCRAM)" || bad "psql" "$out"
out=$(PGPASSWORD=wrong psql -h 127.0.0.1 -p 15432 -U postgres -Atc 'select 1' 2>&1); echo "$out" | grep -q 'password authentication failed' && ok "psql: the database's own refusal of a wrong password comes through" || bad "psql wrong password" "$out"
out=$(pgbench -h 127.0.0.1 -p 15432 -U postgres -i -s 2 -q postgres 2>&1 | tail -1); echo "$out" | grep -q 'done' && ok "pgbench: initialised 200,000 rows" || bad "pgbench init" "$out"
out=$(pgbench -h 127.0.0.1 -p 15432 -U postgres -c 8 -j 2 -T 15 postgres 2>&1)
tps=$(echo "$out" | sed -n 's/^tps = \([0-9.]*\).*/\1/p'); failed=$(echo "$out" | sed -n 's/^number of failed transactions: \([0-9]*\).*/\1/p')
[ -n "$tps" ] && [ "${failed:-x}" = 0 ] && ok "pgbench: 8 clients for 15 s, no failed transaction" "$tps tps through the tunnel" || bad "pgbench run" "$(echo "$out" | tail -4 | tr '\n' ' ')"
direct=$(pgbench -h 127.0.0.1 -p 5432 -U postgres -c 8 -j 2 -T 15 postgres 2>&1 | sed -n 's/^tps = \([0-9.]*\).*/\1/p'); echo "      (the same pgbench straight to the database: $direct tps)"
# pg_dump writes a random token into every dump (\restrict), so those two lines are left out.
dump() { pg_dump -h 127.0.0.1 -p "$1" -U postgres postgres 2>&1 | grep -v '^\\\(un\)\{0,1\}restrict '; }
out=$(dump 15432 | sha256sum | cut -d' ' -f1); want=$(dump 5432 | sha256sum | cut -d' ' -f1)
[ "$out" = "$want" ] && ok "pg_dump: the dump through the tunnel equals the direct one" "$(dump 15432 | wc -c) bytes" || bad "pg_dump" "$(dump 15432 | wc -c) bytes against $(dump 5432 | wc -c)"

echo "== the device's service restarts under them"
kill -9 $daemon; wait $daemon 2>/dev/null
t0=$(date +%s.%N); out=$($SSH dev 'echo no' 2>&1); rc=$?; t1=$(date +%s.%N)
[ $rc != 0 ] && echo "$out" | grep -q '没有连上中继' && ok "ssh just after the device died: ends with whale's own message" "after $(echo "$t1 $t0" | awk '{printf "%.1f s", $1-$2}'): $(echo "$out" | tr '\n' ' ' | cut -c1-220)" || bad "ssh while down" "$out"
WHALE_HOME=/s/dev whale daemon >>/s/dev.log 2>&1 &
sleep 5
out=$($SSH dev 'echo back' 2>&1); [ "$out" = back ] && ok "ssh after the device is back" || bad "ssh after restart" "$out"
out=$(psql -h 127.0.0.1 -p 15432 -U postgres -Atc 'select count(*) from pgbench_accounts' 2>&1); [ "$out" = 200000 ] && ok "psql after the device is back, same whale connect" || bad "psql after restart" "$out"

echo "== summary: $pass passed, $fail failed"
[ $fail = 0 ]
```

量“设备不在的时候等多久”的那一段，接在 `apps.sh` 里 `== OpenSSH` 之前的部分后面：

```sh
echo "== whale connect --stdio when the device is not there"
# Standard input stays open, as ssh keeps it for a ProxyCommand.
try() {
    mkfifo /s/in.$1; sleep 300 > /s/in.$1 & holder=$!
    t0=$(date +%s.%N)
    timeout 150 env WHALE_HOME=/s/acc whale connect dev/ssh --stdio < /s/in.$1 > /s/out.$1 2> /s/err.$1; rc=$?
    t1=$(date +%s.%N)
    kill $holder 2>/dev/null
    echo "$1: exit $rc after $(echo "$t1 $t0" | awk '{printf "%.1f s", $1-$2}'), $(wc -c < /s/out.$1) bytes out, says: $(tr '\n' ' ' < /s/err.$1 | cut -c1-300)"
}
out=$($SSH dev 'echo up' 2>/dev/null); echo "before: ssh says $out"
kill -9 $daemon; wait $daemon 2>/dev/null
try just-killed
sleep 40
try offline-for-40s
WHALE_HOME=/s/acc whale ping dev/ssh -c 1 2>&1 | tail -2
t0=$(date +%s.%N); out=$($SSH dev 'echo no' 2>&1); rc=$?; t1=$(date +%s.%N)
echo "plain ssh, no ConnectTimeout, device offline: exit $rc after $(echo "$t1 $t0" | awk '{printf "%.1f s", $1-$2}'): $(echo "$out" | tr '\n' ' ' | cut -c1-300)"
echo "== done"
```

## 脚本的三处错

头两遍没有通过的检查，原因都在脚本，不在被测的程序，改的也只是脚本：

- 第一次 `ssh` 时客户端往标准错误写了一句“已把主机密钥加入 known_hosts”，脚本把它当成了命令的输出；`ssh -tt` 结束时的 `Connection to dev closed.` 同理。
- 脚本用不带参数的 `wait` 等 8 个并发的会话，把后台的中继和设备也一起等了，永远等不到。
- 两次 `pg_dump` 的输出不同：17.6 起的 `pg_dump` 每次往导出里写一对带随机标记的 `\restrict`、`\unrestrict` 行。去掉这两行再比，逐字节相同。
