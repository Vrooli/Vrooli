package sessions

import (
	"context"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
)

// DesktopObservation is ephemeral native evidence, never part of the receipt
// journal. Consumers receive pixels only after current observe authorization.
type DesktopObservation struct {
	Image                       *image.RGBA
	DisplayID, GeometryRevision string
	CapturedAt                  time.Time
	Semantic                    *DesktopSemanticObservation
}

type DesktopSemanticElement struct {
	ID, Name           string
	ParentID, WindowID string
	Label              string
	Role               uint32
	Editable           bool
	States             []string
	SupportedActions   []string
	X, Y               int32
	Width, Height      uint32
	BoundsKnown        bool
	StateKnown         bool
	Fingerprint        string
	EndOffset          *uint32
}
type DesktopSemanticObservation struct {
	Revision     string
	ExpiresAt    time.Time
	ProcessID    uint32
	RefreshEpoch uint64
	Elements     []DesktopSemanticElement
}
type DesktopProcessObserver interface {
	ObserveProcess(context.Context, uint32, string) (DesktopObservation, error)
}

// Application identities are ephemeral helper-owned references, not PIDs or
// names to resolve again. Catalogs and selections never enter durable state.
// The optional window facts report what the backend can establish; nil means
// unknown, never false or empty. DataDirs are reported paths, never read.
type DesktopApplication struct {
	ID, Name  string
	ProcessID uint32
	Focused   *bool
	Minimized *bool
	Bounds    *DesktopBounds
	DataDirs  []string
}
type DesktopApplications struct {
	Revision     string
	ExpiresAt    time.Time
	Applications []DesktopApplication
}
type DesktopApplicationObserver interface {
	Applications(context.Context, string) (DesktopApplications, error)
	ObserveApplication(context.Context, string, string, string) (DesktopObservation, error)
}

// DesktopAppDataEntry is one bounded metadata row below an application's
// declared storage roots. Path is absolute and already resolved inside the
// root; file contents are never returned.
type DesktopAppDataEntry struct {
	Name       string
	Path       string
	Directory  bool
	SizeBytes  uint64
	SQLite     bool
	ModifiedAt time.Time
}

// DesktopAppData is a bounded listing across an application's declared roots.
type DesktopAppData struct {
	Entries   []DesktopAppDataEntry
	Truncated bool
}

// DesktopAppDataObserver lists an application's declared storage roots under
// the same retained application identity and observation-leased session as
// ObserveApplication. It never reads file contents.
type DesktopAppDataObserver interface {
	AppData(context.Context, string, string, string, string, int) (DesktopAppData, error)
}

// DesktopAppDataFile is one bounded regular-file read below an application's
// declared roots. Data is capped by the request; Truncated reports that the
// file is larger than the returned bytes.
type DesktopAppDataFile struct {
	Path      string
	Data      []byte
	SizeBytes uint64
	Truncated bool
}

// DesktopAppDataReader is the content half of the app-data observer: it reads
// at most the bounded bytes of one regular file inside a declared root.
type DesktopAppDataReader interface {
	AppDataRead(context.Context, string, string, string, string, int) (DesktopAppDataFile, error)
}

// DesktopAppDataQuery is one bounded, read-only SQL result against an
// application's SQLite database. Values are scalar JSON-compatible cells.
type DesktopAppDataQuery struct {
	Path           string
	Columns        []string
	Rows           [][]any
	Truncated      bool
	QueryAuthority string
}

// DesktopAppDataQuerier is the structured-query half of the app-data observer:
// it runs one bounded read-only SQL statement against a SQLite file inside a
// declared root, sharing the observation lease and retained revision.
type DesktopAppDataQuerier interface {
	AppDataQuery(context.Context, string, string, string, string, string, int, int) (DesktopAppDataQuery, error)
}

// DesktopAppDataWriteResult reports one completed governed SQLite write below
// an application's declared storage roots. BackupPath names the retained
// complete pre-write image beside the database.
type DesktopAppDataWriteResult struct {
	Path               string
	BackupPath         string
	RowsAffected       int64
	BytesWritten       uint64
	SnapshotBytes      uint64
	BackupBytes        uint64
	SnapshotSHA256     string
	BackupSHA256       string
	WrittenSHA256      string
	SnapshotChunks     int
	SnapshotLimitBytes uint64
	WriteAuthority     string
	Verified           bool
}

