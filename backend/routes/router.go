// Package routes wires the HTTP groups: REST API, MCP, and a built frontend if
// one is present.
package routes

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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
		PasswordOK: func(password string) bool {
			return password != "" && sameSecret(password, d.Cfg.FrontendPassword)
		},
	})))

	serveFrontend(app, d.Cfg.FrontendDir)
}

// serveFrontend hands out a built frontend when one lies in the configured
// directory, index.html included for the routes it handles itself. Without it
// the server is the API alone, which is what a frontend running elsewhere needs.
func serveFrontend(app *fiber.App, dir string) {
	raw, err := os.ReadFile(filepath.Join(dir, "index.html"))
	if err != nil {
		app.Get("/", func(c *fiber.Ctx) error {
			return c.JSON(fiber.Map{"service": "noodle", "api": "/api", "mcp": "/mcp"})
		})
		return
	}

	// Every stylesheet and script the page asks for carries the build it
	// belongs to. Whatever a browser or a CDN in front of this keeps, a new
	// deploy asks for new urls, so a fresh page can never end up with the
	// script of the one before it.
	page := versioned(string(raw), build(dir))
	send := func(c *fiber.Ctx) error {
		c.Set(fiber.HeaderCacheControl, "no-cache")
		c.Type("html", "utf-8")
		return c.SendString(page)
	}

	app.Get("/", send)
	app.Get("/index.html", send)
	app.Static("/", dir)
	// Anything the frontend routes on its own still has to arrive there.
	app.Get("/*", send)
}

// build identifies what lies in the directory: the names, sizes and times of
// its files. It changes when a deploy brings new ones and not otherwise.
func build(dir string) string {
	sum := sha256.New()
	filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		fmt.Fprintf(sum, "%s|%d|%d\n", path, info.Size(), info.ModTime().UnixNano())
		return nil
	})
	return hex.EncodeToString(sum.Sum(nil))[:8]
}

var asset = regexp.MustCompile(`(href|src)="([^":?]+\.(?:css|js|svg))"`)

func versioned(page, build string) string {
	return asset.ReplaceAllString(page, `$1="$2?v=`+build+`"`)
}
