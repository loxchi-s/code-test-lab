package classifier

import "testing"

func TestFingerprintNormalizesVolatileLocations(t *testing.T) {
	a := Fingerprint("Traceback: File \"app.py\", line 42, in run: boom")
	b := Fingerprint("Traceback: File \"app.py\", line 99, in run: boom")
	if a != b {
		t.Fatalf("line-only variation changed fingerprint: %s != %s", a, b)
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
