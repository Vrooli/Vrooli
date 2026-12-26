package deployment

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type recordingKubo struct {
	calls [][]string
}

func (r *recordingKubo) Run(_ context.Context, _ string, repo string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string(nil), args...))
	if len(args) > 0 && args[0] == "init" {
		return nil, os.WriteFile(filepath.Join(repo, "config"), []byte("{}"), 0o600)
	}
	switch {
	case len(args) > 0 && args[0] == "add":
		return []byte("bafy-root\n"), nil
	case len(args) > 1 && args[0] == "dag" && args[1] == "import":
		return []byte(`[{"Root":{"Cid":{"/":"bafy-root"}}}]`), nil
	case len(args) > 1 && args[0] == "cat":
		return []byte("reference content"), nil
	default:
		return []byte("ok\n"), nil
	}
}

func TestKuboCARImportRequiresAReportedPinnedRoot(t *testing.T) {
	rootCID, err := importedRootCID([]byte(`[{"Root":{"Cid":{"/":"bafy-root"}}}]`))
	if err != nil || rootCID != "bafy-root" {
		t.Fatalf("root=%q err=%v", rootCID, err)
	}
	if _, err := importedRootCID([]byte(`[{"Root":{"Cid":{"/":"bafy-root"},"PinErrorMsg":"missing block"}}]`)); err == nil || !strings.Contains(err.Error(), "did not pin") {
		t.Fatalf("pin error was not rejected: %v", err)
	}
}

func TestKuboAdapterLifecycleUsesOwnedOfflineRepo(t *testing.T) {
	root := t.TempDir()
	artifactDir := filepath.Join(root, "reference")
	if err := os.Mkdir(artifactDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "index.html"), []byte("site"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "kubo-repo")
	runner := &recordingKubo{}
	adapter := KuboAdapter{Binary: "/managed/kubo/ipfs", Repo: repo, Entry: "index.html", Gate: Gate{Mode: GateStub}, Runner: runner}
	content, err := adapter.Deploy(context.Background(), Artifact{Path: artifactDir, Name: "reference"})
	if err != nil || content.CID != "bafy-root" || content.URI != "ipfs://bafy-root" {
		t.Fatalf("content=%+v err=%v", content, err)
	}
	body, err := adapter.Resolve(context.Background(), content)
	if err != nil || string(body) != "reference content" {
		t.Fatalf("body=%q err=%v", body, err)
	}
	if err := adapter.Renew(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Teardown(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatalf("owned repo remains after teardown: %v", err)
	}
	if len(runner.calls) != 10 {
		t.Fatalf("Kubo calls=%v", runner.calls)
	}
	if !reflect.DeepEqual(runner.calls[0], []string{"init", "--empty-repo=true"}) || !reflect.DeepEqual(runner.calls[1], []string{"config", "Bootstrap", "[]", "--json"}) || !reflect.DeepEqual(runner.calls[2], []string{"config", "Addresses.Swarm", "[]", "--json"}) || !reflect.DeepEqual(runner.calls[3], []string{"config", "Routing.Type", "none"}) {
		t.Fatalf("offline configuration commands=%v", runner.calls[:4])
	}
	if !reflect.DeepEqual(runner.calls[4], []string{"add", "--recursive", "--quieter", "--cid-version=1", artifactDir}) {
		t.Fatalf("add command=%v", runner.calls[4])
	}
	if runner.calls[5][0] != "pin" || runner.calls[6][0] != "cat" || runner.calls[7][0] != "pin" || runner.calls[8][0] != "pin" || runner.calls[9][0] != "repo" {
		t.Fatalf("lifecycle order=%v", runner.calls)
	}
}

func TestKuboAdapterRejectsUnownedRepositoriesAndArtifactSymlinks(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "unowned")
	if err := os.Mkdir(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(root, "artifact")
	if err := os.Mkdir(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", filepath.Join(artifact, "leak")); err != nil {
		t.Fatal(err)
	}
	adapter := KuboAdapter{Binary: "/managed/kubo/ipfs", Repo: repo, Entry: "index.html", Gate: Gate{Mode: GateStub}, Runner: &recordingKubo{}}
	if _, err := adapter.Deploy(context.Background(), Artifact{Path: artifact, Name: "site"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("symlink error=%v", err)
	}
	if _, err := adapter.Deploy(context.Background(), Artifact{Path: t.TempDir(), Name: "site"}); err == nil || !strings.Contains(err.Error(), "unowned") {
		t.Fatalf("unowned repo error=%v", err)
	}
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, kuboOwnershipMarker), []byte(kuboOwnershipValue), 0o600); err != nil {
		t.Fatal(err)
	}
	linkedRepo := filepath.Join(root, "linked-repo")
	if err := os.Symlink(target, linkedRepo); err != nil {
		t.Fatal(err)
	}
	adapter.Repo = linkedRepo
	if _, err := adapter.Deploy(context.Background(), Artifact{Path: t.TempDir(), Name: "site"}); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("repository symlink error=%v", err)
	}
}

