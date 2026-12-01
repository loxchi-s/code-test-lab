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

func TestParseCodeJSON(t *testing.T) {
	got, err := ParseCodeJSON(`{"code":"func Add(a, b int) int { return a + b }"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateFunction(got, "Add"); err != nil {
		t.Fatalf("extracted code failed validation: %v", err)
	}
}

func TestParseCodeJSONRejectsMalformedOrAmbiguousEnvelope(t *testing.T) {
	for _, input := range []string{
		`{"code":""}`,
		`{"code":"func Add(a, b int) int { return a + b }","extra":true}`,
		`{"code":"func Add(a, b int) int { return a + b }"} trailing`,
		`{"code":"func Add(a, b int) int { return a + b }","code":"func Add(a, b int) int { return a + b }"}`,
		`{"other":"value"}`,
		`not json`,
	} {
		if _, err := ParseCodeJSON(input); err == nil {
			t.Errorf("expected invalid envelope to be rejected: %q", input)
		}
	}
}

func TestValidateFunctionRejectsCommentsAndInvalidParameterNames(t *testing.T) {
	for _, input := range []string{
		"// generated function\nfunc Add(a, b int) int { return a + b }",
		"func Add(a, a int) int { return a + a }",
		"func Add(_, b int) int { return _ + b }",
		"func Add(a, _ int) int { return a + _ }",
	} {
		if err := ValidateFunction(input, "Add"); err == nil {
			t.Errorf("expected invalid function output to be rejected: %q", input)
		}
	}
}
