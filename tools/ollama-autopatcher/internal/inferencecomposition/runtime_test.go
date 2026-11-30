package inferencecomposition

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/inferencegate"
)

type nilRenderer struct{}

func (*nilRenderer) Render(_ context.Context, _ string, _ inferencegate.PromptInput) (string, error) {
	return "", nil
}

func TestNewRejectsNilDependenciesBeforeOpeningTransport(t *testing.T) {
	t.Parallel()

	_, err := New("://invalid-endpoint", time.Second, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "template renderer and model-bound tokenizer") {
		t.Fatalf("New() error = %v, want dependency validation error", err)
	}
}

func TestNewRejectsTypedNilRendererBeforeOpeningTransport(t *testing.T) {
	t.Parallel()

	var renderer *nilRenderer
	_, err := New("://invalid-endpoint", time.Second, renderer, nil)
	if err == nil || !strings.Contains(err.Error(), "template renderer and model-bound tokenizer") {
		t.Fatalf("New() error = %v, want typed-nil dependency validation error", err)
	}
}

func TestRuntimeCloseIsNilSafe(t *testing.T) {
	t.Parallel()

	var runtime *Runtime
	runtime.Close()
}
