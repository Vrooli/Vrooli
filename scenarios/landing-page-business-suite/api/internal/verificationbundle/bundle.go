// Package verificationbundle produces the buyer-facing report archive used
// by checkout and by the downloadable example. It needs no order authority.
package verificationbundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

var ErrIncomplete = errors.New("website verification did not produce a complete report")

// ReportJSON is the exact buyer-visible manifest. A public example also
// requires a synthetic target with no private site authorization.
func ReportJSON(report verification.Report) ([]byte, error) {
	report.Key, report.Reason, report.EvidenceExpiresAt = "", "", time.Time{}
	return json.MarshalIndent(report, "", "  ")
}

// Build checks every evidence digest before returning any bytes. A worker
// supplies a nonempty key. Public samples must already use relative paths.
func Build(input verification.Input, key string, report verification.Report, load func(string) ([]byte, error)) ([]byte, error) {
	if !report.ValidFor(input, key) {
		return nil, ErrIncomplete
	}
	var buf bytes.Buffer
	archive := zip.NewWriter(&buf)
	add := func(name string, contents []byte) error {
		file, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = file.Write(contents)
		return err
	}
	report.Evidence = slices.Clone(report.Evidence)
	for i, image := range report.Evidence {
		data, err := load(image.Path)
		if err != nil {
			return nil, err
		}
		if !image.ValidJPEG(data) {
			return nil, ErrIncomplete
		}
		name := "evidence/" + image.Viewport + ".jpg"
		if err := add(name, data); err != nil {
			return nil, err
		}
		report.Evidence[i].Path = name
	}
	manifest, err := ReportJSON(report)
	if err != nil {
		return nil, err
	}
	if err := add("report.json", manifest); err != nil {
		return nil, err
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
