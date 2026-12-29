package deliveryramp

import "time"

// WalkContacts are private review material. A host alone says nothing about
// what data was sent or why. These observations never become listing facts.
type WalkContacts struct {
	Shop                   string    `json:"shop"`
	Platform               string    `json:"platform"`
	Version                string    `json:"version"`
	Digest                 string    `json:"digest"`
	Checked                time.Time `json:"checked"`
	DestinationsIncomplete bool      `json:"destinations_incomplete,omitempty"`
	AppHosts               []string  `json:"app_hosts"`
	OtherHosts             []string  `json:"other_hosts"`
}

// WalkPicture is an original app frame, never an editable listing image.
type WalkPicture struct {
	CaptureID string `json:"capture_id"`
	PNG       string `json:"png"`
}
