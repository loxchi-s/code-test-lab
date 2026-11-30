package sourcelocator

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePythonLocation(t *testing.T) {
	got, err := ParseLocation(`Traceback: File "pkg/worker.py", line 42, in run`)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "pkg/worker.py" || got.Line != 42 || got.Column != 0 {
		t.Fatalf("unexpected location: %+v", got)
	}
}

func TestParseGoLocation(t *testing.T) {
	got, err := ParseLocation("internal/worker.go:42:15: undefined: missing")
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "internal/worker.go" || got.Line != 42 || got.Column != 15 {
		t.Fatalf("unexpected location: %+v", got)
	}
}

func TestExtractWindowUsesBoundedLineRange(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "app.py")
	if err := os.WriteFile(source, []byte("one\ntwo\nthree\nfour\nfive\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ExtractWindow(root, `File "app.py", line 3`, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.StartLine != 2 || got.TargetLine != 3 || got.Text != "two\nthree\nfour" {
		t.Fatalf("unexpected window: %+v", got)
	}
}

func TestExtractWindowRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside.go")
	if err := os.WriteFile(outside, []byte("package outside\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := ExtractWindow(root, "../outside.go:1:1: failure", 1)
	if err == nil || !strings.Contains(err.Error(), "escapes workspace") {
		t.Fatalf("expected workspace escape rejection, got %v", err)
	}
}

func TestExtractWindowRejectsSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside.py")
	if err := os.WriteFile(outside, []byte("print('outside')\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "linked.py")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	_, err := ExtractWindow(root, `File "linked.py", line 1`, 0)
	if err == nil {
		t.Fatal("expected rooted filesystem to reject symlink escape")
	}
}

func TestParseLocationRejectsUnknownFormat(t *testing.T) {
	if _, err := ParseLocation("build failed without a source location"); err == nil {
		t.Fatal("expected unsupported diagnostic error")
	}
}

func TestExtractWindowRejectsLinePastEOF(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "short.py"), []byte("one\ntwo\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractWindow(root, `File "short.py", line 3`, 0); err == nil {
		t.Fatal("expected line past EOF to be rejected")
	}
}

func TestExtractWindowRejectsUnboundedRadius(t *testing.T) {
	if _, err := ExtractWindow(t.TempDir(), `File "missing.py", line 1`, 101); err == nil {
		t.Fatal("expected excessive radius to be rejected")
	}
}

func TestExtractWindowRejectsEmptySource(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "empty.py"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ExtractWindow(root, `File "empty.py", line 1`, 0); err == nil {
		t.Fatal("expected empty source to be rejected")
	}
}

func TestExtractWindowAcceptsAbsolutePathInsideWorkspace(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "inside.py")
	if err := os.WriteFile(source, []byte("alpha\nbeta\n"), 0600); err != nil {
		t.Fatal(err)
	}
	diagnostic := `File "` + source + `", line 2`
	got, err := ExtractWindow(root, diagnostic, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.Path != "inside.py" || got.Text != "beta" {
		t.Fatalf("unexpected window: %+v", got)
	}
}

func TestExtractWindowPreservesCRLFAndReturnsSourceHash(t *testing.T) {
	root := t.TempDir()
	source := []byte("one\r\ntwo\r\nthree\r\n")
	if err := os.WriteFile(filepath.Join(root, "windows.py"), source, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ExtractWindow(root, `File "windows.py", line 2`, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "one\r\ntwo\r\nthree" {
		t.Fatalf("source window line endings changed: %q", got.Text)
	}
	wantHash := sha256.Sum256(source)
	if got.SourceSHA256 != hex.EncodeToString(wantHash[:]) {
		t.Fatalf("unexpected source hash: %q", got.SourceSHA256)
	}
}
