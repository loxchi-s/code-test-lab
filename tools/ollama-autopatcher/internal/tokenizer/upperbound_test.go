package tokenizer

import (
	"errors"
	"testing"
)

type fakeEncoder struct {
	ids []int
	err error
}

func (e fakeEncoder) Encode(string) ([]int, error) { return e.ids, e.err }

func TestQwen25TokenizerUsesExactEncodedTokenCountAndReserve(t *testing.T) {
	estimator, err := NewQwen25TokenizerWithEncoder("qwen2.5-coder:1.5b", fakeEncoder{ids: []int{1, 2, 3, 4}}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	got, err := estimator.EstimateTokens("prompt")
	if err != nil {
		t.Fatal(err)
	}
	if got != 1028 {
		t.Fatalf("EstimateTokens() = %d, want 1028", got)
	}
	if estimator.Name() != "qwen2.5-huggingface-bytelevel+qwen2.5-coder:1.5b" {
		t.Fatalf("unexpected estimator name %q", estimator.Name())
	}
}

func TestQwen25TokenizerRejectsUnsupportedModelAndMissingEncoder(t *testing.T) {
	if _, err := NewQwen25TokenizerWithEncoder("llama3:8b", fakeEncoder{ids: []int{1}}, 128); err == nil {
		t.Fatal("expected unsupported model family to be rejected")
	}
	if _, err := NewQwen25TokenizerWithEncoder("qwen2.5-coder:1.5b", nil, 128); err == nil {
		t.Fatal("expected missing encoder to be rejected")
	}
}

func TestQwen25TokenizerRejectsEmptyAndFailedTokenization(t *testing.T) {
	estimator, err := NewQwen25TokenizerWithEncoder("qwen2.5-coder:1.5b", fakeEncoder{err: errors.New("bad asset")}, 128)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := estimator.EstimateTokens("prompt"); err == nil {
		t.Fatal("expected tokenizer error to propagate")
	}
	estimator, err = NewQwen25TokenizerWithEncoder("qwen2.5-coder:1.5b", fakeEncoder{ids: []int{}}, 128)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := estimator.EstimateTokens("prompt"); err == nil {
		t.Fatal("expected empty token sequence to be rejected")
	}
	if _, err := estimator.EstimateTokens("  "); err == nil {
		t.Fatal("expected empty prompt to be rejected")
	}
}

func TestLoadQwen25TokenizerRejectsMissingAsset(t *testing.T) {
	if _, err := LoadQwen25Tokenizer("qwen2.5-coder:1.5b", "missing-tokenizer.json", 1024); err == nil {
		t.Fatal("expected missing tokenizer asset to be rejected")
	}
}
