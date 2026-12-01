package store

import (
	"database/sql"
	"errors"
	"fmt"
)

var ErrNotFound = errors.New("not found")

type Module struct {
	ID        int    `json:"id"`
	CourseID  int    `json:"course_id"`
	Source    string `json:"source"`
	Name      string `json:"name"`
	Shortname string `json:"shortname"`
	Semester  string `json:"semester"`
	// Active is what Moodle reports: a course that has ended is not active.
	// Manual modules are always active.
	Active bool `json:"active"`
	// Archived is the user's choice to move the module into the collapsed area.
	Archived      bool   `json:"archived"`
	DescriptionMD string `json:"description_md"`
	UpdatedAt     string `json:"updated_at"`
	FileCount     int    `json:"file_count"`
	PreparedCount int    `json:"prepared_count"`
}

const moduleColumns = `m.id, m.course_id, m.source, m.name, m.shortname, m.semester, m.active,
	m.archived, m.description_md, m.updated_at,
	(SELECT count(*) FROM files f WHERE f.module_id = m.id AND f.area = 'original'),
	(SELECT count(*) FROM files f WHERE f.module_id = m.id AND f.area != 'original')`

func scanModule(row interface{ Scan(...any) error }) (Module, error) {
	var m Module
	err := row.Scan(&m.ID, &m.CourseID, &m.Source, &m.Name, &m.Shortname, &m.Semester, &m.Active,
		&m.Archived, &m.DescriptionMD, &m.UpdatedAt, &m.FileCount, &m.PreparedCount)
	return m, err
}

func ListModules(db *sql.DB) ([]Module, error) {
	// Running courses first: they are what the user works on.
	rows, err := db.Query(`SELECT ` + moduleColumns + ` FROM modules m
		ORDER BY m.active DESC, m.semester DESC, m.name`)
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
func UpsertModule(db *sql.DB, courseID int, name, shortname, semester string, active bool) (int, error) {
	_, err := db.Exec(`INSERT INTO modules (course_id, name, shortname, semester, active)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (course_id) DO UPDATE SET
			name = excluded.name,
			shortname = excluded.shortname,
			semester = excluded.semester,
			active = excluded.active,
			updated_at = datetime('now')`,
		courseID, name, shortname, semester, active)
	if err != nil {
		return 0, fmt.Errorf("upsert module %d: %w", courseID, err)
	}

	var id int
	if err := db.QueryRow(`SELECT id FROM modules WHERE course_id = ?`, courseID).Scan(&id); err != nil {
		return 0, fmt.Errorf("read module id %d: %w", courseID, err)
	}
	return id, nil
}

// SetModuleArchived moves a module into or out of the collapsed area.
func SetModuleArchived(db *sql.DB, id int, archived bool) error {
	res, err := db.Exec(`UPDATE modules SET archived = ? WHERE id = ?`, archived, id)
	if err != nil {
		return fmt.Errorf("archive module %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkCourseEnded marks the module of an ended Moodle course as past; a course
// that never had a module stays without one.
func MarkCourseEnded(db *sql.DB, courseID int) error {
	_, err := db.Exec(`UPDATE modules SET active = 0, updated_at = datetime('now')
		WHERE course_id = ? AND active = 1`, courseID)
	if err != nil {
		return fmt.Errorf("mark course %d ended: %w", courseID, err)
	}
	return nil
}

// CreateManualModule adds a module for a subject without a Moodle course.
func CreateManualModule(db *sql.DB, name, shortname, semester string) (int, error) {
	// The placeholder id is one below the lowest in use, and never positive.
	res, err := db.Exec(`INSERT INTO modules (course_id, source, name, shortname, semester)
		VALUES (
			(SELECT min(COALESCE((SELECT MIN(course_id) FROM modules), 0), 0) - 1),
			'manual', ?, ?, ?)`,
		name, shortname, semester)
	if err != nil {
		return 0, fmt.Errorf("create manual module %q: %w", name, err)
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// DeleteModule removes a module with everything below it; callers must make sure
// it is a manual one, because a Moodle module comes back with the next sync.
func DeleteModule(db *sql.DB, id int) error {
	res, err := db.Exec(`DELETE FROM modules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete module %d: %w", id, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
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

// AreaCounts reports how many files each area of a module holds.
func AreaCounts(db *sql.DB, moduleID int) (map[string]int, error) {
	counts := map[string]int{}
	rows, err := db.Query(`SELECT area, count(*) FROM files
		WHERE module_id = ? GROUP BY area`, moduleID)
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
		counts[area] = n
	}
	return counts, rows.Err()
}
