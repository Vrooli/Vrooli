package chatdb

import (
	"bytes"
	"database/sql"
	"strings"
	"testing"
	"time"
)

func TestDecodeAttributedBodyRoundTrip(t *testing.T) {
	texts := []string{
		"Your verification code is 482913. Do not share it.",
		"short",
		strings.Repeat("x", 300),
		"Unicode ✓ code 482913",
	}
	for _, text := range texts {
		blob := EncodeAttributedBody(text)
		if got := DecodeAttributedBody(blob); got != text {
			t.Fatalf("round trip mismatch:\n got %q\nwant %q", got, text)
		}
	}
}

func TestDecodeAttributedBodyVariableObjectReference(t *testing.T) {
	// macOS writes the string marker as 01 ?? 84 01 2b, where ?? is an object
	// reference index that varies per archive. A real SMS body used 0x95; the
	// decoder matched the marker literally (0x94), so every real body decoded to
	// nothing while the round-trip fixture (which used 0x94) kept passing.
	text := "Your verification code is 482913"
	blob := EncodeAttributedBody(text)
	patched := bytes.Replace(blob, []byte{0x01, 0x94, 0x84, 0x01, 0x2b}, []byte{0x01, 0x95, 0x84, 0x01, 0x2b}, 1)
	if bytes.Equal(patched, blob) {
		t.Fatal("fixture did not contain the literal marker to patch")
	}
	if got := DecodeAttributedBody(patched); got != text {
		t.Fatalf("variable object-reference marker: got %q want %q", got, text)
	}
}

func TestDecodeAttributedBodyHandlesMultiSegment(t *testing.T) {
	first := EncodeAttributedBody("Your code is ")
	second := EncodeAttributedBody("482913")
	merged := append(append([]byte{}, first...), second[len(streamtypedHeader):]...)
	if got := DecodeAttributedBody(merged); !strings.Contains(got, "482913") {
		t.Fatalf("multi-segment decode lost the code: %q", got)
	}
}

func TestDecodeAttributedBodyFallbacks(t *testing.T) {
	if got := DecodeAttributedBody(nil); got != "" {
		t.Fatalf("empty blob: %q", got)
	}
	if got := DecodeAttributedBody([]byte("plain text body")); got != "plain text body" {
		t.Fatalf("raw utf-8 fallback: %q", got)
	}
	if got := DecodeAttributedBody([]byte{0x04, 0x0b, 's', 't', 'r', 'e', 'a', 'm', 't', 'y', 'p', 'e', 'd', 0xff, 0xfe}); got != "" {
		t.Fatalf("garbage typedstream: %q", got)
	}
	// The real trap: a blob whose plain text column is NULL but whose
	// attributedBody carries the body must decode, not return nothing.
	blob := EncodeAttributedBody("Your Google verification code is 482913")
	if !bytes.Contains(blob, []byte("streamtyped")) {
		t.Fatal("fixture is not a typedstream blob")
	}
	if DecodeAttributedBody(blob) == "" {
		t.Fatal("attributedBody-only row decoded to empty text")
	}
}

func TestReadTypedInt(t *testing.T) {
	cases := []struct {
		in    []byte
		value int
		width int
	}{
		{[]byte{0x05}, 5, 1},
		{[]byte{0x81, 0xff}, 255, 2},
		{[]byte{0x82, 0x00, 0x01}, 256, 3},
		{[]byte{}, 0, 0},
		{[]byte{0x90}, 0, 0},
	}
	for _, tc := range cases {
		value, width := readTypedInt(tc.in)
		if value != tc.value || width != tc.width {
			t.Errorf("readTypedInt(%v) = (%d,%d), want (%d,%d)", tc.in, value, width, tc.value, tc.width)
		}
	}
}

func TestCocoaToUnixMS(t *testing.T) {
	want := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).UnixMilli()
	cocoaSeconds := (want - cocoaEpochOffsetMS) / 1000
	if got := cocoaToUnixMS(cocoaSeconds); got != want {
		t.Fatalf("seconds conversion: got %d want %d", got, want)
	}
	if got := cocoaToUnixMS(cocoaSeconds * 1_000_000_000); got != want {
		t.Fatalf("nanoseconds conversion: got %d want %d", got, want)
	}
	if got := cocoaToUnixMS(0); got != 0 {
		t.Fatalf("zero date should stay zero: %d", got)
	}
}

