package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// User is a name and one markdown document: what holds for this person and not
// for everyone. There is no password; writing is guarded like everything else.
type User struct {
	Username  string `json:"username"`
	Markdown  string `json:"markdown"`
	Chars     int    `json:"chars"`
	UpdatedAt string `json:"updated_at"`
}

// CleanUsername asks for no particular shape - letters, spaces, dots, anything -
// and only refuses what would break the url a name sits in. Names are compared
// without case and reach the database as parameters, never as text in a query,
// so there is nothing to inject with one.
func CleanUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return "", errors.New("username must not be empty")
	}
	if len(username) > 60 {
		return "", errors.New("username is too long")
	}
	for _, r := range username {
		if r == '/' || unicode.IsControl(r) {
			return "", errors.New("username must not contain a slash or a control character")
		}
	}
	return username, nil
}

func ListUsers(db *sql.DB) ([]User, error) {
	rows, err := db.Query(`SELECT username, length(markdown), updated_at FROM users
		ORDER BY username`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.Username, &u.Chars, &u.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func GetUser(db *sql.DB, username string) (User, error) {
	var u User
	err := db.QueryRow(`SELECT username, markdown, length(markdown), updated_at FROM users
		WHERE username = ?`, username).
		Scan(&u.Username, &u.Markdown, &u.Chars, &u.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	if err != nil {
		return u, fmt.Errorf("get user %q: %w", username, err)
	}
	return u, nil
}

// SetUser writes a user's document and creates the user on the way, so there is
// nothing to set up first. The spelling of an existing name is kept.
func SetUser(db *sql.DB, username, markdown string) (User, error) {
	username, err := CleanUsername(username)
	if err != nil {
		return User{}, err
	}
	_, err = db.Exec(`INSERT INTO users (username, markdown) VALUES (?, ?)
		ON CONFLICT (username) DO UPDATE SET
			markdown = excluded.markdown,
			updated_at = datetime('now')`, username, markdown)
	if err != nil {
		return User{}, fmt.Errorf("write user %q: %w", username, err)
	}
	return GetUser(db, username)
}

func DeleteUser(db *sql.DB, username string) error {
	res, err := db.Exec(`DELETE FROM users WHERE username = ?`, username)
	if err != nil {
		return fmt.Errorf("delete user %q: %w", username, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
