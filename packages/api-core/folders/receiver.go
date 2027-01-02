package folders

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// IfThere says what to do when the destination already holds something.
type IfThere string

const (
	// IfThereRefuse is the default. Nothing is ever overwritten by surprise.
	IfThereRefuse IfThere = "refuse"
	// IfThereReplace swaps the folder. The old one goes only after the new one
	// is in place.
	IfThereReplace IfThere = "replace"
	// IfThereKeepBoth puts the new folder beside the old one, as "name (2)".
	IfThereKeepBoth IfThere = "keep_both"
)

// Stage is how far a receiver has come.
type Stage string

const (
	StageDescribing Stage = "describing"
	StageCollecting Stage = "collecting"
	StageChecking   Stage = "checking"
	StagePlaced     Stage = "placed"
)

// repairRounds is how often pieces that did not survive on disk are fetched
// again before the disk itself is blamed.
const repairRounds = 3

const (
	stagePrefix = ".vrooli-incoming-"
	filesDir    = "files"
	oldDir      = "replaced"
	haveName    = "have"
	stateName   = "state.json"
	checkers    = 8
)

// Destination is where a folder should end up.
type Destination struct {
	Path    string  `json:"path"`
	IfThere IfThere `json:"if_there"`
}

type receiverState struct {
	ID          string      `json:"id"`
	Description Description `json:"description"`
	Destination Destination `json:"destination"`
	LaidOut     bool        `json:"laid_out"`
	Repairs     int         `json:"repairs"`
	// Final is chosen just before the rename, so a restart in the middle of it
	// finishes the same move.
	Final  string `json:"final,omitempty"`
	Placed bool   `json:"placed"`
}

// Receiver collects one folder. Its stage survives a restart: opening it again
// with the same id and description continues from the pieces already on disk.
type Receiver struct {
	rooms *Rooms
	id    string
	to    string
	dir   string
	goos  string

	// using is held for reading while a block is written or the files are
	// checked, so Close can wait until nobody uses them.
	using  sync.RWMutex
	life   context.Context
	end    context.CancelFunc
	closed bool

	mu       sync.Mutex
	state    receiverState
	stage    Stage
	stageFS  *os.Root
	files    *os.Root
	manifest *os.File
	pieces   *os.File
	have     *os.File
	got      []bool // manifest blocks, then hash blocks
	index    *contentIndex
	pieceGot []atomic.Bool
	done     atomic.Int64
	held     *Hold
	failed   error // why the last FinishSoon could not place the folder
}

// OpenReceiver starts or continues collecting folder id into to. Room and the
// destination are checked before anything is asked for.
func OpenReceiver(id string, d Description, to Destination, rooms *Rooms) (*Receiver, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	if id == "" || strings.ContainsAny(id, `/\:`) || strings.Contains(id, "..") {
		return nil, refuse(ReasonNotKnown, "%q is not a transfer id", id)
	}
	if !filepath.IsAbs(to.Path) || filepath.Dir(filepath.Clean(to.Path)) == filepath.Clean(to.Path) {
		return nil, refuse(ReasonPathRefused, "%q is not a full path to a folder", to.Path)
	}
	to.Path = filepath.Clean(to.Path)
	if to.IfThere == "" {
		to.IfThere = IfThereRefuse
	}
	parent := filepath.Dir(to.Path)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return nil, refuse(ReasonCannotWrite, "%v", err)
	}
	r := &Receiver{rooms: rooms, id: id, to: to.Path, dir: StageDir(id, to.Path), goos: runtime.GOOS}
	r.life, r.end = context.WithCancel(context.Background())

	previous, err := readState(r.dir)
	same := err == nil && previous.ID == id && previous.Description.Digest() == d.Digest() && previous.Destination == to
	switch {
	case same && previous.stands(r.dir):
		if r.state = previous; !r.state.Placed {
			r.stands() // The program ended before it could note that.
		}
		r.stage = StagePlaced
		return r, nil
	case same && (previous.Final == "" || !gone(filepath.Join(r.dir, filesDir))):
		// It may have ended between the two renames. Until this one is finished
		// the old folder is where people look for it. If it cannot go back now,
		// finishing says so.
		r.state = previous
		_ = putBack(id, to.Path)
	default:
		// Another description under this id: the source changed. Nothing staged
		// for the old one can be trusted to belong to the new one.
		if err := removeStage(id, to.Path, previous); err != nil {
			return nil, refuse(ReasonCannotWrite, "%v", err)
		}
	}
	if r.state.ID == "" {
		if to.IfThere == IfThereRefuse {
			if err := refuseIfThere(to.Path); err != nil {
				return nil, err
			}
		}
		r.state = receiverState{ID: id, Description: d, Destination: to}
	}
	if err := r.open(); err != nil {
		r.Close()
		return nil, err
	}
	return r, nil
}

