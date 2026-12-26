package qual

const (
	localSampleRate = 16000
	localFrameMs    = 20
	localFrameBytes = 640
	localFramesChar = 3
	localBaseFreq   = 420.0
	localFreqStep   = 26.0
	localCharMin    = 32
	localCharMax    = 122
)

func toneFrequency(ch byte) float64 {
	return localBaseFreq + float64(int(ch)-localCharMin)*localFreqStep
}
