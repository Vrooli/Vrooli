package library

import (
	"context"
	"encoding/base64"
	"time"
)

func libraryRows[T any](ctx context.Context, db SQLReader, scan func(rowScanner) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []T{}
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func libraryPage[T any](ctx context.Context, db SQLReader, limit, fallback int, scan func(rowScanner) (T, error), cursor func(T) string, query string, args ...any) ([]T, string, error) {
	if limit <= 0 {
		limit = fallback
	}
	limit = min(limit, maxPageSize)
	items, err := libraryRows(ctx, db, scan, query+" LIMIT ?", append(args, limit+1)...)
	if err != nil || len(items) <= limit {
		return items, "", err
	}
	return items[:limit], cursor(items[limit-1]), nil
}

func canonicalFolderPath(path string) bool {
	canonical, err := NormalizeRelativePath(path)
	return err == nil && path == canonical
}

func validFolderTimestamp(s string) bool {
	_, err := time.Parse(timestampFormat, s)
	return err == nil
}

func folderTimestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timestampFormat)
}

func pathCursor(path string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(path))
}
func readPathCursor(cursor string) (string, error) {
	if cursor == "" {
		return "", nil
	}
	raw, err := decodeFolderCursor(cursor)
	if err != nil || !canonicalFolderPath(string(raw)) {
		return "", ErrInvalidCursor
	}
	return string(raw), nil
}

func decodeFolderCursor(cursor string) ([]byte, error) {
	if len(cursor) > 2048 {
		return nil, ErrInvalidCursor
	}
	return base64.RawURLEncoding.DecodeString(cursor)
}
