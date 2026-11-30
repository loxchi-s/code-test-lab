package tokenizer

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxPromptBytes = 2 << 20
	maxReserve     = 1 << 16
)

// Qwen25ByteUpperBound is a conservative byte-level BPE upper bound, not an
// exact token count. The reserve accounts for the Ollama model template and
// special tokens that are not present in the caller's prompt string.
type Qwen25ByteUpperBound struct {
	model          string
	templateTokens int
}

func NewQwen25ByteUpperBound(model string, templateTokens int) (*Qwen25ByteUpperBound, error) {
	normalized := strings.ToLower(strings.TrimSpace(model))
	if !strings.HasPrefix(normalized, "qwen2.5-coder:") {
		return nil, fmt.Errorf("conservative byte upper bound is only enabled for qwen2.5-coder models")
	}
	if templateTokens < 1 || templateTokens > maxReserve {
		return nil, fmt.Errorf("template token reserve must be between 1 and %d", maxReserve)
	}
	return &Qwen25ByteUpperBound{model: normalized, templateTokens: templateTokens}, nil
}

func (e *Qwen25ByteUpperBound) Name() string {
	if e == nil {
		return ""
	}
	return "qwen2.5-byte-upper-bound+" + e.model
}

// EstimateTokens returns prompt UTF-8 bytes plus a mandatory template reserve.
// For byte-level BPE, merges can only reduce the number of tokens relative to
// bytes. The separate reserve bounds hidden template/special-token overhead.
func (e *Qwen25ByteUpperBound) EstimateTokens(prompt string) (int, error) {
	if e == nil {
		return 0, fmt.Errorf("token estimator is not initialized")
	}
	if len(prompt) == 0 || len(prompt) > maxPromptBytes || !utf8.ValidString(prompt) {
		return 0, fmt.Errorf("prompt must be valid UTF-8 and between 1 and %d bytes", maxPromptBytes)
	}
	return len(prompt) + e.templateTokens, nil
}
