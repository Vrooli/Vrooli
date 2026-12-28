package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/schedule"
	nodestate "github.com/vrooli/platform-go/nodestate"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	artifactsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts/artifacts_v1connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"

	"github.com/vrooli/api-core/scopecatalog"
	artifactsH "vrooli-bridge/handlers/artifacts"
	channelH "vrooli-bridge/handlers/channel"
	credentialgrantH "vrooli-bridge/handlers/credentialgrant"
	pairingH "vrooli-bridge/handlers/pairing"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/cpkeys"
	internalcredentialgrant "vrooli-bridge/internal/credentialgrant"
	"vrooli-bridge/internal/modules"
	"vrooli-bridge/internal/nodeauth"
	internalpairing "vrooli-bridge/internal/pairing"
	"vrooli-bridge/internal/presence"
	internalregistry "vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/server"

	"database/sql"

	_ "modernc.org/sqlite"
)

const (
	homeProcessDir  = "BRIDGE_TEST_HOME_DIR"
	homeProcessAddr = "BRIDGE_TEST_HOME_ADDR"
	homeProcessRepo = "BRIDGE_TEST_HOME_REPO"
	keptProcess     = "BRIDGE_TEST_KEPT_PROCESS"
	// longestProcess ends every process of these tests, whatever went wrong.
	longestProcess = 30 * time.Minute
	ownerToken     = "the-owner"
)

type onlyOwner struct{}

func (onlyOwner) Validate(_ context.Context, token string) (auth.Identity, error) {
	if token != ownerToken {
		return auth.Identity{}, auth.ErrUnauthenticated
	}
	return auth.Identity{OwnerID: "owner", Kind: identity.ActorHuman}, nil
}

// parentGone is closed when the test that started this process is gone. The
// test holds the other end of this process's input, and every system closes
// that when a process ends, however it ends.
func parentGone() <-chan struct{} {
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		_, _ = io.Copy(io.Discard, os.Stdin)
	}()
	return gone
}

// TestKeeperProcess is not a test. It runs a program that knows nothing of
// tests, and ends it when the test is gone or the longest time is over.
func TestKeeperProcess(t *testing.T) {
	program := os.Getenv(keptProcess)
	if program == "" {
		t.Skip("only runs as the keeper of another test's process")
	}
	gone := parentGone()
	require.NoError(t, os.Unsetenv(keptProcess))
	cmd := exec.Command(program, flag.Args()...)
	cmd.Stderr = os.Stderr
	require.NoError(t, cmd.Start())
	fmt.Println(cmd.Process.Pid)
	ended := make(chan struct{})
	go func() { _ = cmd.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-gone:
	case <-time.After(longestProcess):
	}
	_ = cmd.Process.Kill()
	<-ended
	os.Exit(0)
}