// DesktopAppDataWriteCommand is the controller input for one confirmed write or
// atomic migration below an application's declared storage roots.
type DesktopAppDataWriteCommand struct {
	ApplicationID    string
	Revision         string
	RelativePath     string
	Statement        string
	Statements       []string
	ExpectedChanges  *int64
	Confirmed        bool
	MaxSnapshotBytes int64
}

// DesktopAppDataWriter applies one bounded SQLite write spec to a database
// below an application's declared roots through the target helper's own SQLite
// engine, retaining a consistent pre-write backup and executing the change in
// one transaction with pre-commit integrity verification. It shares the
// retained application revision and lease identity with the read operations.
type DesktopAppDataWriter interface {
	AppDataWrite(context.Context, string, string, string, appdata.WriteSpec, string) (DesktopAppDataWriteResult, error)
}

// DesktopAppDataExportChunk is one resumable bounded chunk of a regular file
// below an application's declared storage roots. NextOffset/SizeBytes report
// progress, EOF marks the end and SHA256 is the hex digest of Data only.
type DesktopAppDataExportChunk struct {
	Path       string
	Offset     uint64
	NextOffset uint64
	SizeBytes  uint64
	Data       []byte
	EOF        bool
	SHA256     string
}

// DesktopAppDataExporter reads resumable bounded chunks of a regular file
// below an application's declared roots, supporting offsets above the inline
// read/snapshot limits.
type DesktopAppDataExporter interface {
	AppDataExport(context.Context, string, string, string, uint64, int, string) (DesktopAppDataExportChunk, error)
}

// DesktopSharing is implemented only by displays with a separate compositor
// grant. Keep its local consent prompt outside the lease database lock.
type DesktopSharing interface {
	NeedsSharing(control bool) bool
	PrepareObservation(context.Context, DesktopLease) error
	EndSharing(context.Context) error
}

type DesktopObserver interface {
	Observe(context.Context) (DesktopObservation, error)
}

func (c *DesktopController) Observe(ctx context.Context, lease DesktopLease) (DesktopObservation, error) {
	return c.ObserveProcess(ctx, lease, 0)
}

func (c *DesktopController) ObserveProcess(ctx context.Context, lease DesktopLease, processID uint32) (DesktopObservation, error) {
	return c.observe(ctx, lease, processID, "", "")
}

func (c *DesktopController) ObserveApplication(ctx context.Context, lease DesktopLease, applicationID, revision string) (DesktopObservation, error) {
	if applicationID == "" || len(applicationID) > 128 || revision == "" || len(revision) > 128 {
		return DesktopObservation{}, ErrDesktopAdmission
	}
	return c.observe(ctx, lease, 0, applicationID, revision)
}

