package evidence

// ReviewedFrame exists only while checking one explicitly approved frame.
// The replay owner retains the original. Never serialize these bytes.
type ReviewedFrame struct {
	Bytes         []byte `json:"-"`
	ArtifactID    string `json:"-"`
	SHA256        string `json:"-"`
	Width, Height int    `json:"-"`
}
