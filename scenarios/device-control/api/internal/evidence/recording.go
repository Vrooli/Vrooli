package evidence

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/hosttools"
)

type ClaimClass string

const (
	ClaimStatic     ClaimClass = "static"
	ClaimTransition ClaimClass = "transition"
	ClaimAnimation  ClaimClass = "animation"
)

type Disposition string

const (
	DispositionPassed   Disposition = "passed"
	DispositionDegraded Disposition = "degraded"
)

func MinimumUsefulFPSFor(class ClaimClass) float64 {
	switch class {
	case ClaimStatic:
		return 1
	case ClaimAnimation:
		return 15
	case ClaimTransition:
		fallthrough
	default:
		return 5
	}
}

type Assessment struct {
	ClaimClass       ClaimClass  `json:"claim_class"`
	EffectiveFPS     float64     `json:"effective_fps"`
	MinimumUsefulFPS float64     `json:"minimum_useful_fps"`
	Disposition      Disposition `json:"disposition"`
	Reason           string      `json:"reason,omitempty"`
}

// VideoContentAssessment describes whether the decoded body of a recording
// contains visible content. Status-bar and navigation bands are excluded.
type VideoContentAssessment struct {
	SampledFrames int     `json:"sampled_frames"`
	VisibleFrames int     `json:"visible_frames"`
	AverageLuma   float64 `json:"average_luma"`
	MaximumLuma   float64 `json:"maximum_luma"`
	Verified      bool    `json:"verified"`
	Reason        string  `json:"reason,omitempty"`
}

var (
	videoLumaPattern    = regexp.MustCompile(`lavfi\.signalstats\.YAVG=([0-9]+(?:\.[0-9]+)?)`)
	videoMaxLumaPattern = regexp.MustCompile(`lavfi\.signalstats\.YMAX=([0-9]+(?:\.[0-9]+)?)`)
)

// AssessVideoContent rejects a recording whose entire sampled body stays at
// Android's legal-range black level. A valid MP4 container is not useful
// evidence when its device surface is blank.
func AssessVideoContent(stats VideoContentAssessment) VideoContentAssessment {
	if stats.SampledFrames == 0 {
		stats.Verified = false
		stats.Reason = "video contains no decodable frames"
		return stats
	}
	if stats.AverageLuma <= 18 && stats.MaximumLuma <= 32 {
		stats.Verified = false
		stats.Reason = fmt.Sprintf("video body is uniformly near black (average luma %.2f, maximum luma %.2f)", stats.AverageLuma, stats.MaximumLuma)
		return stats
	}
	minimumVisibleFrames := (stats.SampledFrames + 3) / 4
	if stats.VisibleFrames < minimumVisibleFrames {
		stats.Verified = false
		stats.Reason = fmt.Sprintf("visible content appears in %d of %d sampled frames; at least %d are required", stats.VisibleFrames, stats.SampledFrames, minimumVisibleFrames)
		return stats
	}
	stats.Verified = true
	return stats
}

