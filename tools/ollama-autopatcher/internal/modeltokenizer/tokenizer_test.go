package modeltokenizer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"sync"
	"testing"
)

func fixture(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/qwen.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func validIdentity(data []byte) Identity {
	sum := sha256.Sum256(data)
	return Identity{
		ModelTag:          "qwen2.5-coder:1.5b",
		ModelDigest:       "sha256:" + strings.Repeat("a", 64),
		TemplateSHA256:    strings.Repeat("b", 64),
		TokenizerRevision: strings.Repeat("c", 40),
		TokenizerSHA256:   hex.EncodeToString(sum[:]),
	}
}

func TestLoadVerifiesAssetAndCountsRawTokens(t *testing.T) {
	data := fixture(t)
	identity := validIdentity(data)
	estimator, err := Load(bytes.NewReader(data), identity)
	if err != nil {
		t.Fatal(err)
	}
	got, err := estimator.EstimateTokens("abc")
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("EstimateTokens(abc) = %d, want 1", got)
	}
	name := estimator.Name()
	for _, expected := range []string{
		"revision=" + identity.TokenizerRevision,
		"asset_sha256=" + identity.TokenizerSHA256,
		"model_tag=" + identity.ModelTag,
		"model_digest=" + strings.Repeat("a", 64),
		"template_sha256=" + identity.TemplateSHA256,
	} {
		if !strings.Contains(name, expected) {
			t.Fatalf("tokenizer provenance %q omits %q", name, expected)
		}
	}
	if strings.Contains(name, "tokenizer="+identity.ModelTag) {
		t.Fatalf("tokenizer provenance mislabels model tag: %q", name)
	}
}

func TestLoadRejectsAssetDigestMismatch(t *testing.T) {
	data := fixture(t)
	identity := validIdentity(data)
	identity.TokenizerSHA256 = strings.Repeat("0", 64)
	if _, err := Load(bytes.NewReader(data), identity); err == nil {
		t.Fatal("expected tokenizer asset digest mismatch")
	}
}

func TestLoadRejectsInvalidIdentity(t *testing.T) {
	data := fixture(t)
	cases := []struct {
		name string
		edit func(*Identity)
	}{
		{"model tag", func(i *Identity) { i.ModelTag = "../model" }},
		{"model digest", func(i *Identity) { i.ModelDigest = "unknown" }},
		{"template digest", func(i *Identity) { i.TemplateSHA256 = "unknown" }},
		{"short revision", func(i *Identity) { i.TokenizerRevision = "e3b2348" }},
		{"asset digest", func(i *Identity) { i.TokenizerSHA256 = "unknown" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			identity := validIdentity(data)
			tc.edit(&identity)
			if _, err := Load(bytes.NewReader(data), identity); err == nil {
				t.Fatal("expected invalid identity to be rejected")
			}
		})
	}
}

func TestLoadRejectsOversizedAsset(t *testing.T) {
	data := bytes.Repeat([]byte("x"), MaxTokenizerAssetBytes+1)
	identity := validIdentity(data)
	if _, err := Load(bytes.NewReader(data), identity); err == nil {
		t.Fatal("expected oversized tokenizer asset to be rejected")
	}
}

func TestLoadRejectsUnsupportedTokenizerPipeline(t *testing.T) {
	data := []byte("{}")
	identity := validIdentity(data)
	if _, err := Load(bytes.NewReader(data), identity); err == nil {
		t.Fatal("expected unsupported tokenizer schema to be rejected")
	}
}

func TestEstimatorConcurrentUse(t *testing.T) {
	data := fixture(t)
	estimator, err := Load(bytes.NewReader(data), validIdentity(data))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				got, err := estimator.EstimateTokens("abc")
				if err != nil || got != 1 {
					t.Errorf("EstimateTokens = %d, %v; want 1, nil", got, err)
				}
			}
		}()
	}
	wg.Wait()
}

func TestValidateModelRequiresExactIdentity(t *testing.T) {
	data := fixture(t)
	identity := validIdentity(data)
	template := "system: {{ .System }}\nuser: {{ .Prompt }}"
	templateHash := sha256.Sum256([]byte(template))
	identity.TemplateSHA256 = hex.EncodeToString(templateHash[:])
	estimator, err := Load(bytes.NewReader(data), identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := estimator.ValidateModel(identity.ModelTag, "sha256:"+strings.ToUpper(strings.TrimPrefix(identity.ModelDigest, "sha256:")), template); err != nil {
		t.Fatalf("matching identity rejected: %v", err)
	}
	cases := []struct {
		name     string
		tag      string
		digest   string
		template string
	}{
		{"model tag", "other:latest", identity.ModelDigest, template},
		{"model digest", identity.ModelTag, strings.Repeat("d", 64), template},
		{"template", identity.ModelTag, identity.ModelDigest, template + " changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := estimator.ValidateModel(tc.tag, tc.digest, tc.template); err == nil {
				t.Fatal("expected mismatched model identity to be rejected")
			}
		})
	}
}

func TestLoadRejectsNilReaders(t *testing.T) {
	data := fixture(t)
	identity := validIdentity(data)
	if _, err := Load(nil, identity); err == nil {
		t.Fatal("expected nil reader to be rejected")
	}
	var reader *bytes.Reader
	if _, err := Load(reader, identity); err == nil {
		t.Fatal("expected typed nil reader to be rejected")
	}
}
