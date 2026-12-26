# Tools for the NAT lab: routing, address translation and delay. The programs
# under test are never baked in, they are mounted read-only from the host.
# Building needs a package mirror once, afterwards the lab runs without any
# external network.
FROM alpine:3.24
RUN apk add --no-cache iproute2 iptables conntrack-tools
