package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/ollama"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/outputcontract"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/tokenizer"
)

const defaultSystemPrompt = "Return valid JSON only. Output exactly one object with one property named code. The code string must contain exactly one raw Go function named Add with signature func Add(a, b int) int and body return a + b. Do not put Markdown fences or any other text inside the code string."

type report struct {
	Status                string   `json:"status"`
	Error                 string   `json:"error,omitempty"`
	Model                 string   `json:"model"`
	ModelDigest           string   `json:"model_digest,omitempty"`
	ModelDigestVerified   bool     `json:"model_digest_verified"`
	Estimator             string   `json:"estimator"`
	EstimatedInputTokens  int      `json:"estimated_input_tokens"`
	TokenizerPromptTokens int      `json:"tokenizer_prompt_tokens"`
	TemplateReserveTokens int      `json:"template_reserve_tokens"`
	ActualPromptTokens    int      `json:"actual_prompt_tokens"`
	MaxInputTokens        int      `json:"max_input_tokens"`
	GeneratedTokens       int      `json:"generated_tokens"`
	NumCtx                int      `json:"num_ctx"`
	NumPredict            int      `json:"num_predict"`
	Attempts              int      `json:"attempts"`
	RetryCount            int      `json:"retry_count"`
	StopSequences         []string `json:"stop_sequences"`
	WallDurationMS        int64    `json:"wall_duration_ms"`
	TotalDurationMS       float64  `json:"total_duration_ms"`
	LoadDurationMS        float64  `json:"load_duration_ms"`
	PromptEvalDurationMS  float64  `json:"prompt_eval_duration_ms"`
	EvalDurationMS        float64  `json:"eval_duration_ms"`
	PromptTokensPerSecond float64  `json:"prompt_tokens_per_second"`
	OutputTokensPerSecond float64  `json:"output_tokens_per_second"`
	DoneReason            string   `json:"done_reason"`
	Output                string   `json:"output"`
	RawOutput             string   `json:"raw_output,omitempty"`
	OutputContractValid   bool     `json:"output_contract_valid"`
	OutputContractError   string   `json:"output_contract_error,omitempty"`
}

type tokenizerReport struct {
	Mode                 string `json:"mode"`
	Model                string `json:"model"`
	Estimator            string `json:"estimator"`
	EstimatedInputTokens int    `json:"estimated_input_tokens"`
	TemplateReserve      int    `json:"template_reserve"`
}

