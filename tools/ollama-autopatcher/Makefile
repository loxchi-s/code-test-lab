GO ?= go
TOKENIZER_JSON ?= .model-assets/qwen2.5-coder-1.5b/tokenizer.json

.PHONY: test vet fmt-check model-smoke

test:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

fmt-check:
	@set -eu; \
	files="$(gofmt -l .)"; \
	if [ -n "$files" ]; then printf '%s\n' "$files"; exit 1; fi

model-smoke:
	$(GO) run ./cmd/model-smoke -tokenizer-json "$(TOKENIZER_JSON)"