// TestHomeProcess is not a test. It is the control plane of the tests below,
// in a process of its own so it can be killed and measured: Bridge's real
// pairing, channel, signing and artifacts modules on a real database.
func TestHomeProcess(t *testing.T) {
	dir := os.Getenv(homeProcessDir)
	if dir == "" {
		t.Skip("only runs as the control plane of another test")
	}
	gone := parentGone()
	go func() { <-gone; os.Exit(0) }()
	db, err := sql.Open("sqlite", filepath.Join(dir, "bridge.db")+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
	require.NoError(t, err)
	require.NoError(t, apidb.EnsureSchemas(context.Background(), db, modules.AllSchemas()...))
	clk, logger := schedule.System(), log.New(os.Stderr, "home: ", log.LstdFlags)
	hub := presence.NewHub(clk)
	keypair, err := cpkeys.LoadOrCreate(filepath.Join(dir, "keys"))
	require.NoError(t, err)
	nodes := internalregistry.NewSQLiteRepository(db, clk)
	catalog, err := scopecatalog.BuildResilient(os.Getenv(homeProcessRepo))
	require.NoError(t, err)
	grants := internalregistry.NewCatalogGrantValidator(catalog)
	registry := internalregistry.NewService(nodes, internalregistry.WithGrantValidator(grants))
	pairingRepo := internalpairing.NewSQLiteRepository(db, clk)
	pairing := internalpairing.NewService(pairingRepo, registrarAdapter{svc: registry}, clk, internalpairing.WithGrantValidator(grants))
	verifier := nodeauth.NewVerifier(pairingRepo)
	transfers := artifactsH.NewFolderService(db, clk.Now, registry, pairingRepo, hub, keypair, filepath.Join(dir, "folder-transfers"), logger)
	transfers.Start(context.Background(), 5*time.Second)
	hub.SetOnlineHook(transfers.NodeOnline)
	artifacts, _, _, _ := artifactsH.Module(db, clk, registry, nil, verifier, logger, artifactsH.NewArtifactPlacementPusher(hub, keypair), transfers)
	credentials := credentialgrantH.NewHandler(credentialgrantH.ModuleDeps{
		Service:  internalcredentialgrant.NewService(internalcredentialgrant.NewSQLiteRepository(db, clk.Now), registryNodeKindResolver{svc: registry}, clk.Now),
		Presence: hub, Signer: keypair, SealingPublicKey: pairing.SealingPublicKey, NodeVerifier: verifier, Logger: logger,
	})
	srv := server.New(server.Deps{Clock: clk, Logger: log.New(io.Discard, "", 0)}, credentialgrantH.Module(credentials),
		channelH.Module(hub, nodes, verifier, logger), artifacts,
		pairingH.Module(pairing, keypair.PublicKeyBase64(), "", nil, verifier, logger))
	listener, err := net.Listen("tcp", os.Getenv(homeProcessAddr))
	require.NoError(t, err)
	fmt.Println(os.Getpid())
	httpServer := &http.Server{Handler: auth.Middleware(onlyOwner{}, logger)(srv.Handler()), ReadTimeout: 30 * time.Second}
	require.NoError(t, httpServer.Serve(listener))
}

type process struct {
	name  string
	pid   int // of the program itself, not of its keeper
	log   *syncBuffer
	input io.Closer
	ended chan struct{}
}

// kill ends the program at once and without warning, as a power cut would.
func (p *process) kill() {
	if program, err := os.FindProcess(p.pid); err == nil && p.pid != 0 {
		_ = program.Kill()
	}
	_ = p.input.Close()
	<-p.ended
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// most is the most memory the process has used, in MiB.
func (p *process) most(t *testing.T) int {
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", p.pid))
	if err != nil {
		return 0 // Only Linux says.
	}
	for line := range strings.Lines(string(status)) {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "VmHWM:" {
			kib, err := strconv.Atoi(fields[1])
			require.NoError(t, err)
			return kib >> 10
		}
	}
	return 0
}

type field struct {
	t        *testing.T
	dir      string
	agent    string
	homeAddr string
	home     *process
	running  []*process
	// expectDead holds those a test stopped on purpose.
	expectDead map[*process]bool
	line       *badWire
	transfers  artifactsconnect.ArtifactsServiceClient
	pairing    pairingconnect.PairingServiceClient
}

func newField(t *testing.T) *field {
	t.Helper()
	if testing.Short() {
		t.Skip("builds and runs the real agent")
	}
	f := &field{t: t, dir: t.TempDir(), expectDead: map[*process]bool{}}
	if at := os.Getenv("BRIDGE_FOLDER_PROOF_DIR"); at != "" {
		var err error
		f.dir, err = os.MkdirTemp(at, "folder-proof-")
		require.NoError(t, err)
		t.Cleanup(func() { _ = folders.RemoveTree(f.dir) })
	}
	f.agent = filepath.Join(f.dir, "agent-under-test")
	if runtime.GOOS == "windows" {
		f.agent += ".exe"
	}
	build := exec.Command("go", "build", "-buildvcs=false", "-o", f.agent, ".")
	build.Dir = filepath.Join("..", "agent")
	out, err := build.CombinedOutput()
	require.NoError(t, err, string(out))

	free, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	f.homeAddr = free.Addr().String()
	_ = free.Close()
	f.startHome()
	f.line = newBadWire(t, f.homeAddr)
	owner := connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, r connect.AnyRequest) (connect.AnyResponse, error) {
			r.Header().Set("Authorization", "Bearer "+ownerToken)
			return next(ctx, r)
		}
	}))
	f.transfers = artifactsconnect.NewArtifactsServiceClient(http.DefaultClient, "http://"+f.homeAddr, owner)
	f.pairing = pairingconnect.NewPairingServiceClient(http.DefaultClient, "http://"+f.homeAddr, owner)
	return f
}

