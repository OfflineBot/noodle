package store

import (
	"database/sql"
	"errors"
)

// settingGeneral holds the one markdown document that belongs to no single
// module: what counts for all of them.
const settingGeneral = "general_md"

// GeneralInfo is the markdown that applies to every module.
func GeneralInfo(db *sql.DB) (string, error) {
	value, err := GetSetting(db, settingGeneral)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return value, err
}

func SetGeneralInfo(db *sql.DB, markdown string) error {
	return SetSetting(db, settingGeneral, markdown)
}
