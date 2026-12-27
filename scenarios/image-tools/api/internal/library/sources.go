package library

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"

	"image-tools/internal/access"
	"image-tools/internal/storage"
)

type mediaSource struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	root  string
}

func localSourcesAllowed(ctx context.Context) bool {
	return !access.Shared(ctx) && !database.IsTestMode(ctx)
}

// An administrator declares allowed local roots. The UI only knows their
// opaque identities. Neither a shared login nor a routed test can use them.
func sources(ctx context.Context) ([]mediaSource, error) {
	list := []mediaSource{}
	if !localSourcesAllowed(ctx) {
		return list, nil
	}
	var roots map[string]string
	if raw := os.Getenv("IMAGE_TOOLS_LIBRARY_SOURCES"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &roots); err != nil {
			return nil, errors.New("invalid library source configuration")
		}
	}
	for label, root := range roots {
		root = filepath.Clean(root)
		if label == "" || len(label) > maxFolderLabel || !filepath.IsAbs(root) || filepath.Dir(root) == root {
			return nil, errors.New("invalid library source label or folder")
		}
		key := digestOf([]byte(label + "\x00" + root))
		list = append(list, mediaSource{ID: key, Label: label, root: root})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Label < list[j].Label })
	return list, nil
}
func getSource(ctx context.Context, id string) (mediaSource, error) {
	roots, err := sources(ctx)
	if err != nil {
		return mediaSource{}, err
	}
	for _, s := range roots {
		if s.ID == id {
			return s, nil
		}
	}
	return mediaSource{}, ErrInvalid
}

type libraryJob struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Imported int    `json:"imported"`
	Failed   int    `json:"failed"`
	Skipped  int    `json:"skipped"`
	Excluded int    `json:"excluded"`
	Pending  int    `json:"pending"`
}

