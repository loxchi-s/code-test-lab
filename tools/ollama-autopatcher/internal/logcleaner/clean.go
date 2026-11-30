package logcleaner

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	ansiPattern       = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
	timestampPattern  = regexp.MustCompile("^\\d{4}-\\d{2}-\\d{2}T\\d{2}:\\d{2}:\\d{2}(?:\\.\\d+)?Z\\s*")
	annotationPattern = regexp.MustCompile("^##\\[(?:group|endgroup|command|error|warning|debug|notice)\\]\\s*")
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

func Clean(input string, maxLines int) (string, error) {
	if maxLines < 1 || maxLines > maxRetainedLines {
		return "", fmt.Errorf("maxLines must be between 1 and %d", maxRetainedLines)
	}
	if len(input) > maxLogBytes {
		return "", fmt.Errorf("log exceeds %d bytes", maxLogBytes)
	}
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")
	lines := strings.Split(ansiPattern.ReplaceAllString(input, ""), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = timestampPattern.ReplaceAllString(line, "")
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
	if len(cleaned) > maxLines {
		cleaned = cleaned[len(cleaned)-maxLines:]
	}
	return strings.Join(cleaned, "\n"), nil
}

func isNoise(line string) bool {
	_, found := noise[strings.ToLower(strings.TrimSpace(line))]
	return found
}
