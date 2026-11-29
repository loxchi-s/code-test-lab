package logcleaner

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	ansiPattern      = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
	timestampPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z\s*`)
	annotationPattern = regexp.MustCompile(`^##\[(?:group|endgroup|command|error|warning|debug|notice)\]\s*`)
	jobPrefixPattern = regexp.MustCompile(`^[^\s]+\t+`)
)

var noise = []string{
	"complete job",
	"post job cleanup",
	"cleaning up orphan processes",
	"finishing: set up job",
}

// Clean removes known GitHub Actions presentation noise and retains the last
// maxLines evidence lines. It does not discard arbitrary error or stack lines.
func Clean(input string, maxLines int) (string, error) {
	if maxLines < 1 {
		return "", fmt.Errorf("maxLines must be positive")
	}
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	lines := strings.Split(ansiPattern.ReplaceAllString(input, ""), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = timestampPattern.ReplaceAllString(line, "")
		line = annotationPattern.ReplaceAllString(line, "")
		line = jobPrefixPattern.ReplaceAllString(line, "")
		line = strings.TrimSpace(line)
		if line == "" || isNoise(line) {
			continue
		}
		cleaned = append(cleaned, line)
	}
	if len(cleaned) > maxLines {
		cleaned = cleaned[len(cleaned)-maxLines:]
	}
	return strings.Join(cleaned, "\n"), nil
}

func isNoise(line string) bool {
	lower := strings.ToLower(line)
	for _, phrase := range noise {
		if strings.Contains(lower, phrase) {
			return true
		}
	}
	return false
}