func (c *DesktopController) observe(ctx context.Context, lease DesktopLease, processID uint32, applicationID, revision string) (DesktopObservation, error) {
	var snapshot DesktopObservation
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return snapshot, ErrDesktopAdmission
	}
	observer, ok := c.native.(DesktopObserver)
	if !ok {
		return snapshot, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	if sharing, ok := c.native.(DesktopSharing); ok && sharing.NeedsSharing(lease.Control) {
		// A transfer-only grant cannot replace the original shared screen or
		// start a new compositor prompt after that permission was withdrawn.
		if c.authority.Authorize(ctx, lease, "open") != nil {
			return snapshot, ErrDesktopAdmission
		}
		if err := c.repo.Update(ctx, func(s *DesktopState) error {
			if !c.admitted(s, lease) {
				return ErrDesktopAdmission
			}
			return nil
		}); err != nil {
			return snapshot, err
		}
		if err := sharing.PrepareObservation(ctx, lease); err != nil {
			return snapshot, err
		}
	}
	// Capture is serialized with takeover, expiry and input. Recheck admission
	// after capture so a mid-capture expiry/revocation cannot release pixels.
	err := c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var err error
		if applicationID != "" {
			semantic, ok := c.native.(DesktopApplicationObserver)
			if !ok {
				return ErrDesktopAdmission
			}
			snapshot, err = semantic.ObserveApplication(ctx, applicationID, revision, lease.Ref.SessionID)
		} else if processID != 0 {
			semantic, ok := c.native.(DesktopProcessObserver)
			if !ok {
				return ErrDesktopAdmission
			}
			snapshot, err = semantic.ObserveProcess(ctx, processID, lease.Ref.SessionID)
		} else {
			snapshot, err = observer.Observe(ctx)
		}
		if err != nil {
			return err
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if snapshot.Image == nil || snapshot.Image.Bounds().Dx() <= 0 || snapshot.Image.Bounds().Dy() <= 0 || int64(snapshot.Image.Bounds().Dx())*int64(snapshot.Image.Bounds().Dy()) > 16*1024*1024 || snapshot.DisplayID == "" || snapshot.GeometryRevision == "" || snapshot.CapturedAt.IsZero() || snapshot.CapturedAt.After(c.now()) {
			return ErrDesktopAdmission
		}
		if processID != 0 || applicationID != "" {
			semantic := snapshot.Semantic
			if semantic == nil || semantic.ProcessID == 0 || (processID != 0 && semantic.ProcessID != processID) || semantic.Revision == "" || len(semantic.Revision) > 128 || !c.now().Before(semantic.ExpiresAt) || semantic.ExpiresAt.After(c.now().Add(5*time.Second)) || len(semantic.Elements) > 128 {
				return ErrDesktopAdmission
			}
			seen := map[string]bool{}
			parents := map[string]string{}
			for _, element := range semantic.Elements {
				if element.ID == "" || len(element.ID) > 128 || len(element.Name) > 4096 || len(element.Label) > 4096 || len(element.Fingerprint) > 128 || seen[element.ID] || len(element.States) > 64 || len(element.SupportedActions) > 64 {
					return ErrDesktopAdmission
				}
				if element.BoundsKnown && (element.Width == 0 || element.Height == 0 || element.Width > 65535 || element.Height > 65535) {
					return ErrDesktopAdmission
				}
				for _, state := range element.States {
					if state == "" || len(state) > 128 {
						return ErrDesktopAdmission
					}
				}
				for _, action := range element.SupportedActions {
					if action == "" || len(action) > 256 {
						return ErrDesktopAdmission
					}
				}
				if element.ParentID != "" && !seen[element.ParentID] {
					return ErrDesktopAdmission
				}
				if element.WindowID != "" && element.WindowID != element.ID {
					ancestor := element.ParentID
					for ancestor != "" && ancestor != element.WindowID {
						ancestor = parents[ancestor]
					}
					if ancestor == "" {
						return ErrDesktopAdmission
					}
				}
				parents[element.ID] = element.ParentID
				seen[element.ID] = true
			}
		} else if snapshot.Semantic != nil {
			return ErrDesktopAdmission
		}
		return nil
	})
	if err != nil {
		return DesktopObservation{}, err
	}
	return snapshot, nil
}

func (c *DesktopController) Applications(ctx context.Context, lease DesktopLease) (DesktopApplications, error) {
	var catalog DesktopApplications
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return catalog, ErrDesktopAdmission
	}
	observer, ok := c.native.(DesktopApplicationObserver)
	if !ok {
		return catalog, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	err := c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var err error
		catalog, err = observer.Applications(ctx, lease.Ref.SessionID)
		if err != nil {
			return err
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if catalog.Revision == "" || len(catalog.Revision) > 128 || !c.now().Before(catalog.ExpiresAt) || catalog.ExpiresAt.After(c.now().Add(30*time.Second)) || len(catalog.Applications) > 128 {
			return ErrDesktopAdmission
		}
		seen := map[string]bool{}
		bytes := 0
		for _, app := range catalog.Applications {
			bytes += len(app.Name)
			if app.ID == "" || len(app.ID) > 128 || app.ProcessID == 0 || len(app.Name) > 4096 || bytes > 64*1024 || seen[app.ID] {
				return ErrDesktopAdmission
			}
			if !validDesktopApplication(app) {
				return ErrDesktopAdmission
			}
			seen[app.ID] = true
		}
		// Focused applications sort first, then by name, so the natural
		// "what is open now, then what is running" question is the row order.
		slices.SortStableFunc(catalog.Applications, func(a, b DesktopApplication) int {
			af, bf := a.Focused != nil && *a.Focused, b.Focused != nil && *b.Focused
			if af != bf {
				if af {
					return -1
				}
				return 1
			}
			if left := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); left != 0 {
				return left
			}
			return strings.Compare(a.Name, b.Name)
		})
		return nil
	})
	if err != nil {
		return DesktopApplications{}, err
	}
	return catalog, nil
}

