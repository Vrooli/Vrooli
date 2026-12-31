package intake

import (
	"archive/zip"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"brand-manager/internal/workspace"
)

func Register(mux *http.ServeMux) {
	for route, h := range map[string]http.HandlerFunc{
		"POST /api/v1/intake/site":       website,
		"POST /api/v1/intake/name":       checkName,
		"GET /api/v1/intake/storage":     library,
		"GET /api/v1/intake/library.zip": download,
		"GET /api/v1/intake/backups":     backups,
		"POST /api/v1/intake/backups":    backups,
		"POST /api/v1/intake/storage":    changes,
		"DELETE /api/v1/intake/storage":  changes,
	} {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if r.Header.Get("X-Vrooli-Test-Mode") == "1" {
				failure(w, 403, "Workspace unavailable in routed test mode")
				return
			}
			h(w, r)
		})
	}
}

func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func failure(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(out); err != nil {
		failure(w, 400, "Invalid input")
		return false
	}
	return true
}

type storageInfo struct {
	Path    string           `json:"path"`
	Bytes   int64            `json:"bytes"`
	Folders map[string]int64 `json:"folders"`
}

// Keep portable documents and assets separate from the consistent database
// snapshot. Never copy live SQLite files or temporary writes.
func collect(root fs.FS, info *storageInfo, z *zip.Writer) error {
	return fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		folder, _, _ := strings.Cut(path, "/")
		if strings.HasPrefix(d.Name(), ".") || !libraryPath(path) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return archiveDirectory(root, path, z)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		meta, err := d.Info()
		if err != nil {
			return err
		}
		info.Bytes += meta.Size()
		info.Folders[folder] += meta.Size()
		if z == nil {
			return nil
		}
		return archiveFile(root, path, meta, z)
	})
}

func library(w http.ResponseWriter, r *http.Request) {
	path, err := workspace.Root()
	if err != nil {
		failure(w, 500, "Storage unavailable")
		return
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		failure(w, 500, "Cannot open library")
		return
	}
	defer root.Close()
	info := storageInfo{Path: path, Folders: map[string]int64{}}
	if err = collect(root.FS(), &info, nil); err != nil {
		failure(w, 500, "Cannot read library")
		return
	}
	send(w, info)
}

func download(w http.ResponseWriter, r *http.Request) {
	m, err := current()
	if err != nil {
		failure(w, 500, "Library unavailable")
		return
	}
	if err = os.MkdirAll(m.control(), 0700); err != nil {
		failure(w, 500, "Cannot prepare download")
		return
	}
	file, err := m.build(m.control())
	if err != nil {
		failure(w, 500, err.Error())
		return
	}
	defer os.Remove(file)
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="brand-library.zip"`)
	http.ServeFile(w, r, file)
}

func archiveFile(root fs.FS, path string, meta fs.FileInfo, z *zip.Writer) error {
	f, err := root.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hdr, err := zip.FileInfoHeader(meta)
	if err != nil {
		return err
	}
	hdr.Name = path
	hdr.Method = zip.Deflate
	entry, err := z.CreateHeader(hdr)
	if err != nil {
		return err
	}
	_, err = io.Copy(entry, f)
	return err
}

func libraryPath(path string) bool {
	section, _, _ := strings.Cut(path, "/")
	switch section {
	case "brands", "assets", "studies":
		return true
	}
	return path == "settings.json" || path == "studies.json"
}

func archiveDirectory(root fs.FS, path string, z *zip.Writer) error {
	if z != nil {
		entries, err := fs.ReadDir(root, path)
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			_, err = z.Create(path + "/")
			return err
		}
	}
	return nil
}
