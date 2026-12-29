// Package lab reads the local, owner-created disposable-lab marker. It grants
// nothing by itself: a worker must also be explicitly operate, native Windows
// amd64 and not a managed inventory connection.
package lab

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"

	"github.com/vrooli/api-core/nodereach/jobcase"
	"vrooli-bridge/agent/internal/platform"
)

const maxMarkerBytes = 4 << 10

type marker struct {
	SchemaVersion string `json:"schema_version"`
	Approved      bool   `json:"approved"`
}

// Approved reports whether stateDir holds the exact owner-only disposable-lab
// marker. Any link, oversized/unknown/duplicate content or false approval is
// refused. Removing the marker withdraws the local approval on the next check.
func Approved(stateDir string) bool {
	if stateDir == "" {
		return false
	}
	root, err := filepath.Abs(stateDir)
	if err != nil {
		return false
	}
	data, err := platform.ReadRegular(filepath.Join(root, jobcase.DisposableLabMarker), maxMarkerBytes)
	if err != nil || len(bytes.TrimSpace(data)) == 0 {
		return false
	}
	if !uniqueKeys(data) {
		return false
	}
	var parsed marker
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&parsed) != nil || parsed.SchemaVersion != jobcase.DisposableLabSchema || !parsed.Approved {
		return false
	}
	var extra any
	return decoder.Decode(&extra) == io.EOF
}

func uniqueKeys(data []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(data))
	keys := map[string]bool{}
	if !uniqueObject(decoder, keys) {
		return false
	}
	_, err := decoder.Token()
	return err == io.EOF && len(keys) == 2 && keys["schema_version"] && keys["approved"]
}

func uniqueObject(decoder *json.Decoder, keys map[string]bool) bool {
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return false
	}
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			return false
		}
		key, ok := keyToken.(string)
		if !ok || keys[key] {
			return false
		}
		keys[key] = true
		if !uniqueValue(decoder) {
			return false
		}
	}
	end, err := decoder.Token()
	return err == nil && end == json.Delim('}')
}

func uniqueValue(decoder *json.Decoder) bool {
	token, err := decoder.Token()
	if err != nil {
		return false
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return true
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return false
			}
			key, ok := keyToken.(string)
			if !ok || seen[key] {
				return false
			}
			seen[key] = true
			if !uniqueValue(decoder) {
				return false
			}
		}
		end, err := decoder.Token()
		return err == nil && end == json.Delim('}')
	case '[':
		for decoder.More() {
			if !uniqueValue(decoder) {
				return false
			}
		}
		end, err := decoder.Token()
		return err == nil && end == json.Delim(']')
	default:
		return false
	}
}
