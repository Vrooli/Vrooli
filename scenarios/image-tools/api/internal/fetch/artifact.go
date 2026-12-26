package fetch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/vrooli/binaryfetch"
)

// ArtifactKind adds format checks to binaryfetch's page rejection and size floor.
type ArtifactKind string

const (
	// ArtifactGeneric applies the page/size guards but no format-specific magic.
	ArtifactGeneric ArtifactKind = ""
	// ArtifactONNX is an ONNX model (protobuf; starts with the ir_version tag).
	ArtifactONNX ArtifactKind = "onnx"
	// ArtifactGGUF is a llama.cpp/stable-diffusion.cpp GGUF weight.
	ArtifactGGUF ArtifactKind = "gguf"
	// ArtifactSafetensors is a safetensors weight file.
	ArtifactSafetensors ArtifactKind = "safetensors"
	// ArtifactNCNNParam / ArtifactNCNNBin are the ncnn model pair (realesrgan).
	ArtifactNCNNParam ArtifactKind = "ncnn-param"
	ArtifactNCNNBin   ArtifactKind = "ncnn-bin"
	// ArtifactBinary is a standalone executable artifact.
	ArtifactBinary ArtifactKind = "binary"
	// ArtifactConfig is a pinned small text config (a YAML model architecture
	// file, or a JSON config.json / preprocessor_config.json), not a weight blob.
	// Its size floor is the declared min_bytes, or 128 bytes when none is declared.
	ArtifactConfig ArtifactKind = "config"
)

// Asset describes one direct download in the installation tree.
type Asset struct {
	// URL is the direct, resolvable artifact link (HF resolve/main/<file>, a
	// GitHub release-asset download URL, etc.).
	URL string `json:"url"`
	// Filename is the on-disk name the backend expects under the entry dir.
	Filename string `json:"filename"`
	// Kind drives artifact validation. Empty = generic binary.
	Kind ArtifactKind `json:"kind"`
	// SHA256, when set, is the upstream-published checksum and is enforced. When
	// empty the freshly computed hash is pinned AFTER artifact validation passes.
	SHA256 string `json:"sha256,omitempty"`
	// MinBytes, when >0, is a lower bound used to catch truncated/page downloads.
	MinBytes int64 `json:"min_bytes,omitempty"`
}

// ErrArtifactNotWeight identifies a mismatched artifact or invalid config.
var ErrArtifactNotWeight = errors.New("fetch: downloaded artifact is not a model weight")

// ValidateArtifact checks size, content and format. The installer verifies
// the full digest separately, using the hash from the download when available.
func ValidateArtifact(path string, a Asset) error {
	if a.Kind == ArtifactConfig {
		return validateConfigArtifact(path, a)
	}
	if err := binaryfetch.ValidateNotHTMLAndSized(path, a.Filename, a.MinBytes); err != nil {
		return err
	}

	head, err := binaryfetch.ReadHead(path, binaryfetch.SniffLen)
	if err != nil {
		return fmt.Errorf("fetch: read artifact head: %w", err)
	}
	if err := checkKindMagic(a.Kind, head); err != nil {
		return fmt.Errorf("%w: %q (%v)", ErrArtifactNotWeight, a.Filename, err)
	}
	return nil
}

func validateConfigArtifact(path string, a Asset) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("fetch: stat config: %w", err)
	}
	// A declared min_bytes is a catalog fact about this exact file and wins;
	// an undeclared one falls back to a floor that rejects empty or stub files.
	// Content checks below catch HTML and hub error payloads either way.
	minimum := a.MinBytes
	if minimum <= 0 {
		minimum = 128
	}
	if info.Size() < minimum {
		return fmt.Errorf("binaryfetch: downloaded config is smaller than expected: %q is %d bytes, need >= %d", a.Filename, info.Size(), minimum)
	}
	head, err := binaryfetch.ReadHead(path, binaryfetch.SniffLen)
	if err != nil {
		return fmt.Errorf("fetch: read config head: %w", err)
	}
	if _, html := binaryfetch.IsHTML(head); html {
		return fmt.Errorf("%w: %q is HTML, expected text config", ErrArtifactNotWeight, a.Filename)
	}
	if !utf8.Valid(head) {
		return fmt.Errorf("%w: %q is not UTF-8 text", ErrArtifactNotWeight, a.Filename)
	}
	trimmed := bytes.TrimLeft(head, " \n\r\t")
	if len(trimmed) == 0 || trimmed[0] == '<' {
		return fmt.Errorf("%w: %q is not the expected config text", ErrArtifactNotWeight, a.Filename)
	}
	// A JSON config is whatever the asset's name says it is. Sniffing the first
	// byte misreads plain-text companions (a BERT vocab.txt opens with "[PAD]").
	if strings.EqualFold(filepath.Ext(a.Filename), ".json") {
		return validateJSONConfig(path, a, info.Size())
	}
	return nil
}

// maxJSONConfigBytes bounds how much of a JSON config is read for validation.
// Real configs are kilobytes; anything far larger is not a config.
const maxJSONConfigBytes = 8 << 20

// validateJSONConfig accepts a JSON config only when the whole file parses and
// is not a hub error payload. A hub answering an expired or gated URL returns a
// small JSON object such as {"error":"..."}; that must never be pinned as a
// model's config.
func validateJSONConfig(path string, a Asset, size int64) error {
	if size > maxJSONConfigBytes {
		return fmt.Errorf("%w: %q is %d bytes, too large for a JSON config", ErrArtifactNotWeight, a.Filename, size)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("fetch: read config: %w", err)
	}
	if !json.Valid(body) {
		return fmt.Errorf("%w: %q is not valid JSON", ErrArtifactNotWeight, a.Filename)
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal(body, &obj) == nil && len(obj) <= 2 {
		if _, hasErr := obj["error"]; hasErr {
			return fmt.Errorf("%w: %q is a hub error response, not a config", ErrArtifactNotWeight, a.Filename)
		}
	}
	return nil
}

// checkKindMagic applies a lightweight format check for the kinds we can
// recognize cheaply. Unknown/generic kinds pass (the HTML + size guards already
// ran). The goal is to reject obvious non-weights, not to fully parse a model.
func checkKindMagic(kind ArtifactKind, head []byte) error {
	switch kind {
	case ArtifactONNX:
		// ONNX is a serialized ModelProto. Field 1 (ir_version, varint) is
		// effectively always present and first, so the file opens with tag 0x08.
		if len(head) == 0 || head[0] != 0x08 {
			return fmt.Errorf("not an ONNX protobuf (missing ir_version tag)")
		}
	case ArtifactGGUF:
		if !binaryfetch.HasPrefix(head, []byte("GGUF")) {
			return fmt.Errorf("missing GGUF magic")
		}
	case ArtifactSafetensors:
		// safetensors opens with an 8-byte little-endian header length followed
		// by a JSON object, so byte 8 is '{'. Cheap, robust enough to reject HTML.
		if len(head) < 9 || head[8] != '{' {
			return fmt.Errorf("missing safetensors JSON header")
		}
	case ArtifactGeneric, ArtifactBinary, ArtifactNCNNParam, ArtifactNCNNBin:
		// No cheap, reliable magic — the HTML + size guards are the protection.
	default:
		// Unknown kind: do not block (forward-compatible), guards already ran.
	}
	return nil
}
