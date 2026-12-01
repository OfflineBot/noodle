package routes

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
	"github.com/OfflineBot/noodle/backend/routes/api"
	"github.com/OfflineBot/noodle/backend/routes/mcp"
)

const sessionCookie = "ds_session"

func hash(s string) [32]byte { return sha256.Sum256([]byte(s)) }

func sameSecret(a, b string) bool {
	ha, hb := hash(a), hash(b)
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// tokenRole tells the MCP server which role a request acts in: reading is open
// to anyone, writing needs the token.
func tokenRole(cfg config.Config) func(string) mcp.Role {
	return func(token string) mcp.Role {
		switch {
		case token == "":
			return mcp.RoleRead
		case sameSecret(token, cfg.Token):
			return mcp.RoleWrite
		default:
			return mcp.RoleNone
		}
	}
}

// tokenAuth guards the API: reading is open, changing anything needs the token.
// It arrives as a bearer header or as the cookie POST /api/login sets, so a
// frontend works the same from this origin or from another one.
func tokenAuth(cfg config.Config) fiber.Handler {
	return func(c *fiber.Ctx) error {
		token := strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
		if token == "" {
			token = c.Cookies(sessionCookie)
		}
		if token != "" {
			if sameSecret(token, cfg.Token) {
				c.Locals(api.FullAccess, true)
				return c.Next()
			}
			// A token that is present but wrong - a session from before the
			// token changed, say - is reported even on a read, so a frontend
			// asks for it again instead of quietly carrying it around.
			return fiber.NewError(fiber.StatusUnauthorized, "invalid token")
		}
		if c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead {
			return c.Next()
		}
		return fiber.NewError(fiber.StatusUnauthorized, "token required")
	}
}
