package library

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
	"image-tools/internal/safety"
)

type restoreCount struct {
	Library  string `json:"library_id"`
	Assets   int    `json:"assets"`
	Albums   int    `json:"albums"`
	Subjects int    `json:"subjects"`
	Steps    int    `json:"steps"`
}
type archiveMedia struct {
	file           *zip.File
	sha, key, mime string
	mark           safety.ImportMark
}
type restoreState struct {
	restoreCount
	owner                             string
	catalog                           *zip.File
	media                             map[string]*archiveMedia
	folders, heads, parents, previous map[string]string
	assets                            map[string]bool
}

func (h *HTTPHandler) restoreBackup(ctx context.Context, owner, library string, src io.Reader) (restoreCount, error) {
	var empty restoreCount
	if err := h.repository.requireOwnedLibrary(ctx, owner, library); err != nil {
		return empty, err
	}
	// Avoid spooling a large upload to an occupied destination. The write
	// transaction checks again before publishing in case an import raced us.
	if err := requireEmpty(ctx, h.repository.db, library); err != nil {
		return empty, err
	}
	tmp, err := corestorage.CreateScratchFile("image-tools-restore-")
	if err != nil {
		return empty, err
	}
	defer tmp.Close()
	n, err := io.Copy(tmp, src)
	if err != nil {
		return empty, err
	}
	z, err := zip.NewReader(tmp, n)
	if err != nil {
		return empty, ErrInvalid
	}
	s := restoreState{restoreCount: restoreCount{Library: library}, owner: owner, media: map[string]*archiveMedia{},
		folders: map[string]string{}, heads: map[string]string{}, parents: map[string]string{}, previous: map[string]string{}, assets: map[string]bool{}}
	if err = s.index(ctx, z); err != nil {
		return empty, err
	}
	h.files.Lock()
	defer h.files.Unlock()
	return s.publish(ctx, h)
}

// Verify names and resolve every referenced key before touching the library.
// Parsing the spool twice bounds memory even for multi-gigabyte catalogs.
func (s *restoreState) index(ctx context.Context, z *zip.Reader) error {
	for _, f := range z.File {
		if f.Name == archiveCatalog && s.catalog == nil {
			s.catalog = f
			continue
		}
		seg := strings.Split(f.Name, "/")
		if !validMember(f, seg) || s.media[seg[1]] != nil {
			return ErrInvalid
		}
		s.media[seg[1]] = &archiveMedia{file: f, sha: seg[2]}
	}
	if s.catalog == nil || s.catalog.UncompressedSize64 > 4<<30 {
		return ErrInvalid
	}
	return s.each(ctx, func(row archiveRow) error {
		if !row.matchesSchema() {
			return ErrInvalid
		}
		return row.references("", func(ref string) (string, error) { return ref, s.indexReference(row, ref) })
	})
}

func (s *restoreState) indexReference(row archiveRow, ref string) error {
	m := s.media[digestOf([]byte(ref))]
	if m == nil {
		return ErrInvalid
	}
	if row.Table == "photo_asset" {
		if m.sha != row.text("sha256") {
			return ErrInvalid
		}
		m.key = originalKey(m.sha)
	} else if m.key == "" {
		m.key = "library/steps/" + m.sha
	}
	return nil
}

func validMember(f *zip.File, seg []string) bool {
	return len(seg) == 3 && seg[0] == "media" && validFileDigest(seg[1]) && validFileDigest(seg[2]) &&
		f.UncompressedSize64 <= maxPhotoAssetBytes && f.Method == zip.Store
}

func (s *restoreState) each(ctx context.Context, visit func(archiveRow) error) error {
	f, err := s.catalog.Open()
	if err != nil {
		return ErrInvalid
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(make([]byte, 64<<10), 16<<20)
	for lines.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row archiveRow
		dec := json.NewDecoder(bytes.NewReader(lines.Bytes()))
		dec.UseNumber()
		dec.DisallowUnknownFields()
		if dec.Decode(&row) != nil || dec.Decode(new(any)) != io.EOF {
			return ErrInvalid
		}
		if err = visit(row); err != nil {
			return err
		}
	}
	if lines.Err() != nil {
		return ErrInvalid
	}
	return nil
}

func (m *archiveMedia) inspect(ctx context.Context, h *HTTPHandler) error {
	if m.key == "" {
		return ErrInvalid
	}
	f, err := m.file.Open()
	if err != nil {
		return ErrInvalid
	}
	defer f.Close()
	media, err := h.inspectMedia(ctx, f)
	if err != nil || digestOf(media.Bytes) != m.sha {
		return ErrInvalid
	}
	m.mime = photoMediaType(media.Format)
	if m.mime == "" {
		return ErrInvalid
	}
	m.mark = safety.ReadImportMark(media.Bytes)
	return nil
}

func (s *restoreState) pending(ctx context.Context, h *HTTPHandler) (map[string]*archiveMedia, error) {
	newFiles := map[string]*archiveMedia{}
	for _, m := range s.media {
		if err := m.inspect(ctx, h); err != nil {
			return nil, err
		}
		exists, err := h.verifiedFile(ctx, m.key, m.sha)
		if err != nil {
			return nil, err
		}
		if !exists {
			newFiles[m.key] = m
		}
	}
	return newFiles, nil
}

func requireEmpty(ctx context.Context, db SQLReader, lib string) error {
	var existing bool
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM photo_asset WHERE library_id=?)", lib).Scan(&existing); err != nil {
		return err
	}
	if existing {
		return ErrAlreadyExists
	}
	return nil
}

// Persist the rollback list before the first file write. A crash leaves the
// same intent as emptying Trash. A commit removes it along with publishing
// the catalog. Reuse the reference checks in startup erasure on any failure.
func (s *restoreState) publish(ctx context.Context, h *HTTPHandler) (restoreCount, error) {
	var empty restoreCount
	files, err := s.pending(ctx, h)
	if err != nil {
		return empty, err
	}
	err = s.queueErasure(ctx, h.repository, files)
	if err != nil {
		return empty, err
	}
	err = h.repository.writeLibrary(ctx, s.owner, s.Library, func(tx *sql.Tx) error {
		if err := s.applyCatalog(ctx, tx); err != nil {
			return err
		}
		for _, m := range files {
			if err := m.write(ctx, h); err != nil {
				return err
			}
			if err := releaseErasure(ctx, tx, s.owner, m.key); err != nil {
				return err
			}
		}
		return recordLibraryAudit(ctx, tx, s.Library, "backup_restored", "", "", s.Assets, "")
	})
	if err != nil {
		return empty, errors.Join(err, h.finishErasure(context.WithoutCancel(ctx), s.owner))
	}
	return s.restoreCount, nil
}

func (m *archiveMedia) write(ctx context.Context, h *HTTPHandler) error {
	src, err := m.file.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	return h.blobs.Put(ctx, m.key, src, m.mime)
}

func (s *restoreState) queueErasure(ctx context.Context, r *SQLRepository, files map[string]*archiveMedia) error {
	return r.writeLibrary(ctx, s.owner, s.Library, func(tx *sql.Tx) error {
		for _, m := range files {
			if err := queueErasure(ctx, tx, s.owner, m.sha, m.key); err != nil {
				return err
			}
		}
		return nil
	})
}