func (r *Receiver) open() error {
	d := r.state.Description
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	var err error
	if r.held, err = r.rooms.Hold(r.dir, d.Need()-usedBy(r.dir)); err != nil {
		if !r.state.LaidOut {
			_ = removeTree(r.dir)
		}
		return err
	}
	if err := r.save(); err != nil {
		return err
	}
	if r.stageFS, err = os.OpenRoot(r.dir); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	open := func(name string, size int64) (*os.File, error) {
		file, err := r.stageFS.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, refuse(ReasonCannotWrite, "%v", err)
		}
		if err := file.Truncate(size); err != nil {
			_ = file.Close()
			return nil, refuse(ReasonCannotWrite, "%v", err)
		}
		return file, nil
	}
	if r.manifest, err = open(manifestName, d.ManifestBytes); err != nil {
		return err
	}
	if r.pieces, err = open(piecesName, d.Pieces()*hashSize); err != nil {
		return err
	}
	if r.have, err = open(haveName, d.Pieces()); err != nil {
		return err
	}
	r.stage = StageDescribing
	r.got = make([]bool, blocks(d.ManifestBytes)+blocks(d.Pieces()*hashSize))
	if r.state.LaidOut || len(r.got) == 0 {
		return r.describe()
	}
	return nil
}

// Stage reports how far the folder has come, and how many bytes are on disk.
func (r *Receiver) Stage() (Stage, int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stage == StagePlaced {
		return r.stage, r.state.Description.Bytes
	}
	return r.stage, r.done.Load()
}

// Placed is where the folder ended up. It is empty until then.
func (r *Receiver) Placed() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stage != StagePlaced {
		return ""
	}
	return r.state.Final
}

// Wanted lists up to limit blocks still missing, and the part they belong to.
// An empty list means everything has arrived and Finish may be called.
func (r *Receiver) Wanted(limit int) (Part, []int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var wanted []int64
	switch r.stage {
	case StageDescribing:
		manifestBlocks := blocks(r.state.Description.ManifestBytes)
		for i, got := range r.got[:manifestBlocks] {
			if !got && len(wanted) < limit {
				wanted = append(wanted, int64(i))
			}
		}
		if len(wanted) > 0 {
			return PartManifest, wanted
		}
		for i, got := range r.got[manifestBlocks:] {
			if !got && len(wanted) < limit {
				wanted = append(wanted, int64(i))
			}
		}
		return PartPieces, wanted
	case StageCollecting:
		for i := range r.pieceGot {
			if len(wanted) == limit {
				break
			}
			if !r.pieceGot[i].Load() {
				wanted = append(wanted, int64(i))
			}
		}
	}
	return PartContent, wanted
}

