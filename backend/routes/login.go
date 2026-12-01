package routes

import (
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
)

// registerLogin mounts what is reachable without a session: the login page and
// the login endpoint of the API.
func registerLogin(app *fiber.App, cfg config.Config, rateLimitLogin fiber.Handler) {
	app.Get("/login", func(c *fiber.Ctx) error {
		return c.Render("login", fiber.Map{})
	})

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
		if c.Get(fiber.HeaderAccept) == fiber.MIMEApplicationJSON {
			return c.SendStatus(fiber.StatusNoContent)
		}
		return c.Redirect("/login", fiber.StatusSeeOther)
	})
}

// setSession stores the session token in a cookie as well, which is what the
// pages served from here use.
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
