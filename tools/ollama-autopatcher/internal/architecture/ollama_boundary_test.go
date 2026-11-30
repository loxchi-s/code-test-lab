package architecture

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

func TestOllamaTransportAndAdapterImportBoundaries(t *testing.T) {
	_, source, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate architecture test source")
	}
	moduleRoot := filepath.Clean(filepath.Join(filepath.Dir(source), "../.."))
	err := filepath.WalkDir(moduleRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_generated.go") {
			return nil
		}
		relative, err := filepath.Rel(moduleRoot, path)
		if err != nil {
			return err
		}
		if strings.HasPrefix(filepath.ToSlash(relative), "internal/ollama/") {
			return nil
		}
		if strings.HasPrefix(filepath.ToSlash(relative), "internal/ollamaadapter/") {
			return nil
		}

		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, imported := range file.Imports {
			importPath, err := strconv.Unquote(imported.Path.Value)
			if err != nil {
				return err
			}
			if strings.HasSuffix(importPath, "/internal/ollama") &&
				!strings.HasPrefix(filepath.ToSlash(relative), "internal/ollamaadapter/") {
				t.Errorf("%s imports the low-level Ollama transport; use internal/ollamaadapter instead", relative)
			}
			if strings.HasSuffix(importPath, "/internal/ollamaadapter") &&
				!strings.HasPrefix(filepath.ToSlash(relative), "internal/inferencecomposition/") {
				t.Errorf("%s imports the Ollama adapter outside the composition root", relative)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan Go package boundaries: %v", err)
	}
}
