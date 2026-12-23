package appdata

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

const (
	DefaultQueryRows  = 50
	MaxQueryRows      = 200
	DefaultQueryBytes = 64 << 10
	MaxQueryBytes     = 256 << 10
	maxQueryLength    = 4096
	queryTimeout      = 3 * time.Second

	// DefaultSQLiteSnapshotBytes is the default bound for a governed write's
	// pre-write backup image and for legacy max_snapshot_bytes validation. A
	// caller may explicitly request a larger bound up to MaxSQLiteSnapshotBytes.
	DefaultSQLiteSnapshotBytes int64 = 32 << 20
	// MaxSQLiteSnapshotBytes is the elevated upper bound for an explicit
	// max_snapshot_bytes request.
	MaxSQLiteSnapshotBytes int64 = 512 << 20
	// SQLiteSnapshotChunkBytes is the streaming digest/copy increment used when
	// a pre-write image or backup is hashed or transferred in bounded chunks.
	SQLiteSnapshotChunkBytes int64 = 4 << 20
)

var (
	ErrNotSQLite     = errors.New("app-data path is not a SQLite database")
	ErrInvalidQuery  = errors.New("invalid app-data SQL query")
	ErrQueryTooLarge = errors.New("app-data query result exceeds the byte limit")
	// ErrSnapshotTooLarge is returned when a SQLite database plus companions
	// exceeds the requested snapshot bound.
	ErrSnapshotTooLarge = errors.New("app-data SQLite snapshot exceeds the allowed limit")
	// ErrInvalidSnapshotLimit is returned when a requested snapshot bound is
	// negative or above MaxSQLiteSnapshotBytes.
	ErrInvalidSnapshotLimit = errors.New("invalid app-data snapshot limit")
)

// NormalizeSnapshotLimit applies the default snapshot bound and the explicit
// elevated upper bound. A zero limit uses DefaultSQLiteSnapshotBytes.
func NormalizeSnapshotLimit(limit int64) (int64, error) {
	if limit == 0 {
		return DefaultSQLiteSnapshotBytes, nil
	}
	if limit < 0 || limit > MaxSQLiteSnapshotBytes {
		return 0, fmt.Errorf("%w: must be between 0 and %d bytes", ErrInvalidSnapshotLimit, MaxSQLiteSnapshotBytes)
	}
	return limit, nil
}

// QueryResult is one bounded, read-only SQL query result. Values mirror
// encoding/json-compatible scalars: nil, int64, float64, string or bool.
// SQLite BLOB values are returned as base64 strings.
type QueryResult struct {
	Path      string
	Columns   []string
	Rows      [][]any
	Truncated bool
}

// ValidateSQLiteQuery reports whether query is one bounded read-only SELECT or
// WITH statement accepted by QuerySQLite and QuerySQLiteSnapshot.
func ValidateSQLiteQuery(query string) error {
	return validateReadOnlyQuery(query)
}

func normalizeQueryLimits(maxRows, maxBytes int) (int, int, error) {
	if maxRows <= 0 {
		maxRows = DefaultQueryRows
	}
	if maxRows > MaxQueryRows {
		return 0, 0, fmt.Errorf("app-data query row limit must be at most %d", MaxQueryRows)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultQueryBytes
	}
	if maxBytes > MaxQueryBytes {
		return 0, 0, fmt.Errorf("app-data query byte limit must be at most %d", MaxQueryBytes)
	}
	return maxRows, maxBytes, nil
}

