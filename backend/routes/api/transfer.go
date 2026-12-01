package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/OfflineBot/noodle/backend/service/transfer"
)

// exportBundle hands out everything that was made here - prepared files, own
// notes, people, the general document - as one zip. The originals stay behind:
// the other side pulls those from the same Moodle, and they are the hundreds of
// megabytes. Like the module zip, this needs the token.
func (h *Handler) exportBundle(c *fiber.Ctx) error {
	if full, _ := c.Locals(FullAccess).(bool); !full {
		return fiber.NewError(fiber.StatusForbidden, "needs the token")
	}
	var buffer bytes.Buffer
	if err := transfer.Export(h.DB, h.Files, &buffer); err != nil {
		return fail(err)
	}
	name := fmt.Sprintf("noodle-%s.zip", time.Now().UTC().Format("2006-01-02"))
	c.Set(fiber.HeaderContentDisposition, `attachment; filename="`+name+`"`)
	c.Type("zip")
	return c.Send(buffer.Bytes())
}

// importBundle merges such a zip into this instance: a module is matched by its
// Moodle course, a file by its name in an area. Nothing is deleted.
func (h *Handler) importBundle(c *fiber.Ctx) error {
	if full, _ := c.Locals(FullAccess).(bool); !full {
		return fiber.NewError(fiber.StatusForbidden, "needs the token")
	}
	header, err := c.FormFile("file")
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "no file")
	}
	handle, err := header.Open()
	if err != nil {
		return fail(err)
	}
	defer handle.Close()

	raw, err := io.ReadAll(handle)
	if err != nil {
		return fail(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "not a zip")
	}

	counts, err := transfer.Import(h.DB, h.Content, reader)
	if err != nil {
		return fail(err)
	}
	return c.JSON(counts)
}
