package androidvideo

import "errors"

var ErrUnsupportedH264 = errors.New("unsupported or malformed H.264 access unit")

// AccessUnit contains Annex B bytes for one picture, including any parameter
// sets or other prefix NALs observed immediately before that picture.
type AccessUnit struct {
	AnnexB   []byte
	Keyframe bool
}

// AccessUnitAssembler supports ordinary non-partitioned screen-encoder slices.
// It does not claim support for field pictures, FMO/ASO, or coded slice
// extensions. Callers must negotiate only a compatible encoder configuration.
// The final picture is available through Flush after input ends.
type AccessUnitAssembler struct {
	limit    int
	bytes    []byte
	hasSlice bool
	keyframe bool
}

func NewAccessUnitAssembler(maxBytes int) *AccessUnitAssembler {
	return &AccessUnitAssembler{limit: maxBytes}
}

// ReadPicture needs at most two bytes of lookahead. Waiting for the entire
// next NAL would also wait for a third start code, adding a full display
// update of latency and sometimes stranding an idle screen's last picture.
// A stream ending without another boundary is not proof of a complete frame.
func (a *AccessUnitAssembler) ReadPicture(r *AnnexBReader) (*AccessUnit, error) {
	for {
		nal, err := r.Next()
		if err != nil {
			return nil, err
		}
		if unit, err := a.Push(nal); err != nil || unit != nil {
			return unit, err
		}
		if a.hasSlice {
			// The encoder writes a picture whole. Quiet after it is its end.
			if r.Settled() {
				return a.take(), nil
			}
			next, err := r.r.Peek(2)
			for errors.Is(err, errQuiet) {
				next, err = r.r.Peek(2)
			}
			if err != nil {
				return nil, err
			}
			if next[0]&0x80 == 0 && pictureBoundary(next[0]&31, next[1]&0x80 != 0) {
				return a.take(), nil
			}
		}
	}
}

func pictureBoundary(kind byte, first bool) bool {
	return (kind == 1 || kind == 5) && first || (kind >= 6 && kind <= 11) || (kind >= 13 && kind <= 18)
}

// Push consumes a single header-plus-payload NAL. A non-nil result is the
// completed previous picture; the supplied NAL starts the next one.
func (a *AccessUnitAssembler) Push(nal []byte) (*AccessUnit, error) {
	if len(nal) == 0 || nal[0]&0x80 != 0 || a.limit < 1 {
		return nil, ErrUnsupportedH264
	}
	kind := nal[0] & 31
	if kind == 0 || (kind >= 2 && kind <= 4) || kind >= 19 {
		return nil, ErrUnsupportedH264
	}
	isSlice := kind == 1 || kind == 5
	first := false
	if isSlice {
		if len(nal) < 2 {
			return nil, ErrUnsupportedH264
		}
		// first_mb_in_slice is an unsigned Exp-Golomb value: zero is the
		// single leading bit 1. No other fields are needed for this subset.
		first = nal[1]&0x80 != 0
		if !a.hasSlice && !first {
			return nil, ErrUnsupportedH264
		}
	}
	boundary := a.hasSlice && pictureBoundary(kind, first)
	var completed *AccessUnit
	if boundary {
		completed = a.take()
	}
	if len(nal) > a.limit-4 || len(a.bytes) > a.limit-4-len(nal) {
		return nil, ErrUnsupportedH264
	}
	a.bytes = append(a.bytes, 0, 0, 0, 1)
	a.bytes = append(a.bytes, nal...)
	if isSlice {
		if a.hasSlice && a.keyframe != (kind == 5) {
			return nil, ErrUnsupportedH264
		}
		a.hasSlice = true
		a.keyframe = kind == 5
	}
	return completed, nil
}

func (a *AccessUnitAssembler) take() *AccessUnit {
	unit := &AccessUnit{AnnexB: a.bytes, Keyframe: a.keyframe}
	a.bytes, a.hasSlice, a.keyframe = nil, false, false
	return unit
}

// Flush returns the last complete picture; prefix-only input is incomplete.
func (a *AccessUnitAssembler) Flush() (*AccessUnit, error) {
	if !a.hasSlice {
		if len(a.bytes) == 0 {
			return nil, nil
		}
		return nil, ErrUnsupportedH264
	}
	return a.take(), nil
}
