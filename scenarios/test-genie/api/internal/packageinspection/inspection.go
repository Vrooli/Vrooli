// Package packageinspection owns Test Genie's portable NSIS qualification.
// It reads pinned inputs without running an installer or trusting a signer.
// Native publisher checks and installed Windows journeys have separate owners.
package packageinspection

import (
	"bytes"
	"context"
	"crypto/sha256"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/windowsinstaller"
	"test-genie/internal/orchestrator/providerdescriptor"
)

const (
	ReportName       = "desktop-package.json"
	QualificationEnv = "TG_CANDIDATE_QUALIFICATION"
	Producer         = "journey-qualification"
)

var identifier = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

// The only inputs a declaration can select are required service IDs and
// types. Neither a command interpreter nor caller-supplied paths are allowed.
func arguments(args []string) (map[string]string, string, error) {
	if len(args) < 4 || len(args)%2 != 0 || args[len(args)-2] != "--output" || args[len(args)-1] == "" {
		return nil, "", errors.New("usage: test-genie inspect-package --service id=type [--service id=type] --output directory")
	}
	required := map[string]string{}
	for i := 0; i < len(args)-2; i += 2 {
		id, kind, ok := strings.Cut(args[i+1], "=")
		if args[i] != "--service" || !ok || !identifier.MatchString(id) || !identifier.MatchString(kind) || required[id] != "" {
			return nil, "", errors.New("each required package service must declare a unique id=type")
		}
		required[id] = kind
	}
	return required, args[len(args)-1], nil
}

func CheckDeclaration(argv []string) error {
	if len(argv) < 2 || argv[0] != "test-genie" || argv[1] != "inspect-package" {
		return errors.New("Windows qualification requires Test Genie's portable package inspector")
	}
	_, output, err := arguments(argv[2:])
	if err != nil || output != "{output_dir}" {
		return errors.New("Windows package inspection must declare required services and the run output directory")
	}
	return nil
}

// CheckSource verifies admission against the materialized immutable source
// before any setup or command is run in that source.
func CheckSource(root, scenario, digest string, argv []string) error {
	tree, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer tree.Close()
	raw, err := tree.ReadFile(filepath.Join("scenarios", scenario, ".vrooli", "test-genie.json"))
	if err != nil || fmt.Sprintf("sha256:%x", sha256.Sum256(raw)) != digest {
		return errors.New("the candidate source does not contain the admitted package declaration")
	}
	var descriptor providerdescriptor.Descriptor
	if err := json.Unmarshal(raw, &descriptor); err != nil {
		return err
	}
	decl := descriptor.EvidenceProducers[Producer]
	if descriptor.Scenario != scenario || decl.WorkingDirectory != "." || decl.MutatesLifecycle || decl.QualificationInputs != nil {
		return errors.New("portable inspection requires only the declared package and its source scenario")
	}
	if err := CheckDeclaration(decl.Argv); err != nil {
		return err
	}
	decl.Argv[len(decl.Argv)-1] = "/dev/shm/tg-output"
	if !slices.Equal(argv, decl.Argv) {
		return errors.New("submitted command differs from pinned package inspection")
	}
	return nil
}

