package ops

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
)

var errMalformedJPEGMetadata = errors.New("ops: malformed JPEG metadata")

// stripJPEGGPSMetadata removes location, private and unrecognized JPEG APP/COM
// metadata while preserving valid JFIF and ICC color profiles plus rebuilt,
// explicitly whitelisted authorship fields. Entropy-coded scan data is copied
// without decoding or re-encoding, including restart markers and byte-stuffed
// values.
func stripJPEGGPSMetadata(src []byte) ([]byte, error) {
	if len(src) < 4 || src[0] != 0xff || src[1] != 0xd8 {
		return nil, fmt.Errorf("%w: missing SOI", errMalformedJPEGMetadata)
	}
	out := append([]byte(nil), src[:2]...)
	pos := 2
	inScan := false
	sawSOS := false
	for pos < len(src) {
		if inScan {
			markerStart, err := nextJPEGMarker(src, pos)
			if err != nil {
				return nil, err
			}
			out = append(out, src[pos:markerStart]...)
			pos = markerStart
			inScan = false
		}
		start := pos
		if src[pos] != 0xff {
			return nil, fmt.Errorf("%w: expected marker at byte %d", errMalformedJPEGMetadata, pos)
		}
		for pos < len(src) && src[pos] == 0xff {
			pos++
		}
		if pos >= len(src) {
			return nil, fmt.Errorf("%w: truncated marker", errMalformedJPEGMetadata)
		}
		marker := src[pos]
		pos++
		if marker == 0x00 {
			return nil, fmt.Errorf("%w: stuffed byte before scan", errMalformedJPEGMetadata)
		}
		if marker == 0xd9 {
			if !sawSOS {
				return nil, fmt.Errorf("%w: EOI before SOS", errMalformedJPEGMetadata)
			}
			if pos != len(src) {
				return nil, fmt.Errorf("%w: unexamined bytes after EOI", errMalformedJPEGMetadata)
			}
			return append(out, src[start:pos]...), nil
		}
		if marker == 0xda {
			if pos+2 > len(src) {
				return nil, fmt.Errorf("%w: truncated SOS length", errMalformedJPEGMetadata)
			}
			length := int(binary.BigEndian.Uint16(src[pos : pos+2]))
			if length < 8 || pos+length > len(src) {
				return nil, fmt.Errorf("%w: invalid SOS length", errMalformedJPEGMetadata)
			}
			components := int(src[pos+2])
			if components == 0 || length != 6+2*components {
				return nil, fmt.Errorf("%w: invalid SOS component list", errMalformedJPEGMetadata)
			}
			out = append(out, src[start:pos+length]...)
			pos += length
			sawSOS = true
			inScan = true
			continue
		}
		if marker == 0xd8 {
			return nil, fmt.Errorf("%w: nested SOI marker", errMalformedJPEGMetadata)
		}
		if marker == 0x01 || marker >= 0xd0 && marker <= 0xd7 {
			out = append(out, src[start:pos]...)
			continue
		}
		if pos+2 > len(src) {
			return nil, fmt.Errorf("%w: truncated marker length", errMalformedJPEGMetadata)
		}
		length := int(binary.BigEndian.Uint16(src[pos : pos+2]))
		if length < 2 || pos+length > len(src) {
			return nil, fmt.Errorf("%w: invalid marker length for ff%02x", errMalformedJPEGMetadata, marker)
		}
		payload := src[pos+2 : pos+length]
		segmentEnd := pos + length
		keep := true
		var replacement []byte
		var err error
		switch {
		case marker == 0xe0:
			keep = validJFIF(payload)
		case marker == 0xe1 && bytes.HasPrefix(payload, []byte("Exif\x00\x00")):
			keep = false
			replacement, err = stripExifGPS(payload)
		case marker == 0xe1 && bytes.HasPrefix(payload, []byte("http://ns.adobe.com/xap/1.0/\x00")):
			keep = false
			replacement, err = stripXMP(payload)
		case marker == 0xe2 && bytes.HasPrefix(payload, []byte("ICC_PROFILE\x00")):
			// ICC APP2 chunks describe how to render the encoded pixel values;
			// they are color data, not location metadata. Preserve each original
			// chunk byte-for-byte so removing GPS does not change color meaning.
			keep = true
		case marker == 0xed && bytes.HasPrefix(payload, []byte("Photoshop 3.0\x00")):
			keep = false
			replacement, err = stripPhotoshopIPTC(payload)
		case marker >= 0xe0 && marker <= 0xef || marker == 0xfe:
			keep = false
		}
		if err != nil {
			return nil, err
		}
		if replacement != nil {
			if len(replacement) > 65533 {
				return nil, fmt.Errorf("%w: retained metadata exceeds JPEG segment limit", errMalformedJPEGMetadata)
			}
			if len(replacement) > 0 {
				out = appendJPEGSegment(out, marker, replacement)
			}
		} else if keep {
			out = append(out, src[start:segmentEnd]...)
		}
		pos = segmentEnd
	}
	return nil, fmt.Errorf("%w: missing SOS", errMalformedJPEGMetadata)
}

// nextJPEGMarker finds the next marker that terminates entropy-coded scan data.
// A stuffed FF00 byte and restart markers are part of the scan and are skipped.
func nextJPEGMarker(src []byte, pos int) (int, error) {
	for pos < len(src) {
		if src[pos] != 0xff {
			pos++
			continue
		}
		start := pos
		for pos < len(src) && src[pos] == 0xff {
			pos++
		}
		if pos >= len(src) {
			return 0, fmt.Errorf("%w: truncated marker after scan", errMalformedJPEGMetadata)
		}
		marker := src[pos]
		pos++
		if marker == 0x00 || marker >= 0xd0 && marker <= 0xd7 {
			continue
		}
		return start, nil
	}
	return 0, fmt.Errorf("%w: scan has no terminating marker", errMalformedJPEGMetadata)
}

func appendJPEGSegment(dst []byte, marker byte, payload []byte) []byte {
	dst = append(dst, 0xff, marker, 0, 0)
	binary.BigEndian.PutUint16(dst[len(dst)-2:], uint16(len(payload)+2))
	return append(dst, payload...)
}

func validJFIF(payload []byte) bool {
	return len(payload) >= 14 && bytes.HasPrefix(payload, []byte("JFIF\x00")) &&
		payload[5] == 1 && payload[6] <= 2 && payload[7] <= 2 &&
		binary.BigEndian.Uint16(payload[8:10]) > 0 && binary.BigEndian.Uint16(payload[10:12]) > 0 &&
		len(payload) == 14+3*int(payload[12])*int(payload[13])
}
