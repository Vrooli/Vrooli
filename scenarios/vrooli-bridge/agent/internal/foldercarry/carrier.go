// Package foldercarry is the node's half of moving folders. The control plane
// asks with a signed command; the contents then travel in this node's own
// outbound requests, so nothing has to be opened on this computer.
//
// The one exception is an order for later that names another node. If the
// control plane is off when a folder has to leave, the two nodes connect to
// each other directly. That is the only time this package listens, and only
// the named node's key is let in.
package foldercarry

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vrooli/api-core/folders"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"

	"vrooli-bridge/agent/internal/nodecred"
)

// Route is where the control plane serves folder requests. It sits beneath the
// channel so whatever lets the channel through also lets these through.
const Route = "/api/v1/channel/folders/"

type Config struct {
	NodeID          string
	ControlPlaneURL string
	// StateDir is the agent's own directory. It holds the node's keys, so no
	// command may read from it or write to it, except its files folder.
	StateDir string
	// PresenceOnly says that the person at this computer shares its readings
	// and nothing else. It is asked at every order and every block. While it
	// says yes, every folder is refused, also one of another computer, nothing
	// listens for one, and what is under way stops with nothing half in place.
	// Only another computer's files that are here whole still go home. Nil
	// means no.
	PresenceOnly func() bool
	// FullPaths says that folders outside the files folder may be used too. It
	// is asked as often. Taken away, it ends orders for those and no others.
	// Nil means yes, as on a computer that nobody limited.
	FullPaths   func() bool
	Credential  *nodecred.Credential
	ControlHTTP *http.Client
	Logger      *log.Logger
	Now         func() time.Time
	Rooms       *folders.Rooms
	// Listen overrides where direct connections are accepted. Tests use it.
	Listen string
	// Away is how long the control plane may be silent before a folder that
	// has to leave goes to the other node instead.
	Away time.Duration
}

type Carrier struct {
	nodeID       string
	stateDir     string
	filesDir     string
	agentDir     string
	right        *right
	fullPaths    *right
	credential   *nodecred.Credential
	control      *folders.Client
	logger       *log.Logger
	now          func() time.Time
	rooms        *folders.Rooms
	listen       string
	away         time.Duration
	checkPeer    time.Duration
	retryLeaving time.Duration
	checkRight   time.Duration

	removing sync.Mutex

	mu      sync.Mutex
	base    context.Context
	jobs    map[string]*job
	server  *peerServer
	running sync.WaitGroup
}

// job is one transfer being worked on.
type job struct {
	mu     sync.Mutex
	record record
	cancel context.CancelFunc
	done   chan struct{}
	wake   chan struct{}

	source   *folders.Source
	receiver *folders.Receiver
	// alone means the control plane did not answer when the folder had to
	// leave, so the other node may collect it.
	alone   bool
	size    *int64
	sizedAt time.Time
	reaches string // the peer address that answered
	// over means that nothing more is accepted for it here.
	over bool
	// moved is how much of the folder the other side has.
	moved atomic.Int64
}

