package moodle

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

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

// Files asks for the course contents and flattens them here instead of letting
// the library do it, because the library's flat list drops the names of the
// activity and the section - and a Moodle page is always called index.html, so
// without them a course looks like fifty files of the same name.
func (c *Client) Files(courseID int) ([]File, error) {
	var files []File
	err := c.call(func(baseURL, token string) error {
		raw, err := lib.CallAPI(baseURL, token, "core_course_get_contents", url.Values{
			"courseid": {strconv.Itoa(courseID)},
		})
		if err != nil {
			return err
		}
		var sections []lib.Section
		if err := json.Unmarshal(raw, &sections); err != nil {
			return fmt.Errorf("parse contents of course %d: %w", courseID, err)
		}
		files = filesOf(sections)
		return nil
	})
	return files, err
}

func filesOf(sections []lib.Section) []File {
	var files []File
	for _, section := range sections {
		for _, activity := range section.Modules {
			for _, f := range activity.Contents {
				if f.Fileurl == "" {
					continue
				}
				files = append(files, File{
					Name:     f.Filename,
					Title:    title(activity, f),
					URL:      f.Fileurl,
					Mime:     f.Mimetype,
					Size:     int64(f.Filesize),
					Modified: f.TimeModified,
				})
			}
		}
	}
	return files
}

// title names a file for a reader when its own name says nothing: Moodle stores
// every page as index.html, and the name a human gave it is the activity's.
func title(activity lib.Module, f lib.File) string {
	name := strings.TrimSpace(activity.Name)
	if name == "" || !generic(f.Filename) {
		return ""
	}
	if len(activity.Contents) > 1 {
		return name + " (" + f.Filename + ")"
	}
	return name
}

func generic(filename string) bool {
	switch strings.ToLower(filename) {
	case "index.html", "index.htm", "content.html", "":
		return true
	}
	return false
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

// DocType maps a MIME type to the short document type used for display. The
// library answers "other" for everything textual, which is the one group a
// reader can do something with, so those are named here. Moodle does not always
// send a type, and then the name has to say it.
func DocType(mime, filename string) string {
	switch {
	case strings.Contains(mime, "html"):
		return "html"
	case strings.Contains(mime, "markdown"):
		return "markdown"
	case strings.HasPrefix(mime, "text/"):
		return "text"
	}
	if kind := lib.DocTypeFromMime(mime); kind != "other" && kind != "" {
		return kind
	}
	switch strings.ToLower(filename[strings.LastIndex(filename, ".")+1:]) {
	case "txt", "csv", "log", "tex":
		return "text"
	case "md", "markdown":
		return "markdown"
	case "html", "htm":
		return "html"
	}
	return "other"
}
