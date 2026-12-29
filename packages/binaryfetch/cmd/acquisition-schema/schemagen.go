package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/vrooli/binaryfetch"
)

// AcquisitionSchemaPath is the committed generated fragment consumed by tool
// and resource schemas.
const AcquisitionSchemaPath = ".vrooli/schemas/acquisition.schema.json"

// AcquisitionSchema returns the JSON Schema generated for Acquisition. Keep
// this generator coupled to the owning Go types: consumers do not maintain a
// second hand-written field list.
func AcquisitionSchema() map[string]any {
	return map[string]any{
		"$schema":              "https://json-schema.org/draft/2020-12/schema",
		"$id":                  "acquisition.schema.json",
		"title":                "Declared artifact acquisition",
		"type":                 "object",
		"required":             []string{"kind", "targets"},
		"additionalProperties": false,
		"properties": map[string]any{
			"kind":    map[string]any{"type": "string", "enum": []string{"url", "oci-image", "none", "composed", "npm"}},
			"license": map[string]any{"type": "string"},
			"targets": map[string]any{
				"type": "array", "minItems": 1,
				"items": map[string]any{
					"type": "object", "additionalProperties": false,
					"properties": map[string]any{
						"when": map[string]any{
							"type":                 "object",
							"additionalProperties": map[string]any{"type": "string"},
							"propertyNames":        map[string]any{"enum": knownFactNames()},
						},
						"auth":               map[string]any{"type": "object", "additionalProperties": false, "required": []string{"scheme", "logical_id", "field"}, "properties": map[string]any{"scheme": map[string]any{"const": "bearer"}, "logical_id": map[string]any{"type": "string", "minLength": 1}, "field": map[string]any{"type": "string", "minLength": 1}}},
						"kind":               map[string]any{"type": "string", "enum": []string{"url", "oci-image", "none", "composed", "npm"}},
						"url":                map[string]any{"type": "string", "format": "uri"},
						"image":              map[string]any{"type": "string"},
						"sha256":             map[string]any{"type": "string", "pattern": "^[a-fA-F0-9]{64}$"},
						"download_bytes":     map[string]any{"type": "integer", "minimum": 1, "description": "Exact downloaded representation size in bytes, including an archive when present; used for bounded staging and capacity admission."},
						"max_expanded_bytes": map[string]any{"type": "integer", "minimum": 1, "description": "Maximum total expanded bytes for a bounded URL archive. Requires download_bytes and max_entries."},
						"max_entries":        map[string]any{"type": "integer", "minimum": 1, "description": "Maximum archive entries for a bounded URL archive. Requires download_bytes and max_expanded_bytes."},
						"artifact_sha256":    map[string]any{"type": "string", "pattern": "^[a-fA-F0-9]{64}$"},
						"archive":            map[string]any{"type": "string", "enum": []string{"tar.gz", "tar.bz2", "tar.zst", "tar.xz", "zip", "zstd-file", "none"}},
						"layout":             map[string]any{"type": "string", "enum": []string{"file", "dir"}},
						"bin_path":           map[string]any{"type": "string"},
						"mode":               map[string]any{"type": "string", "pattern": "^0[0-7]{3}$"},
						"executable":         map[string]any{"type": "string", "pattern": "^[A-Za-z0-9._-]+$"},
						"package":            map[string]any{"type": "string", "minLength": 1},
						"version":            map[string]any{"type": "string", "minLength": 1},
						"channel":            map[string]any{"type": "string", "minLength": 1, "pattern": "^[A-Za-z0-9][A-Za-z0-9._-]*$"},
						"runtime_env":        map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
						"unsupported":        map[string]any{"type": "string", "minLength": 1},
						"compose": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object", "additionalProperties": false,
								"required": []string{"role", "kind", "dest"},
								"properties": map[string]any{
									"role":               map[string]any{"type": "string"},
									"kind":               map[string]any{"type": "string", "enum": []string{"url", "python-wheels", "local"}},
									"dest":               map[string]any{"type": "string"},
									"source":             map[string]any{"type": "string"},
									"url":                map[string]any{"type": "string", "format": "uri"},
									"sha256":             map[string]any{"type": "string", "pattern": "^[a-fA-F0-9]{64}$"},
									"archive":            map[string]any{"enum": []string{"tar.gz", "tar.bz2", "tar.zst", "tar.xz", "zip"}, "type": "string"},
									"download_bytes":     map[string]any{"type": "integer", "minimum": 1, "description": "Exact compressed representation size for bounded URL compose inputs."},
									"max_expanded_bytes": map[string]any{"type": "integer", "minimum": 1, "description": "Maximum expanded bytes for a bounded URL compose input; requires download_bytes and max_entries."},
									"max_entries":        map[string]any{"type": "integer", "minimum": 1, "description": "Maximum entries for a bounded URL compose input; requires download_bytes and max_expanded_bytes."},
									"bin_path":           map[string]any{"type": "string"},
									"mode":               map[string]any{"type": "string", "pattern": "^0[0-7]{3}$"},
									"lockfile":           map[string]any{"type": "string"},
									"index_url":          map[string]any{"type": "string", "format": "uri"},
									"extra_index_url":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "format": "uri"}},
									"module_only":        map[string]any{"type": "boolean"},
									"allow_sdists":       map[string]any{"type": "boolean"},
									"wheels": map[string]any{
										"type":        "array",
										"description": "Complete digest-pinned wheel catalog used by the python-wheels compose step. The executor does not resolve these packages from an index.",
										"items":       wheelSchema(),
									},
								},
							},
						},
					},
				},
			},
			"provenance": map[string]any{
				"type": "object", "additionalProperties": false,
				"required": []string{"kind"},
				"properties": map[string]any{
					"kind":                   map[string]any{"type": "string", "enum": []string{"none", "gpg-checksums"}},
					"key_url":                map[string]any{"type": "string", "format": "uri"},
					"checksum_manifest_url":  map[string]any{"type": "string", "format": "uri"},
					"checksum_signature_url": map[string]any{"type": "string", "format": "uri"},
					"fingerprint":            map[string]any{"type": "string"},
				},
			},
		},
	}
}

