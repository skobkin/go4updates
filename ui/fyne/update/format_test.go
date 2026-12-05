package update

import (
	"testing"
	"time"
)

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		n    int64
		want string
	}{
		{0, "0 B"},
		{999, "999 B"},
		{1000, "1 kB"},
		{5_200_000, "5.2 MB"},
		{64_000_000, "64 MB"},
		{2_500_000_000, "2.5 GB"},
		{999_999, "1 MB"},
	}

	for _, tt := range tests {
		if got := formatBytes(tt.n); got != tt.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tt.n, got, tt.want)
		}
	}
}

func TestFormatByteProgressSharesTheUnitOfTheTotal(t *testing.T) {
	if got, want := formatByteProgress(43_500_000, 64_000_000), "43.5 / 64 MB"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}

	if got, want := formatByteProgress(500_000, 64_000_000), "0.5 / 64 MB"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "0s"},
		{8 * time.Second, "8s"},
		{65 * time.Second, "1m 05s"},
		{time.Hour + 2*time.Minute + 3*time.Second, "1h 02m"},
	}

	for _, tt := range tests {
		if got := formatDuration(tt.d); got != tt.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestSpeedMeterSmoothsAndDecays(t *testing.T) {
	start := time.Unix(0, 0)

	var meter speedMeter

	meter.start(start)

	meter.sample(1_000_000, start.Add(time.Second))

	if got := meter.rate(); got != 1_000_000 {
		t.Fatalf("first sample rate = %v, want 1e6", got)
	}

	// Samples closer than the minimum interval are ignored.
	meter.sample(9_000_000, start.Add(time.Second+100*time.Millisecond))

	if got := meter.rate(); got != 1_000_000 {
		t.Fatalf("rate after a too-close sample = %v, want 1e6", got)
	}

	// 3 MB in the next second: 0.3*3e6 + 0.7*1e6.
	meter.sample(4_000_000, start.Add(2*time.Second))

	if got := meter.rate(); got < 1_599_999 || got > 1_600_001 {
		t.Fatalf("smoothed rate = %v, want 1.6e6", got)
	}

	// A stalled transfer decays towards zero and reaches it.
	for i := 3; i < 60; i++ {
		meter.sample(4_000_000, start.Add(time.Duration(i)*time.Second))
	}

	if got := meter.rate(); got != 0 {
		t.Fatalf("rate after a long stall = %v, want 0", got)
	}
}
