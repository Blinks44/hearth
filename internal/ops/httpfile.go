package ops

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// SaveHTTPFilePlan prepares a reviewed Plan to write or create a standard
// .http request file using FileEdit (diff preview + automatic backup).
func SaveHTTPFilePlan(title, path, after string) (Plan, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return Plan{}, errors.New("save .http file: empty path")
	}
	clean := filepath.Clean(path)
	var before string
	isNew := false
	data, err := os.ReadFile(clean)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			isNew = true
		} else {
			return Plan{}, fmt.Errorf("read %s: %w", clean, err)
		}
	} else {
		before = string(data)
	}
	if title == "" {
		title = "Save " + filepath.Base(clean)
	}
	edit := &FileEdit{
		Path:   clean,
		Before: before,
		After:  after,
		New:    isNew,
	}
	return Plan{
		Title: title,
		Steps: []Step{{Edit: edit}},
	}, nil
}
