package logcleaner

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	ansiPattern       = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
	timestampPattern  = regexp.MustCompile("^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(?:\\.\\d+)?Z\\s*")
	groupPattern      = regexp.MustCompile("^##\\[(?:group|endgroup)\\]")
	annotationPattern = regexp.MustCompile("^##\\[(?:command|error|warning|debug|notice)\\]\\s*")
	jobPrefixPattern  = regexp.MustCompile("^([^\\t\\r\\n]{1,120})\\t([^\\t\\r\\n]{1,160})\\t")
)

const (
	maxLogBytes      = 4 << 20
	maxRetainedLines = 5000
)

var noise = map[string]struct{}{
	"complete job":                 {},
	"post job cleanup":             {},
	"cleaning up orphan processes": {},
	"finishing: set up job":        {},
	"post checkout":                {},
}

// Result reports both the cleaned log and whether line retention discarded evidence.
type Result struct {
	Text          string
	Truncated     bool
	DroppedLines  int
	RetainedLines int
}

func Clean(input string, maxLines int) (Result, error) {
	if maxLines < 1 || maxLines > maxRetainedLines {
		return Result{}, fmt.Errorf("maxLines must be between 1 and %d", maxRetainedLines)
	}
	if len(input) > maxLogBytes {
		return Result{}, fmt.Errorf("log exceeds %d bytes", maxLogBytes)
	}
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	lines := strings.Split(ansiPattern.ReplaceAllString(input, ""), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = timestampPattern.ReplaceAllString(line, "")
		// GitHub group markers are presentation-only headings. Remove the whole
		// line instead of stripping the marker and retaining its heading text.
		if groupPattern.MatchString(line) {
			continue
		}
		line = annotationPattern.ReplaceAllString(line, "")
		if match := jobPrefixPattern.FindStringSubmatch(line); match != nil {
			line = "[job: " + match[1] + "] [step: " + match[2] + "] " + line[len(match[0]):]
		}
		line = strings.TrimSpace(line)
		if line == "" || isNoise(line) {
			continue
		}
		cleaned = append(cleaned, line)
	}

	droppedLines := 0
	if len(cleaned) > maxLines {
		droppedLines = len(cleaned) - maxLines
		cleaned = cleaned[droppedLines:]
	}
	return Result{
		Text:          strings.Join(cleaned, "\n"),
		Truncated:     droppedLines > 0,
		DroppedLines:  droppedLines,
		RetainedLines: len(cleaned),
	}, nil
}

func isNoise(line string) bool {
	_, found := noise[strings.ToLower(strings.TrimSpace(line))]
	return found
}
