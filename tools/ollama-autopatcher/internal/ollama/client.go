package ollama

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/promptbudget"
)

const (
	defaultPort       = "11434"
	maxRequestBytes   = 12 << 20
	maxResponseBytes  = 1 << 20
	maxPromptBytes    = 2 << 20
	maxContextSize    = 1 << 20
	maxRequestTimeout = 30 * time.Minute
)

var modelPattern = regexp.MustCompile("^[A-Za-z0-9._:-]{1,100}$")

// Client sends bounded, non-streaming requests to a loopback-only Ollama API.
type Client struct {
	endpoint string
	http     *http.Client
}

// GenerateConfig contains explicit sampling and runtime parameters.
type GenerateConfig struct {
	Temperature     float64
	TopP            float64
	TopK            int
	RepeatPenalty   float64
	RepeatLastN     int
	omitRepeatLastN bool
	omitTopP        bool
	omitTopK        bool
	NumThread       int
	Stop            []string
	Format          string
}

// Response contains model output, server-reported token usage, and phase timings.
type Response struct {
	Model              string
	Text               string
	PromptTokens       int
	GeneratedTokens    int
	DoneReason         string
	TotalDuration      int64
	LoadDuration       int64
	PromptEvalDuration int64
	EvalDuration       int64
}

// NewClient requires an HTTP endpoint whose host is a loopback IP literal.
// DNS names, proxies, redirects, and external destinations are not permitted.
func NewClient(endpoint string, timeout time.Duration) (*Client, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("parse Ollama endpoint: %w", err)
	}
	if parsed.Scheme != "http" || parsed.User != nil || parsed.RawQuery != "" ||
		parsed.Fragment != "" || parsed.Opaque != "" || parsed.ForceQuery || strings.HasSuffix(parsed.Host, ":") ||
		(parsed.Path != "" && parsed.Path != "/") {
		return nil, fmt.Errorf("Ollama endpoint must be a plain loopback HTTP URL")
	}
	host := parsed.Hostname()
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, fmt.Errorf("Ollama endpoint must use a loopback IP literal")
	}
	port := parsed.Port()
	if port == "" {
		port = defaultPort
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return nil, fmt.Errorf("Ollama endpoint has an invalid port")
	}
	if timeout <= 0 || timeout > maxRequestTimeout {
		return nil, fmt.Errorf("request timeout must be between 1ns and %s", maxRequestTimeout)
	}

	address := net.JoinHostPort(host, port)
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                  nil,
		ForceAttemptHTTP2:      false,
		MaxIdleConns:           2,
		MaxIdleConnsPerHost:    1,
		IdleConnTimeout:        30 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
		DialContext: func(ctx context.Context, network, target string) (net.Conn, error) {
			targetHost, targetPort, splitErr := net.SplitHostPort(target)
			targetIP := net.ParseIP(targetHost)
			if splitErr != nil || targetPort != port || targetIP == nil ||
				!targetIP.IsLoopback() || !targetIP.Equal(ip) {
				return nil, fmt.Errorf("blocked non-loopback Ollama dial target")
			}
			return dialer.DialContext(ctx, network, address)
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	return &Client{endpoint: "http://" + address, http: client}, nil
}

// Close releases idle connections owned by this client.
func (c *Client) Close() {
	if c == nil || c.http == nil {
		return
	}
	c.http.CloseIdleConnections()
}

