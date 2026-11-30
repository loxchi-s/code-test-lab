package ollama

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestInspectReturnsPinnedModelMetadata(t *testing.T) {
	const model = "qwen2.5-coder:1.5b"
	const digest = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const template = "{{ .Prompt }}{{ .Response }}"
	templateHash := sha256.Sum256([]byte(template))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/tags":
			_ = json.NewEncoder(w).Encode(localModelsResponse{Models: []struct {
				Name string `json:"name"`
				Model string `json:"model"`
				Digest string `json:"digest"`
			}{{Name: model, Model: model, Digest: digest}}})
		case r.Method == http.MethodPost && r.URL.Path == "/api/show":
			var request showModelRequest
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode show request: %v", err)
			}
			if request.Model != model {
				t.Errorf("requested model %q, want %q", request.Model, model)
			}
			_ = json.NewEncoder(w).Encode(showModelResponse{
				Template: template,
				ModelInfo: map[string]json.RawMessage{
					"general.architecture": json.RawMessage(`"qwen2"`),
					"qwen2.context_length": json.RawMessage("32768"),
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := NewClient(server.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	got, err := client.Inspect(context.Background(), model)
	if err != nil {
		t.Fatal(err)
	}
	if got.ModelTag != model || got.Digest != digest || got.Architecture != "qwen2" ||
		got.ContextLength != 32768 || got.Template != template ||
		got.TemplateSHA256 != hex.EncodeToString(templateHash[:]) {
		t.Fatalf("unexpected model info: %+v", got)
	}
}

func TestInspectRejectsMissingOrAmbiguousModel(t *testing.T) {
	for _, tc := range []struct {
		name string
		models []struct {
			Name string `json:"name"`
			Model string `json:"model"`
			Digest string `json:"digest"`
		}
	}{
		{name: "missing"},
		{name: "duplicate", models: []struct {
			Name string `json:"name"`
			Model string `json:"model"`
			Digest string `json:"digest"`
		}{
			{Name: "model:latest", Digest: strings.Repeat("a", 64)},
			{Name: "model:latest", Digest: strings.Repeat("b", 64)},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(localModelsResponse{Models: tc.models})
			}))
			defer server.Close()
			client, err := NewClient(server.URL, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if _, err := client.Inspect(context.Background(), "model:latest"); err == nil {
				t.Fatal("expected missing or ambiguous model to be rejected")
			}
		})
	}
}

func TestInspectRejectsInvalidModelMetadata(t *testing.T) {
	cases := []struct {
		name string
		show showModelResponse
	}{
		{"missing template", showModelResponse{ModelInfo: map[string]json.RawMessage{
			"general.architecture": json.RawMessage(`"qwen2"`),
			"qwen2.context_length": json.RawMessage("32768"),
		}}},
		{"missing architecture", showModelResponse{Template: "template"}},
		{"missing context", showModelResponse{Template: "template", ModelInfo: map[string]json.RawMessage{
			"general.architecture": json.RawMessage(`"qwen2"`),
		}}},
		{"invalid context", showModelResponse{Template: "template", ModelInfo: map[string]json.RawMessage{
			"general.architecture": json.RawMessage(`"qwen2"`),
			"qwen2.context_length": json.RawMessage("-1"),
		}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/tags" {
					_ = json.NewEncoder(w).Encode(localModelsResponse{Models: []struct {
						Name string `json:"name"`
						Model string `json:"model"`
						Digest string `json:"digest"`
					}{{Name: "model:latest", Digest: strings.Repeat("a", 64)}}})
					return
				}
				_ = json.NewEncoder(w).Encode(tc.show)
			}))
			defer server.Close()
			client, err := NewClient(server.URL, time.Second)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			if _, err := client.Inspect(context.Background(), "model:latest"); err == nil {
				t.Fatal("expected invalid metadata to be rejected")
			}
		})
	}
}
