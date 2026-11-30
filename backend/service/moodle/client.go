package moodle

import (
	"io"

	lib "github.com/OfflineBot/nicht-libs/moodle"
)

// Client is the Source backed by the external Moodle library.
type Client struct {
	baseURL string
	token   string
}

func NewClient(baseURL, token string) *Client {
	return &Client{baseURL: baseURL, token: token}
}

func (c *Client) Courses() ([]Course, error) {
	raw, err := lib.GetCourses(c.baseURL, c.token)
	if err != nil {
		return nil, err
	}
	courses := make([]Course, 0, len(raw))
	for _, r := range raw {
		courses = append(courses, Course{
			ID:        r.ID,
			Name:      r.Fullname,
			Shortname: r.Shortname,
			Semester:  r.Semester,
		})
	}
	return courses, nil
}

func (c *Client) Files(courseID int) ([]File, error) {
	raw, err := lib.GetCourseFiles(c.baseURL, c.token, courseID)
	if err != nil {
		return nil, err
	}
	files := make([]File, 0, len(raw))
	for _, r := range raw {
		files = append(files, File{
			Name:     r.Filename,
			URL:      r.Fileurl,
			Mime:     r.Mimetype,
			Size:     int64(r.Filesize),
			Modified: r.TimeModified,
		})
	}
	return files, nil
}

func (c *Client) Download(f File) (io.ReadCloser, error) {
	body, _, err := lib.DownloadFile(c.token, f.URL)
	return body, err
}

// DocType maps a MIME type to the short document type used for display.
func DocType(mime string) string { return lib.DocTypeFromMime(mime) }
