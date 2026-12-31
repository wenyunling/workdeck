package holiday

import (
	"testing"

	"tempodesk/internal/dateutil"
)

func TestNewYear2027AndWeekCount(t *testing.T) {
	info := Inspect("2027-01-01")
	if info.IsWorkday || !info.IsHoliday || info.HolidayName != "元旦" {
		t.Fatalf("expected 2027-01-01 to be 元旦 holiday, got %+v", info)
	}

	_, _, dates := dateutil.WeekBounds("2026-12-31")
	workdays := 0
	for _, d := range dates {
		if IsWorkday(d) {
			workdays++
		}
	}
	if workdays != 4 {
		t.Fatalf("expected 2026-12-28..2027-01-03 to have 4 workdays, got %d", workdays)
	}
}

func TestMakeupWorkdaysAndOrdinaryDays(t *testing.T) {
	makeup := Inspect("2027-01-31")
	if !makeup.IsWorkday || !makeup.IsMakeupWorkday || makeup.IsHoliday {
		t.Fatalf("expected 2027-01-31 (Sun) to be makeup workday, got %+v", makeup)
	}
	makeup2026 := Inspect("2026-01-04")
	if !makeup2026.IsWorkday || !makeup2026.IsMakeupWorkday {
		t.Fatalf("expected 2026-01-04 (Sun) to be makeup workday, got %+v", makeup2026)
	}
	normalThu := Inspect("2026-12-31")
	if !normalThu.IsWorkday || normalThu.IsHoliday || normalThu.IsMakeupWorkday {
		t.Fatalf("expected 2026-12-31 to be normal workday, got %+v", normalThu)
	}
	normalSat := Inspect("2026-12-26")
	if normalSat.IsWorkday || normalSat.IsHoliday || normalSat.IsMakeupWorkday {
		t.Fatalf("expected 2026-12-26 to be normal weekend, got %+v", normalSat)
	}
}
