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
	if !strings.Contains(got.Text, "main.go:42:15: undefined: missing") || !strings.Contains(got.Text, "exit status 1") {
		t.Fatalf("relevant evidence was lost: %q", got.Text)
	}
	if strings.Contains(got.Text, "Run tests") {
		t.Fatalf("GitHub group heading was retained: %q", got.Text)
	}
	if strings.Contains(got.Text, "\x1b") || strings.Contains(got.Text, "2026-11-30T") || strings.Contains(got.Text, "##[") {
		t.Fatalf("presentation noise remains: %q", got.Text)
	}
	if got.Truncated || got.DroppedLines != 0 || got.RetainedLines != 2 {
		t.Fatalf("unexpected cleanup metadata: %+v", got)
	}
}

func TestCleanReportsDroppedLines(t *testing.T) {
	got, err := Clean("one\ntwo\nthree\nfour", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "three\nfour" {
		t.Fatalf("got %q", got.Text)
	}
	if !got.Truncated || got.DroppedLines != 2 || got.RetainedLines != 2 {
		t.Fatalf("truncation metadata is incomplete: %+v", got)
	}
}

func TestCleanRejectsInvalidLimit(t *testing.T) {
	if _, err := Clean("log", 0); err == nil {
		t.Fatal("expected invalid limit error")
	}
}

func TestCleanPreservesErrorContainingNoisePhrase(t *testing.T) {
	got, err := Clean("could not complete job transaction: database locked", 25)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Text, "could not complete job transaction") {
		t.Fatalf("meaningful error was discarded: %q", got.Text)
	}
}

func TestCleanRemovesOnlyRecognizedJobStepPrefix(t *testing.T) {
	got, err := Clean("Build and test\tRun unit tests\tmain.go:42: undefined: missing", 25)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "[job: Build and test] [step: Run unit tests] main.go:42: undefined: missing" {
		t.Fatalf("unexpected normalized log: %q", got.Text)
	}
}

func TestCleanRejectsOversizedInput(t *testing.T) {
	input := strings.Repeat("x", maxLogBytes+1)
	if _, err := Clean(input, 25); err == nil {
		t.Fatal("expected oversized log to be rejected")
	}
}

func TestCleanRejectsExcessiveLineLimit(t *testing.T) {
	if _, err := Clean("log", maxRetainedLines+1); err == nil {
		t.Fatal("expected excessive limit error")
	}
}

func TestCleanDropsBothGitHubGroupMarkers(t *testing.T) {
	input := "##[group]Build\nuseful evidence\n##[endgroup]\n"
	got, err := Clean(input, 25)
	if err != nil {
		t.Fatal(err)
	}
	if got.Text != "useful evidence" {
		t.Fatalf("expected only evidence, got %q", got.Text)
	}
}
