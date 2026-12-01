package ollama

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

func validPrompt() promptbudget.Result {
	return validPromptWithSystem("")
}

func validPromptWithSystem(system string) promptbudget.Result {
	result, err := promptbudget.Build("strict prompt", promptbudget.Config{
		System: system,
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
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, time.Second)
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
	if requests.Load() != 0 {
		t.Fatal("unverified budget reached the Ollama server")
	}
}

func TestNewClientRejectsInvalidTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{0, -time.Second, maxRequestTimeout + time.Second} {
		if _, err := NewClient("http://127.0.0.1:11434", timeout); err == nil {
			t.Fatalf("expected timeout %s to be rejected", timeout)
		}
	}
}

func TestGenerateSendsBoundedNonStreamingRequest(t *testing.T) {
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
		if request.Model != "qwen2.5-coder:1.5b" || request.Prompt != "strict prompt" || request.Stream {
			t.Errorf("unexpected request fields: %+v", request)
		}
		if request.Options.NumCtx != 512 || request.Options.NumPredict != 64 || request.Options.Temperature != 0 {
			t.Errorf("unexpected generation options: %+v", request.Options)
		}
		if request.Options.TopP != nil || request.Options.TopK != nil {
			t.Errorf("legacy Generate should preserve omitted top_p/top_k defaults")
		}
		if request.Options.RepeatLastN != nil {
			t.Errorf("legacy Generate should preserve omitted repeat_last_n default, got %d", *request.Options.RepeatLastN)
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

func TestGenerateRejectsInvalidModelAndBudget(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, time.Second)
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
	if requests.Load() != 0 {
		t.Fatal("invalid model or budget reached the Ollama server")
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
		{"prompt exceeds estimate", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 11, EvalCount: 3}},
		{"output over limit", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 10, EvalCount: 65}},
		{"context overrun", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 400, EvalCount: 100}},
		{"invalid usage", generateResponse{Response: "candidate", Done: true, PromptEvalCount: 0, EvalCount: 1}},
		{"empty output", generateResponse{Response: " ", Done: true, PromptEvalCount: 10, EvalCount: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(tc.response)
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

func TestGenerateReturnsTelemetryForLengthTruncation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Model: "model:latest", Response: "partial candidate", Done: true, DoneReason: "length",
			PromptEvalCount: 10, EvalCount: 3, TotalDuration: 900, LoadDuration: 100,
			PromptEvalDuration: 300, EvalDuration: 500,
		})
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	got, err := client.Generate(context.Background(), "model:latest", validPrompt())
	if err == nil {
		t.Fatal("expected incomplete inference error")
	}
	if got.Model != "model:latest" || got.PromptTokens != 10 || got.GeneratedTokens != 3 ||
		got.DoneReason != "length" || got.TotalDuration != 900 || got.LoadDuration != 100 ||
		got.PromptEvalDuration != 300 || got.EvalDuration != 500 {
		t.Fatalf("incomplete inference telemetry was lost: %+v", got)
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
		_ = json.NewEncoder(w).Encode(generateResponse{Response: strings.Repeat("x", maxResponseBytes), Done: true, PromptEvalCount: 10, EvalCount: 1})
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

func TestGenerateSendsSystemPrompt(t *testing.T) {
	const system = "Return only raw Go source. Never use Markdown fences."
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request generateRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if request.Format != "json" {
			t.Errorf("format = %q, want json", request.Format)
		}
		if request.System != system {
			t.Errorf("system prompt = %q, want %q", request.System, system)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Model: "model:latest", Response: "func Add(a, b int) int { return a + b }",
			Done: true, DoneReason: "stop", PromptEvalCount: 10, EvalCount: 12,
		})
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.GenerateWithConfig(context.Background(), "model:latest", validPromptWithSystem(system), GenerateConfig{
		Temperature: 0.1, RepeatPenalty: 1.1, Format: "json",
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGenerateRejectsMutatedSystemPromptBeforeRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	prompt := validPromptWithSystem("small system prompt")
	prompt.System = strings.Repeat("x", promptbudget.MaxSystemBytes+1)
	_, err = client.GenerateWithConfig(context.Background(), "model:latest", prompt, GenerateConfig{
		Temperature: 0.1, RepeatPenalty: 1.1,
	})
	if err == nil {
		t.Fatal("expected mutated system prompt provenance to be rejected")
	}
	if requests.Load() != 0 {
		t.Fatal("invalid system prompt reached the Ollama server")
	}
}

func TestGenerateRejectsUnsupportedResponseFormatBeforeRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests.Add(1)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.GenerateWithConfig(context.Background(), "model:latest", validPrompt(), GenerateConfig{
		Temperature: 0.1, RepeatPenalty: 1.1, Format: "xml",
	})
	if err == nil {
		t.Fatal("expected unsupported response format to be rejected")
	}
	if requests.Load() != 0 {
		t.Fatal("unsupported response format reached the Ollama server")
	}
}

func TestGenerateWithConfigSendsExplicitZeroSamplingValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request generateRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if request.Options.TopP == nil || *request.Options.TopP != 0 {
			t.Errorf("explicit top_p zero was not preserved: %+v", request.Options.TopP)
		}
		if request.Options.TopK == nil || *request.Options.TopK != 0 {
			t.Errorf("explicit top_k zero was not preserved: %+v", request.Options.TopK)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(generateResponse{
			Model: "model:latest", Response: "ok", Done: true, DoneReason: "stop",
			PromptEvalCount: 10, EvalCount: 1,
		})
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.GenerateWithConfig(context.Background(), "model:latest", validPrompt(), GenerateConfig{
		Temperature: 0.1, TopP: 0, TopK: 0, RepeatPenalty: 1.1,
	})
	if err != nil {
		t.Fatal(err)
	}
}


func TestModelDigestReadsExactManifestFromOllama(t *testing.T) {
	const digest = "d7372fd828518a4d38b1eb196c673c31a85f2ed302b3d1e406c4c2d1b64a0668"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/tags" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"name":"other:latest","digest":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},{"name":"qwen2.5-coder:1.5b","digest":"` + digest + `"}]}`))
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	got, err := client.ModelDigest(context.Background(), "qwen2.5-coder:1.5b")
	if err != nil {
		t.Fatal(err)
	}
	if got != digest {
		t.Fatalf("ModelDigest() = %q, want %q", got, digest)
	}
}

func TestModelDigestFailsClosedForMissingDuplicateOrInvalidManifest(t *testing.T) {
	const valid = "d7372fd828518a4d38b1eb196c673c31a85f2ed302b3d1e406c4c2d1b64a0668"
	cases := []struct {
		name string
		body string
	}{
		{name: "missing", body: `{"models":[]}`},
		{name: "duplicate", body: `{"models":[{"name":"model:latest","digest":"` + valid + `"},{"name":"model:latest","digest":"` + valid + `"}]}`},
		{name: "invalid digest", body: `{"models":[{"name":"model:latest","digest":"not-a-sha256"}]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client, err := NewClient(server.URL, 5*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if _, err := client.ModelDigest(context.Background(), "model:latest"); err == nil {
				t.Fatal("expected manifest lookup to fail closed")
			}
		})
	}
}

func TestModelDigestRejectsOversizedResponseAndInvalidInputs(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", maxResponseBytes+1)))
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.ModelDigest(context.Background(), "model:latest"); err == nil {
		t.Fatal("expected oversized response to be rejected")
	}
	if _, err := client.ModelDigest(context.Background(), "invalid;tag"); err == nil {
		t.Fatal("expected invalid model tag to be rejected")
	}
	if _, err := client.ModelDigest(nil, "model:latest"); err == nil {
		t.Fatal("expected nil context to be rejected")
	}
}

func TestModelDigestRejectsNonSuccessStatusWithoutBodyLeak(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "sensitive model metadata", http.StatusInternalServerError)
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.ModelDigest(context.Background(), "model:latest")
	if err == nil || strings.Contains(err.Error(), "sensitive model metadata") {
		t.Fatalf("expected status-only error, got %v", err)
	}
}
