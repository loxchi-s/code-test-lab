package classifier

import "testing"

func TestFingerprintNormalizesVolatileLocations(t *testing.T) {
	pythonA := Fingerprint(`Traceback: File "app.py", line 42, in run: boom`)
	pythonB := Fingerprint(`Traceback: File "app.py", line 99, in run: boom`)
	if pythonA != pythonB {
		t.Fatalf("Python line-only variation changed fingerprint: %s != %s", pythonA, pythonB)
	}
	goA := Fingerprint("internal/main.go:42:15: undefined: missing")
	goB := Fingerprint("internal/main.go:99:3: undefined: missing")
	if goA != goB {
		t.Fatalf("Go position-only variation changed fingerprint: %s != %s", goA, goB)
	}
}

func TestFingerprintPreservesDistinctErrors(t *testing.T) {
	a := Fingerprint("undefined: missingSymbol")
	b := Fingerprint("undefined: otherSymbol")
	if a == b {
		t.Fatal("distinct identifiers must not collide by normalization")
	}
}

func TestFingerprintIsSHA256Hex(t *testing.T) {
	if got := Fingerprint("failure"); len(got) != 64 {
		t.Fatalf("expected 64 hex characters, got %d", len(got))
	}
}

func TestFingerprintPreservesIdentifierCase(t *testing.T) {
	upper := Fingerprint("undefined: UserID")
	mixed := Fingerprint("undefined: UserId")
	if upper == mixed {
		t.Fatal("identifiers differing by case must not share a fingerprint")
	}
}