// run starts one of the two process tests above and waits until it says which
// process does the work.
func (f *field) run(name, entry string, env []string, args ...string) *process {
	f.t.Helper()
	p := &process{name: name, log: &syncBuffer{}, ended: make(chan struct{})}
	home := filepath.Join(f.dir, name)
	require.NoError(f.t, os.MkdirAll(home, 0o700))
	cmd := exec.Command(os.Args[0], append([]string{"-test.run=^" + entry + "$", "-test.timeout=" + (longestProcess + time.Minute).String(), "--"}, args...)...)
	// Nothing of this computer's own Vrooli is visible to it.
	cmd.Env = append([]string{"HOME=" + home, "USERPROFILE=" + home, "TMPDIR=" + home, "PATH=/usr/bin:/bin"}, env...)
	cmd.Dir = home
	cmd.Stderr = p.log
	stdout, err := cmd.StdoutPipe()
	require.NoError(f.t, err)
	p.input, err = cmd.StdinPipe()
	require.NoError(f.t, err)
	require.NoError(f.t, cmd.Start())
	f.running = append(f.running, p)
	f.t.Cleanup(func() {
		p.kill()
		if f.t.Failed() {
			text := p.log.String()
			f.t.Logf("--- %s\n%s", name, text[max(0, len(text)-6000):])
		}
	})
	said := bufio.NewReader(stdout)
	line, readErr := said.ReadString('\n')
	go func() { _, _ = io.Copy(io.Discard, said); _ = cmd.Wait(); close(p.ended) }()
	require.NoError(f.t, readErr, p.log.String())
	p.pid, err = strconv.Atoi(strings.TrimSpace(line))
	require.NoError(f.t, err, line)
	return p
}

func (f *field) startHome() {
	repo, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(f.t, err)
	f.home = f.run("home", "TestHomeProcess", []string{homeProcessDir + "=" + filepath.Join(f.dir, "home"), homeProcessAddr + "=" + f.homeAddr, homeProcessRepo + "=" + repo})
}

// join pairs a new agent the way the installer does, then starts it.
func (f *field) join(name string, flags ...string) (string, string, *process) {
	f.t.Helper()
	state := filepath.Join(f.dir, name, "state")
	print := exec.Command(f.agent, "--state-dir", state, "--print-public-key")
	print.Env = []string{"HOME=" + filepath.Join(f.dir, name)}
	key, err := print.Output()
	require.NoError(f.t, err)
	issued, err := f.pairing.IssuePairingCode(f.t.Context(), connect.NewRequest(&pairingv1.IssuePairingCodeRequest{Name: name}))
	require.NoError(f.t, err)
	joined, err := f.pairing.RedeemPairingCode(f.t.Context(), connect.NewRequest(&pairingv1.RedeemPairingCodeRequest{Code: issued.Msg.GetCode(), NodePublicKey: strings.TrimSpace(string(key)), Os: runtime.GOOS, Arch: runtime.GOARCH}))
	require.NoError(f.t, err)
	require.NoError(f.t, os.WriteFile(nodestate.NodeIDPath(state), []byte(joined.Msg.GetNodeId()), 0o600))
	require.NoError(f.t, os.WriteFile(nodestate.ControlPlaneKeyPath(state), []byte(joined.Msg.GetControlPlanePublicKey()), 0o600))
	args := append([]string{"--state-dir", state, "--control-plane-url", "http://" + f.line.addr, "--discover=false", "--vrooli-bin", "no-such-program", "--heartbeat-interval", "2s"}, flags...)
	return joined.Msg.GetNodeId(), filepath.Join(state, "files"), f.run(name, "TestKeeperProcess", []string{keptProcess + "=" + f.agent}, args...)
}

