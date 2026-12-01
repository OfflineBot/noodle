package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
)

// registerLogin mounts what is reachable without a token: logging in, and
// logging out, which only clears the cookie a frontend served from here uses.
func registerLogin(app *fiber.App, cfg config.Config, rateLimitLogin fiber.Handler) {
	// A frontend of its own posts JSON here and keeps the token it gets back.
	app.Post("/api/login", rateLimitLogin, func(c *fiber.Ctx) error {
		var body struct {
			Password string `json:"password"`
		}
		if err := c.BodyParser(&body); err != nil {
			return fiber.NewError(fiber.StatusBadRequest, "invalid body")
		}
		if !sameSecret(body.Password, cfg.FrontendPassword) {
			return fiber.NewError(fiber.StatusUnauthorized, "wrong password")
		}
		token := sessionToken(hash(cfg.FrontendPassword))
		setSession(c, token)
		return c.JSON(fiber.Map{"token": token})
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
