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

// tokenRole tells the MCP server which role a request acts in: without a token
// the reading tools, with it the writing ones as well. Either way nothing
// answers until a session unlocks the instance with the website password.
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

// tokenAuth guards the API: nothing is readable without a credential either,
// so the material is only out in the open once the website password was typed.
// What gets in is the token, which is what agents use, or the session that
// password opens.
func tokenAuth(cfg config.Config) fiber.Handler {
	session := sessionToken(hash(cfg.FrontendPassword))
	return func(c *fiber.Ctx) error {
		token := strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
		if token == "" {
			token = c.Cookies(sessionCookie)
		}
		if token == "" {
			return fiber.NewError(fiber.StatusUnauthorized, "password or token required")
		}
		if sameSecret(token, cfg.Token) || sameSecret(token, session) {
			c.Locals(api.FullAccess, true)
			return c.Next()
		}
		// A credential that is present but wrong - a session from before the
		// password changed, say - is reported as well, so a frontend asks again
		// instead of carrying it around.
		return fiber.NewError(fiber.StatusUnauthorized, "invalid token or session")
	}
}
