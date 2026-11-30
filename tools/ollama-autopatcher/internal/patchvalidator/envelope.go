package patchvalidator

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxEnvelopeBytes = 2*maxPatchBytes + 128

// Patch is an exact source replacement proposed by the model.
type Patch struct {
	Old string
	New string
}

// ParseEnvelope accepts <old> and <new> sections without adding bytes to either
// payload. Closing markers attach directly to the payload so trailing newlines
// remain distinguishable from framing. Reserved marker text inside source is rejected.
func ParseEnvelope(input string) (Patch, error) {
	if len(input) > maxEnvelopeBytes {
		return Patch{}, fmt.Errorf("patch envelope exceeds %d bytes", maxEnvelopeBytes)
	}
	if !utf8.ValidString(input) {
		return Patch{}, fmt.Errorf("patch envelope must be valid UTF-8")
	}
	const (
		oldOpen  = "<old>\n"
		oldClose = "</old>"
		newOpen  = "\n<new>\n"
		newClose = "</new>"
	)
	if !strings.HasPrefix(input, oldOpen) {
		return Patch{}, fmt.Errorf("expected <old> as the first line")
	}
	for _, marker := range []string{"<old>", "</old>", "<new>", "</new>"} {
		if strings.Count(input, marker) != 1 {
			return Patch{}, fmt.Errorf("reserved marker %q must occur exactly once", marker)
		}
	}

	oldStart := len(oldOpen)
	oldEnd := strings.Index(input[oldStart:], oldClose)
	if oldEnd < 0 {
		return Patch{}, fmt.Errorf("missing </old> marker")
	}
	oldEnd += oldStart
	newStart := oldEnd + len(oldClose)
	if !strings.HasPrefix(input[newStart:], newOpen) {
		return Patch{}, fmt.Errorf("expected <new> immediately after </old>")
	}
	newStart += len(newOpen)
	newEnd := strings.Index(input[newStart:], newClose)
	if newEnd < 0 {
		return Patch{}, fmt.Errorf("missing </new> marker")
	}
	newEnd += newStart
	suffix := input[newEnd+len(newClose):]
	if suffix != "" && suffix != "\n" {
		return Patch{}, fmt.Errorf("unexpected content after </new>")
	}

	old := input[oldStart:oldEnd]
	newCode := input[newStart:newEnd]
	if old == "" || newCode == "" {
		return Patch{}, fmt.Errorf("old and new sections must not be empty")
	}
	if len(old) > maxPatchBytes || len(newCode) > maxPatchBytes {
		return Patch{}, fmt.Errorf("patch sections must not exceed %d bytes", maxPatchBytes)
	}
	if old == newCode {
		return Patch{}, fmt.Errorf("patch is a no-op")
	}
	return Patch{Old: old, New: newCode}, nil
}