// ModelDigest reads the manifest digest for an exact model tag from Ollama's local API.
func (c *Client) ModelDigest(ctx context.Context, model string) (string, error) {
	if c == nil || c.http == nil {
		return "", fmt.Errorf("Ollama client is not initialized")
	}
	if ctx == nil {
		return "", fmt.Errorf("request context must not be nil")
	}
	if !modelPattern.MatchString(model) {
		return "", fmt.Errorf("invalid Ollama model tag")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"/api/tags", nil)
	if err != nil {
		return "", fmt.Errorf("create Ollama model-tags request: %w", err)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return "", fmt.Errorf("Ollama model-tags request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Ollama model-tags API returned HTTP status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return "", fmt.Errorf("read Ollama model-tags response: %w", err)
	}
	if len(body) > maxResponseBytes {
		return "", fmt.Errorf("Ollama model-tags response exceeds %d bytes", maxResponseBytes)
	}
	var tags struct {
		Models []struct {
			Name   string `json:"name"`
			Digest string `json:"digest"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &tags); err != nil {
		return "", fmt.Errorf("decode Ollama model-tags response: %w", err)
	}
	var digest string
	matches := 0
	for _, entry := range tags.Models {
		if entry.Name == model {
			matches++
			digest = entry.Digest
		}
	}
	if matches != 1 {
		return "", fmt.Errorf("Ollama model tag %q must resolve to exactly one local manifest", model)
	}
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != 32 {
		return "", fmt.Errorf("Ollama returned an invalid SHA-256 manifest digest for model %q", model)
	}
	return strings.ToLower(digest), nil
}

// Generate preserves the core's deterministic zero-temperature behavior.
func (c *Client) Generate(ctx context.Context, model string, prompt promptbudget.Result) (Response, error) {
	return c.GenerateWithConfig(ctx, model, prompt, GenerateConfig{Temperature: 0, RepeatPenalty: 1.1, omitRepeatLastN: true, omitTopP: true, omitTopK: true})
}

// GenerateWithConfig sends exactly one inference request. It never retries.
func (c *Client) GenerateWithConfig(ctx context.Context, model string, prompt promptbudget.Result, config GenerateConfig) (Response, error) {
	if c == nil || c.http == nil {
		return Response{}, fmt.Errorf("Ollama client is not initialized")
	}
	if ctx == nil {
		return Response{}, fmt.Errorf("request context must not be nil")
	}
	if !modelPattern.MatchString(model) {
		return Response{}, fmt.Errorf("invalid Ollama model tag")
	}
	if err := validateBudget(prompt); err != nil {
		return Response{}, err
	}
	if err := validateGenerateConfig(config); err != nil {
		return Response{}, err
	}

	payload := generateRequest{
		Model:  model,
		Prompt: prompt.Prompt,
		System: prompt.System,
		Format: config.Format,
		Stream: false,
		Options: generateOptions{
			NumCtx:        prompt.NumCtx,
			NumPredict:    prompt.NumPredict,
			Temperature:   config.Temperature,
			TopP:          optionalFloat(config.TopP, !config.omitTopP),
			TopK:          optionalInt(config.TopK, !config.omitTopK),
			RepeatPenalty: config.RepeatPenalty,
			RepeatLastN:   optionalInt(config.RepeatLastN, !config.omitRepeatLastN),
			NumThread:     config.NumThread,
			Stop:          config.Stop,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Response{}, fmt.Errorf("encode Ollama request: %w", err)
	}
	if len(body) > maxRequestBytes {
		return Response{}, fmt.Errorf("Ollama request exceeds %d bytes", maxRequestBytes)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/api/generate", bytes.NewReader(body))
	if err != nil {
		return Response{}, fmt.Errorf("create Ollama request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")

	httpResponse, err := c.http.Do(request)
	if err != nil {
		return Response{}, fmt.Errorf("Ollama request failed: %w", err)
	}
	defer httpResponse.Body.Close()
	if httpResponse.StatusCode != http.StatusOK {
		return Response{}, fmt.Errorf("Ollama returned HTTP status %d", httpResponse.StatusCode)
	}
	responseBody, err := io.ReadAll(io.LimitReader(httpResponse.Body, maxResponseBytes+1))
	if err != nil {
		return Response{}, fmt.Errorf("read Ollama response: %w", err)
	}
	if len(responseBody) > maxResponseBytes {
		return Response{}, fmt.Errorf("Ollama response exceeds %d bytes", maxResponseBytes)
	}

	var envelope generateResponse
	if err := json.Unmarshal(responseBody, &envelope); err != nil {
		return Response{}, fmt.Errorf("decode Ollama response: %w", err)
	}
	response := responseFromEnvelope(envelope, model)
	if envelope.PromptEvalCount < 1 || envelope.EvalCount < 1 {
		return Response{}, fmt.Errorf("Ollama response has invalid token usage")
	}
	if envelope.PromptEvalCount > prompt.EstimatedInputTokens {
		return Response{}, fmt.Errorf("Ollama prompt usage exceeded the preflight token estimate")
	}
	if envelope.PromptEvalCount > prompt.MaxInputTokens {
		return Response{}, fmt.Errorf("Ollama prompt usage exceeded the preflight input budget")
	}
	if envelope.EvalCount > prompt.NumPredict {
		return Response{}, fmt.Errorf("Ollama generation exceeded num_predict")
	}
	remaining := prompt.NumCtx - prompt.SafetyReserve - envelope.PromptEvalCount
	if remaining < 0 || envelope.EvalCount > remaining {
		return Response{}, fmt.Errorf("Ollama token usage exceeded the configured context")
	}
	if !envelope.Done || envelope.DoneReason == "length" {
		return response, fmt.Errorf("Ollama response is incomplete")
	}
	if strings.TrimSpace(envelope.Response) == "" {
		return Response{}, fmt.Errorf("Ollama returned an empty response")
	}
	return response, nil
}

func validateGenerateConfig(config GenerateConfig) error {
	if config.Format != "" && config.Format != "json" {
		return fmt.Errorf("response format must be empty or json")
	}
	if len(config.Stop) > 8 {
		return fmt.Errorf("at most 8 stop sequences are allowed")
	}
	seenStops := make(map[string]struct{}, len(config.Stop))
	for _, stop := range config.Stop {
		if strings.TrimSpace(stop) == "" || len(stop) > 128 {
			return fmt.Errorf("stop sequences must contain 1 to 128 non-whitespace bytes")
		}
		if _, exists := seenStops[stop]; exists {
			return fmt.Errorf("duplicate stop sequence %q", stop)
		}
		seenStops[stop] = struct{}{}
	}
	if math.IsNaN(config.Temperature) || math.IsInf(config.Temperature, 0) ||
		math.IsNaN(config.TopP) || math.IsInf(config.TopP, 0) ||
		math.IsNaN(config.RepeatPenalty) || math.IsInf(config.RepeatPenalty, 0) ||
		config.Temperature < 0 || config.Temperature > 2 ||
		config.TopP < 0 || config.TopP > 1 ||
		config.TopK < 0 || config.TopK > 1000 ||
		config.RepeatPenalty < 0.1 || config.RepeatPenalty > 2 ||
		config.RepeatLastN < 0 || config.RepeatLastN > 1<<20 ||
		config.NumThread < 0 || config.NumThread > 1024 {
		return fmt.Errorf("generation options are outside supported bounds")
	}
	return nil
}

func validateBudget(prompt promptbudget.Result) error {
	if prompt.Prompt == "" || len(prompt.Prompt) > maxPromptBytes || !utf8.ValidString(prompt.Prompt) ||
		len(prompt.System) > promptbudget.MaxSystemBytes || !utf8.ValidString(prompt.System) {
		return fmt.Errorf("prompt is empty, oversized, or invalid UTF-8")
	}
	if !prompt.Verified() || prompt.Estimator == "" || prompt.EstimatedInputTokens < 1 ||
		prompt.NumCtx < 1 || prompt.NumCtx > maxContextSize ||
		prompt.NumPredict < 1 || prompt.NumPredict >= prompt.NumCtx ||
		prompt.SafetyReserve < 0 || prompt.SafetyReserve >= prompt.NumCtx-prompt.NumPredict {
		return fmt.Errorf("prompt budget metadata is invalid")
	}
	maxByRatio := prompt.NumCtx * 90 / 100
	maxByCapacity := prompt.NumCtx - prompt.NumPredict - prompt.SafetyReserve
	if maxByCapacity < maxByRatio {
		maxByRatio = maxByCapacity
	}
	if prompt.MaxInputTokens < 1 || prompt.MaxInputTokens > maxByRatio ||
		prompt.EstimatedInputTokens > prompt.MaxInputTokens {
		return fmt.Errorf("prompt budget metadata exceeds configured limits")
	}
	return nil
}

func optionalFloat(value float64, include bool) *float64 {
	if !include {
		return nil
	}
	return &value
}

func optionalInt(value int, include bool) *int {
	if !include {
		return nil
	}
	return &value
}

func responseFromEnvelope(envelope generateResponse, fallbackModel string) Response {
	model := envelope.Model
	if model == "" {
		model = fallbackModel
	}
	return Response{
		Model: model, Text: envelope.Response,
		PromptTokens: envelope.PromptEvalCount, GeneratedTokens: envelope.EvalCount,
		DoneReason: envelope.DoneReason, TotalDuration: envelope.TotalDuration,
		LoadDuration: envelope.LoadDuration, PromptEvalDuration: envelope.PromptEvalDuration,
		EvalDuration: envelope.EvalDuration,
	}
}

type generateRequest struct {
	Model   string          `json:"model"`
	Prompt  string          `json:"prompt"`
	System  string          `json:"system,omitempty"`
	Format  string          `json:"format,omitempty"`
	Stream  bool            `json:"stream"`
	Options generateOptions `json:"options"`
}

type generateOptions struct {
	NumCtx        int      `json:"num_ctx"`
	NumPredict    int      `json:"num_predict"`
	Temperature   float64  `json:"temperature"`
	TopP          *float64 `json:"top_p,omitempty"`
	TopK          *int     `json:"top_k,omitempty"`
	RepeatPenalty float64  `json:"repeat_penalty,omitempty"`
	RepeatLastN   *int     `json:"repeat_last_n,omitempty"`
	NumThread     int      `json:"num_thread,omitempty"`
	Stop          []string `json:"stop,omitempty"`
}

type generateResponse struct {
	Model              string `json:"model"`
	Response           string `json:"response"`
	Done               bool   `json:"done"`
	DoneReason         string `json:"done_reason"`
	PromptEvalCount    int    `json:"prompt_eval_count"`
	EvalCount          int    `json:"eval_count"`
	TotalDuration      int64  `json:"total_duration"`
	LoadDuration       int64  `json:"load_duration"`
	PromptEvalDuration int64  `json:"prompt_eval_duration"`
	EvalDuration       int64  `json:"eval_duration"`
}
