package api

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"regexp"
	"strings"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/store"
)

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// zipModule streams every file of a module as one zip, a folder per area.
// Reading single files is open, but handing out a whole course in one request is
// not: this one needs the token, or the session the website password opens.
func (h *Handler) zipModule(c *fiber.Ctx) error {
	if full, _ := c.Locals(FullAccess).(bool); !full {
		return fiber.NewError(fiber.StatusForbidden, "needs the token")
	}
	moduleID, err := id(c)
	if err != nil {
		return err
	}
	module, err := store.GetModule(h.DB, moduleID)
	if err != nil {
		return fail(err)
	}
	files, err := store.ListFiles(h.DB, moduleID, "")
	if err != nil {
		return fail(err)
	}

	type entry struct{ name, path string }
	entries := make([]entry, 0, len(files))
	taken := map[string]bool{}
	for _, f := range files {
		path, err := h.Files.Path(f.RelPath)
		if err != nil {
			continue
		}
		entries = append(entries, entry{
			uniqueName(taken, folder(f.Area)+"/"+entryName(f.Filename)), path})
	}

	name := strings.Trim(unsafeName.ReplaceAllString(module.Name, "_"), "_")
	if name == "" {
		name = fmt.Sprintf("modul-%d", moduleID)
	}
	c.Set(fiber.HeaderContentType, "application/zip")
	c.Set(fiber.HeaderContentDisposition, fmt.Sprintf(`attachment; filename="%s.zip"`, name))
	c.Context().SetBodyStreamWriter(func(w *bufio.Writer) {
		zw := zip.NewWriter(w)
		for _, e := range entries {
			if err := addFile(zw, e.name, e.path); err != nil {
				slog.Warn("zip entry failed", "file", e.name, "err", err)
			}
		}
		if err := zw.Close(); err != nil {
			slog.Warn("zip failed", "module", moduleID, "err", err)
		}
	})
	return nil
}

// entryName keeps a name from Moodle from carrying a path of its own into the
// zip, where it would land outside the folder it belongs to.
func entryName(filename string) string {
	// A windows style name has to lose its separators before the base is taken,
	// which on this platform only knows "/".
	name := path.Base(strings.ReplaceAll(filename, `\`, "/"))
	if name = strings.TrimSpace(strings.Trim(name, ".")); name == "" {
		return "datei"
	}
	return name
}

func folder(area string) string {
	if a, err := areas.Get(area); err == nil {
		return a.Title()
	}
	return area
}

// uniqueName appends " (2)", " (3)" … when a path is already in the zip.
func uniqueName(taken map[string]bool, name string) string {
	candidate := name
	for i := 2; taken[candidate]; i++ {
		dot := strings.LastIndex(name, ".")
		if dot <= strings.LastIndex(name, "/") {
			dot = len(name)
		}
		candidate = fmt.Sprintf("%s (%d)%s", name[:dot], i, name[dot:])
	}
	taken[candidate] = true
	return candidate
}

func addFile(zw *zip.Writer, name, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := zw.Create(name)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return err
}
