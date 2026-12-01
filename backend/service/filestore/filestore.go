// Package filestore keeps the original files on disk, below one root directory.
package filestore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

type Store struct {
	root string
}

func New(dataDir string) (*Store, error) {
	root := filepath.Join(dataDir, "files")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, fmt.Errorf("create file root: %w", err)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve file root: %w", err)
	}
	return &Store{root: abs}, nil
}

type Saved struct {
	RelPath string
	SHA256  string
	Size    int64
}

// RelPath is where a file of this module and area is stored, without writing it.
func (s *Store) RelPath(moduleID int, area, filename string) string {
	return filepath.Join(strconv.Itoa(moduleID), safeName(area), safeName(filename))
}

// Save writes the stream below <module>/<area>/ and reports hash and size.
func (s *Store) Save(moduleID int, area, filename string, r io.Reader) (Saved, error) {
	dir := filepath.Join(strconv.Itoa(moduleID), safeName(area))
	if err := os.MkdirAll(filepath.Join(s.root, dir), 0o755); err != nil {
		return Saved{}, fmt.Errorf("create directory %s: %w", dir, err)
	}

	relPath := s.RelPath(moduleID, area, filename)
	abs, err := s.Path(relPath)
	if err != nil {
		return Saved{}, err
	}

	file, err := os.Create(abs)
	if err != nil {
		return Saved{}, fmt.Errorf("create %s: %w", relPath, err)
	}
	defer file.Close()

	sum := sha256.New()
	size, err := io.Copy(io.MultiWriter(file, sum), r)
	if err != nil {
		os.Remove(abs)
		return Saved{}, fmt.Errorf("write %s: %w", relPath, err)
	}
	return Saved{RelPath: relPath, SHA256: hex.EncodeToString(sum.Sum(nil)), Size: size}, nil
}

// Path resolves a stored relative path and refuses anything outside the root.
func (s *Store) Path(relPath string) (string, error) {
	abs := filepath.Join(s.root, filepath.Clean("/"+relPath))
	if abs != s.root && !strings.HasPrefix(abs, s.root+string(os.PathSeparator)) {
		return "", fmt.Errorf("path %q is outside the file root", relPath)
	}
	return abs, nil
}

func (s *Store) Open(relPath string) (*os.File, error) {
	abs, err := s.Path(relPath)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(abs)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", relPath, err)
	}
	return file, nil
}

// RemoveModule deletes the whole directory of a module, used when a manual
// module is deleted.
func (s *Store) RemoveModule(moduleID int) error {
	abs, err := s.Path(strconv.Itoa(moduleID))
	if err != nil {
		return err
	}
	if err := os.RemoveAll(abs); err != nil {
		return fmt.Errorf("remove module directory %d: %w", moduleID, err)
	}
	return nil
}

// Read returns the whole file, for the places that hand it on as one blob.
func (s *Store) Read(relPath string) ([]byte, error) {
	abs, err := s.Path(relPath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", relPath, err)
	}
	return raw, nil
}

// Prune removes the directories of modules that no longer exist, which a
// migration that deletes modules leaves behind.
func (s *Store) Prune(keep []int) (int, error) {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return 0, fmt.Errorf("read file root: %w", err)
	}
	known := make(map[string]bool, len(keep))
	for _, id := range keep {
		known[strconv.Itoa(id)] = true
	}

	removed := 0
	for _, entry := range entries {
		// Only numbered module directories are ours to judge.
		if !entry.IsDir() || known[entry.Name()] {
			continue
		}
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.root, entry.Name())); err != nil {
			return removed, fmt.Errorf("remove orphaned directory %s: %w", entry.Name(), err)
		}
		removed++
	}
	return removed, nil
}

func (s *Store) Remove(relPath string) error {
	abs, err := s.Path(relPath)
	if err != nil {
		return err
	}
	if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove %s: %w", relPath, err)
	}
	return nil
}

// safeName keeps file names printable and free of separators.
func safeName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "." || name == ".." || name == string(os.PathSeparator) {
		return "unnamed"
	}
	cleaned := strings.Map(func(r rune) rune {
		switch {
		case r == '.' || r == '-' || r == '_':
			return r
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			return r
		default:
			return '_'
		}
	}, name)
	if cleaned == "" {
		return "unnamed"
	}
	return cleaned
}