func (f *field) until(id string, within time.Duration, want artifactsv1.FolderState) *artifactsv1.FolderTransfer {
	f.t.Helper()
	var last *artifactsv1.FolderTransfer
	deadline := time.Now().Add(within)
	if end, ok := f.t.Deadline(); ok && end.Add(-20*time.Second).Before(deadline) {
		deadline = end.Add(-20 * time.Second) // Leave time to clean up and say why.
	}
	for ; time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		for _, p := range f.running {
			select {
			case <-p.ended:
				if !f.expectDead[p] {
					f.t.Fatalf("%s ended by itself", p.name)
				}
			default:
			}
		}
		got, err := f.transfers.GetFolderTransfer(f.t.Context(), connect.NewRequest(&artifactsv1.FolderTransferRequest{Id: id}))
		if err != nil {
			continue // The control plane may be off just now.
		}
		if last = got.Msg.GetTransfer(); last.GetState() == want {
			return last
		}
		require.NotEqual(f.t, artifactsv1.FolderState_FOLDER_STATE_FAILED, last.GetState(), last.String())
	}
	f.t.Fatalf("never %s: %s", want, last)
	return nil
}

// badWire is the network between the agents and home. It can drop every
// connection, and it can damage one byte.
type badWire struct {
	addr   string
	mu     sync.Mutex
	open   map[net.Conn]struct{}
	moved  atomic.Int64
	damage atomic.Int64 // damage the next large chunk once this many bytes moved
	hurt   atomic.Int64
}

func newBadWire(t *testing.T, to string) *badWire {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	w := &badWire{addr: listener.Addr().String(), open: map[net.Conn]struct{}{}}
	t.Cleanup(func() { _ = listener.Close(); w.drop() })
	go func() {
		for {
			near, err := listener.Accept()
			if err != nil {
				return
			}
			far, err := net.Dial("tcp", to)
			if err != nil {
				_ = near.Close()
				continue
			}
			w.mu.Lock()
			w.open[near], w.open[far] = struct{}{}, struct{}{}
			w.mu.Unlock()
			go w.pipe(near, far)
			go w.pipe(far, near)
		}
	}()
	return w
}