// AppData lists metadata below an application's declared storage roots under
// an active observation lease. The caller must already hold the application
// catalog revision returned by the same lease. Malformed paths, unknown
// applications and stale references fail closed.
func (c *DesktopController) AppData(ctx context.Context, lease DesktopLease, applicationID, revision, relativePath string, limit int) (DesktopAppData, error) {
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return DesktopAppData{}, ErrDesktopAdmission
	}
	if applicationID == "" || len(applicationID) > 128 || revision == "" || len(revision) > 128 {
		return DesktopAppData{}, ErrDesktopAdmission
	}
	normalized, err := appdata.ValidateRelative(relativePath)
	if err != nil {
		return DesktopAppData{}, ErrDesktopAdmission
	}
	if limit == 0 {
		limit = appdata.DefaultLimit
	}
	if limit < 0 || limit > appdata.MaxLimit {
		return DesktopAppData{}, ErrDesktopAdmission
	}
	observer, ok := c.native.(DesktopAppDataObserver)
	if !ok {
		return DesktopAppData{}, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	var listing DesktopAppData
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var listedErr error
		listing, listedErr = observer.AppData(ctx, applicationID, revision, normalized, lease.Ref.SessionID, limit)
		if listedErr != nil {
			return listedErr
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if len(listing.Entries) > limit {
			return ErrDesktopAdmission
		}
		for _, entry := range listing.Entries {
			if entry.Name == "" || len(entry.Name) > 4096 || len(entry.Path) > 4096 || strings.ContainsRune(entry.Path, 0) || !filepath.IsAbs(entry.Path) || filepath.Clean(entry.Path) != entry.Path {
				return ErrDesktopAdmission
			}
		}
		return nil
	})
	if err != nil {
		return DesktopAppData{}, err
	}
	return listing, nil
}

// AppDataRead reads at most maxBytes of one regular file below an
// application's declared storage roots under the same observation lease and
// retained application revision as AppData. A missing path, a directory, a
// traversal path or a symlink escaping its root fails closed.
func (c *DesktopController) AppDataRead(ctx context.Context, lease DesktopLease, applicationID, revision, relativePath string, maxBytes int) (DesktopAppDataFile, error) {
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return DesktopAppDataFile{}, ErrDesktopAdmission
	}
	if applicationID == "" || len(applicationID) > 128 || revision == "" || len(revision) > 128 {
		return DesktopAppDataFile{}, ErrDesktopAdmission
	}
	normalized, err := appdata.ValidateRelative(relativePath)
	if err != nil || normalized == "" {
		return DesktopAppDataFile{}, ErrDesktopAdmission
	}
	if maxBytes == 0 {
		maxBytes = appdata.DefaultReadBytes
	}
	if maxBytes < 0 || maxBytes > appdata.MaxReadBytes {
		return DesktopAppDataFile{}, ErrDesktopAdmission
	}
	reader, ok := c.native.(DesktopAppDataReader)
	if !ok {
		return DesktopAppDataFile{}, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	var read DesktopAppDataFile
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var readErr error
		read, readErr = reader.AppDataRead(ctx, applicationID, revision, normalized, lease.Ref.SessionID, maxBytes)
		if readErr != nil {
			return readErr
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if len(read.Data) > maxBytes || read.Path == "" || len(read.Path) > 4096 || strings.ContainsRune(read.Path, 0) || !filepath.IsAbs(read.Path) || filepath.Clean(read.Path) != read.Path {
			return ErrDesktopAdmission
		}
		return nil
	})
	if err != nil {
		return DesktopAppDataFile{}, err
	}
	return read, nil
}

