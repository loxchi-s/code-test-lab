package resourcecontrol

import (
	"errors"
	"testing"
)

func TestLimitsValidate(t *testing.T) {
	tests := []struct {
		name   string
		limits Limits
		want   bool
	}{
		{"valid", Limits{MemoryBytes: 1, MemorySwapBytes: 0, CPUQuotaMicros: 1, CPUPeriodMicros: 100000, PidsMax: 1}, false},
		{"zero memory", Limits{MemorySwapBytes: 0, CPUQuotaMicros: 1, CPUPeriodMicros: 1, PidsMax: 1}, true},
		{"negative swap", Limits{MemoryBytes: 1, MemorySwapBytes: -1, CPUQuotaMicros: 1, CPUPeriodMicros: 1, PidsMax: 1}, true},
		{"zero CPU quota", Limits{MemoryBytes: 1, CPUQuotaMicros: 0, CPUPeriodMicros: 1, PidsMax: 1}, true},
		{"zero CPU period", Limits{MemoryBytes: 1, CPUQuotaMicros: 1, CPUPeriodMicros: 0, PidsMax: 1}, true},
		{"zero pids", Limits{MemoryBytes: 1, CPUQuotaMicros: 1, CPUPeriodMicros: 1}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.limits.Validate()
			if tt.want && !errors.Is(err, ErrInvalidLimits) {
				t.Fatalf("Validate() error = %v, want ErrInvalidLimits", err)
			}
			if !tt.want && err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
		})
	}
}
