package artifacts

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/platform-go/nodestate"
)

const (
	// quiet is how long an online node may say nothing before it is asked
	// again.
	quiet = time.Minute
	// folderRescans is how often a folder that changes while it is being sent
	// is read again.
	folderRescans = 3
	// lostAfter leaves another computer time to report files it collected just
	// before the node they came from was deleted.
	lostAfter = 10 * time.Minute

	scopeFiles = "vrooli-bridge:write"
	scopeAny   = "vrooli-bridge:destructive"
)

type FolderConfig struct {
	Repository FolderRepository
	Nodes      FolderNodes
	Commander  FolderCommander
	// Dir holds each transfer's list of files and hashes while it is open.
	Dir string
	// Protected folders hold keys. Nothing is read from or written to them.
	Protected []string
	Rooms     *folders.Rooms
	Now       func() time.Time
	Logger    *log.Logger
}

// FolderService sends folders to joined computers and brings them back. It
// tells a node what to do; the node then moves the contents with its own
// requests, which FolderDesk answers.
type FolderService struct {
	cfg FolderConfig

	// mu makes each change of a stored transfer one step.
	mu   sync.Mutex
	base context.Context
	live map[string]*liveFolder

	reading sync.WaitGroup
}

// Wait returns once no folder is being read any more, after Start's context
// ended.
func (s *FolderService) Wait() { s.reading.Wait() }

// liveFolder is what is open on this computer for one transfer.
type liveFolder struct {
	// turn lets one step be taken at a time, so a step that began before a
	// change can never send its old orders after the new ones.
	turn sync.Mutex

	mu       sync.Mutex
	scanning bool
	source   *folders.Source
	receiver *folders.Receiver
	digest   string // of the receiver's folder
	from     string // the node filling the receiver
	done     int64
	saidAt   time.Time
	pushedAt time.Time
	pushNow  bool
	// recovered means that what a restart left behind here was looked at.
	recovered bool
}

// due reports whether the nodes should be told again, and notes that they are.
func (l *liveFolder) due(now time.Time) bool {
	if !l.pushNow && now.Sub(later(l.saidAt, l.pushedAt)) < quiet {
		return false
	}
	l.pushNow, l.pushedAt = false, now
	return true
}

func NewFolderService(cfg FolderConfig) *FolderService {
	if cfg.Rooms == nil {
		cfg.Rooms = &folders.Rooms{}
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}
	return &FolderService{cfg: cfg, base: context.Background(), live: make(map[string]*liveFolder)}
}