func New(cfg Config) *Carrier {
	c := &Carrier{
		nodeID: cfg.NodeID, agentDir: cfg.StateDir, stateDir: filepath.Join(cfg.StateDir, "folders"),
		filesDir: filepath.Join(cfg.StateDir, "files"), credential: cfg.Credential,
		logger: cfg.Logger, now: cfg.Now, rooms: cfg.Rooms, listen: cfg.Listen, away: cfg.Away,
		checkPeer: defaultCheckPeer, retryLeaving: defaultRetryLeaving, checkRight: defaultCheckRight,
		jobs: make(map[string]*job),
	}
	c.right = newRight(cfg.PresenceOnly, errOnlyReadings, errStopped, c.listenIfNeeded)
	var limited func() bool
	if cfg.FullPaths != nil {
		limited = func() bool { return !cfg.FullPaths() }
	}
	c.fullPaths = newRight(limited, errOnlyFilesFolder, errOnlyFilesFolder, func() {})
	if c.logger == nil {
		c.logger = log.Default()
	}
	if c.now == nil {
		c.now = time.Now
	}
	if c.rooms == nil {
		c.rooms = &folders.Rooms{}
	}
	if c.away == 0 {
		c.away = time.Minute
	}
	client := cfg.ControlHTTP
	if client == nil || client.Transport == nil {
		// Several blocks travel at once. The default keeps too few connections
		// open and would make a new one for most of them.
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.MaxIdleConnsPerHost = 8
		client = &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	c.control = &folders.Client{
		Base: strings.TrimRight(cfg.ControlPlaneURL, "/") + Route, HTTP: client,
		Authorize: func(r *http.Request) {
			r.Header.Set(nodecred.HeaderNode, c.nodeID)
			if c.credential != nil {
				for key, value := range c.credential.Headers(c.nodeID, c.now().UTC()) {
					r.Header.Set(key, value)
				}
			}
		},
	}
	return c
}

// FilesDir is where relative paths of commands lead.
func (c *Carrier) FilesDir() string { return c.filesDir }

// Start picks up every unfinished transfer. It needs no control plane.
func (c *Carrier) Start(ctx context.Context) {
	c.mu.Lock()
	c.base = ctx
	c.mu.Unlock()
	c.running.Go(func() { c.right.watch(ctx, c.checkRight) })
	c.running.Go(func() { c.fullPaths.watch(ctx, c.checkRight) })
	for _, r := range c.load() {
		holding := r.holding()
		if lost := c.mayRead(r.Path); lost != nil && !r.settled() {
			c.drop(r)
			go c.reportStop(r.ID, 0, lost)
			continue
		}
		if c.now().Sub(r.ChangedAt) > keepRecords && !holding && c.now().After(r.LeaveAt) {
			if err := c.erase(r.ID); err != nil {
				c.logger.Printf("folders: forget old transfer %s: %v", r.ID, err)
			}
			continue
		}
		c.run(r)
	}
}

// drop removes everything an order brought here, except a folder that is in
// place. Nothing is lost: the sender keeps its files until they arrived.
func (c *Carrier) drop(r record) {
	if r.Action == channelv1.FolderAction_FOLDER_ACTION_TAKE {
		if err := folders.DiscardStage(r.ID, r.Path); err != nil {
			c.logger.Printf("folders: remove what arrived of %s: %v", r.ID, err)
		}
	}
	if err := c.erase(r.ID); err != nil {
		c.logger.Printf("folders: drop %s: %v", r.ID, err)
	}
}

// giveUp ends a job in the middle, because the right to go on was taken away.
func (c *Carrier) giveUp(j *job, lost error) {
	j.mu.Lock()
	j.over = true
	r := j.record
	j.mu.Unlock()
	j.release() // A stage that is open cannot be removed everywhere.
	c.drop(r)
	c.mu.Lock()
	if c.jobs[r.ID] == j {
		delete(c.jobs, r.ID)
	}
	c.mu.Unlock()
	c.listenIfNeeded()
	go c.reportStop(r.ID, j.moved.Load(), lost)
}

// reportStop says that an order ended because a right was taken away. By the
// time home can be reached it may have been given again, and then the new order
// counts.
func (c *Carrier) reportStop(id string, moved int64, lost error) {
	c.mu.Lock()
	ctx := c.base
	c.mu.Unlock()
	report := refusalReport(lost)
	report.Done = moved
	c.tellUnless(ctx, id, report, func() bool { return c.job(id) != nil })
}

// Wait returns once every job has stopped, after Start's context ended.
func (c *Carrier) Wait() { c.running.Wait() }

// Handle acts on a verified command. It returns at once.
func (c *Carrier) Handle(command *channelv1.FolderCommand) {
	id := command.GetTransferId()
	if !validID(id) {
		c.logger.Printf("folders: ignored a command without a usable id")
		return
	}
	if command.GetAction() == channelv1.FolderAction_FOLDER_ACTION_FORGET {
		go c.forget(id)
		return
	}
	if command.GetAction() == channelv1.FolderAction_FOLDER_ACTION_REMOVE {
		go c.remove(id, command.GetPath())
		return
	}
	current := c.job(id)
	settled := current != nil && current.snapshot().settled()
	var next record
	err := c.right.check()
	if err == nil || settled {
		if next, err = c.recordFrom(command); err == nil && !settled && c.outside(next.Path) {
			err = c.fullPaths.check()
		}
	}
	if err != nil {
		if lost := errors.Is(err, errOnlyReadings) || lostRight(err); lost && current != nil && !current.finished() {
			return // It is ending, and says itself how.
		}
		go c.reportRefusal(id, err)
		return
	}
	if current != nil {
		merged, same := merge(current.snapshot(), next)
		if same && !current.finished() {
			current.poke()
			return
		}
		// A finished job runs again: the control plane repeats a command when
		// it has not heard how it ended.
		next = merged
		current.stop()
	}
	if err := c.save(next); err != nil {
		go c.reportRefusal(id, folders.Refuse(folders.ReasonCannotWrite, "%v", err))
		return
	}
	c.run(next)
}

// merge folds a new command into what is already known. same means nothing
// changed and the running job goes on.
func merge(old, next record) (record, bool) {
	const later, hold, give = channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER, channelv1.FolderAction_FOLDER_ACTION_HOLD, channelv1.FolderAction_FOLDER_ACTION_GIVE
	switch {
	case next.Action == give && (old.Action == later || old.Action == hold || old.Action == give):
		// Asking for it now keeps the order, in case this computer has to
		// leave while the control plane is away again.
		if old.Asked {
			return old, true
		}
		old.Asked = true
		return old, false
	case next.Action == old.Action && (next.Action == later || next.Action == hold):
		if next.Settings <= old.Settings {
			return old, true
		}
		next.Offer, next.Done, next.Given, next.Asked = old.Offer, old.Done, old.Given, old.Asked
		return next, false
	case next.Action == old.Action && next.Description != nil && old.Description != nil && next.Description.Digest() == old.Description.Digest():
		return old, true
	}
	return next, false
}

func (c *Carrier) recordFrom(command *channelv1.FolderCommand) (record, error) {
	r := record{
		ID: command.GetTransferId(), Action: command.GetAction(), IfThere: folders.IfThere(command.GetIfThere()),
		Settings: command.GetSettings(), ExpectBytes: command.GetExpectBytes(), LeaveOutHome: command.GetLeaveOutHome(),
	}
	if at := command.GetLeaveAt(); at != nil {
		r.LeaveAt = at.AsTime()
	}
	if p := command.GetPeer(); p != nil {
		if len(p.GetPublicKey()) != ed25519.PublicKeySize || p.GetNodeId() == "" {
			return r, folders.Refuse(folders.ReasonBadDescriptor, "the other computer has no usable key")
		}
		r.Peer = &peer{NodeID: p.GetNodeId(), PublicKey: p.GetPublicKey(), Addresses: p.GetAddresses()}
	}
	needsPath := true
	switch r.Action {
	case channelv1.FolderAction_FOLDER_ACTION_TAKE:
		d := folders.DescriptionFromProto(command.GetDescription())
		if err := d.Validate(); err != nil {
			return r, err
		}
		r.Description = &d
	case channelv1.FolderAction_FOLDER_ACTION_GIVE:
		r.Asked = true
		needsPath = command.GetPath() != ""
	case channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER:
		if r.LeaveAt.IsZero() {
			return r, folders.Refuse(folders.ReasonBadDescriptor, "an order for later needs a time")
		}
	case channelv1.FolderAction_FOLDER_ACTION_HOLD:
		needsPath = false
		if r.Peer == nil {
			return r, folders.Refuse(folders.ReasonBadDescriptor, "nobody is named to bring the folder")
		}
	default:
		return r, folders.Refuse(folders.ReasonNotKnown, "this agent does not know the request; update it")
	}
	if !needsPath {
		return r, nil
	}
	if command.GetPath() == everything {
		if r.Action == channelv1.FolderAction_FOLDER_ACTION_TAKE && r.IfThere != folders.IfThereRefuse {
			return r, folders.Refuse(folders.ReasonNotAllowed, "the files folder is only filled while it is empty")
		}
		// A computer nothing was ever sent to has an empty folder, not none.
		if err := os.MkdirAll(c.filesDir, 0o700); err != nil {
			return r, folders.Refuse(folders.ReasonCannotRead, "%v", err)
		}
		r.Path = c.filesDir
		return r, nil
	}
	var err error
	r.Path, err = c.resolve(command.GetPath())
	return r, err
}

// everything asks for the whole files folder. It can leave as one, and come
// back into a files folder that is still empty.
const everything = "."

// outside reports whether a folder takes the right to full paths. What counts
// is where it really is: a link in the files folder may lead anywhere.
func (c *Carrier) outside(full string) bool {
	return full != "" && !beneath(real(c.filesDir), real(full))
}

// allowed is a context that ends when a right that this folder takes is gone.
func (c *Carrier) allowed(ctx context.Context, full string) (context.Context, func()) {
	ctx, end := c.right.during(ctx)
	if !c.outside(full) {
		return ctx, end
	}
	ctx, endPaths := c.fullPaths.during(ctx)
	return ctx, func() { endPaths(); end() }
}

// mayRead is asked before each part of this computer's own folder is read.
func (c *Carrier) mayRead(full string) error {
	if err := c.right.mayRead(); err != nil || !c.outside(full) {
		return err
	}
	return c.fullPaths.mayRead()
}

// resolve turns a command's path into a full one. Whether that may be used is
// asked apart from this.
func (c *Carrier) resolve(path string) (string, error) {
	full := filepath.FromSlash(path)
	if !filepath.IsAbs(full) {
		if err := folders.CheckPath(runtime.GOOS, path); err != nil {
			return "", err
		}
		return filepath.Join(c.filesDir, full), nil
	}
	full = filepath.Clean(full)
	if within(c.filesDir, full) && full != c.filesDir {
		return full, nil
	}
	if within(c.agentDir, full) || within(full, c.agentDir) {
		return "", folders.Refuse(folders.ReasonPathRefused, "%s holds this computer's keys", path)
	}
	return full, nil
}

// within reports whether path is dir or inside it, also through links.
func within(dir, path string) bool {
	return beneath(dir, path) || beneath(real(dir), real(path))
}

// beneath compares the paths as they are written.
func beneath(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// real follows links as far as the path exists.
func real(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(real(parent), filepath.Base(path))
}

func (c *Carrier) run(r record) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.base == nil || c.base.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(c.base)
	j := &job{record: r, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1)}
	c.jobs[r.ID] = j
	c.running.Go(func() {
		defer close(j.done)
		defer cancel()
		defer j.release()
		c.work(ctx, j)
	})
}

