// Package transfer moves the work between two noodle instances. What travels is
// what was made here - the prepared files, the own notes, the people, the
// general document - and never the originals: both sides pull those from the
// same Moodle, and they are hundreds of megabytes.
package transfer

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/OfflineBot/noodle/backend/service/areas"
	"github.com/OfflineBot/noodle/backend/service/content"
	"github.com/OfflineBot/noodle/backend/service/filestore"
	"github.com/OfflineBot/noodle/backend/store"
)

// Manifest is what the zip carries beside the files themselves.
const Manifest = "noodle.json"

// Version is raised when the shape below changes in a way an older noodle
// cannot read.
const Version = 1

type Bundle struct {
	Version    int      `json:"version"`
	ExportedAt string   `json:"exported_at"`
	General    string   `json:"general"`
	Users      []User   `json:"users"`
	Modules    []Module `json:"modules"`
}

type User struct {
	Username string `json:"username"`
	Markdown string `json:"markdown"`
}

type Module struct {
	// CourseID is the Moodle course, which is the same number on both sides as
	// long as both pull from the same Moodle. Zero means a module made by hand,
	// matched by its name instead.
	CourseID      int    `json:"course_id"`
	Name          string `json:"name"`
	Shortname     string `json:"shortname,omitempty"`
	Semester      string `json:"semester,omitempty"`
	Archived      bool   `json:"archived"`
	DescriptionMD string `json:"description_md,omitempty"`
	Files         []File `json:"files"`
}

type File struct {
	Area     string `json:"area"`
	Kind     string `json:"kind,omitempty"`
	Title    string `json:"title,omitempty"`
	Filename string `json:"filename"`
	Mime     string `json:"mime,omitempty"`
	// Path names the file inside the zip.
	Path string `json:"path"`
	// Sources are the file names of the originals this one was made from. Ids
	// differ between two instances; a name can be looked up on the other side.
	Sources []string `json:"sources,omitempty"`
}

// Counts reports what an import did, so the answer says more than "ok".
type Counts struct {
	Modules int `json:"modules"`
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
	Users   int `json:"users"`
	General int `json:"general"`
}

