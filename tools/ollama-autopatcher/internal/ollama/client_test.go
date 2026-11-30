package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

func validPrompt() promptbudget.Result {
	result, err := promptbudget.Build("strict prompt", promptbudget.Config{
		NumCtx: 512, NumPredict: 64, SafetyReserve: 32,
	}, testEstimator{})
	if err != nil {
		panic(err)
	}
	return result
}

type testEstimator struct{}

func (testEstimator) EstimateTokens(string) (int, error) { return 10, nil }
func (testEstimator) Name() string                       { return "test-tokenizer" }

func TestNewClientRejectsNonLoopbackEndpoints(t *testing.T) {
	endpoints := []string{
		"https://127.0.0.1:11434",
		"http://localhost:11434",
		"http://example.com:11434",
		"http://user@127.0.0.1:11434",
		"http://127.0.0.1:11434/api",
		"http://127.0.0.1:11434?redirect=1",
		"http://127.0.0.1:11434?",
		"http://127.0.0.1:11434:",
	}
	for _, endpoint := range endpoints {
		t.Run(endpoint, func(t *testing.T) {
			if _, err := NewClient(endpoint, time.Second); err == nil {
				t.Fatal("expected unsafe endpoint to be rejected")
			}
		})
	}
}

func TestCloseHandlesNilClient(t *testing.T) {
	var client *Client
	client.Close()
}

func TestGenerateRejectsUnverifiedBudgetResult(t *testing.T) {
	client, err := NewClient("http://127.0.0.1:11434", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	forged := promptbudget.Result{
		Prompt: "strict prompt", EstimatedInputTokens: 10, MaxInputTokens: 100,
		NumCtx: 512, NumPredict: 64, SafetyReserve: 32, Estimator: "claimed-tokenizer",
	}
	if _, err := client.Generate(context.Background(), "model:latest", forged); err == nil {
		t.Fatal("expected manually constructed budget result to be rejected")
	}
}

func TestNewClientRejectsInvalidTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second, maxRequestTimeout + time.Second} {
		if _, err := NewClient("http://127.0.0.1:11434", timeout); err == nil {
			t.Fatalf("expected timeout %s to be rejected", timeout)
		}
	}
}

func TestGenerateSendsBoundedNonStreamingRawRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/generate" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		var request generateRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if request.Model != "qwen2.5-coder:1.5b" || request.Prompt != "strict prompt" || request.Stream || !request.Raw {
			t.Errorf("unexpected request fields: %+v", request)
		}
		if request.Options.NumCtx != 512 || request.Options.NumPredict != 64 || request.Options.Temperature != 0 {
			t.Errorf("unexpected generation options: %+v", request.Options)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Model: "qwen2.5-coder:1.5b", Response: "<old>x</old>", Done: true,
			DoneReason: "stop", PromptEvalCount: 10, EvalCount: 3,
		})
	}))
	defer server.Close()

	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	got, err := client.Generate(context.Background(), "qwen2.5-coder:1.5b", validPrompt())
	if err != nil {
		t.Fatal(err)
	}
	if got.Model != "qwen2.5-coder:1.5b" || got.Text != "<old>x</old>" ||
		got.PromptTokens != 10 || got.GeneratedTokens != 3 || got.DoneReason != "stop" {
		t.Fatalf("unexpected response: %+v", got)
	}
}

func TestGenerateRejectsPromptTokenCountMismatch(t *testing.T) {
	for _, serverCount := range []int{9, 11} {
		t.Run(strconv.Itoa(serverCount), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(generateResponse{
					Model: "model:latest", Response: "candidate", Done: true,
					DoneReason: "stop", PromptEvalCount: serverCount, EvalCount: 3,
				})
			}))
			defer server.Close()
			client, err := NewClient(server.URL, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if _, err := client.Generate(context.Background(), "model:latest", validPrompt()); err == nil {
				t.Fatalf("expected server token count %d to mismatch the preflight estimate", serverCount)
			}
		})
	}
}

func TestGenerateRejectsInvalidModelAndBudget(t *testing.T) {
	client, err := NewClient("http://127.0.0.1:11434", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Generate(context.Background(), "model;touch-file", validPrompt()); err == nil {
		t.Fatal("expected invalid model tag to be rejected")
	}
	prompt := validPrompt()
	prompt.Estimator = ""
	if _, err := client.Generate(context.Background(), "model:latest", prompt); err == nil {
		t.Fatal("expected missing estimator evidence to be rejected")
	}
	prompt = validPrompt()
	prompt.EstimatedInputTokens = prompt.MaxInputTokens + 1
	if _, err := client.Generate(context.Background(), "model:latest", prompt); err == nil {
		t.Fatal("expected over-budget prompt to be rejected")
	}
}

func TestGenerateRejectsUnexpectedResponseModel(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Model: "unexpected-model:latest", Response: "candidate", Done: true,
			DoneReason: "stop", PromptEvalCount: 10, EvalCount: 3,
		})
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Generate(context.Background(), "qwen2.5-coder:1.5b", validPrompt()); err == nil {
		t.Fatal("expected response from an unexpected model to be rejected")
	}
}

func TestGenerateRejectsIncompleteAndOverBudgetResponses(t *testing.T) {
	cases := []struct {
		name     string
		response generateResponse
	}{
		{"not done", generateResponse{Response: "candidate", Done: false, PromptEvalCount: 10, EvalCount: 3}},
		{"length stop", generateResponse{Response: "partial", Done: true, DoneReason: "length", PromptEvalCount: 10, EvalCount: 3}},
		{"prompt over budget", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 417, EvalCount: 3}},
		{"output over limit", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 10, EvalCount: 65}},
		{"context overrun", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 400, EvalCount: 100}},
		{"invalid usage", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 0, EvalCount: 1}},
		{"empty output", generateResponse{Response: " ", Done: true, PromptEvalCount: 10, EvalCount: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				response := tc.response
				if response.Model == "" {
					response.Model = "model:latest"
				}
				_ = json.NewEncoder(w).Encode(response)
			}))
			defer server.Close()
			client, err := NewClient(server.URL, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			prompt := validPrompt()
			if _, err := client.Generate(context.Background(), "model:latest", prompt); err == nil {
				t.Fatal("expected invalid Ollama response to be rejected")
			}
		})
	}
}

func TestGenerateRejectsRedirectAndDoesNotFollowIt(t *testing.T) {
	var redirected atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		redirected.Store(true)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Generate(context.Background(), "model:latest", validPrompt()); err == nil {
		t.Fatal("expected redirect response to be rejected")
	}
	if redirected.Load() {
		t.Fatal("client followed a redirect to another endpoint")
	}
}

func TestGenerateRejectsOversizedResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBytes+1)))
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Generate(context.Background(), "model:latest", validPrompt()); err == nil {
		t.Fatal("expected oversized response to be rejected")
	}
}

func TestGenerateDoesNotExposeErrorResponseBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "sensitive server detail", http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.Generate(context.Background(), "model:latest", validPrompt())
	if err == nil || strings.Contains(err.Error(), "sensitive server detail") {
		t.Fatalf("expected status-only error, got %v", err)
	}
}

func TestGenerateHonorsContextCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := client.Generate(ctx, "model:latest", validPrompt()); err == nil {
		t.Fatal("expected cancelled context to abort request")
	}
}
