package inferencecomposition

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/inferencegate"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/modeltokenizer"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/ollamaadapter"
)

// Runtime owns the inference gate and its transport lifecycle.
type Runtime struct {
	mu      sync.RWMutex
	gate    *inferencegate.Gate
	adapter *ollamaadapter.Adapter
	closed  bool
}

// New wires application ports to Ollama. The renderer and model-bound tokenizer are mandatory.
func New(endpoint string, timeout time.Duration, renderer inferencegate.TemplateRenderer, estimator *modeltokenizer.Estimator) (*Runtime, error) {
	if isNilDependency(renderer) || estimator == nil {
		return nil, fmt.Errorf("inference composition requires a template renderer and model-bound tokenizer")
	}
	adapter, err := ollamaadapter.New(endpoint, timeout)
	if err != nil {
		return nil, fmt.Errorf("initialize Ollama adapter: %w", err)
	}
	gate, err := inferencegate.New(adapter, renderer, estimator, adapter)
	if err != nil {
		adapter.Close()
		return nil, fmt.Errorf("compose inference gate: %w", err)
	}
	return &Runtime{gate: gate, adapter: adapter}, nil
}

// Generate delegates to the gate while holding a read lock so Close waits for
// in-flight requests and prevents new requests after the runtime is closed.
func (r *Runtime) Generate(ctx context.Context, request inferencegate.Request) (inferencegate.GenerationResult, error) {
	if r == nil {
		return inferencegate.GenerationResult{}, fmt.Errorf("inference runtime is not initialized")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.closed || r.gate == nil {
		return inferencegate.GenerationResult{}, fmt.Errorf("inference runtime is closed or not initialized")
	}
	return r.gate.Generate(ctx, request)
}

// Close prevents new inference requests, waits for in-flight requests, and releases transport resources.
func (r *Runtime) Close() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	if r.adapter != nil {
		r.adapter.Close()
	}
}

func isNilDependency(value any) bool {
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
