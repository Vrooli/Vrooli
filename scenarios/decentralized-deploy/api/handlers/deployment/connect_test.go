package deployment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	core "decentralized-deploy/internal/deployment"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	deploymentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment"
	deploymentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment/deployment_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

type connectStorage struct{}

func (connectStorage) Name() string { return "test-storage" }
func (s connectStorage) Deploy(_ context.Context, artifact core.Artifact) (core.StoredContent, error) {
	provider := artifact.StorageProvider
	if provider == "" {
		provider = s.Name()
	}
	return core.StoredContent{Provider: provider, CID: "bafy-connect", URI: "ipfs://bafy-connect"}, nil
}

type loseFirstUpdateReply struct {
	base core.KuboIPNSAdapter
	lost bool
}

func (a *loseFirstUpdateReply) Name() string { return a.base.Name() }
func (a *loseFirstUpdateReply) SupportsStored(content core.StoredContent) bool {
	return a.base.SupportsStored(content)
}
func (a *loseFirstUpdateReply) Deploy(ctx context.Context, name, target string) (core.NamedContent, error) {
	return a.base.Deploy(ctx, name, target)
}
func (a *loseFirstUpdateReply) DeployStored(ctx context.Context, name string, content core.StoredContent) (core.NamedContent, error) {
	return a.base.DeployStored(ctx, name, content)
}
func (a *loseFirstUpdateReply) UpdateStored(ctx context.Context, named core.NamedContent, content core.StoredContent) (core.NamedContent, error) {
	updated, err := a.base.UpdateStored(ctx, named, content)
	if err != nil || a.lost {
		return updated, err
	}
	a.lost = true
	return core.NamedContent{}, errors.New("injected lost reply after local IPNS update")
}
func (a *loseFirstUpdateReply) Renew(ctx context.Context, named core.NamedContent) error {
	return a.base.Renew(ctx, named)
}
func (a *loseFirstUpdateReply) Teardown(ctx context.Context, named core.NamedContent) error {
	return a.base.Teardown(ctx, named)
}
func (a *loseFirstUpdateReply) Resolve(ctx context.Context, named core.NamedContent) (string, error) {
	return a.base.Resolve(ctx, named)
}

func makeKuboCAR(t *testing.T, binary, artifactRoot string) []byte {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "car-builder")
	run := func(args ...string) []byte {
		command := exec.Command(binary, append([]string{"--offline", "--repo-dir=" + repo}, args...)...)
		output, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("Kubo command %v failed: %v\n%s", args, err, output)
		}
		return output
	}
	run("init", "--profile=test")
	cid := strings.TrimSpace(string(run("add", "--recursive", "--quieter", "--cid-version=1", artifactRoot)))
	if cid == "" || strings.ContainsAny(cid, "\r\n ") {
		t.Fatalf("Kubo returned invalid artifact root CID %q", cid)
	}
	return run("dag", "export", cid)
}
func (connectStorage) Renew(context.Context, core.StoredContent) error    { return nil }
func (connectStorage) Teardown(context.Context, core.StoredContent) error { return nil }
func (connectStorage) Resolve(context.Context, core.StoredContent) ([]byte, error) {
	return []byte("connect reference bytes"), nil
}

func TestDeploymentConnectLifecycle(t *testing.T) {
	service, err := core.NewService(core.Gate{Mode: core.GateStub}, core.NewFaults(), connectStorage{})
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	ConnectModule(service, service.Records, "/fixtures/reference").Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, server.URL)

	deployed, err := client.Deploy(context.Background(), connect.NewRequest(&deploymentv1.DeployRequest{Id: "connect-1", Name: "reference.eth", ComputeReference: "compute://manager/ref-1", StorageProvider: "turbo-sandbox"}))
	if err != nil || deployed.Msg.GetDeployment().GetContentUri() != "ipfs://bafy-connect" || deployed.Msg.GetDeployment().GetComputeReference() != "compute://manager/ref-1" || deployed.Msg.GetDeployment().GetStorageProvider() != "turbo-sandbox" {
		t.Fatalf("deploy=%v err=%v", deployed, err)
	}
	resolved, err := client.Resolve(context.Background(), connect.NewRequest(&deploymentv1.ResolveRequest{Id: "connect-1"}))
	if err != nil || string(resolved.Msg.GetContent()) != "connect reference bytes" {
		t.Fatalf("resolve=%v err=%v", resolved, err)
	}
	renewed, err := client.Renew(context.Background(), connect.NewRequest(&deploymentv1.RenewRequest{Id: "connect-1"}))
	if err != nil || renewed.Msg.GetDeployment().GetState() != "renewed" {
		t.Fatalf("renew=%v err=%v", renewed, err)
	}
	teardown, err := client.Teardown(context.Background(), connect.NewRequest(&deploymentv1.TeardownRequest{Id: "connect-1"}))
	if err != nil || teardown.Msg.GetDeployment().GetState() != "torn-down" {
		t.Fatalf("teardown=%v err=%v", teardown, err)
	}
	got, err := client.Get(context.Background(), connect.NewRequest(&deploymentv1.GetRequest{Id: "connect-1"}))
	if err != nil || got.Msg.GetDeployment().GetState() != "torn-down" {
		t.Fatalf("get=%v err=%v", got, err)
	}
}

