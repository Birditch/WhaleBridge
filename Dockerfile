FROM scratch
ARG TARGETARCH
COPY --chown=65532:65532 deploy/volume/ /data/
COPY --chmod=0555 dist/whalebridge-linux-${TARGETARCH} /whalebridge
USER 65532:65532
EXPOSE 24443 19441
HEALTHCHECK --interval=15s --timeout=5s --start-period=5s --retries=3 CMD ["/whalebridge","health","-config","/etc/whalebridge/bridge.yaml"]
ENTRYPOINT ["/whalebridge"]
CMD ["run","-container","-config","/etc/whalebridge/bridge.yaml"]
