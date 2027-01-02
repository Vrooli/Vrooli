package agentpolicy

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"

	local "brand-manager/internal/generation"
	"brand-manager/internal/workspace"
	candidates "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates"
	generation "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/generation"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type imageRequest interface {
	proto.Message
	GetAllowByok() bool
	GetBrandId() string
}

func rpcOperation(r *http.Request, route string, body []byte) (operation, error) {
	name := path.Base(route)
	op := operation{keys: []string{draft}, subject: name}
	if image := drawingRequest(name); image != nil {
		return drawingOperation(r, body, name, image)
	}
	switch name {
	case "ApplyBrand", "ApplyFix", "AssignBrand", "UnassignScenario":
		op.keys = []string{publish}
	case "RefineCandidate":
		op.keys = []string{draw}
	case "GenerateDesignLanguage", "DownloadAsset", "DiscoverScenario", "DescribeProvider", "ValidateTarget", "ValidateScenario", "PreviewFix", "PreviewApply":
		op.keys = []string{read}
	case "UpdateBrand", "DeleteBrand":
		// Legacy clients change the versioned Connect projection directly.
		// They never write a guide or modify locked workspace fields.
		op.keys = []string{draft, approve}
	default:
		if strings.HasPrefix(name, "Get") || strings.HasPrefix(name, "List") {
			op.keys = []string{read}
		}
	}
	return op, nil
}

func drawingRequest(name string) imageRequest {
	switch name {
	case "ExploreCandidates":
		return &candidates.ExploreCandidatesRequest{}
	case "GenerateBrandImage":
		return &generation.GenerateBrandImageRequest{}
	case "EditBrandImage":
		return &generation.EditBrandImageRequest{}
	case "RemoveBrandImageBackground":
		return &generation.RemoveBrandImageBackgroundRequest{}
	}
	return nil
}

func drawingOperation(r *http.Request, body []byte, name string, image imageRequest) (operation, error) {
	op := operation{keys: []string{draft}, subject: name}
	// Decode the same typed request as the Connect service. Do not infer paid
	// routing from a CLI flag, method name or text search in binary data.
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || r.Header.Get("Content-Encoding") != "" {
		return op, errors.New("Use an uncompressed Connect image request.")
	}
	switch media {
	case "application/json":
		err = protojson.Unmarshal(body, image)
	case "application/proto":
		err = proto.Unmarshal(body, image)
	default:
		err = errors.New("unsupported drawing request")
	}
	if err != nil {
		return op, errors.New("Send a valid Connect image request as JSON or protobuf.")
	}
	op.keys = []string{draw}
	op.subject = fmt.Sprintf("%s · %.128s", name, image.GetBrandId())
	if explore, ok := image.(*candidates.ExploreCandidatesRequest); ok {
		op.subject += fmt.Sprintf(" · %d concepts × %d", max(1, len(explore.GetConcepts())), max(1, explore.GetVariations()))
	}
	var fallback string
	if policy, ok := image.(interface{ GetFallbackPolicy() string }); ok {
		fallback = policy.GetFallbackPolicy()
	}
	if local.BrandImageAllowBYOK(image.GetAllowByok(), fallback) {
		op.keys = []string{pay}
		op.subject += fmt.Sprintf(" · up to %d¢ per image", workspace.DrawingCents)
	}
	return op, nil
}
