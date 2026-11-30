//go:build linux

package cgroupv2

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOpenDirectoryRejectsSymlink(t *testing.T) {
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "cgroup-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	file, err := (osFileSystem{}).OpenDirectory(link)
	if err == nil {
		_ = file.Close()
		t.Fatal("OpenDirectory() succeeded through a symlink")
	}
}
