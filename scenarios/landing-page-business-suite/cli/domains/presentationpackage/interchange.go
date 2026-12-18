package presentationpackage

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vrooli/vrooli/packages/proto/contracts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"google.golang.org/protobuf/encoding/protojson"
)

const InterchangeSchema = "experience-design.interchange/v1"
const InterchangeFile = "design_packet.json"

// ReadInterchangePacket verifies the generic shared packet and its referenced
// native bytes without attempting to parse or convert an owner's document.
func ReadInterchangePacket(dir string) (*commonv1.DesignInterchangePacket, error) {
	if err := rejectSymlinkAncestors(dir); err != nil {
		return nil, err
	}
	root, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !root.IsDir() || root.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("package path must be a real directory")
	}
	packetBytes, err := readMember(filepath.Join(dir, InterchangeFile), maxManifestBytes)
	if err != nil {
		return nil, err
	}
	var packet commonv1.DesignInterchangePacket
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(packetBytes, &packet); err != nil {
		return nil, fmt.Errorf("decode shared design packet: %w", err)
	}
	all, err := enumeratePackageMembers(dir)
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for name, data := range all {
		if name != "package.json" && name != InterchangeFile {
			files[name] = data
		}
	}
	return contracts.ParseAndVerifyDesignInterchangePacket(packetBytes, files)
}

func safeInterchangePath(value string) bool {
	return value != "" && !filepath.IsAbs(value) && !path.IsAbs(value) && !strings.Contains(value, "\\") && path.Clean(value) == value && value != "." && !strings.HasPrefix(value, "../")
}

func lpbsPageKey(page *shared.PresentationPage) string {
	if page == nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString([]byte(page.GetId() + "\x00" + page.GetLocale()))
}

func lpbsPageSourcePath(page *shared.PresentationPage) string {
	if page == nil {
		return "/pages/unknown"
	}
	return "/pages/" + url.PathEscape(page.GetId()) + "/locales/" + url.PathEscape(page.GetLocale())
}

// VerifyInterchangePacket applies common envelope integrity rules only. It is
// intentionally owner-agnostic and does not deserialize the native payload.
func VerifyInterchangePacket(packetBytes, native []byte) (*commonv1.DesignInterchangePacket, error) {
	var p commonv1.DesignInterchangePacket
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(packetBytes, &p); err != nil {
		return nil, fmt.Errorf("decode shared design packet: %w", err)
	}
	if p.GetNativePayload() == nil {
		return nil, errors.New("shared design native payload metadata is missing")
	}
	if err := contracts.VerifyDesignInterchangePacket(&p, map[string][]byte{p.GetNativePayload().GetPath(): native}); err != nil {
		return nil, err
	}
	return &p, nil
}

