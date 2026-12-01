package main

import "testing"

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
