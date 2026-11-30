package promptbudget

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

const (
	maxPromptBytes  = 2 << 20
	maxContextSize  = 1 << 20
	maxInputPercent = 90
)

var ErrEstimatorUnavailable = errors.New("token estimator unavailable")

// TokenEstimator must return the exact token count for the supplied fully rendered
// prompt using the target model's tokenizer. Conservative averages are not accepted
// by the inference path because server-side parity is checked after generation.
type TokenEstimator interface {
	EstimateTokens(prompt string) (int, error)
	Name() string
}

// Config describes the target model's context and generation limits.
type Config struct {
	NumCtx        int
	NumPredict    int
	SafetyReserve int
}

// Result carries the unchanged prompt and its preflight budget evidence.
type Result struct {
	seal                 [32]byte
	Prompt               string
	EstimatedInputTokens int
	MaxInputTokens       int
	NumCtx               int
	NumPredict           int
	SafetyReserve        int
	Estimator            string
}

// Verified reports whether Build produced this result after a successful estimate.
// It is provenance evidence, not a substitute for trusting the estimator implementation.
func (r Result) Verified() bool {
	return r.seal != ([32]byte{}) && r.seal == resultSeal(r)
}

func resultSeal(r Result) [32]byte {
	payload, _ := json.Marshal(struct {
		Prompt               string
		EstimatedInputTokens int
		MaxInputTokens       int
		NumCtx               int
		NumPredict           int
		SafetyReserve        int
		Estimator            string
	}{
		r.Prompt, r.EstimatedInputTokens, r.MaxInputTokens, r.NumCtx,
		r.NumPredict, r.SafetyReserve, r.Estimator,
	})
	return sha256.Sum256(payload)
}

func isNilEstimator(estimator TokenEstimator) bool {
	value := reflect.ValueOf(estimator)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}

// Build rejects prompts that cannot be safely budgeted. It never truncates,
// summarizes, or drops prompt content.
func Build(prompt string, config Config, estimator TokenEstimator) (Result, error) {
	if strings.TrimSpace(prompt) == "" {
		return Result{}, fmt.Errorf("prompt must not be empty")
	}
	if len(prompt) > maxPromptBytes {
		return Result{}, fmt.Errorf("prompt exceeds %d bytes", maxPromptBytes)
	}
	if config.NumCtx < 1 || config.NumCtx > maxContextSize {
		return Result{}, fmt.Errorf("num_ctx must be between 1 and %d", maxContextSize)
	}
	if config.NumPredict < 1 || config.NumPredict >= config.NumCtx ||
		config.SafetyReserve < 0 || config.SafetyReserve >= config.NumCtx-config.NumPredict {
		return Result{}, fmt.Errorf("invalid output or safety reserve for context size")
	}
	if estimator == nil || isNilEstimator(estimator) {
		return Result{}, ErrEstimatorUnavailable
	}
	estimatorName := strings.TrimSpace(estimator.Name())
	if estimatorName == "" {
		return Result{}, fmt.Errorf("token estimator must provide a name")
	}
	estimated, err := estimator.EstimateTokens(prompt)
	if err != nil {
		return Result{}, fmt.Errorf("estimate prompt tokens: %w", err)
	}
	if estimated < 1 {
		return Result{}, fmt.Errorf("token estimator returned an invalid count")
	}

	maxByRatio := config.NumCtx * maxInputPercent / 100
	maxByCapacity := config.NumCtx - config.NumPredict - config.SafetyReserve
	maxInput := maxByRatio
	if maxByCapacity < maxInput {
		maxInput = maxByCapacity
	}
	if estimated > maxInput {
		return Result{}, fmt.Errorf(
			"prompt budget exceeded: estimated %d tokens, maximum %d; refusing to truncate",
			estimated, maxInput,
		)
	}
	result := Result{
		Prompt:               prompt,
		EstimatedInputTokens: estimated,
		MaxInputTokens:       maxInput,
		NumCtx:               config.NumCtx,
		NumPredict:           config.NumPredict,
		SafetyReserve:        config.SafetyReserve,
		Estimator:            estimatorName,
	}
	result.seal = resultSeal(result)
	return result, nil
}
