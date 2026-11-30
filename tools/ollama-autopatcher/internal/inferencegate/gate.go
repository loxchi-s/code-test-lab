package inferencegate

import (
	"context"
	"fmt"
	"reflect"
	"strings"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

const (
	maxRenderInputBytes = 2 << 20
	maxTemplateBytes    = 256 << 10
)

// ModelInspector is the read-only port used to inspect the installed model.
type ModelInspector interface {
	Inspect(ctx context.Context, model string) (ModelSnapshot, error)
}

// TemplateRenderer must render the exact inspected Ollama template semantics.
// Implementations must fail closed for unsupported template functions or syntax.
// Implementations must honor ctx cancellation and return promptly; Runtime.Close
// waits for every in-flight Generate call to return before releasing transport.
type TemplateRenderer interface {
	Render(ctx context.Context, template string, input PromptInput) (string, error)
}

// ModelBoundEstimator verifies the model/template binding before counting tokens.
type ModelBoundEstimator interface {
	promptbudget.TokenEstimator
	ValidateModel(modelTag, modelDigest, template string) error
}

// Generator is the low-level Ollama generation port.
type Generator interface {
	Generate(ctx context.Context, model string, prompt promptbudget.Result) (GenerationResult, error)
}

// ModelSnapshot is the application-owned model metadata returned by the inspector port.
type ModelSnapshot struct {
	ModelTag      string
	Digest        string
	ContextLength int
	Template      string
}

// GenerationResult is the application-owned result returned by the generator port.
type GenerationResult struct {
	Model           string
	Text            string
	PromptTokens    int
	GeneratedTokens int
	DoneReason      string
}

// PromptInput is the typed, untrusted content supplied to the renderer.
type PromptInput struct {
	System string
	User   string
}

// Request contains generation limits; NumCtx always comes from inspected metadata.
type Request struct {
	Model         string
	Input         PromptInput
	NumPredict    int
	SafetyReserve int
}

// Gate is the application orchestration boundary for inference.
type Gate struct {
	inspector ModelInspector
	renderer  TemplateRenderer
	estimator ModelBoundEstimator
	generator Generator
}

// New constructs a gate only when every required port is present.
func New(
	inspector ModelInspector,
	renderer TemplateRenderer,
	estimator ModelBoundEstimator,
	generator Generator,
) (*Gate, error) {
	if isNil(inspector) || isNil(renderer) || isNil(estimator) || isNil(generator) {
		return nil, fmt.Errorf("inference gate requires inspector, renderer, estimator, and generator")
	}
	return &Gate{
		inspector: inspector,
		renderer:  renderer,
		estimator: estimator,
		generator: generator,
	}, nil
}

// Generate enforces inspect -> identity validation -> render -> budget -> inference.
// It never truncates prompt content and stops on any failed precondition.
func (g *Gate) Generate(ctx context.Context, request Request) (GenerationResult, error) {
	if g == nil || isNil(g.inspector) || isNil(g.renderer) || isNil(g.estimator) || isNil(g.generator) {
		return GenerationResult{}, fmt.Errorf("inference gate is not initialized")
	}
	if ctx == nil {
		return GenerationResult{}, fmt.Errorf("inference context must not be nil")
	}
	if strings.TrimSpace(request.Model) == "" {
		return GenerationResult{}, fmt.Errorf("model tag must not be empty")
	}
	if strings.TrimSpace(request.Input.System) == "" && strings.TrimSpace(request.Input.User) == "" {
		return GenerationResult{}, fmt.Errorf("prompt input must not be empty")
	}
	if len(request.Input.System) > maxRenderInputBytes ||
		len(request.Input.User) > maxRenderInputBytes-len(request.Input.System) {
		return GenerationResult{}, fmt.Errorf("prompt input exceeds %d bytes", maxRenderInputBytes)
	}
	if err := ctx.Err(); err != nil {
		return GenerationResult{}, err
	}

	model, err := g.inspector.Inspect(ctx, request.Model)
	if err != nil {
		return GenerationResult{}, fmt.Errorf("inspect target model: %w", err)
	}
	if model.ModelTag != request.Model || model.ContextLength < 1 ||
		strings.TrimSpace(model.Template) == "" || len(model.Template) > maxTemplateBytes {
		return GenerationResult{}, fmt.Errorf("inspected model metadata is incomplete or inconsistent")
	}
	if err := g.estimator.ValidateModel(model.ModelTag, model.Digest, model.Template); err != nil {
		return GenerationResult{}, fmt.Errorf("validate tokenizer/model identity: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return GenerationResult{}, err
	}

	rendered, err := g.renderer.Render(ctx, model.Template, request.Input)
	if err != nil {
		return GenerationResult{}, fmt.Errorf("render inspected Ollama template: %w", err)
	}
	if strings.TrimSpace(rendered) == "" {
		return GenerationResult{}, fmt.Errorf("template renderer returned an empty prompt")
	}
	if err := ctx.Err(); err != nil {
		return GenerationResult{}, err
	}

	budget, err := promptbudget.Build(rendered, promptbudget.Config{
		NumCtx:        model.ContextLength,
		NumPredict:    request.NumPredict,
		SafetyReserve: request.SafetyReserve,
	}, g.estimator)
	if err != nil {
		return GenerationResult{}, fmt.Errorf("build prompt budget: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return GenerationResult{}, err
	}

	result, err := g.generator.Generate(ctx, request.Model, budget)
	if err != nil {
		return GenerationResult{}, fmt.Errorf("generate with verified prompt: %w", err)
	}
	if result.Model != request.Model || strings.TrimSpace(result.Text) == "" ||
		result.PromptTokens != budget.EstimatedInputTokens || result.GeneratedTokens < 1 ||
		result.GeneratedTokens > budget.NumPredict ||
		result.PromptTokens+result.GeneratedTokens > budget.NumCtx-budget.SafetyReserve {
		return GenerationResult{}, fmt.Errorf("generator returned inconsistent or out-of-budget response metadata")
	}
	return result, nil
}

func isNil(value any) bool {
	if value == nil {
		return true
	}
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
