package candidateworkspace

import (
	"path/filepath"
	"strings"
	"regexp"
)

var sensitiveContentPatterns = []struct {
	name    string
	pattern *regexp.Regexp
}{
	{name: "private-key material", pattern: regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`)},
	{name: "PGP private-key material", pattern: regexp.MustCompile(`-----BEGIN PGP PRIVATE KEY BLOCK-----`)},
	{name: "AWS access-key identifier", pattern: regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	{name: "GitHub token", pattern: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)},
	{name: "Slack token", pattern: regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)},
	{name: "OpenAI API key", pattern: regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}\b`)},
	{name: "Google API key", pattern: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{30,}\b`)},
}

var sensitiveDirectoryNames = map[string]struct{}{
	".ssh": {}, ".aws": {}, ".azure": {}, ".kube": {}, ".gnupg": {},
	".docker": {}, ".terraform.d": {},
}

var sensitiveFileNames = map[string]struct{}{
	".netrc": {}, ".npmrc": {}, ".pypirc": {}, ".git-credentials": {},
	".vault-token": {}, ".pgpass": {}, ".my.cnf": {},
	"id_rsa": {}, "id_ed25519": {}, "id_ecdsa": {}, "id_dsa": {},
	"credentials.json": {}, "application_default_credentials.json": {},
}

var sensitiveExtensions = map[string]struct{}{
	".pem": {}, ".key": {}, ".p12": {}, ".pfx": {}, ".jks": {}, ".keystore": {},
}

func sensitivePathReason(relative string, isDir bool) string {
	normalized := filepath.ToSlash(relative)
	parts := strings.Split(normalized, "/")
	for _, part := range parts {
		if _, found := sensitiveDirectoryNames[strings.ToLower(part)]; found {
			return "credential directory"
		}
	}
	base := strings.ToLower(filepath.Base(relative))
	if isDir {
		return ""
	}
	if _, found := sensitiveFileNames[base]; found {
		return "credential file"
	}
	if strings.HasPrefix(base, ".env") {
		switch {
		case base == ".env":
			return "environment secret file"
		case strings.HasSuffix(base, ".example"),
			strings.HasSuffix(base, ".sample"),
			strings.HasSuffix(base, ".template"),
			strings.HasSuffix(base, ".dist"):
			return ""
		default:
			return "environment secret file"
		}
	}
	if _, found := sensitiveExtensions[strings.ToLower(filepath.Ext(base))]; found {
		return "private-key or keystore file"
	}
	return ""
}

func sensitiveContentReason(content []byte) string {
	for _, item := range sensitiveContentPatterns {
		if item.pattern.Match(content) {
			return item.name
		}
	}
	return ""
}
