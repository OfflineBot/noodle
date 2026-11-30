package moodle

import (
	"bytes"
	"fmt"
	"io"
	"time"
)

// Mock serves fixed example data so the application runs without Moodle access.
type Mock struct {
	courses []Course
	files   map[int][]File
	bodies  map[string][]byte
}

func NewMock() *Mock {
	modified := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC).Unix()
	m := &Mock{
		courses: []Course{
			{ID: 101, Name: "Theoretische Informatik", Shortname: "TheoInf", Semester: "WiSe 2026/2027"},
			{ID: 102, Name: "Datenbanken", Shortname: "DB", Semester: "WiSe 2026/2027"},
		},
		files:  map[int][]File{},
		bodies: map[string][]byte{},
	}
	m.add(101, "vorlesung-01-automaten.txt", "Automaten\n\nEin DEA ist ein Tupel (Q, Sigma, delta, q0, F).", modified)
	m.add(101, "uebungsblatt-01.txt", "Aufgabe 1: Konstruiere einen DEA fuer die Sprache aller Woerter mit gerader Anzahl a.", modified)
	m.add(102, "vorlesung-01-sql.txt", "SQL\n\nSELECT, JOIN, GROUP BY und Normalformen.", modified)
	m.add(102, "probeklausur-2025.txt", "Probeklausur Datenbanken 2025\n\nAufgabe 1 (10 Punkte): Normalisiere das Schema bis 3NF.", modified)
	return m
}

func (m *Mock) add(courseID int, name, body string, modified int64) {
	url := fmt.Sprintf("https://moodle.example/mock/%d/%s", courseID, name)
	m.files[courseID] = append(m.files[courseID], File{
		Name:     name,
		URL:      url,
		Mime:     "text/plain",
		Size:     int64(len(body)),
		Modified: modified,
	})
	m.bodies[url] = []byte(body)
}

func (m *Mock) Courses() ([]Course, error) { return m.courses, nil }

func (m *Mock) Files(courseID int) ([]File, error) { return m.files[courseID], nil }

func (m *Mock) Download(f File) (io.ReadCloser, error) {
	body, ok := m.bodies[f.URL]
	if !ok {
		return nil, fmt.Errorf("mock: unknown file %q", f.URL)
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}
