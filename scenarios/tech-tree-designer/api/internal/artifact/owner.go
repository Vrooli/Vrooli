package artifact

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"

	"github.com/vrooli/api-core/database"
)

// A file operation is a conditional installation of one approved text file.
// The durable source receipt is independent of the calling review journal.
const Schema = `
CREATE TABLE IF NOT EXISTS artifact_installation (
 operation TEXT PRIMARY KEY,
 name TEXT NOT NULL,
 expected_digest TEXT NOT NULL,
 expected_mode TEXT NOT NULL,
 proposed_digest TEXT NOT NULL,
 stage TEXT NOT NULL,
 actor TEXT NOT NULL,
 receipt TEXT NOT NULL DEFAULT ''
) WITHOUT ROWID;
`

type Request struct {
	Operation, Path, ExpectedDigest, ExpectedMode, Digest, Text, Actor string
	// Recheck the verified grant immediately before changing a destination.
	Authorize func(context.Context) error
}

var ErrConflict = errors.New("the artifact base, permissions or path changed")
var ErrUnknown = errors.New("owner confirmation unavailable")

type Store struct {
	db   database.SQLTxExecutor
	root string
	mu   sync.Mutex
}

func NewStore(db database.SQLTxExecutor, root string) *Store { return &Store{db: db, root: root} }

func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Descend one component at a time, rejecting symbolic parents and pinning
// each directory before continuing. The final root also bounds link/rename.
func (s *Store) parent(name string, create bool) (*os.Root, error) {
	if !SafePath(name) {
		return nil, ErrConflict
	}
	root, err := os.OpenRoot(s.root)
	if err != nil {
		return nil, err
	}
	dir := path.Dir(name)
	if dir == "." {
		return root, nil
	}
	for _, part := range strings.Split(dir, "/") {
		info, err := root.Lstat(part)
		if errors.Is(err, fs.ErrNotExist) && create {
			if err = root.Mkdir(part, 0755); err == nil || errors.Is(err, fs.ErrExist) {
				info, err = root.Lstat(part)
			}
		}
		if err != nil || !info.IsDir() {
			root.Close()
			return nil, ErrConflict
		}
		sub, err := root.OpenRoot(part)
		root.Close()
		if err != nil {
			return nil, ErrConflict
		}
		current, err := sub.Stat(".")
		if err != nil || !os.SameFile(info, current) {
			sub.Close()
			return nil, ErrConflict
		}
		root = sub
	}
	return root, nil
}

