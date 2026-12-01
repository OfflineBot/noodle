package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// MoodleAccount is the stored Moodle connection. PasswordEnc stays encrypted
// here; nothing outside service/moodle ever decrypts it. Username is the Moodle
// login name, which is not an email address at every university.
type MoodleAccount struct {
	BaseURL     string `json:"base_url"`
	Username    string `json:"username"`
	PasswordEnc string `json:"-"`
	Token       string `json:"-"`
	LastError   string `json:"last_error"`
	UpdatedAt   string `json:"updated_at"`
}

func GetMoodleAccount(db *sql.DB) (MoodleAccount, error) {
	var a MoodleAccount
	err := db.QueryRow(`SELECT base_url, username, password_enc, token, last_error, updated_at
		FROM moodle_account WHERE id = 1`).
		Scan(&a.BaseURL, &a.Username, &a.PasswordEnc, &a.Token, &a.LastError, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return a, ErrNotFound
	}
	if err != nil {
		return a, fmt.Errorf("get moodle account: %w", err)
	}
	return a, nil
}

func SaveMoodleAccount(db *sql.DB, a MoodleAccount) error {
	_, err := db.Exec(`INSERT INTO moodle_account (id, base_url, username, password_enc, token, last_error)
		VALUES (1, ?, ?, ?, ?, '')
		ON CONFLICT (id) DO UPDATE SET
			base_url = excluded.base_url,
			username = excluded.username,
			password_enc = excluded.password_enc,
			token = excluded.token,
			last_error = '',
			updated_at = datetime('now')`,
		a.BaseURL, a.Username, a.PasswordEnc, a.Token)
	if err != nil {
		return fmt.Errorf("save moodle account: %w", err)
	}
	return nil
}

func SaveMoodleToken(db *sql.DB, token string) error {
	_, err := db.Exec(`UPDATE moodle_account SET token = ?, last_error = '', updated_at = datetime('now')
		WHERE id = 1`, token)
	if err != nil {
		return fmt.Errorf("save moodle token: %w", err)
	}
	return nil
}

func SaveMoodleError(db *sql.DB, message string) error {
	_, err := db.Exec(`UPDATE moodle_account SET last_error = ?, updated_at = datetime('now')
		WHERE id = 1`, message)
	if err != nil {
		return fmt.Errorf("save moodle error: %w", err)
	}
	return nil
}

func DeleteMoodleAccount(db *sql.DB) error {
	if _, err := db.Exec(`DELETE FROM moodle_account WHERE id = 1`); err != nil {
		return fmt.Errorf("delete moodle account: %w", err)
	}
	return nil
}