func main() {
	var (
		model           = flag.String("model", "qwen2.5-coder:1.5b", "Ollama model tag")
		modelDigest     = flag.String("model-digest", os.Getenv("OLLAMA_MODEL_DIGEST"), "expected SHA-256 Ollama model manifest digest; checked against /api/tags")
		endpoint        = flag.String("endpoint", "http://127.0.0.1:11434", "loopback Ollama endpoint")
		tokenizerJSON   = flag.String("tokenizer-json", "tokenizer.json", "local Hugging Face tokenizer.json")
		tokenizerOnly   = flag.Bool("tokenizer-only", false, "validate tokenizer and budget without calling Ollama")
		numCtx          = flag.Int("num-ctx", 16384, "model context size")
		numPredict      = flag.Int("num-predict", 768, "maximum generated tokens")
		safetyReserve   = flag.Int("safety-reserve", 256, "reserved context tokens")
		templateReserve = flag.Int("template-reserve", 1024, "conservative hidden template-token reserve")
		timeout         = flag.Duration("timeout", 10*time.Minute, "single inference timeout")
		temperature     = flag.Float64("temperature", 0.1, "sampling temperature")
		topP            = flag.Float64("top-p", 0.3, "top-p sampling")
		topK            = flag.Int("top-k", 15, "top-k sampling")
		repeatPenalty   = flag.Float64("repeat-penalty", 1.1, "repeat penalty")
		repeatLastN     = flag.Int("repeat-last-n", 64, "repeat penalty lookback")
		numThread       = flag.Int("num-thread", 4, "CPU threads")
		stopSequence    = flag.String("stop", "<|im_end|>", "model stop sequence")
		systemPrompt    = flag.String("system", defaultSystemPrompt, "Ollama system instruction")
		responseFormat  = flag.String("format", "", "Ollama response format (json or empty)")
		requireFunction = flag.String("require-function", "", "require output to contain only a valid function with this name")
	)
	flag.Parse()

	if *modelDigest != "" && !validModelDigest(*modelDigest) {
		fail("model digest must be a 64-character hexadecimal SHA-256 value")
	}
	if *timeout <= 0 || *timeout > 30*time.Minute {
		fail("timeout must be between 1ns and 30m")
	}
	prompt, err := io.ReadAll(io.LimitReader(os.Stdin, (2<<20)+1))
	if err != nil {
		fail("read prompt: %v", err)
	}
	if len(prompt) > 2<<20 {
		fail("prompt exceeds 2 MiB")
	}

	estimator, err := tokenizer.LoadQwen25Tokenizer(*model, *tokenizerJSON, *templateReserve)
	if err != nil {
		fail("initialize model tokenizer: %v", err)
	}
	budget, err := promptbudget.Build(string(prompt), promptbudget.Config{
		System:        *systemPrompt,
		NumCtx:        *numCtx,
		NumPredict:    *numPredict,
		SafetyReserve: *safetyReserve,
	}, estimator)
	if err != nil {
		fail("prompt preflight rejected: %v", err)
	}
	if *tokenizerOnly {
		check := tokenizerReport{
			Mode:                 "tokenizer_check",
			Model:                *model,
			Estimator:            budget.Estimator,
			EstimatedInputTokens: budget.EstimatedInputTokens,
			TemplateReserve:      *templateReserve,
		}
		if err := json.NewEncoder(os.Stdout).Encode(check); err != nil {
			fail("encode tokenizer report: %v", err)
		}
		return
	}

	client, err := ollama.NewClient(*endpoint, *timeout)
	if err != nil {
		fail("initialize Ollama client: %v", err)
	}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	actualModelDigest, err := client.ModelDigest(ctx, *model)
	if err != nil {
		fail("verify Ollama model digest: %v", err)
	}
	modelDigestVerified, err := verifyModelDigest(*modelDigest, actualModelDigest)
	if err != nil {
		fail("verify expected Ollama model digest: %v", err)
	}
	config := ollama.GenerateConfig{
		Temperature:   *temperature,
		TopP:          *topP,
		TopK:          *topK,
		RepeatPenalty: *repeatPenalty,
		RepeatLastN:   *repeatLastN,
		NumThread:     *numThread,
		Stop:          []string{*stopSequence},
		Format:        *responseFormat,
	}
	started := time.Now()
	result, attempts, retryCount, err := generateWithTransientRetry(ctx, func() (ollama.Response, error) {
		return client.GenerateWithConfig(ctx, *model, budget, config)
	})
	wallDuration := time.Since(started)
	out := report{
		Status:                "complete",
		Model:                 result.Model,
		ModelDigest:           actualModelDigest,
		ModelDigestVerified:   modelDigestVerified,
		Estimator:             budget.Estimator,
		EstimatedInputTokens:  budget.EstimatedInputTokens,
		TokenizerPromptTokens: budget.EstimatedInputTokens - *templateReserve,
		TemplateReserveTokens: *templateReserve,
		ActualPromptTokens:    result.PromptTokens,
		MaxInputTokens:        budget.MaxInputTokens,
		GeneratedTokens:       result.GeneratedTokens,
		NumCtx:                budget.NumCtx,
		NumPredict:            budget.NumPredict,
		Attempts:              attempts,
		RetryCount:            retryCount,
		StopSequences:         config.Stop,
		WallDurationMS:        wallDuration.Milliseconds(),
		TotalDurationMS:       nsToMS(result.TotalDuration),
		LoadDurationMS:        nsToMS(result.LoadDuration),
		PromptEvalDurationMS:  nsToMS(result.PromptEvalDuration),
		EvalDurationMS:        nsToMS(result.EvalDuration),
		PromptTokensPerSecond: rate(result.PromptTokens, result.PromptEvalDuration),
		OutputTokensPerSecond: rate(result.GeneratedTokens, result.EvalDuration),
		DoneReason:            result.DoneReason,
	}
	if err != nil {
		if result.PromptTokens > 0 || result.TotalDuration > 0 || result.DoneReason != "" {
			incomplete := out
			incomplete.Status = "incomplete"
			incomplete.Error = err.Error()
			if encodeErr := json.NewEncoder(os.Stdout).Encode(incomplete); encodeErr != nil {
				fail("encode incomplete inference report: %v", encodeErr)
			}
		}
		fail("inference failed after %d attempt(s): %v", attempts, err)
	}
	out.Output = result.Text
	if *requireFunction != "" {
		out.RawOutput = result.Text
		candidate, parseErr := outputcontract.ParseCodeJSON(result.Text)
		if parseErr != nil {
			out.OutputContractError = parseErr.Error()
		} else if contractErr := outputcontract.ValidateFunction(candidate, *requireFunction); contractErr != nil {
			out.OutputContractError = contractErr.Error()
		} else {
			out.Output = candidate
			out.OutputContractValid = true
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		fail("encode report: %v", err)
	}
	if *requireFunction != "" && !out.OutputContractValid {
		os.Exit(1)
	}
}

const maxInferenceRetries = 1

func generateWithTransientRetry(ctx context.Context, generate func() (ollama.Response, error)) (ollama.Response, int, int, error) {
	var response ollama.Response
	for attempt := 1; attempt <= maxInferenceRetries+1; attempt++ {
		response, err := generate()
		if err == nil {
			return response, attempt, attempt - 1, nil
		}
		if attempt > maxInferenceRetries || !isTransientInferenceError(err) || ctx.Err() != nil {
			return response, attempt, attempt - 1, err
		}
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return response, attempt, attempt - 1, ctx.Err()
		case <-timer.C:
		}
	}
	return response, maxInferenceRetries + 1, maxInferenceRetries, fmt.Errorf("inference retry loop exhausted")
}

func isTransientInferenceError(err error) bool {
	if err == nil {
		return false
	}
	var networkError net.Error
	return errors.As(err, &networkError)
}

func verifyModelDigest(expected, actual string) (bool, error) {
	if !validModelDigest(actual) {
		return false, fmt.Errorf("Ollama returned an invalid SHA-256 manifest digest")
	}
	if expected == "" {
		return false, nil
	}
	if !validModelDigest(expected) || !strings.EqualFold(expected, actual) {
		return false, fmt.Errorf("actual manifest digest does not match the expected SHA-256 value")
	}
	return true, nil
}

func validModelDigest(value string) bool {
	if len(value) != hex.EncodedLen(32) {
		return false
	}
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 32
}

func nsToMS(value int64) float64 { return float64(value) / float64(time.Millisecond) }

func rate(tokens int, durationNS int64) float64 {
	if durationNS <= 0 {
		return 0
	}
	return float64(tokens) / (float64(durationNS) / float64(time.Second))
}

func fail(format string, args ...any) {
	_, _ = fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
