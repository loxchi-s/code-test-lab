package sourcelocator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const maxSourceBytes = 8 << 20

var (
	pythonLocation = regexp.MustCompile("File \"([^\"]+)\", line ([0-9]+)")
	goLocation     = regexp.MustCompile("([^\\s\"'():]+\\.go):([0-9]+)(?::([0-9]+))?")
)

// Location identifies a source position parsed from a compiler or traceback message.
type Location struct {
	Path   string
	Line   int
	Column int
}

// Window contains a bounded source excerpt and its original line coordinates.
type Window struct {
	Path         string
	StartLine    int
	TargetLine   int
	Text         string
	SourceSHA256 string
}

func ParseLocation(diagnostic string) (Location, error) {
	if match := pythonLocation.FindStringSubmatch(diagnostic); match != nil {
		line, err := strconv.Atoi(match[2])
		if err != nil || line < 1 {
			return Location{}, fmt.Errorf("invalid Python line number")
		}
		return Location{Path: match[1], Line: line}, nil
	}
	if match := goLocation.FindStringSubmatch(diagnostic); match != nil {
		line, err := strconv.Atoi(match[2])
		if err != nil || line < 1 {
			return Location{}, fmt.Errorf("invalid Go line number")
		}
		column := 0
		if match[3] != "" {
			column, err = strconv.Atoi(match[3])
			if err != nil || column < 1 {
				return Location{}, fmt.Errorf("invalid Go column number")
			}
		}
		return Location{Path: match[1], Line: line, Column: column}, nil
	}
	return Location{}, fmt.Errorf("no supported source location in diagnostic")
}

// ExtractWindow uses os.Root to prevent path traversal and symlink escapes.
func ExtractWindow(rootPath, diagnostic string, radius int) (Window, error) {
	if radius < 0 || radius > 100 {
		return Window{}, fmt.Errorf("radius must be between 0 and 100")
	}
	location, err := ParseLocation(diagnostic)
	if err != nil {
		return Window{}, err
	}
	rootAbs, err := filepath.Abs(rootPath)
	if err != nil {
		return Window{}, fmt.Errorf("resolve workspace: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return Window{}, fmt.Errorf("resolve workspace symlinks: %w", err)
	}
	root, err := os.OpenRoot(rootReal)
	if err != nil {
		return Window{}, fmt.Errorf("open workspace root: %w", err)
	}
	defer root.Close()

	relative := filepath.Clean(location.Path)
	if filepath.IsAbs(relative) {
		realPath, resolveErr := filepath.EvalSymlinks(relative)
		if resolveErr != nil {
			return Window{}, fmt.Errorf("resolve absolute source path: %w", resolveErr)
		}
		relative, err = filepath.Rel(rootReal, realPath)
		if err != nil {
			return Window{}, fmt.Errorf("resolve source relative path: %w", err)
		}
	}
	if relative == "." || relative == ".." || filepath.IsAbs(relative) ||
		strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return Window{}, fmt.Errorf("source path escapes workspace")
	}

	file, err := root.Open(relative)
	if err != nil {
		return Window{}, fmt.Errorf("open source within workspace: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return Window{}, fmt.Errorf("stat source: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() > maxSourceBytes {
		return Window{}, fmt.Errorf("source must be a regular file no larger than %d bytes", maxSourceBytes)
	}
	content, err := io.ReadAll(io.LimitReader(file, maxSourceBytes+1))
	if err != nil {
		return Window{}, fmt.Errorf("read source: %w", err)
	}
	if len(content) > maxSourceBytes {
		return Window{}, fmt.Errorf("source grew beyond %d bytes while reading", maxSourceBytes)
	}
	if len(content) == 0 {
		return Window{}, fmt.Errorf("source file is empty")
	}

	sourceText := string(content)
	lines := strings.Split(sourceText, "\n")
	if strings.HasSuffix(sourceText, "\n") {
		lines = lines[:len(lines)-1]
		lines[len(lines)-1] = strings.TrimSuffix(lines[len(lines)-1], "\r")
	}
	if location.Line > len(lines) {
		return Window{}, fmt.Errorf("source line %d exceeds file length %d", location.Line, len(lines))
	}
	start := location.Line - radius
	if start < 1 {
		start = 1
	}
	end := location.Line + radius
	if end > len(lines) {
		end = len(lines)
	}
	sourceHash := sha256.Sum256(content)
	return Window{
		Path:         relative,
		StartLine:    start,
		TargetLine:   location.Line,
		Text:         strings.Join(lines[start-1:end], "\n"),
		SourceSHA256: hex.EncodeToString(sourceHash[:]),
	}, nil
}
