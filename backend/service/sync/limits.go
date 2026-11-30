package sync

import (
	"errors"
	"strconv"

	"github.com/OfflineBot/noodle/backend/store"
)

const (
	settingMaxFileMB = "max_file_mb"
	// defaultMaxFileMB keeps lecture recordings out of the way while every slide
	// deck and script still comes down.
	defaultMaxFileMB = 50
)

// MaxFileMB is the size from which a new original is archived instead of
// downloaded. Zero means no limit.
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
