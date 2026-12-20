package main

import (
	"strings"
	"testing"
)

// Accepted values: strict UTC spellings and fixed-offset IANA zones.
func TestResolveTimezoneAccepted(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"Asia/Phnom_Penh", 25200},
		{"UTC", 0},
		{"UTC+7", 25200},
		{"UTC+07:00", 25200},
		{"UTC-5", -18000},
		{"UTC+5:30", 19800},
		{"UTC-12", -43200},
		{"UTC+14", 50400},
		{"UTC+14:00", 50400},
		{"UTC-12:00", -43200},
	}
	for _, tc := range cases {
		got, err := resolveTimezone(tc.in)
		if err != nil {
			t.Errorf("resolveTimezone(%q): unexpected error %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("resolveTimezone(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// Rejected values: empty, Local, DST-observing zones, unknown zones, and
// malformed / out-of-range UTC spellings.
func TestResolveTimezoneRejected(t *testing.T) {
	cases := []string{
		"",
		"Local",
		"local",
		"America/New_York",
		"Europe/Berlin",
		"Mars/Olympus",
		"UTC+15",
		"UTC-13:00",
		"UTC+14:01",
		"UTC+7:99",
		"utc+7",
		"+07:00",
		"UTC 7",
		"UTC+7:",
		"UTC:+7",
	}
	for _, tc := range cases {
		if _, err := resolveTimezone(tc); err == nil {
			t.Errorf("resolveTimezone(%q): expected error, got nil", tc)
		}
	}
}

// The DST-observing zone rejection must name the zone, not just fail.
func TestResolveTimezoneDSTErrorNamesZone(t *testing.T) {
	_, err := resolveTimezone("America/New_York")
	if err == nil {
		t.Fatal("expected error for DST-observing zone")
	}
	if !strings.Contains(err.Error(), "America/New_York") {
		t.Errorf("expected error to name the zone, got: %v", err)
	}
}

// The flag default is Asia/Phnom_Penh, which resolves to +25200.
func TestParseArgsDefaultTimezone(t *testing.T) {
	opts, err := parseArgs([]string{
		"-token", "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ",
		"-chat-id", "555123",
	})
	if err != nil {
		t.Fatalf("expected default timezone to be valid, got: %v", err)
	}
	if opts.timezone != "Asia/Phnom_Penh" {
		t.Errorf("default -timezone = %q, want Asia/Phnom_Penh", opts.timezone)
	}
	got, err := resolveTimezone(opts.timezone)
	if err != nil {
		t.Fatalf("resolveTimezone(default): %v", err)
	}
	if got != 25200 {
		t.Errorf("default offset = %d, want 25200", got)
	}
}

// An explicitly empty value is invalid, not "disabled".
func TestParseArgsEmptyTimezoneFails(t *testing.T) {
	_, err := parseArgs([]string{
		"-token", "123456:ABC-DEF1234ghIkl-zyx57W2P1s7tQ",
		"-chat-id", "555123",
		"-timezone", "",
	})
	if err == nil {
		t.Fatal("expected empty -timezone to fail")
	}
	if !strings.Contains(err.Error(), "timezone") {
		t.Errorf("expected error to name -timezone, got: %v", err)
	}
}