// Put stores one block. The same block may arrive any number of times. A block
// that does not match its hash is refused with ReasonCorrupt and forgotten.
func (r *Receiver) Put(part Part, block int64, data []byte) error {
	r.using.RLock()
	defer r.using.RUnlock()
	if r.closed {
		return errClosed()
	}
	if part == PartContent {
		return r.putPiece(block, data)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stage != StageDescribing {
		return nil // A late repeat of something already checked.
	}
	d := r.state.Description
	file, length, slot := r.manifest, d.ManifestBytes, block
	if part == PartPieces {
		file, length, slot = r.pieces, d.Pieces()*hashSize, blocks(d.ManifestBytes)+block
	} else if part != PartManifest {
		return refuse(ReasonNotKnown, "there is no part %q", part)
	}
	if block < 0 || block >= blocks(length) || int64(len(data)) != min(PieceSize, length-block*PieceSize) {
		return refuse(ReasonCorrupt, "%s block %d has the wrong length", part, block)
	}
	if _, err := file.WriteAt(data, block*PieceSize); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	r.got[slot] = true
	if slices.Contains(r.got, false) {
		return nil
	}
	return r.describe()
}

// describe runs once the manifest and hashes are complete. It checks them
// against the description, applies every path rule, and lays out the empty
// tree, so a folder this computer cannot hold is refused before its contents
// are sent.
func (r *Receiver) describe() error {
	d := r.state.Description
	for _, x := range []struct {
		file *os.File
		want string
	}{{r.manifest, d.ManifestSHA256}, {r.pieces, d.PiecesSHA256}} {
		sum := sha256.New()
		if _, err := io.Copy(sum, io.NewSectionReader(x.file, 0, 1<<62)); err != nil {
			return refuse(ReasonCannotRead, "%v", err)
		}
		if hex.EncodeToString(sum.Sum(nil)) != x.want {
			clear(r.got)
			if r.state.LaidOut || len(r.got) == 0 {
				return refuse(ReasonBadDescriptor, "the manifest does not match its description")
			}
			return refuse(ReasonCorrupt, "the manifest arrived damaged")
		}
	}
	index, err := buildIndex(r.manifest, d, newTreeRules(r.goos).check)
	if err != nil {
		return err
	}
	r.index = index
	if !r.state.LaidOut {
		if err := r.layOut(); err != nil {
			return err
		}
		r.state.LaidOut = true
		if err := r.save(); err != nil {
			return err
		}
	} else if r.files, err = r.stageFS.OpenRoot(filesDir); err != nil {
		// The tree was renamed into place just before a restart.
		if r.state.Final == "" {
			return refuse(ReasonCannotRead, "%v", err)
		}
	}
	r.pieceGot = make([]atomic.Bool, d.Pieces())
	flags := make([]byte, d.Pieces())
	if _, err := r.have.ReadAt(flags, 0); err != nil && len(flags) > 0 {
		return refuse(ReasonCannotRead, "%v", err)
	}
	for i, flag := range flags {
		if flag == 1 {
			r.pieceGot[i].Store(true)
			r.done.Add(index.pieceLength(int64(i)))
		}
	}
	r.stage = StageCollecting
	return nil
}

// layOut creates every directory and every file at its full size. Creating
// each file exclusively lets this computer's own file system say when two
// names are the same to it. Links come last of all, in Finish, so nothing is
// ever written through one.
func (r *Receiver) layOut() error {
	if err := removeTree(filepath.Join(r.dir, filesDir)); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	if err := r.stageFS.Mkdir(filesDir, 0o700); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	var err error
	if r.files, err = r.stageFS.OpenRoot(filesDir); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	if r.state.Description.Links > 0 {
		const probe = ".vrooli-link-probe"
		if err := r.stageFS.Symlink(stateName, probe); err != nil {
			return refuse(ReasonNoLinks, "this folder has links and this computer cannot make them: %v", err)
		}
		_ = r.stageFS.Remove(probe)
	}
	return eachEntry(r.manifest, 0, r.state.Description.ManifestBytes, func(_ int64, e Entry) error {
		name := filepath.FromSlash(e.Path)
		switch e.Kind {
		case KindDir:
			err = r.files.Mkdir(name, 0o700)
		case KindFile:
			var file *os.File
			if file, err = r.files.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
				err = errors.Join(file.Truncate(e.Size), file.Close())
			}
		default:
			return nil
		}
		if errors.Is(err, fs.ErrExist) {
			return refuse(ReasonNamesCollide, "%q has the same name as another file on this computer", e.Path)
		}
		if err != nil {
			return refuse(ReasonCannotWrite, "%s: %v", e.Path, err)
		}
		return nil
	})
}

