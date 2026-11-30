package inferencecomposition

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/inferencegate"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/modeltokenizer"
)

type nilRenderer struct{}

func (*nilRenderer) Render(_ context.Context, _ string, _ inferencegate.PromptInput) (string, error) {
	return "", nil
}

type testRenderer struct{}

func (testRenderer) Render(_ context.Context, _ string, _ inferencegate.PromptInput) (string, error) {
	return "rendered prompt", nil
}

func testEstimator(t *testing.T) *modeltokenizer.Estimator {
	t.Helper()
	data, err := os.ReadFile("../modeltokenizer/testdata/qwen.json")
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	estimator, err := modeltokenizer.Load(bytes.NewReader(data), modeltokenizer.Identity{
		ModelTag:          "qwen2.5-coder:1.5b",
		ModelDigest:       "sha256:" + strings.Repeat("a", 64),
		TemplateSHA256:    strings.Repeat("b", 64),
		TokenizerRevision: strings.Repeat("c", 40),
		TokenizerSHA256:   hex.EncodeToString(sum[:]),
	})
	if err != nil {
		t.Fatal(err)
	}
	return estimator
}

func TestNewRejectsNilDependenciesBeforeOpeningTransport(t *testing.T) {
	t.Parallel()

	_, err := New("://invalid-endpoint", time.Second, nil, testEstimator(t))
	if err == nil || !strings.Contains(err.Error(), "template renderer and model-bound tokenizer") {
		t.Fatalf("New() error = %v, want dependency validation error", err)
	}
}

func TestNewRejectsTypedNilRendererBeforeOpeningTransport(t *testing.T) {
	t.Parallel()

	var renderer *nilRenderer
	_, err := New("://invalid-endpoint", time.Second, renderer, testEstimator(t))
	if err == nil || !strings.Contains(err.Error(), "template renderer and model-bound tokenizer") {
		t.Fatalf("New() error = %v, want typed-nil dependency validation error", err)
	}
}

func TestNewRejectsNilEstimatorBeforeOpeningTransport(t *testing.T) {
	t.Parallel()

	_, err := New("://invalid-endpoint", time.Second, testRenderer{}, nil)
	if err == nil || !strings.Contains(err.Error(), "template renderer and model-bound tokenizer") {
		t.Fatalf("New() error = %v, want nil-estimator validation error", err)
	}
}

func TestRuntimeCloseIsIdempotentAndNilSafe(t *testing.T) {
	t.Parallel()

	var runtime *Runtime
	runtime.Close()
	runtime.Close()

	initialized := &Runtime{}
	initialized.Close()
	initialized.Close()
}

func TestRuntimeGenerateRejectsNilOrClosedRuntime(t *testing.T) {
	t.Parallel()

	request := inferencegate.Request{Model: "model"}
	var nilRuntime *Runtime
	if _, err := nilRuntime.Generate(context.Background(), request); err == nil {
		t.Fatal("Generate() on nil runtime unexpectedly succeeded")
	}

	runtime := &Runtime{}
	runtime.Close()
	if _, err := runtime.Generate(context.Background(), request); err == nil {
		t.Fatal("Generate() on closed runtime unexpectedly succeeded")
	}
}
