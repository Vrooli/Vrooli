package audioformat

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
	"slices"
)

// Two hours at 192 kHz AAC uses about 1.35 million 1024-sample packets.
// Bound validation and working memory independently of encoded media size.
const (
	maxMovieIndexBytes = 8 << 20
	maxAudioPackets    = 2_000_000
	maxBoxesPerLevel   = 128
)

type movBox struct {
	kind       string
	start, end int64
	header     int64
}

func (b movBox) bodyStart() int64 { return b.start + b.header }

func scanMOVBoxes(src io.ReaderAt, size int64, visit func(movBox) error) error {
	var header [16]byte
	for offset, boxes := int64(0), 0; offset < size; boxes++ {
		if boxes >= maxBoxesPerLevel || size-offset < 8 {
			return errInvalidMediaLayout
		}
		if _, err := src.ReadAt(header[:8], offset); err != nil {
			return err
		}
		box := movBox{kind: string(header[4:8]), start: offset, header: 8}
		length := uint64(binary.BigEndian.Uint32(header[:4]))
		if length == 1 {
			if size-offset < 16 {
				return errInvalidMediaLayout
			}
			if _, err := src.ReadAt(header[8:], offset+8); err != nil {
				return err
			}
			length, box.header = binary.BigEndian.Uint64(header[8:]), 16
		}
		if length < uint64(box.header) || length > uint64(size-offset) {
			return errInvalidMediaLayout
		}
		box.end = offset + int64(length)
		if err := visit(box); err != nil {
			return err
		}
		offset = box.end
	}
	return nil
}

func relocateM4A(src io.ReaderAt, size int64) (io.Reader, error) {
	var ftyp, media, index movBox
	err := scanMOVBoxes(src, size, func(box movBox) error {
		var destination *movBox
		switch box.kind {
		case "ftyp":
			destination = &ftyp
		case "mdat":
			destination = &media
		case "moov":
			destination = &index
		case "free", "skip", "wide":
			return nil
		default:
			return ErrSourceRequiresSeek
		}
		if destination.end != 0 {
			return ErrSourceRequiresSeek
		}
		*destination = box
		return nil
	})
	if err != nil {
		return nil, err
	}
	if ftyp.end == 0 || ftyp.start != 0 || media.end == 0 || index.end == 0 {
		return nil, errInvalidMediaLayout
	}
	indexSize := index.end - index.start
	if media.start >= index.start || indexSize > maxMovieIndexBytes {
		return nil, ErrSourceRequiresSeek
	}
	movie := make([]byte, indexSize)
	if _, err := src.ReadAt(movie, index.start); err != nil {
		return nil, err
	}
	if err := rewriteMovieOffsets(movie[index.header:], media, uint64(indexSize)); err != nil {
		return nil, err
	}
	return io.MultiReader(
		io.NewSectionReader(src, 0, media.start),
		bytes.NewReader(movie),
		io.NewSectionReader(src, media.start, index.start-media.start),
		io.NewSectionReader(src, index.end, size-index.end),
	), nil
}

// movChildren inspects one bounded level. Offset-bearing extensions need
// their own validated rewrite before they can be admitted.
func movChildren(data []byte, allowed ...string) (map[string][]byte, error) {
	if len(data) == 0 {
		return nil, errInvalidMediaLayout
	}
	children := make(map[string][]byte, len(allowed))
	err := scanMOVBoxes(bytes.NewReader(data), int64(len(data)), func(box movBox) error {
		if !slices.Contains(allowed, box.kind) || children[box.kind] != nil {
			return ErrSourceRequiresSeek
		}
		children[box.kind] = data[box.bodyStart():box.end]
		return nil
	})
	return children, err
}

func rewriteMovieOffsets(movie []byte, media movBox, shift uint64) error {
	movieChildren, err := movChildren(movie, "mvhd", "trak", "udta", "free")
	if err != nil {
		return err
	}
	track, err := movChildren(movieChildren["trak"], "tkhd", "edts", "mdia", "udta", "free")
	if err != nil {
		return err
	}
	for _, metadata := range [][]byte{movieChildren["udta"], track["udta"]} {
		if metadata != nil {
			if err := verifyMovieMetadata(metadata); err != nil {
				return err
			}
		}
	}
	if edits := track["edts"]; edits != nil {
		if _, err := movChildren(edits, "elst"); err != nil {
			return err
		}
	}
	mediaChildren, err := movChildren(track["mdia"], "mdhd", "hdlr", "minf", "elng", "free")
	if err != nil {
		return err
	}
	if len(movieChildren["mvhd"]) < 100 || len(track["tkhd"]) < 84 || len(mediaChildren["mdhd"]) < 24 {
		return errInvalidMediaLayout
	}
	handler := mediaChildren["hdlr"]
	if len(handler) < 24 || string(handler[8:12]) != "soun" {
		return ErrSourceRequiresSeek
	}
	info, err := movChildren(mediaChildren["minf"], "smhd", "dinf", "stbl", "hdlr", "free")
	if err != nil {
		return err
	}
	if err := verifyLocalMediaReference(info["dinf"]); err != nil {
		return err
	}
	table, err := movChildren(info["stbl"], "stsd", "stts", "stsc", "stsz", "stco", "co64", "stss", "sdtp", "sgpd", "sbgp")
	if err != nil {
		return err
	}
	if err := verifyAudioSampleEntry(table["stsd"]); err != nil {
		return err
	}
	for _, group := range [][]byte{table["sgpd"], table["sbgp"]} {
		if group != nil && (len(group) < 8 || (string(group[4:8]) != "roll" && string(group[4:8]) != "prol")) {
			return ErrSourceRequiresSeek
		}
	}
	return rewriteChunkOffsets(table, media, shift)
}

