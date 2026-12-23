// Package schedule is when the scheduled check runs a drift check: the
// schedule setting's values, and whether a check is due on an hourly tick.
package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Default is the schedule with no schedule setting.
const Default = "every 4h"

// slack is how much short of its period an every schedule's check is still
// due: launchd fires the tick a few seconds after the hour, and a check takes
// a while, so the last check's time drifts past the hour it ran on.
const slack = 10 * time.Minute

// Schedule is every <hours>h, or daily <hour> with daily set.
type Schedule struct {
	daily bool
	hours int
	hour  int
}

// Parse reads a schedule value: every <N>h, N from 1 to 24, or daily <H>, H
// from 0 to 23.
func Parse(value string) (Schedule, error) {
	words := strings.Fields(value)
	if len(words) != 2 {
		return Schedule{}, fmt.Errorf("a schedule is every <N>h or daily <H>")
	}
	switch words[0] {
	case "every":
		n, ok := number(strings.TrimSuffix(words[1], "h"))
		if !strings.HasSuffix(words[1], "h") || !ok || n < 1 || n > 24 {
			return Schedule{}, fmt.Errorf("every takes <N>h, N from 1 to 24")
		}
		return Schedule{hours: n}, nil
	case "daily":
		h, ok := number(words[1])
		if !ok || h > 23 {
			return Schedule{}, fmt.Errorf("daily takes an hour from 0 to 23")
		}
		return Schedule{daily: true, hour: h}, nil
	}
	return Schedule{}, fmt.Errorf("a schedule is every <N>h or daily <H>")
}

// number reads a whole number written with digits alone.
func number(s string) (int, bool) {
	if s == "" || len(s) > 2 || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func (s Schedule) String() string {
	if s.daily {
		return fmt.Sprintf("daily %d", s.hour)
	}
	return fmt.Sprintf("every %dh", s.hours)
}

// Due reports whether a check is due at now, the last having run at last. A
// zero last, as for no record of one, or one later than now is due. Whether
// it is due rests on the last check alone, never on how many ticks passed
// since, so a tick after any length of sleep runs one check.
func (s Schedule) Due(last, now time.Time) bool {
	if last.IsZero() || last.After(now) {
		return true
	}
	if !s.daily {
		return now.Sub(last) >= time.Duration(s.hours)*time.Hour-slack
	}
	local := now.Local()
	recent := time.Date(local.Year(), local.Month(), local.Day(), s.hour, 0, 0, 0, time.Local)
	if recent.After(now) {
		recent = time.Date(local.Year(), local.Month(), local.Day()-1, s.hour, 0, 0, 0, time.Local)
	}
	return recent.After(last)
}

// Soon is the least time after a check that the next is overdue.
const Soon = 2 * time.Hour

// Overdue returns when, after a check that ended at ended, the next is overdue:
// two of the schedule's periods later, by when what runs the checks has missed
// one.
func (s Schedule) Overdue(ended time.Time) time.Time {
	period := 24 * time.Hour
	if !s.daily {
		period = time.Duration(s.hours) * time.Hour
	}
	return ended.Add(max(2*period, Soon))
}
