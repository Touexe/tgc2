package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// utcOffsetRe accepts only the strict spellings `UTC`, `UTC±H` and
// `UTC±H:MM` (design D1). No lowercase, no whitespace, no bare `+07:00`.
var utcOffsetRe = regexp.MustCompile(`^UTC([+-])([0-9]{1,2})(:([0-9]{2}))?$`)

// utcOffsetBounds are the real-world UTC offset extremes (-12:00..+14:00).
const (
	utcOffsetMinSeconds = -12 * 3600
	utcOffsetMaxSeconds = 14 * 3600
)

// resolveTimezone maps a -timezone value to the fixed UTC offset in seconds
// that the builder bakes into the agent (design D1). It accepts either a
// strict UTC offset spelling or an IANA zone name whose UTC offset is
// constant across a three-year window spanning the build date (previous
// year through two years ahead). Empty, malformed, unknown, Local and
// DST-observing values are rejected.
func resolveTimezone(value string) (int, error) {
	if value == "" {
		return 0, fmt.Errorf("timezone value is empty")
	}
	if m := utcOffsetRe.FindStringSubmatch(value); m != nil {
		return parseUTCOffset(m)
	}
	if strings.EqualFold(value, "Local") {
		return 0, fmt.Errorf("%q is not an IANA zone name", value)
	}
	loc, err := time.LoadLocation(value)
	if err != nil {
		return 0, fmt.Errorf("unknown IANA zone %q", value)
	}
	return fixedZoneOffset(loc)
}

// parseUTCOffset converts one strict UTC offset spelling to seconds east of
// UTC, enforcing hours 0-14, minutes 00-59 and the total -12:00..+14:00
// range (design D1).
func parseUTCOffset(m []string) (int, error) {
	sign := 1
	if m[1] == "-" {
		sign = -1
	}
	hours, err := strconv.Atoi(m[2])
	if err != nil {
		return 0, fmt.Errorf("invalid hour component: %w", err)
	}
	minutes := 0
	if m[4] != "" {
		minutes, err = strconv.Atoi(m[4])
		if err != nil {
			return 0, fmt.Errorf("invalid minute component: %w", err)
		}
	}
	if minutes > 59 {
		return 0, fmt.Errorf("minute component %d is out of range", minutes)
	}
	total := sign * (hours*3600 + minutes*60)
	if total < utcOffsetMinSeconds || total > utcOffsetMaxSeconds {
		return 0, fmt.Errorf("offset %d seconds is outside -12:00..+14:00", total)
	}
	return total, nil
}

// fixedZoneOffset samples the zone's UTC offset hourly across a three-year
// window spanning the build date (previous year through two years ahead)
// and returns the single constant offset. Any changing offset (DST) is
// rejected, because only a fixed offset is baked into the agent (design D1).
func fixedZoneOffset(loc *time.Location) (int, error) {
	now := time.Now()
	start := now.AddDate(-1, 0, 0)
	end := now.AddDate(2, 0, 0)
	offset := 0
	seen := false
	for t := start; t.Before(end); t = t.Add(time.Hour) {
		_, cur := t.In(loc).Zone()
		if seen && cur != offset {
			return 0, fmt.Errorf("zone %s does not have a fixed UTC offset", loc.String())
		}
		offset = cur
		seen = true
	}
	return offset, nil
}