func Run(args []string) error {
	required, output, err := arguments(args)
	if err != nil {
		return err
	}
	var q deliveryramp.ArtifactQualification
	if err := json.Unmarshal([]byte(os.Getenv(QualificationEnv)), &q); err != nil {
		return errors.New("test-genie inspect-package requires the admitted package qualification")
	}
	report, err := deliveryramp.WindowsPackageReport(q)
	if err != nil {
		return err
	}
	source, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer source.Close()
	declaration, err := source.ReadFile(filepath.Join(".vrooli", "service.json"))
	if err != nil {
		return err
	}
	var service struct {
		Service struct{ Name, DisplayName string }
	}
	if err := json.Unmarshal(declaration, &service); err != nil || service.Service.Name != q.Scenario || service.Service.DisplayName == "" {
		return errors.New("the scenario does not declare this desktop product")
	}
	if err := inspect(context.Background(), os.Getenv("TG_CANDIDATE_ARTIFACT"), service.Service.DisplayName, q, required); err != nil {
		return err
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(ReportName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(report)
	return errors.Join(err, f.Close())
}

func inspect(ctx context.Context, path, product string, q deliveryramp.ArtifactQualification, required map[string]string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	signature, err := windowsinstaller.CertificateTableDigest(f)
	if err != nil {
		return err
	}
	if signature != q.Package.SignatureDigest {
		return errors.New("the installer certificate table differs from custody")
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, q.Package.SizeBytes+1))
	if err != nil || n != q.Package.SizeBytes || fmt.Sprintf("sha256:%x", h.Sum(nil)) != q.Package.ArtifactDigest {
		return errors.New("installer size or checksum differs from custody")
	}
	var contents bundle
	payload, err := windowsinstaller.Inspect(ctx, path, product, func(_ string, path string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = windowsinstaller.CertificateTableDigest(f)
		if err != nil {
			return fmt.Errorf("uninstaller: %w", err)
		}
		return nil
	}, contents.observe)
	if err != nil {
		return err
	}
	digest, _, err := payload.Receipt()
	if err != nil || digest != q.Package.PayloadDigest {
		return errors.New("the complete payload differs from the signed package")
	}
	return contents.validate(payload, q.Scenario, product, required)
}

type bundle struct {
	manifest struct {
		App      struct{ Name, Scenario, Version string }
		Target   string
		Services []struct {
			ID, Type string
			Binaries map[string]struct{ Path string }
		}
	}
	x64 map[string]bool
}

const bundleRoot = "resources/bundle/"

func (b *bundle) observe(name string, size int64, content io.Reader) error {
	if name == bundleRoot+"bundle.json" {
		if size <= 0 || size > 4<<20 {
			return errors.New("invalid bundle manifest length")
		}
		data, err := io.ReadAll(content)
		if err != nil {
			return err
		}
		return json.Unmarshal(data, &b.manifest)
	}
	if !strings.HasSuffix(strings.ToLower(name), ".exe") {
		return nil
	}
	// The NSIS stub and helper programs may use x86. Only selected launch
	// binaries are required to have x64 machine headers.
	head, err := io.ReadAll(io.LimitReader(content, 64<<10))
	if err != nil {
		return err
	}
	if len(head) < 64 || !bytes.Equal(head[:2], []byte("MZ")) {
		return errors.New("invalid executable in Windows payload")
	}
	offset := int64(binary.LittleEndian.Uint32(head[60:]))
	if offset < 64 || offset+6 > int64(len(head)) || !bytes.Equal(head[offset:offset+4], []byte("PE\x00\x00")) {
		return errors.New("missing Windows executable header")
	}
	if b.x64 == nil {
		b.x64 = map[string]bool{}
	}
	b.x64[name] = binary.LittleEndian.Uint16(head[offset+4:]) == pe.IMAGE_FILE_MACHINE_AMD64
	return nil
}

func (b *bundle) validate(payload windowsinstaller.Payload, scenario, product string, required map[string]string) error {
	m := b.manifest
	if m.Target != "desktop" || m.App.Scenario != scenario || m.App.Name != product || strings.TrimSpace(m.App.Version) == "" {
		return errors.New("bundle application does not match the declared desktop product")
	}
	if !b.x64[product+".exe"] || !b.x64[bundleRoot+"runtime/win-x64/runtime.exe"] || payload["resources/app.asar"].Bytes <= 0 {
		return errors.New("incomplete x64 application, renderer or runtime")
	}
	seen := map[string]string{}
	for _, service := range m.Services {
		path := service.Binaries["win-x64"].Path
		name := bundleRoot + path
		if service.ID == "" || service.Type == "" || seen[service.ID] != "" || !windowsinstaller.ValidName(path) || payload[name].Bytes <= 0 {
			return errors.New("missing or ambiguous Windows service payload")
		}
		if (service.Type == "api-binary" || strings.HasSuffix(strings.ToLower(path), ".exe")) && !b.x64[name] {
			return errors.New("service is missing its x64 executable")
		}
		seen[service.ID] = service.Type
	}
	for id, kind := range required {
		if seen[id] != kind {
			return fmt.Errorf("missing required %s service %s", kind, id)
		}
	}
	return nil
}
