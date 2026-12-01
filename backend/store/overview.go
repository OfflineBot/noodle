package store

import (
	"database/sql"
	"errors"
)

// settingOverview holds the one markdown document that belongs to no single
// module: the plan across all of them.
const settingOverview = "overview_md"

func Overview(db *sql.DB) (string, error) {
	value, err := GetSetting(db, settingOverview)
	if errors.Is(err, ErrNotFound) {
		return "", nil
	}
	return value, err
}

func SetOverview(db *sql.DB, markdown string) error {
	return SetSetting(db, settingOverview, markdown)
}
