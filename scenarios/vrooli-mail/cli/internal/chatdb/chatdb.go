// Package chatdb reads inbound messages from the macOS Messages database
// (~/Library/Messages/chat.db). It is the reader half of the phone channel and
// runs on the macOS node (minimouse) via a bridge-dispatched CLI verb.
//
// Two facts shape this package:
//
//   - On macOS Ventura+ (and especially macOS 26) the plain message.text column
//     is NULL for most rows; the body lives only in message.attributedBody, an
//     NSArchiver/typedstream blob. A reader that gates on `text IS NOT NULL`
//     silently returns almost nothing, so the decoder below is mandatory.
//   - Messages.app keeps the newest rows in chat.db-wal, so the database must
//     be opened read-only WITHOUT immutable=1 to see them; immutable=1 makes
//     SQLite ignore the WAL and silently return stale (often empty) results.
//     immutable is only a fallback for macOS 26, which blocks WAL locking on
//     chat.db for non-Apple processes even with Full Disk Access
//     ("authorization denied (code 23)").
package chatdb

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

// cocoaEpochOffsetMS converts a macOS Core Data timestamp (seconds since
// 2001-01-01) into Unix milliseconds.
const cocoaEpochOffsetMS int64 = 978307200000

// Message is one inbound message read from chat.db. The body is captured text
// and is untrusted. No verification code is ever stored here.
type Message struct {
	MessageID      string
	Source         string
	Sender         string
	ReceivedUnixMS int64
	Body           string
	Platform       string
}

// Diagnosis is host-readiness evidence. It carries no message content.
type Diagnosis struct {
	ReaderAvailable   bool
	MessagesSignedIn  bool
	ForwardingEnabled bool
	FDAGranted        bool
	LastMessageUnixMS int64
	// SelfNumber is the device's own phone number, derived from chat.db (see
	// selfNumber). It is empty when it cannot be derived; that is not an error.
	SelfNumber string
	Detail     string
}

// Reader reads chat.db. DBPath overrides the default location (tests, or a
// copied database).
type Reader struct {
	DBPath string
	Now    func() time.Time
}

// DefaultPath is the standard Messages database location.
func DefaultPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Messages", "chat.db")
}

func (r Reader) path() string {
	if strings.TrimSpace(r.DBPath) != "" {
		return r.DBPath
	}
	return DefaultPath()
}

// open opens chat.db read-only, reading the write-ahead log so the newest
// messages are visible. Messages.app keeps recent rows in chat.db-wal; opening
// with immutable=1 makes SQLite ignore the WAL and silently miss them (measured
// on a live Mac: 3 messages without immutable, 0 with it). Only if a read-only
// WAL open is refused — macOS 26 blocks WAL locking on chat.db for non-Apple
// processes even with Full Disk Access — do we fall back to immutable, which at
// least reads the checkpointed main database.
func (r Reader) open() (*sql.DB, error) {
	path := r.path()
	if path == "" {
		return nil, fmt.Errorf("cannot resolve chat.db path")
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("chat.db unavailable: %w", err)
	}
	dsns := []string{
		fmt.Sprintf("file:%s?mode=ro", path),
		fmt.Sprintf("file:%s?mode=ro&immutable=1", path),
	}
	var lastErr error
	for _, dsn := range dsns {
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			lastErr = err
			continue
		}
		if err := db.Ping(); err != nil {
			_ = db.Close()
			lastErr = err
			continue
		}
		return db, nil
	}
	return nil, fmt.Errorf("read chat.db (Full Disk Access may be required): %w", lastErr)
}

