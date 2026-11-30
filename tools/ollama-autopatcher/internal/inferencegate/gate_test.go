package inferencegate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

type fakeInspector struct {
	model ModelSnapshot
	err   error
	calls int
}

func (f *fakeInspector) Inspect(context.Context, string) (ModelSnapshot, error) {
	f.calls++
	return f.model, f.err
}

type fakeRenderer struct {
	prompt string
	err    error
	calls  int
}

func (f *fakeRenderer) Render(_ context.Context, template string, input PromptInput) (string, error) {
	f.calls++
	if template == "" || input.User == "" {
		return "", errors.New("missing renderer input")
	}
	return f.prompt, f.err
}

type fakeEstimator struct {
	identityErr error
	calls       int
}

func (f *fakeEstimator) ValidateModel(string, string, string) error { return f.identityErr }
func (f *fakeEstimator) EstimateTokens(string) (int, error) {
	f.calls++
	return 12, nil
}
func (f *fakeEstimator) Name() string { return "fake-model-bound-estimator" }

type fakeGenerator struct {
	response GenerationResult
	err      error
	calls    int
	budget   promptbudget.Result
}

func (f *fakeGenerator) Generate(_ context.Context, _ string, budget promptbudget.Result) (GenerationResult, error) {
	f.calls++
	f.budget = budget
	return f.response, f.err
}

func newTestGate(t *testing.T) (*Gate, *fakeInspector, *fakeRenderer, *fakeEstimator, *fakeGenerator) {
	t.Helper()
	inspector := &fakeInspector{model: ModelSnapshot{
		ModelTag: "model:latest", Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		ContextLength: 4096, Template: "verified-template",
	}}
	renderer := &fakeRenderer{prompt: "rendered full prompt"}
	estimator := &fakeEstimator{}
	generator := &fakeGenerator{response: GenerationResult{Model: "model:latest", Text: "candidate", PromptTokens: 12, GeneratedTokens: 2}}
	gate, err := New(inspector, renderer, estimator, generator)
	if err != nil {
		t.Fatal(err)
	}
	return gate, inspector, renderer, estimator, generator
}

func TestGenerateRunsPreflightInOrderAndUsesInspectedContext(t *testing.T) {
	gate, inspector, renderer, estimator, generator := newTestGate(t)
	got, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "candidate" || inspector.calls != 1 || renderer.calls != 1 ||
		estimator.calls != 1 || generator.calls != 1 {
		t.Fatalf("unexpected gate execution: response=%+v calls=%d/%d/%d/%d",
			got, inspector.calls, renderer.calls, estimator.calls, generator.calls)
	}
	if generator.budget.NumCtx != 4096 || generator.budget.Prompt != "rendered full prompt" ||
		!generator.budget.Verified() {
		t.Fatalf("generator received unexpected budget: %+v", generator.budget)
	}
}

func TestGenerateFailsClosedBeforeRenderingOnIdentityMismatch(t *testing.T) {
	gate, inspector, renderer, _, generator := newTestGate(t)
	estimator := &fakeEstimator{identityErr: errors.New("identity mismatch")}
	gate, err := New(inspector, renderer, estimator, generator)
	if err != nil {
		t.Fatal(err)
	}
	_, err = gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil || renderer.calls != 0 || generator.calls != 0 {
		t.Fatalf("identity mismatch did not fail closed: err=%v renderer=%d generator=%d",
			err, renderer.calls, generator.calls)
	}
}

func TestGenerateDoesNotCallGeneratorWhenRenderingFails(t *testing.T) {
	gate, _, renderer, _, generator := newTestGate(t)
	renderer.err = errors.New("unsupported template")
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil || generator.calls != 0 {
		t.Fatalf("render failure did not stop generation: err=%v calls=%d", err, generator.calls)
	}
}

func TestGenerateRejectsInconsistentModelMetadata(t *testing.T) {
	gate, inspector, renderer, _, generator := newTestGate(t)
	inspector.model.ModelTag = "other:latest"
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil || renderer.calls != 0 || generator.calls != 0 {
		t.Fatalf("inconsistent metadata did not fail closed: err=%v", err)
	}
}

func TestGenerateRejectsInvalidBudgetBeforeInference(t *testing.T) {
	gate, _, _, _, generator := newTestGate(t)
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 4096, SafetyReserve: 0,
	})
	if err == nil || generator.calls != 0 {
		t.Fatalf("invalid budget reached generator: err=%v calls=%d", err, generator.calls)
	}
}

func TestGeneratePropagatesInspectionFailure(t *testing.T) {
	gate, inspector, _, _, generator := newTestGate(t)
	inspector.err = errors.New("offline")
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil || generator.calls != 0 {
		t.Fatalf("inspection failure did not stop generation: err=%v", err)
	}
}

func TestNewRejectsNilDependencies(t *testing.T) {
	_, err := New(&fakeInspector{}, nil, &fakeEstimator{}, &fakeGenerator{})
	if err == nil {
		t.Fatal("expected missing renderer to be rejected")
	}
}

func TestNewRejectsTypedNilDependency/(t *testing.T) {
	var inspector *fakeInspector
	_, err := New(inspector, &fakeRenderer{}, &fakeEstimator{}, &fakeGenerator{})
	if err == nil {
		t.Fatal("expected typed nil inspector to be rejected")
	}
}

func TestGenerateRejectsOversizedRenderInputBeforeInspection(t *testing.T) {
	gate, inspector, _, _, generator := newTestGate(t)
	_, err := gate.Generate(context.Background(), Request{
		Model:      "model:latest",
		Input:      PromptInput{User: strings.Repeat("x", maxRenderInputBytes+1)},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil || inspector.calls != 0 || generator.calls != 0 {
		t.Fatalf("oversized input was not rejected before inspection: err=%v inspect=%d generate=%d",
			err, inspector.calls, generator.calls)
	}
}

func TestGenerateRejectsNilContext(t *testing.T) {
	gate, inspector, _, _, generator := newTestGate(t)
	_, err := gate.Generate(nil, Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil || inspector.calls != 0 || generator.calls != 0 {
		t.Fatalf("nil context was not rejected: err=%v inspect=%d generate=%d",
			err, inspector.calls, generator.calls)
	}
}

func TestGenerateRejectsMismatchedResponseModel(t *testing.T) {
	gate, _, _, _, generator := newTestGate(t)
	generator.response.Model = "other:latest"
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil {
		t.Fatal("expected mismatched response model to be rejected")
	}
}

func TestGenerateRejectsResponseTokenCountMismatch(t *testing.T) {
	gate, _, _, _, generator := newTestGate(t)
	generator.response.PromptTokens++
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil {
		t.Fatal("expected prompt token count mismatch to be rejected")
	}
}

func TestGenerateRejectsResponseExceedingContext(t *testing.T) {
	gate, _, _, _, generator := newTestGate(t)
	generator.response.GeneratedTokens = 4096
	_, err := gate.Generate(context.Background(), Request{
		Model: "model:latest", Input: PromptInput{User: "request"},
		NumPredict: 128, SafetyReserve: 64,
	})
	if err == nil {
		t.Fatal("expected response exceeding context to be rejected")
	}
}
