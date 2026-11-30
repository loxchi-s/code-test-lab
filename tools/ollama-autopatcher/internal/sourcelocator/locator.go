package sourcelocator

import (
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
	Path       string
	StartLine  int
	TargetLine int
	Text       string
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

// ExtractWindow resolves a diagnostic path inside root and returns a bounded excerpt.
// Symlink targets outside root, non-regular files, and oversized files are rejected.
func ExtractWindow(root, diagnostic string, radius int) (Window, error) {
	if radius < 0 || radius > 100 {
		return Window{}, fmt.Errorf("radius must be between 0 and 100")
	}
	location, err := ParseLocation(diagnostic)
	if err != nil {
		return Window{}, err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return Window{}, fmt.Errorf("resolve workspace: %w", err)
	}
	rootReal, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return Window{}, fmt.Errorf("resolve workspace symlinks: %w", err)
	}
	candidate := location.Path
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(rootReal, candidate)
	}
	candidate = filepath.Clean(candidate)
	realPath, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return Window{}, fmt.Errorf("resolve source path: %w", err)
	}
	relative, err := filepath.Rel(rootReal, realPath)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return Window{}, fmt.Errorf("source path escapes workspace")
	}
	file, err := os.Open(realPath)
	if err != nil {
		return Window{}, fmt.Errorf("open source: %w", err)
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
	normalized := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(normalized, "\n")
	if strings.HasSuffix(normalized, "\n") {
		lines = lines[:len(lines)-1]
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
	return Window{
		Path:       relative,
		StartLine:  start,
		TargetLine: location.Line,
		Text:       strings.Join(lines[start-1:end], "\n"),
	}, nil
}
