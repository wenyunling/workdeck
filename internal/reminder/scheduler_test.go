package reminder

import (
	"testing"
	"time"

	"tempodesk/internal/types"
)

func TestReminderLogic(t *testing.T) {
	settings := types.TempoSettings{
		DailyTargetHours: 8,
		ReminderEnabled:  true,
		ReminderTimes:    []string{"17:30"},
		WorkdaysOnly:     true,
	}

	wed := time.Date(2026, 12, 30, 17, 30, 0, 0, time.Local)
	slots := map[string]struct{}{}
	count := 0
	notify := func(_, _ string) { count++ }

	d := RunCheck(settings, wed, slots, func() (int, error) { return 19800, nil }, notify)
	if !d.ShouldNotify || d.RemainingSeconds != 9000 || count != 1 {
		t.Fatalf("expected notify with 9000 remaining, got %+v count=%d", d, count)
	}
	// Duplicate slot skipped
	d2 := RunCheck(settings, wed, slots, func() (int, error) { return 19800, nil }, notify)
	if d2.ShouldNotify || d2.Reason != "already_notified" || count != 1 {
		t.Fatalf("expected dedupe, got %+v count=%d", d2, count)
	}

	// Target met skips notification
	slots2 := map[string]struct{}{}
	d3 := RunCheck(settings, wed, slots2, func() (int, error) { return 28800, nil }, notify)
	if d3.ShouldNotify || d3.Reason != "target_already_met" || count != 1 {
		t.Fatalf("expected skip when met, got %+v count=%d", d3, count)
	}

	// Weekend skipped
	sat := time.Date(2027, 1, 2, 17, 30, 0, 0, time.Local)
	slots3 := map[string]struct{}{}
	d4 := RunCheck(settings, sat, slots3, func() (int, error) { return 0, nil }, notify)
	if d4.ShouldNotify || d4.Reason != "non_workday_skipped" || count != 1 {
		t.Fatalf("expected weekend skip, got %+v count=%d", d4, count)
	}

	// Statutory holiday on Friday (2027-01-01 元旦) skipped
	nyd := time.Date(2027, 1, 1, 17, 30, 0, 0, time.Local)
	slots4 := map[string]struct{}{}
	d5 := RunCheck(settings, nyd, slots4, func() (int, error) { return 0, nil }, notify)
	if d5.ShouldNotify || d5.Reason != "non_workday_skipped" || count != 1 {
		t.Fatalf("expected 元旦 holiday skip, got %+v count=%d", d5, count)
	}

	// Makeup workday on Sunday (2027-01-31) triggers notification
	makeup := time.Date(2027, 1, 31, 17, 30, 0, 0, time.Local)
	slots5 := map[string]struct{}{}
	d6 := RunCheck(settings, makeup, slots5, func() (int, error) { return 0, nil }, notify)
	if !d6.ShouldNotify || count != 2 {
		t.Fatalf("expected makeup workday notify, got %+v count=%d", d6, count)
	}
}
