package audioformat

import (
	"bufio"
	"encoding/binary"
	"errors"
	"io"
)

var (
	ErrSourceRequiresSeek = errors.New("recording media data precedes its metadata and requires seekable input")
	errInvalidMediaLayout = errors.New("could not inspect the recording container before decoding")
)

// A decoder can read from a nonseekable pipe. Verify the top-level
// ISO base media (M4A/MP4) box order before ffmpeg can emit any audio. The
// layout inspection reads at most this prefix, independent of recording size.
const mediaLayoutPrefix = 64 * 1024

// PreparePCMDecodeSource preserves the ordinary decoder pipe. For a supported
// tail-index M4A it uses the same immutable source's authenticated random reads
// to stream the movie index first. The caller keeps both readers live through
// the decode and bypasses preparation for declared raw PCM.
func PreparePCMDecodeSource(source io.Reader, indexed io.ReaderAt, size int64) (io.Reader, error) {
	prepared, err := inspectPCMDecodeSource(source)
	if err == ErrSourceRequiresSeek && indexed != nil {
		return relocateM4A(indexed, size)
	}
	return prepared, err
}

func inspectPCMDecodeSource(source io.Reader) (io.Reader, error) {
	reader := bufio.NewReaderSize(source, mediaLayoutPrefix)
	header, err := reader.Peek(8)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if !isISOBaseMedia(header) {
		return reader, nil
	}

	for offset := 0; offset <= mediaLayoutPrefix-8; {
		prefix, err := reader.Peek(offset + 8)
		if err != nil {
			return nil, errInvalidMediaLayout
		}
		box := prefix[offset:]
		boxType := string(box[4:8])
		headerBytes := uint64(8)
		size := uint64(binary.BigEndian.Uint32(box[:4]))
		if size == 1 {
			prefix, err = reader.Peek(offset + 16)
			if err != nil {
				return nil, errInvalidMediaLayout
			}
			size = binary.BigEndian.Uint64(prefix[offset+8:])
			headerBytes = 16
		}
		switch boxType {
		case "moov":
			if size >= headerBytes {
				return reader, nil
			}
		case "mdat":
			if size >= headerBytes {
				return nil, ErrSourceRequiresSeek
			}
		}
		if size < headerBytes || size > uint64(mediaLayoutPrefix-offset) {
			return nil, errInvalidMediaLayout
		}
		offset += int(size)
	}
	return nil, errInvalidMediaLayout
}

func isISOBaseMedia(header []byte) bool {
	return len(header) >= 8 && string(header[4:8]) == "ftyp"
}
