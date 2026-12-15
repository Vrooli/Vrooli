package video

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	corestorage "github.com/vrooli/api-core/storage"
)

const AssembleOperation = "video_assemble"

type Sequence struct {
	archive            *os.File
	width, height, fps int
	frames             []sequenceFrame
}

type sequenceFrame struct {
	file *zip.File
	sum  [sha256.Size]byte
}

func OpenSequence(path string) (_ *Sequence, err error) {
	archive, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = archive.Close()
		}
	}()
	// The producer writes a plain ZIP without a comment. Bound its central
	// directory before archive/zip allocates or parses any member headers.
	stat, err := archive.Stat()
	if err != nil {
		return nil, err
	}
	var end [22]byte
	if stat.Size() < int64(len(end)) || stat.Size() > MaxInputBytes {
		return nil, errors.New("parallax archive is outside the byte limit")
	}
	if _, err := archive.ReadAt(end[:], stat.Size()-int64(len(end))); err != nil {
		return nil, err
	}
	records := binary.LittleEndian.Uint16(end[10:12])
	directoryBytes := binary.LittleEndian.Uint32(end[12:16])
	directoryAt := binary.LittleEndian.Uint32(end[16:20])
	if string(end[:4]) != "PK\x05\x06" || records < 3 || records > 181 || directoryBytes > 256<<10 ||
		int64(directoryAt)+int64(directoryBytes) != stat.Size()-int64(len(end)) ||
		binary.LittleEndian.Uint16(end[20:22]) != 0 {
		return nil, errors.New("parallax archive has an invalid or oversized central directory")
	}
	reader, err := zip.NewReader(archive, stat.Size())
	if err != nil {
		return nil, err
	}
	if len(reader.File) != int(records) {
		return nil, errors.New("parallax sequence requires 2 to 180 frames")
	}
	entries := make(map[string]*zip.File, len(reader.File))
	for _, file := range reader.File {
		if _, exists := entries[file.Name]; exists {
			return nil, errors.New("duplicate parallax archive member")
		}
		entries[file.Name] = file
	}
	data, err := readSequenceMember(entries["manifest.json"], 512<<10)
	if err != nil {
		return nil, fmt.Errorf("parallax manifest: %w", err)
	}
	var manifest struct {
		Profile string `json:"profile"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
		FPS     int    `json:"fps"`
		Frames  []struct {
			Name   string `json:"name"`
			SHA256 string `json:"sha256"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("parallax manifest: %w", err)
	}
	if manifest.Profile != "image-tools-layered-parallax-v1" ||
		manifest.Width < 2 || manifest.Height < 2 || manifest.Width > maxDimension || manifest.Height > maxDimension ||
		((manifest.Width+1)&^1)*((manifest.Height+1)&^1) > maxPixels ||
		(manifest.FPS != 24 && manifest.FPS != 30) || len(manifest.Frames) != len(entries)-1 {
		return nil, errors.New("parallax manifest has an unsupported profile, geometry, rate or frame count")
	}
	sequence := &Sequence{archive: archive, width: manifest.Width, height: manifest.Height, fps: manifest.FPS}
	var total uint64
	for i, entry := range manifest.Frames {
		name := fmt.Sprintf("frames/%06d.png", i)
		file := entries[name]
		if entry.Name != name || file == nil || file.UncompressedSize64 == 0 || file.UncompressedSize64 > maxFrameBytes {
			return nil, fmt.Errorf("invalid parallax frame %d", i)
		}
		total += file.UncompressedSize64
		if total > MaxInputBytes {
			return nil, errors.New("parallax sequence exceeds aggregate frame byte limit")
		}
		frame := sequenceFrame{file: file}
		if len(entry.SHA256) != 2*sha256.Size {
			return nil, fmt.Errorf("invalid parallax frame %d checksum", i)
		}
		if _, err := hex.Decode(frame.sum[:], []byte(entry.SHA256)); err != nil {
			return nil, fmt.Errorf("invalid parallax frame %d checksum: %w", i, err)
		}
		sequence.frames = append(sequence.frames, frame)
	}
	return sequence, nil
}

func (s *Sequence) Close() error { return s.archive.Close() }

func (s *Sequence) Visit(ctx context.Context, visit func([]byte) error) error {
	for i, frame := range s.frames {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := readSequenceMember(frame.file, maxFrameBytes)
		if err != nil {
			return fmt.Errorf("read parallax frame %d: %w", i, err)
		}
		if sha256.Sum256(data) != frame.sum {
			return fmt.Errorf("parallax frame %d checksum mismatch", i)
		}
		geometry, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || geometry.Width != s.width || geometry.Height != s.height {
			return fmt.Errorf("parallax frame %d has invalid geometry", i)
		}
		if err := visit(data); err != nil {
			return fmt.Errorf("process parallax frame %d: %w", i, err)
		}
	}
	return nil
}

func readSequenceMember(file *zip.File, limit int64) ([]byte, error) {
	if file == nil || file.UncompressedSize64 > uint64(limit) || !file.Mode().IsRegular() {
		return nil, errors.New("missing or oversized archive member")
	}
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if uint64(len(data)) != file.UncompressedSize64 || int64(len(data)) > limit {
		return nil, errors.New("archive member size mismatch")
	}
	return data, nil
}

func (t Tools) AssembleSequence(ctx context.Context, sequence *Sequence, output string) (Info, error) {
	return t.encodeFrameSequence(ctx, output, sequence.fps, sequence.width, sequence.height, len(sequence.frames), sequence.Visit)
}

func (t Tools) encodeFrameSequence(ctx context.Context, output string, fps, width, height, count int,
	visit func(context.Context, func([]byte) error) error) (result Info, runErr error) {
	if _, err := os.Lstat(output); !errors.Is(err, os.ErrNotExist) {
		if err != nil {
			return Info{}, err
		}
		return Info{}, errors.New("sequence encode requires an unused output path")
	}
	// The caller provides a fresh, private scratch directory.
	defer func() {
		if runErr != nil {
			_ = corestorage.RemoveFile(output)
		}
	}()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := t.frameEncoder(ctx, output, fps)
	var diagnostic bytes.Buffer
	cmd.Stderr = &limitedBuffer{buffer: &diagnostic, remaining: 4096}
	stream, err := cmd.StdinPipe()
	if err != nil {
		return Info{}, err
	}
	if err := cmd.Start(); err != nil {
		return Info{}, err
	}
	defer stopProcess(cancel, cmd)
	err = visit(ctx, func(frame []byte) error {
		_, err := stream.Write(frame)
		return err
	})
	if err != nil {
		return Info{}, err
	}
	if err := stream.Close(); err != nil {
		return Info{}, err
	}
	if err := cmd.Wait(); err != nil {
		return Info{}, fmt.Errorf("encode frame sequence: %w: %s", err, diagnostic.String())
	}
	result, err = t.probeRender(ctx, output)
	if err != nil {
		return Info{}, err
	}
	if result.Frames != count || result.Width != (width+1)&^1 ||
		result.Height != (height+1)&^1 || result.HasAudio {
		return Info{}, errors.New("encoded clip does not match the frame sequence")
	}
	return result, nil
}
