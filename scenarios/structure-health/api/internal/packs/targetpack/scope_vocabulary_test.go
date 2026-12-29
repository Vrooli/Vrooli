package targetpack

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/vrooli/api-core/scopecatalog"
)

func plantedTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		full := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestScopeVocabularyJudgesUseNotShape(t *testing.T) {
	root := plantedTree(t, map[string]string{
		"names/go.mod":     "module example.test/names\n",
		"names/grant/g.go": `package grant; const Invented = "constant:write"; const Alias = Invented + ""; const Wrapped = "wrapped:read"`,
		"app/go.mod":       "module example.test/app\n",
		"app/use.go": `package app
import "example.test/names/grant"
func word(ctx C) { authn.RequireCapability(ctx, "word:write") }
func constant(ctx C) { authn.RequireOperation(ctx, grant.Invented, "a.b", "t") }
func guard(ctx C, need string) { authn.RequireCapability(ctx, need) }
func throughWrapper(ctx C) { guard(ctx, grant.Wrapped) }
func variable(p P) bool { capability := "variable:read"; return scopecatalog.MatchCapability(p.Scopes, capability) }
func compared(scope string) bool { return scope == "compared:read" }
func record(d Descriptor) bool { return d.Scope != "record:read" }
var command = reach.Command{RequiredScope: "declared:write"}
var holder = identity.Principal{Scopes: []string{"held:read"}}
`,
		"app/provider.go": `package app
// What a cloud provider's key may do is not something a caller of ours holds.
var key = Key{Field: "api-key", Scopes: []string{"droplet:read", "pods:write"}}
var probe = Setup{CredentialScopes: []string{"billing:read"}, Permission: "tag:read"}
func label(permission string) {
	switch permission { case "filesystem:read": use("multi:part:read", audio[read:read+1]) }
}
`,
	})
	uses := enforcedScopes(root)
	want := []string{"compared:read", "constant:write", "declared:write", "held:read", "variable:read", "word:write", "wrapped:read"}
	if got := uses["app/use.go"]; !slices.Equal(got, want) {
		t.Fatalf("enforced scopes = %v, want %v", got, want)
	}
	if got := uses["app/provider.go"]; len(got) != 0 {
		t.Fatalf("provider permissions were judged as ours: %v", got)
	}
}

func TestScopeVocabularyKnowsManifestAndHostedScopes(t *testing.T) {
	catalog := scopecatalog.Catalog{Scopes: []scopecatalog.Scope{{Value: "known:read"}}}
	got := unknownScopes(catalog, []string{"known:read", "account:read", "account:connect", "metrics:read", "account:spend", "invented:write"})
	if !slices.Equal(got, []string{"account:spend", "invented:write"}) {
		t.Fatalf("unknown scopes = %v", got)
	}
}

func TestScopeVocabularyRuleWalksProductionRepository(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(file), "../../../../../.."))
	findings := projectScopeVocabularyRules(root)
	if len(findings) != 0 {
		t.Fatalf("repository scope vocabulary findings = %v", findings)
	}
}
