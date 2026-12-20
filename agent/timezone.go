package main

import (
	"fmt"
	"strconv"
	"time"
)

// Valid UTC offset extremes (design D2 of add-timezone-gate).
const (
	utcOffsetMinSeconds = -12 * 3600
	utcOffsetMaxSeconds = 14 * 3600
)

// parseTargetOffset validates the baked target UTC offset (design D2).
// Empty (binary not built by the builder), non-integer and out-of-range
// values fail loudly; there is no "disabled" state.
func parseTargetOffset(raw string) (int, error) {
	if raw == "" {
		return 0, fmt.Errorf("no target timezone offset baked in — build the agent with the builder")
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("baked timezone offset %q is not an integer", raw)
	}
	if n < utcOffsetMinSeconds || n > utcOffsetMaxSeconds {
		return 0, fmt.Errorf("baked timezone offset %d is outside -12:00..+14:00", n)
	}
	return n, nil
}

// localUTCOffset returns the machine's current local UTC offset in seconds
// east of UTC at the given instant. time.Now() is passed in production; the
// parameter exists so tests can use fixed zones and stay host-independent.
func localUTCOffset(now time.Time) int {
	_, off := now.Zone()
	return off
}

// timezoneAllows is the startup gate predicate (design D3): the agent runs
// only when the machine's current local UTC offset equals the baked target.
// Other zones with the same offset pass; the offset is evaluated for the
// actual startup instant, so local DST is handled correctly.
func timezoneAllows(now time.Time, target int) bool {
	return localUTCOffset(now) == target
}
