package video

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	corestorage "github.com/vrooli/api-core/storage"
)

type stabilization struct {
	filter    string
	method    string
	directory string
}

func (t Tools) stabilization(ctx context.Context, input, output string, start, duration int64, source Info) (stabilization, error) {
	var filters bytes.Buffer
	if err := run(ctx, t.ffmpeg, []string{"-hide_banner", "-filters"}, &filters); err != nil {
		return stabilization{}, err
	}
	if !bytes.Contains(filters.Bytes(), []byte(" vidstabdetect ")) || !bytes.Contains(filters.Bytes(), []byte(" vidstabtransform ")) {
		return stabilization{filter: "deshake=edge=mirror", method: "deshake"}, nil
	}
	directory, err := corestorage.CreateTempDir(filepath.Dir(output), ".stabilize-")
	if err != nil {
		return stabilization{}, err
	}
	args := append(editArgs(), editInput(input, start)...)
	args = append(args, "-map", "0:v:0", "-vf", "trim=duration="+seconds(duration)+
		",vidstabdetect=shakiness=6:accuracy=12:result=transforms.trf", "-an", "-f", "null", "-")
	t.ffmpegDir = directory
	if err := runCommand(ctx, t.ffmpegCommand(ctx, args...), nil); err != nil {
		_ = corestorage.RemoveTree(directory)
		return stabilization{}, fmt.Errorf("analyze camera motion: %w", err)
	}
	maxShift := max(8, min(source.Width, source.Height)/24)
	return stabilization{
		filter: fmt.Sprintf("vidstabtransform=input=transforms.trf:smoothing=6:optzoom=1:zoom=2:maxshift=%d:maxangle=0.03:interpol=bicubic:crop=black", maxShift),
		method: "vidstab", directory: directory,
	}, nil
}
