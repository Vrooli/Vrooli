package sessions

import (
	"context"
	"encoding/hex"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
)

// AppDataExport reads one resumable bounded chunk of a regular file below an
// application's declared storage roots under an active observation lease and
// retained application revision. It shares the read admission and authority
// checks used by AppData/AppDataRead, supports offsets above the inline read
// and snapshot bounds, and validates offset/progress/size/EOF/hash shape.
func (c *DesktopController) AppDataExport(ctx context.Context, lease DesktopLease, applicationID, revision, relativePath string, offset uint64, maxBytes int) (DesktopAppDataExportChunk, error) {
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return DesktopAppDataExportChunk{}, ErrDesktopAdmission
	}
	if applicationID == "" || len(applicationID) > 128 || revision == "" || len(revision) > 128 {
		return DesktopAppDataExportChunk{}, ErrDesktopAdmission
	}
	normalized, err := appdata.ValidateRelative(strings.TrimSpace(relativePath))
	if err != nil || normalized == "" {
		return DesktopAppDataExportChunk{}, ErrDesktopAdmission
	}
	normalizedMax, err := appdata.NormalizeExportBounds(maxBytes)
	if err != nil {
		return DesktopAppDataExportChunk{}, ErrDesktopAdmission
	}
	exporter, ok := c.native.(DesktopAppDataExporter)
	if !ok {
		return DesktopAppDataExportChunk{}, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	var chunk DesktopAppDataExportChunk
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var exportErr error
		chunk, exportErr = exporter.AppDataExport(ctx, applicationID, revision, normalized, offset, normalizedMax, lease.Ref.SessionID)
		if exportErr != nil {
			return exportErr
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if chunk.Path == "" || len(chunk.Path) > 4096 || strings.ContainsRune(chunk.Path, 0) || !filepath.IsAbs(chunk.Path) || filepath.Clean(chunk.Path) != chunk.Path {
			return ErrDesktopAdmission
		}
		if chunk.Offset != offset || len(chunk.Data) > normalizedMax || chunk.NextOffset < chunk.Offset || chunk.NextOffset-chunk.Offset != uint64(len(chunk.Data)) || chunk.NextOffset > chunk.SizeBytes || chunk.EOF != (chunk.NextOffset >= chunk.SizeBytes) {
			return ErrDesktopAdmission
		}
		if len(chunk.SHA256) != 64 {
			return ErrDesktopAdmission
		}
		if digest, err := hex.DecodeString(chunk.SHA256); err != nil || len(digest) != 32 {
			return ErrDesktopAdmission
		}
		return nil
	})
	if err != nil {
		return DesktopAppDataExportChunk{}, err
	}
	return chunk, nil
}
