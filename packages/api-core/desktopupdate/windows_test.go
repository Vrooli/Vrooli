package desktopupdate

import (
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"maps"
	"strings"
	"testing"
)

func TestWindowsInventoryHasSeparateDigestsAndElectronEncoding(t *testing.T) {
	raw := sha512.Sum512([]byte("fixture"))
	digest := fmt.Sprintf("%x", raw)
	b64 := base64.StdEncoding.EncodeToString(raw[:])
	for _, value := range []string{digest, "sha512:" + digest, b64, "sha512:" + b64, strings.TrimSuffix(b64, "==")} {
		if got, err := ElectronSHA512(value); err != nil || got != b64 {
			t.Fatal(got, err)
		}
	}
	for _, value := range []string{digest + "0", digest[:64], "sha256:" + digest, "\n" + digest, strings.Repeat("x", 128)} {
		if _, err := ElectronSHA512(value); err == nil {
			t.Fatal("invalid digest accepted", value)
		}
	}
	sha := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	record := WindowsPackage{TargetID: "win-x64", Version: "1.2.3", SourceCommit: strings.Repeat("a", 40), ObjectID: "fixture", SignerRef: "authenticode:" + strings.Repeat("B", 40),
		SignatureDigest: "sha512:" + digest, Installer: sha("a"), InstallerBytes: 128}
	inputs := map[string]string{"desktop.monetization": "null", "desktop.version": record.Version, "source.commit": record.SourceCommit, "signer_ref": record.SignerRef,
		"delivery.target_id": record.TargetID, "delivery.platform": "windows", "delivery.architecture": "x64", "delivery.format": "nsis",
		"windows.signature_digest": record.SignatureDigest, "windows.inventory_sha256": sha("1"), "windows.payload_sha256": sha("2"),
		"windows.executable_sha256": sha("3"), "windows.uninstaller_sha256": sha("4"), "windows.payload_files": "10", "windows.payload_bytes": "512"}
	bound, err := BindWindows(record, inputs)
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := bound.Inventory(digest)
	if err != nil || receipt.Download != "sha512:"+b64 || receipt.Payload != sha("2") || receipt.Installer != record.Installer {
		t.Fatal(receipt, err)
	}
	first, _ := bound.Digest()
	paid := maps.Clone(inputs)
	paid["desktop.monetization"] = `{"version":2,"bundle_key":"suite","app_key":"example","requires_entitlement":true}`
	licensed, err := BindWindows(record, paid)
	if err != nil {
		t.Fatal(err)
	}
	licensedID, err := licensed.Digest()
	if err != nil || licensedID == first || !licensed.Distribution.RequiresEntitlement {
		t.Fatal("entitlement lost from reviewed identity", err)
	}
	for _, invalid := range []string{"", "{}", `{"version":2,"bundle_key":"suite","app_key":"example"}`, `{"version":2,"bundle_key":"suite","app_key":"example","requires_entitlement":null}`, `{"version":2,"bundle_key":"suite","app_key":"example","requires_entitlement":true,"requires_entitlement":false}`} {
		paid["desktop.monetization"] = invalid
		if _, err := BindWindows(record, paid); err == nil {
			t.Fatal("ambiguous distribution accepted", invalid)
		}
	}
	bound.Payload = sha("e")
	second, _ := bound.Digest()
	if first == second {
		t.Fatal("payload substitution alias")
	}
	for key, value := range map[string]string{"delivery.target_id": "windows-x64", "desktop.version": "1.2.4", "windows.payload_sha256": sha("a"), "windows.payload_files": "01", "windows.payload_bytes": "99999999999", "windows.uninstaller_sha256": sha("3"), "signer_ref": "other"} {
		alt := maps.Clone(inputs)
		alt[key] = value
		if _, err := BindWindows(record, alt); err == nil {
			t.Fatal("unverified field accepted", key)
		}
	}
}
