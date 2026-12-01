package main

import (
	"context"
	"database/sql"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/config"
	"github.com/OfflineBot/noodle/backend/routes"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/service/logs"
	"github.com/OfflineBot/noodle/backend/service/moodle"
	syncsvc "github.com/OfflineBot/noodle/backend/service/sync"
	"github.com/OfflineBot/noodle/backend/store"
)

// version is reported to MCP clients.
const version = "0.3.0"

func main() {
	configPath := flag.String("config", "config.json", "path to the configuration file")
	flag.Parse()

	if err := run(*configPath); err != nil {
		slog.Error("startup failed", "err", err)
		os.Exit(1)
	}
}

func run(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	level := setupLogging(cfg.LogLevel)

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return err
	}
	db, err := store.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close()

	files, err := filestore.New(cfg.DataDir)
	if err != nil {
		return err
	}
	// From here on the log is kept in the database too, for the settings page.
	slog.SetDefault(slog.New(logs.NewHandler(db, textHandler(level))))

	if err := pruneFiles(db, files); err != nil {
		slog.Warn("orphaned files not removed", "err", err)
	}

	account := moodle.NewAccount(db, cfg.Token)
	client := moodle.NewClient(account)
	syncService := syncsvc.New(db, client, files)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	syncService.StartScheduler(ctx, cfg.SyncInterval)

	app := fiber.New(fiber.Config{
		DisableStartupMessage: true,
		ErrorHandler:          errorHandler,
		BodyLimit:             256 * 1024 * 1024,
	})
	contentService := content.New(db, files)
	syncService.SetExamInfo(contentService.EnsureExamInfo)

	routes.Register(app, routes.Deps{
		Cfg:     cfg,
		Version: version,
		DB:      db,
		Files:   files,
		Content: contentService,
		Sync:    syncService,
		Account: account,
		Moodle:  client,
	})

	go func() {
		<-ctx.Done()
		slog.Info("shutting down")
		if err := app.Shutdown(); err != nil {
			slog.Error("shutdown failed", "err", err)
		}
	}()

	slog.Info("listening", "addr", cfg.Addr)
	return app.Listen(cfg.Addr)
}

// pruneFiles drops file directories of modules that are gone, so a migration
// that removes modules does not leave their files on disk for good.
func pruneFiles(db *sql.DB, files *filestore.Store) error {
	modules, err := store.ListModules(db)
	if err != nil {
		return err
	}
	ids := make([]int, 0, len(modules))
	for _, m := range modules {
		ids = append(ids, m.ID)
	}
	removed, err := files.Prune(ids)
	if err != nil {
		return err
	}
	if removed > 0 {
		slog.Info("orphaned module files removed", "directories", removed)
	}
	return nil
}

// errorHandler answers every failure as JSON; this server speaks API only.
func errorHandler(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	var fiberErr *fiber.Error
	if e, ok := err.(*fiber.Error); ok {
		code, fiberErr = e.Code, e
	}
	if code >= fiber.StatusInternalServerError {
		slog.Error("request failed", "path", c.Path(), "err", err)
	}
	message := err.Error()
	if fiberErr != nil {
		message = fiberErr.Message
	}
	return c.Status(code).JSON(fiber.Map{"error": message})
}

func setupLogging(level string) slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		l = slog.LevelInfo
	}
	slog.SetDefault(slog.New(textHandler(l)))
	return l
}

func textHandler(level slog.Level) slog.Handler {
	return slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})
}
