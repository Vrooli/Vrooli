package folders

import (
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Part names one of the three things a transfer moves.
type Part string

const (
	PartManifest Part = "manifest"
	PartPieces   Part = "pieces"
	PartContent  Part = "content"
)

// Source answers for a scanned folder. It is safe for concurrent use.
type Source struct {
	d        Description
	root     *os.Root
	manifest *os.File
	pieces   *os.File
	index    *contentIndex
	mayRead  func() error
}

// OpenSource uses the manifest and hashes a Scan left in workDir.
func OpenSource(folder, workDir string, d Description) (*Source, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	s := &Source{d: d}
	var err error
	if s.root, err = os.OpenRoot(folder); err != nil {
		return nil, refuse(ReasonMissing, "%v", err)
	}
	if s.manifest, err = os.Open(filepath.Join(workDir, manifestName)); err == nil {
		if s.pieces, err = os.Open(filepath.Join(workDir, piecesName)); err == nil {
			s.index, err = buildIndex(s.manifest, d, nil)
		}
	}
	if err != nil {
		_ = s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Source) Description() Description { return s.d }

func (s *Source) Close() error {
	var err error
	if s.root != nil {
		err = s.root.Close()
	}
	for _, file := range []*os.File{s.manifest, s.pieces} {
		if file != nil {
			err = errors.Join(err, file.Close())
		}
	}
	return err
}

// Guard has mayRead asked before every block. Its error is the answer instead of
// the block, so a right that is taken away counts in the middle of a transfer.
// Call it before the Source is used.
func (s *Source) Guard(mayRead func() error) { s.mayRead = mayRead }

// Read returns one request's worth of a part.
func (s *Source) Read(part Part, block int64) ([]byte, error) {
	if s.mayRead != nil {
		if err := s.mayRead(); err != nil {
			return nil, err
		}
	}
	switch part {
	case PartManifest:
		return readBlock(s.manifest, s.d.ManifestBytes, block)
	case PartPieces:
		return readBlock(s.pieces, s.d.Pieces()*hashSize, block)
	case PartContent:
		return s.readPiece(block)
	}
	return nil, refuse(ReasonNotKnown, "there is no part %q", part)
}

func readBlock(file *os.File, length, block int64) ([]byte, error) {
	if block < 0 || block >= blocks(length) {
		return nil, refuse(ReasonNotKnown, "there is no block %d", block)
	}
	data := make([]byte, min(PieceSize, length-block*PieceSize))
	if _, err := io.ReadFull(io.NewSectionReader(file, block*PieceSize, int64(len(data))), data); err != nil {
		return nil, err
	}
	return data, nil
}

func (s *Source) readPiece(piece int64) ([]byte, error) {
	if piece < 0 || piece >= s.d.Pieces() {
		return nil, refuse(ReasonNotKnown, "there is no piece %d", piece)
	}
	data := make([]byte, s.index.pieceLength(piece))
	last := ""
	err := s.index.spans(piece, func(x span) error {
		last = x.entry.Path
		file, err := s.root.Open(filepath.FromSlash(x.entry.Path))
		if errors.Is(err, os.ErrNotExist) {
			return refuse(ReasonChanged, "%s went away while it was being sent", last)
		}
		if err != nil {
			return refuse(ReasonCannotRead, "%s: %v", last, err)
		}
		defer file.Close()
		_, err = io.ReadFull(io.NewSectionReader(file, x.offset, x.length), data[x.from:x.from+x.length])
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return refuse(ReasonChanged, "%s got shorter while it was being sent", last)
		}
		if err != nil {
			return refuse(ReasonCannotRead, "%s: %v", last, err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// The scan promised these exact bytes. Sending others would only fail at
	// the far end, after the whole transfer.
	want, err := pieceHash(s.pieces, piece)
	if err != nil {
		return nil, err
	}
	if sha256.Sum256(data) != want {
		return nil, refuse(ReasonChanged, "a file near %s changed while it was being sent", last)
	}
	return data, nil
}

func pieceHash(pieces io.ReaderAt, piece int64) ([hashSize]byte, error) {
	var sum [hashSize]byte
	_, err := pieces.ReadAt(sum[:], piece*hashSize)
	return sum, err
}
