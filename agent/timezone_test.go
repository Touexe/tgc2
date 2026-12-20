package main

import (
	"strings"
	"testing"
	"time"
)

// Spec: valid baked offsets parse, including negative values and range
// boundaries; empty (not built by the builder), non-integer and out-of-range
// values fail loudly.
func TestParseTargetOffset(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		want    int
		wantErr bool
	}{
		{"positive offset", "25200", 25200, false},
		{"negative offset", "-18000", -18000, false},
		{"half-hour offset", "19800", 19800, false},
		{"lower boundary", "-43200", -43200, false},
		{"upper boundary", "50400", 50400, false},
		{"zero offset", "0", 0, false},
		{"missing (not built by builder)", "", 0, true},
		{"non-integer", "abc", 0, true},
		{"float", "25.5", 0, true},
		{"below lower boundary", "-43201", 0, true},
		{"above upper boundary", "50401", 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseTargetOffset(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.raw)
				}
				if !strings.Contains(err.Error(), "offset") {
					t.Errorf("error should name the timezone offset, got: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for %q: %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("parseTargetOffset(%q) = %d, want %d", tc.raw, got, tc.want)
			}
		})
	}
}

// Spec: the gate matches and mismatches on UTC offset only, with negative
// offsets, boundaries, and same-offset different-zone times.
func TestTimezoneAllows(t *testing.T) {
	phnomPenh := time.FixedZone("Asia/Phnom_Penh", 25200)
	bangkok := time.FixedZone("Asia/Bangkok", 25200)
	utcMinus5 := time.FixedZone("UTC-05:00", -18000)
	utcMinus12 := time.FixedZone("UTC-12:00", -43200)
	utcPlus14 := time.FixedZone("UTC+14:00", 50400)

	cases := []struct {
		name   string
		now    time.Time
		target int
		want   bool
	}{
		{"matching offset passes", time.Date(2026, 6, 1, 12, 0, 0, 0, phnomPenh), 25200, true},
		{"same offset different zone passes", time.Date(2026, 6, 1, 12, 0, 0, 0, bangkok), 25200, true},
		{"mismatched offset fails", time.Date(2026, 6, 1, 12, 0, 0, 0, phnomPenh), 3600, false},
		{"negative offset matches", time.Date(2026, 6, 1, 12, 0, 0, 0, utcMinus5), -18000, true},
		{"negative offset mismatches", time.Date(2026, 6, 1, 12, 0, 0, 0, utcMinus5), 25200, false},
		{"lower boundary matches", time.Date(2026, 6, 1, 12, 0, 0, 0, utcMinus12), -43200, true},
		{"upper boundary matches", time.Date(2026, 6, 1, 12, 0, 0, 0, utcPlus14), 50400, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := timezoneAllows(tc.now, tc.target); got != tc.want {
				t.Errorf("timezoneAllows(target=%d) = %v, want %v", tc.target, got, tc.want)
			}
		})
	}
}

// localUTCOffset extracts the offset from the time's own zone, not the
// host's: a fixed-zone time reports its fixed offset.
func TestLocalUTCOffsetUsesTimeZone(t *testing.T) {
	z := time.FixedZone("Asia/Phnom_Penh", 25200)
	if got := localUTCOffset(time.Date(2026, 1, 1, 0, 0, 0, 0, z)); got != 25200 {
		t.Errorf("localUTCOffset = %d, want 25200", got)
	}
}
