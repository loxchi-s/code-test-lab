package modeltokenizer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"strings"

	"github.com/tmc/lib/hf/hftokenizer"
)

const MaxTokenizerAssetBytes = 16 << 20

var (
	modelTagPattern = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,200}$`)
	sha256Pattern   = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)
	revisionPattern = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
)

// Identity binds a tokenizer asset to the exact Ollama model and prompt template.
// Digests are hexadecimal SHA-256 values; ModelDigest is the Ollama digest without
// or with the "sha256:" prefix.
type Identity struct {
	ModelTag          string
	ModelDigest       string
	TemplateSHA256    string
	TokenizerRevision string
	TokenizerSHA256   string
}

// Estimator counts tokens using a pinned Hugging Face tokenizer.json.
// It does not download assets or render chat templates.
type Estimator struct {
	tokenizer *hftokenizer.Tokenizer
	identity  Identity
}

// Load verifies the caller-supplied asset before parsing it. The caller must
// obtain tokenizer.json from the exact pinned repository revision and must pass
// the digest of the exact Ollama model and its effective prompt template.
// Unsupported tokenizer pipelines are rejected by hftokenizer.New.
func Load(reader io.Reader, identity Identity) (*Estimator, error) {
	if isNilReader(reader) {
		return nil, fmt.Errorf("tokenizer asset reader is nil")
	}
	if err := validateIdentity(identity); err != nil {
		return nil, err
	}

	data, err := io.ReadAll(io.LimitReader(reader, MaxTokenizerAssetBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read tokenizer asset: %w", err)
	}
	if len(data) == 0 || len(data) > MaxTokenizerAssetBytes {
		return nil, fmt.Errorf("tokenizer asset must be between 1 and %d bytes", MaxTokenizerAssetBytes)
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	expected := strings.ToLower(identity.TokenizerSHA256)
	if actual != expected {
		return nil, fmt.Errorf("tokenizer asset SHA-256 mismatch")
	}

	tokenizer, err := hftokenizer.New(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("parse tokenizer asset: %w", err)
	}
	return &Estimator{tokenizer: tokenizer, identity: identity}, nil
}

// EstimateTokens returns the exact token count for the supplied already-rendered
// raw prompt. It intentionally uses EncodeRaw: the caller owns BOS/EOS and chat
// template rendering, so no tokenizer post-processor may silently add tokens.
func (e *Estimator) EstimateTokens(prompt string) (int, error) {
	if e == nil || e.tokenizer == nil {
		return 0, fmt.Errorf("tokenizer estimator is not initialized")
	}
	if prompt == "" {
		return 0, fmt.Errorf("prompt must not be empty")
	}
	ids, err := e.tokenizer.EncodeRaw(prompt)
	if err != nil {
		return 0, fmt.Errorf("encode prompt: %w", err)
	}
	return len(ids), nil
}

// Name returns unambiguous provenance suitable for promptbudget.Result evidence.
func (e *Estimator) Name() string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf(
		"hf-tokenizer[revision=%s,asset_sha256=%s,model_tag=%s,model_digest=%s,template_sha256=%s]",
		strings.ToLower(e.identity.TokenizerRevision),
		strings.ToLower(e.identity.TokenizerSHA256),
		e.identity.ModelTag,
		normalizeDigest(e.identity.ModelDigest),
		strings.ToLower(e.identity.TemplateSHA256),
	)
}

// Identity returns the immutable asset/model binding used at load time.
func (e *Estimator) Identity() Identity {
	if e == nil {
		return Identity{}
	}
	return e.identity
}

func validateIdentity(identity Identity) error {
	if !modelTagPattern.MatchString(identity.ModelTag) || strings.TrimSpace(identity.ModelTag) != identity.ModelTag {
		return fmt.Errorf("invalid model tag")
	}
	for _, segment := range strings.Split(identity.ModelTag, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return fmt.Errorf("invalid model tag path segment")
		}
	}
	modelDigest := normalizeDigest(identity.ModelDigest)
	if !sha256Pattern.MatchString(modelDigest) {
		return fmt.Errorf("model digest must be a SHA-256 digest")
	}
	if !sha256Pattern.MatchString(identity.TemplateSHA256) {
		return fmt.Errorf("template digest must be a SHA-256 digest")
	}
	if !revisionPattern.MatchString(identity.TokenizerRevision) {
		return fmt.Errorf("tokenizer revision must be a full 40-character commit SHA")
	}
	if !sha256Pattern.MatchString(identity.TokenizerSHA256) {
		return fmt.Errorf("tokenizer asset digest must be a SHA-256 digest")
	}
	return nil
}

// ValidateModel checks the inspected Ollama model against the identity supplied
// when the tokenizer asset was loaded. The template is hashed byte-for-byte.
func (e *Estimator) ValidateModel(modelTag, modelDigest, template string) error {
	if e == nil || e.tokenizer == nil {
		return fmt.Errorf("tokenizer estimator is not initialized")
	}
	if modelTag != e.identity.ModelTag {
		return fmt.Errorf("Ollama model tag does not match tokenizer identity")
	}
	if normalizeDigest(modelDigest) != normalizeDigest(e.identity.ModelDigest) {
		return fmt.Errorf("Ollama model digest does not match tokenizer identity")
	}
	templateHash := sha256.Sum256([]byte(template))
	if hex.EncodeToString(templateHash[:]) != strings.ToLower(e.identity.TemplateSHA256) {
		return fmt.Errorf("Ollama prompt template does not match tokenizer identity")
	}
	return nil
}

func normalizeDigest(value string) string {
	return strings.TrimPrefix(strings.ToLower(value), "sha256:")
}

func isNilReader(reader io.Reader) bool {
	if reader == nil {
		return true
	}
	value := reflect.ValueOf(reader)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