func TestDeploymentConnectRealKuboReferenceLifecycle(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise the Connect lifecycle against managed offline Kubo")
	}
	scenarioRoot := filepath.Clean(filepath.Join("..", "..", ".."))
	artifactRoot := filepath.Join(scenarioRoot, "examples", "reference")
	expected, err := os.ReadFile(filepath.Join(artifactRoot, "site", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Join(t.TempDir(), "kubo-repos")
	storage := core.KuboAdapter{Binary: binary, Repo: repoRoot, Entry: "site/index.html", Gate: core.Gate{Mode: core.GateStub}}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "records.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	records, err := core.NewSQLRecordRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := core.NewServiceWithRecords(core.Gate{Mode: core.GateStub}, core.NewFaults(), storage, records,
		core.KuboIPNSAdapter{Binary: binary, Repo: repoRoot, Gate: core.Gate{Mode: core.GateStub}})
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	ConnectModule(service, service.Records, artifactRoot).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, server.URL)
	ctx := context.Background()
	deployed, err := client.Deploy(ctx, connect.NewRequest(&deploymentv1.DeployRequest{Id: "connect-real-kubo", Name: "ci1-real-site"}))
	if err != nil {
		t.Fatal(err)
	}
	if got := deployed.Msg.GetDeployment(); got.GetState() != "deployed" || got.GetComputeReference() != "" || got.GetContentUri() == "" || len(got.GetNames()) != 1 || got.GetNames()[0].GetProvider() != "kubo-ipns" {
		t.Fatalf("deployment receipt=%+v", got)
	}
	resolved, err := client.Resolve(ctx, connect.NewRequest(&deploymentv1.ResolveRequest{Id: "connect-real-kubo"}))
	if err != nil || string(resolved.Msg.GetContent()) != string(expected) {
		got := 0
		if resolved != nil && resolved.Msg != nil {
			got = len(resolved.Msg.GetContent())
		}
		t.Fatalf("resolved=%d bytes want=%d err=%v", got, len(expected), err)
	}
	if got := resolved.Msg.GetDeployment().GetEntryPath(); got != "site/index.html" {
		t.Fatalf("default entry path=%q want site/index.html", got)
	}
	secondExpected, err := os.ReadFile(filepath.Join(artifactRoot, "site-two", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := client.Deploy(ctx, connect.NewRequest(&deploymentv1.DeployRequest{
		Id: "connect-real-kubo-site-two", Name: "ci1-real-site-two", EntryPath: "site-two/index.html",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := second.Msg.GetDeployment(); got.GetEntryPath() != "site-two/index.html" || got.GetNames()[0].GetProvider() != "kubo-ipns" {
		t.Fatalf("second site receipt=%+v", got)
	}
	secondResolved, err := client.Resolve(ctx, connect.NewRequest(&deploymentv1.ResolveRequest{Id: "connect-real-kubo-site-two"}))
	if err != nil || string(secondResolved.Msg.GetContent()) != string(secondExpected) {
		got := 0
		if secondResolved != nil && secondResolved.Msg != nil {
			got = len(secondResolved.Msg.GetContent())
		}
		t.Fatalf("second site resolved=%d bytes want=%d err=%v", got, len(secondExpected), err)
	}
	if _, err := client.Deploy(ctx, connect.NewRequest(&deploymentv1.DeployRequest{
		Id: "connect-invalid-entry", Name: "bad-site", EntryPath: "../outside.html",
	})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("escaping entry path error=%v, want invalid argument", err)
	}
	renewed, err := client.Renew(ctx, connect.NewRequest(&deploymentv1.RenewRequest{Id: "connect-real-kubo"}))
	if err != nil || renewed.Msg.GetDeployment().GetState() != "renewed" {
		t.Fatalf("renew receipt=%v err=%v", renewed, err)
	}
	if _, err := client.Teardown(ctx, connect.NewRequest(&deploymentv1.TeardownRequest{Id: "connect-real-kubo"})); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Teardown(ctx, connect.NewRequest(&deploymentv1.TeardownRequest{Id: "connect-real-kubo-site-two"})); err != nil {
		t.Fatal(err)
	}
	stored, err := service.Records.Get(ctx, "connect-real-kubo")
	if err != nil || stored.State != "torn-down" {
		t.Fatalf("stored receipt=%+v err=%v", stored, err)
	}
	if _, err := os.Stat(repoRoot); !os.IsNotExist(err) {
		t.Fatalf("empty Kubo repo root remains after Connect teardown: %v", err)
	}
	t.Logf("Connect lifecycle deployed both synthetic site paths (%d and %d exact entry bytes) through local IPNS without provisioning compute, renewed the first name and pin, and removed both task-owned Kubo repos", len(expected), len(secondExpected))
}

func TestDeploymentConnectUpdateReplayRollbackAndCAS(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise staged Connect updates against managed offline Kubo")
	}
	scenarioRoot := filepath.Clean(filepath.Join("..", "..", ".."))
	artifactRoot := filepath.Join(scenarioRoot, "examples", "reference")
	rootDir := t.TempDir()
	repoRoot := filepath.Join(rootDir, "kubo-repos")
	storage := core.KuboAdapter{Binary: binary, Repo: repoRoot, Entry: "site/index.html", Gate: core.Gate{Mode: core.GateStub}}
	baseNames := core.KuboIPNSAdapter{Binary: binary, Repo: repoRoot, Gate: core.Gate{Mode: core.GateStub}}
	names := &loseFirstUpdateReply{base: baseNames}
	db, err := sql.Open("sqlite", filepath.Join(rootDir, "records.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(core.Schema()); err != nil {
		t.Fatal(err)
	}
	records, err := core.NewSQLRecordRepository(db)
	if err != nil {
		t.Fatal(err)
	}
	service, err := core.NewServiceWithRecords(core.Gate{Mode: core.GateStub}, core.NewFaults(), storage, records, names)
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	ConnectModule(service, service.Records, artifactRoot).Mount(router)
	server := httptest.NewServer(router)
	defer server.Close()
	client := deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, server.URL)
	ctx := context.Background()

	v1, err := client.Deploy(ctx, connect.NewRequest(&deploymentv1.DeployRequest{Id: "connect-update-site", Name: "ci1-update-site"}))
	if err != nil {
		t.Fatal(err)
	}
	v1Bytes, err := os.ReadFile(filepath.Join(artifactRoot, "site", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	v2Dir := filepath.Join(rootDir, "v2")
	v3Dir := filepath.Join(rootDir, "v3")
	for _, dir := range []string{filepath.Join(v2Dir, "site"), filepath.Join(v3Dir, "site")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	v2Bytes := []byte("<!doctype html><title>CI1 v2</title><h1>version two</h1>\n")
	v3Bytes := []byte("<!doctype html><title>CI1 v3</title><h1>version three</h1>\n")
	if err := os.WriteFile(filepath.Join(v2Dir, "site", "index.html"), v2Bytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v3Dir, "site", "index.html"), v3Bytes, 0o600); err != nil {
		t.Fatal(err)
	}
	v1CAR := makeKuboCAR(t, binary, artifactRoot)
	v2CAR := makeKuboCAR(t, binary, v2Dir)
	v3CAR := makeKuboCAR(t, binary, v3Dir)

	v2Request := &deploymentv1.UpdateRequest{Id: "connect-update-site", UpdateId: "update-v2", ExpectedContentId: v1.Msg.GetDeployment().GetContentId(), EntryPath: "site/index.html", ArtifactCar: v2CAR}
	if _, err := client.Update(ctx, connect.NewRequest(v2Request)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("lost-reply v2 update error=%v, want failed precondition", err)
	}
	pending, err := client.Get(ctx, connect.NewRequest(&deploymentv1.GetRequest{Id: "connect-update-site"}))
	if err != nil || pending.Msg.GetDeployment().GetState() != "updating" || pending.Msg.GetDeployment().GetPendingContentId() == "" {
		t.Fatalf("pending update receipt=%v err=%v", pending, err)
	}
	if _, err := client.Resolve(ctx, connect.NewRequest(&deploymentv1.ResolveRequest{Id: "connect-update-site"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("resolve during pending update=%v, want failed precondition", err)
	}
	// Recreate the service and Connect handler over the same durable record
	// store. The local IPNS effect happened before the reply was lost.
	server.Close()
	restartedNames := &loseFirstUpdateReply{base: baseNames, lost: true}
	restartedService, err := core.NewServiceWithRecords(core.Gate{Mode: core.GateStub}, core.NewFaults(), storage, records, restartedNames)
	if err != nil {
		t.Fatal(err)
	}
	restartedRouter := mux.NewRouter()
	ConnectModule(restartedService, restartedService.Records, artifactRoot).Mount(restartedRouter)
	restartedServer := httptest.NewServer(restartedRouter)
	defer restartedServer.Close()
	restartedClient := deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, restartedServer.URL)
	v2, err := restartedClient.Update(ctx, connect.NewRequest(v2Request))
	if err != nil || v2.Msg.GetDeployment().GetState() != "updated" || v2.Msg.GetDeployment().GetContentId() == v1.Msg.GetDeployment().GetContentId() {
		t.Fatalf("exact replay did not converge to v2: response=%v err=%v", v2, err)
	}
	v2Resolved, err := restartedClient.Resolve(ctx, connect.NewRequest(&deploymentv1.ResolveRequest{Id: "connect-update-site"}))
	if err != nil || string(v2Resolved.Msg.GetContent()) != string(v2Bytes) {
		t.Fatalf("v2 resolved bytes=%q err=%v", v2Resolved.Msg.GetContent(), err)
	}
	if replay, err := restartedClient.Update(ctx, connect.NewRequest(v2Request)); err != nil || replay.Msg.GetDeployment().GetContentId() != v2.Msg.GetDeployment().GetContentId() {
		t.Fatalf("committed idempotent replay=%v err=%v", replay, err)
	}
	stale := &deploymentv1.UpdateRequest{Id: "connect-update-site", UpdateId: "stale-v3", ExpectedContentId: v1.Msg.GetDeployment().GetContentId(), EntryPath: "site/index.html", ArtifactCar: v3CAR}
	if _, err := restartedClient.Update(ctx, connect.NewRequest(stale)); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("stale compare-and-swap error=%v, want failed precondition", err)
	}

	rollback, err := restartedClient.Update(ctx, connect.NewRequest(&deploymentv1.UpdateRequest{Id: "connect-update-site", UpdateId: "rollback-v1", ExpectedContentId: v2.Msg.GetDeployment().GetContentId(), EntryPath: "site/index.html", ArtifactCar: v1CAR}))
	if err != nil || rollback.Msg.GetDeployment().GetState() != "updated" || rollback.Msg.GetDeployment().GetContentId() != v1.Msg.GetDeployment().GetContentId() {
		t.Fatalf("rollback to v1=%v err=%v", rollback, err)
	}
	v3, err := restartedClient.Update(ctx, connect.NewRequest(&deploymentv1.UpdateRequest{Id: "connect-update-site", UpdateId: "publish-v3", ExpectedContentId: rollback.Msg.GetDeployment().GetContentId(), EntryPath: "site/index.html", ArtifactCar: v3CAR}))
	if err != nil || v3.Msg.GetDeployment().GetState() != "updated" {
		t.Fatalf("publish v3=%v err=%v", v3, err)
	}
	v3Resolved, err := restartedClient.Resolve(ctx, connect.NewRequest(&deploymentv1.ResolveRequest{Id: "connect-update-site"}))
	if err != nil || string(v3Resolved.Msg.GetContent()) != string(v3Bytes) {
		t.Fatalf("v3 resolved bytes=%q err=%v", v3Resolved.Msg.GetContent(), err)
	}
	if _, err := restartedClient.Teardown(ctx, connect.NewRequest(&deploymentv1.TeardownRequest{Id: "connect-update-site"})); err != nil {
		t.Fatal(err)
	}
	t.Logf("Connect update staged immutable v2 CAR, recovered lost name-publish reply by exact replay, refused stale prior CID, rolled back to v1 then published v3; v1=%d v2=%d v3=%d bytes", len(v1Bytes), len(v2Bytes), len(v3Bytes))
}

func TestDeploymentCLIPortableSecondOperatorRestoresV1PublishesV3AfterPublisherCut(t *testing.T) {
	binary := os.Getenv("CI1_KUBO_BINARY")
	if binary == "" {
		t.Skip("set CI1_KUBO_BINARY to exercise the portable CLI handoff against managed offline Kubo")
	}
	scenarioRoot := filepath.Clean(filepath.Join("..", "..", ".."))
	artifactRoot := filepath.Join(scenarioRoot, "examples", "reference")
	root := t.TempDir()
	cliPath := filepath.Join(root, "decentralized-deploy")
	build := exec.Command("go", "build", "-o", cliPath, ".")
	build.Dir = filepath.Join(scenarioRoot, "cli")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build supported scenario CLI: %v\n%s", err, output)
	}

	originalRoot := filepath.Join(root, "operator-one")
	originalRepo := filepath.Join(originalRoot, "kubo")
	originalDBPath := filepath.Join(originalRoot, "records.sqlite")
	originalServer, originalDB := newPortableHandoffServer(t, binary, artifactRoot, originalRepo, originalDBPath)
	originalURL := originalServer.URL
	deploymentID := "ci1-portable-handoff"
	name := "ci1-portable-handoff-name"
	if output := runPortableCLI(t, cliPath, originalURL, "deployment", "deploy", "--id", deploymentID, "--name", name, "--storage-provider", "kubo", "--entry-path", "site/index.html"); !strings.Contains(output, deploymentID) {
		t.Fatalf("supported CLI deploy did not report the deployment:\n%s", output)
	}
	originalClient := deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, originalURL)
	v1Receipt, err := originalClient.Get(context.Background(), connect.NewRequest(&deploymentv1.GetRequest{Id: deploymentID}))
	if err != nil {
		t.Fatal(err)
	}
	v1 := v1Receipt.Msg.GetDeployment()
	v1Resolved, err := originalClient.Resolve(context.Background(), connect.NewRequest(&deploymentv1.ResolveRequest{Id: deploymentID}))
	if err != nil || len(v1Resolved.Msg.GetContent()) == 0 {
		t.Fatalf("original v1 resolve failed: %v", err)
	}
	v1Bytes := append([]byte(nil), v1Resolved.Msg.GetContent()...)

	handoffDir := filepath.Join(root, "operator-handoff")
	if err := os.Mkdir(handoffDir, 0o700); err != nil {
		t.Fatal(err)
	}
	portablePath := filepath.Join(handoffDir, "portable.json")
	exportOutput := runPortableCLI(t, cliPath, originalURL, "deployment", "export", "--id", deploymentID, "--output", portablePath)
	if !strings.Contains(exportOutput, "private portable file") {
		t.Fatalf("supported CLI export did not report completion:\n%s", exportOutput)
	}
	portableInfo, err := os.Lstat(portablePath)
	if err != nil || !portableInfo.Mode().IsRegular() || portableInfo.Mode().Perm() != 0o600 {
		t.Fatalf("portable file must be owner-only 0600: info=%v err=%v", portableInfo, err)
	}
	portableJSON, err := os.ReadFile(portablePath)
	if err != nil {
		t.Fatal(err)
	}
	portable := &deploymentv1.PortableDeployment{}
	if err := protojson.Unmarshal(portableJSON, portable); err != nil {
		t.Fatalf("decode exported portable metadata: %v", err)
	}
	if portable.GetDeployment().GetContentId() != v1.GetContentId() || portable.GetDeployment().GetNames()[0].GetName() != name || len(portable.GetArtifactCar()) == 0 || len(portable.GetNameAuthorities()) != 1 {
		t.Fatalf("portable package does not bind exported v1 and authority: %+v", portable.GetDeployment())
	}
	carDigest := sha256.Sum256(portable.GetArtifactCar())
	authority := portable.GetNameAuthorities()[0].GetAuthorityBytes()
	authorityDigest := sha256.Sum256(authority)
	if portable.GetArtifactCarSha256() != hex.EncodeToString(carDigest[:]) || portable.GetNameAuthorities()[0].GetAuthoritySha256() != hex.EncodeToString(authorityDigest[:]) {
		t.Fatal("portable CAR or name authority checksum does not match exported bytes")
	}

	// The original API, database and complete Kubo repository are made
	// unavailable before a fresh second operator restores from the package.
	originalServer.Close()
	if err := originalDB.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(originalRoot); err != nil {
		t.Fatalf("remove original publisher database and Kubo mount: %v", err)
	}
	if _, err := os.Stat(originalRoot); !os.IsNotExist(err) {
		t.Fatalf("original publisher state remains available after cut: %v", err)
	}
	if _, err := http.Get(originalURL + deploymentconnect.DeploymentServiceGetProcedure); err == nil {
		t.Fatal("original API listener remained reachable after publisher cut")
	}

	secondRoot := filepath.Join(root, "operator-two")
	secondRepo := filepath.Join(secondRoot, "kubo")
	secondDBPath := filepath.Join(secondRoot, "records.sqlite")
	secondServer, secondDB := newPortableHandoffServer(t, binary, artifactRoot, secondRepo, secondDBPath)
	defer func() {
		secondServer.Close()
		_ = secondDB.Close()
	}()
	secondClient := deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, secondServer.URL)
	corrupt := proto.Clone(portable).(*deploymentv1.PortableDeployment)
	corrupt.ArtifactCar[0] ^= 0xff
	if _, err := secondClient.Restore(context.Background(), connect.NewRequest(&deploymentv1.RestoreRequest{Portable: corrupt})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("restore with a CAR checksum mismatch error=%v, want failed precondition", err)
	}
	if _, err := os.Stat(secondRepo); !os.IsNotExist(err) {
		t.Fatalf("invalid portable package created second-operator Kubo state: %v", err)
	}
	restoreOutput := runPortableCLI(t, cliPath, secondServer.URL, "deployment", "restore", "--file", portablePath)
	if !strings.Contains(restoreOutput, deploymentID) {
		t.Fatalf("supported CLI restore did not report the deployment:\n%s", restoreOutput)
	}
	v1AfterRestore, err := secondClient.Resolve(context.Background(), connect.NewRequest(&deploymentv1.ResolveRequest{Id: deploymentID}))
	if err != nil || string(v1AfterRestore.Msg.GetContent()) != string(v1Bytes) {
		t.Fatalf("second operator did not restore exact v1 bytes: err=%v", err)
	}
	// The local API owns access to the second operator's repo while it serves
	// requests. Close that exact isolated service and DB before opening its repo
	// with Kubo's offline gateway; the existing shared scenario is never used.
	secondServer.Close()
	if err := secondDB.Close(); err != nil {
		t.Fatalf("close second operator DB before browser capture: %v", err)
	}
	browserEvidenceDir := os.Getenv("CI1_PORTABLE_BROWSER_EVIDENCE_DIR")
	if browserEvidenceDir == "" {
		browserEvidenceDir = t.TempDir()
	}
	browserReceipt := capturePortableBrowserRoutes(t, binary, secondRepo, name, v1.GetContentId(), browserEvidenceDir)
	// Reopen the same second-operator SQLite/Kubo state after the gateway is
	// stopped so the supported CLI can continue to v3.
	secondServer, secondDB = newPortableHandoffServer(t, binary, artifactRoot, secondRepo, secondDBPath)
	secondClient = deploymentconnect.NewDeploymentServiceClient(http.DefaultClient, secondServer.URL)

	v3Bytes := []byte("<!doctype html><title>CI1 portable v3</title><h1>second operator published v3</h1>\n")
	v3Root := filepath.Join(root, "v3", "site")
	if err := os.MkdirAll(v3Root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(v3Root, "index.html"), v3Bytes, 0o600); err != nil {
		t.Fatal(err)
	}
	v3CAR := makeKuboCAR(t, binary, filepath.Dir(v3Root))
	v3CARPath := filepath.Join(root, "v3.car")
	if err := os.WriteFile(v3CARPath, v3CAR, 0o600); err != nil {
		t.Fatal(err)
	}
	updateOutput := runPortableCLI(t, cliPath, secondServer.URL, "deployment", "update", "--id", deploymentID, "--update-id", "second-operator-v3", "--expected-content-id", v1.GetContentId(), "--car-file", v3CARPath, "--entry-path", "site/index.html")
	if !strings.Contains(updateOutput, "Updated deployment "+deploymentID) {
		t.Fatalf("supported CLI update did not publish v3:\n%s", updateOutput)
	}
	v3Resolved, err := secondClient.Resolve(context.Background(), connect.NewRequest(&deploymentv1.ResolveRequest{Id: deploymentID}))
	if err != nil || string(v3Resolved.Msg.GetContent()) != string(v3Bytes) {
		t.Fatalf("second operator did not resolve exact v3 bytes: err=%v", err)
	}
	portableDigest := sha256.Sum256(portableJSON)
	v3Digest := sha256.Sum256(v3Bytes)
	if v3Resolved.Msg.GetDeployment().GetNames()[0].GetTarget() == v1.GetContentUri() {
		t.Fatal("IPNS name remained at v1 after second-operator v3 update")
	}

	teardownOutput := runPortableCLI(t, cliPath, secondServer.URL, "deployment", "teardown", deploymentID)
	if !strings.Contains(teardownOutput, deploymentID) {
		t.Fatalf("second operator cleanup did not report teardown:\n%s", teardownOutput)
	}
	if err := os.Remove(portablePath); err != nil {
		t.Fatalf("remove owner-only portable package after v3 verification: %v", err)
	}
	if _, err := os.Stat(secondRepo); !os.IsNotExist(err) {
		t.Fatalf("second operator Kubo repo remains after teardown: %v", err)
	}
	t.Logf("portable scenario CLI/API handoff: export bytes=%d sha256=%x mode=0600; record id=%s state=%s provider=%s name_provider=%s name=%s target=%s content_uri=%s entry_path=%s v1cid=%s v1bytes=%d; CAR bytes=%d sha256=%s; IPNS authority bytes=%d sha256=%s; source API/DB/repo cut before restore; second operator restored exact v1 and cold browser captured name=%s peer=%s CID=%s routes=%d, then reopened its API and updated via CLI to v3 cid=%s bytes=%d sha256=%x, then tore down local state and deleted the owner-only package; host/volume shared", len(portableJSON), portableDigest, v1.GetId(), v1.GetState(), v1.GetStorageProvider(), v1.GetNames()[0].GetProvider(), name, v1.GetNames()[0].GetTarget(), v1.GetContentUri(), v1.GetEntryPath(), v1.GetContentId(), len(v1Bytes), len(portable.GetArtifactCar()), portable.GetArtifactCarSha256(), len(authority), hex.EncodeToString(authorityDigest[:]), browserReceipt.Name, browserReceipt.PeerID, browserReceipt.CID, len(browserReceipt.Routes), v3Resolved.Msg.GetDeployment().GetContentId(), len(v3Bytes), v3Digest)
}

type portableBrowserRoute struct {
	Kind           string `json:"kind"`
	URL            string `json:"url"`
	ExpectedMarker string `json:"expected_marker"`
	MarkerPresent  bool   `json:"marker_present"`
	ChromeExit     int    `json:"chrome_exit"`
	Bytes          int    `json:"bytes"`
	SHA256         string `json:"sha256"`
	StderrSHA256   string `json:"stderr_sha256"`
	ProfileEmpty   bool   `json:"profile_empty_before"`
	ProfileRemoved bool   `json:"profile_removed_after"`
}

type portableBrowserReceipt struct {
	Name       string                 `json:"name"`
	PeerID     string                 `json:"peer_id"`
	CID        string                 `json:"cid"`
	Resolution string                 `json:"resolution"`
	Routes     []portableBrowserRoute `json:"routes"`
}

func capturePortableBrowserRoutes(t *testing.T, binary, repoRoot, name, expectedCID, evidenceDir string) portableBrowserReceipt {
	t.Helper()
	if err := os.MkdirAll(evidenceDir, 0o700); err != nil {
		t.Fatalf("create portable browser evidence dir: %v", err)
	}
	port := func() int {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("allocate loopback port: %v", err)
		}
		defer listener.Close()
		return listener.Addr().(*net.TCPAddr).Port
	}
	apiPort, gatewayPort := port(), port()
	for address, value := range map[string]string{
		"Addresses.API":     fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", apiPort),
		"Addresses.Gateway": fmt.Sprintf("/ip4/127.0.0.1/tcp/%d", gatewayPort),
	} {
		if output, err := exec.Command(binary, "--repo-dir="+repoRoot, "config", address, value).CombinedOutput(); err != nil {
			t.Fatalf("configure isolated Kubo %s: %v: %s", address, err, output)
		}
	}
	if output, err := exec.Command(binary, "--repo-dir="+repoRoot, "config", "--json", "Addresses.Swarm", "[]").CombinedOutput(); err != nil {
		t.Fatalf("disable isolated Kubo Swarm: %v: %s", err, output)
	}
	if output, err := exec.Command(binary, "--repo-dir="+repoRoot, "config", "Routing.Type", "none").CombinedOutput(); err != nil {
		t.Fatalf("disable isolated Kubo routing: %v: %s", err, output)
	}
	logFile, err := os.Create(filepath.Join(evidenceDir, "portable-browser-kubo-daemon.log"))
	if err != nil {
		t.Fatalf("create isolated Kubo daemon log: %v", err)
	}
	defer logFile.Close()
	daemon := exec.Command(binary, "--offline", "--repo-dir="+repoRoot, "daemon")
	daemon.Stdout, daemon.Stderr = logFile, logFile
	if err := daemon.Start(); err != nil {
		t.Fatalf("start offline Kubo gateway on second-operator repo: %v", err)
	}
	defer func() {
		if daemon.Process != nil {
			_ = daemon.Process.Signal(os.Interrupt)
			_ = daemon.Wait()
		}
	}()
	apiAddress := net.JoinHostPort("127.0.0.1", strconv.Itoa(apiPort))
	deadline := time.Now().Add(12 * time.Second)
	for {
		conn, dialErr := net.DialTimeout("tcp", apiAddress, 300*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("isolated Kubo API did not start: %v", dialErr)
		}
		time.Sleep(50 * time.Millisecond)
	}
	keyList, err := exec.Command(binary, "--repo-dir="+repoRoot, "key", "list", "-l").CombinedOutput()
	if err != nil {
		t.Fatalf("list restored Kubo IPNS key: %v: %s", err, keyList)
	}
	peerID := ""
	for _, line := range strings.Split(string(keyList), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == name {
			peerID = fields[0]
			break
		}
	}
	if peerID == "" {
		t.Fatalf("restored IPNS authority %q missing after second operator restore: %s", name, keyList)
	}
	resolved, err := exec.Command(binary, "--repo-dir="+repoRoot, "name", "resolve", "--nocache", peerID).CombinedOutput()
	if err != nil || strings.TrimSpace(string(resolved)) != "/ipfs/"+expectedCID {
		t.Fatalf("restored IPNS name resolve=%q err=%v; expected /ipfs/%s", strings.TrimSpace(string(resolved)), err, expectedCID)
	}
	type routeSpec struct{ kind, path, marker string }
	routes := []routeSpec{{"root", "site/", "Decentralized deployment reference"}, {"nested", "site/docs/", "Deployment guide"}, {"asset", "site/assets/site.css", "color-scheme: light"}}
	receipt := portableBrowserReceipt{Name: name, PeerID: peerID, CID: expectedCID, Resolution: strings.TrimSpace(string(resolved)), Routes: make([]portableBrowserRoute, 0, len(routes))}
	for _, route := range routes {
		profile, err := os.MkdirTemp("", "ci1-portable-cold-browser-")
		if err != nil {
			t.Fatalf("create cold Chrome profile: %v", err)
		}
		entries, err := os.ReadDir(profile)
		if err != nil || len(entries) != 0 {
			_ = os.RemoveAll(profile)
			t.Fatalf("Chrome profile was not empty before sample: entries=%d err=%v", len(entries), err)
		}
		url := fmt.Sprintf("http://127.0.0.1:%d/ipns/%s/%s", gatewayPort, peerID, route.path)
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		command := exec.CommandContext(ctx, "/opt/google/chrome/chrome", "--headless", "--disable-gpu", "--no-sandbox", "--disable-background-networking", "--no-proxy-server", "--user-data-dir="+profile, "--dump-dom", url)
		var stdout, stderr bytes.Buffer
		command.Stdout, command.Stderr = &stdout, &stderr
		err = command.Run()
		cancel()
		_ = os.RemoveAll(profile)
		raw, stderrBytes := stdout.Bytes(), stderr.Bytes()
		markerPresent := strings.Contains(string(raw), route.marker)
		routeReceipt := portableBrowserRoute{Kind: route.kind, URL: url, ExpectedMarker: route.marker, MarkerPresent: markerPresent, Bytes: len(raw), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), StderrSHA256: fmt.Sprintf("%x", sha256.Sum256(stderrBytes)), ProfileEmpty: true, ProfileRemoved: true}
		if err != nil || !markerPresent {
			_ = os.WriteFile(filepath.Join(evidenceDir, "browser-"+route.kind+".html"), raw, 0o600)
			_ = os.WriteFile(filepath.Join(evidenceDir, "browser-"+route.kind+".stderr"), stderrBytes, 0o600)
			t.Fatalf("portable cold browser route failed: %+v err=%v stderr=%s", routeReceipt, err, stderrBytes)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "browser-"+route.kind+".html"), raw, 0o600); err != nil {
			t.Fatalf("retain browser %s bytes: %v", route.kind, err)
		}
		if err := os.WriteFile(filepath.Join(evidenceDir, "browser-"+route.kind+".stderr"), stderrBytes, 0o600); err != nil {
			t.Fatalf("retain browser %s stderr: %v", route.kind, err)
		}
		receipt.Routes = append(receipt.Routes, routeReceipt)
	}
	receiptBytes, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		t.Fatalf("encode portable browser receipt: %v", err)
	}
	if err := os.WriteFile(filepath.Join(evidenceDir, "portable-browser-receipt.json"), append(receiptBytes, '\n'), 0o600); err != nil {
		t.Fatalf("retain portable browser receipt: %v", err)
	}
	return receipt
}