func (w *badWire) pipe(to, from net.Conn) {
	defer func() {
		_, _ = to.Close(), from.Close()
		w.mu.Lock()
		delete(w.open, to)
		delete(w.open, from)
		w.mu.Unlock()
	}()
	buffer := make([]byte, 64<<10)
	for {
		n, err := from.Read(buffer)
		if n > 0 {
			moved := w.moved.Add(int64(n))
			// Only inside a block: a full buffer without a header in it.
			if at := w.damage.Load(); at > 0 && moved > at && n >= 16<<10 && !bytes.Contains(buffer[:n], []byte("HTTP/1.1")) && w.damage.CompareAndSwap(at, 0) {
				buffer[n/2] ^= 0x10
				w.hurt.Add(1)
			}
			if _, err := to.Write(buffer[:n]); err != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (w *badWire) drop() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	for conn := range w.open {
		_ = conn.Close()
	}
	return len(w.open)
}

// spoil drops everything three times and damages one byte while total bytes
// move. The returned function reports what happened.
func (w *badWire) spoil(total int64) func() (drops int, damaged int64) {
	start := w.moved.Load()
	hurt := w.hurt.Load()
	w.damage.Store(start + total/3)
	stop := make(chan struct{})
	result := make(chan int, 1)
	go func() {
		drops := 0
		for drops < 3 {
			select {
			case <-stop:
				result <- drops
				return
			case <-time.After(2 * time.Millisecond):
			}
			if w.moved.Load() > start+total*int64(drops+1)/5 && w.drop() > 0 {
				drops++
			}
		}
		<-stop
		result <- drops
	}()
	return func() (int, int64) {
		close(stop)
		return <-result, w.hurt.Load() - hurt
	}
}

func (f *field) stop(p *process) { f.expectDead[p] = true; p.kill() }

func size(name string, otherwise int64) int64 {
	if n, err := strconv.ParseInt(os.Getenv(name), 10, 64); err == nil {
		return n
	}
	return otherwise
}

// makeWork writes small files, a few large ones that make up the rest, and the
// shapes that tend to break copies.
func makeWork(t *testing.T, folder string, files, total int64) {
	t.Helper()
	random := rand.NewChaCha8([32]byte{7})
	write := func(name string, size int64, mode os.FileMode) {
		full := filepath.Join(folder, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		file, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
		require.NoError(t, err)
		_, err = io.CopyN(file, random, size)
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}
	for i := range files {
		n := i * 7919 % 24000
		write(fmt.Sprintf("data/%02d/%02d/part-%05d.json", i%50, i%7, i), n, 0o644)
		total -= n
	}
	for i := range int64(3) {
		write(fmt.Sprintf("models/large-%d.bin", i), max(total/3, 1), 0o640)
	}
	write("run me.sh", 100, 0o755)
	write("notes/grüße.txt", 0, 0o600)
	require.NoError(t, os.MkdirAll(filepath.Join(folder, "empty"), 0o755))
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Symlink("../models/large-0.bin", filepath.Join(folder, "notes", "latest")))
	}
}

// A folder goes to another computer and comes back, while the connection
// drops three times and one byte is damaged each way. Set
// BRIDGE_FOLDER_PROOF_BYTES and _FILES for the full-size run.
func TestAFolderGoesThereAndComesBackOverABadLine(t *testing.T) {
	f := newField(t)
	files, total := size("BRIDGE_FOLDER_PROOF_FILES", 300), size("BRIDGE_FOLDER_PROOF_BYTES", 96<<20)
	node, there, agent := f.join("far")
	work := filepath.Join(f.dir, "work")
	makeWork(t, work, files, total)
	index := filepath.Join(f.dir, "index")
	d, _, err := folders.Scan(t.Context(), work, index)
	require.NoError(t, err)
	same := func(folder string) {
		t.Helper()
		differences, err := folders.Compare(t.Context(), folder, index, d)
		require.NoError(t, err)
		require.Empty(t, differences)
	}
	say := func(way string, took time.Duration, drops int, damaged int64) {
		mb := float64(d.Bytes) / 1e6
		t.Logf("%s: %d files, %.0f MB in %s, %.0f MB/s, %d drops, %d damaged; 20 GB would take %s. Most memory: agent %d MiB, home %d MiB",
			way, d.Files, mb, took.Round(100*time.Millisecond), mb/took.Seconds(), drops, damaged, time.Duration(20e9/float64(d.Bytes)*float64(took)).Round(time.Second), agent.most(t), f.home.most(t))
		require.Equal(t, 3, drops)
		require.EqualValues(t, 1, damaged)
	}

	report, started := f.line.spoil(d.Bytes), time.Now()
	sent, err := f.transfers.SendFolder(t.Context(), connect.NewRequest(&artifactsv1.SendFolderRequest{IdempotencyKey: "there", NodeId: node, HerePath: work, TherePath: "jobs/one"}))
	require.NoError(t, err)
	f.until(sent.Msg.GetTransfer().GetId(), 30*time.Minute, artifactsv1.FolderState_FOLDER_STATE_SENT)
	took := time.Since(started)
	drops, damaged := report()
	same(filepath.Join(there, "jobs", "one"))
	say("there", took, drops, damaged)

	report, started = f.line.spoil(d.Bytes), time.Now()
	back := filepath.Join(f.dir, "back")
	returned, err := f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{IdempotencyKey: "back", NodeId: node, HerePath: back, TherePath: "jobs/one"}))
	require.NoError(t, err)
	home := f.until(returned.Msg.GetTransfer().GetId(), 30*time.Minute, artifactsv1.FolderState_FOLDER_STATE_HOME)
	took = time.Since(started)
	drops, damaged = report()
	same(back)
	say("back", took, drops, damaged)
	require.Equal(t, d.Contents, home.GetDigest())

	// The folder made there goes again, and nothing beside it.
	beside := filepath.Join(there, "jobs", "a person's")
	require.NoError(t, os.MkdirAll(beside, 0o755))
	require.Eventually(t, func() bool {
		gone, err := f.transfers.RemoveSentFolder(t.Context(), connect.NewRequest(&artifactsv1.FolderTransferRequest{Id: sent.Msg.GetTransfer().GetId()}))
		require.NoError(t, err)
		require.Empty(t, gone.Msg.GetTransfer().GetStaysBecause())
		return gone.Msg.GetTransfer().GetRemovedAt() != nil
	}, time.Minute, 100*time.Millisecond)
	require.NoDirExists(t, filepath.Join(there, "jobs", "one"))
	require.DirExists(t, beside)
}