// ValidateVideoContent samples decoded body frames before a video becomes an
// EvidenceRef. The status/navigation bands are excluded because they can be
// visible even when the actual device surface is blank.
func ValidateVideoContent(raw []byte) (VideoContentAssessment, error) {
	if !isMP4(raw) {
		return VideoContentAssessment{}, fmt.Errorf("validate video content: unsupported video format")
	}
	file, err := os.CreateTemp("", "device-control-content-*.mp4")
	if err != nil {
		return VideoContentAssessment{}, fmt.Errorf("create content measurement input: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return VideoContentAssessment{}, fmt.Errorf("protect content measurement input: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return VideoContentAssessment{}, fmt.Errorf("write content measurement input: %w", err)
	}
	if err := file.Close(); err != nil {
		return VideoContentAssessment{}, fmt.Errorf("close content measurement input: %w", err)
	}
	durationOutput, err := exec.Command(hosttools.Binary("ffprobe"), "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return VideoContentAssessment{}, fmt.Errorf("measure video content sampling duration: %w", err)
	}
	durationSeconds, err := strconv.ParseFloat(strings.TrimSpace(string(durationOutput)), 64)
	if err != nil || durationSeconds <= 0 || math.IsNaN(durationSeconds) || math.IsInf(durationSeconds, 0) {
		return VideoContentAssessment{}, fmt.Errorf("measure video content sampling duration: invalid duration %q", strings.TrimSpace(string(durationOutput)))
	}
	// Sample across the full artifact. Reading only the first twelve decoded
	// frames makes transient projection startup black look like a blank clip,
	// even when the rest of a 60-second recording contains the requested scene.
	sampleFPS := 12 / durationSeconds
	filter := fmt.Sprintf("fps=%.9f,crop=iw:ih*0.8:0:ih*0.1,signalstats,metadata=print:file=-", sampleFPS)
	output, err := exec.Command(hosttools.Binary("ffmpeg"), "-v", "error", "-i", path, "-vf", filter, "-frames:v", "12", "-f", "null", "-").CombinedOutput()
	if err != nil {
		return VideoContentAssessment{}, fmt.Errorf("decode video content: %w (%s)", err, strings.TrimSpace(string(output)))
	}
	averages := videoLumaPattern.FindAllStringSubmatch(string(output), -1)
	maximums := videoMaxLumaPattern.FindAllStringSubmatch(string(output), -1)
	stats := VideoContentAssessment{}
	for i := 0; i < len(averages) && i < len(maximums); i++ {
		average, averageErr := strconv.ParseFloat(averages[i][1], 64)
		maximum, maximumErr := strconv.ParseFloat(maximums[i][1], 64)
		if averageErr != nil || maximumErr != nil {
			continue
		}
		stats.SampledFrames++
		stats.AverageLuma += average
		if average > 18 {
			stats.VisibleFrames++
		}
		if maximum > stats.MaximumLuma {
			stats.MaximumLuma = maximum
		}
	}
	if stats.SampledFrames > 0 {
		stats.AverageLuma /= float64(stats.SampledFrames)
	}
	return AssessVideoContent(stats), nil
}

// MeasureVideo derives the delivered frame rate from the encoded artifact.
// Requested recorder settings are intentionally not accepted as evidence.
func MeasureVideo(raw []byte) (frameCount int, duration time.Duration, effectiveFPS float64, err error) {
	file, err := os.CreateTemp("", "device-control-measure-*.mp4")
	if err != nil {
		return 0, 0, 0, fmt.Errorf("create measurement input: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return 0, 0, 0, fmt.Errorf("protect measurement input: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return 0, 0, 0, fmt.Errorf("write measurement input: %w", err)
	}
	if err := file.Close(); err != nil {
		return 0, 0, 0, fmt.Errorf("close measurement input: %w", err)
	}
	out, err := exec.Command(hosttools.Binary("ffprobe"), "-v", "error", "-count_frames", "-select_streams", "v:0", "-show_entries", "stream=nb_read_frames,duration", "-of", "csv=p=0:s=,", path).Output()
	if err != nil {
		return 0, 0, 0, fmt.Errorf("measure video with ffprobe: %w", err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) != 2 {
		return 0, 0, 0, fmt.Errorf("measure video returned malformed output %q", strings.TrimSpace(string(out)))
	}
	durationSeconds, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || durationSeconds <= 0 {
		return 0, 0, 0, fmt.Errorf("measure video returned invalid duration %q", parts[0])
	}
	frameCount, err = strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || frameCount <= 0 {
		return 0, 0, 0, fmt.Errorf("measure video returned invalid frame count %q", parts[1])
	}
	duration = time.Duration(durationSeconds * float64(time.Second))
	return frameCount, duration, float64(frameCount) / durationSeconds, nil
}

// InspectVideoDimensions reads the first encoded video stream's coded frame
// dimensions. It describes the MP4 raster only; it does not establish that the
// image fills that raster or that the source display had the same geometry.
func InspectVideoDimensions(raw []byte) (width, height int, err error) {
	file, err := os.CreateTemp("", "device-control-dimensions-*.mp4")
	if err != nil {
		return 0, 0, fmt.Errorf("create dimensions input: %w", err)
	}
	path := file.Name()
	defer os.Remove(path)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return 0, 0, fmt.Errorf("protect dimensions input: %w", err)
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return 0, 0, fmt.Errorf("write dimensions input: %w", err)
	}
	if err := file.Close(); err != nil {
		return 0, 0, fmt.Errorf("close dimensions input: %w", err)
	}
	output, err := exec.Command(hosttools.Binary("ffprobe"), "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "json", path).Output()
	if err != nil {
		return 0, 0, fmt.Errorf("inspect video dimensions: %w", err)
	}
	var decoded struct {
		Streams []struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(output, &decoded); err != nil {
		return 0, 0, fmt.Errorf("decode video dimensions: %w", err)
	}
	if len(decoded.Streams) == 0 || decoded.Streams[0].Width <= 0 || decoded.Streams[0].Height <= 0 {
		return 0, 0, fmt.Errorf("video has no valid primary stream dimensions")
	}
	return decoded.Streams[0].Width, decoded.Streams[0].Height, nil
}

// InspectAudioTrack checks stream presence only; an audio stream can be silent
// or contain unrelated sound, and is not evidence of successful capture.
func InspectAudioTrack(raw []byte) (bool, error) {
	file, err := os.CreateTemp("", "device-control-audio-check-*.mp4")
	if err != nil {
		return false, err
	}
	path := file.Name()
	defer os.Remove(path)
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return false, err
	}
	if _, err := file.Write(raw); err != nil {
		_ = file.Close()
		return false, err
	}
	if err := file.Close(); err != nil {
		return false, err
	}
	out, err := exec.Command(hosttools.Binary("ffprobe"), "-v", "error", "-select_streams", "a", "-show_entries", "stream=index", "-of", "csv=p=0", path).Output()
	if err != nil {
		return false, fmt.Errorf("inspect audio streams: %w", err)
	}
	return strings.TrimSpace(string(out)) != "", nil
}

func Assess(class ClaimClass, effectiveFPS float64) Assessment {
	if class == "" {
		class = ClaimTransition
	}
	minimum := MinimumUsefulFPSFor(class)
	a := Assessment{ClaimClass: class, EffectiveFPS: effectiveFPS, MinimumUsefulFPS: minimum, Disposition: DispositionPassed}
	if effectiveFPS < minimum || math.IsNaN(effectiveFPS) || math.IsInf(effectiveFPS, 0) {
		a.Disposition = DispositionDegraded
		a.Reason = fmt.Sprintf("effective frame rate %.2f is below the %s claim minimum of %.2f fps", effectiveFPS, class, minimum)
	}
	return a
}

// Video is a transport-neutral capture artifact. Native adapters may provide
// their own encoded bytes; synthesized captures use the deterministic GIF
// encoder below until a platform-native recorder is available.
type Video struct {
	Bytes           []byte     `json:"-"`
	RecordingMethod string     `json:"recording_method"`
	EffectiveFPS    float64    `json:"effective_fps"`
	FrameCount      int        `json:"frame_count"`
	ClaimClass      ClaimClass `json:"claim_class"`
	Assessment      Assessment `json:"assessment"`
}

func EncodeFrames(frames []image.Image, fps float64) (Video, error) {
	return EncodeFramesForClaim(frames, fps, ClaimTransition)
}

func EncodeFramesForClaim(frames []image.Image, fps float64, class ClaimClass) (Video, error) {
	if len(frames) == 0 {
		return Video{}, fmt.Errorf("at least one frame is required")
	}
	if fps <= 0 || math.IsNaN(fps) || math.IsInf(fps, 0) {
		return Video{}, fmt.Errorf("effective frame rate must be positive")
	}
	delay := int(100 / fps)
	if delay < 1 {
		delay = 1
	}
	encoded := &gif.GIF{}
	for _, frame := range frames {
		if frame == nil {
			return Video{}, fmt.Errorf("nil frame")
		}
		encoded.Image = append(encoded.Image, imageToPaletted(frame))
		encoded.Delay = append(encoded.Delay, delay)
	}
	var out bytes.Buffer
	if err := gif.EncodeAll(&out, encoded); err != nil {
		return Video{}, fmt.Errorf("encode synthesized capture: %w", err)
	}
	return Video{Bytes: out.Bytes(), RecordingMethod: "synthesized", EffectiveFPS: fps, FrameCount: len(frames), ClaimClass: class, Assessment: Assess(class, fps)}, nil
}

func imageToPaletted(src image.Image) *image.Paletted {
	b := src.Bounds()
	dst := image.NewPaletted(b, palette)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			dst.Set(x, y, src.At(x, y))
		}
	}
	return dst
}

var palette = func() color.Palette {
	return color.Palette{color.Black, color.White, color.RGBA{R: 220, G: 38, B: 38, A: 255}, color.RGBA{R: 37, G: 99, B: 235, A: 255}}
}()

func NativeMetadataForClaim(effectiveFPS float64, class ClaimClass) (RecorderMetadata, error) {
	if effectiveFPS <= 0 || math.IsNaN(effectiveFPS) || math.IsInf(effectiveFPS, 0) {
		return RecorderMetadata{}, fmt.Errorf("effective frame rate must be positive")
	}
	a := Assess(class, effectiveFPS)
	return RecorderMetadata{Method: "native", EffectiveFPS: effectiveFPS, CreatedAt: time.Now().UTC(), ClaimClass: class, Assessment: a}, nil
}