// RunSources checkpoints enumeration independently of decoding. On restart,
// uncommitted enumeration is repeated and a running job seeks its next item.
func (h *HTTPHandler) RunSources(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := h.runSource(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Warn("photo import paused", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

var errSourceCheckpoint = errors.New("store folder import progress")

type sourceJob struct {
	id, library, source, kind, folder, status, timezone string
	keep                                                bool
	chosen                                              selection
}

func (h *HTTPHandler) runSource(ctx context.Context) (bool, error) {
	if !localSourcesAllowed(ctx) {
		return false, nil
	}
	var job sourceJob
	var snapshot string
	err := h.repository.read.QueryRowContext(ctx, `SELECT j.id,j.library_id,j.source,j.kind,j.source_folder_id,j.status,j.keep_copy,j.settings_snapshot_json,l.timezone
FROM photo_ingest j JOIN photo_library l ON j.library_id=l.id
WHERE j.source<>'' AND j.status IN ('queued','running') AND l.owner_key=? ORDER BY j.created_at,j.id LIMIT 1`, localOwnerKey).
		Scan(&job.id, &job.library, &job.source, &job.kind, &job.folder, &job.status, &job.keep, &snapshot, &job.timezone)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	root, err := job.open(ctx, snapshot)
	if err != nil {
		return true, h.finishSource(ctx, job.id, "failed")
	}
	defer root.Close()
	if job.status == "queued" {
		if err = h.discoverSource(ctx, root, job.id, job.kind); err != nil {
			if ctx.Err() != nil || errors.Is(err, errSourceCheckpoint) {
				return false, err
			}
			return true, h.finishSource(ctx, job.id, "failed")
		}
		if err = h.finishSource(ctx, job.id, "running"); err != nil {
			return true, err
		}
	}
	return true, h.processSource(ctx, root, job)
}

func (j *sourceJob) open(ctx context.Context, snapshot string) (*os.Root, error) {
	src, err := getSource(ctx, j.source)
	if err != nil {
		return nil, err
	}
	settings, err := decodeFolderSettings(snapshot)
	if err != nil {
		return nil, err
	}
	j.chosen, err = selectFiles(settings)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(src.root)
}

func (h *HTTPHandler) processSource(ctx context.Context, root *os.Root, job sourceJob) error {
	for ctx.Err() == nil {
		var item sourceFile
		err := h.repository.read.QueryRowContext(ctx, `SELECT relative_path,source_modified_at,size_bytes FROM photo_ingest_item
WHERE run_id=? AND state='pending' ORDER BY source_modified_at DESC LIMIT 1`, job.id).Scan(&item.Path, &item.Modified, &item.Size)
		if errors.Is(err, sql.ErrNoRows) {
			return h.finishSource(ctx, job.id, "completed")
		}
		if err != nil {
			return err
		}
		stored, err := h.importSelected(ctx, root, job, item)
		if stored {
			continue
		} // Progress committed with the photo.
		if errors.Is(err, errSourceCheckpoint) || errors.Is(err, ErrLeaseConflict) {
			return err
		}
		state := "skipped"
		if err != nil {
			state = "failed"
		}
		if err = requireChange(h.repository.db.ExecContext(ctx, `UPDATE photo_ingest_item SET state=?,updated_at=?
WHERE run_id=? AND relative_path=? AND state='pending'`, state, folderTimestamp(time.Now()), job.id, item.Path)); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Reject files replaced during the scan. Earlier manifests recorded the
// modification timestamp alone, so zero size means the size is unknown.
func (i sourceFile) matches(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && folderTimestamp(info.ModTime()) == i.Modified && (i.Size == 0 || info.Size() == i.Size)
}

func (h *HTTPHandler) inspectSource(ctx context.Context, root *os.Root, item sourceFile) (storage.Inspected, error) {
	var empty storage.Inspected
	name := filepath.FromSlash(item.Path)
	before, err := root.Lstat(name)
	if err != nil || !item.matches(before) {
		return empty, ErrInvalid
	}
	file, err := root.Open(name)
	if err != nil {
		return empty, err
	}
	defer file.Close()
	media, err := h.inspectMedia(ctx, file)
	if err != nil {
		return empty, err
	}
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || !item.matches(after) || media.Format == "" {
		return empty, ErrInvalid
	}
	return media, nil
}

func (h *HTTPHandler) importSelected(ctx context.Context, root *os.Root, job sourceJob, item sourceFile) (bool, error) {
	name, selected := job.chosen.catalogPath(item.Path)
	if !selected {
		return false, nil
	}
	media, err := h.inspectSource(ctx, root, item)
	settings := job.chosen.settings
	if err != nil || !settings.acceptsFormat(media.Format) {
		return false, err
	}
	in := AssetInput{LibraryID: job.library, SourceFolderID: job.folder, RelativePath: name, SourceModifiedAt: parseTime(item.Modified),
		source: &sourceCheckpoint{job.id, item.Path, settings}}
	var capture, linked string
	if job.kind == "takeout" {
		in.Album, capture = takeoutMetadata(root, item.Path)
	}
	if !job.keep {
		linked = "linked/" + job.source + "/" + digestOf(media.Bytes)
	}
	_, _, err = h.storeMedia(ctx, localOwnerKey, in, media, job.timezone, settings.MetadataPolicy, capture, linked)
	return err == nil, err
}

// Commit the checkpoint, original, location, search document and observations
// together. A worker killed before commit can retry the entire item.
type sourceCheckpoint struct {
	runID, path string
	settings    FolderSettings
}

func (s *sourceCheckpoint) save(ctx context.Context, tx *sql.Tx, asset Asset, duplicate bool, now string) error {
	state := "imported"
	if duplicate {
		state = "skipped"
	}
	n, err := changedRows(tx.ExecContext(ctx, `UPDATE photo_ingest_item SET state=?,asset_id=?,sha256=?,size_bytes=?,updated_at=?
	WHERE run_id=? AND relative_path=? AND library_id=? AND state='pending'
	AND EXISTS (SELECT 1 FROM photo_ingest WHERE id=? AND source<>'' AND status='running')`,
		state, asset.ID, asset.SHA256, asset.SizeBytes, now, s.runID, s.path, asset.LibraryID, s.runID))
	if err != nil {
		return fmt.Errorf("%w: %w", errSourceCheckpoint, err)
	}
	if n != 1 {
		return ErrLeaseConflict
	}
	return nil
}

func (h *HTTPHandler) finishSource(ctx context.Context, id, state string) error {
	return requireChange(h.repository.db.ExecContext(ctx, `UPDATE photo_ingest SET status=?,updated_at=? WHERE source<>'' AND id=? AND status IN ('queued','running')`, state, folderTimestamp(time.Now()), id))
}

type sourceFile struct {
	Path     string
	Modified string
	Size     int64
}

func sourceCandidate(name string, d fs.DirEntry) bool {
	return d.Type().IsRegular() && fs.ValidPath(name) && supportedFileName(name)
}

func skipSourceDir(kind, name string, d fs.DirEntry) bool {
	return d.IsDir() && name != "." && (strings.HasPrefix(d.Name(), ".") || kind == "immich" &&
		slices.Contains([]string{"thumbs", "encoded-video", "profile", "backups"}, d.Name()))
}

// A queued job may have stopped partway through discovery. Only running
// jobs have a complete manifest whose pending rows should be resumed.
func (h *HTTPHandler) discoverSource(ctx context.Context, root *os.Root, id, kind string) error {
	_, err := h.repository.db.ExecContext(ctx, `DELETE FROM photo_ingest_item WHERE run_id=? AND state='pending'
AND EXISTS(SELECT 1 FROM photo_ingest WHERE id=? AND source<>'' AND status='queued')`, id, id)
	if err != nil {
		return fmt.Errorf("%w: %w", errSourceCheckpoint, err)
	}
	batch := make([]sourceFile, 0, 256)
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if skipSourceDir(kind, name, d) {
			return fs.SkipDir
		}
		if !sourceCandidate(name, d) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		batch = append(batch, sourceFile{name, folderTimestamp(info.ModTime()), info.Size()})
		if len(batch) == cap(batch) {
			err = h.repository.recordSourceFiles(ctx, id, batch)
			batch = batch[:0]
		}
		return err
	})
	if err != nil {
		return err
	}
	return h.repository.recordSourceFiles(ctx, id, batch)
}

func (r *SQLRepository) recordSourceFiles(ctx context.Context, id string, batch []sourceFile) error {
	if len(batch) == 0 {
		return nil
	}
	data, err := json.Marshal(batch)
	if err != nil {
		return err
	}
	n, err := changedRows(r.db.ExecContext(ctx, `INSERT INTO photo_ingest_item(run_id,library_id,relative_path,source_modified_at,size_bytes)
SELECT j.id,j.library_id,f.value->>'Path',f.value->>'Modified',f.value->>'Size'
FROM photo_ingest j,json_each(?) f WHERE j.id=? AND j.source<>'' AND j.status='queued'`, string(data), id))
	if err != nil {
		return fmt.Errorf("%w: %w", errSourceCheckpoint, err)
	}
	if n != len(batch) {
		return errSourceCheckpoint
	}
	return nil
}

func takeoutMetadata(root *os.Root, name string) (string, string) {
	read := func(file string, out any) bool {
		f, err := root.Open(filepath.FromSlash(file))
		if err != nil {
			return false
		}
		defer f.Close()
		return json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(out) == nil
	}
	var album struct {
		Title string `json:"title"`
	}
	dir := path.Dir(name)
	if !read(path.Join(dir, "metadata.json"), &album) && dir != "." && !strings.HasPrefix(path.Base(dir), "Photos from ") {
		album.Title = path.Base(dir)
	}
	var item struct {
		Date struct {
			Stamp string `json:"timestamp"`
		} `json:"photoTakenTime"`
	}
	if read(name+".supplemental-metadata.json", &item) || read(name+".json", &item) {
		if n, err := strconv.ParseInt(item.Date.Stamp, 10, 64); err == nil && n > 0 && n < 253402300800 {
			return album.Title, time.Unix(n, 0).UTC().Format(timestampFormat)
		}
	}
	return album.Title, ""
}

type linkedReader struct{ *bytes.Reader }

func (linkedReader) Close() error { return nil }

// A linked original must still match the digest inspected on import. A
// replacement file is never served as the old photo, even after a rescan.
func (h *HTTPHandler) OpenLinked(ctx context.Context, key string) (io.ReadCloser, string, error) {
	var original, sha, mime string
	err := h.repository.read.QueryRowContext(ctx, `SELECT a.original_path,a.sha256,a.media_type FROM photo_asset a JOIN photo_library l ON a.library_id=l.id WHERE a.blob_ref=? AND a.blob_ref GLOB 'linked/*' AND l.owner_key=? LIMIT 1`, key, access.Owner(ctx)).Scan(&original, &sha, &mime)
	if err != nil {
		return nil, "", ErrNotFound
	}
	parts := strings.Split(key, "/")
	if len(parts) != 3 || parts[2] != sha {
		return nil, "", ErrInvalid
	}
	source, err := getSource(ctx, parts[1])
	if err != nil {
		return nil, "", ErrNotFound
	}
	root, err := os.OpenRoot(source.root)
	if err != nil {
		return nil, "", ErrNotFound
	}
	defer root.Close()
	file, err := root.Open(filepath.FromSlash(original))
	if err != nil {
		return nil, "", ErrNotFound
	}
	defer file.Close()
	media, err := h.guard.Inspect(file)
	if err != nil || digestOf(media.Bytes) != sha {
		return nil, "", fmt.Errorf("linked file changed or unavailable")
	}
	return linkedReader{bytes.NewReader(media.Bytes)}, mime, nil
}

func (r *SQLRepository) issuePairToken(ctx context.Context, lib string) (string, time.Time, error) {
	token := rand.Text()
	expires := time.Now().UTC().Add(10 * time.Minute)
	_, err := r.db.ExecContext(ctx, "DELETE FROM photo_pair WHERE expires_at<=?", time.Now().Unix())
	if err == nil {
		_, err = r.db.ExecContext(ctx, "INSERT INTO photo_pair(digest,library_id,expires_at) VALUES(?,?,?)", digestOf([]byte(token)), lib, expires.Unix())
	}

	return token, expires, err
}

// Consuming the grant in one conditional statement prevents concurrent
// phone requests from replaying the same one-use upload.
func (r *SQLRepository) consumePairToken(ctx context.Context, lib, token string) error {
	n, err := changedRows(r.db.ExecContext(ctx, "DELETE FROM photo_pair WHERE digest=? AND library_id=? AND expires_at>?", digestOf([]byte(token)), lib, time.Now().Unix()))
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrPermissionDenied
	}

	return nil
}

func (r *SQLRepository) sourceStatus(ctx context.Context, lib, id string) (libraryJob, error) {
	var job libraryJob
	err := r.read.QueryRowContext(ctx, `SELECT j.id,CASE WHEN j.status='completed' THEN 'complete' ELSE j.status END,
COUNT(*) FILTER(WHERE state='imported'),COUNT(*) FILTER(WHERE state='failed'),
COUNT(*) FILTER(WHERE state='skipped'), COUNT(*) FILTER(WHERE state='skipped' AND asset_id=''),COUNT(*) FILTER(WHERE state='pending')
FROM photo_ingest j LEFT JOIN photo_ingest_item i ON i.run_id=j.id WHERE j.source<>'' AND j.library_id=? AND j.id=? GROUP BY j.id`, lib, id).Scan(&job.ID, &job.Status, &job.Imported, &job.Failed, &job.Skipped, &job.Excluded, &job.Pending)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}

	return job, err
}