// Export writes the bundle as a zip.
func Export(db *sql.DB, files *filestore.Store, w io.Writer) error {
	archive := zip.NewWriter(w)
	bundle := Bundle{Version: Version, ExportedAt: time.Now().UTC().Format(time.DateTime)}

	general, err := store.GeneralInfo(db)
	if err != nil {
		return err
	}
	bundle.General = general

	people, err := store.ListUsers(db)
	if err != nil {
		return err
	}
	for _, person := range people {
		full, err := store.GetUser(db, person.Username)
		if err != nil {
			return err
		}
		bundle.Users = append(bundle.Users, User{Username: full.Username, Markdown: full.Markdown})
	}

	modules, err := store.ListModules(db)
	if err != nil {
		return err
	}
	for _, module := range modules {
		full, err := store.GetModule(db, module.ID)
		if err != nil {
			return err
		}
		entry := Module{
			CourseID:      full.CourseID,
			Name:          full.Name,
			Shortname:     full.Shortname,
			Semester:      full.Semester,
			Archived:      full.Archived,
			DescriptionMD: full.DescriptionMD,
		}

		stored, err := store.FindFiles(db, store.FileFilter{ModuleID: module.ID})
		if err != nil {
			return err
		}
		for _, file := range stored {
			if file.Area == areas.Original {
				continue
			}
			inZip := path.Join("files", fmt.Sprint(module.ID), file.Area, file.Filename)
			sources, err := sourceNames(db, file)
			if err != nil {
				return err
			}
			entry.Files = append(entry.Files, File{
				Area: file.Area, Kind: file.Kind, Title: file.Title,
				Filename: file.Filename, Mime: file.Mime, Path: inZip, Sources: sources,
			})
			if err := copyInto(archive, files, file.RelPath, inZip); err != nil {
				return err
			}
		}
		if len(entry.Files) == 0 && entry.DescriptionMD == "" && !entry.Archived {
			continue
		}
		bundle.Modules = append(bundle.Modules, entry)
	}

	out, err := archive.Create(Manifest)
	if err != nil {
		return fmt.Errorf("write manifest: %w", err)
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(bundle); err != nil {
		return fmt.Errorf("encode manifest: %w", err)
	}
	return archive.Close()
}

// sourceNames reads the sources itself: a listing does not fill them in, only a
// single file does.
func sourceNames(db *sql.DB, file store.File) ([]string, error) {
	ids, err := store.FileSources(db, file.ID)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, id := range ids {
		source, err := store.GetFile(db, id)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		names = append(names, source.Filename)
	}
	return names, nil
}

func copyInto(archive *zip.Writer, files *filestore.Store, relPath, inZip string) error {
	handle, err := files.Open(relPath)
	if err != nil {
		return fmt.Errorf("read %s: %w", relPath, err)
	}
	defer handle.Close()

	out, err := archive.Create(inZip)
	if err != nil {
		return fmt.Errorf("write %s: %w", inZip, err)
	}
	_, err = io.Copy(out, handle)
	return err
}

// Import reads a bundle and merges it into this instance. A module is matched
// by its Moodle course, a file by its name within an area: the same file is
// replaced, a new one is added, and an identical one is left alone. Nothing is
// deleted - what the other side does not know stays.
func Import(db *sql.DB, svc *content.Service, reader *zip.Reader) (Counts, error) {
	var counts Counts

	manifest, err := reader.Open(Manifest)
	if err != nil {
		return counts, fmt.Errorf("no %s in the archive", Manifest)
	}
	defer manifest.Close()

	var bundle Bundle
	if err := json.NewDecoder(manifest).Decode(&bundle); err != nil {
		return counts, fmt.Errorf("read %s: %w", Manifest, err)
	}
	if bundle.Version > Version {
		return counts, fmt.Errorf("the archive was written by a newer noodle (version %d)", bundle.Version)
	}

	if strings.TrimSpace(bundle.General) != "" {
		current, err := store.GeneralInfo(db)
		if err != nil {
			return counts, err
		}
		if current != bundle.General {
			if err := store.SetGeneralInfo(db, bundle.General); err != nil {
				return counts, err
			}
			counts.General = 1
		}
	}

	for _, person := range bundle.Users {
		if _, err := store.SetUser(db, person.Username, person.Markdown); err != nil {
			return counts, err
		}
		counts.Users++
	}

	for _, module := range bundle.Modules {
		moduleID, err := matchModule(db, module)
		if err != nil {
			return counts, err
		}
		if moduleID == 0 {
			counts.Skipped += len(module.Files)
			continue
		}
		counts.Modules++

		if module.DescriptionMD != "" {
			if err := store.UpdateModuleDescription(db, moduleID, module.DescriptionMD); err != nil {
				return counts, err
			}
		}
		if module.Archived {
			if err := store.SetModuleArchived(db, moduleID, true); err != nil {
				return counts, err
			}
		}

		for _, file := range module.Files {
			added, err := importFile(db, svc, reader, moduleID, file)
			switch {
			case err != nil:
				return counts, err
			case added == addedNew:
				counts.Added++
			case added == addedUpdate:
				counts.Updated++
			default:
				counts.Skipped++
			}
		}
	}
	return counts, nil
}

type outcome int

const (
	addedSkip outcome = iota
	addedNew
	addedUpdate
)

func importFile(db *sql.DB, svc *content.Service, reader *zip.Reader, moduleID int, file File) (outcome, error) {
	if _, err := areas.Writable(file.Area); err != nil {
		return addedSkip, nil
	}
	handle, err := reader.Open(file.Path)
	if err != nil {
		return addedSkip, nil
	}
	defer handle.Close()

	body, err := io.ReadAll(handle)
	if err != nil {
		return addedSkip, fmt.Errorf("read %s: %w", file.Path, err)
	}

	existing, err := store.FindFiles(db, store.FileFilter{ModuleID: moduleID, Area: file.Area})
	if err != nil {
		return addedSkip, err
	}
	for _, candidate := range existing {
		if candidate.Filename != file.Filename {
			continue
		}
		same, err := svc.Body(candidate.ID)
		if err == nil && same == string(body) {
			return addedSkip, nil
		}
	}

	sources, err := resolveSources(db, moduleID, file.Sources)
	if err != nil {
		return addedSkip, err
	}
	title := file.Title
	if title == "" {
		title = strings.TrimSuffix(file.Filename, path.Ext(file.Filename))
	}

	if strings.HasSuffix(strings.ToLower(file.Filename), ".md") {
		if _, err := svc.WriteMarkdown(content.Markdown{
			ModuleID: moduleID, Area: file.Area, Kind: file.Kind, Title: title,
			Filename: file.Filename, BodyMD: string(body),
			GeneratedBy: "import", SourceFiles: sources,
		}); err != nil {
			return addedSkip, err
		}
	} else if _, err := svc.Upload(moduleID, file.Area, file.Kind, file.Filename, file.Mime,
		strings.NewReader(string(body))); err != nil {
		return addedSkip, err
	}

	for _, candidate := range existing {
		if candidate.Filename == file.Filename {
			return addedUpdate, nil
		}
	}
	return addedNew, nil
}

// resolveSources turns the names of the originals back into the ids they carry
// on this side; a name that is not here is dropped rather than guessed.
func resolveSources(db *sql.DB, moduleID int, names []string) ([]int, error) {
	if len(names) == 0 {
		return nil, nil
	}
	originals, err := store.FindFiles(db, store.FileFilter{ModuleID: moduleID, Area: areas.Original})
	if err != nil {
		return nil, err
	}
	byName := make(map[string]int, len(originals))
	for _, file := range originals {
		byName[file.Filename] = file.ID
	}
	var ids []int
	for _, name := range names {
		if id, ok := byName[name]; ok {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// matchModule finds the module an entry belongs to. A Moodle course is the same
// number on both sides; a module made by hand is matched by name. Nothing is
// created: a course this instance does not have is not one it can sync.
func matchModule(db *sql.DB, module Module) (int, error) {
	modules, err := store.ListModules(db)
	if err != nil {
		return 0, err
	}
	for _, candidate := range modules {
		if module.CourseID != 0 && candidate.CourseID == module.CourseID {
			return candidate.ID, nil
		}
		if module.CourseID == 0 && strings.EqualFold(candidate.Name, module.Name) {
			return candidate.ID, nil
		}
	}
	return 0, nil
}
