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
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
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

type blockingRenderer struct {
	entered chan struct{}
	release chan struct{}
}

func (r *blockingRenderer) Render(ctx context.Context, _ string, _ inferencegate.PromptInput) (string, error) {
	r.entered <- struct{}{}
	select {
	case <-r.release:
		return "rendered", nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

type lifecycleInspector struct{}

func (lifecycleInspector) Inspect(context.Context, string) (inferencegate.ModelSnapshot, error) {
	return inferencegate.ModelSnapshot{
		ModelTag: "test:latest", Digest: "digest",
		ContextLength: 32, Template: "template",
	}, nil
}

type lifecycleEstimator struct{}

func (lifecycleEstimator) ValidateModel(string, string, string) error { return nil }
func (lifecycleEstimator) EstimateTokens(string) (int, error)         { return 1, nil }
func (lifecycleEstimator) Name() string                               { return "lifecycle-test" }

type lifecycleGenerator struct{}

func (lifecycleGenerator) Generate(_ context.Context, model string, _ promptbudget.Result) (inferencegate.GenerationResult, error) {
	return inferencegate.GenerationResult{
		Model: model, Text: "ok", PromptTokens: 1, GeneratedTokens: 1,
	}, nil
}

func TestRuntimeCloseWaitsForInFlightGenerate(t *testing.T) {
	t.Parallel()

	renderer := &blockingRenderer{
		entered: make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	gate, err := inferencegate.New(
		lifecycleInspector{}, renderer, lifecycleEstimator{}, lifecycleGenerator{},
	)
	if err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{gate: gate}

	generateDone := make(chan error, 1)
	go func() {
		_, generateErr := runtime.Generate(context.Background(), inferencegate.Request{
			Model: "test:latest", Input: inferencegate.PromptInput{User: "request"},
			NumPredict: 4, SafetyReserve: 1,
		})
		generateDone <- generateErr
	}()

	select {
	case <-renderer.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("Generate() did not reach the blocking renderer")
	}

	closeDone := make(chan struct{})
	go func() {
		runtime.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
		t.Fatal("Close() returned while Generate() was still in flight")
	case <-time.After(50 * time.Millisecond):
	}

	close(renderer.release)
	select {
	case generateErr := <-generateDone:
		if generateErr != nil {
			t.Fatalf("in-flight Generate() failed: %v", generateErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight Generate() did not finish after renderer release")
	}

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close() did not return after in-flight Generate() completed")
	}

	if _, err := runtime.Generate(context.Background(), inferencegate.Request{
		Model: "test:latest", Input: inferencegate.PromptInput{User: "later"},
		NumPredict: 4, SafetyReserve: 1,
	}); err == nil {
		t.Fatal("Generate() accepted a request after Close()")
	}
}

func TestRuntimeCloseWaitsUntilCancelledGenerateExits(t *testing.T) {
	t.Parallel()

	renderer := &blockingRenderer{
		entered: make(chan struct{}, 1),
		release: make(chan struct{}),
	}
	gate, err := inferencegate.New(
		lifecycleInspector{}, renderer, lifecycleEstimator{}, lifecycleGenerator{},
	)
	if err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{gate: gate}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	generateDone := make(chan error, 1)
	go func() {
		_, generateErr := runtime.Generate(ctx, inferencegate.Request{
			Model: "test:latest", Input: inferencegate.PromptInput{User: "cancel"},
			NumPredict: 4, SafetyReserve: 1,
		})
		generateDone <- generateErr
	}()

	select {
	case <-renderer.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("Generate() did not reach the blocking renderer")
	}

	closeDone := make(chan struct{})
	go func() {
		runtime.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
		t.Fatal("Close() returned while the cancellable Generate() was still in flight")
	case <-time.After(50 * time.Millisecond):
	}

	cancel()
	select {
	case generateErr := <-generateDone:
		if generateErr == nil || !strings.Contains(generateErr.Error(), context.Canceled.Error()) {
			t.Fatalf("cancelled Generate() error = %v, want context cancellation", generateErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Generate() did not exit after context cancellation")
	}

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close() did not finish after the cancelled request exited")
	}
}

func TestRuntimeCloseWaitsForMultipleConcurrentGenerates(t *testing.T) {
	t.Parallel()

	renderer := &blockingRenderer{
		entered: make(chan struct{}, 2),
		release: make(chan struct{}),
	}
	gate, err := inferencegate.New(
		lifecycleInspector{}, renderer, lifecycleEstimator{}, lifecycleGenerator{},
	)
	if err != nil {
		t.Fatal(err)
	}
	runtime := &Runtime{gate: gate}

	const requests = 2
	generateDone := make(chan error, requests)
	for i := 0; i < requests; i++ {
		go func() {
			_, generateErr := runtime.Generate(context.Background(), inferencegate.Request{
				Model: "test:latest", Input: inferencegate.PromptInput{User: "parallel"},
				NumPredict: 4, SafetyReserve: 1,
			})
			generateDone <- generateErr
		}()
	}

	for i := 0; i < requests; i++ {
		select {
		case <-renderer.entered:
		case <-time.After(2 * time.Second):
			t.Fatalf("only %d concurrent Generate() calls reached renderer", i)
		}
	}

	closeDone := make(chan struct{})
	go func() {
		runtime.Close()
		close(closeDone)
	}()

	select {
	case <-closeDone:
		t.Fatal("Close() returned while concurrent Generate() calls were in flight")
	case <-time.After(50 * time.Millisecond):
	}

	close(renderer.release)
	for i := 0; i < requests; i++ {
		select {
		case generateErr := <-generateDone:
			if generateErr != nil {
				t.Fatalf("concurrent Generate() failed: %v", generateErr)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("concurrent Generate() call %d did not finish", i+1)
		}
	}

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Close() did not return after all concurrent requests completed")
	}
}
