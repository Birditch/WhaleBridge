# Build with ./scripts/build.sh first. FROM scratch and no RUN: needs no registry and no emulation,
# so any host can build both architectures.
FROM scratch
ARG TARGETARCH
COPY --chown=65532:65532 --chmod=0700 deploy/volume/ /data/
COPY --chmod=0555 dist/whalebridge-linux-${TARGETARCH} /whale
ARG VERSION=unknown
ARG REVISION=unknown
LABEL org.opencontainers.image.title="WhaleBridge" \
      org.opencontainers.image.description="Relay and tunnel that reaches your own computers' services from anywhere" \
      org.opencontainers.image.source="https://github.com/Birditch/WhaleBridge" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
USER 65532:65532
EXPOSE 24443 24443/udp 19441
HEALTHCHECK --interval=15s --timeout=5s --start-period=5s --retries=3 CMD ["/whale","health","-config","/etc/whalebridge/bridge.yaml"]
ENTRYPOINT ["/whale"]
CMD ["run","-container","-config","/etc/whalebridge/bridge.yaml"]
