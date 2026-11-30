// Package moodle wraps the external Moodle library behind one interface so the
// application never talks to Moodle directly.
package moodle

import "io"

type Course struct {
	ID        int
	Name      string
	Shortname string
	Semester  string
}

type File struct {
	Name     string
	URL      string // identifies the file in Moodle across syncs
	Mime     string
	Size     int64
	Modified int64 // unix seconds, as reported by Moodle
}

// Source is the MoodleSource the whole application programs against: the real
// client in client.go and the mock in mock.go are its two implementations.
type Source interface {
	Courses() ([]Course, error)
	Files(courseID int) ([]File, error)
	Download(f File) (io.ReadCloser, error)
}
