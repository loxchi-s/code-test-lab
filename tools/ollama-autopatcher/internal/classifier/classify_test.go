package classifier

import "testing"

func TestClassifyKnownDiagnostics(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  Kind
	}{
		{"timeout", "context deadline exceeded", KindTimeout},
		{"request timeout", "request timeout while waiting for response", KindTimeout},
		{"name error containing timeout", "NameError: name 'timeout' is not defined", KindUnknown},
		{"timeout identifier", "unknown variable timeout_value", KindUnknown},
		{"network", "dial tcp: connection refused", KindNetwork},
		{"dependency", "ModuleNotFoundError: No module named 'hypothesis'", KindMissingDependency},
		{"syntax", "SyntaxError: invalid syntax", KindSyntax},
		{"compile", "main.go:12: undefined: missing", KindCompile},
		{"test", "--- FAIL: TestPatch (0.01s)", KindTest},
		{"unknown", "process exited with status 17", KindUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.input)
			if got.Kind != tc.want {
				t.Fatalf("got %q, want %q (rule %s)", got.Kind, tc.want, got.Rule)
			}
			if got.Rule == "" {
				t.Fatal("classification must include rule provenance")
			}
		})
	}
}

func TestClassifyDoesNotReturnRepairInstructions(t *testing.T) {
	got := Classify("ModuleNotFoundError: No module named 'hypothesis'")
	if got.Kind != KindMissingDependency || got.Rule != "dependency_not_found" {
		t.Fatalf("unexpected classification: %+v", got)
	}
}

func TestClassifyCompileErrorContainingTimeoutIdentifier(t *testing.T) {
	got := Classify("main.go:12: undefined: timeout")
	if got.Kind != KindCompile {
		t.Fatalf("got %q, want %q", got.Kind, KindCompile)
	}
}
