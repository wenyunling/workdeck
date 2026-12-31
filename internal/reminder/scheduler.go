package reminder

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"tempodesk/internal/dateutil"
	"tempodesk/internal/holiday"
	"tempodesk/internal/types"
)

type Decision struct {
	ShouldNotify     bool
	Reason           string
	SlotKey          string
	RemainingSeconds int
}

func EvaluateSlot(settings types.TempoSettings, now time.Time, notified map[string]struct{}) (matched bool, slotKey, reason string) {
	if !settings.ReminderEnabled {
		return false, "", "reminder_disabled"
	}
	today := dateutil.TodayLocalDate(now)
	if settings.WorkdaysOnly && !holiday.IsWorkday(today) {
		return false, "", "non_workday_skipped"
	}
	hhmm := dateutil.FormatLocalTime(now)
	found := false
	for _, t := range settings.ReminderTimes {
		if t == hhmm {
			found = true
			break
		}
	}
	if !found {
		return false, "", "time_not_matched"
	}
	key := today + "|" + hhmm
	if _, exists := notified[key]; exists {
		return false, "", "already_notified"
	}
	return true, key, "slot_matched"
}

func RunCheck(
	settings types.TempoSettings,
	now time.Time,
	notified map[string]struct{},
	fetchTodaySeconds func() (int, error),
	notify func(title, body string),
) Decision {
	matched, slotKey, reason := EvaluateSlot(settings, now, notified)
	if !matched {
		return Decision{ShouldNotify: false, Reason: reason}
	}
	notified[slotKey] = struct{}{}

	targetSeconds := int(settings.DailyTargetHours * 3600)
	todaySeconds, err := fetchTodaySeconds()
	if err != nil {
		return Decision{ShouldNotify: false, Reason: "fetch_error", SlotKey: slotKey}
	}
	if todaySeconds >= targetSeconds {
		return Decision{ShouldNotify: false, Reason: "target_already_met", SlotKey: slotKey}
	}
	remaining := targetSeconds - todaySeconds
	if notify != nil {
		notify(
			"Workdeck · 今日工时未填满",
			fmt.Sprintf("今日已记录 %s / %s，还差 %s，点击前往补录。",
				dateutil.FormatHoursFixed(todaySeconds),
				dateutil.FormatHoursFixed(targetSeconds),
				dateutil.FormatHoursFixed(remaining),
			),
		)
	}
	return Decision{
		ShouldNotify:     true,
		Reason:           "notified",
		SlotKey:          slotKey,
		RemainingSeconds: remaining,
	}
}

type Scheduler struct {
	mu           sync.Mutex
	getSettings  func() types.TempoSettings
	fetchToday   func() (int, error)
	notify       func(title, body string)
	notified     map[string]struct{}
	stopCh       chan struct{}
	running      bool
}

func NewScheduler(
	getSettings func() types.TempoSettings,
	fetchToday func() (int, error),
	notify func(title, body string),
) *Scheduler {
	return &Scheduler{
		getSettings: getSettings,
		fetchToday:  fetchToday,
		notify:      notify,
		notified:    make(map[string]struct{}),
	}
}

func (s *Scheduler) Start() {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return
	}
	s.running = true
	s.stopCh = make(chan struct{})
	ch := s.stopCh
	s.mu.Unlock()

	go func() {
		s.Tick(time.Now())
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.Tick(time.Now())
			case <-ch:
				return
			}
		}
	}()
}

func (s *Scheduler) Tick(now time.Time) Decision {
	s.mu.Lock()
	defer s.mu.Unlock()
	prefix := dateutil.TodayLocalDate(now) + "|"
	for k := range s.notified {
		if !strings.HasPrefix(k, prefix) {
			delete(s.notified, k)
		}
	}
	return RunCheck(s.getSettings(), now, s.notified, s.fetchToday, s.notify)
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running {
		return
	}
	close(s.stopCh)
	s.running = false
}
