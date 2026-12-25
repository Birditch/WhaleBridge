FROM alpine:3.24
RUN apk add --no-cache iproute2 iputils-ping
COPY --chmod=0555 bin/transport /transport
ENTRYPOINT ["/transport"]