func verifyLocalMediaReference(data []byte) error {
	info, err := movChildren(data, "dref")
	if err != nil {
		return err
	}
	dref := info["dref"]
	if len(dref) < 8 || binary.BigEndian.Uint32(dref[:4]) != 0 || binary.BigEndian.Uint32(dref[4:8]) != 1 {
		return ErrSourceRequiresSeek
	}
	references, err := movChildren(dref[8:], "url ")
	if err != nil {
		return err
	}
	// A local data reference has only the version and self-contained flag.
	if len(references["url "]) != 4 || binary.BigEndian.Uint32(references["url "]) != 1 {
		return ErrSourceRequiresSeek
	}
	return nil
}

func verifyAudioSampleEntry(description []byte) error {
	if len(description) < 8 || binary.BigEndian.Uint32(description[:4]) != 0 || binary.BigEndian.Uint32(description[4:8]) != 1 {
		return ErrSourceRequiresSeek
	}
	entries, err := movChildren(description[8:], "mp4a", "alac")
	if err != nil {
		return err
	}
	if len(entries) != 1 {
		return ErrSourceRequiresSeek
	}
	codec, config := "mp4a", "esds"
	if entries["alac"] != nil {
		codec, config = "alac", "alac"
	}
	sample := entries[codec]
	// AudioSampleEntry version 0 has a 28-byte fixed header. Data reference 1
	// is the sole local reference validated above.
	if len(sample) < 28 || binary.BigEndian.Uint16(sample[6:8]) != 1 || binary.BigEndian.Uint16(sample[8:10]) != 0 {
		return ErrSourceRequiresSeek
	}
	boxes, err := movChildren(sample[28:], config, "btrt", "chan", "free")
	if err != nil {
		return err
	}
	if codec == "alac" {
		if len(boxes[config]) != 28 || binary.BigEndian.Uint32(boxes[config][:4]) != 0 {
			return errInvalidMediaLayout
		}
		return nil
	}
	return verifyAACDescriptor(boxes[config])
}

func verifyMovieMetadata(data []byte) error {
	user, err := movChildren(data, "meta", "free")
	if err != nil || user["meta"] == nil {
		return err
	}
	meta := user["meta"]
	if len(meta) < 4 || binary.BigEndian.Uint32(meta[:4]) != 0 {
		return ErrSourceRequiresSeek
	}
	children, err := movChildren(meta[4:], "hdlr", "keys", "ilst", "free")
	if err != nil || children["ilst"] == nil {
		return err
	}
	items := children["ilst"]
	return scanMOVBoxes(bytes.NewReader(items), int64(len(items)), func(box movBox) error {
		switch box.kind {
		case "\xa9too", "\xa9nam", "\xa9day", "\xa9ART", "\xa9alb", "\xa9cmt", "\xa9gen", "\xa9wrt", "\xa9cpy", "\xa9mak", "\xa9mod", "\xa9swr",
			"desc", "cprt", "ldes", "aART", "cpil", "gnre", "tmpo", "pgap", "rtng", "----", "trkn", "disk":
		default:
			index := binary.BigEndian.Uint32([]byte(box.kind))
			if index == 0 || index > maxBoxesPerLevel || children["keys"] == nil {
				return ErrSourceRequiresSeek
			}
		}
		_, err := movChildren(items[box.bodyStart():box.end], "data", "mean", "name")
		return err
	})
}

func verifyAACDescriptor(data []byte) error {
	if len(data) < 4 || binary.BigEndian.Uint32(data[:4]) != 0 {
		return errInvalidMediaLayout
	}
	es, ok := readMPEGDescriptor(data[4:], 3)
	if !ok || len(es) < 3 {
		return errInvalidMediaLayout
	}
	flags := es[2]
	if flags&0x40 != 0 { // ES_Descriptor URL_Flag
		return ErrSourceRequiresSeek
	}
	offset := 3
	if flags&0x80 != 0 { // streamDependenceFlag
		offset += 2
	}
	if flags&0x20 != 0 { // OCRstreamFlag
		offset += 2
	}
	if offset >= len(es) {
		return errInvalidMediaLayout
	}
	decoder, ok := readMPEGDescriptor(es[offset:], 4)
	if !ok || len(decoder) < 13 {
		return errInvalidMediaLayout
	}
	switch decoder[0] {
	case 0x40, 0x66, 0x67, 0x68: // MPEG-4 audio and MPEG-2 AAC profiles
	default:
		return ErrSourceRequiresSeek
	}
	return nil
}

