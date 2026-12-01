// Package moodle wraps the external Moodle library behind one interface so the
// application never talks to Moodle directly.
package moodle

import "io"

type Course struct {
	ID        int
	Name      string
	Shortname string
	Semester  string
	// Active is Moodle's own answer: a course with no end date or one still to
	// come is running, everything else has ended.
	Active bool
}

type File struct {
	Name string
	// Title is the name a human gave the activity, used where the file name
	// itself says nothing - a Moodle page is always index.html.
	Title    string
	URL      string // identifies the file in Moodle across syncs
	Mime     string
	Size     int64
	Modified int64 // unix seconds, as reported by Moodle
}

// Source is the MoodleSource the whole application programs against; Client is
// its implementation, and tests substitute their own.
type Source interface {
	Courses() ([]Course, error)
	Files(courseID int) ([]File, error)
	// CourseText is the text of the course page itself - section summaries and
	// activity descriptions - which is not a file anywhere.
	CourseText(courseID int) (string, error)
	Download(f File) (io.ReadCloser, error)
}
