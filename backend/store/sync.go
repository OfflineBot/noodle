package store

import (
	"database/sql"
	"errors"
	"fmt"
)

type SyncRun struct {
	ID         int     `json:"id"`
	Trigger    string  `json:"trigger"`
	Status     string  `json:"status"`
	StartedAt  string  `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
	Added      int     `json:"added"`
	Updated    int     `json:"updated"`
	Deleted    int     `json:"deleted"`
	Message    string  `json:"message"`
}

func StartSyncRun(db *sql.DB, trigger string) (int, error) {
	res, err := db.Exec(`INSERT INTO sync_runs (trigger, status) VALUES (?, 'running')`, trigger)
	if err != nil {
		return 0, fmt.Errorf("start sync run: %w", err)
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func FinishSyncRun(db *sql.DB, id int, added, updated, deleted int, failure error) error {
	status, message := "ok", ""
	if failure != nil {
		status, message = "error", failure.Error()
	}
	_, err := db.Exec(`UPDATE sync_runs SET status = ?, message = ?, added = ?, updated = ?,
		deleted = ?, finished_at = datetime('now') WHERE id = ?`,
		status, message, added, updated, deleted, id)
	if err != nil {
		return fmt.Errorf("finish sync run %d: %w", id, err)
	}
	return nil
}

func LatestSyncRun(db *sql.DB) (SyncRun, error) {
	var r SyncRun
	err := db.QueryRow(`SELECT id, trigger, status, started_at, finished_at, added, updated, deleted, message
		FROM sync_runs ORDER BY id DESC LIMIT 1`).
		Scan(&r.ID, &r.Trigger, &r.Status, &r.StartedAt, &r.FinishedAt, &r.Added, &r.Updated, &r.Deleted, &r.Message)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, fmt.Errorf("latest sync run: %w", err)
	}
	return r, nil
}

func GetSetting(db *sql.DB, key string) (string, error) {
	var value string
	err := db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("get setting %q: %w", key, err)
	}
	return value, nil
}

func SetSetting(db *sql.DB, key, value string) error {
	_, err := db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, key, value)
	if err != nil {
		return fmt.Errorf("set setting %q: %w", key, err)
	}
	return nil
}
