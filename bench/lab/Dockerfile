# Tools for the weak-network lab. The binaries under test are never baked in,
# they are mounted read-only from the host. Building needs a package mirror
# once, afterwards the lab runs without any external network.
FROM alpine:3.24
RUN apk add --no-cache iproute2 iputils-ping ethtool \
 && mkdir -p /run/wb /data /etc/lab /etc/whalebridge /opt/wb \
 && chown 65532:65532 /run/wb /data
