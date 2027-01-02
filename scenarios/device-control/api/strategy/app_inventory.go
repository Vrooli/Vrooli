package strategy

import (
	"context"
	"time"
)

// AppStorage is one installed application's identity and, where the adapter can
// establish it, its declared persistent-storage locations. A location is the
// path an application owns; it is reported, never read. Reading an application's
// private data is a separate, governed operation and is not implied here.
type AppStorage struct {
	Package string `json:"package"`
	Label   string `json:"label,omitempty"`
	Version string `json:"version,omitempty"`
	// APKPath is the installed code path when the adapter can report it.
	APKPath string `json:"apk_path,omitempty"`
	// DataDir is the declared per-application data directory. Its contents are
	// not read; a missing value is unknown, not empty.
	DataDir string `json:"data_dir,omitempty"`
	// System marks a package the platform ships rather than one the owner added.
	System bool `json:"system,omitempty"`
}

// AppInventory is a bounded, read-only snapshot of the applications installed on
// one target with their declared storage locations. It is deliberately not a
// process list and not an application-data read: an unavailable field is named
// in Unavailable rather than guessed.
type AppInventory struct {
	ObservedAt  time.Time         `json:"observed_at"`
	Apps        []AppStorage      `json:"apps"`
	Truncated   bool              `json:"truncated"`
	Unavailable map[string]string `json:"unavailable,omitempty"`
}

// AppInventoryInspector reads the bounded installed-application inventory and
// the storage locations each application declares. Implementations must use
// read-only, bounded commands and must never read private application data.
type AppInventoryInspector interface {
	InspectAppInventory(context.Context) (AppInventory, error)
}

// AppDataEntry is one bounded metadata row below an application's declared
// data directory. Path is the declared location, never a host path; contents
// are not included.
type AppDataEntry struct {
	Name       string    `json:"name"`
	Path       string    `json:"path"`
	Directory  bool      `json:"directory"`
	SizeBytes  uint64    `json:"size_bytes"`
	ModifiedAt time.Time `json:"modified_at"`
}

// AppDataListing is one bounded listing below an application's declared data
// directory. Availability limits (for example run-as only working on a
// debuggable or owner-accessible package) are reported as malformed errors by
// the adapter rather than returns with invented entries.
type AppDataListing struct {
	Package   string         `json:"package"`
	DataDir   string         `json:"data_dir"`
	Path      string         `json:"path,omitempty"`
	Entries   []AppDataEntry `json:"entries"`
	Truncated bool           `json:"truncated"`
}

// AppDataFile is one bounded read of a regular file below an application's
// declared data directory. Data is capped by the request.
type AppDataFile struct {
	Package   string `json:"package"`
	DataDir   string `json:"data_dir"`
	Path      string `json:"path"`
	Data      []byte `json:"data"`
	SizeBytes uint64 `json:"size_bytes"`
	Truncated bool   `json:"truncated"`
}

