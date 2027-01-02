package folders

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const (
	manifestName = "manifest"
	piecesName   = "pieces"
)

// LeftOut is something in the folder that has no meaning on another computer.
type LeftOut struct {
	Path string `json:"path"`
	// link_leaves_folder, not_a_file or already_home.
	Why string `json:"why"`
}

// maxLeftOut bounds the list kept for a person. Count keeps the true number.
const maxLeftOut = 100

type LeftOutList struct {
	Count int64     `json:"count"`
	First []LeftOut `json:"first,omitempty"`
}

func (l *LeftOutList) add(name, why string) {
	l.Count++
	if len(l.First) < maxLeftOut {
		l.First = append(l.First, LeftOut{Path: name, Why: why})
	}
}

// Scan reads the folder once and writes its manifest and piece hashes into
// workDir. Links that leave the folder and special files are left out and
// reported. Anything else that cannot be read fails the scan, so a copy is
// never quietly smaller than its source. Of home, names directly in the folder
// that the other side has already, nothing is read, and each is reported.
func Scan(ctx context.Context, folder, workDir string, home ...string) (Description, LeftOutList, error) {
	var left LeftOutList
	info, err := os.Stat(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return Description{}, left, refuse(ReasonMissing, "%s is not there", folder)
	}
	if err != nil {
		return Description{}, left, refuse(ReasonCannotRead, "%s: %v", folder, err)
	}
	if !info.IsDir() {
		return Description{}, left, refuse(ReasonMissing, "%s is not a folder", folder)
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return Description{}, left, refuse(ReasonCannotRead, "%s: %v", folder, err)
	}
	defer root.Close()
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return Description{}, left, refuse(ReasonCannotWrite, "%v", err)
	}

	manifest, err := newHashedFile(filepath.Join(workDir, manifestName))
	if err != nil {
		return Description{}, left, err
	}
	defer manifest.close()
	pieces, err := newHashedFile(filepath.Join(workDir, piecesName))
	if err != nil {
		return Description{}, left, err
	}
	defer pieces.close()

	d := Description{PieceSize: PieceSize, RootMode: uint32(info.Mode().Perm())}
	cutter := &pieceCutter{out: pieces, sum: sha256.New()}
	encoder := json.NewEncoder(manifest)
	encoder.SetEscapeHTML(false)
	contents := sha256.New()
	same := json.NewEncoder(contents)
	same.SetEscapeHTML(false)
	buffer := make([]byte, 1<<20)

	for _, name := range home {
		left.add(name, AlreadyHome)
	}
	err = fs.WalkDir(root.FS(), ".", func(name string, item fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return refuse(ReasonCannotRead, "%s: %v", name, walkErr)
		}
		if name == "." {
			return nil
		}
		if slices.Contains(home, name) {
			if item.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if halfArrived(name) {
			// Another folder on its way in. It is nobody's file yet.
			if item.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if isMark(name) {
			return nil
		}
		if err := CheckPath(runtime.GOOS, name); err != nil {
			return err
		}
		about, err := item.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return refuse(ReasonChanged, "%s went away while it was being read", name)
		}
		if err != nil {
			return refuse(ReasonCannotRead, "%s: %v", name, err)
		}
		e := Entry{Path: name, Mode: uint32(about.Mode().Perm())}
		switch {
		case about.IsDir():
			e.Kind = KindDir
			d.Dirs++
		case about.Mode()&fs.ModeSymlink != 0:
			target, err := root.Readlink(filepath.FromSlash(name))
			if err != nil {
				return refuse(ReasonCannotRead, "%s: %v", name, err)
			}
			e.Kind, e.Mode, e.Target = KindLink, 0, filepath.ToSlash(target)
			if CheckLink(runtime.GOOS, name, e.Target) != nil {
				left.add(name, "link_leaves_folder")
				return nil
			}
			d.Links++
		case about.Mode().IsRegular():
			size, sum, err := readFile(ctx, root, name, buffer, cutter)
			if err != nil {
				return err
			}
			e.Kind, e.Size, e.SHA256, e.ModTime = KindFile, size, sum, about.ModTime().UnixNano()
			d.Files++
			d.Bytes += size
		default:
			left.add(name, "not_a_file")
			return nil
		}
		if err := encoder.Encode(e); err != nil {
			return err
		}
		e.Mode, e.ModTime = 0, 0
		return same.Encode(e)
	})
	if err != nil {
		return Description{}, left, err
	}
	if err := cutter.finish(); err != nil {
		return Description{}, left, err
	}
	if d.PiecesSHA256, _, err = pieces.finish(); err != nil {
		return Description{}, left, err
	}
	if d.ManifestSHA256, d.ManifestBytes, err = manifest.finish(); err != nil {
		return Description{}, left, err
	}
	d.Contents = hex.EncodeToString(contents.Sum(nil))
	return d, left, d.Validate()
}

