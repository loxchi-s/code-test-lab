//go:build linux

package cgroupv2

import (
	"errors"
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

func TestOpenDirectoryRejectsSymlinkedParent(t *testing.T) {
	realParent := t.TempDir()
	if err := os.Mkdir(filepath.Join(realParent, "child"), 0o700); err != nil {
		t.Fatal(err)
	}
	linkParent := filepath.Join(t.TempDir(), "parent-link")
	if err := os.Symlink(realParent, linkParent); err != nil {
		t.Fatal(err)
	}
	file, err := (osFileSystem{}).OpenDirectory(filepath.Join(linkParent, "child"))
	if err == nil {
		_ = file.Close()
		t.Fatal("OpenDirectory() succeeded through a symlinked parent")
	}
}

func TestOpenDirectoryRejectsNonCgroupFilesystem(t *testing.T) {
	_, err := (osFileSystem{}).OpenDirectory(t.TempDir())
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("OpenDirectory() error = %v, want ErrUnavailable", err)
	}
}

func TestOpenDirectoryRejectsNonCanonicalPaths(t *testing.T) {
	for _, path := range []string{"relative/path", "/", "/tmp/../tmp", "/tmp//child"} {
		if file, err := (osFileSystem{}).OpenDirectory(path); err == nil {
			_ = file.Close()
			t.Errorf("OpenDirectory(%q) unexpectedly succeeded", path)
		}
	}
}
