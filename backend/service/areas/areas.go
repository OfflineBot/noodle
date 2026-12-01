// Package areas holds the registry of the content areas a module is split into.
// Frontend, REST API and MCP all iterate this registry instead of hardcoding
// the area names, so a further area only has to be registered here.
package areas

import "fmt"

type Area interface {
	Key() string
	Title() string
	// ReadOnly reports whether only the Moodle sync may write this area.
	ReadOnly() bool
	// Kinds lists the allowed kinds; empty means any kind is accepted.
	Kinds() []string
	AllowsFiles() bool
}

const (
	Original  = "original"
	Exercises = "exercises"
	Exams     = "exams"
	AI        = "ai"
	Own       = "own"
)

// Kinds of the "own content" area, as the four subsections it is split into.
const (
	KindProfHints = "prof_hints"
	KindOldExam   = "old_exam"
	KindNote      = "note"
	KindEmail     = "email"
)

type area struct {
	key         string
	title       string
	readOnly    bool
	kinds       []string
	allowsFiles bool
}

func (a area) Key() string       { return a.key }
func (a area) Title() string     { return a.title }
func (a area) ReadOnly() bool    { return a.readOnly }
func (a area) Kinds() []string   { return a.kinds }
func (a area) AllowsFiles() bool { return a.allowsFiles }

// Every area holds files: an exercise sheet or a practice exam arrives as a pdf
// or a spreadsheet as often as it arrives as markdown.
var registry = []Area{
	area{key: Original, title: "Original", readOnly: true, allowsFiles: true},
	area{key: Exercises, title: "Exercises", allowsFiles: true},
	area{key: Exams, title: "Practice exams", allowsFiles: true},
	area{key: AI, title: "AI area", allowsFiles: true},
	area{key: Own, title: "Own content", allowsFiles: true, kinds: []string{
		KindProfHints, KindOldExam, KindNote, KindEmail,
	}},
}

func All() []Area { return registry }

func Get(key string) (Area, error) {
	for _, a := range registry {
		if a.Key() == key {
			return a, nil
		}
	}
	return nil, fmt.Errorf("unknown area %q", key)
}

// Writable returns the area when it accepts writes from the API, MCP or the frontend.
func Writable(key string) (Area, error) {
	a, err := Get(key)
	if err != nil {
		return nil, err
	}
	if a.ReadOnly() {
		return nil, fmt.Errorf("area %q is written by the sync only", key)
	}
	return a, nil
}

// ValidKind checks a kind against the area's list; areas without a list take any kind.
func ValidKind(a Area, kind string) error {
	allowed := a.Kinds()
	if len(allowed) == 0 {
		return nil
	}
	for _, k := range allowed {
		if k == kind {
			return nil
		}
	}
	return fmt.Errorf("area %q does not allow kind %q", a.Key(), kind)
}
