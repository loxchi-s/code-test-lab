package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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

// Response contains model output and server-reported token usage.
type Response struct {
	Model           string
	Text            string
	PromptTokens    int
	GeneratedTokens int
	DoneReason      string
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

// Generate sends an already-rendered prompt without Ollama template expansion.
// Callers must not pass an unrendered user message or rely on Ollama to add a
// chat template. Model identity and template provenance must be validated by
// the caller before invoking this low-level transport operation.
func (c *Client) Generate(ctx context.Context, model string, prompt promptbudget.Result) (Response, error) {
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

	payload := generateRequest{
		Model:  model,
		Prompt: prompt.Prompt,
		Raw:    true,
		Stream: false,
		Options: generateOptions{
			NumCtx:      prompt.NumCtx,
			NumPredict:  prompt.NumPredict,
			Temperature: 0,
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
	if envelope.Model != model {
		return Response{}, fmt.Errorf("Ollama response model does not match the requested model")
	}
	if !envelope.Done || envelope.DoneReason == "length" {
		return Response{}, fmt.Errorf("Ollama response is incomplete")
	}
	if strings.TrimSpace(envelope.Response) == "" {
		return Response{}, fmt.Errorf("Ollama returned an empty response")
	}
	if envelope.PromptEvalCount < 1 || envelope.EvalCount < 1 {
		return Response{}, fmt.Errorf("Ollama response has invalid token usage")
	}
	if envelope.PromptEvalCount != prompt.EstimatedInputTokens {
		return Response{}, fmt.Errorf(
			"Ollama prompt token count (%d) does not match preflight estimate (%d)",
			envelope.PromptEvalCount, prompt.EstimatedInputTokens,
		)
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
	return Response{
		Model:           envelope.Model,
		Text:            envelope.Response,
		PromptTokens:    envelope.PromptEvalCount,
		GeneratedTokens: envelope.EvalCount,
		DoneReason:      envelope.DoneReason,
	}, nil
}

func validateBudget(prompt promptbudget.Result) error {
	if prompt.Prompt == "" || len(prompt.Prompt) > maxPromptBytes || !utf8.ValidString(prompt.Prompt) {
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

type generateRequest struct {
	Model   string          `json:"model"`
	Prompt  string          `json:"prompt"`
	Raw     bool            `json:"raw"`
	Stream  bool            `json:"stream"`
	Options generateOptions `json:"options"`
}

type generateOptions struct {
	NumCtx      int     `json:"num_ctx"`
	NumPredict  int     `json:"num_predict"`
	Temperature float64 `json:"temperature"`
}

type generateResponse struct {
	Model           string `json:"model"`
	Response        string `json:"response"`
	Done            bool   `json:"done"`
	DoneReason      string `json:"done_reason"`
	PromptEvalCount int    `json:"prompt_eval_count"`
	EvalCount       int    `json:"eval_count"`
}
