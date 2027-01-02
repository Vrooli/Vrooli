package ops

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

type tiffEntry struct {
	tag, typ uint16
	count    uint32
	value    [4]byte
}

func stripExifGPS(payload []byte) ([]byte, error) {
	if len(payload) < 14 {
		return nil, fmt.Errorf("%w: short EXIF/TIFF header", errMalformedJPEGMetadata)
	}
	t := payload[6:]
	order := binary.ByteOrder(binary.LittleEndian)
	switch string(t[:2]) {
	case "II":
	case "MM":
		order = binary.BigEndian
	default:
		return nil, fmt.Errorf("%w: bad TIFF byte order", errMalformedJPEGMetadata)
	}
	if order.Uint16(t[2:4]) != 42 {
		return nil, fmt.Errorf("%w: bad TIFF magic", errMalformedJPEGMetadata)
	}
	ifd := order.Uint32(t[4:8])
	entries, err := validateTIFFTree(t, order, ifd, make(map[uint32]bool), 0)
	if err != nil {
		return nil, fmt.Errorf("%w: EXIF: %v", errMalformedJPEGMetadata, err)
	}
	var retained []struct {
		tag   uint16
		value []byte
	}
	for _, e := range entries {
		if (e.tag != 0x013b && e.tag != 0x8298) || e.typ != 2 || e.count == 0 {
			continue
		}
		v, err := tiffValue(t, order, e)
		if err != nil {
			return nil, fmt.Errorf("%w: EXIF whitelist value: %v", errMalformedJPEGMetadata, err)
		}
		retained = append(retained, struct {
			tag   uint16
			value []byte
		}{e.tag, bytes.TrimRight(v, "\x00")})
	}
	if len(retained) == 0 {
		return nil, nil
	}
	// Build a fresh minimal TIFF. No original unknown/private entry or pointer
	// can survive this allowlist reconstruction.
	data := make([]byte, 8+2+12*len(retained)+4)
	copy(data, []byte{'I', 'I', 42, 0, 8, 0, 0, 0})
	outOrder := binary.LittleEndian
	outOrder.PutUint16(data[8:], uint16(len(retained)))
	for i, item := range retained {
		off := 10 + i*12
		outOrder.PutUint16(data[off:], item.tag)
		outOrder.PutUint16(data[off+2:], 2)
		outOrder.PutUint32(data[off+4:], uint32(len(item.value)+1))
		v := append(append([]byte(nil), item.value...), 0)
		if len(v) <= 4 {
			copy(data[off+8:off+12], v)
		} else {
			outOrder.PutUint32(data[off+8:], uint32(len(data)))
			data = append(data, v...)
		}
	}
	return append([]byte("Exif\x00\x00"), data...), nil
}

func parseTIFFIFD(t []byte, order binary.ByteOrder, offset uint32) ([]tiffEntry, error) {
	if uint64(offset)+2 > uint64(len(t)) {
		return nil, fmt.Errorf("IFD offset outside TIFF")
	}
	count := int(order.Uint16(t[offset:]))
	end := uint64(offset) + 2 + uint64(count)*12 + 4
	if end > uint64(len(t)) {
		return nil, fmt.Errorf("truncated IFD entries")
	}
	entries := make([]tiffEntry, 0, count)
	for i := 0; i < count; i++ {
		b := t[int(offset)+2+i*12:]
		e := tiffEntry{tag: order.Uint16(b), typ: order.Uint16(b[2:]), count: order.Uint32(b[4:])}
		copy(e.value[:], b[8:12])
		if _, err := tiffValue(t, order, e); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func validateTIFFTree(t []byte, order binary.ByteOrder, offset uint32, seen map[uint32]bool, depth int) ([]tiffEntry, error) {
	if depth > 32 {
		return nil, fmt.Errorf("TIFF IFD nesting exceeds limit")
	}
	if seen[offset] {
		return nil, fmt.Errorf("cyclic TIFF IFD pointer")
	}
	seen[offset] = true
	entries, err := parseTIFFIFD(t, order, offset)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.tag != 0x8769 && e.tag != 0x8825 && e.tag != 0xa005 && e.tag != 0x014a {
			continue
		}
		if e.typ != 4 && e.typ != 13 {
			return nil, fmt.Errorf("TIFF IFD pointer has type %d", e.typ)
		}
		v, err := tiffValue(t, order, e)
		if err != nil {
			return nil, err
		}
		for i := uint32(0); i < e.count; i++ {
			child := order.Uint32(v[i*4 : i*4+4])
			if child == 0 {
				continue
			}
			if _, err := validateTIFFTree(t, order, child, seen, depth+1); err != nil {
				return nil, err
			}
		}
	}
	nextOffset := uint64(offset) + 2 + uint64(len(entries))*12
	if nextOffset+4 > uint64(len(t)) {
		return nil, fmt.Errorf("truncated next-IFD pointer")
	}
	if next := order.Uint32(t[nextOffset : nextOffset+4]); next != 0 {
		if _, err := validateTIFFTree(t, order, next, seen, depth+1); err != nil {
			return nil, err
		}
	}
	return entries, nil
}

func tiffValue(t []byte, order binary.ByteOrder, e tiffEntry) ([]byte, error) {
	sizes := map[uint16]uint64{1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8, 13: 4}
	size, ok := sizes[e.typ]
	if !ok {
		return nil, fmt.Errorf("unknown TIFF type %d", e.typ)
	}
	n := size * uint64(e.count)
	if n > uint64(len(t)) {
		return nil, fmt.Errorf("TIFF value too large")
	}
	if n <= 4 {
		return e.value[:n], nil
	}
	off := uint64(order.Uint32(e.value[:]))
	if off+n > uint64(len(t)) {
		return nil, fmt.Errorf("TIFF value outside container")
	}
	return t[off : off+n], nil
}

const (
	dcNS        = "http://purl.org/dc/elements/1.1/"
	xmpRightsNS = "http://ns.adobe.com/xap/1.0/rights/"
	photoshopNS = "http://ns.adobe.com/photoshop/1.0/"
	rdfNS       = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	xmlNS       = "http://www.w3.org/XML/1998/namespace"
)
