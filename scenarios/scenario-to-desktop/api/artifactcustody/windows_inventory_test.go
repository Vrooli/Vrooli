package artifactcustody

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

func TestPayloadReceiptUsesAllRegularFilesAndExactLogicalNames(t *testing.T) {
	hex := strings.Repeat("a", 64)
	files := WindowsPayload{"z.txt": {Bytes: 9, SHA256: hex}, "A/app.exe": {Bytes: 7, SHA256: hex}, "é": {Bytes: 0, SHA256: hex}}
	digest, n, err := files.Receipt()
	want := fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(hex+"\t7\tA/app.exe\n"+hex+"\t9\tz.txt\n"+hex+"\t0\té\n")))
	if err != nil || n != 16 || digest != want {
		t.Fatalf("unexpected payload identity %s %d %v", digest, n, err)
	}
	for _, name := range []string{"A/APP.exe", "../x", "name:ads", "a\tb", "file. ", "folder/CON.txt", "A\\app.exe", "NUL", "dir/PRN", ".", "a/./b"} {
		files[name] = PayloadFile{Bytes: 1, SHA256: hex}
		if _, _, err := files.Receipt(); err == nil {
			t.Fatalf("ambiguous name accepted %q", name)
		}
		delete(files, name)
	}
}