// QuerySQLite runs one bounded read-only SELECT/WITH query against a SQLite
// database below the declared roots. The path rules match ReadFile: an empty
// path, directory, traversal or outside-root symlink is refused. The database
// is opened with mode=ro and PRAGMA query_only=ON, so a mutating statement
// fails at the engine even before the statement validator rejects it.
func QuerySQLite(ctx context.Context, roots []string, relative, query string, maxRows, maxBytes int) (QueryResult, error) {
	relative, err := ValidateRelative(strings.TrimSpace(relative))
	if err != nil {
		return QueryResult{}, err
	}
	if relative == "" {
		return QueryResult{}, ErrInvalidPath
	}
	maxRows, maxBytes, err = normalizeQueryLimits(maxRows, maxBytes)
	if err != nil {
		return QueryResult{}, err
	}
	if err := validateReadOnlyQuery(query); err != nil {
		return QueryResult{}, err
	}
	resolved, err := resolveRegular(roots, relative)
	if err != nil {
		return QueryResult{}, err
	}
	if !isSQLite(resolved) {
		return QueryResult{}, ErrNotSQLite
	}
	return querySQLitePath(ctx, resolved, query, maxRows, maxBytes, true)
}

// QuerySQLiteSnapshot runs one bounded read-only SELECT/WITH query against a
// SQLite file the caller owns (for example a bounded snapshot copied from a
// device). It checks the absolute clean path, regular-file type and SQLite
// header, but does not confine the path to declared roots; callers must only
// pass a private temporary copy, never a live application database. The copy is
// opened read-write with query_only=ON so SQLite may recover a copied WAL
// inside the caller-owned snapshot; the query itself cannot write.
func QuerySQLiteSnapshot(ctx context.Context, path, query string, maxRows, maxBytes int) (QueryResult, error) {
	maxRows, maxBytes, err := normalizeQueryLimits(maxRows, maxBytes)
	if err != nil {
		return QueryResult{}, err
	}
	if err := validateReadOnlyQuery(query); err != nil {
		return QueryResult{}, err
	}
	if err := validateSnapshotFile(path); err != nil {
		return QueryResult{}, err
	}
	return querySQLitePath(ctx, path, query, maxRows, maxBytes, false)
}

func validateSnapshotFile(path string) error {
	if path == "" || len(path) > 4096 || strings.ContainsRune(path, 0) || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return ErrInvalidPath
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrNotRegular
	}
	if !isSQLite(path) {
		return ErrNotSQLite
	}
	return nil
}

func querySQLitePath(ctx context.Context, resolved, query string, maxRows, maxBytes int, readOnly bool) (QueryResult, error) {
	u := url.URL{Scheme: "file", Path: resolved}
	values := url.Values{}
	if readOnly {
		values.Set("mode", "ro")
	} else {
		values.Set("mode", "rw")
	}
	values.Add("_pragma", "query_only(ON)")
	values.Add("_pragma", "busy_timeout(2000)")
	values.Add("_pragma", "trusted_schema(OFF)")
	u.RawQuery = values.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return QueryResult{}, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	queryCtx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	rows, err := db.QueryContext(queryCtx, query)
	if err != nil {
		return QueryResult{}, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return QueryResult{}, err
	}
	result := QueryResult{Path: resolved, Columns: columns}
	total := 0
	for rows.Next() {
		if len(result.Rows) >= maxRows {
			result.Truncated = true
			break
		}
		raw := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range raw {
			pointers[i] = &raw[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			return QueryResult{}, err
		}
		row := make([]any, len(columns))
		rowSize := 16
		for i, value := range raw {
			normalized, size := normalizeCell(value)
			row[i] = normalized
			rowSize += size + 16
		}
		if rowSize > maxBytes || total+rowSize > maxBytes {
			if len(result.Rows) == 0 {
				return QueryResult{}, ErrQueryTooLarge
			}
			result.Truncated = true
			break
		}
		result.Rows = append(result.Rows, row)
		total += rowSize
	}
	if err := rows.Err(); err != nil {
		return QueryResult{}, err
	}
	return result, nil
}

func normalizeCell(value any) (any, int) {
	switch typed := value.(type) {
	case nil:
		return nil, 0
	case int64:
		return typed, len(fmt.Sprint(typed))
	case float64:
		return typed, len(fmt.Sprint(typed))
	case bool:
		return typed, 1
	case string:
		return typed, len(typed)
	case []byte:
		encoded := base64.StdEncoding.EncodeToString(typed)
		return encoded, len(encoded)
	case time.Time:
		formatted := typed.UTC().Format(time.RFC3339Nano)
		return formatted, len(formatted)
	default:
		formatted := fmt.Sprint(typed)
		return formatted, len(formatted)
	}
}

// resolveRegular resolves a clean relative path inside the first declared root
// that has it, refusing paths and symlinks that resolve outside their root.
func resolveRegular(roots []string, relative string) (string, error) {
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
			return "", ErrInvalidRoot
		}
		resolvedRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", err
		}
		rootInfo, err := os.Stat(resolvedRoot)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", err
		}
		if !rootInfo.IsDir() {
			continue
		}
		target := filepath.Join(resolvedRoot, filepath.FromSlash(relative))
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", err
		}
		if !withinRoot(resolvedRoot, resolved) {
			return "", ErrInvalidPath
		}
		info, err := os.Stat(resolved)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", ErrNotRegular
		}
		return resolved, nil
	}
	return "", os.ErrNotExist
}