func (c *Carrier) job(id string) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.jobs[id]
}

func (j *job) snapshot() record {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.record
}

func (j *job) finished() bool {
	select {
	case <-j.done:
		return true
	default:
		return false
	}
}

func (j *job) poke() {
	select {
	case j.wake <- struct{}{}:
	default:
	}
}

func (j *job) stop() {
	j.cancel()
	<-j.done
}

func (j *job) release() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.source != nil {
		_ = j.source.Close()
		j.source = nil
	}
	if j.receiver != nil {
		j.receiver.Close()
		j.receiver = nil
	}
}

func (c *Carrier) update(j *job, change func(*record)) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	change(&j.record)
	return c.save(j.record)
}

func (c *Carrier) forget(id string) {
	c.mu.Lock()
	j := c.jobs[id]
	delete(c.jobs, id)
	ctx := c.base
	c.mu.Unlock()
	letGo := folders.Report{State: folders.ReportForgotten}
	if j != nil {
		j.stop()
		if r := j.snapshot(); r.Action == channelv1.FolderAction_FOLDER_ACTION_TAKE {
			if err := folders.DiscardStage(id, r.Path); err != nil {
				c.logger.Printf("folders: remove what arrived of %s: %v", id, err)
				if kept := (*folders.NotPutBack)(nil); errors.As(err, &kept) {
					// A person's folder is not where they left it.
					letGo.Refusal = &folders.Refusal{Reason: folders.ReasonCannotWrite, Detail: kept.Error()}
				}
			}
			// Put in place in the same moment: stopping the job may have cut off
			// the report of it, and nobody else knows that it is there.
			if r.Done != "" && ctx != nil {
				c.tell(ctx, id, folders.Report{State: folders.ReportPlaced, Path: r.Done, Done: r.Description.Bytes})
			}
		}
	}
	if err := c.erase(id); err != nil {
		c.logger.Printf("folders: forget %s: %v", id, err)
		return // Not reported, so the control plane asks again.
	}
	c.listenIfNeeded()
	if ctx != nil {
		c.tell(ctx, id, letGo)
	}
}

