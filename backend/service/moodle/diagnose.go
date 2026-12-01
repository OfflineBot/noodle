package moodle

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/OfflineBot/noodle/backend/store"
)

// Check is one step of the connection test the settings page shows, so a failed
// sync says which part is wrong instead of only that it failed.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Diagnose tests the saved connection step by step and stops at the first step
// that fails, because every later step depends on it.
func (a *Account) Diagnose() []Check {
	account, err := store.GetMoodleAccount(a.db)
	if errors.Is(err, store.ErrNotFound) {
		return []Check{{Name: "connection saved", Detail: "no username and password stored yet"}}
	}
	if err != nil {
		return []Check{{Name: "connection saved", Detail: err.Error()}}
	}
	checks := []Check{{
		Name:   "connection saved",
		OK:     true,
		Detail: account.Username + " at " + account.BaseURL,
	}}

	reachable := reach(account.BaseURL)
	checks = append(checks, reachable)
	if !reachable.OK {
		return checks
	}

	if _, _, err := a.refresh(); err != nil {
		return append(checks, Check{Name: "login", Detail: err.Error()})
	}
	return append(checks, Check{Name: "login", OK: true, Detail: "token received"})
}

// Diagnose adds a real course request to the account checks: a token can be
// valid while the account still sees no courses.
func (c *Client) Diagnose() []Check {
	checks := c.account.Diagnose()
	if len(checks) == 0 || !checks[len(checks)-1].OK {
		return checks
	}
	courses, err := c.Courses()
	if err != nil {
		return append(checks, Check{Name: "courses", Detail: err.Error()})
	}
	detail := fmt.Sprintf("%d courses", len(courses))
	if len(courses) == 1 {
		detail = "1 course"
	}
	return append(checks, Check{Name: "courses", OK: len(courses) > 0, Detail: detail})
}

// reach asks the login endpoint the library uses whether it answers at all,
// which separates a wrong url from wrong credentials.
func reach(baseURL string) Check {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(baseURL + "/login/token.php")
	if err != nil {
		return Check{Name: "site reachable", Detail: err.Error()}
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 500 {
		return Check{Name: "site reachable", Detail: resp.Status}
	}
	return Check{Name: "site reachable", OK: true, Detail: resp.Status}
}

// loginError turns what Moodle answers into a sentence that says what to do;
// the raw answer is kept, it is the only hint for anything unexpected.
func loginError(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(strings.ToLower(message), "invalid login"):
		return "Moodle rejected the username or password (login via university SSO often needs a separate Moodle password)"
	case strings.Contains(strings.ToLower(message), "request failed"):
		return "Moodle is not reachable: " + message
	case strings.Contains(strings.ToLower(message), "service"):
		return "Moodle refuses the mobile web service, which this app logs in with: " + message
	default:
		return "Moodle login failed: " + message
	}
}
