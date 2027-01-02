package audioformat

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
)

// IndexedCanonicalPCM returns the exact canonical PCM byte extent of an
// indexed source. It recognizes explicitly declared raw PCM and the fixed
// 44-byte layout emitted by WAVFromCanonicalPCM. A WAV with any other format,
// chunk layout, or inconsistent size must go through the ordinary decoder.
func IndexedCanonicalPCM(codec Codec, source io.ReaderAt, size int64) (*io.SectionReader, error) {
	if source == nil || size <= 0 {
		return nil, nil
	}
	switch codec {
	case CodecPCMS16LE:
		return io.NewSectionReader(source, 0, size), nil
	case CodecWAV:
		expected := WAVFromCanonicalPCM(nil)
		headerBytes := int64(len(expected))
		dataBytes := size - headerBytes
		if dataBytes <= 0 || dataBytes%CanonicalBytesPerSample != 0 || size-8 > math.MaxUint32 {
			return nil, nil
		}
		var header [44]byte
		if _, err := io.ReadFull(io.NewSectionReader(source, 0, headerBytes), header[:]); err != nil {
			return nil, err
		}
		binary.LittleEndian.PutUint32(expected[4:8], uint32(size-8))
		binary.LittleEndian.PutUint32(expected[40:44], uint32(dataBytes))
		if bytes.Equal(header[:], expected) {
			return io.NewSectionReader(source, headerBytes, dataBytes), nil
		}
	}
	return nil, nil
}
