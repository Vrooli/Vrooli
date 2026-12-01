package audio

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"sync"
)

const maxBatchedSplitChunks = 32

// appendSplitOutputArgs makes adjacent windows share an absolute boundary on
// the decoded sample clock. Separate rounded start and duration values can
// otherwise drop or repeat one sample at their junction.
func appendSplitOutputArgs(args []string, start, end float64, outFormat, destination string) []string {
	if start == 0 && end == 0 {
		return appendTrimOutputArgs(args, start, end, outFormat, destination)
	}
	filter := "asettb=1/sr,asetpts=N,atrim=start=" + strconv.FormatFloat(start, 'f', -1, 64)
	if end > 0 {
		filter += ":end=" + strconv.FormatFloat(end, 'f', -1, 64)
	}
	return append(args, "-af", filter+",asetpts=N", "-f", muxerFor(outFormat), destination)
}

// useSplitWAVClock reports the actual PCM output timeline from the same WAV
// data lengths used to finalize pipe outputs.
func useSplitWAVClock(chunks []SplitChunk) {
	frames := make([]uint32, len(chunks))
	var sampleRate uint32
	for i, chunk := range chunks {
		if !isRIFFWAV(chunk.Audio) {
			return
		}
		data, err := findWAVData(chunk.Audio)
		if err != nil || data.sampleRate == 0 || data.blockAlign == 0 || data.size == 0 ||
			uint64(data.size) > uint64(len(chunk.Audio)-data.offset-8) || data.size%uint32(data.blockAlign) != 0 {
			return
		}
		if i == 0 {
			sampleRate = data.sampleRate
		} else if sampleRate != data.sampleRate {
			return
		}
		frames[i] = data.size / uint32(data.blockAlign)
	}
	var start uint64
	for i, count := range frames {
		chunks[i].Start = float64(start) / float64(sampleRate)
		chunks[i].Duration = float64(count) / float64(sampleRate)
		start += uint64(count)
	}
}

// splitBatches decodes one input per group and streams the encoded windows
// through separate inherited pipes with a shared output budget.
func splitBatches(ctx context.Context, input []byte, format, outFormat string, starts, ends []float64, seekableFirstStream bool) ([][]byte, error) {
	inputArgs := append(rawPCMInputArgs(format), "-i", "pipe:0")
	if seekableFirstStream {
		// Preserve the uniform batch path's seekable input and first audio stream.
		tmp, err := writeTempInputs([][]byte{input})
		if err != nil {
			return nil, err
		}
		defer tmp.cleanup()
		inputArgs = append(inputFormatArgs(format), "-i", tmp.paths[0])
		input = nil
	}
	chunks := make([][]byte, 0, len(starts))
	for first := 0; first < len(starts); first += maxBatchedSplitChunks {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		last := min(first+maxBatchedSplitChunks, len(starts))
		args := append(ffmpegBaseArgsAt("error"), inputArgs...)
		for i := first; i < last; i++ {
			if seekableFirstStream {
				args = append(args, "-map", "0:a:0")
			}
			args = appendSplitOutputArgs(args, starts[i], ends[i], outFormat, fmt.Sprintf("pipe:%d", i-first+3))
		}
		batch, err := splitPipeOutputs(ctx, input, args, last-first)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, batch...)
	}
	return chunks, nil
}

func canBatchSplit(count int) bool {
	_, native := DefaultRunner.(execRunner)
	// Windows os/exec cannot inherit arbitrary file descriptors.
	return native && runtime.GOOS != "windows" && count >= 2
}

func splitPipeOutputs(ctx context.Context, input []byte, args []string, count int) ([][]byte, error) {
	if !hasFfmpeg() {
		return nil, ErrFFmpegMissing
	}
	processCtx, stop := context.WithCancel(ctx)
	defer stop()
	cmd := exec.CommandContext(processCtx, "ffmpeg", args...)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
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
