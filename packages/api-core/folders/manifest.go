package folders

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

const (
	// PieceSize is what one request carries. It is small enough to finish
	// inside a server's read limit on a slow home connection.
	PieceSize = 2 << 20
	hashSize  = sha256.Size
	// maxLine bounds one manifest line, so a hostile manifest cannot make a
	// reader allocate without limit.
	maxLine = 64 << 10
	// maxPieces allows 8 TB in one folder.
	maxPieces = 4 << 20
	// maxManifest allows tens of millions of files.
	maxManifest = 8 << 30
)

type Kind string

const (
	KindFile Kind = "f"
	KindDir  Kind = "d"
	KindLink Kind = "l"
)

// Entry is one line of a manifest.
type Entry struct {
	Path   string `json:"p"`
	Kind   Kind   `json:"k"`
	Mode   uint32 `json:"m,omitempty"`
	Size   int64  `json:"s,omitempty"`
	SHA256 string `json:"h,omitempty"`
	Target string `json:"t,omitempty"`
	// ModTime is in Unix nanoseconds. Build tools rely on it.
	ModTime int64 `json:"u,omitempty"`
}

// Description fixes a folder's exact contents in a few hundred bytes. Whoever
// signs its digest has signed every file.
type Description struct {
	PieceSize      int64  `json:"piece_size"`
	Files          int64  `json:"files"`
	Dirs           int64  `json:"dirs"`
	Links          int64  `json:"links"`
	Bytes          int64  `json:"bytes"`
	RootMode       uint32 `json:"root_mode"`
	ManifestBytes  int64  `json:"manifest_bytes"`
	ManifestSHA256 string `json:"manifest_sha256"`
	PiecesSHA256   string `json:"pieces_sha256"`
	// Contents identifies the names, the bytes and the links, and nothing that
	// a disk may not keep, such as permissions. The same files have the same
	// one on every computer.
	Contents string `json:"contents"`
}

// Pieces is how many pieces the contents were cut into.
func (d Description) Pieces() int64 {
	if d.PieceSize <= 0 {
		return 0
	}
	return (d.Bytes + d.PieceSize - 1) / d.PieceSize
}

// Digest identifies the description, and so the folder as this computer has
// it, permissions and times included. Contents compares across computers.
func (d Description) Digest() string {
	sum := sha256.Sum256(fmt.Appendf(nil, "vrooli-folder-v1\n%d\n%d\n%d\n%d\n%d\n%o\n%d\n%s\n%s\n%s\n",
		d.PieceSize, d.Files, d.Dirs, d.Links, d.Bytes, d.RootMode, d.ManifestBytes, d.ManifestSHA256, d.PiecesSHA256, d.Contents))
	return hex.EncodeToString(sum[:])
}

// Validate refuses a description that no scan produces.
func (d Description) Validate() error {
	if d.PieceSize != PieceSize || d.Files < 0 || d.Dirs < 0 || d.Links < 0 || d.Bytes < 0 ||
		d.ManifestBytes < 0 || d.ManifestBytes > maxManifest || d.Pieces() > maxPieces ||
		len(d.ManifestSHA256) != 64 || len(d.PiecesSHA256) != 64 || len(d.Contents) != 64 {
		return refuse(ReasonBadDescriptor, "the folder's description is not valid")
	}
	return nil
}

// Need is the disk space the folder takes, counting that a small file still
// fills a whole block.
func (d Description) Need() int64 {
	return d.Bytes + 4096*(d.Files+d.Dirs+d.Links) + d.ManifestBytes
}

// blocks is how many requests a part of the given length takes.
func blocks(length int64) int64 { return (length + PieceSize - 1) / PieceSize }

// eachEntry reads manifest lines from offset on. visit receives the offset of
// each line and may return errStop to finish early.
func eachEntry(r io.ReaderAt, offset, length int64, visit func(at int64, e Entry) error) error {
	reader := bufio.NewReaderSize(io.NewSectionReader(r, offset, length-offset), maxLine)
	at := offset
	for {
		line, err := reader.ReadSlice('\n')
		if errors.Is(err, io.EOF) && len(line) == 0 {
			return nil
		}
		if err != nil {
			return refuse(ReasonBadDescriptor, "the manifest has a broken line")
		}
		var e Entry
		decoder := json.NewDecoder(bytes.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&e); err != nil {
			return refuse(ReasonBadDescriptor, "the manifest has a broken line")
		}
		if err := visit(at, e); err != nil {
			if errors.Is(err, errStop) {
				return nil
			}
			return err
		}
		at += int64(len(line))
	}
}

var errStop = errors.New("stop")

// contentIndex finds where in the manifest a piece begins. It keeps two
// numbers for each piece, never the entries.
type contentIndex struct {
	manifest *os.File
	length   int64
	total    int64
	starts   []pieceStart
}

type pieceStart struct {
	line int64 // offset of the manifest line whose file holds the first byte
	at   int64 // where that file begins in the joined contents
}

func buildIndex(manifest *os.File, d Description, check func(Entry) error) (*contentIndex, error) {
	index := &contentIndex{manifest: manifest, length: d.ManifestBytes, total: d.Bytes, starts: make([]pieceStart, 0, d.Pieces())}
	var at, files, dirs, links int64
	err := eachEntry(manifest, 0, d.ManifestBytes, func(line int64, e Entry) error {
		if check != nil {
			if err := check(e); err != nil {
				return err
			}
		}
		switch e.Kind {
		case KindDir:
			dirs++
		case KindLink:
			links++
		case KindFile:
			files++
			if e.Size > d.Bytes-at {
				return refuse(ReasonBadDescriptor, "the manifest holds more than its description says")
			}
			for next := int64(len(index.starts)) * PieceSize; next < at+e.Size; next += PieceSize {
				index.starts = append(index.starts, pieceStart{line: line, at: at})
			}
			at += e.Size
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if at != d.Bytes || files != d.Files || dirs != d.Dirs || links != d.Links {
		return nil, refuse(ReasonBadDescriptor, "the manifest does not match its description")
	}
	return index, nil
}

// span is the part of one file that lies in a piece.
type span struct {
	entry  Entry
	offset int64 // in the file
	from   int64 // in the piece
	length int64
}

func (x *contentIndex) pieceLength(piece int64) int64 {
	return min(PieceSize, x.total-piece*PieceSize)
}

// spans visits every stretch of file that makes up a piece, in order.
func (x *contentIndex) spans(piece int64, visit func(span) error) error {
	if piece < 0 || piece >= int64(len(x.starts)) {
		return refuse(ReasonNotKnown, "there is no piece %d", piece)
	}
	begin := piece * PieceSize
	end := begin + x.pieceLength(piece)
	at := x.starts[piece].at
	return eachEntry(x.manifest, x.starts[piece].line, x.length, func(_ int64, e Entry) error {
		if at >= end {
			return errStop
		}
		if e.Kind != KindFile || e.Size == 0 {
			return nil
		}
		low, high := max(at, begin), min(at+e.Size, end)
		fileStart := at
		at += e.Size
		if low >= high {
			return nil
		}
		return visit(span{entry: e, offset: low - fileStart, from: low - begin, length: high - low})
	})
}
