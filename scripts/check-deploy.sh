#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
plutil -lint deploy/com.whalebridge.device.plist
docker compose config -q
docker compose -f deploy/compose.device.yaml config -q
WB_SUBNET=10.254.9.0/29 docker compose -f compose.yaml -f deploy/compose.subnet.yaml config -q
echo 'Compose relay, device, override valid'
for img in whalebridge:0.6.0 whalebridge:0.6.0-amd64; do
    docker image inspect "$img" --format '{{.Architecture}} {{.Config.User}} {{.Id}}'
done
python3 - <<'PY'
import tempfile, subprocess, socket
from pathlib import Path
with tempfile.TemporaryDirectory(dir="dist") as tmp:
    root=Path(tmp).resolve()
    wb="dist/whalebridge-darwin-arm64"
    subprocess.run([wb,"init","-dir",root/"kit","-target","127.0.0.1:18080"],check=True)
    for role in ["relay","device","access"]:
        file=root/"kit"/role/"example.yaml"
        file.write_bytes(Path(f"examples/{role}.yaml").read_bytes())
        subprocess.run([wb,"check","-config",file],check=True)
    relay=root/"kit"/"relay"
    conf=root/"default.conf"
    with socket.socket() as sock:
        sock.bind(("127.0.0.1",0))
        port=sock.getsockname()[1]
    conf.write_text(Path("deploy/nginx-wss.conf").read_text().replace("10.29.0.10:443",f"127.0.0.1:{port}"))
    subprocess.run(["docker","run","--network","none","--rm","--entrypoint","nginx",
                    "-v",f"{conf}:/etc/nginx/conf.d/default.conf:ro",
                    "-v",f"{relay}/identity.crt:/etc/whalebridge/wss/fullchain.pem:ro",
                    "-v",f"{relay}/identity.key:/etc/whalebridge/wss/privkey.pem:ro",
                    "nginx:1.29-alpine","-t"],check=True)
    # The hub's two templates, exactly as they are in the repository.
    main=root/"nginx.conf"
    main.write_text("events {}\nhttp {\n    include /etc/nginx/whale/nginx-hub.conf;\n    include /etc/nginx/whale/nginx-tunnel.conf;\n}\n")
    certs=[]
    for name in ["bridge.example.com","t.example.net"]:
        certs+=["-v",f"{relay}/identity.crt:/etc/ssl/{name}/fullchain.pem:ro","-v",f"{relay}/identity.key:/etc/ssl/{name}/privkey.pem:ro"]
    subprocess.run(["docker","run","--network","none","--rm","--entrypoint","nginx",
                    "-v",f"{main}:/etc/nginx/nginx.conf:ro",
                    "-v",f"{Path('deploy').resolve()}:/etc/nginx/whale:ro",*certs,
                    "nginx:1.29-alpine","-t"],check=True)
PY
