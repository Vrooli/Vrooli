package library

import (
	"context"
	"os"
)

// IconRoute is where this API serves an app's own picture.
const IconRoute = "/api/v1/library/icons/"

const largestIcon = 2 << 20

// IconPath is the address of one app's picture. An answer from another computer
// gets that computer's name added to it on the way.
func IconPath(id string) string { return IconRoute + id }

// Icon returns an app's own picture. Only files the library found itself are
// read; the id is looked up and never used as a path.
func (l *Library) Icon(ctx context.Context, id string) ([]byte, error) {
	now, err := l.look(ctx)
	if err != nil {
		return nil, err
	}
	path := now.files.apps[id].icon
	if path == "" {
		return nil, ErrNotFound
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > largestIcon {
		return nil, ErrNotFound
	}
	return os.ReadFile(path)
}
