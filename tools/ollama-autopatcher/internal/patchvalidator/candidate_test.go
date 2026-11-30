package patchvalidator

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestBuildCandidateReplacesOneExactMatch(t *testing.T) {
	source := "before\nold code\nafter\n"
	got, err := BuildCandidate(source, Patch{Old: "old code\n", New: "new code\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.UpdatedSource != "before\nnew code\nafter\n" {
		t.Fatalf("unexpected candidate: %q", got.UpdatedSource)
	}
	if got.MatchOffset != len("before\n") {
		t.Fatalf("unexpected match offset: %d", got.MatchOffset)
	}
	if got.OriginalSHA256 == "" || got.CandidateSHA256 == "" || got.OriginalSHA256 == got.CandidateSHA256 {
		t.Fatal("expected distinct source and candidate hashes")
	}
}

func TestBuildCandidateRejectsMissingMatch(t *testing.T) {
	if _, err := BuildCandidate("source", Patch{Old: "absent", New: "replacement"}); err == nil {
		t.Fatal("expected missing source match to be rejected")
	}
}

func TestBuildCandidateRejectsDuplicateMatch(t *testing.T) {
	if _, err := BuildCandidate("old\nold\n", Patch{Old: "old", New: "new"}); err == nil {
		t.Fatal("expected duplicate source match to be rejected")
	}
}

func TestBuildCandidateRejectsOverlappingMatch(t *testing.T) {
	if _, err := BuildCandidate("aaa", Patch{Old: "aa", New: "b"}); err == nil {
		t.Fatal("expected overlapping match to be rejected")
	}
}

func TestBuildCandidateRejectsNoOpAndEmptyPatch(t *testing.T) {
	cases := []Patch{
		{Old: "same", New: "same"},
		{Old: "", New: "new"},
		{Old: "old", New: ""},
	}
	for _, patch := range cases {
		if _, err := BuildCandidate("old same", patch); err == nil {
			t.Fatalf("expected patch to be rejected: %+v", patch)
		}
	}
}

func TestBuildCandidateRejectsOversizedInput(t *testing.T) {
	if _, err := BuildCandidate(strings.Repeat("x", maxSourceBytes+1), Patch{Old: "x", New: "y"}); err == nil {
		t.Fatal("expected oversized source to be rejected")
	}
	if _, err := BuildCandidate("x", Patch{Old: "x", New: strings.Repeat("y", maxPatchBytes+1)}); err == nil {
		t.Fatal("expected oversized replacement to be rejected")
	}
}

func TestBuildCandidateRejectsInvalidUTF8(t *testing.T) {
	if _, err := BuildCandidate(string([]byte{0xff}), Patch{Old: "x", New: "y"}); err == nil {
		t.Fatal("expected invalid UTF-8 source to be rejected")
	}
}

func TestValidateSnapshotAcceptsUnchangedSource(t *testing.T) {
	source := "before\nold\nafter\n"
	candidate, err := BuildCandidate(source, Patch{Old: "old", New: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateSnapshot(source, candidate); err != nil {
		t.Fatalf("unchanged source rejected: %v", err)
	}
}

func TestValidateSnapshotRejectsStaleSource(t *testing.T) {
	source := "before\nold\nafter\n"
	candidate, err := BuildCandidate(source, Patch{Old: "old", New: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateSnapshot(source+"concurrent edit", candidate); err == nil {
		t.Fatal("expected stale source to be rejected")
	}
}

func TestValidateSnapshotRejectsInvalidCandidateBytes(t *testing.T) {
	source := "valid source"
	originalHash := sha256.Sum256([]byte(source))
	invalid := string([]byte{0xff})
	candidateHash := sha256.Sum256([]byte(invalid))
	candidate := Candidate{
		UpdatedSource:   invalid,
		OriginalSHA256:  hex.EncodeToString(originalHash[:]),
		CandidateSHA256: hex.EncodeToString(candidateHash[:]),
	}
	if err := ValidateSnapshot(source, candidate); err == nil {
		t.Fatal("expected invalid UTF-8 candidate to be rejected")
	}
}

func TestValidateSnapshotRejectsCandidateMutation(t *testing.T) {
	source := "before\nold\nafter\n"
	candidate, err := BuildCandidate(source, Patch{Old: "old", New: "new"})
	if err != nil {
		t.Fatal(err)
	}
	candidate.UpdatedSource += "tampered"
	if err := ValidateSnapshot(source, candidate); err == nil {
		t.Fatal("expected candidate hash mismatch")
	}
}
