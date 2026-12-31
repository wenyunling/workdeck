package dateutil

import (
	"fmt"
	"math"
	"time"
)

const DateLayout = "2006-01-02"

func TodayLocalDate(now ...time.Time) string {
	t := time.Now()
	if len(now) > 0 {
		t = now[0]
	}
	return t.Local().Format(DateLayout)
}

func FormatLocalTime(now time.Time) string {
	return now.Local().Format("15:04")
}

func ParseLocalDate(dateStr string) (time.Time, error) {
	t, err := time.ParseInLocation(DateLayout, dateStr, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("无效的日期格式: %s", dateStr)
	}
	// Use local noon to avoid DST edge cases.
	return time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.Local), nil
}

// IsoWeekday returns 1 (Mon) .. 7 (Sun).
func IsoWeekday(dateStr string) int {
	t, err := ParseLocalDate(dateStr)
	if err != nil {
		return 1
	}
	wd := int(t.Weekday())
	if wd == 0 {
		return 7
	}
	return wd
}

func AddDays(dateStr string, delta int) string {
	t, err := ParseLocalDate(dateStr)
	if err != nil {
		return dateStr
	}
	return t.AddDate(0, 0, delta).Format(DateLayout)
}

func WeekBounds(anchorDate string) (weekStart string, weekEnd string, dates []string) {
	t, err := ParseLocalDate(anchorDate)
	if err != nil {
		t = time.Now().Local()
		t = time.Date(t.Year(), t.Month(), t.Day(), 12, 0, 0, 0, time.Local)
	}
	wd := int(t.Weekday())
	diffToMonday := 1 - wd
	if wd == 0 {
		diffToMonday = -6
	}
	monday := t.AddDate(0, 0, diffToMonday)
	dates = make([]string, 7)
	for i := 0; i < 7; i++ {
		dates[i] = monday.AddDate(0, 0, i).Format(DateLayout)
	}
	return dates[0], dates[6], dates
}

func FormatHoursFixed(seconds int) string {
	if seconds <= 0 {
		return "0.0h"
	}
	hours := math.Round((float64(seconds)/3600.0)*10) / 10
	return fmt.Sprintf("%.1fh", hours)
}
