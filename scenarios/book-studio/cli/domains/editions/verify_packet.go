package editions

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"unicode/utf8"

	"github.com/vrooli/cli-core/cliapp"
)

type packetManifest struct {
	Edition string            `json:"edition_id"`
	Files   map[string]string `json:"files_sha256"`
}

func verifyPacket(ctx cliapp.RunContext) error {
	identity := ctx.Positional("edition")
	if !editionID.MatchString(identity) {
		return fmt.Errorf("edition must be an exact 64-character hexadecimal ID")
	}
	file, err := os.Open(ctx.Positional("archive"))
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if expected := ctx.Flag("sha256"); expected != "" {
		if !editionID.MatchString(expected) {
			return fmt.Errorf("expected ZIP SHA-256 must have 64 hexadecimal characters")
		}
		hash := sha256.New()
		if _, err := io.Copy(hash, io.NewSectionReader(file, 0, info.Size())); err != nil {
			return err
		}
		if fmt.Sprintf("%x", hash.Sum(nil)) != expected {
			return fmt.Errorf("publisher ZIP SHA-256 differs from the trusted receipt")
		}
	}
	archive, err := zip.NewReader(file, info.Size())
	if err != nil {
		return err
	}

	expected := []string{"print-interior.pdf", "publisher.epub", "listing-draft.md", "epubcheck.txt"}
	members := make(map[string]*zip.File, len(archive.File))
	for _, member := range archive.File {
		if _, exists := members[member.Name]; exists {
			return fmt.Errorf("duplicate publisher packet member %q", member.Name)
		}
		members[member.Name] = member
	}
	bindings := []struct{ artifact, receipt, interiorKey, artifactKey string }{
		{"print-cover.pdf", "press-cover-receipt.json", "interior_sha256", "wrap_sha256"},
		{"reader-sample.pdf", "reader-sample-receipt.json", "source_sha256", "sample_sha256"},
	}
	for _, binding := range bindings {
		artifact, receipt := members[binding.artifact], members[binding.receipt]
		if artifact != nil || receipt != nil {
			if artifact == nil || receipt == nil {
				return fmt.Errorf("publisher packet must include both %s and %s", binding.artifact, binding.receipt)
			}
			expected = append(expected, binding.artifact, binding.receipt)
		}
	}
	if len(archive.File) != len(expected)+1 {
		return fmt.Errorf("publisher packet has unexpected member count")
	}
	manifest, err := readPacketManifest(members["manifest.json"])
	if err != nil {
		return err
	}
	if manifest.Edition != identity || len(manifest.Files) != len(expected) {
		return fmt.Errorf("publisher packet manifest does not match the expected edition")
	}
	for _, name := range expected {
		member, digest := members[name], manifest.Files[name]
		if member == nil || !editionID.MatchString(digest) {
			return fmt.Errorf("missing publisher packet member or hash for %s", name)
		}
		if err := verifyPacketMember(member, digest); err != nil {
			return err
		}
	}
	for _, binding := range bindings {
		if member := members[binding.receipt]; member != nil {
			var fields map[string]json.RawMessage
			if err := readPacketJSON(member, &fields); err != nil {
				return err
			}
			var interior, artifact string
			if json.Unmarshal(fields[binding.interiorKey], &interior) != nil ||
				json.Unmarshal(fields[binding.artifactKey], &artifact) != nil ||
				interior != manifest.Files["print-interior.pdf"] || artifact != manifest.Files[binding.artifact] {
				return fmt.Errorf("%s does not bind the packet's print interior and %s", binding.receipt, binding.artifact)
			}
		}
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), manifest)
	}
	return ctx.RenderList(cliapp.ListReport{
		Summary: []string{fmt.Sprintf("Verified %d files in publisher packet %s", len(expected), identity)},
		Results: expected, ListShaped: true, ResultCount: len(expected),
	})
}

func readPacketManifest(member *zip.File) (packetManifest, error) {
	var manifest packetManifest
	err := readPacketJSON(member, &manifest)
	return manifest, err
}

func readPacketJSON(member *zip.File, value any) error {
	const maxBytes = 8192
	if member == nil || member.UncompressedSize64 > maxBytes {
		return fmt.Errorf("missing or oversized publisher packet metadata")
	}
	stream, err := member.Open()
	if err != nil {
		return err
	}
	defer stream.Close()
	data, err := io.ReadAll(io.LimitReader(stream, maxBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxBytes {
		return fmt.Errorf("oversized publisher packet metadata")
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("%s is not valid UTF-8 JSON", member.Name)
	}
	return json.Unmarshal(data, value)
}

func verifyPacketMember(member *zip.File, expected string) error {
	stream, err := member.Open()
	if err != nil {
		return err
	}
	defer stream.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, stream); err != nil {
		return err
	}
	if actual := fmt.Sprintf("%x", hash.Sum(nil)); actual != expected {
		return fmt.Errorf("publisher packet SHA-256 mismatch for %s", member.Name)
	}
	return nil
}
