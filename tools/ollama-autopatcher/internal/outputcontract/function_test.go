package outputcontract

import "testing"

func TestValidateFunctionAcceptsOnlyRequestedAddFunction(t *testing.T) {
	valid := "func Add(a, b int) int { return a + b }"
	if err := ValidateFunction(valid, "Add"); err != nil {
		t.Fatalf("valid Add function rejected: %v", err)
	}
}

func TestValidateFunctionRejectsPackageAndExtraDeclarations(t *testing.T) {
	cases := []string{
		"package main\nfunc Add(a, b int) int { return a + b }",
		"func Add(a, b int) int { return a + b }\nfunc main() {}",
		"func Add(a, b int) int { return a + b }\nimport \"fmt\"",
		"```go\npackage main\nfunc Add(a, b int) int { return a + b }\n```",
	}
	for _, input := range cases {
		if err := ValidateFunction(input, "Add"); err == nil {
			t.Errorf("expected output contract rejection: %q", input)
		}
	}
}

func TestValidateFunctionRejectsWrongSignatureOrBody(t *testing.T) {
	cases := []string{
		"func Add(a int) int { return a }",
		"func Add(a, b int) string { return \"\" }",
		"func Add(a, b int) int { return a - b }",
		"func Add(a, b int) int { fmt.Println(a); return a + b }",
		"func Other(a, b int) int { return a + b }",
	}
	for _, input := range cases {
		if err := ValidateFunction(input, "Add"); err == nil {
			t.Errorf("expected invalid function to be rejected: %q", input)
		}
	}
}
