package schedule

import (
	"testing"
	"time"
)

func mustParse(t *testing.T, value string) Schedule {
	t.Helper()
	s, err := Parse(value)
	if err != nil {
		t.Fatalf("Parse(%q): %v", value, err)
	}
	return s
}

func TestParseTakesEveryAndDailyInRange(t *testing.T) {
	for value, want := range map[string]string{
		"every 1h": "every 1h", "every 24h": "every 24h", "  every   4h ": "every 4h",
		"daily 0": "daily 0", "daily 23": "daily 23", "daily 09": "daily 9",
	} {
		if got := mustParse(t, value).String(); got != want {
			t.Errorf("Parse(%q) = %q, want %q", value, got, want)
		}
	}
	if got := mustParse(t, Default).String(); got != "every 4h" {
		t.Errorf("Default = %q", got)
	}
}

func TestParseRefusesWhatIsOutOfRangeOrMalformed(t *testing.T) {
	for _, value := range []string{
		"", "every", "every 0h", "every 25h", "every 99h", "every 4", "every h", "every -1h", "every 4h30",
		"every 4h # note", "daily", "daily 24", "daily -1", "daily 9:30", "daily 9am", "hourly 1", "every 4 h",
	} {
		if _, err := Parse(value); err == nil {
			t.Errorf("Parse(%q) took it", value)
		}
	}
}

func at(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.ParseInLocation("2006-01-02 15:04:05", s, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestEveryIsDueAPeriodLessTheSlackAfterTheLastCheck(t *testing.T) {
	s := mustParse(t, "every 4h")
	last := at(t, "2026-12-05 09:00:05")
	for now, want := range map[string]bool{
		"2026-12-05 10:00:02": false,
		"2026-12-05 12:50:04": false,
		"2026-12-05 12:50:05": true,
		// The tick after a check that ran a few seconds past its hour.
		"2026-12-05 13:00:02": true,
	} {
		if got := s.Due(last, at(t, now)); got != want {
			t.Errorf("last 09:00:05, now %s: due %v, want %v", now, got, want)
		}
	}
}

func TestDailyIsDueOnceTheHourHasPassedSinceTheLastCheck(t *testing.T) {
	s := mustParse(t, "daily 9")
	for _, c := range []struct {
		last, now string
		want      bool
	}{
		{"2026-12-04 09:00:03", "2026-12-05 08:00:02", false},
		{"2026-12-04 09:00:03", "2026-12-05 09:00:02", true},
		{"2026-12-05 09:00:03", "2026-12-05 10:00:02", false},
		{"2026-12-05 09:00:03", "2026-12-06 08:00:02", false},
		{"2026-12-05 09:00:03", "2026-12-06 09:00:01", true},
		// A check before the hour, the same day.
		{"2026-12-05 08:00:03", "2026-12-05 11:00:02", true},
	} {
		if got := s.Due(at(t, c.last), at(t, c.now)); got != c.want {
			t.Errorf("last %s, now %s: due %v, want %v", c.last, c.now, got, c.want)
		}
	}
}

func TestNoLastCheckOrOneLaterThanNowIsDue(t *testing.T) {
	now := at(t, "2026-12-05 13:00:02")
	for _, value := range []string{"every 4h", "daily 9"} {
		s := mustParse(t, value)
		if !s.Due(time.Time{}, now) {
			t.Errorf("%s: no last check is not due", value)
		}
		if !s.Due(now.Add(time.Hour), now) {
			t.Errorf("%s: a last check later than now is not due", value)
		}
	}
}

func TestCatchUpRunsOneCheckAfterManyMissedPeriods(t *testing.T) {
	for _, value := range []string{"every 4h", "daily 9"} {
		s := mustParse(t, value)
		now := at(t, "2026-12-05 13:00:02")
		if !s.Due(now.Add(-72*time.Hour), now) {
			t.Errorf("%s: a check three days old is not due", value)
		}
		// The catch-up check is now the last, so the next tick has none due.
		if s.Due(now, now.Add(time.Hour)) {
			t.Errorf("%s: the tick after the catch-up is due", value)
		}
	}
}

func TestACheckIsOverdueAfterTwoPeriodsAndNeverSoonerThanTwoHours(t *testing.T) {
	ended := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for text, want := range map[string]time.Duration{"daily 9": 48 * time.Hour, "every 1h": 2 * time.Hour, "every 6h": 12 * time.Hour} {
		s, err := Parse(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if got := s.Overdue(ended).Sub(ended); got != want {
			t.Errorf("%s: %s, want %s", text, got, want)
		}
	}
}
