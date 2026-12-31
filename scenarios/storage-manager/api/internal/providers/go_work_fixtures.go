package providers

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"storage-manager/internal/cleanup"
)

// The two scale tests share fixtureJPEGs(). Frame 29613 is reproducible from
// the generated colors and its JPEG ordinal, even if the import stopped early.
// An interrupted model qualification uses the same test name but not these
// paths. Never grant it the shorter retention period.
const syntheticFrame = "000253b3a51fab5c3271e272357ce936335cc278d192109df5ad4308de3a7af8"

var (
	imageCatalogTest = regexp.MustCompile(`^Test(ImageToolsBrowser|LibraryFolderRecovery)[0-9]+$`)
	browserNamespace = regexp.MustCompile(`^image-tools_browser[0-9]+$`)
	libraryDir       = regexp.MustCompile(`^blobs(/library(/[a-f0-9]{2})?)?$`)
	tinyDir          = regexp.MustCompile(`^blobs(/out(/photo-thumbnails(/v2(/tiny)?)?)?)?$`)
	originalBlob     = regexp.MustCompile(`^blobs/library/[a-f0-9]{2}/[a-f0-9]{64}(\.meta)?$`)
	tinyBlob         = regexp.MustCompile(`^blobs/out/photo-thumbnails/v2/tiny/[a-f0-9]{64}\.jpg(\.meta)?$`)
	sourcePhoto      = regexp.MustCompile(`^002/(photo-[0-9]{6}|Kofi at the beach)\.jpg$`)
)

// Evidence is accumulated during the ordinary bounded walk, then collected
// again from scratch at apply. A partial walk never authorizes removal.
type catalogEvidence struct {
	browser            bool
	namespace          string
	db, frame, invalid bool
}

func (p *FileProvider) catalogEvidence(path string) *catalogEvidence {
	if p.meta.ID != "go-work-dirs" || !imageCatalogTest.MatchString(filepath.Base(path)) {
		return nil
	}
	return &catalogEvidence{browser: strings.HasPrefix(filepath.Base(path), "TestImageToolsBrowser")}
}

func (e *catalogEvidence) complete() bool {
	return e == nil || (!e.invalid && e.db && e.frame)
}

func (e *catalogEvidence) observe(root string, info cleanup.FileInfo) {
	if e == nil || e.invalid || root == info.Path {
		return
	}
	rel, err := filepath.Rel(root, info.Path)
	if err != nil || !filepath.IsLocal(rel) {
		e.invalid = true
		return
	}
	name := filepath.ToSlash(rel)
	if info.IsDir && (name == "001" || name == "002") {
		return
	}
	if info.Mode&fs.ModeSymlink != 0 && e.browser && name == "001/dist" {
		return
	}
	if !info.IsDir && !info.Mode.IsRegular() {
		e.invalid = true
		return
	}
	var db string
	if e.browser {
		if info.IsDir && (name == "002/data" || name == "002/cache" || name == "002/data/vrooli" || name == "002/cache/vrooli") {
			return
		}
		cache := strings.HasPrefix(name, "002/cache/vrooli/")
		path := strings.TrimPrefix(name, "002/data/vrooli/")
		if cache {
			path = strings.TrimPrefix(name, "002/cache/vrooli/")
		}
		ns, tail, ok := strings.Cut(path, "/")
		if (!ok && !info.IsDir) || path == name || !browserNamespace.MatchString(ns) || (e.namespace != "" && e.namespace != ns) {
			e.invalid = true
			return
		}
		e.namespace = ns
		if info.IsDir && tail == "" {
			return
		}
		if cache {
			e.invalid = (info.IsDir && !tinyDir.MatchString(tail)) || (!info.IsDir && !tinyBlob.MatchString(tail))
			return
		}
		name, db = tail, "image-tools.db"
	} else {
		if !info.IsDir && sourcePhoto.MatchString(name) {
			return
		}
		if !strings.HasPrefix(name, "001/") {
			e.invalid = true
			return
		}
		name, db = strings.TrimPrefix(name, "001/"), "gallery.db"
	}
	if info.IsDir {
		e.invalid = !libraryDir.MatchString(name)
		return
	}
	switch name {
	case db:
		e.db = info.Size > 0
	case db + "-wal", db + "-shm":
	case "blobs/library/00/" + syntheticFrame:
		e.frame = info.Size == 1146
	default:
		e.invalid = !originalBlob.MatchString(name)
	}
}