func TestDiagnoseRequiresDarwin(t *testing.T) {
	// On any non-darwin host the reader reports itself unavailable with a
	// clear reason rather than failing.
	d := Reader{}.Diagnose(t.Context())
	if d.ReaderAvailable {
		t.Skip("running on darwin; the non-darwin path is not exercised here")
	}
	if d.Detail == "" {
		t.Fatal("unavailable reader must explain why")
	}
}

// newFixtureChatDB builds the slice of chat.db the self-number derivation reads:
// a handle table and a message table carrying only identity, direction, and
// date (never a body).
func newFixtureChatDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	stmts := []string{
		`CREATE TABLE handle (ROWID INTEGER PRIMARY KEY, id TEXT)`,
		`CREATE TABLE message (ROWID INTEGER PRIMARY KEY, handle_id INTEGER, is_from_me INTEGER, date INTEGER)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("fixture schema: %v", err)
		}
	}
	return db
}

func insertFixtureRow(t *testing.T, db *sql.DB, handle string, fromMe bool, date int64) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO handle (id) VALUES (?)`, handle); err != nil {
		t.Fatalf("insert handle: %v", err)
	}
	var handleID int64
	if err := db.QueryRow(`SELECT ROWID FROM handle WHERE id = ? ORDER BY ROWID DESC LIMIT 1`, handle).Scan(&handleID); err != nil {
		t.Fatalf("read handle rowid: %v", err)
	}
	direction := 0
	if fromMe {
		direction = 1
	}
	if _, err := db.Exec(`INSERT INTO message (handle_id, is_from_me, date) VALUES (?, ?, ?)`, handleID, direction, date); err != nil {
		t.Fatalf("insert message: %v", err)
	}
}

func TestSelfNumberFindsTheTextToSelf(t *testing.T) {
	db := newFixtureChatDB(t)
	// A normal conversation: the operator texts a friend, the friend replies at
	// a different date. This handle appears on both sides but never at the same
	// date, so it is NOT the self number.
	insertFixtureRow(t, db, "+18563621683", true, 3000)
	insertFixtureRow(t, db, "+18563621683", false, 4000)
	// A text-to-self: the same handle is both recipient and sender at the same
	// date. That is the reliable self signal.
	insertFixtureRow(t, db, "+16095796202", true, 820421499277882624)
	insertFixtureRow(t, db, "+16095796202", false, 820421499277882624)
	// Another normal conversation.
	insertFixtureRow(t, db, "+18622484924", false, 5000)

	if got := selfNumber(t.Context(), db); got != "+16095796202" {
		t.Fatalf("selfNumber = %q, want +16095796202", got)
	}
}

func TestSelfNumberPrefersAPhoneHandle(t *testing.T) {
	db := newFixtureChatDB(t)
	// An email self-message must not mask the device's number.
	insertFixtureRow(t, db, "operator@example.com", true, 9000)
	insertFixtureRow(t, db, "operator@example.com", false, 9000)
	insertFixtureRow(t, db, "+16095796202", true, 1000)
	insertFixtureRow(t, db, "+16095796202", false, 1000)

	if got := selfNumber(t.Context(), db); got != "+16095796202" {
		t.Fatalf("selfNumber = %q, want the phone handle", got)
	}
}

func TestSelfNumberFallsBackAndNeverFails(t *testing.T) {
	// No text-to-self at all: no self number, and no error.
	db := newFixtureChatDB(t)
	insertFixtureRow(t, db, "+18622484924", false, 5000)
	insertFixtureRow(t, db, "+18563621683", true, 6000)
	if got := selfNumber(t.Context(), db); got != "" {
		t.Fatalf("expected no self number, got %q", got)
	}

	// A database with no chat.db tables must degrade to "" rather than panic or
	// error: the diagnosis must never fail because the number was not found.
	empty, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if got := selfNumber(t.Context(), empty); got != "" {
		t.Fatalf("missing tables should yield no self number, got %q", got)
	}
}

func TestLooksLikePhoneNumber(t *testing.T) {
	cases := map[string]bool{
		"+16095796202":     true,
		"6095796202":       true,
		"22395":            false,
		"operator@x.com":   false,
		"+":                false,
		"":                 false,
		"+1 (609) 579-620": false,
	}
	for in, want := range cases {
		if got := looksLikePhoneNumber(in); got != want {
			t.Errorf("looksLikePhoneNumber(%q) = %t, want %t", in, got, want)
		}
	}
}
