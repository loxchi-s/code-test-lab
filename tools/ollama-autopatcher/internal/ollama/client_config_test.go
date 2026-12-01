package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

func TestGenerateWithConfigSendsSamplingOptionsAndReturnsMetrics(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request generateRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		options := request.Options
		if options.Temperature != 0.1 || options.TopP == nil || *options.TopP != 0.3 || options.TopK == nil || *options.TopK != 15 ||
			options.RepeatPenalty != 1.1 || options.RepeatLastN == nil || *options.RepeatLastN != 64 || options.NumThread != 4 ||
			len(options.Stop) != 1 || options.Stop[0] != "<|im_end|>" {
			t.Errorf("sampling options mismatch: %+v", options)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Model: "qwen2.5-coder:1.5b", Response: "candidate", Done: true,
			DoneReason: "stop", PromptEvalCount: 10, EvalCount: 5,
			TotalDuration: 262660000000, LoadDuration: 1000000000,
			PromptEvalDuration: 240000000000, EvalDuration: 21660000000,
		})
	}))
	defer server.Close()

	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	prompt, err := promptbudget.Build("model test prompt", promptbudget.Config{
		NumCtx: 4096, NumPredict: 768, SafetyReserve: 128,
	}, testEstimator{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.GenerateWithConfig(context.Background(), "qwen2.5-coder:1.5b", prompt, GenerateConfig{
		Temperature: 0.1, TopP: 0.3, TopK: 15,
		RepeatPenalty: 1.1, RepeatLastN: 64, NumThread: 4, Stop: []string{"<|im_end|>"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.TotalDuration != 262660000000 || got.PromptEvalDuration != 240000000000 ||
		got.EvalDuration != 21660000000 || got.LoadDuration != 1000000000 {
		t.Fatalf("server timings not preserved: %+v", got)
	}
}

func TestGenerateWithConfigPreservesExplicitZeroRepeatLastN(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		var options map[string]json.RawMessage
		if err := json.Unmarshal(payload["options"], &options); err != nil {
			t.Errorf("decode options: %v", err)
			return
		}
		value, exists := options["repeat_last_n"]
		if !exists || string(value) != "0" {
			t.Errorf("explicit zero repeat_last_n was omitted or changed: %s", value)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Response: "ok", Done: true, DoneReason: "stop", PromptEvalCount: 10, EvalCount: 1,
		})
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.GenerateWithConfig(context.Background(), "model:latest", validPrompt(), GenerateConfig{
		Temperature: 0.1, RepeatPenalty: 1.1, RepeatLastN: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGenerateWithConfigRejectsInvalidOptions(t *testing.T) {
	cases := []GenerateConfig{
		{Temperature: -0.1, RepeatPenalty: 1.1},
		{Temperature: 0.1, TopP: 1.1, RepeatPenalty: 1.1},
		{Temperature: 0.1, TopK: -1, RepeatPenalty: 1.1},
		{Temperature: 0.1, RepeatPenalty: 0.01},
		{Temperature: 0.1, RepeatPenalty: 1.1, RepeatLastN: -1},
		{Temperature: 0.1, RepeatPenalty: 1.1, NumThread: 2048},
		{Temperature: 0.1, RepeatPenalty: 1.1, Stop: []string{""}},
		{Temperature: 0.1, RepeatPenalty: 1.1, Stop: []string{"<|im_end|>", "<|im_end|>"}},
	}
	client, err := NewClient("http://127.0.0.1:11434", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for _, config := range cases {
		if _, err := client.GenerateWithConfig(context.Background(), "qwen2.5-coder:1.5b", validPrompt(), config); err == nil {
			t.Errorf("expected invalid options to be rejected: %+v", config)
		}
	}
}
