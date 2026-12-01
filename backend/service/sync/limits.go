package sync

import (
	"errors"
	"strconv"

	"github.com/OfflineBot/noodle/backend/store"
)

const (
	settingMaxFileMB = "max_file_mb"
	// defaultMaxFileMB is the size from which a file counts as big; the same
	// default is built into the file queries in the store.
	defaultMaxFileMB = 50
)

// MaxFileMB is the size from which a file is marked as big, so whoever reads it
// knows what it is about to pull in. Zero turns the mark off.
func (s *Service) MaxFileMB() int {
	value, err := store.GetSetting(s.db, settingMaxFileMB)
	if err != nil {
		return defaultMaxFileMB
	}
	megabytes, err := strconv.Atoi(value)
	if err != nil || megabytes < 0 {
		return defaultMaxFileMB
	}
	return megabytes
}

func (s *Service) SetMaxFileMB(megabytes int) error {
	if megabytes < 0 {
		return errors.New("the size limit cannot be negative")
	}
	return store.SetSetting(s.db, settingMaxFileMB, strconv.Itoa(megabytes))
}