// This computer is off when the rental has to end. The rental's own agent
// hands the files to the other computer's agent, and they come home later.
// The agents wait a full minute before they decide this computer is off, so
// this runs only when asked for.
func TestARentalsFilesWaitOnAnotherComputerAndComeHome(t *testing.T) {
	if os.Getenv("BRIDGE_FOLDER_PROOF_STANDBY") == "" {
		t.Skip("takes minutes; set BRIDGE_FOLDER_PROOF_STANDBY=1")
	}
	f := newField(t)
	rental, rentalFiles, rentalAgent := f.join("rental")
	watcher, _, _ := f.join("watcher")
	makeWork(t, filepath.Join(rentalFiles, "job"), size("BRIDGE_FOLDER_PROOF_FILES", 300), size("BRIDGE_FOLDER_PROOF_BYTES", 96<<20))
	index := filepath.Join(f.dir, "index")
	d, _, err := folders.Scan(t.Context(), filepath.Join(rentalFiles, "job"), index)
	require.NoError(t, err)
	back := filepath.Join(f.dir, "back")
	leave := time.Now().Add(30 * time.Second)
	prepared, err := f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{
		IdempotencyKey: "r", NodeId: rental, HerePath: back, TherePath: "job", LeaveAt: timestamppb.New(leave), StandbyNodeId: watcher, ExpectBytes: d.Bytes,
	}))
	require.NoError(t, err)
	id := prepared.Msg.GetTransfer().GetId()
	require.Eventually(t, func() bool {
		got, err := f.transfers.GetFolderTransfer(t.Context(), connect.NewRequest(&artifactsv1.FolderTransferRequest{Id: id}))
		return err == nil && got.Msg.GetTransfer().GetStandby().GetReady()
	}, 25*time.Second, 200*time.Millisecond, "the two agents never found each other")
	f.stop(f.home)
	t.Log("this computer is off")

	held := filepath.Join(f.dir, "watcher", "state", "folders", "waiting", id, "files")
	require.Eventually(t, func() bool { return exists(held) }, 10*time.Minute, 200*time.Millisecond, "the files never reached the other computer")
	t.Logf("%.0f MB reached the other computer %s after the rental had to leave", float64(d.Bytes)/1e6, time.Since(leave).Round(time.Second))
	time.Sleep(2 * time.Second) // The rental hears that they are there.
	f.stop(rentalAgent)

	f.startHome()
	f.until(id, 5*time.Minute, artifactsv1.FolderState_FOLDER_STATE_HOME)
	differences, err := folders.Compare(t.Context(), back, index, d)
	require.NoError(t, err)
	require.Empty(t, differences)
	require.Eventually(t, func() bool { return !exists(held) }, 30*time.Second, 100*time.Millisecond, "the other computer kept a copy")
}

// The grant allows files, but the agent was started for readings only. Its own
// word has to reach the control plane.
func TestAComputerThatLimitsItselfIsNotOfferedForFiles(t *testing.T) {
	f := newField(t)
	place := func(node string) *artifactsv1.FolderPlace {
		reply, err := f.transfers.CheckFolderPlaces(t.Context(), connect.NewRequest(&artifactsv1.CheckFolderPlacesRequest{Bytes: 1, HerePath: filepath.Join(f.dir, "back"), StandbyNodeId: node}))
		require.NoError(t, err)
		return reply.Msg.GetPlaces()[1]
	}
	open, _, _ := f.join("open")
	require.Eventually(t, func() bool { return place(open).GetUsable() }, 30*time.Second, 100*time.Millisecond)
	quiet, files, _ := f.join("quiet")
	require.NoError(t, nodestate.LimitAccess(filepath.Dir(files), nodestate.LevelLook, "me", time.Now()))
	require.Eventually(t, func() bool { return place(quiet).GetReasonDetail() == folders.OnlyReadings }, 30*time.Second, 100*time.Millisecond)
	require.False(t, place(quiet).GetUsable())
}

