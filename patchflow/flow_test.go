package patchflow

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/patchvalidator"
)

type fakeSourceReader struct {
	content []byte
	err     error
	calls   int
	root    string
	path    string
}

func (f *fakeSourceReader) ReadSource(root, path string) ([]byte, error) {
	f.calls++
	f.root, f.path = root, path
	if f.err != nil {
		return nil, f.err
	}
	return append([]byte(nil), f.content...), nil
}

func TestBuildCandidateReadsAndVerifiesSnapshotBeforeBuilding(t *testing.T) {
	source := []byte("before\nold code\nafter\n")
	reader := &fakeSourceReader{content: source}
	hash := sourceHash(source)

	got, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
		Path: "pkg/file.go", SHA256: hash,
	}, patchvalidator.Patch{Old: "old code\n", New: "new code\n"})
	if err != nil {
		t.Fatal(err)
	}
	if got.UpdatedSource != "before\nnew code\nafter\n" {
		t.Fatalf("unexpected candidate: %q", got.UpdatedSource)
	}
	if reader.calls != 1 || reader.root != "/workspace" || reader.path != "pkg/file.go" {
		t.Fatalf("unexpected source read: %+v", reader)
	}
}

func TestBuildCandidateRejectsStaleSnapshotBeforePatchValidation(t *testing.T) {
	reader := &fakeSourceReader{content: []byte("changed source")}
	_, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
		Path: "pkg/file.go", SHA256: strings.Repeat("0", 64),
	}, patchvalidator.Patch{Old: "not present", New: "replacement"})
	if err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("expected stale snapshot error, got %v", err)
	}
}

func TestBuildCandidateRejectsEmptyOrOversizedReaderOutput(t *testing.T) {
	for name, source := range map[string][]byte{
		"empty":     {},
		"oversized": make([]byte, maxSourceBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			reader := &fakeSourceReader{content: source}
			_, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
				Path: "file.go", SHA256: sourceHash(source),
			}, patchvalidator.Patch{Old: "a", New: "b"})
			if err == nil {
				t.Fatal("expected invalid source size to be rejected")
			}
		})
	}
}

func TestBuildCandidateRejectsInvalidSnapshotBeforeReading(t *testing.T) {
	reader := &fakeSourceReader{content: []byte("source")}
	_, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
		Path: "../outside.go", SHA256: "invalid",
	}, patchvalidator.Patch{Old: "source", New: "changed"})
	if err == nil {
		t.Fatal("expected invalid snapshot to be rejected")
	}
	if reader.calls != 0 {
		t.Fatalf("reader called for invalid snapshot: %d", reader.calls)
	}
}

func TestBuildCandidatePropagatesReaderFailure(t *testing.T) {
	wantErr := errors.New("read failed")
	reader := &fakeSourceReader{err: wantErr}
	_, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
		Path: "file.go", SHA256: strings.Repeat("0", 64),
	}, patchvalidator.Patch{Old: "a", New: "b"})
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected reader error %v, got %v", wantErr, err)
	}
}

func TestBuildCandidateRejectsNilReader(t *testing.T) {
	_, err := BuildCandidate(nil, "/workspace", SourceSnapshot{
		Path: "file.go", SHA256: strings.Repeat("0", 64),
	}, patchvalidator.Patch{Old: "a", New: "b"})
	if err == nil {
		t.Fatal("expected nil reader to be rejected")
	}
}

func TestBuildCandidateRejectsTypedNilReader(t *testing.T) {
	var reader *fakeSourceReader
	_, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
		Path: "file.go", SHA256: strings.Repeat("0", 64),
	}, patchvalidator.Patch{Old: "a", New: "b"})
	if err == nil {
		t.Fatal("expected typed-nil reader to be rejected")
	}
}

func TestBuildCandidateRejectsAmbiguousPatch(t *testing.T) {
	source := []byte("old\nold\n")
	reader := &fakeSourceReader{content: source}
	_, err := BuildCandidate(reader, "/workspace", SourceSnapshot{
		Path: "file.go", SHA256: sourceHash(source),
	}, patchvalidator.Patch{Old: "old", New: "new"})
	if err == nil || !strings.Contains(err.Error(), "multiple") {
		t.Fatalf("expected ambiguous patch rejection, got %v", err)
	}
}

func sourceHash(source []byte) string {
	sum := sha256.Sum256(source)
	return hex.EncodeToString(sum[:])
}
