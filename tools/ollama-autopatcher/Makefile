GO ?= go

.PHONY: test vet fmt-check model-smoke

test:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt-check:
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }

model-smoke:
	$(GO) run ./cmd/model-smoke