func matches(root *os.Root, name, digest, mode string) bool {
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return digest == "" && mode == ""
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > MaxFile || digest == "" || fmt.Sprintf("%04o", info.Mode().Perm()) != mode {
		return false
	}
	file, err := root.Open(name)
	if err != nil {
		return false
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(info, after) {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(file, MaxFile+1))
	return err == nil && hash(b) == digest
}

func (s *Store) Lookup(ctx context.Context, operation string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lookup(ctx, operation)
}

func (s *Store) lookup(ctx context.Context, operation string) (string, error) {
	var name, base, mode, digest, stage, receipt string
	err := s.db.QueryRowContext(ctx, `SELECT name,expected_digest,expected_mode,proposed_digest,stage,receipt FROM artifact_installation WHERE operation=?`, operation).Scan(&name, &base, &mode, &digest, &stage, &receipt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil || receipt != "" {
		return receipt, err
	}
	root, err := s.parent(name, false)
	if err != nil {
		return "", ErrUnknown
	}
	defer root.Close()
	file := path.Base(name)
	target, err1 := root.Lstat(file)
	staged, err2 := root.Lstat(stage)
	// An identical value from another editor is not a receipt. A retained
	// hard link proves that our exact installation reached this destination.
	if err1 == nil && err2 == nil && os.SameFile(target, staged) && matches(root, file, digest, outputMode(mode)) {
		return s.finish(ctx, root, operation, digest, stage)
	}
	if matches(root, file, base, mode) {
		if _, err := root.Lstat(stage + ".old"); errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
	}
	return "", ErrUnknown
}

func outputMode(mode string) string {
	if mode == "" {
		return "0644"
	}
	return mode
}

func (s *Store) finish(ctx context.Context, dir *os.Root, operation, digest, stage string) (string, error) {
	receipt := "file/" + operation + "@" + digest
	if _, err := s.db.ExecContext(ctx, `UPDATE artifact_installation SET receipt=? WHERE operation=?`, receipt, operation); err != nil {
		return "", err
	}
	// The exact original bytes are already retained by the proposal.
	_ = dir.Remove(stage)
	_ = dir.Remove(stage + ".old")
	return receipt, nil
}

func (s *Store) Install(ctx context.Context, r Request) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Operation == "" || r.Actor == "" || !SafePath(r.Path) || r.Digest != hash([]byte(r.Text)) || r.Authorize == nil {
		return "", ErrConflict
	}
	if err := CheckText(r.Text); err != nil {
		return "", err
	}
	mode, err := strconv.ParseUint(outputMode(r.ExpectedMode), 8, 32)
	if err != nil || mode & ^uint64(0666) != 0 || mode&0200 == 0 {
		return "", ErrConflict
	}
	if err := r.Authorize(ctx); err != nil {
		return "", err
	}
	var previousPath, previousDigest, previousBase, previousMode string
	err = s.db.QueryRowContext(ctx, `SELECT name,proposed_digest,expected_digest,expected_mode FROM artifact_installation WHERE operation=?`, r.Operation).Scan(&previousPath, &previousDigest, &previousBase, &previousMode)
	if err == nil {
		if previousPath != r.Path || previousDigest != r.Digest || previousBase != r.ExpectedDigest || previousMode != r.ExpectedMode {
			return "", ErrConflict
		}
		receipt, err := s.lookup(ctx, r.Operation)
		if err != nil || receipt != "" {
			return receipt, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	root, err := s.parent(r.Path, true)
	if err != nil {
		return "", err
	}
	defer root.Close()
	name := path.Base(r.Path)
	if !matches(root, name, r.ExpectedDigest, r.ExpectedMode) {
		return "", ErrConflict
	}
	stage := ".atlas-" + rand.Text()
	file, err := root.OpenFile(stage, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	if _, err = file.WriteString(r.Text); err == nil {
		err = file.Chmod(fs.FileMode(mode))
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		_ = root.Remove(stage)
		return "", errors.Join(err, closeErr)
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO artifact_installation(operation,name,expected_digest,expected_mode,proposed_digest,stage,actor)
  VALUES(?,?,?,?,?,?,?) ON CONFLICT(operation) DO UPDATE SET stage=excluded.stage,actor=excluded.actor WHERE receipt=''`,
		r.Operation, r.Path, r.ExpectedDigest, r.ExpectedMode, r.Digest, stage, r.Actor)
	if err != nil {
		_ = root.Remove(stage)
		return "", err
	}
	if err = r.Authorize(ctx); err != nil {
		_ = root.Remove(stage)
		return "", err
	}
	// Reserve the actual prior inode before checking its bytes. Linking has
	// create-only semantics, so a late competing writer always wins the path.
	if r.ExpectedDigest != "" {
		if err = root.Rename(name, stage+".old"); err != nil {
			_ = root.Remove(stage)
			return "", ErrConflict
		}
		if !matches(root, stage+".old", r.ExpectedDigest, r.ExpectedMode) {
			if err = root.Link(stage+".old", name); err != nil {
				return "", ErrUnknown
			}
			_ = root.Remove(stage + ".old")
			_ = root.Remove(stage)
			return "", ErrConflict
		}
	}
	if err = root.Link(stage, name); err != nil {
		if r.ExpectedDigest != "" {
			if restore := root.Link(stage+".old", name); restore != nil {
				return "", ErrUnknown
			}
			_ = root.Remove(stage + ".old")
		}
		_ = root.Remove(stage)
		return "", ErrConflict
	}
	directory, err := root.Open(".")
	if err != nil {
		return "", ErrUnknown
	}
	err = directory.Sync()
	_ = directory.Close()
	if err != nil {
		return "", ErrUnknown
	}
	return s.finish(ctx, root, r.Operation, r.Digest, stage)
}
