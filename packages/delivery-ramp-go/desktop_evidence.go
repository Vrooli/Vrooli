package deliveryramp

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// PublisherNotice binds the publisher's explicit declaration and its complete
// scenario-local LICENSE at the selected commit. It does not decide the
// license, infer terms from a label, or certify that the text is sufficient.
func PublisherNotice(declared string, content []byte) (map[string]string, error) {
	if !validDeclaration(declared) || len(content) > 1<<20 || !utf8.Valid(content) || strings.ContainsRune(string(content), 0) ||
		!noticeHasBody(declared, string(content)) {
		return nil, errors.New("desktop release requires an explicit service license and the publisher's full scenario LICENSE notice")
	}
	return map[string]string{"desktop.license": declared, "desktop.notice_sha256": fmt.Sprintf("sha256:%x", sha256.Sum256(content))}, nil
}

// Ignore headings and SPDX identifiers when checking for a body. Keep the
// digest over the original bytes, including line endings and any UTF-8 BOM.
func noticeHasBody(declared, content string) bool {
	label := strings.ToLower(strings.Join(strings.Fields(declared), " "))
	for line := range strings.SplitSeq(strings.TrimPrefix(content, "\ufeff"), "\n") {
		value := strings.ToLower(strings.Join(strings.Fields(strings.Trim(line, " \t#")), " "))
		if value == label || value == label+" license" || value == "license: "+label ||
			strings.HasPrefix(value, "spdx-license-identifier:") {
			continue
		}
		if strings.Contains(value, " ") {
			return true
		}
	}
	return false
}

func validDeclaration(value string) bool {
	return value != "" && strings.TrimSpace(value) == value && strings.IndexFunc(value, unicode.IsControl) < 0
}

func validSHA256(value string) bool {
	hex, ok := strings.CutPrefix(value, "sha256:")
	return ok && len(hex) == 64 && strings.Trim(hex, "0123456789abcdef") == ""
}

// CheckDesktopEvidence verifies the bounded projection that leaves custody.
// Native OS trust and per-file observations remain with the build owner.
func CheckDesktopEvidence(platform, signature string, inputs map[string]string) error {
	if !validDeclaration(inputs["desktop.license"]) || !validSHA256(inputs["desktop.notice_sha256"]) {
		return errors.New("no pinned publisher notice for the desktop release")
	}
	if platform != "windows" {
		for key := range inputs {
			if strings.HasPrefix(key, "windows.") {
				return errors.New("Windows signing observations cannot identify another platform")
			}
		}
		return nil
	}
	for _, key := range []string{"windows.payload_sha256", "windows.inventory_sha256", "windows.executable_sha256", "windows.uninstaller_sha256"} {
		if !validSHA256(inputs[key]) {
			return fmt.Errorf("missing verified Windows digest %q", key)
		}
	}
	cardinality := func(key string) uint64 {
		raw := inputs[key]
		count, err := strconv.ParseUint(raw, 10, 63)
		if err != nil || strconv.FormatUint(count, 10) != raw {
			return 0
		}
		return count
	}
	files, signed, size := cardinality("windows.payload_files"), cardinality("windows.signed_binaries"), cardinality("windows.payload_bytes")
	if files == 0 || size == 0 || size > 8<<30 || signed < 3 || signed > files+2 {
		return errors.New("incomplete Windows installer, uninstaller or installed file inventory")
	}
	digest, ok := strings.CutPrefix(signature, "sha512:")
	if !ok || len(digest) != 128 || strings.Trim(digest, "0123456789abcdef") != "" || inputs["windows.signature_digest"] != signature {
		return errors.New("Windows installer signature does not match verified content")
	}
	return nil
}
