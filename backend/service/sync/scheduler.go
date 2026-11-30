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

const settingInterval = "sync_interval_minutes"

// Interval returns the interval set at runtime, or the configured default.
func (s *Service) Interval(fallback time.Duration) time.Duration {
	value, err := store.GetSetting(s.db, settingInterval)
	if err != nil {
		return fallback
	}
	minutes, err := strconv.Atoi(value)
	if err != nil || minutes < 1 {
		return fallback
	}
	return time.Duration(minutes) * time.Minute
}

// SetInterval stores a new interval and lets the scheduler pick it up at once.
func (s *Service) SetInterval(minutes int) error {
	if minutes < 1 {
		return errors.New("interval must be at least 1 minute")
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

// StartScheduler syncs in the background until ctx is cancelled.
func (s *Service) StartScheduler(ctx context.Context, fallback time.Duration) {
	go func() {
		for {
			interval := s.Interval(fallback)
			timer := time.NewTimer(interval)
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
}

func (s *Service) Status(fallback time.Duration) (Status, error) {
	status := Status{
		Running:  s.Running(),
		Step:     s.Step(),
		Interval: int(s.Interval(fallback).Minutes()),
	}
	run, ok, err := s.LastRun()
	if err != nil {
		return status, err
	}
	if ok {
		status.LastRun = &run
	}
	return status, nil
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
