package verification

import (
	"bytes"
	"image/jpeg"
	"regexp"

	"github.com/google/uuid"
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidFor binds a complete result to its input and evidence. At the service
// boundary require the exact request key and private API paths. Only a buyer
// ZIP uses an empty key and self-contained relative paths.
func (r Report) ValidFor(in Input, key string) bool {
	if r.SiteGrant != nil && !r.SiteGrant.ValidFor(r.SiteGrant.Binding, in, r.StartedAt) {
		return false
	}
	id, err := uuid.Parse(r.ID)
	if err != nil || id == uuid.Nil || id.String() != r.ID || r.Key != key || r.URL != in.URL ||
		r.Profile != in.Profile || r.InputSHA256 != in.Fingerprint() || r.DurationMS < 0 ||
		r.DurationMS > MaxExecution.Milliseconds() || r.StartedAt.IsZero() || r.Requests < 0 ||
		r.ResponseBytes < 0 || r.ProviderCostMicros != 0 || (r.Status != Passed && r.Status != Failed) {
		return false
	}
	views, names := in.Viewports(), in.RequiredChecks()
	if len(r.Evidence) != len(views) || len(r.Checks) != len(views)*len(names) {
		return false
	}
	expected := map[[2]string]bool{}
	dimensions := map[string]Viewport{}
	for _, view := range views {
		dimensions[view.Name] = view
		for _, name := range names {
			expected[[2]string{view.Name, name}] = true
		}
	}
	failed := false
	for _, check := range r.Checks {
		k := [2]string{check.Viewport, check.Name}
		if !expected[k] || (check.Status != Passed && check.Status != Failed) {
			return false
		}
		delete(expected, k)
		failed = failed || check.Status == Failed
	}
	if failed != (r.Status == Failed) {
		return false
	}
	for _, e := range r.Evidence {
		v, ok := dimensions[e.Viewport]
		path := Path + "/" + r.ID + "/evidence/" + v.Name
		if key == "" {
			path = "evidence/" + v.Name + ".jpg"
		}
		if !ok || e.Path != path || e.MediaType != "image/jpeg" || e.Bytes < 1 || e.Bytes > MaxImage ||
			e.Width != v.Width || e.Height != v.Height || !sha256Hex.MatchString(e.SHA256) {
			return false
		}
		delete(dimensions, e.Viewport)
	}
	return true
}

// ValidJPEG bounds dimensions before decoding compressed pixels.
func (e Evidence) ValidJPEG(data []byte) bool {
	if len(data) != e.Bytes || len(data) > MaxImage || e.Width > 1440 || e.Height > 900 || Digest(data) != e.SHA256 {
		return false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != e.Width || cfg.Height != e.Height {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(data))
	return err == nil
}
