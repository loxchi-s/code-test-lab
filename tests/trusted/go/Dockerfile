FROM cgr.dev/chainguard/wolfi-base:latest@sha256:28c39be5a5e1e9b85081c10740e8495f6518a865b23bc6a486637c4b21e74b43

RUN apk add --no-cache ca-certificates-bundle go-1.27=1.27.4-r0 \
    && test "$(go env GOVERSION)" = "go1.27.4"

ENV GOCACHE=/go-tmp/cache \
    GOPATH=/go-tmp/gopath \
    GOMODCACHE=/go-tmp/gomodcache \
    GOTMPDIR=/go-tmp \
    GOTOOLCHAIN=local \
    HOME=/go-tmp

WORKDIR /harness
COPY trusted/ /harness/
USER 10001:10001
