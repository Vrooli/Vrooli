// Package androidvideo contains bounded parsing primitives for Android video.
package androidvideo

import (
	"bufio"
	"errors"
	"io"
	"time"
)

var ErrInvalidAnnexB = errors.New("invalid or oversized H.264 Annex B stream")

// AnnexBReader reads one NAL unit at a time. It bounds memory even when the
// producer sends an incomplete unit or never sends the next start code.
type AnnexBReader struct {
	r       *bufio.Reader
	limit   int
	started bool
	eof     bool
	// A live reader ends a unit when its producer goes quiet. settled says
	// the unit just returned ended that way, and carried holds zero bytes
	// that may open the next start code.
	settled bool
	carried int
}

// errQuiet reports that a live producer has sent nothing for its quiet period.
var errQuiet = errors.New("live H.264 producer is quiet")

// NewLiveAnnexBReader reads a stream whose producer writes each encoded
// picture whole and then waits for the display to change, as Android's screen
// recorder does. A unit normally ends at the next start code, which an idle
// display never sends, so its only picture, or the last one after a change,
// would never be released. Here a unit also ends once the producer has been
// quiet for the given period. Bytes that arrive later and do not open a new
// unit are an error, never appended to a unit already returned. The returned
// function releases the reader and must be called once the source is closed.
func NewLiveAnnexBReader(r io.Reader, maxNALBytes int, quiet time.Duration) (*AnnexBReader, func()) {
	live := &liveSource{chunks: make(chan []byte), failed: make(chan error, 1), done: make(chan struct{}), quiet: quiet}
	go live.pump(r)
	return &AnnexBReader{r: bufio.NewReaderSize(live, 32<<10), limit: maxNALBytes}, func() { close(live.done) }
}

type liveSource struct {
	chunks chan []byte
	failed chan error
	done   chan struct{}
	rest   []byte
	quiet  time.Duration
}

func (l *liveSource) pump(r io.Reader) {
	for {
		buffer := make([]byte, 32<<10)
		n, err := r.Read(buffer)
		if n > 0 {
			select {
			case l.chunks <- buffer[:n]:
			case <-l.done:
				return
			}
		}
		if err != nil {
			l.failed <- err
			return
		}
	}
}

func (l *liveSource) Read(p []byte) (int, error) {
	if len(l.rest) == 0 {
		timer := time.NewTimer(l.quiet)
		defer timer.Stop()
		select {
		case l.rest = <-l.chunks:
		case err := <-l.failed:
			l.failed <- err // The source stays ended for every later read.
			return 0, err
		case <-timer.C:
			return 0, errQuiet
		}
	}
	n := copy(p, l.rest)
	l.rest = l.rest[n:]
	return n, nil
}

// Settled reports whether the unit Next just returned ended because the
// producer went quiet. Such a unit is the end of the picture it belongs to.
func (r *AnnexBReader) Settled() bool { return r.settled }

func NewAnnexBReader(r io.Reader, maxNALBytes int) *AnnexBReader {
	return &AnnexBReader{r: bufio.NewReaderSize(r, 32<<10), limit: maxNALBytes}
}

// Next returns the NAL header and payload without its Annex B start code.
func (r *AnnexBReader) Next() ([]byte, error) {
	if r.limit < 1 || r.eof {
		return nil, io.EOF
	}
	r.settled = false
	zeros := r.carried
	r.carried = 0
	if !r.started {
		for {
			b, err := r.r.ReadByte()
			if errors.Is(err, errQuiet) {
				continue
			}
			if err != nil {
				if errors.Is(err, io.EOF) && zeros == 0 {
					return nil, io.EOF
				}
				if !errors.Is(err, io.EOF) {
					return nil, err // The source failed between units.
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
		if errors.Is(err, errQuiet) {
			if len(unit) == 0 {
				continue
			}
			// Trailing zero bytes are padding unless a start code follows.
			r.started, r.settled, r.carried = false, true, zeros
			return unit, nil
		}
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
