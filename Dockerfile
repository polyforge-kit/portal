# syntax=docker/dockerfile:1

FROM golang:1.27.3-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY web ./web

ARG TARGETOS=linux
ARG TARGETARCH
RUN set -eu; \
    export CGO_ENABLED=0 GOOS=${TARGETOS}; \
    if [ -n "${TARGETARCH:-}" ]; then export GOARCH=${TARGETARCH}; fi; \
    go build -trimpath -ldflags="-s -w" -o /out/polyforge-gateway ./cmd/polyforge-gateway

FROM alpine:3.22.2

RUN apk add --no-cache ca-certificates git && \
    addgroup -S -g 10001 gateway && \
    adduser -S -D -H -u 10001 -G gateway gateway && \
    install -d -o 10001 -g 10001 -m 0700 /var/lib/polyforge-gateway

COPY --from=build --chown=10001:10001 /out/polyforge-gateway /usr/local/bin/polyforge-gateway
COPY --chown=10001:10001 configs/inventory.compose.example.json /etc/polyforge/inventory.json

USER 10001:10001
EXPOSE 8930

ENTRYPOINT ["/usr/local/bin/polyforge-gateway"]
CMD ["-inventory", "/etc/polyforge/inventory.json", "-listen", "127.0.0.1:8930"]