func halfArrived(name string) bool { return strings.HasPrefix(path.Base(name), stagePrefix) }

// Prune removes from a folder what Scan leaves out of one: links that lead
// out of it, and special files. It is for a folder this program just wrote.
func Prune(folder string) error {
	root, err := os.OpenRoot(folder)
	if err != nil {
		return refuse(ReasonMissing, "%v", err)
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(name string, item fs.DirEntry, err error) error {
		if err != nil {
			return refuse(ReasonCannotRead, "%s: %v", name, err)
		}
		switch {
		case item.IsDir(), item.Type().IsRegular():
			return nil
		case item.Type()&fs.ModeSymlink != 0:
			target, err := root.Readlink(filepath.FromSlash(name))
			if err == nil && CheckLink(runtime.GOOS, name, filepath.ToSlash(target)) == nil {
				return nil
			}
		}
		if err := root.Remove(filepath.FromSlash(name)); err != nil {
			return refuse(ReasonCannotWrite, "%s: %v", name, err)
		}
		return nil
	})
}

// Measure adds up a folder without reading its files, to say in advance how
// much a copy needs. A folder that is not there is empty, and only one without
// any file measures nothing. home is as for Scan.
func Measure(ctx context.Context, folder string, home ...string) (int64, error) {
	var bytes int64
	files := false
	err := filepath.WalkDir(folder, func(name string, item fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return refuse(ReasonCannotRead, "%v", err)
		}
		if item.IsDir() && (halfArrived(filepath.ToSlash(name)) || filepath.Dir(name) == filepath.Clean(folder) && slices.Contains(home, item.Name())) {
			return fs.SkipDir
		}
		if item.Type().IsRegular() && !isMark(filepath.ToSlash(name)) {
			if info, err := item.Info(); err == nil {
				bytes, files = bytes+info.Size(), true
			}
		}
		return nil
	})
	if files {
		bytes = max(bytes, 1)
	}
	return bytes, err
}

func readFile(ctx context.Context, root *os.Root, name string, buffer []byte, cutter io.Writer) (int64, string, error) {
	file, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return 0, "", refuse(ReasonCannotRead, "%s: %v", name, err)
	}
	defer file.Close()
	sum := sha256.New()
	size, err := io.CopyBuffer(struct{ io.Writer }{io.MultiWriter(sum, cutter)}, struct{ io.Reader }{cancelReader{ctx, file}}, buffer)
	if ctx.Err() != nil {
		return 0, "", ctx.Err()
	}
	if err != nil {
		return 0, "", refuse(ReasonCannotRead, "%s: %v", name, err)
	}
	return size, hex.EncodeToString(sum.Sum(nil)), nil
}

// cancelReader lets a long file be abandoned part way.
type cancelReader struct {
	ctx context.Context
	r   io.Reader
}

func (c cancelReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// pieceCutter hashes the joined contents a piece at a time.
type pieceCutter struct {
	out  io.Writer
	sum  hash.Hash
	held int
}

func (c *pieceCutter) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		n := min(PieceSize-c.held, len(p))
		c.sum.Write(p[:n])
		c.held += n
		p = p[n:]
		if c.held == PieceSize {
			if err := c.flush(); err != nil {
				return 0, err
			}
		}
	}
	return total, nil
}

func (c *pieceCutter) flush() error {
	_, err := c.out.Write(c.sum.Sum(nil))
	c.sum.Reset()
	c.held = 0
	return err
}

func (c *pieceCutter) finish() error {
	if c.held == 0 {
		return nil
	}
	return c.flush()
}

type hashedFile struct {
	file   *os.File
	buffer *bufio.Writer
	sum    hash.Hash
	size   int64
}

func newHashedFile(name string) (*hashedFile, error) {
	file, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, refuse(ReasonCannotWrite, "%v", err)
	}
	h := &hashedFile{file: file, sum: sha256.New()}
	h.buffer = bufio.NewWriterSize(io.MultiWriter(file, h.sum), 256<<10)
	return h, nil
}

func (h *hashedFile) Write(p []byte) (int, error) {
	n, err := h.buffer.Write(p)
	h.size += int64(n)
	if err != nil {
		return n, refuse(ReasonCannotWrite, "%v", err)
	}
	return n, nil
}

func (h *hashedFile) finish() (string, int64, error) {
	if err := h.buffer.Flush(); err != nil {
		return "", 0, refuse(ReasonCannotWrite, "%v", err)
	}
	if err := h.file.Sync(); err != nil {
		return "", 0, refuse(ReasonCannotWrite, "%v", err)
	}
	return hex.EncodeToString(h.sum.Sum(nil)), h.size, nil
}

func (h *hashedFile) close() { _ = h.file.Close() }
