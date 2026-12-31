package dateutil

import "testing"

func TestWeekBoundsAndWeekday(t *testing.T) {
	start, end, dates := WeekBounds("2026-12-30")
	if start != "2026-12-28" || end != "2027-01-03" || len(dates) != 7 {
		t.Fatalf("unexpected bounds for Wed: %s .. %s (%d)", start, end, len(dates))
	}
	start, end, _ = WeekBounds("2027-01-03")
	if start != "2026-12-28" || end != "2027-01-03" {
		t.Fatalf("unexpected bounds for Sun: %s .. %s", start, end)
	}
	if IsoWeekday("2026-12-28") != 1 || IsoWeekday("2027-01-03") != 7 {
		t.Fatalf("unexpected IsoWeekday")
	}
	if AddDays("2026-12-28", 7) != "2027-01-04" {
		t.Fatalf("unexpected AddDays result")
	}
	if FormatHoursFixed(0) != "0.0h" || FormatHoursFixed(9000) != "2.5h" {
		t.Fatalf("unexpected FormatHoursFixed")
	}
}