// validateReadOnlyQuery accepts exactly one read-only statement. It skips
// comments and quoted literals while scanning tokens, so keywords inside a
// string are harmless, and rejects a second statement or a schema/file
// directive such as ATTACH or PRAGMA.
func validateReadOnlyQuery(query string) error {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" || len(trimmed) > maxQueryLength || !utf8.ValidString(trimmed) || strings.ContainsRune(trimmed, 0) {
		return ErrInvalidQuery
	}
	tokens, err := scanQueryTokens(trimmed)
	if err != nil {
		return err
	}
	if len(tokens) == 0 {
		return ErrInvalidQuery
	}
	first := strings.ToUpper(tokens[0])
	if first != "SELECT" && first != "WITH" {
		return ErrInvalidQuery
	}
	denied := map[string]bool{
		"INSERT": true, "UPDATE": true, "DELETE": true, "REPLACE": true,
		"CREATE": true, "DROP": true, "ALTER": true, "ATTACH": true,
		"DETACH": true, "PRAGMA": true, "VACUUM": true, "REINDEX": true,
		"ANALYZE": true, "BEGIN": true, "COMMIT": true, "ROLLBACK": true,
		"SAVEPOINT": true, "RELEASE": true, "LOAD_EXTENSION": true,
	}
	for _, token := range tokens {
		if denied[strings.ToUpper(token)] {
			return ErrInvalidQuery
		}
	}
	return nil
}

// scanQueryTokens returns word tokens and rejects a statement terminator other
// than an optional one at the very end.
func scanQueryTokens(query string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			tokens = append(tokens, current.String())
			current.Reset()
		}
	}
	runes := []rune(query)
	for i := 0; i < len(runes); i++ {
		ch := runes[i]
		switch {
		case ch == '-' && i+1 < len(runes) && runes[i+1] == '-':
			flush()
			for i < len(runes) && runes[i] != '\n' {
				i++
			}
		case ch == '/' && i+1 < len(runes) && runes[i+1] == '*':
			flush()
			i += 2
			for i+1 < len(runes) && !(runes[i] == '*' && runes[i+1] == '/') {
				i++
			}
			if i+1 >= len(runes) {
				return nil, ErrInvalidQuery
			}
			i++
		case ch == '\'' || ch == '"' || ch == '`':
			flush()
			quote := ch
			i++
			closed := false
			for i < len(runes) {
				if runes[i] == quote {
					if i+1 < len(runes) && runes[i+1] == quote {
						i += 2
						continue
					}
					closed = true
					break
				}
				i++
			}
			if !closed {
				return nil, ErrInvalidQuery
			}
		case ch == ';':
			flush()
			rest := strings.TrimSpace(string(runes[i+1:]))
			if rest != "" {
				return nil, ErrInvalidQuery
			}
			return tokens, nil
		case unicode.IsLetter(ch) || unicode.IsDigit(ch) || ch == '_':
			current.WriteRune(ch)
		default:
			flush()
		}
	}
	flush()
	return tokens, nil
}
