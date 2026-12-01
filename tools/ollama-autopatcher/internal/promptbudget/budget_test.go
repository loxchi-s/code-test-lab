package promptbudget

import (
	"errors"
	"strings"
	"testing"
)

type pointerEstimator struct{}

func (*pointerEstimator) EstimateTokens(string) (int, error) { return 1, nil }
func (*pointerEstimator) Name() string                       { return "pointer" }

type fixedEstimator struct {
	tokens int
	err    error
	name   string
}

type countingEstimator struct {
	called bool
	input  string
}

func (e *countingEstimator) EstimateTokens(input string) (int, error) {
	e.called = true
	e.input = input
	return 1, nil
}

func (*countingEstimator) Name() string { return "counting-tokenizer" }

func (e fixedEstimator) EstimateTokens(string) (int, error) {
	return e.tokens, e.err
}

func (e fixedEstimator) Name() string {
	return e.name
}

func TestBuildAcceptsPromptWithinNinetyPercentAndCapacity(t *testing.T) {
	prompt := "keep every byte"
	got, err := Build(prompt, Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128},
		fixedEstimator{tokens: 2944, name: "test-tokenizer"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Prompt != prompt || got.System != "" {
		t.Fatal("prompt content or system metadata was changed")
	}
	if got.MaxInputTokens != 2944 || got.EstimatedInputTokens != 2944 {
		t.Fatalf("unexpected budget result: %+v", got)
	}
}

func TestBuildRejectsPromptAboveInputBudget(t *testing.T) {
	_, err := Build("prompt", Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128},
		fixedEstimator{tokens: 2945, name: "test-tokenizer"})
	if err == nil || !strings.Contains(err.Error(), "refusing to truncate") {
		t.Fatalf("expected fail-closed budget rejection, got %v", err)
	}
}

func TestBuildResultCarriesVerifiedProvenance(t *testing.T) {
	config := Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128}
	result, err := Build("prompt", config, fixedEstimator{tokens: 5, name: "test-tokenizer"})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Verified() {
		t.Fatal("expected Build result to carry verified provenance")
	}
	if (Result{Prompt: "prompt", Estimator: "forged", EstimatedInputTokens: 5}).Verified() {
		t.Fatal("manually constructed result must not carry verified provenance")
	}
	result.Prompt = "different prompt"
	if result.Verified() {
		t.Fatal("mutated prompt must invalidate budget provenance")
	}
}

func TestBuildRejectsTypedNilEstimator(t *testing.T) {
	var estimator *pointerEstimator
	_, err := Build("prompt", Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128}, estimator)
	if !errors.Is(err, ErrEstimatorUnavailable) {
		t.Fatalf("expected typed nil estimator to be rejected, got %v", err)
	}
}

func TestBuildRejectsUnavailableEstimator(t *testing.T) {
	_, err := Build("prompt", Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128}, nil)
	if !errors.Is(err, ErrEstimatorUnavailable) {
		t.Fatalf("expected ErrEstimatorUnavailable, got %v", err)
	}
}

func TestBuildRejectsEstimatorFailure(t *testing.T) {
	estimatorErr := errors.New("tokenizer unavailable")
	_, err := Build("prompt", Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128},
		fixedEstimator{err: estimatorErr, name: "test-tokenizer"})
	if err == nil || !errors.Is(err, estimatorErr) {
		t.Fatalf("expected estimator error to propagate, got %v", err)
	}
}

func TestBuildRejectsInvalidEstimatorResults(t *testing.T) {
	cases := []fixedEstimator{
		{tokens: 0, name: "zero"},
		{tokens: -1, name: "negative"},
		{tokens: 1, name: ""},
	}
	for _, estimator := range cases {
		if _, err := Build("prompt", Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128}, estimator); err == nil {
			t.Fatalf("expected estimator result to be rejected: %+v", estimator)
		}
	}
}

func TestBuildRejectsInvalidContextConfiguration(t *testing.T) {
	configs := []Config{
		{NumCtx: 0, NumPredict: 1, SafetyReserve: 0},
		{NumCtx: 4096, NumPredict: 0, SafetyReserve: 0},
		{NumCtx: 4096, NumPredict: 4096, SafetyReserve: 0},
		{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 3072},
		{NumCtx: 4096, NumPredict: int(^uint(0) >> 1), SafetyReserve: 128},
	}
	for _, config := range configs {
		if _, err := Build("prompt", config, fixedEstimator{tokens: 1, name: "test"}); err == nil {
			t.Fatalf("expected invalid config to be rejected: %+v", config)
		}
	}
}

func TestBuildRejectsPromptBeforeCallingEstimatorWhenByteBoundExceeded(t *testing.T) {
	config := Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128}
	estimator := &countingEstimator{}
	_, err := Build(strings.Repeat("x", 2945), config, estimator)
	if err == nil {
		t.Fatal("expected conservative preflight byte limit rejection")
	}
	if estimator.called {
		t.Fatal("estimator must not run for input beyond the preflight byte bound")
	}
}

func TestBuildEnforcesFixedPreflightBoundForLargeContexts(t *testing.T) {
	config := Config{NumCtx: maxContextSize, NumPredict: 1}
	estimator := &countingEstimator{}
	_, err := Build(strings.Repeat("x", maxPreflightBytes+1), config, estimator)
	if err == nil {
		t.Fatal("expected fixed preflight byte limit rejection")
	}
	if estimator.called {
		t.Fatal("estimator must not run above the fixed preflight byte limit")
	}
}

func TestBuildRejectsEmptyAndOversizedPrompt(t *testing.T) {
	estimator := fixedEstimator{tokens: 1, name: "test"}
	config := Config{NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128}
	if _, err := Build("  \n", config, estimator); err == nil {
		t.Fatal("expected empty prompt rejection")
	}
	if _, err := Build(strings.Repeat("x", maxPromptBytes+1), config, estimator); err == nil {
		t.Fatal("expected oversized prompt rejection")
	}
}

func TestBuildIncludesSystemPromptInTokenEstimate(t *testing.T) {
	estimator := &countingEstimator{}
	result, err := Build("user prompt", Config{
		System: "system instruction", NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128,
	}, estimator)
	if err != nil {
		t.Fatal(err)
	}
	if estimator.input != "system instruction\nuser prompt" {
		t.Fatalf("estimator input = %q", estimator.input)
	}
	if result.System != "system instruction" || !result.Verified() {
		t.Fatalf("system prompt missing from verified budget result: %+v", result)
	}
	result.System = "changed system"
	if result.Verified() {
		t.Fatal("mutating system prompt must invalidate budget provenance")
	}
}

func TestBuildRejectsOversizedSystemPromptBeforeEstimator(t *testing.T) {
	estimator := &countingEstimator{}
	_, err := Build("prompt", Config{
		System: strings.Repeat("x", MaxSystemBytes+1),
		NumCtx: 4096, NumPredict: 1024, SafetyReserve: 128,
	}, estimator)
	if err == nil {
		t.Fatal("expected oversized system prompt rejection")
	}
	if estimator.called {
		t.Fatal("estimator must not run for oversized system prompt")
	}
}
