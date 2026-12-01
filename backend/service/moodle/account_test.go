package moodle

import (
	"errors"
	"strings"
	"testing"

	lib "github.com/OfflineBot/nicht-libs/moodle"

	"github.com/OfflineBot/noodle/backend/store"
)

func testAccount(t *testing.T) *Account {
	t.Helper()
	db, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return NewAccount(db, "write-token")
}

func TestSealRoundTrip(t *testing.T) {
	s := newSealer("write-token")
	sealed, err := s.seal("secret pw")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "secret") {
		t.Fatal("the stored value must not contain the password")
	}
	plain, err := s.open(sealed)
	if err != nil {
		t.Fatal(err)
	}
	if plain != "secret pw" {
		t.Fatalf("decrypted %q", plain)
	}
	if _, err := newSealer("other-token").open(sealed); err == nil {
		t.Fatal("another key must not decrypt the password")
	}
}

func TestSaveStoresTokenAndHidesPassword(t *testing.T) {
	account := testAccount(t)
	var seenPassword string
	account.login = func(_, _, password string) (string, error) {
		seenPassword = password
		return "moodle-token", nil
	}

	if err := account.Save("https://moodle.example.de/", "me@example.de", "pw123"); err != nil {
		t.Fatal(err)
	}
	if seenPassword != "pw123" {
		t.Fatalf("login got %q", seenPassword)
	}

	status, err := account.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !status.Configured || !status.Connected {
		t.Fatalf("unexpected status %+v", status)
	}
	if status.Username != "me@example.de" || status.BaseURL != "https://moodle.example.de" {
		t.Fatalf("unexpected status %+v", status)
	}

	stored, err := store.GetMoodleAccount(account.db)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Token != "moodle-token" {
		t.Fatalf("token = %q", stored.Token)
	}
	if strings.Contains(stored.PasswordEnc, "pw123") {
		t.Fatal("the password is stored in the clear")
	}
}

func TestSaveRejectsBadLogin(t *testing.T) {
	account := testAccount(t)
	account.login = func(_, _, _ string) (string, error) { return "", errors.New("invalid login") }

	if err := account.Save("https://moodle.example.de", "me@example.de", "wrong"); err == nil {
		t.Fatal("a failed login must not be stored")
	}
	if _, err := store.GetMoodleAccount(account.db); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("nothing may be stored, got %v", err)
	}
}

func TestSaveNeedsAllFields(t *testing.T) {
	account := testAccount(t)
	account.login = func(_, _, _ string) (string, error) { return "token", nil }

	if err := account.Save("", "me@example.de", "pw"); err == nil {
		t.Fatal("base url is required")
	}
	if err := account.Save("moodle.example.de", "me@example.de", "pw"); err == nil {
		t.Fatal("base url must carry a scheme")
	}
	if err := account.Save("https://moodle.example.de", "me@example.de", ""); err == nil {
		t.Fatal("password is required")
	}
}

func TestClientRetriesWithAFreshToken(t *testing.T) {
	account := testAccount(t)
	logins := 0
	account.login = func(_, _, _ string) (string, error) {
		logins++
		return "token", nil
	}
	if err := account.Save("https://moodle.example.de", "me@example.de", "pw"); err != nil {
		t.Fatal(err)
	}

	client := NewClient(account)
	calls := 0
	err := client.call(func(_, _ string) error {
		calls++
		if calls == 1 {
			return lib.ErrAuthFailed
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want a retry", calls)
	}
	if logins != 2 {
		t.Fatalf("logins = %d, want one more after the rejected token", logins)
	}
}

func TestSessionWithoutAccount(t *testing.T) {
	account := testAccount(t)
	if _, _, err := account.session(); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("want ErrNoAccount, got %v", err)
	}
}

func TestClearRemovesEverything(t *testing.T) {
	account := testAccount(t)
	account.login = func(_, _, _ string) (string, error) { return "token", nil }
	if err := account.Save("https://moodle.example.de", "me@example.de", "pw"); err != nil {
		t.Fatal(err)
	}
	if err := account.Clear(); err != nil {
		t.Fatal(err)
	}
	status, err := account.Status()
	if err != nil {
		t.Fatal(err)
	}
	if status.Configured || status.Username != "" {
		t.Fatalf("status after clear: %+v", status)
	}
}