// AppDataQueryResult is one bounded read-only SQL query result from an
// application's SQLite database. Path is the declared device location, not a
// temporary host copy; values are scalar JSON-compatible cells with BLOBs as
// base64 strings.
type AppDataQueryResult struct {
	Package   string   `json:"package"`
	DataDir   string   `json:"data_dir"`
	Path      string   `json:"path"`
	Columns   []string `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
	// QueryAuthority names where the read executed. Android and desktop
	// queries execute "on-device" through the target's SQLite authority;
	// snapshot fields are populated only by adapters that stream a bounded
	// host snapshot instead.
	QueryAuthority     string `json:"query_authority,omitempty"`
	SnapshotBytes      uint64 `json:"snapshot_bytes,omitempty"`
	SnapshotSHA256     string `json:"snapshot_sha256,omitempty"`
	SnapshotChunks     int    `json:"snapshot_chunks,omitempty"`
	SnapshotLimitBytes uint64 `json:"snapshot_limit_bytes,omitempty"`
}

// AppDataExportChunk is one resumable chunk of a regular file below an
// application's declared data directory. NextOffset and SizeBytes report
// progress; EOF marks the end of the file; SHA256 is the hex digest of only
// the returned Data bytes.
type AppDataExportChunk struct {
	Package    string `json:"package"`
	DataDir    string `json:"data_dir"`
	Path       string `json:"path"`
	Offset     uint64 `json:"offset"`
	NextOffset uint64 `json:"next_offset"`
	SizeBytes  uint64 `json:"size_bytes"`
	BytesRead  uint64 `json:"bytes_read"`
	Data       []byte `json:"data"`
	EOF        bool   `json:"eof"`
	SHA256     string `json:"sha256"`
}

// AppDataWriteResult reports one governed SQLite write applied to an app's
// declared data directory. BackupPath is the declared path of a complete
// pre-write copy retained inside that directory for rollback/inspection.
type AppDataWriteResult struct {
	Package            string `json:"package"`
	DataDir            string `json:"data_dir"`
	Path               string `json:"path"`
	BackupPath         string `json:"backup_path"`
	RowsAffected       int64  `json:"rows_affected"`
	SnapshotBytes      uint64 `json:"snapshot_bytes,omitempty"`
	BackupBytes        uint64 `json:"backup_bytes,omitempty"`
	BytesWritten       uint64 `json:"bytes_written"`
	SnapshotSHA256     string `json:"snapshot_sha256,omitempty"`
	BackupSHA256       string `json:"backup_sha256,omitempty"`
	WrittenSHA256      string `json:"written_sha256,omitempty"`
	SnapshotChunks     int    `json:"snapshot_chunks,omitempty"`
	SnapshotLimitBytes uint64 `json:"snapshot_limit_bytes,omitempty"`
	// WriteAuthority names where the transaction executed. Android and desktop
	// writes use "on-device" (the target's SQLite engine applies one live
	// transaction) and report the complete pre-write backup image in the
	// snapshot fields.
	WriteAuthority string `json:"write_authority,omitempty"`
	Verified       bool   `json:"verified"`
}

// AppDataSQLiteWriteSpec is one governed write request for an adapter. Exactly
// one of Statement (one INSERT/UPDATE/DELETE/REPLACE statement) or Statements
// (a bounded atomic migration of DML/DDL statements) must be supplied.
// ExpectedChanges applies only to a single statement.
type AppDataSQLiteWriteSpec struct {
	Statement        string
	Statements       []string
	ExpectedChanges  *int64
	MaxSnapshotBytes int64
}

// AppDataSQLiteWriter applies one governed write or bounded migration to a
// SQLite database below an application's declared data directory. The adapter
// must retain a complete pre-write backup and execute the change through the
// target platform's SQLite authority (for example the pinned Android helper
// inside the app sandbox) in one transaction with pre-commit integrity
// verification. It must not replace a live database from a host snapshot or
// write while another process can use it without the platform's SQLite locking.
type AppDataSQLiteWriter interface {
	WriteAppDataSQLite(ctx context.Context, packageName, relativePath string, spec AppDataSQLiteWriteSpec) (AppDataWriteResult, error)
}

// AppDataInspector reads bounded metadata and file prefixes below one
// application's declared data directory. The adapter must use the platform's
// own authority (for example adb run-as for an accessible package) and refuse
// traversal, symlinks and packages it cannot inspect; it must never claim a
// file exists when the platform refused access. QueryAppDataSQLite runs one
// bounded read-only SQL statement against a SQLite file below that directory
// without mutating the application's database.
type AppDataInspector interface {
	InspectAppData(ctx context.Context, packageName, relativePath string, limit int) (AppDataListing, error)
	ReadAppDataFile(ctx context.Context, packageName, relativePath string, maxBytes int) (AppDataFile, error)
	QueryAppDataSQLite(ctx context.Context, packageName, relativePath, query string, maxRows, maxBytes int, maxSnapshotBytes int64) (AppDataQueryResult, error)
}

// AppDataExporter reads resumable bounded chunks of a regular file below an
// application's declared data directory, allowing files larger than one
// in-memory response to be exported with offset/progress/size/EOF and chunk
// hash semantics.
type AppDataExporter interface {
	ExportAppDataChunk(ctx context.Context, packageName, relativePath string, offset uint64, maxBytes int) (AppDataExportChunk, error)
}
