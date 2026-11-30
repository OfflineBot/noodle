package store

import (
	"database/sql"
	"errors"
	"fmt"
)

var ErrNotFound = errors.New("not found")

type Module struct {
	ID            int    `json:"id"`
	CourseID      int    `json:"course_id"`
	Name          string `json:"name"`
	Shortname     string `json:"shortname"`
	Semester      string `json:"semester"`
	DescriptionMD string `json:"description_md"`
	UpdatedAt     string `json:"updated_at"`
	FileCount     int    `json:"file_count"`
	ContentCount  int    `json:"content_count"`
}

const moduleColumns = `m.id, m.course_id, m.name, m.shortname, m.semester, m.description_md, m.updated_at,
	(SELECT count(*) FROM files f WHERE f.module_id = m.id),
	(SELECT count(*) FROM contents c WHERE c.module_id = m.id)`

func scanModule(row interface{ Scan(...any) error }) (Module, error) {
	var m Module
	err := row.Scan(&m.ID, &m.CourseID, &m.Name, &m.Shortname, &m.Semester,
		&m.DescriptionMD, &m.UpdatedAt, &m.FileCount, &m.ContentCount)
	return m, err
}

func ListModules(db *sql.DB) ([]Module, error) {
	rows, err := db.Query(`SELECT ` + moduleColumns + ` FROM modules m ORDER BY m.semester DESC, m.name`)
	if err != nil {
		return nil, fmt.Errorf("list modules: %w", err)
	}
	defer rows.Close()

	var modules []Module
	for rows.Next() {
		m, err := scanModule(rows)
		if err != nil {
			return nil, fmt.Errorf("scan module: %w", err)
		}
		modules = append(modules, m)
	}
	return modules, rows.Err()
}

func GetModule(db *sql.DB, id int) (Module, error) {
	m, err := scanModule(db.QueryRow(`SELECT `+moduleColumns+` FROM modules m WHERE m.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, ErrNotFound
	}
	if err != nil {
		return m, fmt.Errorf("get module %d: %w", id, err)
	}
	return m, nil
}

// UpsertModule creates or refreshes the module of a Moodle course and returns its id.
// The description is owned by the user and never touched here.
func UpsertModule(db *sql.DB, courseID int, name, shortname, semester string) (int, error) {
	_, err := db.Exec(`INSERT INTO modules (course_id, name, shortname, semester)
		VALUES (?, ?, ?, ?)
		ON CONFLICT (course_id) DO UPDATE SET
			name = excluded.name,
			shortname = excluded.shortname,
			semester = excluded.semester,
			updated_at = datetime('now')`,
		courseID, name, shortname, semester)
	if err != nil {
		return 0, fmt.Errorf("upsert module %d: %w", courseID, err)
	}

	var id int
	if err := db.QueryRow(`SELECT id FROM modules WHERE course_id = ?`, courseID).Scan(&id); err != nil {
		return 0, fmt.Errorf("read module id %d: %w", courseID, err)
	}
	return id, nil
}

func UpdateModuleDescription(db *sql.DB, id int, markdown string) error {
	res, err := db.Exec(`UPDATE modules SET description_md = ?, updated_at = datetime('now') WHERE id = ?`, markdown, id)
	if err != nil {
		return fmt.Errorf("update description %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AreaCounts reports how many items each area of a module holds, files and
// prepared contents taken together.
func AreaCounts(db *sql.DB, moduleID int) (map[string]int, error) {
	counts := map[string]int{}
	rows, err := db.Query(`SELECT area, count(*) FROM files WHERE module_id = ? GROUP BY area
		UNION ALL
		SELECT area, count(*) FROM contents WHERE module_id = ? GROUP BY area`, moduleID, moduleID)
	if err != nil {
		return nil, fmt.Errorf("area counts: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var area string
		var n int
		if err := rows.Scan(&area, &n); err != nil {
			return nil, fmt.Errorf("scan area count: %w", err)
		}
		counts[area] += n
	}
	return counts, rows.Err()
}
