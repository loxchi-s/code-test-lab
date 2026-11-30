package ollama

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// ModelInfo is a read-only snapshot from Ollama's /api/tags and /api/show APIs.
type ModelInfo struct {
	ModelTag       string
	Digest         string
	Architecture   string
	ContextLength  int
	Template       string
	TemplateSHA256 string
}

type localModelTag struct {
	Name   string `json:"name"`
	Model  string `json:"model"`
	Digest string `json:"digest"`
}

type localModelsResponse struct {
	Models []localModelTag `json:"models"`
}

type showModelRequest struct {
	Model string `json:"model"`
}

type showModelResponse struct {
	Template  string                     `json:"template"`
	ModelInfo map[string]json.RawMessage `json:"model_info"`
}

var digestPattern = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

// Inspect reads the exact installed model digest and effective prompt template.
// It performs no pull, load, or generation operation.
func (c *Client) Inspect(ctx context.Context, model string) (ModelInfo, error) {
	if c == nil || c.http == nil {
		return ModelInfo{}, fmt.Errorf("Ollama client is not initialized")
	}
	if ctx == nil {
		return ModelInfo{}, fmt.Errorf("inspection context must not be nil")
	}
	if !modelPattern.MatchString(model) {
		return ModelInfo{}, fmt.Errorf("invalid Ollama model tag")
	}

	var listed localModelsResponse
	if err := c.requestJSON(ctx, http.MethodGet, "/api/tags", nil, &listed); err != nil {
		return ModelInfo{}, fmt.Errorf("list local Ollama models: %w", err)
	}
	var digest string
	matches := 0
	for _, item := range listed.Models {
		name := item.Name
		if name == "" {
			name = item.Model
		}
		if name != model {
			continue
		}
		matches++
		digest = strings.TrimPrefix(item.Digest, "sha256:")
	}
	if matches != 1 || !digestPattern.MatchString(digest) {
		return ModelInfo{}, fmt.Errorf("Ollama model tag is missing, ambiguous, or has an invalid digest")
	}

	body, err := json.Marshal(showModelRequest{Model: model})
	if err != nil {
		return ModelInfo{}, fmt.Errorf("encode Ollama model inspection request: %w", err)
	}
	var shown showModelResponse
	if err := c.requestJSON(ctx, http.MethodPost, "/api/show", body, &shown); err != nil {
		return ModelInfo{}, fmt.Errorf("show Ollama model: %w", err)
	}
	if strings.TrimSpace(shown.Template) == "" {
		return ModelInfo{}, fmt.Errorf("Ollama model has no effective prompt template")
	}
	var architecture string
	if raw := shown.ModelInfo["general.architecture"]; len(raw) == 0 ||
		json.Unmarshal(raw, &architecture) != nil || strings.TrimSpace(architecture) == "" {
		return ModelInfo{}, fmt.Errorf("Ollama model architecture is unavailable")
	}
	contextKey := architecture + ".context_length"
	var contextLength int
	if raw := shown.ModelInfo[contextKey]; len(raw) == 0 ||
		json.Unmarshal(raw, &contextLength) != nil || contextLength < 1 || contextLength > maxContextSize {
		return ModelInfo{}, fmt.Errorf("Ollama model context length is unavailable or invalid")
	}
	templateHash := sha256.Sum256([]byte(shown.Template))
	return ModelInfo{
		ModelTag:       model,
		Digest:         digest,
		Architecture:   architecture,
		ContextLength:  contextLength,
		Template:       shown.Template,
		TemplateSHA256: hex.EncodeToString(templateHash[:]),
	}, nil
}

func (c *Client) requestJSON(ctx context.Context, method, path string, body []byte, target any) error {
	var reader io.Reader
	if body != nil {
		if len(body) > maxRequestBytes {
			return fmt.Errorf("Ollama inspection request exceeds %d bytes", maxRequestBytes)
		}
		reader = bytes.NewReader(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, reader)
	if err != nil {
		return fmt.Errorf("create Ollama inspection request: %w", err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("Ollama inspection request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Ollama inspection returned HTTP status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return fmt.Errorf("read Ollama inspection response: %w", err)
	}
	if len(data) > maxResponseBytes {
		return fmt.Errorf("Ollama inspection response exceeds %d bytes", maxResponseBytes)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode Ollama inspection response: %w", err)
	}
	return nil
}