func newPortableHandoffServer(t *testing.T, binary, artifactRoot, repoRoot, databasePath string) (*httptest.Server, *sql.DB) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(databasePath), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(core.Schema()); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	records, err := core.NewSQLRecordRepository(db)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	gate := core.Gate{Mode: core.GateStub}
	kubo := core.KuboAdapter{Binary: binary, Repo: repoRoot, Entry: "site/index.html", Gate: gate}
	storage := core.StorageRouter{Default: "kubo", Adapters: map[string]core.StorageAdapter{"kubo": kubo}}
	names := core.KuboIPNSAdapter{Binary: binary, Repo: repoRoot, Gate: gate}
	service, err := core.NewServiceWithRecords(gate, core.NewFaults(), storage, records, names)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	router := mux.NewRouter()
	ConnectModule(service, records, artifactRoot).Mount(router)
	return httptest.NewServer(router), db
}

func runPortableCLI(t *testing.T, cliPath, apiURL string, args ...string) string {
	t.Helper()
	command := exec.Command(cliPath, append([]string{"--api-base", apiURL}, args...)...)
	command.Env = withoutEnvironmentKey(os.Environ(), "API_BASE_URL")
	command.Env = withoutEnvironmentKey(command.Env, "VITE_API_BASE_URL")
	command.Env = append(command.Env, "API_BASE_URL="+apiURL)
	command.Env = append(command.Env, "VITE_API_BASE_URL="+apiURL)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("scenario CLI `%s` failed: %v\n%s", fmt.Sprintf("%s %s", filepath.Base(cliPath), strings.Join(args, " ")), err, output)
	}
	return string(output)
}

func withoutEnvironmentKey(environment []string, key string) []string {
	result := make([]string, 0, len(environment)+1)
	prefix := key + "="
	for _, value := range environment {
		if !strings.HasPrefix(value, prefix) {
			result = append(result, value)
		}
	}
	return result
}