// AppDataQuery runs one bounded, read-only SQL query against a SQLite file
// below an application's declared storage roots under the same observation
// lease and retained application revision as AppData/AppDataRead. The backend
// enforces SELECT/WITH-only and engine read-only mode; the controller bounds
// row, byte and shape bounds around the call.
func (c *DesktopController) AppDataQuery(ctx context.Context, lease DesktopLease, applicationID, revision, relativePath, query string, maxRows, maxBytes int) (DesktopAppDataQuery, error) {
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	if applicationID == "" || len(applicationID) > 128 || revision == "" || len(revision) > 128 {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	normalized, err := appdata.ValidateRelative(relativePath)
	if err != nil || normalized == "" {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	if strings.TrimSpace(query) == "" || len(query) > 4096 || strings.ContainsRune(query, 0) {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	if maxRows == 0 {
		maxRows = appdata.DefaultQueryRows
	}
	if maxRows < 0 || maxRows > appdata.MaxQueryRows {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	if maxBytes == 0 {
		maxBytes = appdata.DefaultQueryBytes
	}
	if maxBytes < 0 || maxBytes > appdata.MaxQueryBytes {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	querier, ok := c.native.(DesktopAppDataQuerier)
	if !ok {
		return DesktopAppDataQuery{}, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	var result DesktopAppDataQuery
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var queryErr error
		result, queryErr = querier.AppDataQuery(ctx, applicationID, revision, normalized, query, lease.Ref.SessionID, maxRows, maxBytes)
		if queryErr != nil {
			return queryErr
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if result.QueryAuthority != appdata.QueryAuthorityOnDevice {
			return ErrDesktopAdmission
		}
		if result.Path == "" || len(result.Path) > 4096 || strings.ContainsRune(result.Path, 0) || !filepath.IsAbs(result.Path) || filepath.Clean(result.Path) != result.Path {
			return ErrDesktopAdmission
		}
		if len(result.Columns) == 0 || len(result.Columns) > 256 || len(result.Rows) > maxRows {
			return ErrDesktopAdmission
		}
		for _, column := range result.Columns {
			if column == "" || len(column) > 256 || strings.ContainsRune(column, 0) {
				return ErrDesktopAdmission
			}
		}
		for _, row := range result.Rows {
			if len(row) != len(result.Columns) {
				return ErrDesktopAdmission
			}
			for _, value := range row {
				switch typed := value.(type) {
				case nil, bool, int64, float64:
				case string:
					if len(typed) > maxBytes {
						return ErrDesktopAdmission
					}
				default:
					return ErrDesktopAdmission
				}
			}
		}
		return nil
	})
	if err != nil {
		return DesktopAppDataQuery{}, err
	}
	return result, nil
}

// validDesktopApplication bounds the optional window facts a backend reports.
// A malformed bound or storage path is refused rather than presented as
// trustworthy metadata; unknown stays nil.
func validDesktopApplication(app DesktopApplication) bool {
	if app.Bounds != nil && !app.Bounds.Valid() {
		return false
	}
	if len(app.DataDirs) > 16 {
		return false
	}
	bytes := 0
	for _, dir := range app.DataDirs {
		if dir == "" || len(dir) > 512 || strings.ContainsRune(dir, 0) || !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
			return false
		}
		bytes += len(dir)
		if bytes > 8*1024 {
			return false
		}
	}
	return true
}

// SemanticMatchMode is intentionally explicit: broadening a selector is an
// authorization-relevant choice and must never happen as an implicit fallback.
type SemanticMatchMode uint8

const (
	SemanticMatchExact SemanticMatchMode = iota
	SemanticMatchNormalized
	SemanticMatchFuzzy
)

// DesktopSelector matches names within one observed window. A missing or stale
// observation is an error, distinct from a valid observation with no match.
type DesktopSelector struct {
	Revision, WindowID, Name string
	EditableOnly             bool
	MatchMode                SemanticMatchMode
	Role                     uint32
	RefreshEpoch             uint64
	AllowHidden              bool
	AllowDisabled            bool
	AllowOffscreen           bool
}
type DesktopResolution struct {
	Disposition                string
	Revision, GeometryRevision string
	ExpiresAt                  time.Time
	ElementIDs                 []string
}
type DesktopSemanticResolver interface {
	Resolve(context.Context, DesktopSelector, string) (DesktopResolution, error)
}

func (c *DesktopController) Resolve(ctx context.Context, lease DesktopLease, selector DesktopSelector) (DesktopResolution, error) {
	var result DesktopResolution
	if selector.Revision == "" || len(selector.Revision) > 128 || selector.WindowID == "" || len(selector.WindowID) > 128 || selector.Name == "" || len(selector.Name) > 4096 || selector.MatchMode > SemanticMatchFuzzy || !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return result, ErrDesktopAdmission
	}
	resolver, ok := c.native.(DesktopSemanticResolver)
	if !ok {
		return result, ErrDesktopAdmission
	}
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	err := c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) {
			return ErrDesktopAdmission
		}
		var err error
		result, err = resolver.Resolve(ctx, selector, lease.Ref.SessionID)
		if err != nil {
			return err
		}
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		if result.Revision != selector.Revision || result.GeometryRevision == "" || !c.now().Before(result.ExpiresAt) || result.ExpiresAt.After(c.now().Add(5*time.Second)) || len(result.ElementIDs) > 128 {
			return ErrDesktopAdmission
		}
		seen := map[string]bool{}
		for _, id := range result.ElementIDs {
			if id == "" || len(id) > 128 || seen[id] {
				return ErrDesktopAdmission
			}
			seen[id] = true
		}
		switch result.Disposition {
		case "absent":
			if len(result.ElementIDs) != 0 {
				return ErrDesktopAdmission
			}
		case "unique":
			if len(result.ElementIDs) != 1 {
				return ErrDesktopAdmission
			}
		case "ambiguous":
			if len(result.ElementIDs) < 2 {
				return ErrDesktopAdmission
			}
		default:
			return ErrDesktopAdmission
		}
		return nil
	})
	if err != nil {
		return DesktopResolution{}, err
	}
	return result, nil
}

