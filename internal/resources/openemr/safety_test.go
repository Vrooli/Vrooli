package openemr

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTestArchive(t *testing.T, path string) []byte {
	t.Helper()
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "state", Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestValidateArchiveChecksGzipTrailerAfterTarEnd(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.tar.gz")
	archive := writeTestArchive(t, path)
	if err := validateArchive(path); err != nil {
		t.Fatalf("valid archive rejected: %v", err)
	}
	archive[len(archive)-8] ^= 0xff // corrupt the gzip CRC after tar's end marker
	if err := os.WriteFile(path, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateArchive(path); err == nil {
		t.Fatal("archive with corrupted gzip trailer was accepted")
	}
}

func TestVerifySnapshotFixtures(t *testing.T) {
	archiveFor := func(t *testing.T, name string) []byte {
		t.Helper()
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	writeFixture := func(t *testing.T, id, entry string, corruptTrailer, wrongOwner bool) (*Owner, string) {
		t.Helper()
		o, _, _ := fixtureOwner(t)
		p, err := o.paths(id)
		if err != nil {
			t.Fatal(err)
		}
		snap := filepath.Join(p.Snapshots, "fixture")
		if err = os.MkdirAll(snap, 0o700); err != nil {
			t.Fatal(err)
		}
		data := archiveFor(t, entry)
		if corruptTrailer {
			data[len(data)-8] ^= 0xff
		}
		if err = os.WriteFile(filepath.Join(snap, "database.tar.gz"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		site := archiveFor(t, "site")
		if err = os.WriteFile(filepath.Join(snap, "site.tar.gz"), site, 0o600); err != nil {
			t.Fatal(err)
		}
		dbHash, siteHash := sha256.Sum256(data), sha256.Sum256(site)
		manifest := snapshotManifest{Schema: 1, InstanceID: id, Version: "8.5.0", DatabaseArchive: "database.tar.gz", SiteArchive: "site.tar.gz", DatabaseSHA256: hex.EncodeToString(dbHash[:]), SiteSHA256: hex.EncodeToString(siteHash[:])}
		if wrongOwner {
			manifest.InstanceID = "different-instance"
		}
		b, err := json.Marshal(manifest)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(snap, "manifest.json"), b, 0o600); err != nil {
			t.Fatal(err)
		}
		return o, snap
	}

	t.Run("valid fixture", func(t *testing.T) {
		o, snap := writeFixture(t, "fixture", "state", false, false)
		if got, err := o.VerifySnapshot("fixture", snap); err != nil || got.Status != "snapshot-verified" {
			t.Fatalf("verify = %+v, %v", got, err)
		}
	})
	t.Run("corrupt gzip trailer", func(t *testing.T) {
		o, snap := writeFixture(t, "fixture", "state", true, false)
		if _, err := o.VerifySnapshot("fixture", snap); err == nil {
			t.Fatal("corrupt trailer accepted")
		}
	})
	t.Run("unsafe archive path", func(t *testing.T) {
		o, snap := writeFixture(t, "fixture", "../escape", false, false)
		if _, err := o.VerifySnapshot("fixture", snap); err == nil {
			t.Fatal("unsafe archive path accepted")
		}
	})
	t.Run("wrong instance owner", func(t *testing.T) {
		o, snap := writeFixture(t, "fixture", "state", false, true)
		if _, err := o.VerifySnapshot("fixture", snap); err == nil {
			t.Fatal("wrong-owner manifest accepted")
		}
	})
	t.Run("invalid manifest schema", func(t *testing.T) {
		o, snap := writeFixture(t, "fixture", "state", false, false)
		path := filepath.Join(snap, "manifest.json")
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var m snapshotManifest
		if err = json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		m.Schema = 99
		b, _ = json.Marshal(m)
		if err = os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := o.VerifySnapshot("fixture", snap); err == nil {
			t.Fatal("invalid manifest schema accepted")
		}
	})
}
