FROM golang:1.27.4-alpine3.24@sha256:70bd7ddea8b6cbe5d6943cde279d6b67feb10cc924fb9100d1d8757c1575b280

ENV GOCACHE=/tmp/go-cache GOPATH=/tmp/gopath GOMODCACHE=/tmp/gomodcache
WORKDIR /harness
COPY trusted/ /harness/
RUN mkdir -p /tmp/go-cache /tmp/gopath /tmp/gomodcache && chmod 1777 /tmp
USER 10001:10001
