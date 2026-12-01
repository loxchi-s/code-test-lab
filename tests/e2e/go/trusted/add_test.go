package trusted

import (
  "testing"
  "example.test/candidate"
)

func TestAddContract(t *testing.T) {
  cases := []struct{name string; a, b, want int}{
    {"positive", 1, 2, 3}, {"zero", 0, 0, 0},
    {"cancel", -1, 1, 0}, {"negative", -5, -3, -8},
  }
  for _, tc := range cases {
    t.Run(tc.name, func(t *testing.T) {
      if got := candidate.Add(tc.a, tc.b); got != tc.want {
        t.Fatalf("Add(%d,%d) = %d; want %d", tc.a, tc.b, got, tc.want)
      }
    })
  }
}
