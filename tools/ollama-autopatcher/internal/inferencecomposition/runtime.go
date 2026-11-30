package inferencecomposition

import (
	"fmt"
	"reflect"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/inferencegate"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/modeltokenizer"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/ollamaadapter"
)

// Runtime is the composition root for the inference application and Ollama adapter.
type Runtime struct {
	Gate    *inferencegate.Gate
	adapter *ollamaadapter.Adapter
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
	return &Runtime{Gate: gate, adapter: adapter}, nil
}

// Close releases the transport resources owned by this runtime.
func (r *Runtime) Close() {
	if r == nil || r.adapter == nil {
		return
	}
	r.adapter.Close()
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
