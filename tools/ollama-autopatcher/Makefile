GO ?= go

.PHONY: test vet fmt-check model-smoke

test:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt-check:
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

model-smoke:
	$(GO) run ./cmd/model-smoke