// Start goes on with what was open and repeats what was not answered, until
// ctx ends.
func (s *FolderService) Start(ctx context.Context, every time.Duration) {
	s.mu.Lock()
	s.base = ctx
	s.mu.Unlock()
	go func() {
		ticker := time.NewTicker(every)
		defer ticker.Stop()
		for {
			s.round(ctx, "")
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

// NodeOnline repeats at once whatever a returning node still has to do.
func (s *FolderService) NodeOnline(nodeID string) {
	go s.round(s.context(), nodeID)
}

func (s *FolderService) context() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.base
}

func (s *FolderService) round(ctx context.Context, returned string) {
	open, err := s.cfg.Repository.List(ctx, FolderFilter{Open: true})
	if err != nil {
		if ctx.Err() == nil {
			s.cfg.Logger.Printf("folders: %v", err)
		}
		return
	}
	for _, t := range open {
		if returned != "" {
			if returned != t.NodeID && returned != t.StandbyID && returned != t.HeldBy && !slices.Contains(t.Forget, returned) {
				continue
			}
			s.of(t.ID).allowPush()
		}
		if err := s.advance(ctx, t.ID); err != nil && ctx.Err() == nil {
			s.cfg.Logger.Printf("folders: %s: %v", t.ID, err)
		}
	}
}

type SendFolder struct {
	Key, NodeID, Here, There string
	IfThere                  folders.IfThere
}

type ReturnFolder struct {
	Key, NodeID, There, Here string
	IfThere                  folders.IfThere
	LeaveAt                  time.Time
	StandbyID                string
	ExpectBytes              int64
	// LeaveOutHome leaves out the folders a send made there, that a return has
	// brought home since and that have not changed after that.
	LeaveOutHome bool
}

func (s *FolderService) Send(ctx context.Context, in SendFolder) (FolderTransfer, error) {
	return s.create(ctx, FolderTransfer{Key: in.Key, NodeID: in.NodeID, Direction: FolderSend, State: FolderSending, Here: in.Here, There: in.There, IfThere: in.IfThere})
}

func (s *FolderService) Return(ctx context.Context, in ReturnFolder) (FolderTransfer, error) {
	t := FolderTransfer{
		Key: in.Key, NodeID: in.NodeID, Direction: FolderReturn, State: FolderReturning, Here: in.Here, There: in.There, IfThere: in.IfThere,
		LeaveAt: in.LeaveAt.UTC(), StandbyID: in.StandbyID, ExpectBytes: in.ExpectBytes, LeaveOutHome: in.LeaveOutHome, Settings: 1, Asked: true,
	}
	if in.LeaveAt.IsZero() {
		t.LeaveAt = time.Time{}
		if in.StandbyID != "" {
			return t, ErrInvalidFolder{Field: "standby_node_id", Why: "another computer is only used when leave_at is set"}
		}
	} else {
		t.Asked = false
		t.set(FolderWaiting, ReasonPrepared, "")
	}
	return s.create(ctx, t)
}

func (s *FolderService) repeated(ctx context.Context, stored, asked FolderTransfer) (FolderTransfer, error) {
	if stored.NodeID != asked.NodeID || stored.Direction != asked.Direction || stored.Here != asked.Here || stored.There != asked.There {
		return asked, ErrFolderKeyReused
	}
	return s.view(ctx, stored), nil
}

func (s *FolderService) create(ctx context.Context, t FolderTransfer) (FolderTransfer, error) {
	if t.IfThere == "" {
		t.IfThere = folders.IfThereRefuse
	}
	switch {
	case t.Key == "" || len(t.Key) > 200:
		return t, ErrInvalidFolder{Field: "idempotency_key", Why: "is required, up to 200 characters"}
	case !slices.Contains([]folders.IfThere{folders.IfThereRefuse, folders.IfThereReplace, folders.IfThereKeepBoth}, t.IfThere):
		return t, ErrInvalidFolder{Field: "if_there", Why: "is refuse, replace or keep_both"}
	case t.There == "":
		return t, ErrInvalidFolder{Field: "there_path", Why: "is required"}
	case !filepath.IsAbs(t.Here):
		return t, ErrInvalidFolder{Field: "here_path", Why: "must be a full path"}
	case t.StandbyID != "" && t.StandbyID == t.NodeID:
		return t, ErrInvalidFolder{Field: "standby_node_id", Why: "must be another computer"}
	case t.LeaveOutHome && t.There != ".":
		return t, ErrInvalidFolder{Field: "leave_out_home", Why: "is only for the whole files folder"}
	case t.ExpectBytes < 0:
		return t, ErrInvalidFolder{Field: "expect_bytes", Why: "cannot be negative"}
	}
	t.Here = filepath.Clean(t.Here)
	// Before anything else is checked: asked again after it was done, the
	// folder or the node may be gone.
	stored, err := s.cfg.Repository.ByKey(ctx, t.Key)
	switch {
	case err == nil:
		return s.repeated(ctx, stored, t)
	case !errors.Is(err, ErrFolderTransferNotFound):
		return t, err
	}
	if info, err := os.Stat(t.Here); t.Direction == FolderSend && (err != nil || !info.IsDir()) {
		return t, ErrInvalidFolder{Field: "here_path", Why: "there is no such folder on this computer"}
	}
	if protected := s.protected(t.Here); protected != "" {
		return t, ErrInvalidFolder{Field: "here_path", Why: "touches " + protected + ", which holds keys"}
	}
	t.ID, t.CreatedAt, t.UpdatedAt = uuid.NewString(), s.cfg.Now().UTC(), s.cfg.Now().UTC()
	node, err := s.node(ctx, t.NodeID)
	if err != nil {
		return t, err
	}
	if t.There == "." && t.Direction == FolderSend && t.IfThere != folders.IfThereRefuse {
		return t, ErrInvalidFolder{Field: "if_there", Why: "is refuse for the whole files folder: it is only filled while it is empty"}
	}
	if err := allowed(node, t.There); err != nil {
		return t, err
	}
	t.NodeKey = node.PublicKey
	if t.StandbyID != "" {
		if _, err := s.node(ctx, t.StandbyID); err != nil {
			return t, err
		}
	}
	stored, created, err := s.cfg.Repository.Create(ctx, t)
	if err != nil {
		return t, err
	}
	if !created {
		return s.repeated(ctx, stored, t)
	}
	if err := s.advance(ctx, t.ID); err != nil {
		s.cfg.Logger.Printf("folders: %s: %v", t.ID, err) // The next round tries again.
	}
	return s.Get(ctx, t.ID)
}

// NodeName is what a person calls the computer, or its id when unknown.
func (s *FolderService) NodeName(ctx context.Context, id string) string {
	if node, err := s.cfg.Nodes.FolderNode(ctx, id); err == nil && node.Name != "" {
		return node.Name
	}
	return id
}

func (s *FolderService) node(ctx context.Context, id string) (FolderNode, error) {
	node, err := s.cfg.Nodes.FolderNode(ctx, id)
	if err != nil {
		return node, err
	}
	if node.Revoked || len(node.PublicKey) == 0 {
		return node, ErrNodeRevoked{ID: id}
	}
	return node, nil
}

// allowed checks the node's grant. Its own files folder needs less than the
// rest of its disk. The path may be another platform's.
func allowed(node FolderNode, path string) error {
	if !isFull(path) && path != "." {
		// The strictest platform's rules, so one name works everywhere.
		if err := folders.CheckPath("windows", path); err != nil {
			return ErrInvalidFolder{Field: "there_path", Why: err.Error()}
		}
	}
	if node.ReadingsOnly {
		return ErrFolderNotAllowed{Node: node.Name, Why: folders.OnlyReadings}
	}
	if isFull(path) && node.OwnLimit != "" && node.OwnLimit != nodestate.LevelFull {
		return ErrFolderNotAllowed{Node: node.Name, Why: nodestate.LimitedHere + folders.OnlyFilesFolder}
	}
	if need := lacks(node, path); need != "" {
		return ErrFolderNotAllowed{Node: node.Name, Why: "this computer has not allowed " + need}
	}
	return nil
}

// isFull recognises a full path of any platform.
func isFull(path string) bool {
	return strings.HasPrefix(path, "/") || strings.HasPrefix(path, `\`) || len(path) > 1 && path[1] == ':'
}

// protected names the protected folder that path is in or contains.
func (s *FolderService) protected(path string) string {
	inside := func(dir, path string) bool {
		if runtime.GOOS != "linux" {
			dir, path = strings.ToLower(dir), strings.ToLower(path)
		}
		rel, err := filepath.Rel(dir, path)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	for _, guarded := range append([]string{s.cfg.Dir}, s.cfg.Protected...) {
		if guarded == "" {
			continue
		}
		for _, p := range []string{path, followLinks(path)} {
			for _, g := range []string{guarded, followLinks(guarded)} {
				if inside(g, p) || inside(p, g) {
					return guarded
				}
			}
		}
	}
	return ""
}

// followLinks resolves links as far as the path exists.
func followLinks(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(followLinks(parent), filepath.Base(path))
}

// StartReturn brings a prepared folder home now.
func (s *FolderService) StartReturn(ctx context.Context, id string) (FolderTransfer, error) {
	if _, err := s.change(ctx, id, func(t *FolderTransfer) error {
		if t.Direction != FolderReturn {
			return ErrInvalidFolder{Field: "id", Why: "is not a return"}
		}
		if !t.State.Settled() && !t.Asked {
			t.Asked = true
			t.set(FolderReturning, "", "")
		}
		return nil
	}); err != nil {
		return FolderTransfer{}, err
	}
	s.of(id).allowPush()
	if err := s.advance(ctx, id); err != nil {
		return FolderTransfer{}, err
	}
	return s.Get(ctx, id)
}

// ChangeReturn moves the time a prepared folder leaves, or who holds it then.
func (s *FolderService) ChangeReturn(ctx context.Context, id string, leaveAt time.Time, standbyID string, expectBytes int64) (FolderTransfer, error) {
	if standbyID != "" {
		if _, err := s.node(ctx, standbyID); err != nil {
			return FolderTransfer{}, err
		}
	}
	if _, err := s.change(ctx, id, func(t *FolderTransfer) error {
		switch {
		case t.Direction != FolderReturn || t.LeaveAt.IsZero():
			return ErrInvalidFolder{Field: "id", Why: "is not a prepared return"}
		case leaveAt.IsZero():
			return ErrInvalidFolder{Field: "leave_at", Why: "is required"}
		case standbyID == t.NodeID:
			return ErrInvalidFolder{Field: "standby_node_id", Why: "must be another computer"}
		case t.State.Settled() || t.HeldBy != "":
			return nil // It has left already.
		}
		if t.StandbyID != standbyID {
			t.mustForget(t.StandbyID)
			t.Forget = slices.DeleteFunc(t.Forget, func(n string) bool { return n == standbyID })
			t.StandbyID, t.StandbySide = standbyID, nil
		}
		t.LeaveAt = leaveAt.UTC()
		if expectBytes > 0 {
			t.ExpectBytes = expectBytes
		}
		t.Settings++
		return nil
	}); err != nil {
		return FolderTransfer{}, err
	}
	s.of(id).allowPush()
	if err := s.advance(ctx, id); err != nil {
		return FolderTransfer{}, err
	}
	return s.Get(ctx, id)
}

func (s *FolderService) Cancel(ctx context.Context, id string) (FolderTransfer, error) {
	t, err := s.cfg.Repository.Get(ctx, id)
	if err != nil {
		return t, err
	}
	live := s.of(id)
	live.mu.Lock()
	if at := live.closeArrival(t); at != "" {
		t, err = s.arrived(ctx, id, at) // Too late: it is home.
	} else {
		t, err = s.change(ctx, id, func(t *FolderTransfer) error {
			if !t.State.Settled() {
				t.settle(FolderFailed, folders.ReasonCancelled, "", s.cfg.Now().UTC())
			}
			return nil
		})
	}
	live.mu.Unlock()
	if err != nil {
		return t, err
	}
	s.of(id).allowPush()
	if err := s.advance(ctx, id); err != nil {
		return FolderTransfer{}, err
	}
	return s.Get(ctx, id)
}

// RemoveSent takes the folder a finished send made away from the node again.
// The node decides whether what is there now is still that folder.
func (s *FolderService) RemoveSent(ctx context.Context, id string) (FolderTransfer, error) {
	if _, err := s.change(ctx, id, func(t *FolderTransfer) error {
		switch {
		case t.Direction != FolderSend:
			return ErrInvalidFolder{Field: "id", Why: "is not a folder that was sent"}
		case !t.State.Settled():
			return ErrInvalidFolder{Field: "id", Why: "is still being sent; cancel it first"}
		case t.IfThere == folders.IfThereReplace || t.There == "." || isFull(t.There):
			return ErrInvalidFolder{Field: "id", Why: "did not make a folder of its own in the node's files folder"}
		}
		if t.RemoveAskedAt.IsZero() {
			t.RemoveAskedAt = s.cfg.Now().UTC()
		}
		return nil
	}); err != nil {
		return FolderTransfer{}, err
	}
	s.of(id).allowPush()
	if err := s.advance(ctx, id); err != nil {
		return FolderTransfer{}, err
	}
	return s.Get(ctx, id)
}

func (s *FolderService) Get(ctx context.Context, id string) (FolderTransfer, error) {
	t, err := s.cfg.Repository.Get(ctx, id)
	if err != nil {
		return t, err
	}
	return s.view(ctx, t), nil
}

func (s *FolderService) List(ctx context.Context, filter FolderFilter) ([]FolderTransfer, error) {
	found, err := s.cfg.Repository.List(ctx, filter)
	for i := range found {
		found[i] = s.view(ctx, found[i])
	}
	return found, err
}

// view adds what only this moment knows: how far it is, and that a computer
// everything depends on is not answering.
func (s *FolderService) view(ctx context.Context, t FolderTransfer) FolderTransfer {
	if t.State != FolderSending && t.State != FolderReturning {
		return t
	}
	live := s.of(t.ID)
	live.mu.Lock()
	t.Done = max(t.Done, live.done)
	scanning, said := live.scanning, live.saidAt
	live.mu.Unlock()
	from := t.NodeID
	if t.HeldBy != "" {
		from = t.HeldBy
	}
	if node, err := s.cfg.Nodes.FolderNode(ctx, from); !scanning && err == nil && s.cfg.Now().Sub(later(said, t.UpdatedAt)) > quiet {
		detail := ""
		if node.Online {
			detail = "it is on but does not act; its Bridge agent may need an update"
		}
		t.set(FolderWaiting, folders.ReasonNotAnswering, detail)
	}
	return t
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// FolderPlace is somewhere files of a given size could go.
type FolderPlace struct {
	Kind, NodeID, Name string
	Usable             bool
	Reason             folders.Reason
	Detail             string
	Room               folders.Room
}

// Places answers before anything is rented: could files of this size come
// here, or wait on the other computer.
func (s *FolderService) Places(ctx context.Context, bytes int64, here, standbyID string) ([]FolderPlace, error) {
	if !filepath.IsAbs(here) {
		return nil, ErrInvalidFolder{Field: "here_path", Why: "must be a full path"}
	}
	home := FolderPlace{Kind: "here"}
	room, err := s.cfg.Rooms.Check(here, bytes)
	switch {
	case err != nil:
		home.Reason = folders.ReasonCannotWrite
	case s.protected(filepath.Clean(here)) != "":
		home.Reason = folders.ReasonNotAllowed
	case !room.Enough():
		home.Reason = folders.ReasonNoRoom
	default:
		home.Usable = true
	}
	home.Room = room
	standby := FolderPlace{Kind: "standby", NodeID: standbyID, Room: folders.Room{Needs: bytes}}
	if standbyID == "" {
		standby.Reason = reasonNoneChosen
		return []FolderPlace{home, standby}, nil
	}
	node, err := s.node(ctx, standbyID)
	standby.Name = node.Name
	standby.Room.Has = max(node.FreeBytes-folders.Spare, 0)
	switch {
	case err != nil:
		standby.Reason = folders.ReasonNotAllowed
	case !node.takesFiles():
		standby.Reason, standby.Detail = folders.ReasonNotAllowed, folders.OnlyReadings
	case !node.Online:
		standby.Reason = folders.ReasonNotAnswering
	case !standby.Room.Enough():
		standby.Reason = folders.ReasonNoRoom
	default:
		standby.Usable = true
	}
	return []FolderPlace{home, standby}, nil
}

// StandbyReady reports whether the two computers of a prepared return have
// reached each other lately and the files fit, and if not, why.
func (s *FolderService) StandbyReady(t FolderTransfer) (ready bool, reason folders.Reason, detail string) {
	if t.StandbySide != nil && t.StandbySide.Refused != "" {
		return false, t.StandbySide.Refused, t.StandbySide.Detail
	}
	ready, reason = s.standbyReady(t)
	return ready, reason, ""
}

func (s *FolderService) standbyReady(t FolderTransfer) (bool, folders.Reason) {
	fresh := func(side *Standing) bool {
		return side != nil && side.Settings == t.Settings && s.cfg.Now().Sub(side.At) < 5*time.Minute
	}
	switch {
	case t.StandbySide == nil || t.NodeSide == nil:
		return false, reasonPreparing
	case !fresh(t.StandbySide) || !fresh(t.NodeSide):
		if t.StandbySide.Settings != t.Settings || t.NodeSide.Settings != t.Settings {
			return false, reasonPreparing
		}
		return false, folders.ReasonNotAnswering
	case t.StandbySide.Room != nil && !t.StandbySide.Room.Enough():
		return false, folders.ReasonNoRoom
	case !t.StandbySide.Reaches && !t.NodeSide.Reaches:
		return false, reasonCannotReach
	}
	return true, ""
}

func (s *FolderService) change(ctx context.Context, id string, apply func(*FolderTransfer) error) (FolderTransfer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.cfg.Repository.Get(ctx, id)
	if err != nil {
		return t, err
	}
	if err := apply(&t); err != nil {
		return t, err
	}
	t.UpdatedAt = s.cfg.Now().UTC()
	return t, s.cfg.Repository.Save(ctx, t)
}

func (s *FolderService) of(id string) *liveFolder {
	s.mu.Lock()
	defer s.mu.Unlock()
	live := s.live[id]
	if live == nil {
		live = &liveFolder{}
		s.live[id] = live
	}
	return live
}

func (l *liveFolder) allowPush() {
	l.mu.Lock()
	l.pushNow = true
	l.mu.Unlock()
}

func (l *liveFolder) heard(at time.Time, done int64) {
	l.mu.Lock()
	l.saidAt, l.done = at, max(l.done, done)
	l.mu.Unlock()
}

func (s *FolderService) workDir(id string) string { return filepath.Join(s.cfg.Dir, id) }

// advance does the next thing a transfer needs. It may be called at any time.
func (s *FolderService) advance(ctx context.Context, id string) error {
	live := s.of(id)
	live.turn.Lock()
	defer live.turn.Unlock()
	t, err := s.cfg.Repository.Get(ctx, id)
	if err != nil {
		return err
	}
	if t.State.Settled() {
		return s.cleanUp(ctx, t, live)
	}
	live.mu.Lock()
	t, checking, err := s.noticeHome(ctx, t, live)
	if err == nil && !checking {
		t, err = s.noticeLimit(ctx, t, live)
	}
	live.mu.Unlock()
	if err != nil {
		return err
	}
	if t.State.Settled() {
		return s.cleanUp(ctx, t, live)
	}
	if checking {
		return nil // Everything is here. Nobody has to do anything for it.
	}
	if t.Direction == FolderSend && t.Description == nil {
		s.scan(t)
		return nil
	}
	if t, err = s.noticeLoss(ctx, t); err != nil || t.State.Settled() {
		return err
	}
	if t, err = s.noticeStandby(ctx, t); err != nil {
		return err
	}
	live.mu.Lock()
	due := live.due(s.cfg.Now())
	live.mu.Unlock()
	if !due {
		return nil
	}
	// It may have ended since it was looked up. Then the nodes let go of it now,
	// and not only after the next quiet minute.
	if t, err = s.cfg.Repository.Get(ctx, id); err != nil {
		return err
	}
	if t.State.Settled() {
		live.allowPush()
		return s.cleanUp(ctx, t, live)
	}
	var failed error
	for _, o := range s.orders(ctx, t) {
		failed = errors.Join(failed, s.cfg.Commander.Command(ctx, o.node, o.order))
	}
	return failed
}

type addressed struct {
	node  string
	order FolderOrder
}

// orders is everything the nodes should know now, in the order they need it.
func (s *FolderService) orders(ctx context.Context, t FolderTransfer) []addressed {
	if t.Direction == FolderSend {
		return []addressed{{t.NodeID, FolderOrder{Action: FolderTake, TransferID: t.ID, Path: t.There, IfThere: t.IfThere, Description: t.Description}}}
	}
	if t.HeldBy != "" {
		if room, err := s.cfg.Rooms.Check(t.Here, t.Description.Need()); err != nil || !room.Enough() {
			return nil // The files stay where they are until there is room.
		}
		return []addressed{{t.HeldBy, FolderOrder{Action: FolderGive, TransferID: t.ID}}}
	}
	var out []addressed
	if !t.LeaveAt.IsZero() {
		later := FolderOrder{Action: FolderGiveLater, TransferID: t.ID, Path: t.There, Settings: t.Settings, LeaveAt: t.LeaveAt, ExpectBytes: t.ExpectBytes, LeaveOutHome: t.LeaveOutHome}
		if t.StandbyID != "" {
			hold := FolderOrder{Action: FolderHold, TransferID: t.ID, Settings: t.Settings, LeaveAt: t.LeaveAt, ExpectBytes: t.ExpectBytes, Peer: &FolderPeer{NodeID: t.NodeID, PublicKey: t.NodeKey}}
			if t.NodeSide != nil {
				hold.Peer.Addresses = t.NodeSide.Addresses
			}
			if standby, err := s.node(ctx, t.StandbyID); err == nil && (t.StandbySide == nil || t.StandbySide.Refused == "") {
				later.Peer = &FolderPeer{NodeID: standby.ID, PublicKey: standby.PublicKey}
				if t.StandbySide != nil {
					later.Peer.Addresses = t.StandbySide.Addresses
				}
			}
			if s.asksStandby(ctx, t) {
				out = append(out, addressed{t.StandbyID, hold})
			}
		}
		if t.heldBack() {
			// Without the order it cannot hand the folder to the other computer.
			return append(out, addressed{t.NodeID, FolderOrder{Action: FolderForget, TransferID: t.ID}})
		}
		out = append(out, addressed{t.NodeID, later})
	}
	if t.Asked {
		out = append(out, addressed{t.NodeID, FolderOrder{Action: FolderGive, TransferID: t.ID, Path: t.There, LeaveOutHome: t.LeaveOutHome}})
	}
	return out
}

// asksStandby reports whether the other computer gets the order. One that
// agreed to it before is still asked when it no longer takes files, because
// it may have them already and only says so when asked.
func (s *FolderService) asksStandby(ctx context.Context, t FolderTransfer) bool {
	node, err := s.node(ctx, t.StandbyID)
	return err == nil && (node.takesFiles() || t.StandbySide != nil && t.StandbySide.Settings > 0)
}

// noticeStandby tells the computer with the files not to count on another one
// that takes none.
func (s *FolderService) noticeStandby(ctx context.Context, t FolderTransfer) (FolderTransfer, error) {
	if t.StandbyID == "" || t.HeldBy != "" || t.StandbySide != nil && t.StandbySide.Refused != "" {
		return t, nil
	}
	node, err := s.node(ctx, t.StandbyID)
	if err != nil || node.takesFiles() {
		return t, nil // Not known now is not a no.
	}
	s.of(t.ID).allowPush()
	return s.change(ctx, t.ID, func(now *FolderTransfer) error {
		if now.StandbyID == t.StandbyID && now.HeldBy == "" && !now.State.Settled() {
			now.refuseStandby(folders.ReasonNotAllowed, folders.OnlyReadings)
		}
		return nil
	})
}

// noticeLoss settles a transfer nobody can finish any more.
func (s *FolderService) noticeLoss(ctx context.Context, t FolderTransfer) (FolderTransfer, error) {
	if t.HeldBy != "" {
		return t, nil
	}
	node, err := s.cfg.Nodes.FolderNode(ctx, t.NodeID)
	var missing ErrNodeNotFound
	gone := errors.As(err, &missing) || err == nil && node.Revoked
	if !gone {
		return t, nil
	}
	if t.StandbyID != "" && t.StandbySide != nil && t.StandbySide.Settings > 0 && !t.LeaveAt.IsZero() {
		// The other computer may have the files. Only its own word, given
		// after the node was gone, settles that.
		if !t.StandbySide.At.After(node.RevokedAt.Add(lostAfter)) || node.RevokedAt.IsZero() {
			return t, nil
		}
	} else if s.cfg.Now().Sub(later(node.RevokedAt, t.UpdatedAt)) < quiet {
		return t, nil
	}
	return s.change(ctx, t.ID, func(t *FolderTransfer) error {
		if !t.State.Settled() && t.HeldBy == "" {
			t.settle(FolderFailed, ReasonLost, "the computer is gone", s.cfg.Now().UTC())
		}
		return nil
	})
}

// scan reads the folder to be sent, in the background.
func (s *FolderService) scan(t FolderTransfer) {
	live := s.of(t.ID)
	live.mu.Lock()
	defer live.mu.Unlock()
	if live.scanning {
		return
	}
	live.scanning = true
	if live.source != nil {
		_ = live.source.Close()
		live.source = nil
	}
	ctx := s.context()
	s.reading.Go(func() {
		d, left, err := folders.Scan(ctx, t.Here, s.workDir(t.ID))
		live.mu.Lock()
		live.scanning = false
		live.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		if _, err := s.change(ctx, t.ID, func(t *FolderTransfer) error {
			switch {
			case t.State.Settled():
			case err != nil:
				t.settle(FolderFailed, reasonOr(err, folders.ReasonCannotRead), err.Error(), s.cfg.Now().UTC())
			default:
				t.Description, t.LeftOut = &d, left
			}
			return nil
		}); err != nil {
			s.cfg.Logger.Printf("folders: %s: %v", t.ID, err)
			return
		}
		live.allowPush()
		if err := s.advance(ctx, t.ID); err != nil {
			s.cfg.Logger.Printf("folders: %s: %v", t.ID, err)
		}
	})
}

func reasonOr(err error, otherwise folders.Reason) folders.Reason {
	if reason := folders.ReasonOf(err); reason != "" {
		return reason
	}
	return otherwise
}

// cleanUp removes what a settled transfer left on this computer, and asks each
// node until it has done the same.
func (s *FolderService) cleanUp(ctx context.Context, t FolderTransfer, live *liveFolder) error {
	live.mu.Lock()
	if live.scanning {
		live.mu.Unlock()
		return nil
	}
	if live.source != nil {
		_ = live.source.Close()
		live.source = nil
	}
	var err error
	if live.receiver != nil {
		err = live.receiver.Discard()
		live.receiver = nil
	} else if t.Direction == FolderReturn {
		err = folders.DiscardStage(t.ID, t.Here)
	}
	var kept *folders.NotPutBack
	if errors.As(err, &kept) {
		err = nil // The next round tries again. Meanwhile the rest goes on.
	}
	err = errors.Join(err, folders.RemoveTree(s.workDir(t.ID)))
	due := live.due(s.cfg.Now())
	live.mu.Unlock()
	if kept != nil && !strings.Contains(t.Detail, kept.At) {
		_, saveErr := s.change(ctx, t.ID, func(t *FolderTransfer) error {
			t.Detail = strings.TrimSpace(t.Detail + " " + kept.Error())
			return nil
		})
		err = errors.Join(err, saveErr)
	}
	if err != nil {
		return err
	}
	var gone []string
	for _, id := range t.Forget {
		node, nodeErr := s.cfg.Nodes.FolderNode(ctx, id)
		var missing ErrNodeNotFound
		if errors.As(nodeErr, &missing) || nodeErr == nil && node.Revoked {
			gone = append(gone, id)
			continue
		}
		if due {
			err = errors.Join(err, s.cfg.Commander.Command(ctx, id, FolderOrder{Action: FolderForget, TransferID: t.ID}))
		}
	}
	// First everything of the transfer itself has to be over there.
	if t.removing() && len(t.Forget) == 0 {
		node, nodeErr := s.cfg.Nodes.FolderNode(ctx, t.NodeID)
		var missing ErrNodeNotFound
		switch {
		case errors.As(nodeErr, &missing) || nodeErr == nil && node.Revoked:
			_, nodeErr = s.change(ctx, t.ID, func(t *FolderTransfer) error {
				t.StaysBecause = ReasonLost
				return nil
			})
			return errors.Join(err, nodeErr)
		case due:
			path := t.Arrived
			if path == "" {
				path = t.There
			}
			return errors.Join(err, s.cfg.Commander.Command(ctx, t.NodeID, FolderOrder{Action: FolderRemove, TransferID: t.ID, Path: path}))
		}
		return err
	}
	if len(gone) > 0 {
		_, changeErr := s.change(ctx, t.ID, func(t *FolderTransfer) error {
			t.Forget = slices.DeleteFunc(t.Forget, func(n string) bool { return slices.Contains(gone, n) })
			return nil
		})
		err = errors.Join(err, changeErr)
	}
	if len(t.Forget) == len(gone) {
		s.drop(ctx, t.ID)
	}
	return err
}

// drop lets go of what is only kept while a transfer is open. The caller may
// have read it before a removal opened it again, so that is asked here: without
// it two rounds could work on one transfer and send every order twice.
func (s *FolderService) drop(ctx context.Context, id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, err := s.cfg.Repository.Get(ctx, id); err != nil || t.open() {
		return // The next round comes back to it.
	}
	delete(s.live, id)
}
