// Package routes wires the HTTP groups: REST API, MCP, and a built frontend if
// one is present.
package routes

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/adaptor"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/OfflineBot/noodle/backend/config"
	"github.com/OfflineBot/noodle/backend/routes/api"
	"github.com/OfflineBot/noodle/backend/routes/mcp"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
)

type Deps struct {
	Cfg     config.Config
	Version string
	DB      *sql.DB
	Files   *filestore.Store
	Content *content.Service
	Sync    *syncsvc.Service
	Account *moodle.Account
	Moodle  *moodle.Client
}

func Register(app *fiber.App, d Deps) {
	app.Get("/healthz", func(c *fiber.Ctx) error { return c.SendString("ok") })
	app.Use(countVisits(d.DB, d.Cfg.Token))

	rateLimit := limiter.New(limiter.Config{
		Max:        120,
		Expiration: time.Minute,
		// Behind the Cloudflare tunnel every request arrives from the same
		// container, so the socket address would put every visitor and every
		// agent into one bucket of 120 per minute. The tunnel sets
		// CF-Connecting-IP; a spoofed value only buys a bucket of its own,
		// which is no worse than one bucket for all.
		KeyGenerator: func(c *fiber.Ctx) string {
			if ip := c.Get("CF-Connecting-IP"); ip != "" {
				return ip
			}
			return c.IP()
		},
	})

	// A frontend of its own runs on another origin and sends its session token.
	if len(d.Cfg.CORSOrigins) > 0 {
		app.Use("/api", cors.New(cors.Config{
			AllowOrigins:     strings.Join(d.Cfg.CORSOrigins, ","),
			AllowHeaders:     "Authorization,Content-Type",
			AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS",
			AllowCredentials: true,
		}))
	}

	registerLogin(app, d.Cfg, rateLimit)

	apiGroup := app.Group("/api", rateLimit, tokenAuth(d.Cfg))
	api.Register(apiGroup, &api.Handler{
		DB:              d.DB,
		Files:           d.Files,
		Content:         d.Content,
		Sync:            d.Sync,
		Account:         d.Account,
		Moodle:          d.Moodle,
		DefaultInterval: d.Cfg.SyncInterval,
		Token:           d.Cfg.Token,
		ToolNames:       mcp.ToolNames,
	})

	app.All("/mcp", rateLimit, adaptor.HTTPHandler(mcp.Handler(mcp.Deps{
		DB:              d.DB,
		Files:           d.Files,
		Account:         d.Account,
		Moodle:          d.Moodle,
		Content:         d.Content,
		Sync:            d.Sync,
		Version:         d.Version,
		DefaultInterval: d.Cfg.SyncInterval,
		Authorize:       tokenRole(d.Cfg),
	})))

	serveFrontend(app, d.Cfg.FrontendDir)
}

// serveFrontend hands out a built frontend when one lies in the configured
// directory, index.html included for the routes it handles itself. Without it
// the server is the API alone, which is what a frontend running elsewhere needs.
func serveFrontend(app *fiber.App, dir string) {
	index := filepath.Join(dir, "index.html")
	if _, err := os.Stat(index); err != nil {
		app.Get("/", func(c *fiber.Ctx) error {
			return c.JSON(fiber.Map{"service": "noodle", "api": "/api", "mcp": "/mcp"})
		})
		return
	}

	// The pages are a few kilobytes and change with every deploy, while a CDN
	// in front of this would hand out the old ones for hours. Revalidating on
	// every load costs nothing here and keeps a deploy visible.
	app.Use("/", func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-cache")
		return c.Next()
	})
	app.Static("/", dir)
	// Anything the frontend routes on its own still has to arrive there.
	app.Get("/*", func(c *fiber.Ctx) error { return c.SendFile(index) })
}