// wheelSchema takes its fields from the Go type: every one is required, a
// string or a positive integer. Only what a type cannot say is written here.
func wheelSchema() map[string]any {
	patterns := map[string]map[string]any{
		"url":    {"format": "uri", "pattern": `^https://[^/@?#]+(?:/[^#]*)?(?:\?[^#]*)?$`},
		"sha256": {"pattern": "^[a-fA-F0-9]{64}$"},
	}
	properties := map[string]any{}
	var required []string
	for _, field := range reflect.VisibleFields(reflect.TypeFor[binaryfetch.WheelArtifact]()) {
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		property := map[string]any{"type": "string"}
		if field.Type.Kind() == reflect.Int64 {
			property = map[string]any{"type": "integer", "minimum": 1}
		}
		maps.Copy(property, patterns[name])
		properties[name] = property
		required = append(required, name)
	}
	return map[string]any{"type": "object", "additionalProperties": false, "required": required, "properties": properties}
}

func knownFactNames() []string {
	names := make([]string, 0, len(binaryfetch.KnownFactNames))
	for name := range binaryfetch.KnownFactNames {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// RenderAcquisitionSchema is deterministic so drift is detected by a byte
// comparison rather than by a tolerant parser.
func RenderAcquisitionSchema() ([]byte, error) {
	data, err := json.MarshalIndent(AcquisitionSchema(), "", "  ")
	if err != nil {
		return nil, fmt.Errorf("render acquisition schema: %w", err)
	}
	return append(data, '\n'), nil
}

// SyncAcquisitionSchema writes the generated fragment beneath root.
func SyncAcquisitionSchema(root string) error {
	data, err := RenderAcquisitionSchema()
	if err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(AcquisitionSchemaPath))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create acquisition schema directory: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write acquisition schema: %w", err)
	}
	return nil
}

// ValidateAcquisitionSchema fails when the committed generated fragment does
// not exactly match the owning Go contract.
func ValidateAcquisitionSchema(root string) error {
	want, err := RenderAcquisitionSchema()
	if err != nil {
		return err
	}
	path := filepath.Join(root, filepath.FromSlash(AcquisitionSchemaPath))
	got, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read acquisition schema %s: %w", path, err)
	}
	if !bytes.Equal(got, want) {
		return fmt.Errorf("acquisition schema is stale at %s; regenerate it with the acquisition-schema command", path)
	}
	return nil
}
