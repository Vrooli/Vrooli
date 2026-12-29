package packageinspection

import (
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/packages/delivery-ramp-go/windowsinstaller"
)

func TestInspectionRequiresExactAdmissionAndMaterializedDescriptor(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "scenarios", "field-notes", ".vrooli")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	decl := []string{"test-genie", "inspect-package", "--service", "api=api-binary", "--service", "ui=ui-bundle", "--output", "{output_dir}"}
	raw, err := json.Marshal(map[string]any{"scenario": "field-notes", "evidenceProducers": map[string]any{Producer: map[string]any{"argv": decl, "workingDirectory": "."}}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "test-genie.json")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
	expanded := slices.Clone(decl)
	expanded[len(expanded)-1] = "/dev/shm/tg-output"
	if err := CheckDeclaration(decl); err != nil {
		t.Fatal(err)
	}
	if err := CheckSource(root, "field-notes", digest, expanded); err != nil {
		t.Fatal(err)
	}
	for _, argv := range [][]string{
		{"sh", "-c", "cp launch.json {output_dir}/desktop-package.json"},
		{"test-genie", "inspect-package", "--output", "{output_dir}"},
		{"test-genie", "inspect-package", "--service", "api=api-binary", "--service", "api=ui-bundle", "--output", "{output_dir}"},
		{"test-genie", "inspect-package", "--service", "api=api-binary", "--output", ".."},
		{"test-genie", "inspect-package", "--service", "../api=api-binary", "--output", "{output_dir}"},
		expanded,
	} {
		if CheckDeclaration(argv) == nil {
			t.Errorf("admitted unbound producer %v", argv)
		}
	}
	expanded[3] = "api=ui-bundle"
	if CheckSource(root, "field-notes", digest, expanded) == nil {
		t.Fatal("changed command admitted")
	}
	expanded[3] = decl[3]
	if err := os.WriteFile(file, append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	if CheckSource(root, "field-notes", digest, expanded) == nil {
		t.Fatal("changed source admitted")
	}
}

func TestBundleRequiresEveryDeclaredServiceAndX64LaunchBinaries(t *testing.T) {
	const raw = `{"target":"desktop","app":{"scenario":"field-notes","name":"Field Notes","version":"1.2.3"},"services":[{"id":"api","type":"api-binary","binaries":{"win-x64":{"path":"bin/api.exe"}}},{"id":"ui","type":"ui-bundle","binaries":{"win-x64":{"path":"ui/index.html"}}}]}`
	required := map[string]string{"api": "api-binary", "ui": "ui-bundle"}
	validate := func(data, omit, x86 string) error {
		b := bundle{}
		payload := windowsinstaller.Payload{}
		for _, name := range []string{"Field Notes.exe", bundleRoot + "runtime/win-x64/runtime.exe", bundleRoot + "bin/api.exe", bundleRoot + "ui/index.html", "resources/app.asar", bundleRoot + "bundle.json"} {
			if name == omit {
				continue
			}
			body := []byte("fixture")
			if strings.HasSuffix(name, ".exe") {
				body = make([]byte, 256)
				copy(body, "MZ")
				binary.LittleEndian.PutUint32(body[60:], 128)
				copy(body[128:], "PE\x00\x00")
				machine := uint16(pe.IMAGE_FILE_MACHINE_AMD64)
				if name == x86 {
					machine = pe.IMAGE_FILE_MACHINE_I386
				}
				binary.LittleEndian.PutUint16(body[132:], machine)
			}
			if name == bundleRoot+"bundle.json" {
				body = []byte(data)
			}
			if err := b.observe(name, int64(len(body)), bytes.NewReader(body)); err != nil {
				return err
			}
			payload[name] = windowsinstaller.PayloadFile{Bytes: int64(len(body)), SHA256: fmt.Sprintf("%x", sha256.Sum256(body))}
		}
		return b.validate(payload, "field-notes", "Field Notes", required)
	}
	if err := validate(raw, "", ""); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Field Notes.exe", bundleRoot + "runtime/win-x64/runtime.exe", bundleRoot + "bin/api.exe", bundleRoot + "ui/index.html", "resources/app.asar", bundleRoot + "bundle.json"} {
		if validate(raw, name, "") == nil {
			t.Errorf("missing file admitted %s", name)
		}
		if strings.HasSuffix(name, ".exe") && validate(raw, "", name) == nil {
			t.Errorf("wrong machine admitted %s", name)
		}
	}
	for _, pair := range [][2]string{{"field-notes", "other"}, {"Field Notes", "Different Product"}, {"desktop", "cloud"}, {"ui-bundle", "unrelated"}, {"ui/index.html", "../index.html"}, {"win-x64", "win-arm64"}, {`"id":"ui"`, `"id":"api"`}} {
		if validate(strings.ReplaceAll(raw, pair[0], pair[1]), "", "") == nil {
			t.Errorf("manifest mismatch admitted %v", pair)
		}
	}
	var malformed bundle
	if malformed.observe("x.exe", 12, strings.NewReader("invalid")) == nil {
		t.Fatal("invalid executable header")
	}
	if malformed.observe(bundleRoot+"bundle.json", 5<<20, strings.NewReader(raw)) == nil {
		t.Fatal("unbounded manifest")
	}
}