// DesktopActivationContext is ephemeral native metadata. Native window identities
// stay within the helper; they are not authority or stable application references.
// PointerWindow may identify decoration rather than a uniquely resolved app.
// DesktopBounds describes client-content pixels in the captured root coordinate
// frame. It is evidence, never permission to act at a future coordinate.
type DesktopBounds struct {
	X, Y          int32
	Width, Height uint32
}

func (b DesktopBounds) Valid() bool {
	return b.Width > 0 && b.Height > 0 && b.Width <= 65535 && b.Height <= 65535 && int64(b.X)+int64(b.Width) <= math.MaxInt32 && int64(b.Y)+int64(b.Height) <= math.MaxInt32
}

type DesktopActivationContext struct {
	SourceBounds                DesktopBounds
	ActiveWindow, PointerWindow uint64
	ProcessID                   uint32
	PointerX, PointerY          int32
	DisplayID, GeometryRevision string
	CapturedAt                  time.Time
}

// DesktopActivationImage is helper-local pixel evidence, captured in the same
// bounded native operation as its source metadata. It is never a receipt field.
type DesktopActivationImage struct {
	Context DesktopActivationContext
	Image   *image.RGBA
}

type DesktopActivationImageObserver interface {
	CaptureActivationImage(context.Context) (DesktopActivationImage, error)
}

type DesktopActivationObserver interface {
	CaptureActivation(context.Context) (DesktopActivationContext, error)
}

// CaptureActivation uses the same observation grant and exclusion as screenshots.
// It never persists context in the receipt journal or grants input authority.
func (c *DesktopController) CaptureActivation(ctx context.Context, lease DesktopLease) (DesktopActivationContext, error) {
	return c.captureActivation(ctx, lease, 0, 0)
}

type DesktopWindowVerifier interface {
	VerifyWindowProcess(context.Context, uint64, uint32) error
}

func (c *DesktopController) captureActivation(ctx context.Context, lease DesktopLease, window uint64, pid uint32) (DesktopActivationContext, error) {
	evidence, err := c.captureActivationEvidence(ctx, lease, window, pid, false)
	return evidence.Context, err
}

// cloneActivationPixels validates the native image before allocation. Copies at
// both cache boundaries keep backend and consumer mutations out of frozen context.
func cloneActivationPixels(pixels *image.RGBA, bounds DesktopBounds) (*image.RGBA, error) {
	if pixels == nil || !bounds.Valid() || uint64(bounds.Width)*uint64(bounds.Height) > 16*1024*1024 || pixels.Rect != image.Rect(0, 0, int(bounds.Width), int(bounds.Height)) || pixels.Stride < int(bounds.Width)*4 {
		return nil, ErrDesktopAdmission
	}
	required := uint64(bounds.Height-1)*uint64(pixels.Stride) + uint64(bounds.Width)*4
	if required > uint64(len(pixels.Pix)) {
		return nil, ErrDesktopAdmission
	}
	result := image.NewRGBA(pixels.Rect)
	for y := 0; y < int(bounds.Height); y++ {
		copy(result.Pix[y*result.Stride:(y+1)*result.Stride], pixels.Pix[y*pixels.Stride:y*pixels.Stride+result.Stride])
	}
	return result, nil
}

