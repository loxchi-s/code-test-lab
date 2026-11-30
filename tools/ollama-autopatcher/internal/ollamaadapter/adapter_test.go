package ollamaadapter

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/inferencegate"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

type fixedEstimator struct{}

func (fixedEstimator) EstimateTokens(string) (int, error) { return 3, nil }
func (fixedEstimator) Name() string                       { return "adapter-test-estimator" }

func TestAdapterImplementsInferencePortsAgainstLoopbackOllamaAPI(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"models": []any{map[string]string{
				"name":   "model:latest",
				"digest": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			}},
		})
	})
	mux.HandleFunc("/api/show", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"template": "verified-template",
			"model_info": map[string]any{
				"general.architecture": "qwen2",
				"qwen2.context_length": 4096,
			},
		})
	})
	mux.HandleFunc("/api/generate", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model  string `json:"model"`
			Raw    bool   `json:"raw"`
			Stream bool   `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if request.Model != "model:latest" || !request.Raw || request.Stream {
			http.Error(w, "unexpected generation request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"model":             "model:latest",
			"response":          "candidate",
			"done":              true,
			"done_reason":       "stop",
			"prompt_eval_count": 3,
			"eval_count":        2,
		})
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	host, _, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		t.Fatalf("test server is not bound to loopback: addr=%q err=%v", server.Listener.Addr(), err)
	}

	adapter, err := New(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer adapter.Close()

	var inspector inferencegate.ModelInspector = adapter
	snapshot, err := inspector.Inspect(context.Background(), "model:latest")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.ModelTag != "model:latest" || snapshot.ContextLength != 4096 ||
		snapshot.Digest == "" || snapshot.Template != "verified-template" {
		t.Fatalf("unexpected model snapshot: %+v", snapshot)
	}

	budget, err := promptbudget.Build("raw rendered prompt", promptbudget.Config{
		NumCtx: 4096, NumPredict: 128, SafetyReserve: 64,
	}, fixedEstimator{})
	if err != nil {
		t.Fatal(err)
	}
	var generator inferencegate.Generator = adapter
	result, err := generator.Generate(context.Background(), "model:latest", budget)
	if err != nil {
		t.Fatal(err)
	}
	if result.Model != "model:latest" || result.Text != "candidate" ||
		result.PromptTokens != 3 || result.GeneratedTokens != 2 {
		t.Fatalf("unexpected generation result: %+v", result)
	}
}

func TestAdapterRejectsUninitializedReceiver(t *testing.T) {
	var adapter *Adapter
	if _, err := adapter.Inspect(context.Background(), "model:latest"); err == nil {
		t.Fatal("expected nil adapter inspection to fail")
	}
	if _, err := adapter.Generate(context.Background(), "model:latest", promptbudget.Result{}); err == nil {
		t.Fatal("expected nil adapter generation to fail")
	}
	adapter.Close()
}
