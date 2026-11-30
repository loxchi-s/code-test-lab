package patchvalidator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	maxSourceBytes = 8 << 20
	maxPatchBytes  = 1 << 20
)

// Candidate is an in-memory result. It is not written to disk.
type Candidate struct {
	UpdatedSource   string
	OriginalSHA256  string
	CandidateSHA256 string
	MatchOffset     int
}

// BuildCandidate requires exactly one occurrence of Old and creates a bounded
// in-memory candidate. It never opens files, executes commands, or performs I/O.
func BuildCandidate(source string, patch Patch) (Candidate, error) {
	if len(source) == 0 || len(source) > maxSourceBytes {
		return Candidate{}, fmt.Errorf("source size must be between 1 and %d bytes", maxSourceBytes)
	}
	if len(patch.Old) == 0 || len(patch.New) == 0 {
		return Candidate{}, fmt.Errorf("old and new code must not be empty")
	}
	if len(patch.Old) > maxPatchBytes || len(patch.New) > maxPatchBytes {
		return Candidate{}, fmt.Errorf("patch sections must not exceed %d bytes", maxPatchBytes)
	}
	if !utf8.ValidString(source) || !utf8.ValidString(patch.Old) || !utf8.ValidString(patch.New) {
		return Candidate{}, fmt.Errorf("source and patch must be valid UTF-8")
	}
	if patch.Old == patch.New {
		return Candidate{}, fmt.Errorf("patch is a no-op")
	}

	first := strings.Index(source, patch.Old)
	if first < 0 {
		return Candidate{}, fmt.Errorf("old code does not match source snapshot")
	}
	if strings.Index(source[first+1:], patch.Old) >= 0 {
		return Candidate{}, fmt.Errorf("old code has multiple or overlapping matches")
	}

	updated := source[:first] + patch.New + source[first+len(patch.Old):]
	if len(updated) > maxSourceBytes {
		return Candidate{}, fmt.Errorf("candidate exceeds %d bytes", maxSourceBytes)
	}
	originalHash := sha256.Sum256([]byte(source))
	candidateHash := sha256.Sum256([]byte(updated))
	return Candidate{
		UpdatedSource:   updated,
		OriginalSHA256:  hex.EncodeToString(originalHash[:]),
		CandidateSHA256: hex.EncodeToString(candidateHash[:]),
		MatchOffset:     first,
	}, nil
}