func (c *DesktopController) captureActivationEvidence(ctx context.Context, lease DesktopLease, window uint64, pid uint32, includeImage bool) (DesktopActivationImage, error) {
	var result DesktopActivationContext
	var pixels *image.RGBA
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return DesktopActivationImage{}, ErrDesktopAdmission
	}
	observer, ok := c.native.(DesktopActivationObserver)
	imageObserver, imageOK := c.native.(DesktopActivationImageObserver)
	if (!includeImage && !ok) || (includeImage && !imageOK) {
		return DesktopActivationImage{}, ErrDesktopAdmission
	}
	ctx, deadline := context.WithTimeout(ctx, 2*time.Second)
	defer deadline()
	ctx, cancel := c.nativeContext(ctx, lease)
	defer cancel()
	err := c.repo.Update(ctx, func(s *DesktopState) error {
		if !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		var err error
		if window != 0 {
			verifier, ok := c.native.(DesktopWindowVerifier)
			if !ok || pid == 0 || verifier.VerifyWindowProcess(ctx, window, pid) != nil {
				return ErrDesktopAdmission
			}
		}
		if includeImage {
			evidence, captureErr := imageObserver.CaptureActivationImage(ctx)
			result, pixels, err = evidence.Context, evidence.Image, captureErr
		} else {
			result, err = observer.CaptureActivation(ctx)
		}
		if window != 0 {
			verifier := c.native.(DesktopWindowVerifier)
			if verifier.VerifyWindowProcess(ctx, window, pid) != nil {
				return ErrDesktopAdmission
			}
		}

		if err != nil {
			return err
		}
		if ctx.Err() != nil || !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		now := c.now()
		if !result.SourceBounds.Valid() || result.ActiveWindow == 0 || result.ProcessID == 0 || result.DisplayID == "" || len(result.DisplayID) > 128 || result.GeometryRevision == "" || len(result.GeometryRevision) > 128 || result.CapturedAt.IsZero() || result.CapturedAt.After(now) || now.Sub(result.CapturedAt) > 2*time.Second {
			return ErrDesktopAdmission
		}
		if includeImage {
			pixels, err = cloneActivationPixels(pixels, result.SourceBounds)
			if err != nil {
				return err
			}
			if ctx.Err() != nil || !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
				return ErrDesktopAdmission
			}
		}
		return nil
	})
	if err != nil {
		return DesktopActivationImage{}, err
	}
	return DesktopActivationImage{Context: result, Image: pixels}, nil
}

// DesktopActivationReference contains no OS window identity or process ID. Its
// opaque ID only locates helper evidence; every read still requires observation
// authority for the original exact lease.
type DesktopActivationReference struct {
	HasImage                    bool
	SourceBounds                DesktopBounds
	ID                          string
	DisplayID, GeometryRevision string
	PointerX, PointerY          int32
	CapturedAt, ExpiresAt       time.Time
}
type desktopActivationEntry struct {
	image   *image.RGBA
	lease   DesktopLease
	context DesktopActivationContext
	ref     DesktopActivationReference
}

func (c *DesktopController) CaptureActivationReference(ctx context.Context, lease DesktopLease) (DesktopActivationReference, error) {
	return c.captureActivationReference(ctx, lease, 0, 0, false)
}

func (c *DesktopController) CaptureCompanionActivation(ctx context.Context, lease DesktopLease, window uint64, pid uint32) (DesktopActivationReference, error) {
	if window == 0 || pid == 0 {
		return DesktopActivationReference{}, ErrDesktopAdmission
	}
	return c.captureActivationReference(ctx, lease, window, pid, false)
}

// CaptureCompanionActivationImage is explicit pixel opt-in; ordinary companion
// activation remains metadata-only. Window/PID binding is checked in both paths.
func (c *DesktopController) CaptureCompanionActivationImage(ctx context.Context, lease DesktopLease, window uint64, pid uint32) (DesktopActivationReference, error) {
	if window == 0 || pid == 0 {
		return DesktopActivationReference{}, ErrDesktopAdmission
	}
	return c.captureActivationReference(ctx, lease, window, pid, true)
}

