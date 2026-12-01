package routes

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/store"
)

// countVisits keeps a rough tally of who looks at this: one row per day and
// visitor, where a visitor is a hash of the address salted with the token.
// The address itself is never stored, so the number says how many without
// saying who.
//
// The calls a page makes by itself are left out - the status it polls and the
// session it checks - because they would drown the number of real visits.
func countVisits(db *sql.DB, token string) fiber.Handler {
	skip := []string{"/api/sync", "/api/session", "/api/stats", "/healthz"}
	return func(c *fiber.Ctx) error {
		if c.Method() != fiber.MethodGet && c.Method() != fiber.MethodHead {
			return c.Next()
		}
		for _, path := range skip {
			if strings.HasPrefix(c.Path(), path) {
				return c.Next()
			}
		}
		store.CountVisit(db, visitor(c, token))
		return c.Next()
	}
}

func visitor(c *fiber.Ctx, salt string) string {
	address := c.Get("CF-Connecting-IP")
	if address == "" {
		address = c.IP()
	}
	sum := sha256.Sum256([]byte(salt + "/visitor/" + address))
	return hex.EncodeToString(sum[:8])
}