func (r *Receiver) putPiece(piece int64, data []byte) error {
	r.mu.Lock()
	stage, index, files := r.stage, r.index, r.files
	r.mu.Unlock()
	if stage == StageDescribing {
		return refuse(ReasonNotReady, "the manifest has not arrived")
	}
	if stage != StageCollecting {
		return nil
	}
	if piece < 0 || piece >= int64(len(r.pieceGot)) {
		return refuse(ReasonNotKnown, "there is no piece %d", piece)
	}
	if r.pieceGot[piece].Load() {
		return nil
	}
	want, err := pieceHash(r.pieces, piece)
	if err != nil {
		return refuse(ReasonCannotRead, "%v", err)
	}
	if int64(len(data)) != index.pieceLength(piece) || sha256.Sum256(data) != want {
		return refuse(ReasonCorrupt, "piece %d arrived damaged", piece)
	}
	err = index.spans(piece, func(x span) error {
		file, err := openWritable(files, x.entry.Path)
		if err != nil {
			return err
		}
		_, err = file.WriteAt(data[x.from:x.from+x.length], x.offset)
		return errors.Join(err, file.Close())
	})
	if err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	// The flag is not flushed with the data. After a power cut it may claim a
	// piece the disk lost; Finish reads everything back and asks again.
	if _, err := r.have.WriteAt([]byte{1}, piece); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	if !r.pieceGot[piece].Swap(true) {
		r.done.Add(int64(len(data)))
	}
	return nil
}

// Finish reads every file back, applies permissions and times, and renames the
// folder into place. Files that do not read back correctly are asked for
// again: Finish then returns ReasonNotReady and Wanted lists their pieces.
func (r *Receiver) Finish(ctx context.Context) error {
	r.using.RLock()
	defer r.using.RUnlock()
	if r.closed {
		return errClosed()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(r.life, cancel)()
	r.mu.Lock()
	switch {
	case r.stage == StagePlaced:
		r.mu.Unlock()
		return nil
	case r.stage != StageCollecting:
		r.mu.Unlock()
		return refuse(ReasonNotReady, "the folder is still arriving")
	}
	for i := range r.pieceGot {
		if !r.pieceGot[i].Load() {
			r.mu.Unlock()
			return refuse(ReasonNotReady, "the folder is still arriving")
		}
	}
	r.stage = StageChecking
	r.mu.Unlock()

	err := r.finish(ctx)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		r.stage = StageCollecting
		return err
	}
	r.stage = StagePlaced
	r.held.Release()
	return nil
}

// FinishSoon runs Finish in the background, because reading a large folder back
// takes longer than one request may. Answer tells how it went.
func (r *Receiver) FinishSoon(ctx context.Context) {
	r.mu.Lock()
	r.failed = nil
	r.mu.Unlock()
	started := make(chan struct{})
	go func() {
		close(started)
		err := r.Finish(ctx)
		if ReasonOf(err) == ReasonNotReady {
			err = nil // Answer lists the pieces to send again.
		}
		r.mu.Lock()
		r.failed = err
		r.mu.Unlock()
	}()
	<-started
}

// Answer is what the sender is told: how far the folder has come and what is
// still wanted, or why it cannot be placed.
func (r *Receiver) Answer() (Progress, error) {
	r.mu.Lock()
	failed := r.failed
	r.mu.Unlock()
	if failed != nil {
		return Progress{}, failed
	}
	stage, done := r.Stage()
	part, want := r.Wanted(askFor)
	return Progress{Stage: stage, Done: done, Part: part, Want: want}, nil
}

