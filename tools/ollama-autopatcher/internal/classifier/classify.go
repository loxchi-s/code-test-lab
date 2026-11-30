package classifier

import "strings"

type Kind string

const (
	KindUnknown           Kind = "unknown"
	KindTimeout           Kind = "timeout"
	KindNetwork           Kind = "network_error"
	KindMissingDependency Kind = "missing_dependency"
	KindSyntax            Kind = "syntax_error"
	KindCompile           Kind = "compile_error"
	KindTest              Kind = "test_failure"
)

// Classification is a coarse deterministic label, not a proposed repair.
type Classification struct {
	Kind Kind
	Rule string
}

var rules = []struct {
	kind    Kind
	rule    string
	needles []string
}{
	{KindTimeout, "deadline_or_timeout", []string{"context deadline exceeded", "timed out", "timeout"}},
	{KindNetwork, "network_transport", []string{"connection refused", "no such host", "network is unreachable", "temporary failure in name resolution"}},
	{KindMissingDependency, "dependency_not_found", []string{"no module named", "cannot find module", "module not found", "package is not in std"}},
	{KindSyntax, "syntax_diagnostic", []string{"syntaxerror", "syntax error", "unexpected token"}},
	{KindCompile, "compiler_diagnostic", []string{"undefined:", "cannot use ", "not enough arguments", "too many arguments", "cannot find symbol"}},
	{KindTest, "test_assertion", []string{"assertionerror", "test failed", "tests failed", "--- fail:"}},
}

// Classify applies ordered exact-substring rules and never infers a fix.
func Classify(message string) Classification {
	normalized := strings.ToLower(message)
	for _, rule := range rules {
		for _, needle := range rule.needles {
			if strings.Contains(normalized, needle) {
				return Classification{Kind: rule.kind, Rule: rule.rule}
			}
		}
	}
	return Classification{Kind: KindUnknown, Rule: "no_matching_rule"}
}