// What is home does not travel again at the end, and the person at the other
// computer can end and allow a return while its agent runs.
func TestAReturnFollowsWhatIsHomeAndWhatIsAllowed(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("elsewhere everything is copied")
	}
	f := newField(t)
	node, there, _ := f.join("far")
	work := filepath.Join(f.dir, "work")
	makeWork(t, work, 5, 1<<20)
	started := func(answer *connect.Response[artifactsv1.FolderTransferResponse], err error) string {
		t.Helper()
		require.NoError(t, err)
		return answer.Msg.GetTransfer().GetId()
	}
	back := func(name, from string, leaveOut bool) *artifactsv1.FolderTransfer {
		t.Helper()
		id := started(f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{IdempotencyKey: name, NodeId: node, HerePath: filepath.Join(f.dir, name), TherePath: from, LeaveOutHome: leaveOut})))
		return f.until(id, time.Minute, artifactsv1.FolderState_FOLDER_STATE_HOME)
	}
	id := started(f.transfers.SendFolder(t.Context(), connect.NewRequest(&artifactsv1.SendFolderRequest{IdempotencyKey: "there", NodeId: node, HerePath: work, TherePath: "task"})))
	f.until(id, time.Minute, artifactsv1.FolderState_FOLDER_STATE_SENT)
	time.Sleep(time.Second) // What changed just before it is read counts as changed.
	whole := back("results", "task", false)

	nothing := back("end", ".", true)
	require.Zero(t, nothing.GetFiles())
	require.Equal(t, "already_home", nothing.GetLeftOut()[0].GetWhy())
	require.NoError(t, os.WriteFile(filepath.Join(there, "task", "late"), []byte("x"), 0o600))
	require.Equal(t, whole.GetFiles()+1, back("end again", ".", true).GetFiles())

	allow := func(level string) {
		t.Helper()
		require.NoError(t, nodestate.LimitAccess(filepath.Dir(there), level, "me", time.Now()))
	}
	id = started(f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{IdempotencyKey: "later", NodeId: node, HerePath: filepath.Join(f.dir, "later"), TherePath: "task", LeaveAt: timestamppb.New(time.Now().Add(time.Hour))})))
	says := func(reason, detail string, measured bool) {
		t.Helper()
		require.Eventually(t, func() bool {
			got, err := f.transfers.GetFolderTransfer(t.Context(), connect.NewRequest(&artifactsv1.FolderTransferRequest{Id: id}))
			now := got.Msg.GetTransfer()
			return err == nil && now.GetReason() == reason && now.GetReasonDetail() == detail && (now.GetMeasuredAt() != nil || !measured)
		}, 3*time.Minute, 100*time.Millisecond, reason)
	}
	says("prepared", "", true)
	allow(nodestate.LevelLook)
	says("not_allowed", folders.Stopped, false)
	allow(nodestate.LevelFull)
	says("prepared", "", true)
}

// A person at the computer allows ready-made work and nothing more. The files of
// that work still travel, but only through the agent's own folder.
func TestAComputerLimitedToOperateKeepsToItsFilesFolder(t *testing.T) {
	f := newField(t)
	node, there, _ := f.join("far")
	require.NoError(t, nodestate.LimitAccess(filepath.Dir(there), nodestate.LevelOperate, "me", time.Now()))
	work, private := filepath.Join(f.dir, "work"), filepath.Join(f.dir, "a person's")
	makeWork(t, work, 5, 1<<20)
	makeWork(t, private, 5, 1<<20)

	sent, err := f.transfers.SendFolder(t.Context(), connect.NewRequest(&artifactsv1.SendFolderRequest{IdempotencyKey: "there", NodeId: node, HerePath: work, TherePath: "task"}))
	require.NoError(t, err)
	f.until(sent.Msg.GetTransfer().GetId(), time.Minute, artifactsv1.FolderState_FOLDER_STATE_SENT)
	back, err := f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{IdempotencyKey: "back", NodeId: node, HerePath: filepath.Join(f.dir, "back"), TherePath: "task"}))
	require.NoError(t, err)
	f.until(back.Msg.GetTransfer().GetId(), time.Minute, artifactsv1.FolderState_FOLDER_STATE_HOME)

	elsewhere := filepath.Join(f.dir, "elsewhere")
	_, err = f.transfers.SendFolder(t.Context(), connect.NewRequest(&artifactsv1.SendFolderRequest{IdempotencyKey: "in", NodeId: node, HerePath: work, TherePath: elsewhere}))
	require.ErrorContains(t, err, nodestate.LimitedHere)
	_, err = f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{IdempotencyKey: "out", NodeId: node, HerePath: filepath.Join(f.dir, "taken"), TherePath: private}))
	require.ErrorContains(t, err, nodestate.LimitedHere)
	require.NoDirExists(t, elsewhere)
}

