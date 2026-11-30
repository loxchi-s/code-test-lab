package ollamaadapter

import (
	"context"
	"fmt"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/inferencegate"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/ollama"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

// Adapter translates the Ollama transport into application-owned inference ports.
// It is the only package permitted to depend on the low-level Ollama client.
type Adapter struct {
	client *ollama.Client
}

// New creates a bounded loopback-only Ollama adapter.
func New(endpoint string, timeout time.Duration) (*Adapter, error) {
	client, err := ollama.NewClient(endpoint, timeout)
	if err != nil {
		return nil, fmt.Errorf("create Ollama transport: %w", err)
	}
	return &Adapter{client: client}, nil
}

// Close releases idle connections owned by the underlying Ollama transport.
func (a *Adapter) Close() {
	if a == nil || a.client == nil {
		return
	}
	a.client.Close()
}

// Inspect maps Ollama model metadata into the application-owned snapshot.
func (a *Adapter) Inspect(ctx context.Context, model string) (inferencegate.ModelSnapshot, error) {
	if a == nil || a.client == nil {
		return inferencegate.ModelSnapshot{}, fmt.Errorf("Ollama adapter is not initialized")
	}
	info, err := a.client.Inspect(ctx, model)
	if err != nil {
		return inferencegate.ModelSnapshot{}, fmt.Errorf("inspect Ollama model: %w", err)
	}
	return inferencegate.ModelSnapshot{
		ModelTag:      info.ModelTag,
		Digest:        info.Digest,
		ContextLength: info.ContextLength,
		Template:      info.Template,
	}, nil
}

// Generate maps the verified application budget to the low-level raw transport.
func (a *Adapter) Generate(
	ctx context.Context,
	model string,
	budget promptbudget.Result,
) (inferencegate.GenerationResult, error) {
	if a == nil || a.client == nil {
		return inferencegate.GenerationResult{}, fmt.Errorf("Ollama adapter is not initialized")
	}
	response, err := a.client.Generate(ctx, model, budget)
	if err != nil {
		return inferencegate.GenerationResult{}, fmt.Errorf("generate through Ollama: %w", err)
	}
	return inferencegate.GenerationResult{
		Model:           response.Model,
		Text:            response.Text,
		PromptTokens:    response.PromptTokens,
		GeneratedTokens: response.GeneratedTokens,
		DoneReason:      response.DoneReason,
	}, nil
}

var (
	_ inferencegate.ModelInspector = (*Adapter)(nil)
	_ inferencegate.Generator      = (*Adapter)(nil)
)
