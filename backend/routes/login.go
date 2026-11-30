package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
)

// registerLogin mounts the pages reachable without a session.
func registerLogin(app *fiber.App, cfg config.Config) {
	app.Get("/login", func(c *fiber.Ctx) error {
		return c.Render("login", fiber.Map{})
	})

	app.Post("/login", func(c *fiber.Ctx) error {
		if !sameSecret(c.FormValue("password"), cfg.FrontendPassword) {
			return c.Status(fiber.StatusUnauthorized).
				Render("login", fiber.Map{"Error": "wrong password"})
		}
		c.Cookie(&fiber.Cookie{
			Name:     sessionCookie,
			Value:    sessionToken(hash(cfg.FrontendPassword)),
			Path:     "/",
			HTTPOnly: true,
			Secure:   overHTTPS(c),
			SameSite: fiber.CookieSameSiteLaxMode,
			Expires:  time.Now().Add(30 * 24 * time.Hour),
		})
		return c.Redirect("/", fiber.StatusSeeOther)
	})

	app.Post("/logout", func(c *fiber.Ctx) error {
		c.ClearCookie(sessionCookie)
		return c.Redirect("/login", fiber.StatusSeeOther)
	})
}

// overHTTPS reports whether the request reached us over TLS, directly or through
// the Cloudflare tunnel, so the session cookie can be marked secure.
func overHTTPS(c *fiber.Ctx) bool {
	return c.Protocol() == "https" || c.Get("X-Forwarded-Proto") == "https"
}