// remove takes away the folder a transfer made here. The mark in it decides,
// not what this agent remembers. A computer that has since been limited to its
// readings still does this: it only takes back what was put there.
func (c *Carrier) remove(id, path string) {
	c.removing.Lock()
	err := c.removeSent(id, path)
	c.removing.Unlock()
	if err != nil {
		c.reportRefusal(id, err)
		return
	}
	c.mu.Lock()
	ctx := c.base
	c.mu.Unlock()
	if ctx != nil {
		c.tell(ctx, id, folders.Report{State: folders.ReportRemoved})
	}
}

func (c *Carrier) removeSent(id, path string) error {
	full, err := c.resolve(path)
	if err != nil {
		return err
	}
	// Through links as well: one in the files folder may lead anywhere.
	if full == c.filesDir || !beneath(real(c.filesDir), real(filepath.Dir(full))) {
		return folders.Refuse(folders.ReasonNotOurs, "%s is not in this computer's files folder", path)
	}
	return folders.RemoveMarked(full, id)
}

// tell reports until the control plane has heard it.
func (c *Carrier) tell(ctx context.Context, id string, report folders.Report) {
	c.tellUnless(ctx, id, report, func() bool { return false })
}

// tellUnless is tell for something that may stop being true before it is heard.
func (c *Carrier) tellUnless(ctx context.Context, id string, report folders.Report, outdated func() bool) {
	err := folders.Persist(ctx, folders.DefaultPatience, func() error {
		if outdated() {
			return nil
		}
		return c.control.Report(ctx, id, report)
	})
	if err != nil && ctx.Err() == nil {
		c.logger.Printf("folders: report %s of %s: %v", report.State, id, err)
	}
}

func (c *Carrier) reportRefusal(id string, err error) {
	c.mu.Lock()
	ctx := c.base
	c.mu.Unlock()
	if ctx != nil {
		c.tell(ctx, id, refusalReport(err))
	}
}

func refusalReport(err error) folders.Report {
	var refusal *folders.Refusal
	if !errors.As(err, &refusal) {
		refusal = &folders.Refusal{Reason: folders.ReasonCannotRead, Detail: err.Error()}
	}
	return folders.Report{State: folders.ReportRefused, Refusal: refusal}
}