// Without a limit nobody there is asked, and a limit that is lifted is gone
// while the same agent runs. Its heartbeat is slow, so that waiting for the next
// one would not pass for "at once".
func TestAComputerWithoutALimitTakesFullPathsAndDoesSoAgainOnceItIsLifted(t *testing.T) {
	f := newField(t)
	node, there, agent := f.join("far", "--heartbeat-interval", "10m")
	state := filepath.Dir(there)
	work := filepath.Join(f.dir, "work")
	makeWork(t, work, 5, 1<<20)
	tries := 0
	send := func(name string) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
		tries++ // Asking again with the same key repeats the first answer.
		return f.transfers.SendFolder(t.Context(), connect.NewRequest(&artifactsv1.SendFolderRequest{IdempotencyKey: fmt.Sprint(name, tries), NodeId: node, HerePath: work, TherePath: filepath.Join(f.dir, name)}))
	}
	take := func(name string) {
		t.Helper()
		back, err := f.transfers.ReturnFolder(t.Context(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{IdempotencyKey: "out " + name, NodeId: node, HerePath: filepath.Join(f.dir, name+" back"), TherePath: filepath.Join(f.dir, name)}))
		require.NoError(t, err)
		f.until(back.Msg.GetTransfer().GetId(), time.Minute, artifactsv1.FolderState_FOLDER_STATE_HOME)
	}

	sent, err := send("before")
	require.NoError(t, err)
	f.until(sent.Msg.GetTransfer().GetId(), time.Minute, artifactsv1.FolderState_FOLDER_STATE_SENT)
	take("before")
	asks, err := nodestate.AccessAsks(state)
	require.NoError(t, err)
	require.Empty(t, asks, "somebody there was asked")

	require.NoError(t, nodestate.LimitAccess(state, nodestate.LevelOperate, "me", time.Now()))
	require.Eventually(t, func() bool {
		_, err := send("limited")
		return err != nil && strings.Contains(err.Error(), nodestate.LimitedHere)
	}, 15*time.Second, 100*time.Millisecond, "the limit never counted here")

	require.NoError(t, nodestate.LimitAccess(state, nodestate.LevelFull, "me", time.Now()))
	lifted := time.Now()
	require.Eventually(t, func() bool {
		sent, err = send("after")
		return err == nil
	}, 15*time.Second, 100*time.Millisecond, "the lifted limit still counts here")
	t.Logf("full paths are back %s after the limit was lifted", time.Since(lifted).Round(100*time.Millisecond))
	f.until(sent.Msg.GetTransfer().GetId(), time.Minute, artifactsv1.FolderState_FOLDER_STATE_SENT)
	take("after")
	select {
	case <-agent.ended:
		t.Fatal("the agent was started again")
	default:
	}
}

func exists(name string) bool {
	_, err := os.Stat(name)
	return !errors.Is(err, os.ErrNotExist)
}

// TestProcessesEndWithTheirTest runs a test in a process of its own, kills
// that process, and looks for what it had started.
func TestProcessesEndWithTheirTest(t *testing.T) {
	const inner = "BRIDGE_TEST_LEAVES_PROCESSES"
	if os.Getenv(inner) != "" {
		f := newField(t)
		_, _, agent := f.join("agent")
		fmt.Println("started", f.home.pid, agent.pid)
		select {}
	}
	if testing.Short() || runtime.GOOS == "windows" {
		t.Skip("builds the agent, and asks for processes the way Unix answers")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestProcessesEndWithTheirTest$", "-test.timeout=5m")
	cmd.Env = append(os.Environ(), inner+"=1", "TMPDIR="+t.TempDir())
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	var home, agent int
	for lines := bufio.NewScanner(stdout); lines.Scan(); {
		if n, _ := fmt.Sscanf(lines.Text(), "started %d %d", &home, &agent); n == 2 {
			break
		}
	}
	require.NotZero(t, agent, "the inner test did not get going")
	alive := func(pid int) bool {
		p, err := os.FindProcess(pid)
		return err == nil && p.Signal(syscall.Signal(0)) == nil
	}
	require.True(t, alive(home) && alive(agent))
	require.NoError(t, cmd.Process.Kill())
	require.Eventually(t, func() bool { return !alive(home) && !alive(agent) }, 20*time.Second, 50*time.Millisecond)
}
