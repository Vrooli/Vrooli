// Package androidvideo contains bounded parsing primitives for Android video.
package androidvideo

import (
	"bufio"
	"errors"
	"io"
)

var ErrInvalidAnnexB = errors.New("invalid or oversized H.264 Annex B stream")

// AnnexBReader reads one NAL unit at a time. It bounds memory even when the
// producer sends an incomplete unit or never sends the next start code.
type AnnexBReader struct {
	r       *bufio.Reader
	limit   int
	started bool
	eof     bool
}

func NewAnnexBReader(r io.Reader, maxNALBytes int) *AnnexBReader {
	return &AnnexBReader{r: bufio.NewReaderSize(r, 32<<10), limit: maxNALBytes}
}

// Next returns the NAL header and payload without its Annex B start code.
func (r *AnnexBReader) Next() ([]byte, error) {
	if r.limit < 1 || r.eof {
		return nil, io.EOF
	}
	zeros := 0
	if !r.started {
		for {
			b, err := r.r.ReadByte()
			if err != nil {
				if errors.Is(err, io.EOF) && zeros == 0 {
					return nil, io.EOF
				}
				return nil, ErrInvalidAnnexB
			}
			if b == 0 {
				zeros++
				if zeros > r.limit {
					return nil, ErrInvalidAnnexB
				}
				continue
			}
			if b != 1 || zeros < 2 {
				return nil, ErrInvalidAnnexB
			}
			r.started = true
			break
		}
	}
	zeros = 0
	unit := make([]byte, 0, min(r.limit, 4096))
	for {
		b, err := r.r.ReadByte()
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return nil, err
			}
			r.eof = true
			if len(unit) == 0 {
				return nil, ErrInvalidAnnexB
			}
			return unit, nil
		}
		if b == 0 {
			zeros++
			if len(unit)+zeros > r.limit+3 {
				return nil, ErrInvalidAnnexB
			}
			continue
		}
		if b == 1 && zeros >= 2 {
			if len(unit) == 0 {
				return nil, ErrInvalidAnnexB
			}
			return unit, nil
		}
		if len(unit)+zeros+1 > r.limit {
			return nil, ErrInvalidAnnexB
		}
		for ; zeros > 0; zeros-- {
			unit = append(unit, 0)
		}
		unit = append(unit, b)
	}
}
