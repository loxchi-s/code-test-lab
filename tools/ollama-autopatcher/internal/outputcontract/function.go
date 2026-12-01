package outputcontract

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
)

// ValidateFunction accepts a single plain Go function implementing a two-int
// addition contract. Markdown fences, package clauses, imports, and extra
// declarations are rejected rather than silently stripped.
func ValidateFunction(output, expectedName string) error {
	if strings.TrimSpace(expectedName) == "" {
		return fmt.Errorf("expected function name must not be empty")
	}
	source := strings.TrimSpace(output)
	if source == "" {
		return fmt.Errorf("model output is empty")
	}
	if strings.Contains(source, "```") || strings.HasPrefix(source, "package ") {
		return fmt.Errorf("output must contain only the function, without Markdown fences or package clause")
	}

	file, err := parser.ParseFile(token.NewFileSet(), "generated.go", "package generated\n"+source, parser.AllErrors)
	if err != nil {
		return fmt.Errorf("parse generated function: %w", err)
	}
	if len(file.Decls) != 1 {
		return fmt.Errorf("output must contain exactly one declaration")
	}
	function, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok || function.Recv != nil || function.Name.Name != expectedName {
		return fmt.Errorf("output must declare only func %s", expectedName)
	}
	if function.Type.TypeParams != nil || function.Type.Params == nil || function.Type.Results == nil {
		return fmt.Errorf("function must have a concrete signature")
	}
	if len(function.Type.Params.List) != 1 ||
		len(function.Type.Params.List[0].Names) != 2 ||
		!isInt(function.Type.Params.List[0].Type) {
		return fmt.Errorf("func %s must accept exactly two int parameters", expectedName)
	}
	if len(function.Type.Results.List) != 1 ||
		len(function.Type.Results.List[0].Names) != 0 ||
		!isInt(function.Type.Results.List[0].Type) {
		return fmt.Errorf("func %s must return exactly one int", expectedName)
	}
	if function.Body == nil || len(function.Body.List) != 1 {
		return fmt.Errorf("func %s must contain only one return statement", expectedName)
	}
	ret, ok := function.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return fmt.Errorf("func %s must return one expression", expectedName)
	}
	sum, ok := ret.Results[0].(*ast.BinaryExpr)
	if !ok || sum.Op != token.ADD {
		return fmt.Errorf("func %s must return the sum of its parameters", expectedName)
	}
	first := function.Type.Params.List[0].Names[0].Name
	second := function.Type.Params.List[0].Names[1].Name
	left, leftOK := sum.X.(*ast.Ident)
	right, rightOK := sum.Y.(*ast.Ident)
	if !leftOK || !rightOK ||
		!((left.Name == first && right.Name == second) ||
			(left.Name == second && right.Name == first)) {
		return fmt.Errorf("func %s must add its two parameters", expectedName)
	}
	return nil
}

func isInt(expression ast.Expr) bool {
	identifier, ok := expression.(*ast.Ident)
	return ok && identifier.Name == "int"
}

 // ParseCodeJSON extracts the sole code field from Ollama's constrained JSON response.
func ParseCodeJSON(output string) (string, error) {
	var envelope struct {
		Code string `json:"code"`
	}
	decoder := json.NewDecoder(strings.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&envelope); err != nil {
		return "", fmt.Errorf("decode code response JSON: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return "", fmt.Errorf("code response must contain exactly one JSON value")
		}
		return "", fmt.Errorf("decode trailing code response data: %w", err)
	}
	if strings.TrimSpace(envelope.Code) == "" {
		return "", fmt.Errorf("code response must contain a non-empty code field")
	}
	return envelope.Code, nil
}