func (c *DesktopController) captureActivationReference(ctx context.Context, lease DesktopLease, window uint64, pid uint32, includeImage bool) (DesktopActivationReference, error) {
	evidence, err := c.captureActivationEvidence(ctx, lease, window, pid, includeImage)
	captured := evidence.Context
	if err != nil {
		return DesktopActivationReference{}, err
	}
	var ref DesktopActivationReference
	err = c.repo.Update(ctx, func(s *DesktopState) error {
		if ctx.Err() != nil || !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		now := c.now()
		expires := captured.CapturedAt.Add(30 * time.Second)
		if lease.ExpiresAt.Before(expires) {
			expires = lease.ExpiresAt
		}
		if !now.Before(expires) {
			return ErrDesktopAdmission
		}
		c.activationMu.Lock()
		defer c.activationMu.Unlock()
		// At most one context per destination. A delayed older capture cannot replace
		// newer evidence. New capture invalidates the previous opaque reference.
		if c.activation != nil && c.activation.context.CapturedAt.After(captured.CapturedAt) {
			return ErrDesktopAdmission
		}
		ref = DesktopActivationReference{HasImage: evidence.Image != nil, SourceBounds: captured.SourceBounds, ID: uuid.NewString(), DisplayID: captured.DisplayID, GeometryRevision: captured.GeometryRevision, PointerX: captured.PointerX, PointerY: captured.PointerY, CapturedAt: captured.CapturedAt, ExpiresAt: expires}
		c.activation = &desktopActivationEntry{image: evidence.Image, lease: lease, context: captured, ref: ref}
		return nil
	})
	if err != nil {
		return DesktopActivationReference{}, err
	}
	return ref, nil
}

func (c *DesktopController) ReadActivation(ctx context.Context, lease DesktopLease, id string) (DesktopActivationReference, error) {
	ref, _, err := c.readActivation(ctx, lease, id, false)
	return ref, err
}

// ReadActivationImage returns a caller-owned copy under current observation
// authority. It never re-captures pixels or extends the reference lifetime.
func (c *DesktopController) ReadActivationImage(ctx context.Context, lease DesktopLease, id string) (DesktopActivationReference, *image.RGBA, error) {
	return c.readActivation(ctx, lease, id, true)
}

func (c *DesktopController) readActivation(ctx context.Context, lease DesktopLease, id string, includeImage bool) (DesktopActivationReference, *image.RGBA, error) {
	var pixels *image.RGBA
	var result DesktopActivationReference
	if _, err := uuid.Parse(id); err != nil || len(id) != 36 {
		return result, nil, ErrDesktopAdmission
	}
	if !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return result, nil, ErrDesktopAdmission
	}
	err := c.repo.Update(ctx, func(s *DesktopState) error {
		if ctx.Err() != nil || !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		c.activationMu.Lock()
		defer c.activationMu.Unlock()
		entry := c.activation
		if entry == nil {
			return ErrDesktopAdmission
		}
		if !c.now().Before(entry.ref.ExpiresAt) {
			c.activation = nil
			return ErrDesktopAdmission
		}
		if !sameDesktopLease(entry.lease, lease) || entry.ref.ID != id {
			return ErrDesktopAdmission
		}
		if includeImage {
			var err error
			pixels, err = cloneActivationPixels(entry.image, entry.ref.SourceBounds)
			if err != nil {
				return err
			}
			if ctx.Err() != nil || !c.now().Before(entry.ref.ExpiresAt) || !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
				return ErrDesktopAdmission
			}
		}
		result = entry.ref
		return nil
	})
	if err != nil {
		return DesktopActivationReference{}, nil, err
	}
	return result, pixels, nil
}

// pruneActivation runs under repository exclusion, like capture publication.
// Lifecycle cleanup must erase expired native identities even without a read.
// It never changes lease authority or invokes native input cleanup.
func (c *DesktopController) pruneActivation(s *DesktopState, force bool) {
	c.activationMu.Lock()
	defer c.activationMu.Unlock()
	entry := c.activation
	if entry == nil {
		return
	}
	_, admitted := c.admittedLease(s, entry.lease)
	if force || !admitted || !c.now().Before(entry.ref.ExpiresAt) {
		c.activation = nil
	}
}

// DeleteActivation erases only the exact reference in the admitted lease. An
// absent or superseded ID is already deleted; it must never erase its successor.
func (c *DesktopController) DeleteActivation(ctx context.Context, lease DesktopLease, id string) error {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed == uuid.Nil || parsed.String() != id || !c.valid(lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
		return ErrDesktopAdmission
	}
	return c.repo.Update(ctx, func(s *DesktopState) error {
		if ctx.Err() != nil || !c.admitted(s, lease) || c.authority.Authorize(ctx, lease, "observe") != nil {
			return ErrDesktopAdmission
		}
		c.activationMu.Lock()
		defer c.activationMu.Unlock()
		if c.activation != nil && sameDesktopLease(c.activation.lease, lease) && c.activation.ref.ID == id {
			c.activation = nil
		}
		return nil
	})
}
