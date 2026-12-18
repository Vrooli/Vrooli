package video

import (
	"context"
	"errors"
	"fmt"
	"image"
)

const maxSampleCount = 12

func validateSampleTimestamps(timestamps []int64) error {
	if len(timestamps) < 1 || len(timestamps) > maxSampleCount {
		return errors.New("request 1 to 12 timestamps")
	}
	for i, timestamp := range timestamps {
		if timestamp < 0 || timestamp >= maxDurationMS+maxExtendMS || i > 0 && timestamp <= timestamps[i-1] {
			return errors.New("timestamps must be increasing and within the supported video duration")
		}
	}
	return nil
}

// visitSamples seeks to each requested position. FFmpeg selects the first
// decoded display frame at or after that position.
func (t Tools) visitSamples(ctx context.Context, input string, source Info, timestamps []int64, filter string, visit func(int, image.Image) error) error {
	return visitSampleCommands(input, source, timestamps, filter, func(i int, args []string) error {
		_, err := t.decodePixelFrames(ctx, args, func(frame image.Image) error {
			return visit(i, frame)
		})
		return err
	})
}

func visitSampleCommands(input string, source Info, timestamps []int64, filter string, visit func(int, []string) error) error {
	if timestamps[len(timestamps)-1] >= source.DurationMS {
		return errors.New("timestamps must be inside the source clip")
	}
	for i, timestamp := range timestamps {
		args := append(editArgs(), editInput(input, timestamp)...)
		args = append(args, "-map", "0:v:0", "-frames:v", "1")
		if filter != "" {
			args = append(args, "-vf", filter)
		}
		if err := visit(i, args); err != nil {
			return fmt.Errorf("could not extract a frame at %d ms: %w", timestamp, err)
		}
	}
	return nil
}
