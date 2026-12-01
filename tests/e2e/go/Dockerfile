FROM golang:1.27.4-bookworm@sha256:ce59b41415e2524ae99926fe1f37ce48ba8c194dcbd2a56a65436cdcefa2bd34

ENV GOCACHE=/tmp/go-cache GOPATH=/tmp/gopath GOMODCACHE=/tmp/gomodcache
WORKDIR /harness
COPY trusted/ /harness/
RUN mkdir -p /tmp/go-cache /tmp/gopath /tmp/gomodcache && chmod 1777 /tmp
USER 10001:10001
