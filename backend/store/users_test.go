package store

import (
	"errors"
	"strings"
	"testing"
)

// One document per person, created by writing it, matched without case.
func TestUserDocumentRoundTrip(t *testing.T) {
	db := testDB(t)

	user, err := SetUser(db, "  Leon  ", "# Semester 3\n- Transaktionen sitzen nicht")
	if err != nil {
		t.Fatal(err)
	}
	if user.Username != "Leon" || user.Chars == 0 || user.UpdatedAt == "" {
		t.Fatalf("user = %+v", user)
	}

	// The name is matched without case, and the spelling it was created with
	// stays.
	again, err := GetUser(db, "LEON")
	if err != nil {
		t.Fatal(err)
	}
	if again.Username != "Leon" || !strings.Contains(again.Markdown, "Transaktionen") {
		t.Fatalf("user = %+v", again)
	}

	// Writing again replaces the document, and the name stays unique.
	if _, err := SetUser(db, "leon", "# Semester 3\n- Transaktionen sitzen"); err != nil {
		t.Fatal(err)
	}
	users, err := ListUsers(db)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 1 || users[0].Username != "Leon" {
		t.Fatalf("users = %+v", users)
	}
	if again, err = GetUser(db, "Leon"); err != nil || strings.Contains(again.Markdown, "nicht") {
		t.Fatalf("document not replaced: %+v %v", again, err)
	}
}

func TestUnknownUserAndDelete(t *testing.T) {
	db := testDB(t)
	if _, err := GetUser(db, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if err := DeleteUser(db, "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v", err)
	}

	if _, err := SetUser(db, "Mara", "x"); err != nil {
		t.Fatal(err)
	}
	if err := DeleteUser(db, "MARA"); err != nil {
		t.Fatal(err)
	}
	users, err := ListUsers(db)
	if err != nil || len(users) != 0 {
		t.Fatalf("users = %+v %v", users, err)
	}
}

// Any name is allowed; only what would break the url it sits in is not.
func TestUsernamesTakeAnyShapeButASlash(t *testing.T) {
	db := testDB(t)
	for _, name := range []string{"Leon", "leon.c", "Max Mustermann", "Ömer", "user-42", "🍜"} {
		if _, err := SetUser(db, name, "x"); err != nil {
			t.Errorf("%q must be allowed: %v", name, err)
		}
	}
	for _, name := range []string{"", "   ", "a/b", "line\nbreak", strings.Repeat("x", 61)} {
		if _, err := SetUser(db, name, "x"); err == nil {
			t.Errorf("%q must be refused", name)
		}
	}
}

// Names reach the database as parameters, so a name cannot carry a query.
func TestUsernameCannotInject(t *testing.T) {
	db := testDB(t)
	nasty := `Rob'); DROP TABLE users;--`
	if _, err := SetUser(db, nasty, "still here"); err != nil {
		t.Fatal(err)
	}
	user, err := GetUser(db, nasty)
	if err != nil {
		t.Fatal(err)
	}
	if user.Markdown != "still here" {
		t.Fatalf("user = %+v", user)
	}
	// The table is still there, with exactly that one row in it.
	users, err := ListUsers(db)
	if err != nil || len(users) != 1 {
		t.Fatalf("users = %+v %v", users, err)
	}
}
