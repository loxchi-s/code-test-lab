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

// ParseEnvelope accepts only four marker lines in this order:
// <old>, </old>, <new>, </new>. The content between markers is preserved byte-for-byte.
func ParseEnvelope(input string) (Patch, error) {
	if len(input) > maxEnvelopeBytes {
		return Patch{}, fmt.Errorf("patch envelope exceeds %d bytes", maxEnvelopeBytes)
	}
	if !utf8.ValidString(input) {
		return Patch{}, fmt.Errorf("patch envelope must be valid UTF-8")
	}
	lines := strings.Split(input, "\n")
	if len(lines) < 5 || lines[0] != "<old>" {
		return Patch{}, fmt.Errorf("expected <old> as the first line")
	}

	oldClose := -1
	newOpen := -1
	newClose := -1
	for i := 1; i < len(lines); i++ {
		switch lines[i] {
		case "<old>":
			return Patch{}, fmt.Errorf("duplicate <old> marker")
		case "</old>":
			if oldClose >= 0 {
				return Patch{}, fmt.Errorf("duplicate </old> marker")
			}
			oldClose = i
		case "<new>":
			if newOpen >= 0 {
				return Patch{}, fmt.Errorf("duplicate <new> marker")
			}
			newOpen = i
		case "</new>":
			if newClose >= 0 {
				return Patch{}, fmt.Errorf("duplicate </new> marker")
			}
			newClose = i
		}
	}

	hasFinalNewline := newClose == len(lines)-2 && lines[len(lines)-1] == ""
	isFinalMarker := newClose == len(lines)-1
	if oldClose < 0 || newOpen != oldClose+1 || newClose < 0 || (!isFinalMarker && !hasFinalNewline) {
		return Patch{}, fmt.Errorf("invalid marker order or trailing content")
	}
	if oldClose <= 1 || newClose <= newOpen+1 {
		return Patch{}, fmt.Errorf("old and new sections must not be empty")
	}

	old := strings.Join(lines[1:oldClose], "\n")
	newCode := strings.Join(lines[newOpen+1:newClose], "\n")
	if old == "" || newCode == "" {
		return Patch{}, fmt.Errorf("old and new sections must not be empty")
	}
	if old == newCode {
		return Patch{}, fmt.Errorf("patch is a no-op")
	}
	if len(old) > maxPatchBytes || len(newCode) > maxPatchBytes {
		return Patch{}, fmt.Errorf("patch sections must not exceed %d bytes", maxPatchBytes)
	}
	return Patch{Old: old, New: newCode}, nil
}
