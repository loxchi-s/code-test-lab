package patchvalidator

import (
	"fmt"
	"strings"
)

// Patch is an exact source replacement proposed by the model.
type Patch struct {
	Old string
	New string
}

// ParseEnvelope accepts only four marker lines in this order:
// <old>, </old>, <new>, </new>. The content between markers is preserved byte-for-byte.
func ParseEnvelope(input string) (Patch, error) {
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
	if oldClose < 0 || newOpen != oldClose+1 || newClose < 0 || newClose != len(lines)-1 {
		// Permit exactly one final newline after the closing marker.
		if oldClose < 0 || newOpen != oldClose+1 || newClose < 0 ||
			!(newClose == len(lines)-1 || (newClose == len(lines)-2 && lines[len(lines)-1] == "")) {
			return Patch{}, fmt.Errorf("invalid marker order or trailing content")
		}
	}
	if oldClose <= 1 || newClose <= newOpen+1 {
		return Patch{}, fmt.Errorf("old and new sections must not be empty")
	}

	old := strings.Join(lines[1:oldClose], "\n")
	newCode := strings.Join(lines[newOpen+1:newClose], "\n")
	// The newline immediately before each closing marker is envelope framing,
	// not part of the source payload.
	old = strings.TrimSuffix(old, "\n")
	newCode = strings.TrimSuffix(newCode, "\n")
	if old == "" || newCode == "" {
		return Patch{}, fmt.Errorf("old and new sections must not be empty")
	}
	if old == newCode {
		return Patch{}, fmt.Errorf("patch is a no-op")
	}
	return Patch{Old: old, New: newCode}, nil
}
