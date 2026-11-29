package logcleaner

import (
	"strings"
	"testing"
)

func TestCleanRemovesPresentationNoiseAndKeepsEvidence(t *testing.T) {
	input := "\x1b[31m2026-11-30T10:00:00Z ##[error]main.go:42:15: undefined: missing\x1b[0m\n2026-11-30T10:00:01Z ##[group]Run tests\n2026-11-30T10:00:02Z ##[error]exit status 1\n"
	got, err := Clean(input, 25)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "main.go:42:15: undefined: missing") || !strings.Contains(got, "exit status 1") {
		t.Fatalf("relevant evidence was lost: %q", got)
	}
	if strings.Contains(got, "\x1b") || strings.Contains(got, "2026-11-30T") || strings.Contains(got, "##[") {
		t.Fatalf("presentation noise remains: %q", got)
	}
}

func TestCleanRetainsOnlyLastBoundedLines(t *testing.T) {
	got, err := Clean("one\ntwo\nthree\nfour", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got != "three\nfour" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanRejectsInvalidLimit(t *testing.T) {
	if _, err := Clean("log", 0); err == nil {
		t.Fatal("expected invalid limit error")
	}
}