func readMPEGDescriptor(data []byte, tag byte) ([]byte, bool) {
	if len(data) < 2 || data[0] != tag {
		return nil, false
	}
	length := 0
	for i := 1; i < len(data) && i <= 4; i++ {
		length = length<<7 | int(data[i]&0x7f)
		if data[i]&0x80 == 0 {
			if length > len(data)-i-1 {
				return nil, false
			}
			return data[i+1 : i+1+length], true
		}
	}
	return nil, false
}

func countedMOVTable(data []byte, entryBytes int) ([]byte, error) {
	if len(data) < 8 || binary.BigEndian.Uint32(data[:4]) != 0 {
		return nil, errInvalidMediaLayout
	}
	count := binary.BigEndian.Uint32(data[4:8])
	data = data[8:]
	if count == 0 || count > maxAudioPackets || uint64(count)*uint64(entryBytes) != uint64(len(data)) {
		return nil, errInvalidMediaLayout
	}
	return data, nil
}

func rewriteChunkOffsets(table map[string][]byte, media movBox, shift uint64) error {
	rawOffsets, width := table["stco"], 4
	if table["co64"] != nil {
		if rawOffsets != nil {
			return errInvalidMediaLayout
		}
		rawOffsets, width = table["co64"], 8
	}
	offsets, err := countedMOVTable(rawOffsets, width)
	if err != nil {
		return err
	}
	chunkCount := uint32(len(offsets) / width)
	mapping, err := countedMOVTable(table["stsc"], 12)
	if err != nil {
		return err
	}
	var first uint32
	for row := 0; row < len(mapping); row += 12 {
		entry := mapping[row:]
		next := binary.BigEndian.Uint32(entry[:4])
		if (row == 0 && next != 1) || next <= first || next > chunkCount ||
			binary.BigEndian.Uint32(entry[4:8]) == 0 || binary.BigEndian.Uint32(entry[8:12]) != 1 {
			return errInvalidMediaLayout
		}
		first = next
	}
	rawSizes := table["stsz"]
	if len(rawSizes) < 12 || binary.BigEndian.Uint32(rawSizes[:4]) != 0 {
		return errInvalidMediaLayout
	}
	size := binary.BigEndian.Uint32(rawSizes[4:8])
	samples := binary.BigEndian.Uint32(rawSizes[8:12])
	sizes := rawSizes[12:]
	if samples == 0 || samples > maxAudioPackets ||
		(size == 0 && len(sizes) != 4*int(samples)) || (size != 0 && len(sizes) != 0) {
		return errInvalidMediaLayout
	}
	timing, err := countedMOVTable(table["stts"], 8)
	if err != nil {
		return err
	}
	var timed uint64
	for row := 0; row < len(timing); row += 8 {
		entry := timing[row:]
		if binary.BigEndian.Uint32(entry[:4]) == 0 || binary.BigEndian.Uint32(entry[4:8]) == 0 {
			return errInvalidMediaLayout
		}
		timed += uint64(binary.BigEndian.Uint32(entry[:4]))
	}
	if timed != uint64(samples) {
		return errInvalidMediaLayout
	}

	nextSample, mapRow := uint32(0), 0
	previousEnd := uint64(media.bodyStart())
	for chunk := uint32(1); chunk <= chunkCount; chunk++ {
		if mapRow+12 < len(mapping) && binary.BigEndian.Uint32(mapping[mapRow+12:]) == chunk {
			mapRow += 12
		}
		count := binary.BigEndian.Uint32(mapping[mapRow+4:])
		if count > samples-nextSample {
			return errInvalidMediaLayout
		}
		chunkBytes := uint64(size) * uint64(count)
		if size == 0 {
			for packet := nextSample; packet < nextSample+count; packet++ {
				packetSize := binary.BigEndian.Uint32(sizes[4*packet:])
				if packetSize == 0 {
					return errInvalidMediaLayout
				}
				chunkBytes += uint64(packetSize)
			}
		}
		nextSample += count

		entry := offsets[int(chunk-1)*width:]
		offset := uint64(binary.BigEndian.Uint32(entry))
		if width == 8 {
			offset = binary.BigEndian.Uint64(entry)
		}
		if offset != previousEnd || offset > uint64(media.end) || chunkBytes > uint64(media.end)-offset {
			return errInvalidMediaLayout
		}
		previousEnd = offset + chunkBytes
		newOffset := offset + shift // bounded by the original declared source size
		if width == 8 {
			binary.BigEndian.PutUint64(entry, newOffset)
		} else {
			if newOffset > math.MaxUint32 {
				return ErrSourceRequiresSeek
			}
			binary.BigEndian.PutUint32(entry, uint32(newOffset))
		}
	}
	if nextSample != samples || previousEnd != uint64(media.end) {
		return errInvalidMediaLayout
	}
	return nil
}
