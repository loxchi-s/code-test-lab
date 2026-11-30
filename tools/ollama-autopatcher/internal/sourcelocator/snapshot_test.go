package sourcelocator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRevalidateSnapshotAcceptsUnchangedSource(t *testing.T) {
	root := t.TempDir()
	source := []byte("alpha\r\nbeta\r\n")
	path := filepath.Join(root, "sample.py")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ExtractWindow(root, `File "sample.py", line 2`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := RevalidateSnapshot(root, snapshot); err != nil {
		t.Fatalf("unchanged source rejected: %v", err)
	}
}

func TestRevalidateSnapshotRejectsChangedSource(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "sample.py")
	if err := os.WriteFile(path, []byte("before\n"), 0600); err != nil {
		t.Fatal(err)
	}

	snapshot, err := ExtractWindow(root, `File "sample.py", line 1`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("concurrent edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := RevalidateSnapshot(root, snapshot); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("expected stale snapshot rejection, got %v", err)
	}
}

func TestRevalidateSnapshotRejectsInvalidHashAndTraversal(t *testing.T) {
	root := t.TempDir()
	for _, snapshot := range []Window{
		{Path: "sample.py", SourceSHA256: "not-a-hash"},
		{Path: "../outside.py", SourceSHA256: strings.Repeat("0", 64)},
	} {
		if err := RevalidateSnapshot(root, snapshot); err == nil {
			t.Fatalf("expected invalid snapshot rejection: %+v", snapshot)
		}
	}
}
