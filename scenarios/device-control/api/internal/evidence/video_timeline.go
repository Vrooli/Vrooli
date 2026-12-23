package evidence

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
)

// VideoTimeline describes presentation-time continuity in the encoded video
// artifact. Encoded gaps can indicate missing output intervals, but cannot
// establish how many source frames the device encoder dropped.
type VideoTimeline struct {
	FrameCount          int     `json:"frame_count"`
	MeasuredIntervals   int     `json:"measured_intervals"`
	MedianIntervalMS    float64 `json:"median_interval_ms"`
	MaximumIntervalMS   float64 `json:"maximum_interval_ms"`
	EncodedGapIntervals int     `json:"encoded_gap_intervals"`
	Accounting          string  `json:"accounting"` // measured, unknown
	Reason              string  `json:"reason,omitempty"`
	// AudioVideoOffsetMS is first decoded audio-frame PTS minus first decoded
	// video-frame PTS. Positive means the encoded audio stream starts later.
	// This is container timestamp alignment, not acoustic synchronization.
	AudioVideoOffsetMS         *float64 `json:"audio_video_offset_ms,omitempty"`
	AudioVideoOffsetAccounting string   `json:"audio_video_offset_accounting,omitempty"` // measured, unknown, not_applicable
	AudioVideoOffsetReason     string   `json:"audio_video_offset_reason,omitempty"`
}

// AnalyzePresentationTimestamps estimates the normal encoded frame interval
// from the median and counts intervals at least 1.5x that baseline. It accepts
// increasing timestamps only; duplicate or reversed PTS values make the
// artifact timeline untrustworthy and return an explicit unknown result.
func AnalyzePresentationTimestamps(timestamps []time.Duration) VideoTimeline {
	result := VideoTimeline{FrameCount: len(timestamps), Accounting: "unknown"}
	if len(timestamps) < 3 {
		result.Reason = "at least three presentation timestamps are required"
		return result
	}
	intervals := make([]time.Duration, 0, len(timestamps)-1)
	for i := 1; i < len(timestamps); i++ {
		delta := timestamps[i] - timestamps[i-1]
		if delta <= 0 {
			result.Reason = "presentation timestamps are duplicate or out of order"
			return result
		}
		intervals = append(intervals, delta)
	}
	sorted := append([]time.Duration(nil), intervals...)
	sortDurations(sorted)
	median := sorted[len(sorted)/2]
	if len(sorted)%2 == 0 {
		median = sorted[len(sorted)/2-1] + (sorted[len(sorted)/2]-sorted[len(sorted)/2-1])/2
	}
	if median <= 0 {
		result.Reason = "median presentation interval is not positive"
		return result
	}
	result.Accounting = "measured"
	result.MeasuredIntervals = len(intervals)
	result.MedianIntervalMS = float64(median) / float64(time.Millisecond)
	maximumInterval := time.Duration(0)
	for _, interval := range intervals {
		if interval > maximumInterval {
			maximumInterval = interval
		}
		if float64(interval) >= float64(median)*1.5 {
			result.EncodedGapIntervals++
		}
	}
	result.MaximumIntervalMS = float64(maximumInterval) / float64(time.Millisecond)
	return result
}

func sortDurations(values []time.Duration) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// MeasureVideoTimeline reads encoded frame presentation timestamps. It reports
// video output gaps and encoded audio/video start-time offset, not device-side
// source drops or acoustic synchronization.
func MeasureVideoTimeline(raw []byte) (VideoTimeline, error) {
	file, err := os.CreateTemp("", "device-control-timeline-*.mp4")
	if err != nil {
		return VideoTimeline{}, fmt.Errorf("create timeline input: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return VideoTimeline{}, fmt.Errorf("protect timeline input: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return VideoTimeline{}, fmt.Errorf("write timeline input: %w", err)
	}
	if err := file.Close(); err != nil {
		return VideoTimeline{}, fmt.Errorf("close timeline input: %w", err)
	}
	output, err := exec.Command(hosttools.Binary("ffprobe"), "-v", "error", "-show_streams", "-show_frames", "-show_entries", "stream=index,codec_type:frame=media_type,best_effort_timestamp_time", "-of", "json", path).Output()
	if err != nil {
		return VideoTimeline{}, fmt.Errorf("read video presentation timestamps: %w", err)
	}
	var decoded struct {
		Streams []struct {
			Type string `json:"codec_type"`
		} `json:"streams"`
		Frames []struct {
			Type      string `json:"media_type"`
			Timestamp string `json:"best_effort_timestamp_time"`
		} `json:"frames"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return VideoTimeline{}, fmt.Errorf("decode video presentation timestamps: %w", err)
	}
	timestamps := make([]time.Duration, 0, len(decoded.Frames))
	var firstAudio, firstVideo time.Duration
	hasAudioFrame, hasVideoFrame := false, false
	hasAudioStream := false
	for _, stream := range decoded.Streams {
		if stream.Type == "audio" {
			hasAudioStream = true
			break
		}
	}
	for _, frame := range decoded.Frames {
		if frame.Type != "video" && frame.Type != "audio" {
			continue
		}
		seconds, parseErr := strconv.ParseFloat(frame.Timestamp, 64)
		if parseErr != nil || math.IsNaN(seconds) || math.IsInf(seconds, 0) {
			return VideoTimeline{}, fmt.Errorf("invalid video presentation timestamp %q", frame.Timestamp)
		}
		stamp := time.Duration(seconds * float64(time.Second))
		switch frame.Type {
		case "video":
			timestamps = append(timestamps, stamp)
			if !hasVideoFrame || stamp < firstVideo {
				firstVideo, hasVideoFrame = stamp, true
			}
		case "audio":
			if !hasAudioFrame || stamp < firstAudio {
				firstAudio, hasAudioFrame = stamp, true
			}
		}
	}
	result := AnalyzePresentationTimestamps(timestamps)
	if !hasAudioStream {
		result.AudioVideoOffsetAccounting = "not_applicable"
	} else if !hasAudioFrame || !hasVideoFrame {
		result.AudioVideoOffsetAccounting = "unknown"
		result.AudioVideoOffsetReason = "audio and video first-frame timestamps are not both available"
	} else {
		offset := float64(firstAudio-firstVideo) / float64(time.Millisecond)
		result.AudioVideoOffsetMS = &offset
		result.AudioVideoOffsetAccounting = "measured"
	}
	return result, nil
}
