// Package routes wires the HTTP groups: frontend, REST API and MCP.
package routes

import (
	"database/sql"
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
	"github.com/OfflineBot/noodle/backend/routes/web"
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
	app.Static("/static", filepath.Join(d.Cfg.FrontendDir, "static"))

	rateLimit := limiter.New(limiter.Config{Max: 120, Expiration: time.Minute})

	// A frontend of its own runs on another origin and sends its session token.
	if len(d.Cfg.CORSOrigins) > 0 {
		app.Use("/api", cors.New(cors.Config{
			AllowOrigins:     strings.Join(d.Cfg.CORSOrigins, ","),
			AllowHeaders:     "Authorization,Content-Type",
			AllowMethods:     "GET,POST,PUT,DELETE,OPTIONS",
			AllowCredentials: true,
		}))
	}

	app.Use("/login", rateLimit)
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
	})

	app.All("/mcp", rateLimit, adaptor.HTTPHandler(mcp.Handler(mcp.Deps{
		DB:              d.DB,
		Files:           d.Files,
		Content:         d.Content,
		Sync:            d.Sync,
		Version:         d.Version,
		DefaultInterval: d.Cfg.SyncInterval,
		Authorize:       tokenRole(d.Cfg),
	})))

	webGroup := app.Group("/", sessionAuth(d.Cfg))
	web.Register(webGroup, &web.Handler{
		DB:              d.DB,
		Files:           d.Files,
		Content:         d.Content,
		Sync:            d.Sync,
		Account:         d.Account,
		Moodle:          d.Moodle,
		MoodleBaseURL:   d.Cfg.Moodle.BaseURL,
		DefaultInterval: d.Cfg.SyncInterval,
	})
}
