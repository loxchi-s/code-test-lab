package classifier

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

var (
	pythonLine = regexp.MustCompile("(?i)(line\\s+)\\d+")
	goPosition = regexp.MustCompile("(\\.go):\\d+(?::\\d+)?")
	address    = regexp.MustCompile("0x[0-9a-fA-F]+")
	spaces     = regexp.MustCompile("\\s+")
)

// Fingerprint returns a stable SHA-256 identifier for a normalized error.
// It deliberately preserves identifiers and error wording to avoid unsafe matches.
func Fingerprint(message string) string {
	normalized := strings.ToLower(strings.TrimSpace(message))
	normalized = pythonLine.ReplaceAllString(normalized, "$1#")
	normalized = goPosition.ReplaceAllString(normalized, "$1:#")
	normalized = address.ReplaceAllString(normalized, "0x#")
	normalized = spaces.ReplaceAllString(normalized, " ")
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}