// Diagnose reports whether the reader is ready: is it running on macOS, does
// chat.db exist and open (Full Disk Access), is Messages signed in, and is
// iPhone Text Message Forwarding evidenced by SMS rows.
func (r Reader) Diagnose(ctx context.Context) Diagnosis {
	if runtime.GOOS != "darwin" {
		return Diagnosis{Detail: "reader requires macOS (this host is " + runtime.GOOS + ")"}
	}
	path := r.path()
	if _, err := os.Stat(path); err != nil {
		return Diagnosis{Detail: "chat.db not found; sign in to Messages on this Mac"}
	}
	db, err := r.open()
	if err != nil {
		return Diagnosis{Detail: err.Error()}
	}
	defer db.Close()

	d := Diagnosis{ReaderAvailable: true, FDAGranted: true, Detail: "ready"}
	var handles int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM handle`).Scan(&handles); err != nil {
		return Diagnosis{Detail: "chat.db opened but is unreadable: " + err.Error()}
	}
	d.MessagesSignedIn = handles > 0
	var sms int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM message WHERE service = 'SMS' AND is_from_me = 0`).Scan(&sms); err == nil {
		d.ForwardingEnabled = sms > 0
	}
	var last sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT MAX(date) FROM message WHERE is_from_me = 0`).Scan(&last); err == nil && last.Valid {
		d.LastMessageUnixMS = cocoaToUnixMS(last.Int64)
	}
	d.SelfNumber = selfNumber(ctx, db)
	switch {
	case !d.MessagesSignedIn:
		d.Detail = "Messages has no synced handles; sign in to Messages on this Mac"
	case !d.ForwardingEnabled:
		d.Detail = "no forwarded SMS rows; enable Text Message Forwarding on the paired iPhone"
	}
	return d
}

// selfNumber derives the device's own phone number from chat.db. The reliable
// self signal is a handle that appears BOTH as a recipient (is_from_me = 1) and
// as a sender (is_from_me = 0) for a message with the same date: that is a
// text-to-self. A handle used for a normal conversation appears on only one
// side, so it is excluded. The lookup is bounded, read-only, and returns "" on
// any failure — a diagnosis must never fail because the number was not found.
func selfNumber(ctx context.Context, db *sql.DB) string {
	rows, err := db.QueryContext(ctx, `
		SELECT h.id
		FROM message m
		JOIN handle h ON m.handle_id = h.ROWID
		WHERE m.is_from_me = 1
		  AND EXISTS (
		    SELECT 1 FROM message m2
		    JOIN handle h2 ON m2.handle_id = h2.ROWID
		    WHERE m2.is_from_me = 0 AND h2.id = h.id AND m2.date = m.date
		  )
		GROUP BY h.id
		ORDER BY MAX(m.date) DESC
		LIMIT 10`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	fallback := ""
	for rows.Next() {
		var handle string
		if err := rows.Scan(&handle); err != nil {
			return fallback
		}
		handle = strings.TrimSpace(handle)
		if handle == "" {
			continue
		}
		// Prefer a phone-like handle so an email self-message cannot mask the
		// device's number; fall back to any self handle if none is phone-like.
		if looksLikePhoneNumber(handle) {
			return handle
		}
		if fallback == "" {
			fallback = handle
		}
	}
	return fallback
}

// looksLikePhoneNumber reports whether a handle is a phone number: an optional
// leading '+' followed by at least seven digits and nothing else.
func looksLikePhoneNumber(handle string) bool {
	h := strings.TrimSpace(handle)
	if strings.HasPrefix(h, "+") {
		h = h[1:]
	}
	if len(h) < 7 {
		return false
	}
	for _, r := range h {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Read returns the newest inbound messages from chat.db, newest first.
func (r Reader) Read(ctx context.Context, limit int) ([]Message, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	db, err := r.open()
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `
		SELECT m.guid, COALESCE(h.id, ''), m.date, COALESCE(m.text, ''), m.attributedBody, COALESCE(m.service, '')
		FROM message m
		LEFT JOIN handle h ON m.handle_id = h.ROWID
		WHERE m.is_from_me = 0 AND (m.text IS NOT NULL OR m.attributedBody IS NOT NULL)
		ORDER BY m.date DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("query chat.db: %w", err)
	}
	defer rows.Close()
	out := []Message{}
	for rows.Next() {
		var guid, sender, text, service string
		var date int64
		var blob []byte
		if err := rows.Scan(&guid, &sender, &date, &text, &blob, &service); err != nil {
			return nil, err
		}
		body := strings.TrimSpace(text)
		if body == "" {
			body = strings.TrimSpace(DecodeAttributedBody(blob))
		}
		if body == "" {
			continue
		}
		out = append(out, Message{
			MessageID:      guid,
			Source:         readerSource(service),
			Sender:         sender,
			ReceivedUnixMS: cocoaToUnixMS(date),
			Body:           body,
			Platform:       "ios",
		})
	}
	return out, rows.Err()
}

func readerSource(service string) string {
	switch strings.ToUpper(strings.TrimSpace(service)) {
	case "SMS":
		return "sms"
	case "RCS":
		return "rcs"
	case "IMESSAGE":
		return "imessage"
	default:
		return "reader"
	}
}

// cocoaToUnixMS converts a Core Data date (nanoseconds or seconds since
// 2001-01-01) into Unix milliseconds.
func cocoaToUnixMS(date int64) int64 {
	if date <= 0 {
		return 0
	}
	if date > 1_000_000_000_000 {
		return date/1_000_000 + cocoaEpochOffsetMS
	}
	return date*1000 + cocoaEpochOffsetMS
}

// streamtypedHeader begins an NSArchiver (typedstream) blob.
var streamtypedHeader = []byte{0x04, 0x0b, 's', 't', 'r', 'e', 'a', 'm', 't', 'y', 'p', 'e', 'd'}