func TestKuboAdapterIsolatesRepositoriesPerDeployment(t *testing.T) {
	root := t.TempDir()
	artifact := filepath.Join(root, "reference")
	if err := os.Mkdir(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifact, "index.html"), []byte("site"), 0o600); err != nil {
		t.Fatal(err)
	}
	adapter := KuboAdapter{Binary: "/managed/kubo/ipfs", Repo: filepath.Join(root, "kubo-repos"), Entry: "index.html", Gate: Gate{Mode: GateStub}, Runner: &recordingKubo{}}
	first, err := adapter.Deploy(context.Background(), Artifact{Path: artifact, Name: "reference", DeploymentID: "one"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := adapter.Deploy(context.Background(), Artifact{Path: artifact, Name: "reference", DeploymentID: "two"})
	if err != nil {
		t.Fatal(err)
	}
	if first.RepoID == "" || second.RepoID == "" || first.RepoID == second.RepoID {
		t.Fatalf("per-deployment repo ids are not distinct: first=%q second=%q", first.RepoID, second.RepoID)
	}
	firstRepo, err := adapter.contentRepo(first.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	secondRepo, err := adapter.contentRepo(second.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if err := adapter.Teardown(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(firstRepo); !os.IsNotExist(err) {
		t.Fatalf("first deployment repo still exists after teardown: %v", err)
	}
	if _, err := os.Stat(secondRepo); err != nil {
		t.Fatalf("tearing down first deployment affected second: %v", err)
	}
	if _, err := adapter.Resolve(context.Background(), second); err != nil {
		t.Fatalf("second deployment no longer resolves: %v", err)
	}
	if err := adapter.Teardown(context.Background(), second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(adapter.Repo); !os.IsNotExist(err) {
		t.Fatalf("empty shared repo root remains after last deployment teardown: %v", err)
	}
}

func TestKuboAdapterRealOfflineDevnet(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise the pinned local Kubo executable")
	}
	root := t.TempDir()
	artifact := filepath.Join("..", "..", "..", "examples", "reference")
	payload, err := os.ReadFile(filepath.Join(artifact, "site", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	nestedPayload, err := os.ReadFile(filepath.Join(artifact, "site", "docs", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	assetPayload, err := os.ReadFile(filepath.Join(artifact, "site", "assets", "site.css"))
	if err != nil {
		t.Fatal(err)
	}
	adapter := KuboAdapter{Binary: binary, Repo: filepath.Join(root, "repo"), Entry: "site/index.html", Gate: Gate{Mode: GateStub}}
	content, err := adapter.Deploy(context.Background(), Artifact{Path: artifact, Name: "reference", DeploymentID: "offline-devnet"})
	if err != nil {
		t.Fatal(err)
	}
	repo, err := adapter.contentRepo(content.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.run(context.Background(), repo, "repo", "gc"); err != nil {
		t.Fatalf("collect unpinned blocks before exact retrieval: %v", err)
	}
	got, err := adapter.Resolve(context.Background(), content)
	if err != nil || string(got) != string(payload) {
		t.Fatalf("retrieved=%q err=%v", got, err)
	}
	for route, want := range map[string][]byte{
		"site/docs/index.html": nestedPayload,
		"site/assets/site.css": assetPayload,
	} {
		read, readErr := adapter.run(context.Background(), repo, "cat", content.CID+"/"+route)
		if readErr != nil || string(read) != string(want) {
			t.Fatalf("retrieve bundled website route %s: bytes=%q err=%v", route, read, readErr)
		}
	}
	// Kubo IPNS is the local naming bridge for this isolated first proof. Its
	// publisher is bound to the exact task-owned content repository and only
	// writes offline records.
	names := KuboIPNSAdapter{Binary: binary, Repo: adapter.Repo, Gate: Gate{Mode: GateStub}}
	named, err := names.DeployStored(context.Background(), "ci1-site", content)
	if err != nil {
		t.Fatalf("publish local IPNS name: %v", err)
	}
	resolvedURI, err := names.Resolve(context.Background(), named)
	if err != nil || resolvedURI != content.URI {
		t.Fatalf("resolve local IPNS name=%q want=%s err=%v", resolvedURI, content.URI, err)
	}
	// Update the same local name to v2 and roll it back to v1. Each observed
	// name target is fetched by CID through Kubo after resolution.
	v2Dir := filepath.Join(root, "reference-v2")
	if err := os.Mkdir(v2Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	v2Payload := []byte("CI1 local Kubo devnet v2\n")
	if err := os.WriteFile(filepath.Join(v2Dir, "index.html"), v2Payload, 0o600); err != nil {
		t.Fatal(err)
	}
	v2Added, err := adapter.run(context.Background(), repo, "add", "--recursive", "--quieter", "--cid-version=1", v2Dir)
	if err != nil {
		t.Fatalf("add v2 site: %v", err)
	}
	v2CID := strings.TrimSpace(string(v2Added))
	if v2CID == "" || strings.ContainsAny(v2CID, "\r\n ") {
		t.Fatalf("Kubo returned invalid v2 CID %q", v2CID)
	}
	if _, err := adapter.run(context.Background(), repo, "pin", "add", "--recursive", v2CID); err != nil {
		t.Fatalf("pin v2 site: %v", err)
	}
	if _, err := adapter.run(context.Background(), repo, "name", "publish", "--allow-offline", "--resolve=false", "--key=ci1-site", "/ipfs/"+v2CID); err != nil {
		t.Fatalf("update local IPNS name to v2: %v", err)
	}
	resolvedURI, err = names.Resolve(context.Background(), named)
	if err != nil || resolvedURI != "ipfs://"+v2CID {
		t.Fatalf("resolve updated IPNS name=%q want=ipfs://%s err=%v", resolvedURI, v2CID, err)
	}
	v2Read, err := adapter.run(context.Background(), repo, "cat", v2CID+"/index.html")
	if err != nil || string(v2Read) != string(v2Payload) {
		t.Fatalf("retrieve named v2=%q err=%v", v2Read, err)
	}
	if _, err := adapter.run(context.Background(), repo, "name", "publish", "--allow-offline", "--resolve=false", "--key=ci1-site", "/ipfs/"+content.CID); err != nil {
		t.Fatalf("roll back local IPNS name to v1: %v", err)
	}
	resolvedURI, err = names.Resolve(context.Background(), named)
	if err != nil || resolvedURI != content.URI {
		t.Fatalf("resolve rolled-back IPNS name=%q want=%s err=%v", resolvedURI, content.URI, err)
	}
	if err := names.Renew(context.Background(), named); err != nil {
		t.Fatalf("renew local IPNS name: %v", err)
	}
	if err := names.Teardown(context.Background(), named); err != nil {
		t.Fatalf("remove local IPNS key: %v", err)
	}
	if err := adapter.Renew(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Teardown(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	t.Logf("offline Kubo devnet deployed candidate root (%d bytes), nested route (%d bytes), and stylesheet (%d bytes) at %s; local IPNS resolved v1 -> v2 -> v1 with exact entry bytes, renewed the name, and removed its task key", len(got), len(nestedPayload), len(assetPayload), content.CID)
}

func TestKuboAdapterRealOfflineCARImport(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise the pinned local Kubo executable")
	}
	root := t.TempDir()
	carPath := filepath.Join("testdata", "site.car")
	archive, err := os.ReadFile(carPath)
	if err != nil || len(archive) == 0 {
		t.Fatalf("read CAR fixture (%d bytes): %v", len(archive), err)
	}
	expected, err := os.ReadFile(filepath.Join("testdata", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	adapter := KuboAdapter{Binary: binary, Repo: filepath.Join(root, "repo"), Gate: Gate{Mode: GateStub}}
	content, err := adapter.Deploy(context.Background(), Artifact{Path: carPath, Name: "reference"})
	if err != nil {
		t.Fatal(err)
	}
	repo, err := adapter.contentRepo(content.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := adapter.run(context.Background(), repo, "repo", "gc"); err != nil {
		t.Fatalf("collect unpinned blocks before exact CAR retrieval: %v", err)
	}
	got, err := adapter.Resolve(context.Background(), content)
	if err != nil || string(got) != string(expected) {
		t.Fatalf("retrieved=%d bytes, want=%d, err=%v", len(got), len(expected), err)
	}
	if err := adapter.Renew(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	if err := adapter.Teardown(context.Background(), content); err != nil {
		t.Fatal(err)
	}
	t.Logf("offline Kubo imported a %d-byte CAR, pinned root %s, retrieved exact %d-byte entry after GC, renewed and tore down", len(archive), content.CID, len(got))
}

type denyKuboRepoRunner struct {
	blocked string
	base    KuboRunner
}

func (r denyKuboRepoRunner) Run(ctx context.Context, binary, repo string, args ...string) ([]byte, error) {
	if repo == r.blocked {
		return nil, fmt.Errorf("publisher repository intentionally unavailable after export")
	}
	return r.base.Run(ctx, binary, repo, args...)
}

func TestKuboPortableSecondOperatorUpdateFromExport(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise the pinned local Kubo executable")
	}
	ctx := context.Background()
	root := t.TempDir()
	artifact := filepath.Join("..", "..", "..", "examples", "reference")
	first := KuboAdapter{Binary: binary, Repo: filepath.Join(root, "operator-one"), Entry: "site/index.html", Gate: Gate{Mode: GateStub}}
	v1, err := first.Deploy(ctx, Artifact{Path: artifact, Name: "portable-site", DeploymentID: "portable-site"})
	if err != nil {
		t.Fatal(err)
	}
	firstNames := KuboIPNSAdapter{Binary: binary, Repo: first.Repo, Gate: first.Gate}
	name := "ci1-portable-site"
	if _, err := firstNames.DeployStored(ctx, name, v1); err != nil {
		t.Fatal(err)
	}
	v1Repo, err := first.contentRepo(v1.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	portableDir := filepath.Join(root, "portable-export")
	if err := os.Mkdir(portableDir, 0o700); err != nil {
		t.Fatal(err)
	}
	carPath := filepath.Join(portableDir, "site.car")
	carBytes, err := first.run(ctx, v1Repo, "dag", "export", v1.CID)
	if err != nil || len(carBytes) == 0 {
		t.Fatalf("export pinned site to CAR: bytes=%d err=%v", len(carBytes), err)
	}
	if err := os.WriteFile(carPath, carBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(portableDir, "ipns-authority.pem")
	if _, err := firstNames.run(ctx, v1.RepoID, "key", "export", "--format=pem-pkcs8-cleartext", "--output="+keyPath, name); err != nil {
		t.Fatalf("export task-local test authority: %v", err)
	}
	keyInfo, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat portable test authority: %v", err)
	}
	if keyInfo.Mode().Perm() != 0o600 {
		t.Fatalf("portable test authority permissions=%v; require owner-only 0600", keyInfo.Mode().Perm())
	}
	defer os.Remove(keyPath)

	// From this line on, a runner refuses every command against operator one's
	// content repository. The successor uses only the CAR and test authority.
	secondRunner := denyKuboRepoRunner{blocked: v1Repo, base: execKuboRunner{}}
	second := KuboAdapter{Binary: binary, Repo: filepath.Join(root, "operator-two"), Entry: "site/index.html", Gate: Gate{Mode: GateStub}, Runner: secondRunner}
	imported, err := second.Deploy(ctx, Artifact{Path: carPath, Name: "portable-site-v1", DeploymentID: "portable-site"})
	if err != nil || imported.CID != v1.CID {
		t.Fatalf("second operator imported root %s, want %s; err=%v", imported.CID, v1.CID, err)
	}
	secondRepo, err := second.contentRepo(imported.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	secondNames := KuboIPNSAdapter{Binary: binary, Repo: second.Repo, Gate: second.Gate, Runner: secondRunner}
	if _, err := second.run(ctx, secondRepo, "key", "import", "--format=pem-pkcs8-cleartext", name, keyPath); err != nil {
		t.Fatalf("second operator imported test authority: %v", err)
	}
	if _, err := second.run(ctx, secondRepo, "name", "publish", "--allow-offline", "--resolve=false", "--key="+name, "/ipfs/"+imported.CID); err != nil {
		t.Fatalf("second operator restored local v1 name: %v", err)
	}
	namedV1 := NamedContent{Provider: secondNames.Name(), Name: name, Target: imported.URI, RepoID: imported.RepoID}
	if got, err := secondNames.Resolve(ctx, namedV1); err != nil || got != imported.URI {
		t.Fatalf("second operator resolved v1=%s, want %s; err=%v", got, imported.URI, err)
	}

	v3Dir := filepath.Join(root, "site-v3")
	if err := os.Mkdir(v3Dir, 0o700); err != nil {
		t.Fatal(err)
	}
	v3Site := filepath.Join(v3Dir, "site")
	if err := os.Mkdir(v3Site, 0o700); err != nil {
		t.Fatal(err)
	}
	v3Bytes := []byte("<!doctype html><title>CI1 local second operator v3</title><h1>v3 restored from export</h1>\n")
	if err := os.WriteFile(filepath.Join(v3Site, "index.html"), v3Bytes, 0o600); err != nil {
		t.Fatal(err)
	}
	v3, err := second.Deploy(ctx, Artifact{Path: v3Dir, Name: "portable-site-v3", DeploymentID: "portable-site"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := secondNames.run(ctx, v3.RepoID, "name", "publish", "--allow-offline", "--resolve=false", "--key="+name, "/ipfs/"+v3.CID); err != nil {
		t.Fatalf("second operator published v3: %v", err)
	}
	namedV3 := NamedContent{Provider: secondNames.Name(), Name: name, Target: v3.URI, RepoID: v3.RepoID}
	resolved, err := secondNames.Resolve(ctx, namedV3)
	if err != nil || resolved != v3.URI {
		t.Fatalf("second operator resolved v3=%s, want %s; err=%v", resolved, v3.URI, err)
	}
	got, err := second.Resolve(ctx, v3)
	if err != nil || string(got) != string(v3Bytes) {
		t.Fatalf("second operator v3 bytes=%q, want %q; err=%v", got, v3Bytes, err)
	}
	t.Logf("same-host second operator restored v1 from a %d-byte CAR and owner-only IPNS-key export, then published and resolved v3 (%s) with exact bytes while all source-publisher repo access was refused", len(carBytes), v3.CID)
}

func TestKuboProviderRefusalHookPreventsOfflineEffects(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise the provider refusal hook against managed offline Kubo")
	}
	root := t.TempDir()
	artifact := filepath.Join(root, "reference")
	if err := os.Mkdir(artifact, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifact, "index.html"), []byte("synthetic refusal fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "kubo-repos")
	faults := NewFaults()
	if err := faults.Set("kubo", FaultRefuse); err != nil {
		t.Fatal(err)
	}
	service, err := NewService(Gate{Mode: GateStub}, faults, KuboAdapter{Binary: binary, Repo: repo, Entry: "index.html", Gate: Gate{Mode: GateStub}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Deploy(context.Background(), "refused-kubo", Artifact{Path: artifact, Name: "reference"}, "local-reference"); err == nil || !strings.Contains(err.Error(), "provider kubo refused") {
		t.Fatalf("refusal error=%v", err)
	}
	if _, err := os.Stat(repo); !os.IsNotExist(err) {
		t.Fatalf("refused storage provider left a repository: %v", err)
	}
}
