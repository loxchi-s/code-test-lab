FROM golang:1.24

ENV GOCACHE=/tmp/go-cache GOPATH=/tmp/gopath GOMODCACHE=/tmp/gomodcache
WORKDIR /harness
COPY trusted/ /harness/
RUN mkdir -p /tmp/go-cache /tmp/gopath /tmp/gomodcache && chmod 1777 /tmp
USER 10001:10001
