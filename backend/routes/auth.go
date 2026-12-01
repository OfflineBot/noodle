package routes

import (
	"crypto/sha256"
	"crypto/subtle"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
	"github.com/OfflineBot/noodle/backend/routes/mcp"
)

const sessionCookie = "ds_session"

func hash(s string) [32]byte { return sha256.Sum256([]byte(s)) }

func sameSecret(a, b string) bool {
	ha, hb := hash(a), hash(b)
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

// tokenRole tells the MCP server which role a bearer token acts in.
func tokenRole(cfg config.Config) func(string) mcp.Role {
	return func(token string) mcp.Role {
		switch {
		case token == "":
			return mcp.RoleNone
		case sameSecret(token, cfg.WriteToken):
			return mcp.RoleWrite
		case sameSecret(token, cfg.ReadToken):
			return mcp.RoleRead
		default:
			return mcp.RoleNone
		}
	}
}

// tokenAuth protects the API: the write token and a logged in session may do
// everything, the read token may read. A frontend of its own sends the session
// token it got from POST /api/login as its bearer token, so the API works the
// same whether it is called from this origin or another one.
func tokenAuth(cfg config.Config) fiber.Handler {
	session := sessionToken(hash(cfg.FrontendPassword))
	return func(c *fiber.Ctx) error {
		token := strings.TrimPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
		if token == "" {
			token = c.Cookies(sessionCookie)
		}
		if token == "" {
			return fiber.NewError(fiber.StatusUnauthorized, "bearer token or session required")
		}
		if sameSecret(token, cfg.WriteToken) || sameSecret(token, session) {
			return c.Next()
		}
		readOnlyMethod := c.Method() == fiber.MethodGet || c.Method() == fiber.MethodHead
		if readOnlyMethod && sameSecret(token, cfg.ReadToken) {
			return c.Next()
		}
		return fiber.NewError(fiber.StatusForbidden, "token not allowed for this request")
	}
}

// sessionAuth protects the frontend with the configured password; the cookie
// carries the password hash, so no extra secret is needed.
func sessionAuth(cfg config.Config) fiber.Handler {
	expected := hash(cfg.FrontendPassword)
	return func(c *fiber.Ctx) error {
		got := c.Cookies(sessionCookie)
		if subtle.ConstantTimeCompare([]byte(got), []byte(sessionToken(expected))) == 1 {
			return c.Next()
		}
		return c.Redirect("/login", fiber.StatusSeeOther)
	}
}
