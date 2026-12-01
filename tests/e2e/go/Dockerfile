FROM golang:1.27.4-alpine3.23@sha256:f70850ef6ce341e8b6427f677049145d63c0b7ce002d4d7e3d464828b1b96dcd

ENV GOCACHE=/tmp/go-cache GOPATH=/tmp/gopath GOMODCACHE=/tmp/gomodcache
WORKDIR /harness
COPY trusted/ /harness/
RUN mkdir -p /tmp/go-cache /tmp/gopath /tmp/gomodcache && chmod 1777 /tmp
USER 10001:10001
