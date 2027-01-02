package library

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
)

const maxConfigurationBytes = 8 << 20

func validConfiguration(data []byte) bool {
	var c struct {
		Format     string                          `json:"format"`
		Version    int                             `json:"schema_version"`
		Collection struct{ Name, Timezone string } `json:"collection"`
	}
	return len(data) <= maxConfigurationBytes && json.Unmarshal(data, &c) == nil &&
		c.Format == "image-tools-photo-library-configuration" && c.Version == 1 && c.Collection.Name != "" && c.Collection.Timezone != ""
}

func (h *handlers) configurationExport(ctx cliapp.RunContext) error {
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(ctx.Positional("library-id")) + "/configuration/export"
	return h.download(ctx, "collection configuration", endpoint, nil, maxConfigurationBytes, func(f *os.File, n int64) error {
		data, err := io.ReadAll(io.NewSectionReader(f, 0, n))
		if err != nil {
			return err
		}
		if !validConfiguration(data) {
			return fmt.Errorf("invalid version 1 collection configuration")
		}
		return nil
	})
}

func (h *handlers) export(ctx cliapp.RunContext) error {
	ids := splitUniqueAssetIDs(ctx.Flag("asset-ids"))
	if len(ids) == 0 || len(ids) > 200 {
		return fmt.Errorf("--asset-ids must contain 1 to 200 unique photo asset IDs")
	}
	lib := ctx.Positional("library-id")
	endpoint := "/api/v1/library/libraries/" + url.PathEscape(lib) + "/assets/export"
	return h.download(ctx, fmt.Sprintf("%d photos", len(ids)), endpoint, map[string][]string{"asset_ids": ids}, 160<<20, func(f *os.File, n int64) error {
		return verifySelection(f, n, lib, ids)
	})
}

func (h *handlers) download(ctx cliapp.RunContext, what, endpoint string, payload any, limit int64, verify func(*os.File, int64) error) error {
	dest := strings.TrimSpace(ctx.Flag("out"))
	if dest == "" {
		return fmt.Errorf("--out is required")
	}
	method := http.MethodGet
	if payload != nil {
		method = http.MethodPost
	}
	body, err := h.openResponse(method, endpoint, payload)
	if err != nil {
		return err
	}
	defer body.Close()
	n, err := saveDownload(dest, body, limit, verify)
	if err != nil {
		return fmt.Errorf("export %s: %w", what, err)
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Exported %s to %s (%d bytes)", what, dest, n)}})
}

func saveDownload(dest string, body io.Reader, limit int64, verify func(*os.File, int64) error) (n int64, err error) {
	f, err := os.OpenFile(dest, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, fmt.Errorf("create %q (existing files are not overwritten): %w", dest, err)
	}
	defer func() {
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = os.Remove(dest)
		}
	}()
	n, err = io.Copy(f, io.LimitReader(body, limit+1))
	if err != nil {
		return n, err
	}
	if n > limit {
		return n, fmt.Errorf("download exceeds %d MiB", limit>>20)
	}
	if err = verify(f, n); err != nil {
		return n, err
	}
	return n, f.Sync()
}

type selectionEntry struct {
	ID      string `json:"id"`
	Photo   string `json:"archive_path"`
	Sidecar string `json:"sidecar_path"`
	Size    int64  `json:"size_bytes"`
	SHA256  string `json:"sha256"`
}

// Match the collection, requested order and sidecars before trusting an HTTP
// success. Limit expanded bytes independently of the ZIP's on-disk length.
func verifySelection(f *os.File, n int64, lib string, ids []string) error {
	z, err := zip.NewReader(f, n)
	if err != nil {
		return err
	}
	if len(z.File) != 2*len(ids)+1 {
		return fmt.Errorf("wrong number of files for the selection")
	}
	data, err := readSelectionMetadata(z, "manifest.json", 8<<20)
	if err != nil {
		return err
	}
	var m struct {
		Version int               `json:"format_version"`
		Library string            `json:"library_id"`
		Count   int               `json:"asset_count"`
		Assets  []json.RawMessage `json:"assets"`
	}
	if json.Unmarshal(data, &m) != nil || m.Version != 1 || m.Library != lib || m.Count != len(ids) || len(m.Assets) != len(ids) {
		return fmt.Errorf("manifest does not match the requested collection and selection")
	}
	return verifyEntries(z, m.Assets, ids)
}

func verifyEntries(z *zip.Reader, assets []json.RawMessage, ids []string) error {
	var remaining int64 = 128 << 20
	for i, raw := range assets {
		var a selectionEntry
		if json.Unmarshal(raw, &a) != nil || a.ID != ids[i] || a.Size < 1 || a.Size > remaining {
			return fmt.Errorf("invalid manifest entry for photo %q", ids[i])
		}
		remaining -= a.Size
		if err := a.verify(z, raw); err != nil {
			return fmt.Errorf("photo %q: %w", a.ID, err)
		}
	}
	return nil
}

func (a selectionEntry) verify(z *zip.Reader, raw []byte) error {
	if !fs.ValidPath(a.Photo) || strings.ContainsAny(a.Photo, "\\:\x00") || path.Dir(a.Photo) != "photos/"+a.ID || a.Sidecar != "metadata/"+a.ID+".json" {
		return fmt.Errorf("invalid selection paths")
	}
	side, err := readSelectionMetadata(z, a.Sidecar, int64(len(raw)+1))
	if err != nil {
		return err
	}
	var left, right bytes.Buffer
	if json.Compact(&left, side) != nil || json.Compact(&right, raw) != nil || !bytes.Equal(left.Bytes(), right.Bytes()) {
		return fmt.Errorf("metadata differs from manifest")
	}
	return a.verifyOriginal(z)
}

func (a selectionEntry) verifyOriginal(z *zip.Reader) error {
	source, err := z.Open(a.Photo)
	if err != nil {
		return err
	}
	defer source.Close()
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(source, a.Size+1))
	if err != nil {
		return err
	}
	if n != a.Size || hex.EncodeToString(digest.Sum(nil)) != a.SHA256 {
		return fmt.Errorf("original size or checksum does not match")
	}
	return nil
}

func readSelectionMetadata(z *zip.Reader, name string, limit int64) ([]byte, error) {
	f, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("selection metadata exceeds its size limit")
	}
	return data, err
}