func (r *Receiver) finish(ctx context.Context) error {
	if r.files != nil && r.state.Final == "" {
		damaged, err := r.readBack(ctx)
		if err != nil {
			return err
		}
		if len(damaged) > 0 {
			if r.state.Repairs++; r.state.Repairs > repairRounds {
				return refuse(ReasonCannotWrite, "this disk does not keep what is written to it, near %s", damaged[0].path)
			}
			for _, x := range damaged {
				for piece := x.from / PieceSize; piece <= (x.to-1)/PieceSize; piece++ {
					if r.pieceGot[piece].Swap(false) {
						r.done.Add(-r.index.pieceLength(piece))
					}
					if _, err := r.have.WriteAt([]byte{0}, piece); err != nil {
						return refuse(ReasonCannotWrite, "%v", err)
					}
				}
			}
			if err := r.save(); err != nil {
				return err
			}
			return refuse(ReasonNotReady, "%d files did not read back correctly", len(damaged))
		}
		if err := r.linksAndDirs(); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return r.place()
}

func errClosed() error { return refuse(ReasonNotReady, "this side has let go of the folder") }

type damage struct {
	path     string
	from, to int64 // in the joined contents
}

// readBack compares every file with the manifest from disk, and flushes it.
func (r *Receiver) readBack(ctx context.Context) ([]damage, error) {
	work := newPool(ctx, checkers)
	var mu sync.Mutex
	var damaged []damage
	buffers := sync.Pool{New: func() any { b := make([]byte, 1<<20); return &b }}
	var at int64
	err := eachEntry(r.manifest, 0, r.state.Description.ManifestBytes, func(_ int64, e Entry) error {
		if e.Kind != KindFile {
			return nil
		}
		from := at
		at += e.Size
		if work.ctx.Err() != nil {
			return errStop
		}
		work.run(func(ctx context.Context) error {
			buffer := buffers.Get().(*[]byte)
			defer buffers.Put(buffer)
			same, err := settleFile(ctx, r.files, e, *buffer)
			if err != nil {
				return err
			}
			if !same && e.Size > 0 {
				mu.Lock()
				damaged = append(damaged, damage{path: e.Path, from: from, to: from + e.Size})
				mu.Unlock()
			}
			return nil
		})
		return nil
	})
	return damaged, errors.Join(work.wait(), err)
}

func settleFile(ctx context.Context, root *os.Root, e Entry, buffer []byte) (bool, error) {
	name := filepath.FromSlash(e.Path)
	file, err := openWritable(root, e.Path)
	if err != nil {
		return false, refuse(ReasonCannotRead, "%s: %v", e.Path, err)
	}
	defer file.Close()
	size, sum, err := hashReader(ctx, file, buffer)
	if err != nil {
		return false, err
	}
	if size != e.Size || sum != e.SHA256 {
		return false, nil
	}
	if err := file.Sync(); err != nil {
		return false, refuse(ReasonCannotWrite, "%s: %v", e.Path, err)
	}
	if e.ModTime != 0 {
		if err := root.Chtimes(name, time.Time{}, time.Unix(0, e.ModTime)); err != nil {
			return false, refuse(ReasonCannotWrite, "%s: %v", e.Path, err)
		}
	}
	if err := root.Chmod(name, fs.FileMode(e.Mode).Perm()); err != nil {
		return false, refuse(ReasonCannotWrite, "%s: %v", e.Path, err)
	}
	return true, nil
}

// openWritable opens a staged file even when an earlier Finish already made it
// read-only, which happens when a neighbour in the same piece needs repair.
func openWritable(root *os.Root, name string) (*os.File, error) {
	name = filepath.FromSlash(name)
	file, err := root.OpenFile(name, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrPermission) {
		if err := root.Chmod(name, 0o600); err != nil {
			return nil, err
		}
		return root.OpenFile(name, os.O_RDWR, 0)
	}
	return file, err
}

func hashReader(ctx context.Context, file io.Reader, buffer []byte) (int64, string, error) {
	sum := sha256.New()
	size, err := io.CopyBuffer(struct{ io.Writer }{sum}, struct{ io.Reader }{cancelReader{ctx, file}}, buffer)
	if ctx.Err() != nil {
		return 0, "", ctx.Err()
	}
	if err != nil {
		return 0, "", refuse(ReasonCannotRead, "%v", err)
	}
	return size, hex.EncodeToString(sum.Sum(nil)), nil
}

func (r *Receiver) linksAndDirs() error {
	type dir struct {
		path string
		mode uint32
	}
	var dirs []dir
	err := eachEntry(r.manifest, 0, r.state.Description.ManifestBytes, func(_ int64, e Entry) error {
		switch e.Kind {
		case KindDir:
			dirs = append(dirs, dir{e.Path, e.Mode})
		case KindLink:
			name := filepath.FromSlash(e.Path)
			if current, err := r.files.Readlink(name); err == nil && filepath.ToSlash(current) == e.Target {
				return nil
			}
			err := r.files.Symlink(filepath.FromSlash(e.Target), name)
			if errors.Is(err, fs.ErrExist) {
				return refuse(ReasonNamesCollide, "%q has the same name as another file on this computer", e.Path)
			}
			if err != nil {
				return refuse(ReasonCannotWrite, "%s: %v", e.Path, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Deepest first: a directory may forbid looking inside it once its own
	// permissions are set.
	for _, x := range slices.Backward(dirs) {
		if err := r.files.Chmod(filepath.FromSlash(x.path), fs.FileMode(x.mode).Perm()); err != nil {
			return refuse(ReasonCannotWrite, "%s: %v", x.path, err)
		}
	}
	return nil
}

// place renames the finished tree to its destination. Every step can be
// repeated after a restart.
func (r *Receiver) place() error {
	to := r.state.Destination
	staged := filepath.Join(r.dir, filesDir)
	if r.state.Final == "" {
		final := to.Path
		switch to.IfThere {
		case IfThereRefuse:
			if err := refuseIfThere(final); err != nil {
				return err
			}
		case IfThereKeepBoth:
			for n := 2; refuseIfThere(final) != nil; n++ {
				final = fmt.Sprintf("%s (%d)", to.Path, n)
			}
		}
		r.state.Final = final
		if err := r.save(); err != nil {
			return err
		}
	}
	if r.files != nil {
		_ = r.files.Close() // Windows does not rename an open directory.
		r.files = nil
	}
	// Whether this disk takes the permissions is known before anything moves.
	// The owner keeps the right to move it until it is in its place.
	if mode := fs.FileMode(r.state.Description.RootMode).Perm(); mode != 0 {
		if err := os.Chmod(staged, mode|0o700); err != nil {
			return refuse(ReasonCannotWrite, "%v", err)
		}
	}
	if err := r.swap(staged); err != nil {
		return err
	}
	r.stands()
	return nil
}

// swap puts the staged tree in its place. What was there steps aside first, and
// is back where it was if this fails.
func (r *Receiver) swap(staged string) error {
	id, final := r.state.ID, r.state.Final
	if err := refuseIfThere(final); err == nil {
		_ = os.Remove(final) // At most an empty folder.
	} else {
		if r.state.Destination.IfThere != IfThereReplace {
			return refuse(ReasonAlreadyThere, "%s appeared while the files were arriving", final)
		}
		if err := putBack(id, final); err != nil {
			return refuse(ReasonAlreadyThere, "%v", err) // Two folders and one place: neither goes.
		}
		if err := rename(final, setAside(id, final)); err != nil {
			return refuse(ReasonCannotWrite, "%v", err)
		}
	}
	if err := rename(staged, final); err != nil {
		if kept := putBack(id, final); kept != nil {
			return refuse(ReasonCannotWrite, "%v. %v", err, kept)
		}
		return refuse(ReasonCannotWrite, "%v", err)
	}
	return nil
}

// stands notes that the folder is in its place. Nothing here can undo that:
// what is on disk tells it as well, should the note not be written.
func (r *Receiver) stands() {
	if mode := fs.FileMode(r.state.Description.RootMode).Perm(); mode != 0 {
		_ = os.Chmod(r.state.Final, mode)
	}
	syncDir(filepath.Dir(r.state.Final))
	r.state.Placed = true
	_ = r.save()
	// The old folder may go now, and does with the stage. Until then it is out
	// of sight if it can be moved.
	_ = rename(setAside(r.id, r.state.Final), filepath.Join(r.dir, oldDir))
}

// Close lets go of the stage without removing it. A check that is running is
// stopped first.
func (r *Receiver) Close() {
	r.end()
	r.using.Lock()
	defer r.using.Unlock()
	r.closed = true
	r.mu.Lock()
	defer r.mu.Unlock()
	r.held.Release()
	for _, root := range []**os.Root{&r.files, &r.stageFS} {
		if *root != nil {
			_ = (*root).Close()
			*root = nil
		}
	}
	for _, file := range []**os.File{&r.manifest, &r.pieces, &r.have} {
		if *file != nil {
			_ = (*file).Close()
			*file = nil
		}
	}
}

// Discard closes the receiver and removes its stage. A placed folder stays, and
// one that was not replaced after all is back in its place. An error can be a
// NotPutBack.
func (r *Receiver) Discard() error {
	r.Close()
	return removeStage(r.id, r.to, r.state)
}

// DiscardStage is Discard for what an earlier run left behind for id.
func DiscardStage(id, destination string) error {
	state, _ := readState(StageDir(id, destination))
	return removeStage(id, destination, state)
}

// KeepIndex copies the manifest and the piece hashes into workDir, as a Scan
// would have left them. The placed folder can then be checked with Compare or
// sent on with OpenSource.
func (r *Receiver) KeepIndex(workDir string) error {
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	for _, name := range []string{manifestName, piecesName} {
		if err := copyFile(filepath.Join(r.dir, name), filepath.Join(workDir, name)); err != nil {
			return refuse(ReasonCannotWrite, "%v", err)
		}
	}
	return nil
}

func (r *Receiver) save() error {
	data, err := json.Marshal(r.state)
	if err != nil {
		return err
	}
	name := filepath.Join(r.dir, stateName)
	if err := os.WriteFile(name+".new", data, 0o600); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	if err := os.Rename(name+".new", name); err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	return nil
}

func readState(dir string) (receiverState, error) {
	var state receiverState
	data, err := os.ReadFile(filepath.Join(dir, stateName))
	if err != nil {
		return state, err
	}
	return state, json.Unmarshal(data, &state)
}

func exists(name string) bool {
	_, err := os.Lstat(name)
	return err == nil
}

// refuseIfThere accepts a missing path or an empty directory.
func refuseIfThere(name string) error {
	info, err := os.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return refuse(ReasonCannotWrite, "%v", err)
	}
	if info.IsDir() {
		dir, err := os.Open(name)
		if err != nil {
			return refuse(ReasonCannotWrite, "%v", err)
		}
		defer dir.Close()
		if _, err := dir.ReadDir(1); errors.Is(err, io.EOF) {
			return nil
		}
	}
	return refuse(ReasonAlreadyThere, "%s already holds something", name)
}

// StageDir is where a folder on its way to destination is put together: beside
// it, so that placing it is a rename.
func StageDir(id, destination string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(destination)), stagePrefix+id)
}

// RemoveTree removes a tree even when its directories forbid it. It never
// follows a link.
func RemoveTree(dir string) error { return removeTree(dir) }

func removeTree(dir string) error {
	if err := os.RemoveAll(dir); err == nil {
		return nil
	}
	_ = filepath.WalkDir(dir, func(name string, item fs.DirEntry, err error) error {
		if item != nil && item.Type()&fs.ModeSymlink == 0 && (item.IsDir() || runtime.GOOS == "windows") {
			_ = os.Chmod(name, 0o700)
		}
		return nil
	})
	return os.RemoveAll(dir)
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Sync(), out.Close())
}
