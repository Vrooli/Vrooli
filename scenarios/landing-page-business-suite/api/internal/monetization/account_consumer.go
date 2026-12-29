package monetization

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/api-core/lpbsidentity"
)

// A product declaration always takes precedence. The two consumer roles must
// also pass the active bundle check in assess, including on target validation.
func dependencyRole(root string) (string, string) {
	if _, err := os.Lstat(filepath.Join(root, ".vrooli", "monetization.json")); !os.IsNotExist(err) {
		return "", ""
	}
	if name := releaseConsumer(root); name != "" {
		return name, "release_management"
	}
	if name := accountConsumer(root); name != "" {
		return name, "account_view"
	}
	return "", ""
}

type consumerPrincipal struct {
	Resource, Audience string
	Scopes             []string
}

type accountDependency struct {
	Enabled bool
	Uses    []struct{ ID, Name, Description, Group string }
}

func (d accountDependency) viewOnly() bool {
	if !d.Enabled || len(d.Uses) != 1 {
		return false
	}
	use := d.Uses[0]
	return use.ID == "account-view" && use.Group == "account" && strings.TrimSpace(use.Name) != "" && strings.TrimSpace(use.Description) != ""
}

func accountConsumer(root string) string {
	var service struct {
		Service      struct{ Name string }
		Dependencies struct {
			Scenarios map[string]accountDependency
		}
	}
	var identities struct {
		Principals []consumerPrincipal
	}
	if !readInventory(root, "service.json", &service) || !readInventory(root, "service-principals.json", &identities) {
		return ""
	}
	name := strings.TrimSpace(service.Service.Name)
	dep := service.Dependencies.Scenarios[lpbsidentity.Resource]
	if name == "" || name == lpbsidentity.Resource || !dep.viewOnly() {
		return ""
	}
	if !customerOnly(identities.Principals) || !accountSources(root) {
		return ""
	}
	return name
}

func readInventory(root, name string, dst any) bool {
	data, err := os.ReadFile(filepath.Join(root, ".vrooli", name))
	return err == nil && json.Unmarshal(data, dst) == nil
}

func customerOnly(principals []consumerPrincipal) bool {
	if principals == nil {
		return false
	}
	for _, p := range principals {
		if p.Resource == lpbsidentity.Resource || strings.Contains(p.Audience, lpbsidentity.Resource) {
			return false
		}
		for _, scope := range p.Scopes {
			if strings.HasPrefix(scope, "lpbs:") {
				return false
			}
		}
	}
	return true
}

const viewImport = "github.com/vrooli/vrooli/packages/monetization-go/accountview"

// A declared use or a comment alone is insufficient. Require a production
// import and call to the typed reader. Refuse raw LPBS access, payment clients,
// admission gates and writes, including those in a separate UI or CLI file.
func accountSources(root string) bool {
	found := false
	err := visitConsumerSources(root, true, func(path, raw string) error {
		source := strings.ToLower(raw)
		if accountConflict(source) {
			return fs.ErrInvalid
		}
		if strings.HasSuffix(path, ".go") && strings.Contains(raw, viewImport) {
			ok, err := usesReader(path, raw)
			if err != nil {
				return err
			}
			found = found || ok
		}
		return nil
	})
	return err == nil && found
}

func accountConflict(source string) bool {
	source = strings.ReplaceAll(source, `"`+viewImport+`"`, "")
	for _, marker := range []string{
		"lpbs", "landing-page-business-suite", "credentialclient", "monetization-go", "monetization-ui",
		"/business-accounts", "/entitlements", "/usage/", "/account-credits", "/checkout", "/billing",
		"/payment", "/purchase", "/subscription", "/wallet", "/api/v1/credits", "/api/v1/plans",
		"stripe", "paypal", "purchase", "accountview.read(", "checkout(", "billingclient", "paymentintent", "entitlementgate", "createcheckout", "checkoutsession", "startcheckout", "applychange",
		"featuregate", "requireplan", "requirefeature", "newgateforapp", ".meter(", "cachedmeter", "chargecredits",
		"finalizereservation", "releasereservation", "reserveusage", "commitusage", "usageoutbox",
	} {
		if strings.Contains(source, marker) {
			return true
		}
	}
	return false
}

func usesReader(path, raw string) (bool, error) {
	file, err := parser.ParseFile(token.NewFileSet(), path, raw, parser.SkipObjectResolution)
	if err != nil {
		return false, err
	}
	if !importsReader(file) {
		return false, nil
	}
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "NewReader" {
			return true
		}
		ident, ok := method.X.(*ast.Ident)
		if ok && ident.Name == "accountview" {
			found = true
		}
		return !found
	})
	return found, nil
}

func importsReader(file *ast.File) bool {
	for _, i := range file.Imports {
		if i.Name == nil && i.Path.Value == `"`+viewImport+`"` {
			return true
		}
	}
	return false
}
