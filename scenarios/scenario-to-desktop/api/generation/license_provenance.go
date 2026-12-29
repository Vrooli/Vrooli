package generation

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

const maxLicenseNoticeBytes = 1 << 20

// License provenance states are descriptive only. They do not select or
// interpret license terms; the publisher's explicit declarations and exact
// LICENSE bytes are the evidence.
const (
	LicenseProvenanceMatched   = "matched"
	LicenseProvenanceMissing   = "missing"
	LicenseProvenanceAmbiguous = "ambiguous"
	LicenseProvenanceInvalid   = "invalid"
)

// LicenseDeclaration records an explicit publisher declaration and the file
// field that supplied it. Inferring a declaration from notice text is never
// performed.
type LicenseDeclaration struct {
	Source string `json:"source"`
	Value  string `json:"value"`
}

// LicenseNotice identifies the immutable scenario notice bytes and their
// origin. The digest covers the original bytes, including line endings/BOM.
type LicenseNotice struct {
	Origin string `json:"origin"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// LicenseProvenance reports whether a scenario has one explicit declaration
// and a complete, scenario-local LICENSE notice. Private previews may proceed
// when this is not matched, but release qualification may not claim it.
type LicenseProvenance struct {
	Status       string               `json:"status"`
	Declarations []LicenseDeclaration `json:"declarations,omitempty"`
	Notice       *LicenseNotice       `json:"notice,omitempty"`
	Reason       string               `json:"reason,omitempty"`
}

// Matched reports whether explicit owner declarations and the pinned notice
// agree. It is not a legal opinion or a statement that a license is approved.
func (p *LicenseProvenance) Matched() bool {
	return p != nil && p.Status == LicenseProvenanceMatched
}

func (p *LicenseProvenance) noticeSHA256() string {
	if p == nil || p.Notice == nil {
		return ""
	}
	return p.Notice.SHA256
}

func uniqueLicenseDeclarations(declarations []LicenseDeclaration) (string, []string) {
	values := make([]string, 0, len(declarations))
	seen := map[string]bool{}
	for _, declaration := range declarations {
		if declaration.Value == "" {
			continue
		}
		if !seen[declaration.Value] {
			seen[declaration.Value] = true
			values = append(values, declaration.Value)
		}
	}
	if len(values) == 0 {
		return "", nil
	}
	return values[0], values
}

func readScenarioRegularFile(scenarioPath, rel string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(scenarioPath)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("%s must be a regular file of at most %d bytes", filepath.ToSlash(rel), limit)
	}
	file, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || opened.Size() > limit {
		return nil, fmt.Errorf("%s must be a regular file of at most %d bytes", filepath.ToSlash(rel), limit)
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", filepath.ToSlash(rel), limit)
	}
	return data, nil
}

func scenarioLicenseOrigin(metadata *ScenarioMetadata) string {
	name := strings.TrimSpace(metadata.Name)
	if name == "" && metadata.ScenarioPath != "" {
		name = filepath.Base(metadata.ScenarioPath)
	}
	if name == "" {
		return "LICENSE"
	}
	return filepath.ToSlash(filepath.Join("scenarios", name, "LICENSE"))
}

func readScenarioLicenseNotice(scenarioPath string) ([]byte, *LicenseNotice, error) {
	if strings.TrimSpace(scenarioPath) == "" {
		return nil, nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(scenarioPath)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	info, err := root.Lstat("LICENSE")
	if err != nil {
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("scenario LICENSE must be a regular file")
	}
	if info.Size() > maxLicenseNoticeBytes {
		return nil, nil, fmt.Errorf("scenario LICENSE must be at most 1 MiB")
	}
	file, err := root.Open("LICENSE")
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !opened.Mode().IsRegular() || opened.Size() > maxLicenseNoticeBytes {
		return nil, nil, fmt.Errorf("scenario LICENSE must be a regular file of at most 1 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxLicenseNoticeBytes+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxLicenseNoticeBytes {
		return nil, nil, fmt.Errorf("scenario LICENSE must be at most 1 MiB")
	}
	digest := sha256.Sum256(data)
	return data, &LicenseNotice{SHA256: "sha256:" + hex.EncodeToString(digest[:]), Bytes: int64(len(data))}, nil
}

// resolveLicenseProvenance reads the scenario-local LICENSE and evaluates the
// explicit declarations without interpreting the notice text as a license.
func resolveLicenseProvenance(metadata *ScenarioMetadata, declarations []LicenseDeclaration) (*LicenseProvenance, []byte) {
	provenance := &LicenseProvenance{Declarations: declarations}
	notice, noticeInfo, noticeErr := readScenarioLicenseNotice(metadata.ScenarioPath)
	if noticeInfo != nil {
		noticeInfo.Origin = scenarioLicenseOrigin(metadata)
		provenance.Notice = noticeInfo
	}
	declared, distinct := uniqueLicenseDeclarations(declarations)
	switch {
	case len(distinct) > 1:
		provenance.Status = LicenseProvenanceAmbiguous
		provenance.Reason = "conflicting explicit publisher license declarations: " + strings.Join(distinct, ", ")
		return provenance, notice
	case declared == "":
		provenance.Status = LicenseProvenanceMissing
		if noticeInfo != nil {
			provenance.Reason = "scenario LICENSE has no explicit publisher license declaration"
		} else {
			provenance.Reason = "scenario has no explicit publisher license declaration or LICENSE notice"
		}
		return provenance, notice
	case noticeErr != nil:
		if os.IsNotExist(noticeErr) {
			provenance.Status = LicenseProvenanceMissing
			provenance.Reason = "scenario LICENSE notice is absent"
		} else {
			provenance.Status = LicenseProvenanceInvalid
			provenance.Reason = noticeErr.Error()
		}
		return provenance, notice
	}
	if _, err := deliveryramp.PublisherNotice(declared, notice); err != nil {
		provenance.Status = LicenseProvenanceInvalid
		provenance.Reason = err.Error()
		return provenance, notice
	}
	provenance.Status = LicenseProvenanceMatched
	return provenance, notice
}

func licenseDeclarationsForMetadata(metadata *ScenarioMetadata) []LicenseDeclaration {
	if metadata == nil {
		return nil
	}
	if metadata.LicenseProvenance != nil && len(metadata.LicenseProvenance.Declarations) > 0 {
		return append([]LicenseDeclaration(nil), metadata.LicenseProvenance.Declarations...)
	}
	if metadata.License != "" {
		return []LicenseDeclaration{{Source: "scenario.license", Value: metadata.License}}
	}
	return nil
}

// LicenseProvenanceForScenario exposes the analyzer's explicit provenance for
// pipeline preflight and generation gates without duplicating file parsing.
func (a *DefaultAnalyzer) LicenseProvenanceForScenario(scenarioName string) (*LicenseProvenance, error) {
	metadata, err := a.AnalyzeScenario(scenarioName)
	if err != nil {
		return nil, err
	}
	if metadata.LicenseProvenance == nil {
		return &LicenseProvenance{Status: LicenseProvenanceMissing, Reason: "license provenance unavailable"}, nil
	}
	return metadata.LicenseProvenance, nil
}
