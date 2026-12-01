package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
)

// registerLogin mounts what is reachable without a token: handing in the token
// to unlock writing, and dropping it again.
func registerLogin(app *fiber.App, cfg config.Config, rateLimitLogin fiber.Handler) {
	// Reading needs nothing; this is where the website hands in its password
	// and gets a session that may write. The token works here as well, for a
	// client that has that instead.
	app.Post("/api/login", rateLimitLogin, func(c *fiber.Ctx) error {
		var body struct {
			Password string `json:"password"`
			Token    string `json:"token"`
		}
		if err := c.BodyParser(&body); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "invalid body")
		}
		given := body.Password
		if given == "" {
			given = body.Token
		}
		switch {
		case given == "":
			return fiber.NewError(fiber.StatusUnauthorized, "password required")
		case sameSecret(given, cfg.FrontendPassword):
			setSession(c, sessionToken(hash(cfg.FrontendPassword)))
		case sameSecret(given, cfg.Token):
			setSession(c, cfg.Token)
		default:
			return fiber.NewError(fiber.StatusUnauthorized, "wrong password")
		}
		return c.JSON(fiber.Map{"ok": true, "write": true})
	})

	app.Post("/api/logout", func(c *fiber.Ctx) error {
		c.ClearCookie(sessionCookie)
		return c.SendStatus(fiber.StatusNoContent)
	})
}

// setSession stores the session token in a cookie as well, so a frontend served
// from here can load images and downloads with plain tags.
func setSession(c *fiber.Ctx, token string) {
	c.Cookie(&fiber.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		HTTPOnly: true,
		Secure:   overHTTPS(c),
		SameSite: fiber.CookieSameSiteLaxMode,
		Expires:  time.Now().Add(30 * 24 * time.Hour),
	})
}

// overHTTPS reports whether the request reached us over TLS, directly or through
// the Cloudflare tunnel, so the session cookie can be marked secure.
func overHTTPS(c *fiber.Ctx) bool {
	return c.Protocol() == "https" || c.Get("X-Forwarded-Proto") == "https"
}
