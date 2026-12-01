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

// tokenAuth guards the API: reading is open, changing anything needs either the
// token, which is what agents use, or the session the website password opens.
func tokenAuth(cfg config.Config) fiber.Handler {
	session := sessionToken(hash(cfg.FrontendPassword))
	return func(c *fiber.Ctx) error {
		token := strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
		if token == "" {
			token = c.Cookies(sessionCookie)
		}
		if token != "" {
			if sameSecret(token, cfg.Token) || sameSecret(token, session) {
				c.Locals(api.FullAccess, true)
				return c.Next()
			}
			// A credential that is present but wrong - a session from before
			// the password changed, say - is reported even on a read, so a
			// frontend asks again instead of carrying it around.
			return fiber.NewError(fiber.StatusUnauthorized, "invalid token or session")
		}
		if c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead {
			return c.Next()
		}
		return fiber.NewError(fiber.StatusUnauthorized, "password or token required")
	}
}
