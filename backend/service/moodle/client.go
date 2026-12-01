package moodle

import (
	"errors"
	"io"

	lib "github.com/OfflineBot/nicht-libs/moodle"
)

// Client is the Source backed by the external Moodle library. It takes its
// credentials from the Account the user set up in the frontend.
type Client struct {
	account *Account
}

func NewClient(account *Account) *Client {
	return &Client{account: account}
}

// Ready reports whether a Moodle connection has been set up in the frontend.
func (c *Client) Ready() error {
	status, err := c.account.Status()
	if err != nil {
		return err
	}
	if !status.Configured {
		return ErrNoAccount
	}
	return nil
}

// call runs a library call with the current token and retries once with a fresh
// token when Moodle rejects the stored one.
func (c *Client) call(fn func(baseURL, token string) error) error {
	baseURL, token, err := c.account.session()
	if err != nil {
		return err
	}
	if err := fn(baseURL, token); err == nil || !errors.Is(err, lib.ErrAuthFailed) {
		return err
	}

	baseURL, token, err = c.account.refresh()
	if err != nil {
		return err
	}
	return fn(baseURL, token)
}

func (c *Client) Courses() ([]Course, error) {
	var courses []Course
	err := c.call(func(baseURL, token string) error {
		raw, err := lib.GetCourses(baseURL, token)
		if err != nil {
			return err
		}
		courses = courses[:0]
		for _, r := range raw {
			courses = append(courses, Course{
				ID:        r.ID,
				Name:      r.Fullname,
				Shortname: r.Shortname,
				Semester:  r.Semester,
				Active:    r.IsCurrent,
			})
		}
		return nil
	})
	return courses, err
}

func (c *Client) Files(courseID int) ([]File, error) {
	var files []File
	err := c.call(func(baseURL, token string) error {
		raw, err := lib.GetCourseFiles(baseURL, token, courseID)
		if err != nil {
			return err
		}
		files = files[:0]
		for _, r := range raw {
			files = append(files, File{
				Name:     r.Filename,
				URL:      r.Fileurl,
				Mime:     r.Mimetype,
				Size:     int64(r.Filesize),
				Modified: r.TimeModified,
			})
		}
		return nil
	})
	return files, err
}

func (c *Client) Download(f File) (io.ReadCloser, error) {
	var body io.ReadCloser
	err := c.call(func(_, token string) error {
		stream, _, err := lib.DownloadFile(token, f.URL)
		if err != nil {
			return err
		}
		body = stream
		return nil
	})
	return body, err
}

// DocType maps a MIME type to the short document type used for display.
func DocType(mime string) string { return lib.DocTypeFromMime(mime) }
