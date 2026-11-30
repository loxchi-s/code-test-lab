package cgroupv2

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteControlRequiresExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing-control")
	err := (osFileSystem{}).WriteControl(path, []byte("42"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("WriteControl() error = %v, want os.ErrNotExist", err)
	}
}

func TestWriteControlDoesNotTruncateExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "control")
	if err := os.WriteFile(path, []byte("limit=123456"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (osFileSystem{}).WriteControl(path, []byte("42")); err != nil {
		t.Fatalf("WriteControl() error = %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "42mit=123456" {
		t.Fatalf("control contents = %q, want %q", got, "42mit=123456")
	}
}