// buildInterchange adds a bounded projection while leaving the native
// ProductPresentationDocument as the authoritative editable payload.
func buildInterchange(m Manifest, native []byte, document *shared.ProductPresentationDocument, refs []AssetReference) (*commonv1.DesignInterchangePacket, error) {
	payloadHash := m.DocumentSHA256
	packet := &commonv1.DesignInterchangePacket{
		Schema:        InterchangeSchema,
		PacketId:      "lpbs:" + m.SourceVariant + ":" + m.SourceRevision + ":" + payloadHash[:16],
		Source:        &commonv1.DesignOwnerIdentity{Owner: "landing-page-business-suite", DocumentId: "presentation/" + m.SourceVariant, Revision: m.SourceRevision, ContentSha256: payloadHash},
		NativePayload: &commonv1.DesignPayloadRef{Path: m.DocumentFile, MediaType: "application/json", Format: "protobuf-json", Schema: fmt.Sprintf("ProductPresentationDocument/v%d", document.GetSchemaVersion()), ContentSha256: payloadHash, SizeBytes: int64(len(native))},
		Receipt:       &commonv1.DesignAdapterReceipt{Adapter: "landing-page-business-suite/product-presentation", AdapterVersion: "1", SourceSha256: payloadHash, Result: commonv1.DesignApplyResult_DESIGN_APPLY_RESULT_UNSUPPORTED},
	}
	locales := map[string]bool{}
	if b := document.GetBundle(); b != nil {
		for _, locale := range b.GetLocales() {
			if locale != "" {
				locales[locale] = true
			}
		}
	}
	for _, page := range document.GetPages() {
		if page == nil {
			continue
		}
		if page.GetLocale() != "" {
			locales[page.GetLocale()] = true
		}
	}
	localeIDs := make([]string, 0, len(locales))
	for locale := range locales {
		localeIDs = append(localeIDs, locale)
	}
	sort.Strings(localeIDs)
	for _, locale := range localeIDs {
		packet.Variants = append(packet.Variants, &commonv1.DesignVariant{Kind: "locale", Id: locale, Label: locale})
	}
	for _, page := range document.GetPages() {
		if page == nil {
			continue
		}
		pageKey := lpbsPageKey(page)
		sourcePath := lpbsPageSourcePath(page)
		packet.Variants = append(packet.Variants, &commonv1.DesignVariant{Kind: "page", Id: pageKey, Label: page.GetTitle()})
		region := &commonv1.DesignRegion{Id: "page/" + pageKey, SelectorFormat: "lpbs-page-id-locale/v1", Selector: pageKey}
		if page.GetTitle() != "" {
			region.Nodes = append(region.Nodes, &commonv1.DesignNode{Id: region.Id + "/title", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT, Text: page.GetTitle()})
		}
		if page.GetDescription() != "" {
			region.Nodes = append(region.Nodes, &commonv1.DesignNode{Id: region.Id + "/description", Kind: commonv1.DesignNodeKind_DESIGN_NODE_KIND_TEXT, Text: page.GetDescription()})
		}
		regionHash, err := contracts.DesignRegionContentSHA256(region)
		if err != nil {
			return nil, err
		}
		region.BaseSha256 = regionHash
		packet.Regions = append(packet.Regions, region)
		addDisposition(packet, sourcePath+"/id", region.Id, commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, "LPBS page identity and locale are represented by a stable page region and page variant")
		if page.GetLocale() != "" {
			addDisposition(packet, sourcePath+"/locale", "variants/locale/"+page.GetLocale(), commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, "locale is preserved as an independent variant axis")
		} else {
			addDisposition(packet, sourcePath+"/locale", "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "empty native locale remains unchanged")
		}
		if page.GetTitle() != "" {
			addDisposition(packet, sourcePath+"/title", region.Id+"/title", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, "plain page title is projected as a text node")
		} else {
			addDisposition(packet, sourcePath+"/title", "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "empty native title remains unchanged")
		}
		if page.GetDescription() != "" {
			addDisposition(packet, sourcePath+"/description", region.Id+"/description", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, "plain page description is projected as a text node")
		} else {
			addDisposition(packet, sourcePath+"/description", "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "empty native description remains unchanged")
		}
		for i, block := range page.GetBlocks() {
			if block == nil {
				continue
			}
			addDisposition(packet, fmt.Sprintf("%s/blocks/%d", sourcePath, i), "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_UNSUPPORTED, "LPBS block kind "+block.GetKind()+" has owner-specific layout, content, and behavior not represented by the bounded interchange nodes")
		}
		for _, field := range []string{"navigation", "footer", "display"} {
			addDisposition(packet, sourcePath+"/"+field, "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "retained in the native LPBS payload; not projected")
		}
		if theme := page.GetTheme(); theme != nil {
			addDisposition(packet, sourcePath+"/theme/variant", "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "LPBS theme variant remains native-only")
			for _, item := range []struct{ name, value string }{{"primary", theme.GetPrimary()}, {"background", theme.GetBackground()}, {"accent", theme.GetAccent()}} {
				source := sourcePath + "/theme/" + item.name
				if item.value != "" {
					addDisposition(packet, source, "token_set/"+pageKey+"/theme/"+item.name, commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, "native theme color is carried as a semantic color token")
				} else {
					addDisposition(packet, source, "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "empty theme color remains native-only")
				}
			}
		} else {
			addDisposition(packet, sourcePath+"/theme", "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "retained in the native LPBS payload; not projected")
		}
	}
	for _, field := range []string{"bundle", "apps", "fixtures", "strings"} {
		addDisposition(packet, "/"+field, "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "retained in the native LPBS payload; not projected by this adapter")
	}
	for _, asset := range refs {
		status := commonv1.DesignUseStatus_DESIGN_USE_STATUS_UNKNOWN
		material := &commonv1.DesignMaterial{Ref: asset.ID, ContentSha256: asset.ContentSHA256, SourceUri: asset.URI, UseStatus: status, Path: asset.BytesFile, MediaType: asset.MediaType}
		packet.Materials = append(packet.Materials, material)
		addDisposition(packet, "/assets/"+asset.ID, "materials/"+asset.ID, commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_MAPPED, "asset identity/reference is carried; rights remain unverified")
		addDisposition(packet, "/assets/"+asset.ID+"/owner-metadata", "", commonv1.DesignDispositionStatus_DESIGN_DISPOSITION_STATUS_PRESERVED, "Backdrop release, crop, provenance, responsive, and review metadata remain in the native payload")
	}
	tokenSet, err := buildTokenSet(m, document)
	if err != nil {
		return nil, err
	}
	packet.TokenSet = tokenSet
	return packet, nil
}

func buildTokenSet(m Manifest, doc *shared.ProductPresentationDocument) (*commonv1.DesignTokenSet, error) {
	set := &commonv1.DesignTokenSet{Owner: "landing-page-business-suite", Id: "presentation-themes", Revision: m.SourceRevision}
	seen := map[string]bool{}
	for _, page := range doc.GetPages() {
		if page == nil || page.GetTheme() == nil {
			continue
		}
		theme := page.GetTheme()
		prefix := lpbsPageKey(page) + "/theme/"
		for _, item := range []struct{ name, value string }{{"primary", theme.GetPrimary()}, {"background", theme.GetBackground()}, {"accent", theme.GetAccent()}} {
			if item.value == "" {
				continue
			}
			name := prefix + item.name
			if seen[name] {
				continue
			}
			seen[name] = true
			set.Tokens = append(set.Tokens, &commonv1.DesignToken{Name: name, Value: item.value, ValueKind: "color"})
		}
	}
	if len(set.Tokens) == 0 {
		return nil, nil
	}
	sort.Slice(set.Tokens, func(i, j int) bool { return set.Tokens[i].GetName() < set.Tokens[j].GetName() })
	hash, err := contracts.DesignTokenSetContentSHA256(set)
	if err != nil {
		return nil, err
	}
	set.ContentSha256 = hash
	return set, nil
}

func addDisposition(p *commonv1.DesignInterchangePacket, source, target string, status commonv1.DesignDispositionStatus, reason string) {
	p.Receipt.Dispositions = append(p.Receipt.Dispositions, &commonv1.DesignDisposition{SourcePath: source, TargetPath: target, Status: status, Reason: reason})
}
