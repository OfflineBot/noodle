package moodle

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	lib "github.com/OfflineBot/nicht-libs/moodle"

	"github.com/OfflineBot/noodle/backend/store"
)

// ErrNoAccount means no Moodle connection has been set up yet.
var ErrNoAccount = errors.New("no Moodle connection configured")

// Account holds the Moodle connection the user enters in the frontend. The
// password is only ever written: it is encrypted on the way into the database
// and decrypted solely to fetch a Moodle token.
type Account struct {
	db     *sql.DB
	sealer sealer

	// login is the library call, replaced in tests.
	login func(baseURL, email, password string) (string, error)

	mu sync.Mutex
}

func NewAccount(db *sql.DB, secret string) *Account {
	return &Account{
		db:     db,
		sealer: newSealer(secret),
		login: func(baseURL, email, password string) (string, error) {
			pair, err := lib.GetToken(baseURL, email, password)
			if err != nil {
				return "", err
			}
			return pair.Token, nil
		},
	}
}

// Status is what the frontend and the API may see: never the password.
type Status struct {
	Configured bool   `json:"configured"`
	BaseURL    string `json:"base_url"`
	Email      string `json:"email"`
	Connected  bool   `json:"connected"`
	LastError  string `json:"last_error,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
}

func (a *Account) Status() (Status, error) {
	account, err := store.GetMoodleAccount(a.db)
	if errors.Is(err, store.ErrNotFound) {
		return Status{}, nil
	}
	if err != nil {
		return Status{}, err
	}
	return Status{
		Configured: true,
		BaseURL:    account.BaseURL,
		Email:      account.Email,
		Connected:  account.Token != "",
		LastError:  account.LastError,
		UpdatedAt:  account.UpdatedAt,
	}, nil
}

// Save stores the connection after checking it against Moodle. The password is
// encrypted; the token it returns is kept so later syncs need no login.
func (a *Account) Save(baseURL, email, password string) error {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	email = strings.TrimSpace(email)
	if baseURL == "" || email == "" || password == "" {
		return errors.New("base url, email and password are required")
	}
	if !strings.HasPrefix(baseURL, "https://") && !strings.HasPrefix(baseURL, "http://") {
		return errors.New("base url must start with http:// or https://")
	}

	token, err := a.login(baseURL, email, password)
	if err != nil {
		return fmt.Errorf("Moodle login failed: %w", err)
	}
	encrypted, err := a.sealer.seal(password)
	if err != nil {
		return err
	}

	slog.Info("moodle connection saved", "email", email, "base_url", baseURL)
	return store.SaveMoodleAccount(a.db, store.MoodleAccount{
		BaseURL:     baseURL,
		Email:       email,
		PasswordEnc: encrypted,
		Token:       token,
	})
}

func (a *Account) Clear() error {
	slog.Info("moodle connection removed")
	return store.DeleteMoodleAccount(a.db)
}

// session returns base url and token, logging in again when the token is gone.
func (a *Account) session() (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	account, err := store.GetMoodleAccount(a.db)
	if errors.Is(err, store.ErrNotFound) {
		return "", "", ErrNoAccount
	}
	if err != nil {
		return "", "", err
	}
	if account.Token != "" {
		return account.BaseURL, account.Token, nil
	}
	return a.relogin(account)
}

// refresh forces a new token, used when Moodle rejects the stored one.
func (a *Account) refresh() (string, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	account, err := store.GetMoodleAccount(a.db)
	if errors.Is(err, store.ErrNotFound) {
		return "", "", ErrNoAccount
	}
	if err != nil {
		return "", "", err
	}
	return a.relogin(account)
}

func (a *Account) relogin(account store.MoodleAccount) (string, string, error) {
	password, err := a.sealer.open(account.PasswordEnc)
	if err != nil {
		store.SaveMoodleError(a.db, err.Error())
		return "", "", err
	}
	token, err := a.login(account.BaseURL, account.Email, password)
	if err != nil {
		message := "Moodle login failed: " + err.Error()
		store.SaveMoodleError(a.db, message)
		return "", "", errors.New(message)
	}
	if err := store.SaveMoodleToken(a.db, token); err != nil {
		return "", "", err
	}
	return account.BaseURL, token, nil
}
