package main

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/loxchi-s/code-test-lab/tools/ollama-autopatcher/internal/ollama"
)

func TestValidModelDigest(t *testing.T) {
	for _, tc := range []struct {
		name  string
		value string
		valid bool
	}{
		{name: "sha256", value: "d7372fd828518a4d38b1eb196c673c31a85f2ed302b3d1e406c4c2d1b64a0668", valid: true},
		{name: "uppercase hexadecimal", value: "D7372FD828518A4D38B1EB196C673C31A85F2ED302B3D1E406C4C2D1B64A0668", valid: true},
		{name: "empty", value: "", valid: false},
		{name: "short", value: "d7372fd8", valid: false},
		{name: "non-hexadecimal", value: "zz372fd828518a4d38b1eb196c673c31a85f2ed302b3d1e406c4c2d1b64a0668", valid: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := validModelDigest(tc.value); got != tc.valid {
				t.Fatalf("validModelDigest(%q) = %v, want %v", tc.value, got, tc.valid)
			}
		})
	}
}

func TestGenerateWithTransientRetryRetriesNetworkFailureOnce(t *testing.T) {
	calls := 0
	response, attempts, retries, err := generateWithTransientRetry(context.Background(), func() (ollama.Response, error) {
		calls++
		if calls == 1 {
			return ollama.Response{}, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
		}
		return ollama.Response{Text: "ok"}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || attempts != 2 || retries != 1 || response.Text != "ok" {
		t.Fatalf("unexpected retry result: calls=%d attempts=%d retries=%d response=%+v", calls, attempts, retries, response)
	}
}

func TestGenerateWithTransientRetryDoesNotRetryValidationFailure(t *testing.T) {
	calls := 0
	_, attempts, retries, err := generateWithTransientRetry(context.Background(), func() (ollama.Response, error) {
		calls++
		return ollama.Response{}, errors.New("output contract invalid")
	})
	if err == nil {
		t.Fatal("expected inference error")
	}
	if calls != 1 || attempts != 1 || retries != 0 {
		t.Fatalf("non-transient failure was retried: calls=%d attempts=%d retries=%d", calls, attempts, retries)
	}
}

func TestGenerateWithTransientRetryDoesNotRetryCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	_, attempts, retries, err := generateWithTransientRetry(ctx, func() (ollama.Response, error) {
		calls++
		return ollama.Response{}, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	})
	if err == nil {
		t.Fatal("expected cancellation error")
	}
	if calls != 1 || attempts != 1 || retries != 0 {
		t.Fatalf("cancelled request was retried: calls=%d attempts=%d retries=%d", calls, attempts, retries)
	}
}

func TestVerifyModelDigest(t *testing.T) {
	const digest = "d7372fd828518a4d38b1eb196c673c31a85f2ed302b3d1e406c4c2d1b64a0668"
	cases := []struct {
		name             string
		expected         string
		actual           string
		wantVerified     bool
		wantErr          bool
	}{
		{name: "verified expected digest", expected: digest, actual: digest, wantVerified: true},
		{name: "case insensitive expected digest", expected: strings.ToUpper(digest), actual: digest, wantVerified: true},
		{name: "observed but not pinned", actual: digest},
		{name: "mismatch", expected: strings.Repeat("a", 64), actual: digest, wantErr: true},
		{name: "invalid expected", expected: "not-a-digest", actual: digest, wantErr: true},
		{name: "invalid API digest", actual: "not-a-digest", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			verified, err := verifyModelDigest(tc.expected, tc.actual)
			if (err != nil) != tc.wantErr {
				t.Fatalf("verifyModelDigest() error = %v, wantErr %v", err, tc.wantErr)
			}
			if verified != tc.wantVerified {
				t.Fatalf("verifyModelDigest() verified = %v, want %v", verified, tc.wantVerified)
			}
		})
	}
}
