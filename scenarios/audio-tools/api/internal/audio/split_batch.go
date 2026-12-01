package audio

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const maxBatchedSplitChunks = 32

// splitUniformBatch decodes once and streams each output through a separate
// inherited pipe. Every output spends the same budget before retaining bytes.
func splitUniformBatch(ctx context.Context, input []byte, format, outFormat string, starts, ends []float64) ([][]byte, error) {
	tmp, err := writeTempInputs([][]byte{input})
	if err != nil {
		return nil, err
	}
	defer tmp.cleanup()

	var graph strings.Builder
	fmt.Fprintf(&graph, "[0:a]asplit=%d", len(starts))
	for i := range starts {
		fmt.Fprintf(&graph, "[in%d]", i)
	}
	for i, start := range starts {
		fmt.Fprintf(&graph, ";[in%d]atrim=start=%s", i, strconv.FormatFloat(start, 'f', -1, 64))
		if ends[i] > 0 {
			fmt.Fprintf(&graph, ":duration=%s", strconv.FormatFloat(ends[i]-start, 'f', -1, 64))
		}
		fmt.Fprintf(&graph, ",asetpts=PTS-STARTPTS[out%d]", i)
	}
	args := append(ffmpegBaseArgsAt("error"), inputFormatArgs(format)...)
	args = append(args, "-i", tmp.paths[0], "-filter_complex", graph.String())
	for i := range starts {
		args = append(args, "-map", fmt.Sprintf("[out%d]", i), "-f", muxerFor(outFormat), fmt.Sprintf("pipe:%d", i+3))
	}
	return splitPipeOutputs(ctx, args, len(starts))
}

func canBatchSplit(count int) bool {
	_, native := DefaultRunner.(execRunner)
	// Windows os/exec cannot inherit arbitrary file descriptors.
	return native && runtime.GOOS != "windows" && count >= 2 && count <= maxBatchedSplitChunks
}

func splitPipeOutputs(ctx context.Context, args []string, count int) ([][]byte, error) {
	if !hasFfmpeg() {
		return nil, ErrFFmpegMissing
	}
	processCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(processCtx, "ffmpeg", args...)
	var stderr nativeDiagnostics
	cmd.Stderr = &stderr
	readers := make([]*os.File, 0, count)
	defer func() {
		for _, f := range readers {
			_ = f.Close()
		}
		for _, f := range cmd.ExtraFiles {
			_ = f.Close()
		}
	}()
	for range count {
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		readers = append(readers, r)
		cmd.ExtraFiles = append(cmd.ExtraFiles, w)
	}
	if err := cmd.Start(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("%w: %w", ErrFfmpegExec, err)
	}
	for _, file := range cmd.ExtraFiles {
		_ = file.Close()
	}
	cmd.ExtraFiles = nil
	budget := budgetFromContext(ctx)
	outputs := make([]cappedOutput, count)
	readErrs := make([]error, count)
	var readersDone sync.WaitGroup
	for i, src := range readers {
		outputs[i] = cappedOutput{budget: budget, stop: stop}
		readersDone.Go(func() {
			if _, err := io.Copy(&outputs[i], src); err != nil {
				readErrs[i] = err
				stop()
			}
			_ = src.Close()
		})
	}
	waitErr := cmd.Wait()
	readersDone.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	for i, err := range readErrs {
		if err != nil {
			return nil, fmt.Errorf("read split output %d: %w", i, err)
		}
	}
	if waitErr != nil {
		return nil, fmt.Errorf("%w: %w: %s", ErrFfmpegExec, waitErr, stderr.String())
	}
	chunks := make([][]byte, count)
	for i := range chunks {
		chunk := outputs[i].buffer
		if len(chunk) == 0 {
			return nil, fmt.Errorf("%w: ffmpeg produced empty audio for split output %d", ErrFfmpegExec, i)
		}
		if err := CompleteStreamedWAV(chunk); err != nil {
			return nil, err
		}
		chunks[i] = chunk
	}
	return chunks, nil
}
