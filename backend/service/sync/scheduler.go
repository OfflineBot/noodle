package sync

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/OfflineBot/noodle/backend/store"
)

// MinInterval is the shortest schedule allowed. Moodle is not a feed: a run
// takes minutes, nothing changes between two of them, and the courses stay on
// someone else's server.
const MinInterval = 30 * time.Minute

const (
	settingInterval = "sync_interval_minutes"
	// settingErrorSeen holds the id of the failed run the user dismissed, so a
	// message the user has read does not stay on the page for good.
	settingErrorSeen = "sync_error_seen_run"
)

// Interval returns the interval set at runtime, or the configured default.
func (s *Service) Interval(fallback time.Duration) time.Duration {
	value, err := store.GetSetting(s.db, settingInterval)
	if err != nil {
		return fallback
	}
	minutes, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	interval := time.Duration(minutes) * time.Minute
	if interval < MinInterval {
		return MinInterval
	}
	return interval
}

// SetInterval stores a new interval and lets the scheduler pick it up at once.
func (s *Service) SetInterval(minutes int) error {
	if time.Duration(minutes)*time.Minute < MinInterval {
		return fmt.Errorf("interval must be at least %d minutes", int(MinInterval.Minutes()))
	}
	if err := store.SetSetting(s.db, settingInterval, strconv.Itoa(minutes)); err != nil {
		return err
	}
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

// dueAtStartup reports whether the last sync is older than one interval, so a
// restart does not leave the data stale for a whole interval.
func (s *Service) dueAtStartup(interval time.Duration) bool {
	if s.Ready() != nil {
		return false
	}
	run, ok, err := s.LastRun()
	if err != nil {
		return false
	}
	if !ok {
		return true
	}
	started, err := time.Parse(time.DateTime, run.StartedAt)
	if err != nil {
		return false
	}
	return time.Since(started.UTC()) >= interval
}

// DismissError hides the message of the last failed run.
func (s *Service) DismissError() error {
	run, ok, err := s.LastRun()
	if err != nil || !ok {
		return err
	}
	return store.SetSetting(s.db, settingErrorSeen, strconv.Itoa(run.ID))
}

func (s *Service) errorSeen() int {
	value, err := store.GetSetting(s.db, settingErrorSeen)
	if err != nil {
		return 0
	}
	id, err := strconv.Atoi(value)
	if err != nil {
		return 0
	}
	return id
}

// setNextRun records when the scheduler will fire, which the settings page
// shows as a time instead of only an interval.
func (s *Service) setNextRun(at time.Time) {
	s.mu.Lock()
	s.nextRun = at
	s.mu.Unlock()
}

// StartScheduler syncs in the background until ctx is cancelled.
func (s *Service) StartScheduler(ctx context.Context, fallback time.Duration) {
	go func() {
		if s.dueAtStartup(s.Interval(fallback)) {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Second):
			}
			if err := s.Start("scheduler"); err != nil {
				slog.Debug("startup sync not started", "reason", err)
			}
		}
	}()

	go func() {
		for {
			interval := s.Interval(fallback)
			timer := time.NewTimer(interval)
			s.setNextRun(time.Now().Add(interval))
			slog.Debug("next sync scheduled", "in", interval.String())

			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-s.wake:
				timer.Stop()
				continue
			case <-timer.C:
			}

			if err := s.Ready(); err != nil {
				slog.Debug("scheduled sync skipped", "reason", err)
				continue
			}
			if _, err := s.Run("scheduler"); err != nil && !errors.Is(err, ErrAlreadyRunning) {
				slog.Error("scheduled sync failed", "err", err)
			}
		}
	}()
}

// Status is what the frontend and the API report about the sync.
type Status struct {
	Running  bool           `json:"running"`
	Step     string         `json:"step,omitempty"`
	Interval int            `json:"interval_minutes"`
	LastRun  *store.SyncRun `json:"last_run,omitempty"`
	// NextRun is when the scheduler fires next, empty while none is scheduled.
	NextRun string `json:"next_run,omitempty"`
	// Error is the message of the last failed run until the user dismisses it.
	Error string `json:"error,omitempty"`
}

func (s *Service) Status(fallback time.Duration) (Status, error) {
	status := Status{
		Running:  s.Running(),
		Step:     s.Step(),
		Interval: int(s.Interval(fallback).Minutes()),
		NextRun:  s.NextRun(),
	}
	run, ok, err := s.LastRun()
	if err != nil {
		return status, err
	}
	if ok {
		status.LastRun = &run
		if run.Status == "error" && run.ID > s.errorSeen() {
			status.Error = run.Message
		}
	}
	return status, nil
}

// NextRun reports the scheduled time in the same shape as the stored
// timestamps, or nothing while no run is scheduled.
func (s *Service) NextRun() string {
	s.mu.Lock()
	at := s.nextRun
	s.mu.Unlock()
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.DateTime)
}

// LastRun reports the latest sync run, or false when none has happened yet.
func (s *Service) LastRun() (store.SyncRun, bool, error) {
	run, err := store.LatestSyncRun(s.db)
	if errors.Is(err, store.ErrNotFound) {
		return run, false, nil
	}
	if err != nil {
		return run, false, fmt.Errorf("last sync run: %w", err)
	}
	return run, true, nil
}