// nsStringMarker is the type encoding that precedes an NSString payload in a
// typedstream archive. The string's typedstream length follows immediately.
var nsStringMarker = []byte{0x01, 0x94, 0x84, 0x01, 0x2b}

// indexStringMarker finds the typedstream string marker 01 ?? 84 01 2b. The
// second byte is an object-reference index that varies between archives: a real
// Messages body used 0x95 where an earlier assumption fixed 0x94, so matching
// the marker literally made every real body decode to nothing.
func indexStringMarker(b []byte) int {
	for i := 0; i+len(nsStringMarker) <= len(b); i++ {
		if b[i] == 0x01 && b[i+2] == 0x84 && b[i+3] == 0x01 && b[i+4] == 0x2b {
			return i
		}
	}
	return -1
}

var nsStringClass = []byte("NSString")

// DecodeAttributedBody extracts the plain text from a macOS Messages
// attributedBody blob. A blob that is not a typedstream is treated as raw
// UTF-8 text, and a multi-segment (NSMutableAttributedString) body is
// concatenated in archive order.
func DecodeAttributedBody(blob []byte) string {
	if len(blob) == 0 {
		return ""
	}
	if !bytes.HasPrefix(blob, streamtypedHeader) {
		if utf8.Valid(blob) {
			return string(blob)
		}
		return ""
	}
	var out bytes.Buffer
	search := blob
	for {
		idx := indexStringMarker(search)
		if idx < 0 {
			break
		}
		rest := search[idx+len(nsStringMarker):]
		length, n := readTypedInt(rest)
		if n == 0 || length <= 0 || length > len(rest)-n {
			search = rest
			continue
		}
		segment := rest[n : n+length]
		if utf8.Valid(segment) {
			out.Write(segment)
		}
		search = rest[n+length:]
	}
	if out.Len() > 0 {
		return out.String()
	}
	if idx := bytes.Index(blob, nsStringClass); idx >= 0 {
		rest := blob[idx+len(nsStringClass):]
		if length, n := readTypedInt(rest); n > 0 && length > 0 && length <= len(rest)-n {
			if segment := rest[n : n+length]; utf8.Valid(segment) {
				return string(segment)
			}
		}
	}
	return ""
}

// readTypedInt decodes a typedstream variable-length integer. The first byte
// carries the width: values below 0x80 are literal; 0x81..0x84 announce one to
// four little-endian bytes that follow.
func readTypedInt(b []byte) (value int, width int) {
	if len(b) == 0 {
		return 0, 0
	}
	switch b[0] {
	case 0x81:
		if len(b) < 2 {
			return 0, 0
		}
		return int(b[1]), 2
	case 0x82:
		if len(b) < 3 {
			return 0, 0
		}
		return int(b[1]) | int(b[2])<<8, 3
	case 0x83:
		if len(b) < 4 {
			return 0, 0
		}
		return int(b[1]) | int(b[2])<<8 | int(b[3])<<16, 4
	case 0x84:
		if len(b) < 5 {
			return 0, 0
		}
		return int(b[1]) | int(b[2])<<8 | int(b[3])<<16 | int(b[4])<<24, 5
	default:
		if b[0] < 0x80 {
			return int(b[0]), 1
		}
		return 0, 0
	}
}

// EncodeAttributedBody builds a typedstream blob in the same shape macOS
// writes, for tests and fixtures.
func EncodeAttributedBody(text string) []byte {
	var buf bytes.Buffer
	buf.Write(streamtypedHeader)
	buf.Write([]byte{0x81, 0xe8, 0x03, 0x84, 0x01, 0x40, 0x84, 0x84, 0x84})
	buf.Write([]byte{0x19})
	buf.Write([]byte("NSMutableAttributedString"))
	buf.Write([]byte{0x00, 0x84, 0x84, 0x84, 0x08})
	buf.Write([]byte("NSObject"))
	buf.Write([]byte{0x00, 0x84, 0x84, 0x84, 0x08})
	buf.Write(nsStringClass)
	buf.Write(nsStringMarker)
	buf.Write(encodeTypedInt(len(text)))
	buf.WriteString(text)
	return buf.Bytes()
}

func encodeTypedInt(v int) []byte {
	switch {
	case v < 0x80:
		return []byte{byte(v)}
	case v <= 0xff:
		return []byte{0x81, byte(v)}
	case v <= 0xffff:
		return []byte{0x82, byte(v), byte(v >> 8)}
	default:
		return []byte{0x83, byte(v), byte(v >> 8), byte(v >> 16)}
	}
}
