package monetization

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vrooli/api-core/lpbsidentity"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

// releaseConsumer identifies a server that manages other products. Dependency
// discovery alone cannot tell a publisher from a paying customer. Require an
// explicit capability inventory, a scoped principal and matching implementation.
// A paid surface, unknown capability or unreadable inventory needs a declaration.
func releaseConsumer(root string) string {
	var service struct {
		Service      struct{ Name string }
		Dependencies struct {
			Scenarios map[string]struct {
				Uses []struct{ ID, Name, Description, Group string }
			}
		}
	}
	var identities struct {
		Principals []struct {
			Name, Resource, Audience string
			Scopes                   []string
		}
	}
	if !readInventory(root, "service.json", &service) || !readInventory(root, "service-principals.json", &identities) {
		return ""
	}
	name := strings.TrimSpace(service.Service.Name)
	if name == "" {
		return ""
	}
	uses := map[string]bool{}
	for _, use := range service.Dependencies.Scenarios[lpbsidentity.Resource].Uses {
		if use.Name == "" || use.Description == "" || use.Group == "" || uses[use.ID] {
			return ""
		}
		switch use.ID {
		case "release-management", "shop-sales":
			uses[use.ID] = true
		default:
			return ""
		}
	}
	if !uses["release-management"] {
		return ""
	}
	role := lpbsidentity.DeploymentManagerRelease
	found := false
	for _, p := range identities.Principals {
		if p.Resource != lpbsidentity.Resource {
			continue
		}
		if found || p.Audience != role.Audience || !slices.Equal(p.Scopes, []string{role.Scope}) || p.Name != role.Principal(name) {
			return ""
		}
		found = true
	}
	if !found || !releaseSources(root, uses["shop-sales"]) {
		return ""
	}
	return name
}

func visitConsumerSources(root string, includeScripts bool, visit func(string, string) error) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := entry.Name()
		if entry.IsDir() {
			if buildSnapshot(root, path) {
				return filepath.SkipDir
			}
			switch name {
			case ".git", "node_modules", "vendor", "dist", "coverage":
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(name) {
		case ".sh", ".bash", ".php", ".rb", ".cs", ".vue", ".svelte", ".ps1", ".dart":
			if !includeScripts {
				return nil
			}
		case ".go", ".ts", ".tsx", ".js", ".jsx", ".cjs", ".mjs", ".py", ".rs", ".java", ".kt", ".swift":
		default:
			return nil
		}
		if strings.HasSuffix(name, "_test.go") || strings.Contains(name, ".test.") {
			return nil
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > 2<<20 {
			return fs.ErrInvalid
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		source := strings.ToLower(string(raw))
		if strings.Contains(filepath.ToSlash(path), "/entitlement/") || name == "entitlement.go" {
			return fs.ErrInvalid
		}
		for _, marker := range []string{"entitlementclient", "/api/v1/entitlements", "/api/v1/usage/", "/api/v1/account-credits", "/api/v1/billing", "/api/v1/checkout", "/api/v1/subscriptions", "reportusage", "reservecredits", "requireentitlement", "checkentitlement", "meter_only", "feature_gated"} {
			if strings.Contains(source, marker) {
				return fs.ErrInvalid
			}
		}
		return visit(path, string(raw))
	})
}

func releaseSources(root string, sales bool) bool {
	var readiness, metrics bool
	err := visitConsumerSources(root, false, func(path, raw string) error {
		name := filepath.Base(path)
		source := strings.ToLower(raw)
		if strings.HasSuffix(name, ".go") {
			readiness = readiness || strings.Contains(source, `"/api/v1/deploy-readiness"`)
			metrics = metrics || strings.Contains(source, `"/api/v1/metrics/shop-sales"`)
		}
		return nil
	})
	return err == nil && readiness && metrics == sales
}

func (h Handler) consumerFindings(ctx context.Context, root, name string) ([]*commonv1.AssessmentFinding, error) {
	if h.catalog == nil {
		return nil, fmt.Errorf("a non-product dependency requires a live catalog check")
	}
	_, apps, err := h.catalogApps(ctx)
	if err != nil {
		return nil, err
	}
	if apps[name] {
		return []*commonv1.AssessmentFinding{finding("money.undeclared_monetization", "Consumer is also a registered product", root, "Declare its product shape in .vrooli/monetization.json.")}, nil
	}
	return nil, nil
}
