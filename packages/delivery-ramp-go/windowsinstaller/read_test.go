package windowsinstaller

import (
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestReadPayloadStreamsAllBytesAfterPartialInspection(t *testing.T) {
	entries := []payloadEntry{{name: "asset", size: 2}, {name: "sub/page", size: 4}}
	var first string
	observed, err := readPayload(t.Context(), entries, strings.NewReader("MZtext"), func(_ string, _ int64, content io.Reader) error {
		var one [1]byte
		if _, err := io.ReadFull(content, one[:]); err != nil {
			return err
		}
		first += string(one[:])
		return nil
	})
	if err != nil || first != "Mt" || len(observed) != 2 || observed["sub/page"].SHA256 != fmt.Sprintf("%x", sha256.Sum256([]byte("text"))) {
		t.Fatal("incomplete stream", observed, err)
	}
	for _, input := range []string{"MZ", "MZtex", "MZtext!"} {
		if _, err := readPayload(t.Context(), entries, strings.NewReader(input), nil); err == nil {
			t.Fatal("accepted incomplete or extra bytes", input)
		}
	}
}

func TestArchiveListRejectsAmbiguousAndUnsafeNames(t *testing.T) {
	const valid = "Path = file\r\nSize = 2\r\nAttributes = A\r\nEncrypted = -"
	if entries, err := parseArchiveList(valid); err != nil || len(entries) != 1 || entries[0].name != "file" {
		t.Fatal("valid inventory", err)
	}
	for _, invalid := range []string{valid + "\n\n" + strings.Replace(valid, "file", "FILE", 1), strings.Replace(valid, "file", "../x", 1), valid + "\nHard Link = file", valid + "\nSymbolic Link = file", valid + "\nSize = 2", strings.Replace(valid, "A", "D", 1), strings.Replace(valid, " = -", " = +", 1)} {
		if _, err := parseArchiveList(invalid); err == nil {
			t.Fatal("accepted malformed archive inventory", invalid)
		}
	}
}

func TestRemovalInventoryRejectsLateArchiveChanges(t *testing.T) {
	sha := strings.Repeat("a", 64)
	plain := "D\t3\t.\r\nD\t1\tresources\r\nD\t0\tspare\r\n" + sha + "\t2\tapp.exe\r\nEND\r\n"
	var raw []byte
	for _, r := range []byte(plain) {
		raw = append(raw, r, 0)
	}
	payload := Payload{"app.exe": {SHA256: sha, Bytes: 2}, RemovalInventory: {SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: int64(len(raw))}}
	folders := []string{"spare", "resources"}
	if err := checkRemovalInventory(payload, folders); err == nil {
		t.Fatal("wrong root count accepted")
	}
	raw[4] = '4'
	payload[RemovalInventory] = PayloadFile{SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: int64(len(raw))}
	if err := checkRemovalInventory(payload, folders); err != nil {
		t.Fatal(err)
	}
	payload["resources/elevate.exe"] = payload["app.exe"]
	if err := checkRemovalInventory(payload, folders); err == nil {
		t.Fatal("helper injected after signing accepted")
	}
	delete(payload, "resources/elevate.exe")
	if err := checkRemovalInventory(payload, []string{"resources"}); err == nil {
		t.Fatal("missing empty directory accepted")
	}
}
