// Package bundle validates the self-contained ZIP delivered to a website
// verification buyer. It never extracts paths or opens external resources.
package bundle

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

const MaxBytes = 3 << 20

var ErrInvalid = errors.New("ZIP did not match the verification and its screenshots")

// Read requires an already authorized order and its expected report identity.
// The caller checks the delivery digest and buyer access. A hosted site also
// binds its grant to the buyer's proof digest and the exact original input.
// No part of an invalid delivery may be presented as a result.
func Read(raw []byte, input verification.Input, verificationID, buyerDigest string) (verification.Report, map[string][]byte, error) {
	var empty verification.Report
	if len(raw) > MaxBytes || input.Validate() != nil || !verification.ValidOwner(buyerDigest) {
		return empty, nil, ErrInvalid
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) != 1+len(input.Viewports()) || z.Comment != "" {
		return empty, nil, ErrInvalid
	}
	files := map[string][]byte{}
	for _, file := range z.File {
		if _, exists := files[file.Name]; exists || !file.Mode().IsRegular() || file.Method != zip.Store ||
			file.UncompressedSize64 != file.CompressedSize64 || file.UncompressedSize64 > verification.MaxImage {
			return empty, nil, ErrInvalid
		}
		f, err := file.Open()
		if err != nil {
			return empty, nil, ErrInvalid
		}
		files[file.Name], err = io.ReadAll(io.LimitReader(f, verification.MaxImage+1))
		if f.Close() != nil || err != nil || len(files[file.Name]) > verification.MaxImage {
			return empty, nil, ErrInvalid
		}
	}
	var report verification.Report
	manifest := files["report.json"]
	if json.Unmarshal(manifest, &report) != nil || !report.ValidFor(input, "") || report.Reason != "" ||
		!report.EvidenceExpiresAt.IsZero() || verificationID != "website-report:"+report.ID {
		return empty, nil, ErrInvalid
	}
	// The checkout writer emits this exact representation. Reject duplicate,
	// aliased or unrecognized fields rather than displaying a different result
	// to a buyer reading the same file with another JSON implementation.
	expected, err := json.MarshalIndent(report, "", "  ")
	if err != nil || !bytes.Equal(expected, manifest) {
		return empty, nil, ErrInvalid
	}
	if !input.Fixture() {
		binding, err := verification.SiteBinding(buyerDigest, input)
		if err != nil || report.SiteGrant == nil || report.SiteGrant.Binding != binding {
			return empty, nil, ErrInvalid
		}
	}
	images := make(map[string][]byte, len(report.Evidence))
	for _, image := range report.Evidence {
		data := files[image.Path]
		if !image.ValidJPEG(data) {
			return empty, nil, ErrInvalid
		}
		images[image.Viewport] = data
	}
	return report, images, nil
}
