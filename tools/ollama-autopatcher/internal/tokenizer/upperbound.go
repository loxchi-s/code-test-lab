package tokenizer

import (
	"fmt"
	"strings"

	hftokenizer "github.com/surya-mp/go-tokenizer"
)

const maxReserve = 1 << 16

type Encoder interface {
	Encode(text string) ([]int, error)
}

// Qwen25Tokenizer provides model-aligned token counts from a local Hugging Face
// tokenizer.json. It never downloads model assets or falls back to heuristics.
type Qwen25Tokenizer struct {
	model          string
	encoder        Encoder
	templateTokens int
}

func LoadQwen25Tokenizer(model, tokenizerJSON string, templateTokens int) (*Qwen25Tokenizer, error) {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if !strings.HasPrefix(normalized, "qwen2.5-coder:") {
		return nil, fmt.Errorf("tokenizer asset is restricted to qwen2.5-coder models")
	}
	if strings.TrimSpace(tokenizerJSON) == "" {
		return nil, fmt.Errorf("tokenizer.json path is required")
	}
	if templateTokens < 1 || templateTokens > maxReserve {
		return nil, fmt.Errorf("template token reserve must be between 1 and %d", maxReserve)
	}
	encoder, err := hftokenizer.LoadByteLevelTokenizer(tokenizerJSON)
	if err != nil {
		return nil, fmt.Errorf("load Qwen2.5 ByteLevel tokenizer: %w", err)
	}
	return NewQwen25TokenizerWithEncoder(normalized, encoder, templateTokens)
}

func NewQwen25TokenizerWithEncoder(model string, encoder Encoder, templateTokens int) (*Qwen25Tokenizer, error) {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if !strings.HasPrefix(normalized, "qwen2.5-coder:") {
		return nil, fmt.Errorf("tokenizer asset is restricted to qwen2.5-coder models")
	}
	if encoder == nil {
		return nil, fmt.Errorf("tokenizer encoder is required")
	}
	if templateTokens < 1 || templateTokens > maxReserve {
		return nil, fmt.Errorf("template token reserve must be between 1 and %d", maxReserve)
	}
	return &Qwen25Tokenizer{model: normalized, encoder: encoder, templateTokens: templateTokens}, nil
}

func (e *Qwen25Tokenizer) Name() string {
	if e == nil {
		return ""
	}
	return "qwen2.5-huggingface-bytelevel+" + e.model
}

func (e *Qwen25Tokenizer) EstimateTokens(prompt string) (int, error) {
	if e == nil || e.encoder == nil {
		return 0, fmt.Errorf("tokenizer is not initialized")
	}
	if strings.TrimSpace(prompt) == "" {
		return 0, fmt.Errorf("prompt must not be empty")
	}
	ids, err := e.encoder.Encode(prompt)
	if err != nil {
		return 0, fmt.Errorf("encode prompt with Qwen2.5 tokenizer: %w", err)
	}
	if len(ids) < 1 {
		return 0, fmt.Errorf("tokenizer returned an empty token sequence")
	}
	return len(ids) + e.templateTokens, nil
}
