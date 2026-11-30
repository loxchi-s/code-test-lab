package tokenizer

import (
	"strings"
	"testing"
)

func TestQwen25ByteUpperBoundIncludesTemplateReserve(t *testing.T) {
	estimator, err := NewQwen25ByteUpperBound("qwen2.5-coder:1.5b", 1024)
	if err != nil {
		t.Fatal(err)
	}
	got, err := estimator.EstimateTokens("abc")
	if err != nil {
		t.Fatal(err)
	}
	if got != 1027 {
		t.Fatalf("EstimateTokens() = %d, want 1027", got)
	}
}

func TestQwen25ByteUpperBoundRejectsUnsupportedModel(t *testing.T) {
	if _, err := NewQwen25ByteUpperBound("llama3:8b", 1024); err == nil {
		t.Fatal("expected unsupported tokenizer family to be rejected")
	}
}

func TestQwen25ByteUpperBoundRejectsInvalidReserveAndPrompt(t *testing.T) {
	for _, reserve := range []int{0, maxReserve + 1} {
		if _, err := NewQwen25ByteUpperBound("qwen2.5-coder:1.5b", reserve); err == nil {
			t.Fatalf("expected reserve %d to be rejected", reserve)
		}
	}
	estimator, err := NewQwen25ByteUpperBound("qwen2.5-coder:1.5b", 1024)
	if err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"", strings.Repeat("x", maxPromptBytes+1), string([]byte{0xff})} {
		if _, err := estimator.EstimateTokens(prompt); err == nil {
			t.Fatal("expected invalid prompt to be rejected")
		}
	}
}
